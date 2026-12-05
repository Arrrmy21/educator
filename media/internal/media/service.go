package media

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"
	"uuid"
)

// MaxFileBytes is the largest file an upload may hold (2 GiB).
const MaxFileBytes int64 = 2 << 30

// sniffBytes is how much http.DetectContentType looks at.
const sniffBytes = 512

// cleanupTimeout bounds removing an object after a failed upload, which runs even when
// the request's context is already cancelled.
const cleanupTimeout = 10 * time.Second

// ObjectStore holds file contents.
type ObjectStore interface {
	// Put streams r into key and returns the bytes stored; a read error aborts it.
	Put(ctx context.Context, key string, r io.Reader, contentType string) (int64, error)
	Remove(ctx context.Context, key string) error
}

// Store holds media metadata.
type Store interface {
	Create(ctx context.Context, it Item) (Item, error)
}

// kind is what an accepted content type becomes.
type kind struct {
	typ    Type
	ext    string
	status Status
}

// accepted maps sniffed content types to media kinds. Videos must be transcoded first;
// images can be served as uploaded.
var accepted = map[string]kind{
	"video/mp4":  {TypeVideo, "mp4", StatusProcessing},
	"image/jpeg": {TypeImage, "jpg", StatusReady},
	"image/png":  {TypeImage, "png", StatusReady},
}

// Service implements media uploads.
type Service struct {
	objects  ObjectStore
	store    Store
	log      *slog.Logger
	maxBytes int64
}

// NewService returns a Service that stores contents in objects and metadata in store.
func NewService(objects ObjectStore, store Store, log *slog.Logger) *Service {
	return &Service{objects: objects, store: store, log: log, maxBytes: MaxFileBytes}
}

// Upload stores the file read from r and records it. The type comes from the file's
// first bytes, never from what the client declares. The file is streamed to storage,
// so a file over the limit is rejected only once that many bytes have been read.
func (s *Service) Upload(ctx context.Context, r io.Reader) (Item, error) {
	br := bufio.NewReaderSize(r, sniffBytes)
	head, err := br.Peek(sniffBytes)
	if err != nil && !errors.Is(err, io.EOF) {
		return Item{}, fmt.Errorf("read file: %w", err)
	}
	if len(head) == 0 {
		return Item{}, ErrFileEmpty
	}
	contentType := http.DetectContentType(head)
	k, ok := accepted[contentType]
	if !ok {
		return Item{}, ErrUnsupportedType
	}

	// Version 7 IDs are time-ordered, which keeps the primary key index compact.
	id := uuid.NewV7().String()
	key := id + "/original." + k.ext
	size, err := s.objects.Put(ctx, key, &limitedReader{r: br, left: s.maxBytes}, contentType)
	if err != nil {
		if errors.Is(err, errOverLimit) {
			return Item{}, ErrFileTooLarge
		}
		return Item{}, fmt.Errorf("store file: %w", err)
	}

	it, err := s.store.Create(ctx, Item{
		ID:          id,
		Type:        k.typ,
		StorageKey:  key,
		ContentType: contentType,
		SizeBytes:   size,
		Status:      k.status,
	})
	if err != nil {
		s.removeOrphan(ctx, key)
		return Item{}, fmt.Errorf("record media item: %w", err)
	}
	return it, nil
}

// removeOrphan deletes an object whose metadata could not be saved. Failing here only
// leaves an unreferenced object behind, so it is logged, not returned.
func (s *Service) removeOrphan(ctx context.Context, key string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	if err := s.objects.Remove(ctx, key); err != nil {
		s.log.ErrorContext(ctx, "remove orphaned media object", "key", key, "error", err)
	}
}

var errOverLimit = errors.New("over the size limit")

// limitedReader passes through at most left bytes and fails once the source has more,
// so the upload is aborted instead of silently truncated.
//
// It also wraps every read error other than io.EOF. minio-go compares errors with ==
// and treats a bare io.ErrUnexpectedEOF as the end of the stream, which is what a
// truncated multipart body returns: unwrapped, a cut-off upload would be stored as if
// it were complete.
type limitedReader struct {
	r    io.Reader
	left int64
}

func (l *limitedReader) Read(p []byte) (int, error) {
	if l.left < 0 {
		return 0, errOverLimit
	}
	// One byte past the limit is enough to tell "exactly at the limit" from "over it".
	if int64(len(p)) > l.left+1 {
		p = p[:l.left+1]
	}
	n, err := l.r.Read(p)
	l.left -= int64(n)
	if l.left < 0 {
		return n + int(l.left), errOverLimit
	}
	if err != nil && err != io.EOF { //nolint:errorlint // io.EOF is returned unwrapped by contract
		return n, fmt.Errorf("read file: %w", err)
	}
	return n, err
}
