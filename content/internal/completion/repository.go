package completion

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"educator/pkg/events"
)

// Repository stores completions in PostgreSQL (content_db).
type Repository struct {
	db *pgxpool.Pool
}

// NewRepository returns a Repository backed by db.
func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

// Record inserts the completion unless the user already completed the lesson; the first
// completion time is kept.
func (r *Repository) Record(ctx context.Context, c events.LessonCompleted) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO lesson_completions (user_id, lesson_id, course_id, completed_at)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (user_id, lesson_id) DO NOTHING`,
		c.UserID, c.LessonID, c.CourseID, c.CompletedAt)
	if err != nil {
		return fmt.Errorf("insert lesson completion: %w", err)
	}
	return nil
}
