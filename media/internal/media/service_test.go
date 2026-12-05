package media_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"testing/iotest"
	"uuid"

	"educator/media/internal/media"
)

func newTestService(objects *memObjects, store *memStore) *media.Service {
	return media.NewService(objects, store, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestUploadAccepted(t *testing.T) {
	tests := []struct {
		name        string
		file        string
		contentType string
		typ         media.Type
		ext         string
		status      media.Status
	}{
		{"png", pngFile, "image/png", media.TypeImage, "png", media.StatusReady},
		{"jpeg", jpegFile, "image/jpeg", media.TypeImage, "jpg", media.StatusReady},
		{"mp4", mp4File, "video/mp4", media.TypeVideo, "mp4", media.StatusProcessing},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			objects, store := newMemObjects(), &memStore{}
			it, err := newTestService(objects, store).Upload(context.Background(), strings.NewReader(tt.file))
			if err != nil {
				t.Fatalf("Upload: %v", err)
			}
			if _, err := uuid.Parse(it.ID); err != nil {
				t.Errorf("ID %q is not a UUID: %v", it.ID, err)
			}
			want := media.Item{
				ID: it.ID, Type: tt.typ, StorageKey: it.ID + "/original." + tt.ext, ContentType: tt.contentType,
				SizeBytes: int64(len(tt.file)), Status: tt.status, CreatedAt: fixedTime,
			}
			if it != want {
				t.Errorf("item = %+v, want %+v", it, want)
			}
			if got := objects.snapshot()[want.StorageKey]; got != tt.file {
				t.Errorf("stored %d bytes, want the %d uploaded", len(got), len(tt.file))
			}
			if len(store.items) != 1 || store.items[0] != want {
				t.Errorf("store = %+v, want [%+v]", store.items, want)
			}
		})
	}
}

func TestUploadRejected(t *testing.T) {
	tests := []struct {
		name     string
		file     io.Reader
		maxBytes int64
		wantErr  error
	}{
		{"empty", strings.NewReader(""), media.MaxFileBytes, media.ErrFileEmpty},
		{"unsupported type", strings.NewReader(textFile), media.MaxFileBytes, media.ErrUnsupportedType},
		{"one byte over the limit", strings.NewReader(pngFile), int64(len(pngFile)) - 1, media.ErrFileTooLarge},
		// Over the limit, but larger than the sniffed prefix, so it fails mid-stream.
		{"far over the limit", strings.NewReader(pngFile + strings.Repeat("x", 4096)), 1024, media.ErrFileTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			objects, store := newMemObjects(), &memStore{}
			svc := newTestService(objects, store)
			svc.SetMaxBytes(tt.maxBytes)
			if _, err := svc.Upload(context.Background(), tt.file); !errors.Is(err, tt.wantErr) {
				t.Fatalf("Upload: err = %v, want %v", err, tt.wantErr)
			}
			if n := len(objects.snapshot()); n != 0 || len(store.items) != 0 {
				t.Errorf("stored %d objects and %d items, want none", n, len(store.items))
			}
		})
	}
}

func TestUploadExactlyAtLimit(t *testing.T) {
	svc := newTestService(newMemObjects(), &memStore{})
	svc.SetMaxBytes(int64(len(pngFile)))
	if _, err := svc.Upload(context.Background(), strings.NewReader(pngFile)); err != nil {
		t.Fatalf("Upload: %v", err)
	}
}

func TestUploadTruncatedSourceIsNotStored(t *testing.T) {
	// A multipart body that ends before the closing boundary yields io.ErrUnexpectedEOF.
	src := io.MultiReader(strings.NewReader(pngFile), iotest.ErrReader(io.ErrUnexpectedEOF))
	objects, store := newMemObjects(), &memStore{}
	_, err := newTestService(objects, store).Upload(context.Background(), src)
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("Upload: err = %v, want io.ErrUnexpectedEOF", err)
	}
	if n := len(objects.snapshot()); n != 0 || len(store.items) != 0 {
		t.Errorf("stored %d objects and %d items, want none", n, len(store.items))
	}
}

func TestLimitedReaderWrapsReadErrors(t *testing.T) {
	// minio-go treats a bare io.ErrUnexpectedEOF as the end of the stream.
	r := media.NewLimitedReader(iotest.ErrReader(io.ErrUnexpectedEOF), 10)
	_, err := r.Read(make([]byte, 4))
	if err == io.ErrUnexpectedEOF || !errors.Is(err, io.ErrUnexpectedEOF) { //nolint:errorlint // the point is that == fails
		t.Errorf("err = %#v, want io.ErrUnexpectedEOF wrapped", err)
	}
	if _, err := media.NewLimitedReader(strings.NewReader(""), 10).Read(make([]byte, 4)); err != io.EOF { //nolint:errorlint // EOF must stay unwrapped
		t.Errorf("at end of source: err = %v, want io.EOF unwrapped", err)
	}
}

func TestUploadStoreFailureRemovesObject(t *testing.T) {
	objects, store := newMemObjects(), &memStore{err: errDB}
	_, err := newTestService(objects, store).Upload(context.Background(), strings.NewReader(pngFile))
	if !errors.Is(err, errDB) {
		t.Fatalf("Upload: err = %v, want %v", err, errDB)
	}
	if n := len(objects.snapshot()); n != 0 || len(objects.removed) != 1 {
		t.Errorf("objects left = %d, removed = %v; want the stored object removed", n, objects.removed)
	}
}

func TestUploadPutFailureRecordsNothing(t *testing.T) {
	putErr := errors.New("minio down")
	objects, store := newMemObjects(), &memStore{}
	objects.putErr = putErr
	if _, err := newTestService(objects, store).Upload(context.Background(), strings.NewReader(pngFile)); !errors.Is(err, putErr) {
		t.Fatalf("Upload: err = %v, want %v", err, putErr)
	}
	if len(store.items) != 0 {
		t.Errorf("store = %+v, want no items", store.items)
	}
}
