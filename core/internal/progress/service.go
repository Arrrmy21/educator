package progress

import (
	"context"
	"fmt"

	"educator/pkg/page"
	"educator/pkg/validation"
)

// Lessons finds the course of a published lesson (Core's course copy).
type Lessons interface {
	// CourseOfLesson returns the course ID of a published lesson, or
	// course.ErrLessonNotFound.
	CourseOfLesson(ctx context.Context, lessonID string) (string, error)
}

// Enrollments answers enrollment questions (Core's enrollment copy).
type Enrollments interface {
	IsEnrolled(ctx context.Context, userID, courseID string) (bool, error)
}

// Store keeps progress records.
type Store interface {
	// Record upserts a user's progress on a lesson; a completed lesson stays completed.
	// The first completion stores a lesson.completed event in the same transaction.
	Record(ctx context.Context, userID, lessonID, courseID string, status Status) (Progress, error)
	// ListCourses returns a page of the user's enrolled courses, newest enrollment first,
	// with lesson progress, and the cursor of the next page ("" if none).
	ListCourses(ctx context.Context, userID, cursor string, limit int) ([]CourseProgress, string, error)
	// GetCourse returns the user's progress in one enrolled course, or ErrNotEnrolled.
	GetCourse(ctx context.Context, userID, courseID string) (CourseProgress, error)
}

// Service implements progress tracking.
type Service struct {
	lessons     Lessons
	enrollments Enrollments
	store       Store
}

// NewService returns a Service.
func NewService(lessons Lessons, enrollments Enrollments, store Store) *Service {
	return &Service{lessons: lessons, enrollments: enrollments, store: store}
}

// Record marks a lesson as started or completed for userID. The lesson must be a
// published lesson of a course the user is enrolled in. Repeating a request changes
// nothing, and a completed lesson is never set back to started.
func (s *Service) Record(ctx context.Context, userID, lessonID string, status Status) (Progress, error) {
	fields := map[string]string{}
	if lessonID == "" {
		fields["lesson_id"] = "is required"
	}
	switch status {
	case StatusStarted, StatusCompleted:
	case "":
		fields["status"] = "is required"
	default:
		fields["status"] = "must be started or completed"
	}
	if len(fields) > 0 {
		return Progress{}, &validation.Error{Fields: fields}
	}

	courseID, err := s.lessons.CourseOfLesson(ctx, lessonID)
	if err != nil {
		return Progress{}, fmt.Errorf("record progress: %w", err)
	}
	enrolled, err := s.enrollments.IsEnrolled(ctx, userID, courseID)
	if err != nil {
		return Progress{}, fmt.Errorf("record progress: %w", err)
	}
	if !enrolled {
		return Progress{}, ErrNotEnrolled
	}
	p, err := s.store.Record(ctx, userID, lessonID, courseID, status)
	if err != nil {
		return Progress{}, fmt.Errorf("record progress: %w", err)
	}
	return p, nil
}

// List returns one page of the user's enrolled courses with lesson progress.
func (s *Service) List(ctx context.Context, userID string, req page.Request) ([]CourseProgress, string, error) {
	items, next, err := s.store.ListCourses(ctx, userID, req.Cursor, req.Limit)
	if err != nil {
		return nil, "", fmt.Errorf("list progress: %w", err)
	}
	return items, next, nil
}

// Course returns the user's progress in one enrolled course. Core learns of
// enrollments from events, so right after enrolling it may still be ErrNotEnrolled.
func (s *Service) Course(ctx context.Context, userID, courseID string) (CourseProgress, error) {
	c, err := s.store.GetCourse(ctx, userID, courseID)
	if err != nil {
		return CourseProgress{}, fmt.Errorf("get course progress: %w", err)
	}
	return c, nil
}
