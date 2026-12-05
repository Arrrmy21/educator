package admin

import (
	"context"
	"fmt"

	"educator/content/internal/course"
	"educator/pkg/page"
)

// Store is the course storage the service needs. Deleted courses and lessons are
// invisible to it; drafts are not.
type Store interface {
	// List returns a page of courses after cursor and the cursor of the next page ("" if none).
	List(ctx context.Context, cursor string, limit int) ([]course.Course, string, error)
	// Get returns a course with its lessons and their bodies.
	Get(ctx context.Context, id string) (Course, error)
}

// Service implements the admin read API. The caller must already have checked the role.
type Service struct {
	store Store
}

// NewService returns a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// List returns one page of courses in any status, newest first.
func (s *Service) List(ctx context.Context, req page.Request) ([]course.Course, string, error) {
	items, next, err := s.store.List(ctx, req.Cursor, req.Limit)
	if err != nil {
		return nil, "", fmt.Errorf("admin list courses: %w", err)
	}
	return items, next, nil
}

// Get returns a course with all its lessons, drafts included.
func (s *Service) Get(ctx context.Context, id string) (Course, error) {
	c, err := s.store.Get(ctx, id)
	if err != nil {
		return Course{}, fmt.Errorf("admin get course: %w", err)
	}
	return c, nil
}
