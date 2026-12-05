package media_test

import (
	"context"
	"errors"
	"io"
	"maps"
	"strings"
	"sync"
	"time"

	"educator/media/internal/media"
)

// Minimal files that http.DetectContentType recognizes.
var (
	pngFile  = "\x89PNG\r\n\x1a\n" + strings.Repeat("p", 100)
	jpegFile = "\xff\xd8\xff\xe0" + strings.Repeat("j", 100)
	// An ftyp box (24 bytes, major brand isom, compatible brands isom and mp41), then data.
	mp4File  = "\x00\x00\x00\x18ftypisom\x00\x00\x02\x00isommp41" + strings.Repeat("m", 100)
	textFile = "just some text"
)

var fixedTime = time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

// memObjects is an in-memory ObjectStore. Like MinIO, it stores nothing when reading
// the source fails.
type memObjects struct {
	mu      sync.Mutex
	objects map[string]string
	putErr  error
	removed []string
}

func newMemObjects() *memObjects { return &memObjects{objects: map[string]string{}} }

func (m *memObjects) Put(_ context.Context, key string, r io.Reader, _ string) (int64, error) {
	if m.putErr != nil {
		return 0, m.putErr
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return 0, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.objects[key] = string(b)
	return int64(len(b)), nil
}

func (m *memObjects) Remove(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.objects, key)
	m.removed = append(m.removed, key)
	return nil
}

func (m *memObjects) snapshot() map[string]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return maps.Clone(m.objects)
}

// memStore is an in-memory Store.
type memStore struct {
	items []media.Item
	err   error
}

func (m *memStore) Create(_ context.Context, it media.Item) (media.Item, error) {
	if m.err != nil {
		return media.Item{}, m.err
	}
	it.CreatedAt = fixedTime
	m.items = append(m.items, it)
	return it, nil
}

var errDB = errors.New("database down")
