package presence

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"
)

type fakeStore struct {
	mu       sync.Mutex
	touches  []touch
	touched  chan struct{}
	counts   int
	countN   int
	countErr error
	since    time.Time
}

func newFakeStore() *fakeStore { return &fakeStore{touched: make(chan struct{}, 100)} }

func (f *fakeStore) Touch(_ context.Context, userID string, at time.Time) error {
	f.mu.Lock()
	f.touches = append(f.touches, touch{userID: userID, at: at})
	f.mu.Unlock()
	f.touched <- struct{}{}
	return nil
}

func (f *fakeStore) Count(_ context.Context, since time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.counts++
	f.since = since
	return f.countN, f.countErr
}

var testOpts = Options{Window: 5 * time.Minute, TouchInterval: time.Minute, CountTTL: 10 * time.Second, QueueSize: 10}

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTestService(t *testing.T, store Store, opts Options) (*Service, *clock) {
	t.Helper()
	svc, err := NewService(store, opts, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	c := &clock{t: time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)}
	svc.now = c.now
	return svc, c
}

func TestNewServiceRejectsBadOptions(t *testing.T) {
	tests := []struct {
		name string
		opts Options
	}{
		{name: "zero window", opts: Options{TouchInterval: time.Second, QueueSize: 1}},
		{name: "zero touch interval", opts: Options{Window: time.Minute, QueueSize: 1}},
		{name: "zero queue", opts: Options{Window: time.Minute, TouchInterval: time.Second}},
		{name: "interval not below window", opts: Options{Window: time.Minute, TouchInterval: time.Minute, QueueSize: 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := NewService(newFakeStore(), tt.opts, slog.Default()); err == nil {
				t.Error("want an error")
			}
		})
	}
}

// queued drains the queue without Run, so the test sees exactly what Seen enqueued.
func queued(svc *Service) []string {
	var ids []string
	for {
		select {
		case t := <-svc.queue:
			ids = append(ids, t.userID)
		default:
			return ids
		}
	}
}

func TestSeenThrottlesPerUser(t *testing.T) {
	tests := []struct {
		name  string
		steps func(svc *Service, c *clock)
		want  []string
	}{
		{
			name:  "first request is written",
			steps: func(svc *Service, _ *clock) { svc.Seen("a") },
			want:  []string{"a"},
		},
		{
			name: "repeat within the interval is skipped",
			steps: func(svc *Service, c *clock) {
				svc.Seen("a")
				c.advance(59 * time.Second)
				svc.Seen("a")
			},
			want: []string{"a"},
		},
		{
			name: "repeat after the interval is written",
			steps: func(svc *Service, c *clock) {
				svc.Seen("a")
				c.advance(time.Minute)
				svc.Seen("a")
			},
			want: []string{"a", "a"},
		},
		{
			name: "users are throttled separately",
			steps: func(svc *Service, _ *clock) {
				svc.Seen("a")
				svc.Seen("b")
				svc.Seen("a")
			},
			want: []string{"a", "b"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, c := newTestService(t, newFakeStore(), testOpts)
			tt.steps(svc, c)
			got := queued(svc)
			if len(got) != len(tt.want) {
				t.Fatalf("queued = %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("queued = %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func TestSeenDoesNotBlockWhenQueueIsFull(t *testing.T) {
	opts := testOpts
	opts.QueueSize = 1
	svc, _ := newTestService(t, newFakeStore(), opts)
	svc.Seen("a")
	svc.Seen("b") // dropped, must not block
	if got := queued(svc); len(got) != 1 || got[0] != "a" {
		t.Errorf("queued = %v, want [a]", got)
	}
}

func TestSeenForgetsIdleUsers(t *testing.T) {
	svc, c := newTestService(t, newFakeStore(), testOpts)
	svc.Seen("a")
	c.advance(2 * time.Minute)
	svc.Seen("b")
	if _, ok := svc.lastTouch["a"]; ok {
		t.Error("idle user a still tracked after the sweep")
	}
}

func TestRunWritesQueuedActivity(t *testing.T) {
	store := newFakeStore()
	svc, c := newTestService(t, store, testOpts)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { svc.Run(ctx); close(done) }()

	svc.Seen("a")
	select {
	case <-store.touched:
	case <-time.After(5 * time.Second):
		t.Fatal("activity not written")
	}
	cancel()
	<-done

	if len(store.touches) != 1 || store.touches[0].userID != "a" || !store.touches[0].at.Equal(c.t) {
		t.Errorf("touches = %+v", store.touches)
	}
}

func TestOnline(t *testing.T) {
	store := newFakeStore()
	store.countN = 3
	svc, c := newTestService(t, store, testOpts)
	ctx := context.Background()

	n, err := svc.Online(ctx)
	if err != nil || n != 3 {
		t.Fatalf("Online = %d, %v; want 3", n, err)
	}
	if want := c.t.Add(-5 * time.Minute); !store.since.Equal(want) {
		t.Errorf("since = %v, want %v", store.since, want)
	}

	store.countN = 4
	c.advance(9 * time.Second)
	if n, _ := svc.Online(ctx); n != 3 || store.counts != 1 {
		t.Errorf("within TTL: Online = %d after %d store calls, want the cached 3 after 1", n, store.counts)
	}

	c.advance(time.Second)
	if n, _ := svc.Online(ctx); n != 4 || store.counts != 2 {
		t.Errorf("after TTL: Online = %d after %d store calls, want 4 after 2", n, store.counts)
	}
}

func TestOnlineErrorIsNotCached(t *testing.T) {
	store := newFakeStore()
	store.countErr = ErrUnavailable
	svc, _ := newTestService(t, store, testOpts)
	ctx := context.Background()

	if _, err := svc.Online(ctx); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
	store.countErr, store.countN = nil, 2
	if n, err := svc.Online(ctx); err != nil || n != 2 {
		t.Errorf("after recovery: Online = %d, %v; want 2", n, err)
	}
}
