package lesson

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository stores lessons in PostgreSQL (content_db).
type Repository struct {
	db *pgxpool.Pool
}

// NewRepository returns a Repository backed by db.
func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

const lessonColumns = `l.id, l.course_id, l.title, l.content, l.sort_order, l.status, l.created_at, l.updated_at`

// Create inserts a draft lesson into an active course. A nil sortOrder appends it after
// the course's last active lesson, capped at maxSortOrder (a tie there) so the stored
// position always passes validation on a later update.
//
// FOR SHARE locks the course row for the rest of the statement: a concurrent course
// delete either finishes first (the course no longer matches, so ErrCourseNotFound) or
// waits until the lesson is in, never leaving a new lesson under a deleted course.
func (r *Repository) Create(ctx context.Context, courseID, title, content string, sortOrder *int) (Lesson, error) {
	cid, err := parseID(courseID)
	if err != nil {
		return Lesson{}, ErrCourseNotFound
	}
	row := r.db.QueryRow(ctx, `
		WITH c AS (
			SELECT id FROM courses WHERE id = $1 AND deleted_at IS NULL FOR SHARE
		)
		INSERT INTO lessons AS l (course_id, title, content, sort_order)
		SELECT c.id, $2, $3, COALESCE($4::integer,
			(SELECT LEAST(COALESCE(max(sort_order) + 1, 0), $5) FROM lessons WHERE course_id = c.id AND deleted_at IS NULL))
		FROM c
		RETURNING `+lessonColumns,
		cid, title, content, sortOrder, maxSortOrder)
	l, err := scanLesson(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return Lesson{}, ErrCourseNotFound
	}
	if err != nil {
		return Lesson{}, fmt.Errorf("insert lesson: %w", err)
	}
	return l, nil
}

// Update replaces the editable fields of an active lesson of an active course.
func (r *Repository) Update(ctx context.Context, id, title, content string, sortOrder int, status Status) (Lesson, error) {
	lid, err := parseID(id)
	if err != nil {
		return Lesson{}, ErrNotFound
	}
	row := r.db.QueryRow(ctx, `
		UPDATE lessons AS l
		SET title = $2, content = $3, sort_order = $4, status = $5, updated_at = now()
		FROM courses c
		WHERE l.id = $1 AND l.deleted_at IS NULL AND c.id = l.course_id AND c.deleted_at IS NULL
		RETURNING `+lessonColumns,
		lid, title, content, sortOrder, status)
	l, err := scanLesson(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return Lesson{}, ErrNotFound
	}
	if err != nil {
		return Lesson{}, fmt.Errorf("update lesson: %w", err)
	}
	return l, nil
}

// Delete marks an active lesson of an active course as deleted.
func (r *Repository) Delete(ctx context.Context, id string) error {
	lid, err := parseID(id)
	if err != nil {
		return ErrNotFound
	}
	tag, err := r.db.Exec(ctx, `
		UPDATE lessons AS l SET deleted_at = now()
		FROM courses c
		WHERE l.id = $1 AND l.deleted_at IS NULL AND c.id = l.course_id AND c.deleted_at IS NULL`,
		lid)
	if err != nil {
		return fmt.Errorf("delete lesson: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// parseID turns an ID from a URL into a UUID; a malformed one cannot name a row, so
// callers report it as not found without a database round trip.
func parseID(id string) (pgtype.UUID, error) {
	var uid pgtype.UUID
	err := uid.Scan(id)
	return uid, err
}

func scanLesson(row pgx.Row) (Lesson, error) {
	var l Lesson
	err := row.Scan(&l.ID, &l.CourseID, &l.Title, &l.Content, &l.SortOrder, &l.Status, &l.CreatedAt, &l.UpdatedAt)
	return l, err
}
