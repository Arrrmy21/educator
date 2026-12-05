package admin

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"educator/content/internal/course"
	"educator/content/internal/keyset"
	"educator/content/internal/lessonmedia"
)

// Repository reads all non-deleted courses and lessons from PostgreSQL (content_db).
type Repository struct {
	db *pgxpool.Pool
}

// NewRepository returns a Repository backed by db.
func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

const courseColumns = `id, title, description, status, created_at, updated_at`

// List returns up to limit courses in any status, newest first, starting after cursor
// (empty for the first page). next is the cursor of the following page, empty on the
// last one. Paging is by the (created_at, id) keyset, as in the student catalog.
func (r *Repository) List(ctx context.Context, cursor string, limit int) (items []course.Course, next string, err error) {
	where := `deleted_at IS NULL`
	args := []any{limit + 1}
	if cursor != "" {
		createdAt, id, err := keyset.Decode(cursor)
		if err != nil {
			return nil, "", ErrInvalidCursor
		}
		where += ` AND (created_at, id) < ($2, $3)`
		args = append(args, createdAt, id)
	}
	rows, err := r.db.Query(ctx, `
		SELECT `+courseColumns+` FROM courses
		WHERE `+where+`
		ORDER BY created_at DESC, id DESC
		LIMIT $1`, args...)
	if err != nil {
		return nil, "", fmt.Errorf("admin list courses: %w", err)
	}
	items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (course.Course, error) {
		var c course.Course
		err := row.Scan(&c.ID, &c.Title, &c.Description, &c.Status, &c.CreatedAt, &c.UpdatedAt)
		return c, err
	})
	if err != nil {
		return nil, "", fmt.Errorf("admin list courses: %w", err)
	}
	if len(items) > limit {
		items = items[:limit]
		last := items[limit-1]
		next = keyset.Encode(last.CreatedAt, last.ID)
	}
	return items, next, nil
}

// Get returns a non-deleted course with all its non-deleted lessons, ordered by
// sort_order with ties by creation, as students see them, and every lesson's media.
func (r *Repository) Get(ctx context.Context, id string) (Course, error) {
	var uid pgtype.UUID
	if err := uid.Scan(id); err != nil {
		return Course{}, ErrNotFound
	}
	// One snapshot for all queries, so lessons and media belong to the course as read.
	tx, err := r.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return Course{}, fmt.Errorf("admin get course: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var c Course
	err = tx.QueryRow(ctx, `SELECT `+courseColumns+` FROM courses WHERE id = $1 AND deleted_at IS NULL`, uid).
		Scan(&c.ID, &c.Title, &c.Description, &c.Status, &c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Course{}, ErrNotFound
	}
	if err != nil {
		return Course{}, fmt.Errorf("admin get course: %w", err)
	}
	rows, err := tx.Query(ctx, `
		SELECT id, course_id, title, content, sort_order, status, created_at, updated_at
		FROM lessons
		WHERE course_id = $1 AND deleted_at IS NULL
		ORDER BY sort_order, created_at, id`, uid)
	if err != nil {
		return Course{}, fmt.Errorf("admin get course lessons: %w", err)
	}
	c.Lessons, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Lesson, error) {
		var l Lesson
		err := row.Scan(&l.ID, &l.CourseID, &l.Title, &l.Content, &l.SortOrder, &l.Status, &l.CreatedAt, &l.UpdatedAt)
		return l, err
	})
	if err != nil {
		return Course{}, fmt.Errorf("admin get course lessons: %w", err)
	}
	ids := make([]string, 0, len(c.Lessons))
	for _, l := range c.Lessons {
		ids = append(ids, l.ID)
	}
	media, err := lessonmedia.Load(ctx, tx, ids, false)
	if err != nil {
		return Course{}, fmt.Errorf("admin get course: %w", err)
	}
	for i := range c.Lessons {
		c.Lessons[i].Media = media[c.Lessons[i].ID]
	}
	return c, nil
}
