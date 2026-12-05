package catalog

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"educator/content/internal/keyset"
	"educator/content/internal/lessonmedia"
)

// Repository reads published courses and lessons from PostgreSQL (content_db).
type Repository struct {
	db *pgxpool.Pool
}

// NewRepository returns a Repository backed by db.
func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

// List returns up to limit published courses, newest first, starting after cursor (empty
// for the first page). next is the cursor of the following page, empty on the last one.
//
// Paging is by the (created_at, id) keyset, so a course published or deleted between
// requests neither repeats nor shifts the rest of the list.
func (r *Repository) List(ctx context.Context, cursor string, limit int) (items []Summary, next string, err error) {
	where := `status = 'published' AND deleted_at IS NULL`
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
		SELECT id, title, description, created_at FROM courses
		WHERE `+where+`
		ORDER BY created_at DESC, id DESC
		LIMIT $1`, args...)
	if err != nil {
		return nil, "", fmt.Errorf("list courses: %w", err)
	}
	items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Summary, error) {
		var s Summary
		err := row.Scan(&s.ID, &s.Title, &s.Description, &s.CreatedAt)
		return s, err
	})
	if err != nil {
		return nil, "", fmt.Errorf("list courses: %w", err)
	}
	if len(items) > limit {
		items = items[:limit]
		last := items[limit-1]
		next = keyset.Encode(last.CreatedAt, last.ID)
	}
	return items, next, nil
}

// Get returns a published course with its published lessons, ordered by sort_order with
// ties by creation. Lesson bodies and ready media are loaded only withContent, so a
// preview does not read them.
func (r *Repository) Get(ctx context.Context, id string, withContent bool) (Course, error) {
	var uid pgtype.UUID
	if err := uid.Scan(id); err != nil {
		return Course{}, ErrNotFound
	}
	// One snapshot, so the lessons belong to the course and the media to the lessons as read.
	tx, err := r.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return Course{}, fmt.Errorf("get course: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := tx.Query(ctx, `
		SELECT c.id, c.title, c.description,
		       l.id, l.title, CASE WHEN $2 THEN l.content ELSE '' END, l.sort_order
		FROM courses c
		LEFT JOIN lessons l
		       ON l.course_id = c.id AND l.status = 'published' AND l.deleted_at IS NULL
		WHERE c.id = $1 AND c.status = 'published' AND c.deleted_at IS NULL
		ORDER BY l.sort_order, l.created_at, l.id`,
		uid, withContent)
	if err != nil {
		return Course{}, fmt.Errorf("get course: %w", err)
	}
	defer rows.Close()

	var c Course
	found := false
	for rows.Next() {
		var (
			lessonID, title, content *string
			sortOrder                *int
		)
		if err := rows.Scan(&c.ID, &c.Title, &c.Description, &lessonID, &title, &content, &sortOrder); err != nil {
			return Course{}, fmt.Errorf("get course: %w", err)
		}
		found = true
		if lessonID != nil { // nil for the single row of a course without lessons
			c.Lessons = append(c.Lessons, Lesson{ID: *lessonID, Title: *title, Content: *content, SortOrder: *sortOrder})
		}
	}
	if err := rows.Err(); err != nil {
		return Course{}, fmt.Errorf("get course: %w", err)
	}
	if !found {
		return Course{}, ErrNotFound
	}
	if !withContent {
		return c, nil
	}
	ids := make([]string, 0, len(c.Lessons))
	for _, l := range c.Lessons {
		ids = append(ids, l.ID)
	}
	media, err := lessonmedia.Load(ctx, tx, ids, true)
	if err != nil {
		return Course{}, fmt.Errorf("get course: %w", err)
	}
	for i := range c.Lessons {
		c.Lessons[i].Media = media[c.Lessons[i].ID]
	}
	return c, nil
}
