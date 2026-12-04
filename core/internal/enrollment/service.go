// Package enrollment keeps Core's copy of course enrollments, filled from user.enrolled
// events. Content owns enrollment; Core needs it to accept progress only for courses the
// user is enrolled in.
package enrollment

import (
	"context"
	"fmt"

	"educator/pkg/events"
)

// Store keeps the enrollment copy.
type Store interface {
	// Add records an enrollment; adding it again is a no-op.
	Add(ctx context.Context, e events.UserEnrolled) error
}

// Service maintains the enrollment copy.
type Service struct {
	store Store
}

// NewService returns a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// HandleUserEnrolled is the kafka.Handler body for user.enrolled. Redelivered events
// change nothing.
func (s *Service) HandleUserEnrolled(ctx context.Context, _ events.Envelope, e events.UserEnrolled) error {
	if err := s.store.Add(ctx, e); err != nil {
		return fmt.Errorf("record enrollment: %w", err)
	}
	return nil
}
