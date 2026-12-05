package media

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"educator/media/internal/storage"
	"educator/media/internal/transcode"
	"educator/pkg/events"
)

// processTimeout bounds one transcoding run, so a stuck ffmpeg cannot block the queue.
// A video that takes longer is marked failed: retrying would hit the same limit.
const processTimeout = 2 * time.Hour

// ErrNotFound means no media item has the given ID.
var ErrNotFound = errors.New("media item not found")

// Transcoder turns the video at input into HLS files in outDir (transcode.FFmpeg).
// It returns transcode.ErrInvalidInput when the file is not a usable video.
type Transcoder interface {
	Run(ctx context.Context, input, outDir string) error
}

// FileStore moves whole files to and from object storage. Download reports a missing
// object as storage.ErrNotFound.
type FileStore interface {
	Download(ctx context.Context, key, path string) error
	UploadFile(ctx context.Context, key, path, contentType string) error
}

// ItemStore reads media items and records the outcome of processing.
type ItemStore interface {
	Get(ctx context.Context, id string) (Item, error)
	// FinishProcessing moves a processing item to status; it reports false when the
	// item was not processing (already finished by an earlier run).
	FinishProcessing(ctx context.Context, id string, status Status) (bool, error)
}

// Processor transcodes uploaded videos to HLS.
type Processor struct {
	items      ItemStore
	files      FileStore
	transcoder Transcoder
	log        *slog.Logger
	timeout    time.Duration
}

// NewProcessor returns a Processor.
func NewProcessor(items ItemStore, files FileStore, transcoder Transcoder, log *slog.Logger) *Processor {
	return &Processor{items: items, files: files, transcoder: transcoder, log: log, timeout: processTimeout}
}

// HLSPrefix is the storage prefix of a video's playlist and segments.
func HLSPrefix(id string) string { return id + "/hls/" }

// PlaylistKey is the storage key of a video's HLS playlist.
func PlaylistKey(id string) string { return HLSPrefix(id) + transcode.Playlist }

// ThumbnailKey is the storage key of an item's thumbnail: the image itself for images,
// a frame taken while transcoding for videos.
func ThumbnailKey(it Item) string {
	if it.Type == TypeImage {
		return it.StorageKey
	}
	return it.ID + "/" + transcode.Thumbnail
}

// Process transcodes the video id to HLS and marks it ready. It marks it failed when
// retrying cannot help: ffmpeg rejects the file, transcoding exceeds processTimeout, or
// the original is missing. Anything else that is not processing is left alone, so a
// repeated call is harmless. Other errors (storage, database, a killed ffmpeg) are
// returned for a retry; the item then stays processing.
func (p *Processor) Process(parent context.Context, id string) error {
	it, err := p.items.Get(parent, id)
	if err != nil {
		return fmt.Errorf("process media %s: %w", id, err)
	}
	if it.Type != TypeVideo || it.Status != StatusProcessing {
		return nil
	}

	ctx, cancel := context.WithTimeout(parent, p.timeout)
	defer cancel()
	dir, err := os.MkdirTemp("", "transcode-")
	if err != nil {
		return fmt.Errorf("process media %s: %w", id, err)
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			p.log.WarnContext(ctx, "remove transcoding directory", "dir", dir, "error", err)
		}
	}()

	input := filepath.Join(dir, "original"+path.Ext(it.StorageKey))
	if err := p.files.Download(ctx, it.StorageKey, input); err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			p.log.ErrorContext(ctx, "original of a processing video is missing", "media_id", id, "key", it.StorageKey)
			return p.finish(parent, id, StatusFailed)
		}
		return fmt.Errorf("process media %s: %w", id, err)
	}
	out := filepath.Join(dir, "out")
	if err := os.Mkdir(out, 0o700); err != nil {
		return fmt.Errorf("process media %s: %w", id, err)
	}
	if err := p.transcoder.Run(ctx, input, out); err != nil {
		switch {
		case errors.Is(err, transcode.ErrInvalidInput):
			p.log.WarnContext(ctx, "video could not be transcoded", "media_id", id, "error", err)
			return p.finish(parent, id, StatusFailed)
		case errors.Is(ctx.Err(), context.DeadlineExceeded) && parent.Err() == nil:
			p.log.WarnContext(parent, "video transcoding timed out", "media_id", id, "timeout", p.timeout.String())
			return p.finish(parent, id, StatusFailed)
		}
		return fmt.Errorf("process media %s: %w", id, err)
	}
	if err := p.upload(ctx, id, out); err != nil {
		return fmt.Errorf("process media %s: %w", id, err)
	}
	return p.finish(parent, id, StatusReady)
}

// upload stores the thumbnail and segments first and the playlist last, so a stored
// playlist never lists a segment that is missing.
func (p *Processor) upload(ctx context.Context, id, dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		var key, contentType string
		switch {
		case name == transcode.Thumbnail:
			key, contentType = ThumbnailKey(Item{ID: id, Type: TypeVideo}), "image/jpeg"
		case strings.HasSuffix(name, ".ts"):
			key, contentType = HLSPrefix(id)+name, "video/mp2t"
		default:
			continue
		}
		if err := p.files.UploadFile(ctx, key, filepath.Join(dir, name), contentType); err != nil {
			return err
		}
	}
	return p.files.UploadFile(ctx, PlaylistKey(id), filepath.Join(dir, transcode.Playlist), "application/vnd.apple.mpegurl")
}

func (p *Processor) finish(ctx context.Context, id string, status Status) error {
	changed, err := p.items.FinishProcessing(ctx, id, status)
	if err != nil {
		return fmt.Errorf("process media %s: set status %s: %w", id, status, err)
	}
	if changed {
		p.log.InfoContext(ctx, "media processed", "media_id", id, "status", status)
	}
	return nil
}

// HandleMediaUploaded is the kafka.Handler body for media.uploaded. An item that no
// longer exists is skipped; other errors are retried by the consumer.
func (p *Processor) HandleMediaUploaded(ctx context.Context, _ events.Envelope, e events.MediaUploaded) error {
	err := p.Process(ctx, e.MediaID)
	if errors.Is(err, ErrNotFound) {
		p.log.WarnContext(ctx, "media.uploaded for an unknown media item", "media_id", e.MediaID)
		return nil
	}
	return err
}
