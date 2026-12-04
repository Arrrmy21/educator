package lesson

import (
	"context"
	"fmt"
	"strings"

	"educator/pkg/validation"
)

const (
	maxTitleChars   = 200
	maxContentChars = 100_000
	maxSortOrder    = 1_000_000
)

// Store is the lesson storage the service needs. Lessons that are deleted, or whose
// course is deleted, are invisible to it.
type Store interface {
	// Create adds a draft lesson; a nil sortOrder appends it after the course's last lesson.
	Create(ctx context.Context, courseID, title, content string, sortOrder *int) (Lesson, error)
	Update(ctx context.Context, id, title, content string, sortOrder int, status Status) (Lesson, error)
	Delete(ctx context.Context, id string) error
}

// Service implements lesson management.
type Service struct {
	store Store
}

// NewService returns a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// Create adds a draft lesson to a course. The title is stored trimmed.
func (s *Service) Create(ctx context.Context, courseID, title, content string, sortOrder *int) (Lesson, error) {
	title = strings.TrimSpace(title)
	if err := validate(title, content, sortOrder, false, StatusDraft); err != nil {
		return Lesson{}, err
	}
	l, err := s.store.Create(ctx, courseID, title, content, sortOrder)
	if err != nil {
		return Lesson{}, fmt.Errorf("create lesson: %w", err)
	}
	return l, nil
}

// Update replaces a lesson's title, content, position and status.
func (s *Service) Update(ctx context.Context, id, title, content string, sortOrder *int, status Status) (Lesson, error) {
	title = strings.TrimSpace(title)
	if err := validate(title, content, sortOrder, true, status); err != nil {
		return Lesson{}, err
	}
	l, err := s.store.Update(ctx, id, title, content, *sortOrder, status)
	if err != nil {
		return Lesson{}, fmt.Errorf("update lesson: %w", err)
	}
	return l, nil
}

// Delete soft-deletes a lesson.
func (s *Service) Delete(ctx context.Context, id string) error {
	if err := s.store.Delete(ctx, id); err != nil {
		return fmt.Errorf("delete lesson: %w", err)
	}
	return nil
}

func validate(title, content string, sortOrder *int, sortRequired bool, status Status) error {
	fields := map[string]string{}
	validation.Text(fields, "title", title, true, maxTitleChars)
	validation.Text(fields, "content", content, false, maxContentChars)
	switch {
	case sortOrder == nil:
		if sortRequired {
			fields["sort_order"] = "is required"
		}
	case *sortOrder < 0 || *sortOrder > maxSortOrder:
		fields["sort_order"] = fmt.Sprintf("must be between 0 and %d", maxSortOrder)
	}
	switch status {
	case StatusDraft, StatusPublished:
	case "":
		fields["status"] = "is required"
	default:
		fields["status"] = "must be draft or published"
	}
	if len(fields) > 0 {
		return &validation.Error{Fields: fields}
	}
	return nil
}
