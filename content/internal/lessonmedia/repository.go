package lessonmedia

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"educator/content/internal/lesson"
	"educator/content/internal/snapshot"
)

const pgUniqueViolation = "23505"

// Repository stores lesson media links and the media cache in PostgreSQL (content_db).
type Repository struct {
	db *pgxpool.Pool
}

// NewRepository returns a Repository backed by db.
func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

// Attach adds mediaID after the lesson's last media item. The course row is locked
// first, as by every lesson write, so a concurrent lesson or course delete either
// finishes first (lesson.ErrNotFound) or waits for the link.
func (r *Repository) Attach(ctx context.Context, lessonID, mediaID string) (Media, error) {
	var m Media
	err := r.inLessonTx(ctx, lessonID, func(tx pgx.Tx, lid pgtype.UUID) error {
		mid := mustUUID(mediaID)
		_, err := tx.Exec(ctx, `
			INSERT INTO lesson_media (lesson_id, media_id, sort_order)
			VALUES ($1, $2, (SELECT COALESCE(max(sort_order) + 1, 0) FROM lesson_media WHERE lesson_id = $1))`,
			lid, mid)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation {
			return ErrAlreadyAttached
		}
		if err != nil {
			return err
		}
		m, err = scanMedia(tx.QueryRow(ctx, `SELECT `+mediaColumns+` FROM lesson_media lm `+mediaJoin+` WHERE lm.lesson_id = $1 AND lm.media_id = $2`, lid, mid))
		return err
	})
	if err != nil {
		return Media{}, fmt.Errorf("attach media: %w", err)
	}
	return m, nil
}

// Detach removes the link between a lesson and a media item.
func (r *Repository) Detach(ctx context.Context, lessonID, mediaID string) error {
	err := r.inLessonTx(ctx, lessonID, func(tx pgx.Tx, lid pgtype.UUID) error {
		tag, err := tx.Exec(ctx, `DELETE FROM lesson_media WHERE lesson_id = $1 AND media_id = $2`, lid, mustUUID(mediaID))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotAttached
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("detach media: %w", err)
	}
	return nil
}

// Reorder gives each attached item its index in mediaIDs as sort_order.
func (r *Repository) Reorder(ctx context.Context, lessonID string, mediaIDs []string) ([]Media, error) {
	var items []Media
	err := r.inLessonTx(ctx, lessonID, func(tx pgx.Tx, lid pgtype.UUID) error {
		var attached []string
		rows, err := tx.Query(ctx, `SELECT media_id::text FROM lesson_media WHERE lesson_id = $1`, lid)
		if err != nil {
			return err
		}
		if attached, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		requested := normalize(mediaIDs)
		if !sameSet(attached, requested) {
			return ErrListMismatch
		}
		if _, err := tx.Exec(ctx, `
			UPDATE lesson_media lm SET sort_order = o.pos - 1
			FROM unnest($2::uuid[]) WITH ORDINALITY AS o(media_id, pos)
			WHERE lm.lesson_id = $1 AND lm.media_id = o.media_id`, lid, requested); err != nil {
			return err
		}
		// Load keys by the canonical ID, which the path value need not be.
		canonical := lid.String()
		byLesson, err := Load(ctx, tx, []string{canonical}, false)
		items = byLesson[canonical]
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("reorder media: %w", err)
	}
	if items == nil {
		items = []Media{}
	}
	return items, nil
}

// Record upserts an item's final type and status. media.processed is sent once per
// item with a final status, so a redelivery writes the same values again.
func (r *Repository) Record(ctx context.Context, mediaID string, t Type, s Status) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO media_cache (media_id, type, status) VALUES ($1, $2, $3)
		ON CONFLICT (media_id) DO UPDATE SET type = EXCLUDED.type, status = EXCLUDED.status, updated_at = now()`,
		mustUUID(mediaID), t, s)
	if err != nil {
		return fmt.Errorf("record media: %w", err)
	}
	return nil
}

// inLessonTx runs fn in a transaction that holds the lock of the lesson's course. A
// malformed, missing or deleted lesson, or one of a deleted course, is lesson.ErrNotFound.
func (r *Repository) inLessonTx(ctx context.Context, lessonID string, fn func(tx pgx.Tx, lid pgtype.UUID) error) error {
	var lid pgtype.UUID
	if err := lid.Scan(lessonID); err != nil {
		return lesson.ErrNotFound
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := snapshot.LockCourseOfLesson(ctx, tx, lid); errors.Is(err, pgx.ErrNoRows) {
		return lesson.ErrNotFound
	} else if err != nil {
		return err
	}
	if err := fn(tx, lid); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Querier is the part of pgx.Tx and pgxpool.Pool that Load needs.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

const (
	mediaColumns = `lm.media_id::text, COALESCE(mc.type, ''), COALESCE(mc.status, 'processing')`
	mediaJoin    = `LEFT JOIN media_cache mc ON mc.media_id = lm.media_id`
)

// Load returns the media of the given lessons in order, keyed by lesson ID; lessons
// without media have no key. readyOnly leaves out items that are not ready, which
// students never see. Callers pass their transaction so lessons and media come from
// one snapshot.
func Load(ctx context.Context, q Querier, lessonIDs []string, readyOnly bool) (map[string][]Media, error) {
	out := map[string][]Media{}
	if len(lessonIDs) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `
		SELECT lm.lesson_id::text, `+mediaColumns+`
		FROM lesson_media lm `+mediaJoin+`
		WHERE lm.lesson_id = ANY($1::uuid[]) AND (NOT $2 OR mc.status = 'ready')
		ORDER BY lm.lesson_id, lm.sort_order, lm.media_id`, lessonIDs, readyOnly)
	if err != nil {
		return nil, fmt.Errorf("load lesson media: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var lessonID string
		var m Media
		if err := rows.Scan(&lessonID, &m.ID, &m.Type, &m.Status); err != nil {
			return nil, fmt.Errorf("load lesson media: %w", err)
		}
		out[lessonID] = append(out[lessonID], m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("load lesson media: %w", err)
	}
	return out, nil
}

// mustUUID parses an ID the service has already validated. Binding the parsed value
// keeps PostgreSQL's stricter text parser from failing on spellings pgtype accepts.
func mustUUID(id string) pgtype.UUID {
	var u pgtype.UUID
	_ = u.Scan(id)
	return u
}

func scanMedia(row pgx.Row) (Media, error) {
	var m Media
	err := row.Scan(&m.ID, &m.Type, &m.Status)
	return m, err
}

// normalize returns the IDs in PostgreSQL's text form (lowercase, hyphenated), so they
// compare equal to media_id::text. The service has checked that each one parses.
func normalize(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		var u pgtype.UUID
		_ = u.Scan(id)
		v, _ := u.Value()
		s, _ := v.(string)
		out = append(out, s)
	}
	return out
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}
