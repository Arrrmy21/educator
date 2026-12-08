// Package presence tracks which students were active recently and counts them.
//
// Activity is reported by the token check every authenticated request passes
// through, so a student watching a video stays online without any client heartbeat.
package presence

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// ErrUnavailable means the presence store (Redis) cannot be reached.
var ErrUnavailable = errors.New("presence store unavailable")

// Store keeps the time each student was last seen.
type Store interface {
	// Touch records that userID was active at the given time.
	Touch(ctx context.Context, userID string, at time.Time) error
	// Count drops entries last seen before since and returns how many remain.
	Count(ctx context.Context, since time.Time) (int, error)
}

// Options tunes the Service.
type Options struct {
	// Window is how long after their last request a student counts as online.
	Window time.Duration
	// TouchInterval is the least time between two writes for one user: the token
	// check runs for every request, including each video segment.
	TouchInterval time.Duration
	// CountTTL is how long a count is reused, so the public endpoint costs at most
	// one store call per CountTTL however many clients poll it.
	CountTTL time.Duration
	// QueueSize bounds the writes waiting for the store; more are dropped.
	QueueSize int
}

type touch struct {
	userID string
	at     time.Time
}

// Service records activity in the background and serves the online count.
type Service struct {
	store Store
	opts  Options
	log   *slog.Logger
	now   func() time.Time
	queue chan touch

	mu        sync.Mutex
	lastTouch map[string]time.Time
	lastSweep time.Time

	countMu   sync.Mutex
	count     int
	countedAt time.Time
	counted   bool
}

// NewService returns a Service. Call Run to start writing activity to the store.
func NewService(store Store, opts Options, log *slog.Logger) (*Service, error) {
	if opts.Window <= 0 || opts.TouchInterval <= 0 || opts.CountTTL < 0 || opts.QueueSize <= 0 {
		return nil, errors.New("presence: window, touch interval and queue size must be positive")
	}
	if opts.TouchInterval >= opts.Window {
		// Otherwise an active student could drop out between two writes.
		return nil, errors.New("presence: touch interval must be shorter than the window")
	}
	return &Service{
		store:     store,
		opts:      opts,
		log:       log,
		now:       time.Now,
		queue:     make(chan touch, opts.QueueSize),
		lastTouch: map[string]time.Time{},
	}, nil
}

// Seen notes that a student made a request. It never blocks the caller: the write
// happens in Run, and is skipped when the user was written recently or the queue is full.
func (s *Service) Seen(userID string) {
	now := s.now()
	if !s.claim(userID, now) {
		return
	}
	select {
	case s.queue <- touch{userID: userID, at: now}:
	default:
	}
}

// claim reports whether userID is due for a write and, if so, marks it written.
func (s *Service) claim(userID string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.Sub(s.lastSweep) >= s.opts.TouchInterval {
		for id, at := range s.lastTouch {
			if now.Sub(at) >= s.opts.TouchInterval {
				delete(s.lastTouch, id)
			}
		}
		s.lastSweep = now
	}
	if at, ok := s.lastTouch[userID]; ok && now.Sub(at) < s.opts.TouchInterval {
		return false
	}
	s.lastTouch[userID] = now
	return true
}

// Run writes queued activity to the store until ctx is done.
func (s *Service) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case t := <-s.queue:
			// Debug only: with Redis down this would fire for every active student,
			// and the readiness check already reports Redis.
			if err := s.store.Touch(ctx, t.userID, t.at); err != nil {
				s.log.DebugContext(ctx, "presence: activity not recorded", "error", err)
			}
		}
	}
}

// Online returns the number of students seen within the window.
func (s *Service) Online(ctx context.Context) (int, error) {
	// Held across the store call, so concurrent callers share one lookup.
	s.countMu.Lock()
	defer s.countMu.Unlock()
	now := s.now()
	if s.counted && now.Sub(s.countedAt) < s.opts.CountTTL {
		return s.count, nil
	}
	n, err := s.store.Count(ctx, now.Add(-s.opts.Window))
	if err != nil {
		return 0, fmt.Errorf("count online students: %w", err)
	}
	s.count, s.countedAt, s.counted = n, now, true
	return n, nil
}
