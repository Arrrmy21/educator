package enrollment

import (
	"context"
	"fmt"

	"educator/pkg/identity"
)

// Store is the enrollment storage the service needs.
type Store interface {
	// Create enrolls a user in a published course.
	Create(ctx context.Context, userID, courseID string) (Enrollment, error)
	// Get returns the user's enrollment in a published course, nil if not enrolled.
	Get(ctx context.Context, userID, courseID string) (*Enrollment, error)
	// Exists reports whether the user is enrolled in the course.
	Exists(ctx context.Context, userID, courseID string) (bool, error)
	// ExistsWithMedia is Exists, and also requires mediaID on a lesson of the course
	// that students can see.
	ExistsWithMedia(ctx context.Context, userID, courseID, mediaID string) (bool, error)
	// EnrolledWithMedia reports whether the user is enrolled in any course that shows
	// mediaID on a lesson students can see.
	EnrolledWithMedia(ctx context.Context, userID, mediaID string) (bool, error)
	// MediaInCourse reports whether mediaID is attached to a lesson of courseID that is
	// not deleted, whatever the lesson's or course's status.
	MediaInCourse(ctx context.Context, courseID, mediaID string) (bool, error)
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

// CanStream answers the gateway's check for an HLS file: the user must be enrolled in
// the course, and the media must belong to it, so enrollment in one course does not
// unlock another course's videos. Admins preview videos in the lesson editor, so for
// them the media only has to be attached to a lesson of the course, drafts included.
func (s *Service) CanStream(ctx context.Context, userID, role, courseID, mediaID string) (bool, error) {
	var (
		ok  bool
		err error
	)
	if role == identity.RoleAdmin {
		ok, err = s.store.MediaInCourse(ctx, courseID, mediaID)
	} else {
		ok, err = s.store.ExistsWithMedia(ctx, userID, courseID, mediaID)
	}
	if err != nil {
		return false, fmt.Errorf("stream check: %w", err)
	}
	return ok, nil
}

// CanViewMedia answers the gateway's check for a media item's thumbnail or image, whose
// URL names no course: admins may view any item (they attach and preview them), other
// users only one shown in a course they are enrolled in.
func (s *Service) CanViewMedia(ctx context.Context, userID, role, mediaID string) (bool, error) {
	if role == identity.RoleAdmin {
		return true, nil
	}
	ok, err := s.store.EnrolledWithMedia(ctx, userID, mediaID)
	if err != nil {
		return false, fmt.Errorf("media access check: %w", err)
	}
	return ok, nil
}
