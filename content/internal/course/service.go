package course

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"educator/pkg/validation"
)

const (
	maxTitleChars       = 200
	maxDescriptionChars = 5000
	// PostgreSQL text cannot store NUL; without this check such input fails as a 500.
	errNUL = "must not contain NUL characters"
)

// Store is the course storage the service needs. Deleted courses are invisible to it:
// Update and Delete return ErrNotFound for them.
type Store interface {
	Create(ctx context.Context, title, description string) (Course, error)
	Update(ctx context.Context, id, title, description string, status Status) (Course, error)
	Delete(ctx context.Context, id string) error
}

// Service implements course management.
type Service struct {
	store Store
}

// NewService returns a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// Create adds a draft course. The title is stored trimmed.
func (s *Service) Create(ctx context.Context, title, description string) (Course, error) {
	title = strings.TrimSpace(title)
	if err := validate(title, description, StatusDraft); err != nil {
		return Course{}, err
	}
	c, err := s.store.Create(ctx, title, description)
	if err != nil {
		return Course{}, fmt.Errorf("create course: %w", err)
	}
	return c, nil
}

// Update replaces a course's title, description and status.
func (s *Service) Update(ctx context.Context, id, title, description string, status Status) (Course, error) {
	title = strings.TrimSpace(title)
	if err := validate(title, description, status); err != nil {
		return Course{}, err
	}
	c, err := s.store.Update(ctx, id, title, description, status)
	if err != nil {
		return Course{}, fmt.Errorf("update course: %w", err)
	}
	return c, nil
}

// Delete soft-deletes a course.
func (s *Service) Delete(ctx context.Context, id string) error {
	if err := s.store.Delete(ctx, id); err != nil {
		return fmt.Errorf("delete course: %w", err)
	}
	return nil
}

func validate(title, description string, status Status) error {
	fields := map[string]string{}
	switch {
	case title == "":
		fields["title"] = "is required"
	case utf8.RuneCountInString(title) > maxTitleChars:
		fields["title"] = fmt.Sprintf("must be at most %d characters", maxTitleChars)
	case strings.ContainsRune(title, 0):
		fields["title"] = errNUL
	}
	switch {
	case utf8.RuneCountInString(description) > maxDescriptionChars:
		fields["description"] = fmt.Sprintf("must be at most %d characters", maxDescriptionChars)
	case strings.ContainsRune(description, 0):
		fields["description"] = errNUL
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
