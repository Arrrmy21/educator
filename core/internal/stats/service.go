package stats

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"

	"educator/pkg/page"
	"educator/pkg/validation"
)

// Store reads the figures.
type Store interface {
	// Totals returns the counts of each course in courseIDs (UUIDs), zeros for unknown ones.
	Totals(ctx context.Context, courseIDs []string) ([]CourseTotals, error)
	// Lessons returns a course's published lessons in order with their counts.
	Lessons(ctx context.Context, courseID string) ([]LessonTotals, error)
}

// Service answers the admins' statistics requests.
type Service struct {
	store Store
}

// NewService returns a Service.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// Summaries returns the totals of up to page.MaxLimit courses, in the order asked,
// each once. Core knows only published courses: drafts come back with zeros.
func (s *Service) Summaries(ctx context.Context, courseIDs []string) ([]CourseTotals, error) {
	ids := make([]string, 0, len(courseIDs))
	seen := map[string]bool{}
	for _, raw := range courseIDs {
		id, ok := canonicalUUID(raw)
		if !ok {
			return nil, &validation.Error{Fields: map[string]string{"ids": "must be course UUIDs separated by commas"}}
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	switch {
	case len(ids) == 0:
		return nil, &validation.Error{Fields: map[string]string{"ids": "is required"}}
	case len(ids) > page.MaxLimit:
		return nil, &validation.Error{Fields: map[string]string{"ids": fmt.Sprintf("must list at most %d courses", page.MaxLimit)}}
	}

	totals, err := s.store.Totals(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]CourseTotals, len(totals))
	for _, t := range totals {
		byID[t.CourseID] = t
	}
	out := make([]CourseTotals, 0, len(ids))
	for _, id := range ids {
		t := byID[id]
		t.CourseID = id
		out = append(out, t)
	}
	return out, nil
}

// Course returns one course's totals and per-lesson figures.
func (s *Service) Course(ctx context.Context, rawID string) (CourseStats, error) {
	courseID, ok := canonicalUUID(rawID)
	if !ok {
		return CourseStats{}, &validation.Error{Fields: map[string]string{"id": "must be a UUID"}}
	}
	totals, err := s.store.Totals(ctx, []string{courseID})
	if err != nil {
		return CourseStats{}, err
	}
	lessons, err := s.store.Lessons(ctx, courseID)
	if err != nil {
		return CourseStats{}, err
	}
	st := CourseStats{CourseTotals: CourseTotals{CourseID: courseID}, Lessons: lessons}
	if len(totals) == 1 {
		st.CourseTotals = totals[0]
	}
	return st, nil
}

// canonicalUUID returns s in the form PostgreSQL prints UUIDs in, so the IDs match
// the query's rows, and whether s is a UUID at all.
func canonicalUUID(s string) (string, bool) {
	var u pgtype.UUID
	if err := u.Scan(s); err != nil {
		return "", false
	}
	return u.String(), true
}
