package enrollment

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"educator/pkg/events"
)

// Repository stores the enrollment copy in PostgreSQL (core_db).
type Repository struct {
	db *pgxpool.Pool
}

// NewRepository returns a Repository backed by db.
func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

// IsEnrolled reports whether Core has seen the user's enrollment in the course.
func (r *Repository) IsEnrolled(ctx context.Context, userID, courseID string) (bool, error) {
	var ok bool
	err := r.db.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM enrollments WHERE user_id = $1 AND course_id = $2)`,
		userID, courseID).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("check enrollment: %w", err)
	}
	return ok, nil
}

// Add inserts the enrollment unless it is already there or the course is known to be
// deleted (a user.enrolled that arrives after course.deleted). It takes the same
// per-course lock as course.DeleteCourse, so with several replicas an enrollment
// handled during a deletion waits for it and is then dropped.
func (r *Repository) Add(ctx context.Context, e events.UserEnrolled) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("insert enrollment: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, e.CourseID); err != nil {
		return fmt.Errorf("lock course: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO enrollments (user_id, course_id, enrolled_at)
		SELECT $1::uuid, $2::uuid, $3::timestamptz
		WHERE NOT EXISTS (SELECT 1 FROM course_cache WHERE course_id = $2::uuid AND deleted_at IS NOT NULL)
		ON CONFLICT (user_id, course_id) DO NOTHING`,
		e.UserID, e.CourseID, e.EnrolledAt)
	if err != nil {
		return fmt.Errorf("insert enrollment: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("insert enrollment: %w", err)
	}
	return nil
}
