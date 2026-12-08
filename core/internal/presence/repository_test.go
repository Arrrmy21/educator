package presence

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/testcontainers/testcontainers-go"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"
)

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

func TestRedisStore(t *testing.T) {
	rdb := startRedis(t)
	store := NewRedisStore(rdb, 5*time.Minute)
	ctx := context.Background()
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

	for id, at := range map[string]time.Time{
		"old":      now.Add(-6 * time.Minute),
		"boundary": now.Add(-5 * time.Minute),
		"recent":   now.Add(-time.Minute),
	} {
		if err := store.Touch(ctx, id, at); err != nil {
			t.Fatal(err)
		}
	}
	// A second touch moves the user forward instead of adding a member.
	if err := store.Touch(ctx, "recent", now); err != nil {
		t.Fatal(err)
	}
	if ttl := rdb.TTL(ctx, onlineKey).Val(); ttl <= 0 || ttl > 5*time.Minute {
		t.Errorf("key TTL = %v, want (0, 5m]", ttl)
	}

	n, err := store.Count(ctx, now.Add(-5*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("Count = %d, want 2 (boundary and recent)", n)
	}
	members := rdb.ZRange(ctx, onlineKey, 0, -1).Val()
	if len(members) != 2 || members[0] != "boundary" || members[1] != "recent" {
		t.Errorf("members after Count = %v, want the old entry removed", members)
	}

	n, err = store.Count(ctx, now.Add(time.Second))
	if err != nil || n != 0 {
		t.Errorf("Count after everyone left = %d, %v; want 0", n, err)
	}
}

func TestRedisStoreUnavailable(t *testing.T) {
	rdb := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 100 * time.Millisecond, MaxRetries: -1})
	t.Cleanup(func() { _ = rdb.Close() })
	store := NewRedisStore(rdb, time.Minute)
	ctx := context.Background()

	if err := store.Touch(ctx, "a", time.Now()); !errors.Is(err, ErrUnavailable) {
		t.Errorf("Touch err = %v, want ErrUnavailable", err)
	}
	if _, err := store.Count(ctx, time.Now()); !errors.Is(err, ErrUnavailable) {
		t.Errorf("Count err = %v, want ErrUnavailable", err)
	}
}
