package enrollment

import (
	"context"
	"fmt"
)

// Store is the enrollment storage the service needs.
type Store interface {
	// Create enrolls a user in a published course.
	Create(ctx context.Context, userID, courseID string) (Enrollment, error)
	// Get returns the user's enrollment in a published course, nil if not enrolled.
	Get(ctx context.Context, userID, courseID string) (*Enrollment, error)
	// Exists reports whether the user is enrolled in the course.
	Exists(ctx context.Context, userID, courseID string) (bool, error)
}

// Service implements enrollment.
type Service struct {
	store Store
}

// NewService returns a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// Enroll enrolls userID in a published course; enrolling twice is ErrAlreadyEnrolled.
func (s *Service) Enroll(ctx context.Context, userID, courseID string) (Enrollment, error) {
	e, err := s.store.Create(ctx, userID, courseID)
	if err != nil {
		return Enrollment{}, fmt.Errorf("enroll: %w", err)
	}
	return e, nil
}

// Status returns userID's enrollment in a published course, nil if not enrolled.
func (s *Service) Status(ctx context.Context, userID, courseID string) (*Enrollment, error) {
	e, err := s.store.Get(ctx, userID, courseID)
	if err != nil {
		return nil, fmt.Errorf("enrollment status: %w", err)
	}
	return e, nil
}

// IsEnrolled answers the gateway's enrollment check.
func (s *Service) IsEnrolled(ctx context.Context, userID, courseID string) (bool, error) {
	ok, err := s.store.Exists(ctx, userID, courseID)
	if err != nil {
		return false, fmt.Errorf("enrollment check: %w", err)
	}
	return ok, nil
}
