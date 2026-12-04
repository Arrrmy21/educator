package course

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"educator/pkg/events"
)

// Repository stores the course copy in PostgreSQL (core_db).
type Repository struct {
	db *pgxpool.Pool
}

// NewRepository returns a Repository backed by db.
func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

// Apply stores snap if its version is newer than the stored snapshot of the course. The
// course row and its lesson list change in one transaction.
func (r *Repository) Apply(ctx context.Context, snap events.CoursePublished) (bool, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("apply course snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// The conditional upsert also locks the row, so two snapshots of one course are
	// applied one after the other and the newer one always wins.
	tag, err := tx.Exec(ctx, `
		INSERT INTO course_cache (course_id, title, version) VALUES ($1, $2, $3)
		ON CONFLICT (course_id) DO UPDATE
		SET title = EXCLUDED.title, version = EXCLUDED.version, updated_at = now()
		WHERE course_cache.version < EXCLUDED.version`,
		snap.CourseID, snap.Title, snap.Version)
	if err != nil {
		return false, fmt.Errorf("upsert course: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return false, nil
	}

	if _, err := tx.Exec(ctx, `DELETE FROM course_cache_lessons WHERE course_id = $1`, snap.CourseID); err != nil {
		return false, fmt.Errorf("replace lessons: %w", err)
	}
	ids := make([]string, len(snap.Lessons))
	titles := make([]string, len(snap.Lessons))
	orders := make([]int32, len(snap.Lessons))
	for i, l := range snap.Lessons {
		ids[i], titles[i], orders[i] = l.ID, l.Title, int32(l.SortOrder)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO course_cache_lessons (lesson_id, course_id, title, sort_order)
		SELECT l.id, $1, l.title, l.sort_order
		FROM unnest($2::uuid[], $3::text[], $4::integer[]) AS l (id, title, sort_order)`,
		snap.CourseID, ids, titles, orders)
	if err != nil {
		return false, fmt.Errorf("replace lessons: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("apply course snapshot: %w", err)
	}
	return true, nil
}
