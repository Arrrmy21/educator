package media_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"educator/media/internal/media"
	"educator/media/internal/storage"
	"educator/media/internal/transcode"
	"educator/pkg/events"
)

const videoID = "019aee5e-0000-7000-8000-0000000000aa"

// memItems is an in-memory ItemStore.
type memItems struct {
	mu    sync.Mutex
	items map[string]media.Item
}

func (m *memItems) Get(_ context.Context, id string) (media.Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[id]
	if !ok {
		return media.Item{}, media.ErrNotFound
	}
	return it, nil
}

func (m *memItems) FinishProcessing(_ context.Context, id string, status media.Status) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	it := m.items[id]
	if it.Status != media.StatusProcessing {
		return false, nil
	}
	it.Status = status
	m.items[id] = it
	return true, nil
}

func (m *memItems) status(id string) media.Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.items[id].Status
}

// memFiles is an in-memory FileStore that records the order of uploads.
type memFiles struct {
	mu        sync.Mutex
	objects   map[string]string
	uploaded  []string
	uploadErr error
	missing   bool // a missing object is storage.ErrNotFound, as in MinIO
}

func (m *memFiles) Download(_ context.Context, key, path string) error {
	m.mu.Lock()
	data, ok := m.objects[key]
	m.mu.Unlock()
	if !ok {
		if m.missing {
			return fmt.Errorf("no object %q: %w", key, storage.ErrNotFound)
		}
		return fmt.Errorf("no object %q", key)
	}
	return os.WriteFile(path, []byte(data), 0o600)
}

func (m *memFiles) UploadFile(_ context.Context, key, path, _ string) error {
	if m.uploadErr != nil {
		return m.uploadErr
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.objects[key] = string(data)
	m.uploaded = append(m.uploaded, key)
	return nil
}

// fakeTranscoder writes a two-segment result, fails with err, or with block waits for
// its context to end.
type fakeTranscoder struct {
	err    error
	block  bool
	outDir string
	input  string
}

func (f *fakeTranscoder) Run(ctx context.Context, input, outDir string) error {
	f.input, f.outDir = input, outDir
	if f.block {
		<-ctx.Done()
		return ctx.Err()
	}
	if f.err != nil {
		return f.err
	}
	files := map[string]string{
		transcode.Playlist:  "#EXTM3U\nseg_00000.ts\nseg_00001.ts\n",
		"seg_00000.ts":      "s0",
		"seg_00001.ts":      "s1",
		transcode.Thumbnail: "jpeg",
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(outDir, name), []byte(data), 0o600); err != nil {
			return err
		}
	}
	return nil
}

type processFixture struct {
	items *memItems
	files *memFiles
	tr    *fakeTranscoder
	proc  *media.Processor
}

func newProcessFixture(t *testing.T, status media.Status) processFixture {
	t.Helper()
	key := videoID + "/original.mp4"
	items := &memItems{items: map[string]media.Item{
		videoID: {ID: videoID, Type: media.TypeVideo, StorageKey: key, Status: status},
		"img":   {ID: "img", Type: media.TypeImage, StorageKey: "img/original.png", Status: media.StatusReady},
	}}
	files := &memFiles{objects: map[string]string{key: "video bytes"}}
	tr := &fakeTranscoder{}
	return processFixture{items, files, tr, media.NewProcessor(items, files, tr, slog.New(slog.NewTextHandler(io.Discard, nil)))}
}

func TestProcessSuccess(t *testing.T) {
	f := newProcessFixture(t, media.StatusProcessing)
	if err := f.proc.Process(context.Background(), videoID); err != nil {
		t.Fatalf("Process: %v", err)
	}
	if got := f.items.status(videoID); got != media.StatusReady {
		t.Errorf("status = %s, want ready", got)
	}
	if _, err := os.Stat(f.tr.input); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("input file not removed: %v", err)
	}
	if !strings.HasSuffix(f.tr.input, ".mp4") {
		t.Errorf("input %q lost the original's extension", f.tr.input)
	}
	if _, err := os.Stat(f.tr.outDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("work directory not removed: %v", err)
	}
	want := []string{
		videoID + "/hls/seg_00000.ts", videoID + "/hls/seg_00001.ts", videoID + "/thumbnail.jpg", media.PlaylistKey(videoID),
	}
	if !slices.Equal(sortedExceptLast(f.files.uploaded), sortedExceptLast(want)) {
		t.Errorf("uploaded %v, want %v", f.files.uploaded, want)
	}
	if last := f.files.uploaded[len(f.files.uploaded)-1]; last != media.PlaylistKey(videoID) {
		t.Errorf("last upload = %s, want the playlist", last)
	}
}

// sortedExceptLast sorts all but the last element, whose position matters.
func sortedExceptLast(s []string) []string {
	if len(s) == 0 {
		return s
	}
	head := slices.Clone(s[:len(s)-1])
	slices.Sort(head)
	return append(head, s[len(s)-1])
}

