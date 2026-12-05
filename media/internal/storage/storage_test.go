package storage_test

import (
	"context"
	"strings"
	"testing"
	"time"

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
