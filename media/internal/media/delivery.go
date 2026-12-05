package media

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"

	"educator/media/internal/storage"
	"educator/media/internal/transcode"
)

// ErrNotReady means the item exists but has nothing to serve yet (a video still
// processing, or one that failed).
var ErrNotReady = errors.New("media item is not ready")

// ObjectOpener reads stored objects. A missing object is storage.ErrNotFound.
type ObjectOpener interface {
	Open(ctx context.Context, key string) (io.ReadCloser, int64, error)
}

// Object is a stored file to send to a client. The caller closes Body.
type Object struct {
	Body        io.ReadCloser
	Size        int64
	ContentType string
	// Immutable is true for files that never change under their URL (segments and
	// thumbnails); the playlist is the one file that is not.
	Immutable bool
}

// Delivery serves transcoded videos and thumbnails.
type Delivery struct {
	items   ItemStore
	objects ObjectOpener
}

// NewDelivery returns a Delivery.
func NewDelivery(items ItemStore, objects ObjectOpener) *Delivery {
	return &Delivery{items: items, objects: objects}
}

// segmentName matches the files transcode.SegmentPattern produces.
var segmentName = regexp.MustCompile(`^seg_[0-9]{5}\.ts$`)

// HLSFile opens the playlist or a segment of a ready video. Any other file name, an
// unknown item or an image is ErrNotFound; a video that is not ready is ErrNotReady.
func (d *Delivery) HLSFile(ctx context.Context, id, file string) (Object, error) {
	var contentType string
	switch {
	case file == transcode.Playlist:
		contentType = "application/vnd.apple.mpegurl"
	case segmentName.MatchString(file):
		contentType = "video/mp2t"
	default:
		return Object{}, ErrNotFound
	}
	it, err := d.items.Get(ctx, id)
	if err != nil {
		return Object{}, fmt.Errorf("hls file: %w", err)
	}
	if it.Type != TypeVideo {
		return Object{}, ErrNotFound
	}
	if it.Status != StatusReady {
		return Object{}, ErrNotReady
	}
	return d.open(ctx, HLSPrefix(it.ID)+file, contentType, file != transcode.Playlist)
}

// Thumbnail opens an image, or the frame taken from a ready video.
func (d *Delivery) Thumbnail(ctx context.Context, id string) (Object, error) {
	it, err := d.items.Get(ctx, id)
	if err != nil {
		return Object{}, fmt.Errorf("thumbnail: %w", err)
	}
	if it.Status != StatusReady {
		return Object{}, ErrNotReady
	}
	contentType := "image/jpeg"
	if it.Type == TypeImage {
		contentType = it.ContentType
	}
	return d.open(ctx, ThumbnailKey(it), contentType, true)
}

func (d *Delivery) open(ctx context.Context, key, contentType string, immutable bool) (Object, error) {
	body, size, err := d.objects.Open(ctx, key)
	if errors.Is(err, storage.ErrNotFound) {
		// A ready item whose file is gone has nothing to serve either.
		return Object{}, ErrNotFound
	}
	if err != nil {
		return Object{}, fmt.Errorf("open %s: %w", key, err)
	}
	return Object{Body: body, Size: size, ContentType: contentType, Immutable: immutable}, nil
}
