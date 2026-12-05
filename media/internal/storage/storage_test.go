package storage_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"educator/media/internal/storage"
)

const (
	// Same image as docker-compose.yml.
	minioImage = "cgr.dev/chainguard/minio@sha256:7cba7a29c46ea160cf4680fec4071732fb46837c2ef403bd322cd8ed8a7c2589"
	minioPort  = "9000/tcp"
	accessKey  = "testaccess"
	secretKey  = "testsecret"
)

// startMinIO runs MinIO in a container and returns its host:port endpoint.
func startMinIO(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test: needs Docker")
	}
	ctx := context.Background()
	ctr, err := testcontainers.Run(ctx, minioImage,
		testcontainers.WithExposedPorts(minioPort),
		testcontainers.WithEnv(map[string]string{"MINIO_ROOT_USER": accessKey, "MINIO_ROOT_PASSWORD": secretKey}),
		testcontainers.WithCmd("server", "/data"),
		// Not /minio/health/ready: it answers 200 while S3 calls still fail with
		// "Server not initialized yet"; the cluster (quorum) check waits for that.
		testcontainers.WithWaitStrategy(wait.ForHTTP("/minio/health/cluster").WithPort(minioPort).WithStartupTimeout(time.Minute)),
	)
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatalf("start minio: %v", err)
	}
	endpoint, err := ctr.PortEndpoint(ctx, minioPort, "")
	if err != nil {
		t.Fatal(err)
	}
	return endpoint
}

func newStore(t *testing.T, cfg storage.Config) *storage.Store {
	t.Helper()
	s, err := storage.New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return s
}

func TestStore(t *testing.T) {
	endpoint := startMinIO(t)
	ctx := context.Background()
	cfg := storage.Config{Endpoint: endpoint, AccessKey: accessKey, SecretKey: secretKey, Bucket: "media"}
	store := newStore(t, cfg)

	if err := store.Ping(ctx); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("Ping before EnsureBucket: err = %v, want a missing-bucket error", err)
	}
	for i := range 2 { // the second call finds the bucket and is a no-op
		if err := store.EnsureBucket(ctx); err != nil {
			t.Fatalf("EnsureBucket call %d: %v", i+1, err)
		}
	}
	if err := store.Ping(ctx); err != nil {
		t.Fatalf("Ping after EnsureBucket: %v", err)
	}

	t.Run("put and remove", func(t *testing.T) {
		body := strings.Repeat("x", 3<<20)
		size, err := store.Put(ctx, "a/original.png", strings.NewReader(body), "image/png")
		if err != nil || size != int64(len(body)) {
			t.Fatalf("Put: size = %d, err = %v; want %d", size, err, len(body))
		}
		if !objectExists(t, cfg, "a/original.png") {
			t.Fatal("object missing after Put")
		}
		for i := range 2 { // removing a missing object is not an error
			if err := store.Remove(ctx, "a/original.png"); err != nil {
				t.Fatalf("Remove call %d: %v", i+1, err)
			}
		}
		if objectExists(t, cfg, "a/original.png") {
			t.Error("object still present after Remove")
		}
	})

	t.Run("upload file and download", func(t *testing.T) {
		dir := t.TempDir()
		src, dst := filepath.Join(dir, "src.ts"), filepath.Join(dir, "dst.ts")
		if err := os.WriteFile(src, []byte("segment bytes"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := store.UploadFile(ctx, "c/hls/seg_00000.ts", src, "video/mp2t"); err != nil {
			t.Fatalf("UploadFile: %v", err)
		}
		if err := store.Download(ctx, "c/hls/seg_00000.ts", dst); err != nil {
			t.Fatalf("Download: %v", err)
		}
		if got, err := os.ReadFile(dst); err != nil || string(got) != "segment bytes" {
			t.Errorf("downloaded %q, err = %v; want the uploaded bytes", got, err)
		}
		if err := store.Download(ctx, "c/missing", dst); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("Download of a missing object: err = %v, want ErrNotFound", err)
		}
	})

	t.Run("open", func(t *testing.T) {
		if _, err := store.Put(ctx, "d/hls/index.m3u8", strings.NewReader("#EXTM3U"), "application/vnd.apple.mpegurl"); err != nil {
			t.Fatal(err)
		}
		r, size, err := store.Open(ctx, "d/hls/index.m3u8")
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		defer func() { _ = r.Close() }()
		got, err := io.ReadAll(r)
		if err != nil || string(got) != "#EXTM3U" || size != 7 {
			t.Errorf("Open read %q (size %d), err = %v; want the stored object", got, size, err)
		}
		if _, _, err := store.Open(ctx, "d/hls/missing.ts"); !errors.Is(err, storage.ErrNotFound) {
			t.Errorf("Open of a missing object: err = %v, want ErrNotFound", err)
		}
	})

	t.Run("put aborts on read error", func(t *testing.T) {
		readErr := errors.New("client went away")
		r := io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(readErr))
		if _, err := store.Put(ctx, "b/original.mp4", r, "video/mp4"); !errors.Is(err, readErr) {
			t.Fatalf("Put: err = %v, want %v", err, readErr)
		}
		if objectExists(t, cfg, "b/original.mp4") {
			t.Error("object exists after a failed Put")
		}
	})

	failing := []struct {
		name string
		cfg  storage.Config
	}{
		{"wrong credentials", storage.Config{Endpoint: endpoint, AccessKey: accessKey, SecretKey: "wrong-secret", Bucket: "media"}},
		{"other bucket", storage.Config{Endpoint: endpoint, AccessKey: accessKey, SecretKey: secretKey, Bucket: "missing"}},
		// Port 1 on loopback refuses connections at once.
		{"unreachable", storage.Config{Endpoint: "127.0.0.1:1", AccessKey: accessKey, SecretKey: secretKey, Bucket: "media"}},
	}
	for _, f := range failing {
		t.Run(f.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			if err := newStore(t, f.cfg).Ping(ctx); err == nil {
				t.Error("Ping: want error")
			}
		})
	}
}

// objectExists checks key with a client of its own, so the check does not depend on
// the code under test.
func objectExists(t *testing.T, cfg storage.Config, key string) bool {
	t.Helper()
	client, err := minio.New(cfg.Endpoint, &minio.Options{Creds: credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, "")})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.StatObject(context.Background(), cfg.Bucket, key, minio.StatObjectOptions{})
	if err == nil {
		return true
	}
	if minio.ToErrorResponse(err).Code == "NoSuchKey" {
		return false
	}
	t.Fatalf("stat %q: %v", key, err)
	return false
}
