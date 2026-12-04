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

// Add inserts the enrollment unless it is already there.
func (r *Repository) Add(ctx context.Context, e events.UserEnrolled) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO enrollments (user_id, course_id, enrolled_at) VALUES ($1, $2, $3)
		ON CONFLICT (user_id, course_id) DO NOTHING`,
		e.UserID, e.CourseID, e.EnrolledAt)
	if err != nil {
		return fmt.Errorf("insert enrollment: %w", err)
	}
	return nil
}
