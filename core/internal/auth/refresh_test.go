package auth

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/testcontainers/testcontainers-go"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"
)

func TestNewRefreshToken(t *testing.T) {
	seen := map[string]bool{}
	for range 100 {
		tok, hash, err := newRefreshToken()
		if err != nil {
			t.Fatal(err)
		}
		if len(tok) != 43 { // 32 bytes, unpadded base64url
			t.Fatalf("token length = %d, want 43", len(tok))
		}
		if hash != hashRefreshToken(tok) || hash == tok {
			t.Fatalf("hash %q does not match token", hash)
		}
		if seen[tok] {
			t.Fatal("duplicate token")
		}
		seen[tok] = true
	}
}

func startRedis(t *testing.T) *redis.Client {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test: needs Docker")
	}
	ctx := context.Background()
	ctr, err := tcredis.Run(ctx, "redis:7-alpine")
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatalf("start redis: %v", err)
	}
	uri, err := ctr.ConnectionString(ctx)
	if err != nil {
		t.Fatal(err)
	}
	opts, err := redis.ParseURL(uri)
	if err != nil {
		t.Fatal(err)
	}
	rdb := redis.NewClient(opts)
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

func TestRedisRefreshStore(t *testing.T) {
	rdb := startRedis(t)
	store := NewRedisRefreshStore(rdb)
	ctx := context.Background()

	t.Run("save, consume once", func(t *testing.T) {
		if err := store.Save(ctx, "h1", "user-1", time.Minute); err != nil {
			t.Fatal(err)
		}
		if ttl := rdb.TTL(ctx, "refresh:h1").Val(); ttl <= 0 || ttl > time.Minute {
			t.Errorf("stored TTL = %v, want (0, 1m]", ttl)
		}
		for range 2 {
			if got, err := store.Peek(ctx, "h1"); err != nil || got != "user-1" {
				t.Fatalf("Peek = %q, %v; want user-1 without consuming", got, err)
			}
		}
		got, err := store.Consume(ctx, "h1")
		if err != nil || got != "user-1" {
			t.Fatalf("Consume = %q, %v; want user-1", got, err)
		}
		if _, err := store.Consume(ctx, "h1"); !errors.Is(err, ErrInvalidRefreshToken) {
			t.Errorf("second Consume err = %v, want ErrInvalidRefreshToken", err)
		}
		if _, err := store.Peek(ctx, "h1"); !errors.Is(err, ErrInvalidRefreshToken) {
			t.Errorf("Peek after Consume err = %v, want ErrInvalidRefreshToken", err)
		}
	})

	t.Run("unknown token", func(t *testing.T) {
		if _, err := store.Consume(ctx, "nope"); !errors.Is(err, ErrInvalidRefreshToken) {
			t.Errorf("err = %v, want ErrInvalidRefreshToken", err)
		}
	})

	t.Run("expires", func(t *testing.T) {
		if err := store.Save(ctx, "h2", "user-1", 50*time.Millisecond); err != nil {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond)
		if _, err := store.Consume(ctx, "h2"); !errors.Is(err, ErrInvalidRefreshToken) {
			t.Errorf("err = %v, want ErrInvalidRefreshToken after expiry", err)
		}
	})

	t.Run("revoke", func(t *testing.T) {
		if err := store.Save(ctx, "h3", "user-1", time.Minute); err != nil {
			t.Fatal(err)
		}
		if err := store.Revoke(ctx, "h3"); err != nil {
			t.Fatal(err)
		}
		if err := store.Revoke(ctx, "h3"); err != nil {
			t.Errorf("revoking twice: %v", err)
		}
		if _, err := store.Consume(ctx, "h3"); !errors.Is(err, ErrInvalidRefreshToken) {
			t.Errorf("err = %v, want ErrInvalidRefreshToken after revoke", err)
		}
	})

	t.Run("concurrent consume: exactly one wins", func(t *testing.T) {
		if err := store.Save(ctx, "h4", "user-1", time.Minute); err != nil {
			t.Fatal(err)
		}
		var wins, losses atomic.Int32
		var wg sync.WaitGroup
		for range 10 {
			wg.Go(func() {
				_, err := store.Consume(ctx, "h4")
				switch {
				case err == nil:
					wins.Add(1)
				case errors.Is(err, ErrInvalidRefreshToken):
					losses.Add(1)
				default:
					t.Errorf("unexpected error: %v", err)
				}
			})
		}
		wg.Wait()
		if wins.Load() != 1 || losses.Load() != 9 {
			t.Errorf("wins = %d, losses = %d; want 1 and 9", wins.Load(), losses.Load())
		}
	})

	t.Run("unreachable redis is reported as unavailable", func(t *testing.T) {
		down := NewRedisRefreshStore(redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", MaxRetries: -1, DialTimeout: 200 * time.Millisecond}))
		if err := down.Save(ctx, "h", "u", time.Minute); !errors.Is(err, ErrStoreUnavailable) {
			t.Errorf("Save err = %v, want ErrStoreUnavailable", err)
		}
		if _, err := down.Peek(ctx, "h"); !errors.Is(err, ErrStoreUnavailable) {
			t.Errorf("Peek err = %v, want ErrStoreUnavailable", err)
		}
		if _, err := down.Consume(ctx, "h"); !errors.Is(err, ErrStoreUnavailable) {
			t.Errorf("Consume err = %v, want ErrStoreUnavailable", err)
		}
		if err := down.Revoke(ctx, "h"); !errors.Is(err, ErrStoreUnavailable) {
			t.Errorf("Revoke err = %v, want ErrStoreUnavailable", err)
		}
	})
}