func TestProcessOutcomes(t *testing.T) {
	storageDown := errors.New("minio down")
	tests := []struct {
		name       string
		id         string
		status     media.Status
		trErr      error
		uploadErr  error
		wantErr    error
		wantStatus media.Status
		wantRun    bool
	}{
		{name: "invalid video", id: videoID, status: media.StatusProcessing, trErr: fmt.Errorf("%w: bad", transcode.ErrInvalidInput), wantStatus: media.StatusFailed, wantRun: true},
		{name: "transcoder broken", id: videoID, status: media.StatusProcessing, trErr: storageDown, wantErr: storageDown, wantStatus: media.StatusProcessing, wantRun: true},
		{name: "upload fails", id: videoID, status: media.StatusProcessing, uploadErr: storageDown, wantErr: storageDown, wantStatus: media.StatusProcessing, wantRun: true},
		{name: "already ready", id: videoID, status: media.StatusReady, wantStatus: media.StatusReady},
		{name: "already failed", id: videoID, status: media.StatusFailed, wantStatus: media.StatusFailed},
		{name: "image", id: "img", status: media.StatusProcessing, wantStatus: media.StatusProcessing},
		{name: "unknown item", id: "nope", status: media.StatusProcessing, wantErr: media.ErrNotFound, wantStatus: media.StatusProcessing},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newProcessFixture(t, tt.status)
			f.tr.err, f.files.uploadErr = tt.trErr, tt.uploadErr
			err := f.proc.Process(context.Background(), tt.id)
			if tt.wantErr == nil && err != nil || tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
				t.Fatalf("Process: err = %v, want %v", err, tt.wantErr)
			}
			if got := f.items.status(videoID); got != tt.wantStatus && tt.id == videoID {
				t.Errorf("status = %s, want %s", got, tt.wantStatus)
			}
			if ran := f.tr.input != ""; ran != tt.wantRun {
				t.Errorf("transcoder ran = %v, want %v", ran, tt.wantRun)
			}
			if tt.trErr != nil && len(f.files.uploaded) != 0 {
				t.Errorf("uploaded %v after a failed transcode", f.files.uploaded)
			}
		})
	}
}

func TestProcessPermanentFailures(t *testing.T) {
	t.Run("original missing", func(t *testing.T) {
		f := newProcessFixture(t, media.StatusProcessing)
		delete(f.files.objects, videoID+"/original.mp4")
		f.files.missing = true
		if err := f.proc.Process(context.Background(), videoID); err != nil {
			t.Fatalf("Process: %v", err)
		}
		if got := f.items.status(videoID); got != media.StatusFailed {
			t.Errorf("status = %s, want failed", got)
		}
	})
	t.Run("transcoding times out", func(t *testing.T) {
		f := newProcessFixture(t, media.StatusProcessing)
		f.proc.SetTimeout(10 * time.Millisecond)
		f.tr.block = true
		if err := f.proc.Process(context.Background(), videoID); err != nil {
			t.Fatalf("Process: %v", err)
		}
		if got := f.items.status(videoID); got != media.StatusFailed {
			t.Errorf("status = %s, want failed", got)
		}
	})
	t.Run("caller cancels", func(t *testing.T) {
		f := newProcessFixture(t, media.StatusProcessing)
		f.tr.block = true
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
		defer cancel()
		// Shutdown, not the video's fault: stays processing so the event is redelivered.
		if err := f.proc.Process(ctx, videoID); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Process: err = %v, want context.DeadlineExceeded", err)
		}
		if got := f.items.status(videoID); got != media.StatusProcessing {
			t.Errorf("status = %s, want processing", got)
		}
	})
}

func TestHandleMediaUploaded(t *testing.T) {
	f := newProcessFixture(t, media.StatusProcessing)
	if err := f.proc.HandleMediaUploaded(context.Background(), events.Envelope{}, events.MediaUploaded{MediaID: videoID}); err != nil {
		t.Fatalf("known video: %v", err)
	}
	if got := f.items.status(videoID); got != media.StatusReady {
		t.Errorf("status = %s, want ready", got)
	}
	// Deleted or never existed: retrying cannot help, so the event is acknowledged.
	if err := f.proc.HandleMediaUploaded(context.Background(), events.Envelope{}, events.MediaUploaded{MediaID: "gone"}); err != nil {
		t.Errorf("unknown item: err = %v, want nil", err)
	}
	f.files.uploadErr = errors.New("minio down")
	f.items.items[videoID] = media.Item{ID: videoID, Type: media.TypeVideo, StorageKey: videoID + "/original.mp4", Status: media.StatusProcessing}
	if err := f.proc.HandleMediaUploaded(context.Background(), events.Envelope{}, events.MediaUploaded{MediaID: videoID}); err == nil {
		t.Error("storage failure: want an error so the consumer retries")
	}
}

func TestProcessWithFFmpeg(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test: runs ffmpeg")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not on PATH")
	}
	sample := filepath.Join(t.TempDir(), "sample.mp4")
	if out, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi",
		"-i", "testsrc=duration=8:size=320x240:rate=25", "-c:v", "libx264", sample).CombinedOutput(); err != nil {
		t.Fatalf("generate sample: %v: %s", err, out)
	}
	data, err := os.ReadFile(sample)
	if err != nil {
		t.Fatal(err)
	}
	f := newProcessFixture(t, media.StatusProcessing)
	f.files.objects[videoID+"/original.mp4"] = string(data)
	proc := media.NewProcessor(f.items, f.files, transcode.FFmpeg{Path: ffmpeg}, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if err := proc.Process(context.Background(), videoID); err != nil {
		t.Fatalf("Process: %v", err)
	}
	if got := f.items.status(videoID); got != media.StatusReady {
		t.Errorf("status = %s, want ready", got)
	}
	playlist := f.files.objects[media.PlaylistKey(videoID)]
	for _, seg := range []string{"seg_00000.ts", "seg_00001.ts"} { // 8 s: 6 + 2
		if !strings.Contains(playlist, seg) || f.files.objects[media.HLSPrefix(videoID)+seg] == "" {
			t.Errorf("segment %s not listed or not stored; playlist:\n%s", seg, playlist)
		}
	}
	if f.files.objects[media.ThumbnailKey(media.Item{ID: videoID, Type: media.TypeVideo})] == "" {
		t.Error("thumbnail not stored")
	}
}
