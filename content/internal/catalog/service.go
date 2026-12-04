package catalog

import (
	"context"
	"fmt"

	"educator/pkg/page"
)

// Store is the read-only course storage the service needs. Only published courses and
// published lessons are visible to it.
type Store interface {
	// List returns a page of courses after cursor and the cursor of the next page ("" if none).
	List(ctx context.Context, cursor string, limit int) ([]Summary, string, error)
	// Get returns a course and its lessons; lesson bodies only withContent.
	Get(ctx context.Context, id string, withContent bool) (Course, error)
}

// Service implements the student course catalog.
type Service struct {
	store Store
}

// NewService returns a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// List returns one page of published courses, newest first.
func (s *Service) List(ctx context.Context, req page.Request) ([]Summary, string, error) {
	items, next, err := s.store.List(ctx, req.Cursor, req.Limit)
	if err != nil {
		return nil, "", fmt.Errorf("list courses: %w", err)
	}
	return items, next, nil
}

// Preview returns a published course with its lesson titles, without lesson bodies.
func (s *Service) Preview(ctx context.Context, id string) (Course, error) {
	c, err := s.store.Get(ctx, id, false)
	if err != nil {
		return Course{}, fmt.Errorf("preview course: %w", err)
	}
	return c, nil
}

// Content returns a published course with its full lessons. The caller must already
// have checked enrollment.
func (s *Service) Content(ctx context.Context, id string) (Course, error) {
	c, err := s.store.Get(ctx, id, true)
	if err != nil {
		return Course{}, fmt.Errorf("course content: %w", err)
	}
	return c, nil
}
