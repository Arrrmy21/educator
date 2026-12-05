package lessonmedia

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"

	"educator/pkg/events"
	"educator/pkg/validation"
)

// maxMedia bounds a reorder request; a lesson has a handful of media items.
const maxMedia = 1000

// Store is the lesson media storage the service needs. Lessons that are deleted, or
// whose course is deleted, are invisible to it (lesson.ErrNotFound).
type Store interface {
	// Attach adds mediaID after the lesson's last media item.
	Attach(ctx context.Context, lessonID, mediaID string) (Media, error)
	Detach(ctx context.Context, lessonID, mediaID string) error
	// Reorder sets the order of the lesson's media to mediaIDs, which must list exactly
	// the attached items (ErrListMismatch otherwise), and returns them in that order.
	Reorder(ctx context.Context, lessonID string, mediaIDs []string) ([]Media, error)
	// Record stores an item's final type and status; recording it again is a no-op.
	Record(ctx context.Context, mediaID string, t Type, s Status) error
}

// Service implements lesson media links.
type Service struct {
	store Store
}

// NewService returns a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store}
}

// Attach links an uploaded media item to a lesson. Content cannot ask Media whether
// the ID exists; an unknown one stays processing and is never shown to students.
func (s *Service) Attach(ctx context.Context, lessonID, mediaID string) (Media, error) {
	if err := validateID("media_id", mediaID); err != nil {
		return Media{}, err
	}
	m, err := s.store.Attach(ctx, lessonID, mediaID)
	if err != nil {
		return Media{}, fmt.Errorf("attach media: %w", err)
	}
	return m, nil
}

// Detach removes a media item from a lesson. The file stays in Media.
func (s *Service) Detach(ctx context.Context, lessonID, mediaID string) error {
	if !isUUID(mediaID) {
		return fmt.Errorf("detach media: %w", ErrNotAttached)
	}
	if err := s.store.Detach(ctx, lessonID, mediaID); err != nil {
		return fmt.Errorf("detach media: %w", err)
	}
	return nil
}

// Reorder sets the order of a lesson's media items.
func (s *Service) Reorder(ctx context.Context, lessonID string, mediaIDs []string) ([]Media, error) {
	if mediaIDs == nil {
		return nil, &validation.Error{Fields: map[string]string{"media_ids": "is required"}}
	}
	if len(mediaIDs) > maxMedia {
		return nil, &validation.Error{Fields: map[string]string{"media_ids": fmt.Sprintf("must have at most %d items", maxMedia)}}
	}
	seen := make(map[string]bool, len(mediaIDs))
	for _, id := range mediaIDs {
		if err := validateID("media_ids", id); err != nil {
			return nil, err
		}
		if seen[id] {
			return nil, &validation.Error{Fields: map[string]string{"media_ids": "must not repeat an item"}}
		}
		seen[id] = true
	}
	items, err := s.store.Reorder(ctx, lessonID, mediaIDs)
	if err != nil {
		return nil, fmt.Errorf("reorder media: %w", err)
	}
	return items, nil
}

// HandleMediaProcessed is the kafka.Handler body for media.processed. Redelivered
// events change nothing; an invalid payload fails and ends in the dead-letter topic.
func (s *Service) HandleMediaProcessed(ctx context.Context, _ events.Envelope, e events.MediaProcessed) error {
	if !isUUID(e.MediaID) {
		return fmt.Errorf("media.processed: invalid media_id %q", e.MediaID)
	}
	t, st := Type(e.Type), Status(e.Status)
	if t != TypeVideo && t != TypeImage {
		return fmt.Errorf("media.processed: unknown type %q", e.Type)
	}
	if st != StatusReady && st != StatusFailed {
		return fmt.Errorf("media.processed: status %q is not final", e.Status)
	}
	if err := s.store.Record(ctx, e.MediaID, t, st); err != nil {
		return fmt.Errorf("record media status: %w", err)
	}
	return nil
}

func validateID(field, id string) error {
	if id == "" {
		return &validation.Error{Fields: map[string]string{field: "is required"}}
	}
	if !isUUID(id) {
		return &validation.Error{Fields: map[string]string{field: "must be a UUID"}}
	}
	return nil
}

func isUUID(s string) bool {
	var u pgtype.UUID
	return u.Scan(s) == nil
}
