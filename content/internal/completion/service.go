// Package completion records lesson completions reported by Core (lesson.completed),
// which Content keeps for completion stats.
package completion

import (
	"context"
	"fmt"

	"educator/pkg/events"
)

// Store keeps lesson completions.
type Store interface {
	// Record stores a completion; recording the same user and lesson again is a no-op.
	Record(ctx context.Context, c events.LessonCompleted) error
}

// Service handles lesson.completed events.
type Service struct {
	store Store
}

// NewService returns a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// HandleLessonCompleted is the kafka.Handler body for lesson.completed. Redelivered
// events change nothing.
func (s *Service) HandleLessonCompleted(ctx context.Context, _ events.Envelope, c events.LessonCompleted) error {
	if err := s.store.Record(ctx, c); err != nil {
		return fmt.Errorf("record lesson completion: %w", err)
	}
	return nil
}
