package enrollment

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"educator/pkg/events"
	"educator/pkg/kafka"
	"educator/pkg/outbox"
)

const pgUniqueViolation = "23505"

// Repository stores enrollments in PostgreSQL (content_db).
type Repository struct {
	db *pgxpool.Pool
}

// NewRepository returns a Repository backed by db.
func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

// Create enrolls userID in a published, active course and stores a user.enrolled event
// in the outbox in the same transaction.
//
// FOR SHARE locks the course row until commit, so a concurrent unpublish or delete
// either finishes first (ErrCourseNotFound) or waits until the enrollment is in.
func (r *Repository) Create(ctx context.Context, userID, courseID string) (Enrollment, error) {
	uid, cid, err := parseIDs(userID, courseID)
	if err != nil {
		return Enrollment{}, err
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return Enrollment{}, fmt.Errorf("insert enrollment: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var e Enrollment
	err = tx.QueryRow(ctx, `
		WITH c AS (
			SELECT id FROM courses WHERE id = $2 AND status = 'published' AND deleted_at IS NULL FOR SHARE
		)
		INSERT INTO enrollments (user_id, course_id)
		SELECT $1, c.id FROM c
		RETURNING user_id, course_id, enrolled_at`,
		uid, cid).Scan(&e.UserID, &e.CourseID, &e.EnrolledAt)
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return Enrollment{}, ErrCourseNotFound
	case errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation:
		return Enrollment{}, ErrAlreadyEnrolled
	case err != nil:
		return Enrollment{}, fmt.Errorf("insert enrollment: %w", err)
	}
	// IDs as stored (canonical form), not as they appeared in the URL.
	event := events.UserEnrolled{UserID: e.UserID, CourseID: e.CourseID, EnrolledAt: e.EnrolledAt}
	if err := outbox.Add(ctx, tx, kafka.TopicUserEnrolled, e.UserID, event); err != nil {
		return Enrollment{}, fmt.Errorf("insert enrollment: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Enrollment{}, fmt.Errorf("insert enrollment: %w", err)
	}
	return e, nil
}

// Get returns userID's enrollment in a published, active course, or nil if the user is
// not enrolled.
func (r *Repository) Get(ctx context.Context, userID, courseID string) (*Enrollment, error) {
	uid, cid, err := parseIDs(userID, courseID)
	if err != nil {
		return nil, err
	}
	var enrolledAt pgtype.Timestamptz
	err = r.db.QueryRow(ctx, `
		SELECT e.enrolled_at
		FROM courses c
		LEFT JOIN enrollments e ON e.course_id = c.id AND e.user_id = $1
		WHERE c.id = $2 AND c.status = 'published' AND c.deleted_at IS NULL`,
		uid, cid).Scan(&enrolledAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrCourseNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get enrollment: %w", err)
	}
	if !enrolledAt.Valid {
		return nil, nil
	}
	return &Enrollment{UserID: userID, CourseID: courseID, EnrolledAt: enrolledAt.Time}, nil
}

// Exists reports whether userID is enrolled in courseID, whatever the course's state:
// a deleted or unpublished course is then reported by the content endpoint itself.
func (r *Repository) Exists(ctx context.Context, userID, courseID string) (bool, error) {
	uid, cid, err := parseIDs(userID, courseID)
	if errors.Is(err, ErrCourseNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var exists bool
	err = r.db.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM enrollments WHERE user_id = $1 AND course_id = $2)`,
		uid, cid).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check enrollment: %w", err)
	}
	return exists, nil
}

// Media is visible to students only on a published, active lesson of a published,
// active course, the same rule as the course content endpoint.
const visibleMedia = `
	FROM lesson_media lm
	JOIN lessons l ON l.id = lm.lesson_id AND l.status = 'published' AND l.deleted_at IS NULL
	JOIN courses c ON c.id = l.course_id AND c.status = 'published' AND c.deleted_at IS NULL
	JOIN enrollments e ON e.course_id = c.id`

// ExistsWithMedia reports whether userID is enrolled in courseID and mediaID is attached
// to a lesson of that course that students can see.
func (r *Repository) ExistsWithMedia(ctx context.Context, userID, courseID, mediaID string) (bool, error) {
	uid, cid, err := parseIDs(userID, courseID)
	if errors.Is(err, ErrCourseNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var mid pgtype.UUID
	if err := mid.Scan(mediaID); err != nil {
		return false, nil
	}
	var ok bool
	err = r.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 `+visibleMedia+`
		WHERE lm.media_id = $3 AND c.id = $2 AND e.user_id = $1)`, uid, cid, mid).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("check media enrollment: %w", err)
	}
	return ok, nil
}

// EnrolledWithMedia reports whether userID is enrolled in any course that shows mediaID
// on a lesson students can see.
func (r *Repository) EnrolledWithMedia(ctx context.Context, userID, mediaID string) (bool, error) {
	var uid, mid pgtype.UUID
	if err := uid.Scan(userID); err != nil {
		return false, ErrInvalidUser
	}
	if err := mid.Scan(mediaID); err != nil {
		return false, nil
	}
	var ok bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 `+visibleMedia+`
		WHERE lm.media_id = $2 AND e.user_id = $1)`, uid, mid).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("check media access: %w", err)
	}
	return ok, nil
}

// MediaInCourse reports whether mediaID is attached to a lesson of courseID, in any
// status, as long as neither the lesson nor the course is deleted.
func (r *Repository) MediaInCourse(ctx context.Context, courseID, mediaID string) (bool, error) {
	var cid, mid pgtype.UUID
	if cid.Scan(courseID) != nil || mid.Scan(mediaID) != nil {
		return false, nil
	}
	var ok bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1
		FROM lesson_media lm
		JOIN lessons l ON l.id = lm.lesson_id AND l.deleted_at IS NULL
		JOIN courses c ON c.id = l.course_id AND c.deleted_at IS NULL
		WHERE lm.media_id = $2 AND c.id = $1)`, cid, mid).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("check media in course: %w", err)
	}
	return ok, nil
}

// parseIDs turns the IDs into UUIDs. A malformed course ID comes from a URL and cannot
// name a course; a malformed user ID cannot come from the gateway.
func parseIDs(userID, courseID string) (uid, cid pgtype.UUID, err error) {
	if err := uid.Scan(userID); err != nil {
		return uid, cid, ErrInvalidUser
	}
	if err := cid.Scan(courseID); err != nil {
		return uid, cid, ErrCourseNotFound
	}
	return uid, cid, nil
}
