// Package course keeps Core's copy of published course metadata (title and published
// lessons), filled from course.published snapshots, and applies course and lesson
// deletions to it and to the enrollments and progress that refer to them. Content owns courses; Core needs
// the lesson list to accept progress for a course's lessons and to compute completion.
package course

import (
	"context"
	"fmt"

	"educator/pkg/events"
)

// Store keeps the course copy.
type Store interface {
	// Apply replaces the stored snapshot of the course if snap.Version is newer than the
	// stored one, and reports whether it did.
	Apply(ctx context.Context, snap events.CoursePublished) (bool, error)
	DeleteCourse(ctx context.Context, e events.CourseDeleted) error
	DeleteLesson(ctx context.Context, e events.LessonDeleted) error
}

// Service maintains the course copy.
type Service struct {
	store Store
}

// NewService returns a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// HandleCoursePublished is the kafka.Handler body for course.published. A snapshot that
// is not newer than the stored one (redelivered, or overtaken) is ignored.
func (s *Service) HandleCoursePublished(ctx context.Context, _ events.Envelope, snap events.CoursePublished) error {
	if _, err := s.store.Apply(ctx, snap); err != nil {
		return fmt.Errorf("apply course snapshot: %w", err)
	}
	return nil
}

// HandleCourseDeleted is the kafka.Handler body for course.deleted.
func (s *Service) HandleCourseDeleted(ctx context.Context, _ events.Envelope, e events.CourseDeleted) error {
	if err := s.store.DeleteCourse(ctx, e); err != nil {
		return fmt.Errorf("apply course deletion: %w", err)
	}
	return nil
}

// HandleLessonDeleted is the kafka.Handler body for lesson.deleted.
func (s *Service) HandleLessonDeleted(ctx context.Context, _ events.Envelope, e events.LessonDeleted) error {
	if err := s.store.DeleteLesson(ctx, e); err != nil {
		return fmt.Errorf("apply lesson deletion: %w", err)
	}
	return nil
}
