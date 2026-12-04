package lesson

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"educator/content/internal/snapshot"
	"educator/pkg/events"
	"educator/pkg/kafka"
	"educator/pkg/outbox"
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
// The course row stays locked until commit (snapshot.LockCourse): a concurrent course
// delete either finishes first (ErrCourseNotFound) or waits until the lesson is in,
// never leaving a new lesson under a deleted course. Every lesson write ends with
// snapshot.CoursePublished, which stores a new snapshot if the course is published.
func (r *Repository) Create(ctx context.Context, courseID, title, content string, sortOrder *int) (Lesson, error) {
	cid, err := parseID(courseID)
	if err != nil {
		return Lesson{}, ErrCourseNotFound
	}
	var l Lesson
	err = r.inCourseTx(ctx, func(tx pgx.Tx) (string, error) {
		locked, err := snapshot.LockCourse(ctx, tx, cid)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrCourseNotFound
		}
		if err != nil {
			return "", err
		}
		row := tx.QueryRow(ctx, `
			INSERT INTO lessons AS l (course_id, title, content, sort_order)
			VALUES ($1, $2, $3, COALESCE($4::integer,
				(SELECT LEAST(COALESCE(max(sort_order) + 1, 0), $5) FROM lessons WHERE course_id = $1 AND deleted_at IS NULL)))
			RETURNING `+lessonColumns,
			cid, title, content, sortOrder, maxSortOrder)
		l, err = scanLesson(row)
		return locked, err
	})
	if err != nil {
		return Lesson{}, fmt.Errorf("insert lesson: %w", err)
	}
	return l, nil
}

// inCourseTx runs fn in a transaction; fn locks the course it changes and returns its
// ID, and the course's snapshot is stored before commit.
func (r *Repository) inCourseTx(ctx context.Context, fn func(tx pgx.Tx) (string, error)) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	courseID, err := fn(tx)
	if err != nil {
		return err
	}
	if err := snapshot.CoursePublished(ctx, tx, courseID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Update replaces the editable fields of an active lesson of an active course.
func (r *Repository) Update(ctx context.Context, id, title, content string, sortOrder int, status Status) (Lesson, error) {
	lid, err := parseID(id)
	if err != nil {
		return Lesson{}, ErrNotFound
	}
	var l Lesson
	err = r.inCourseTx(ctx, func(tx pgx.Tx) (string, error) {
		courseID, err := snapshot.LockCourseOfLesson(ctx, tx, lid)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		if err != nil {
			return "", err
		}
		row := tx.QueryRow(ctx, `
			UPDATE lessons AS l
			SET title = $2, content = $3, sort_order = $4, status = $5, updated_at = now()
			WHERE l.id = $1 AND l.deleted_at IS NULL
			RETURNING `+lessonColumns,
			lid, title, content, sortOrder, status)
		l, err = scanLesson(row)
		if errors.Is(err, pgx.ErrNoRows) {
			// Deleted by a transaction that held the course lock before us.
			return "", ErrNotFound
		}
		return courseID, err
	})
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
	err = r.inCourseTx(ctx, func(tx pgx.Tx) (string, error) {
		courseID, err := snapshot.LockCourseOfLesson(ctx, tx, lid)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		if err != nil {
			return "", err
		}
		e := events.LessonDeleted{CourseID: courseID}
		err = tx.QueryRow(ctx, `
			UPDATE lessons SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL
			RETURNING id, deleted_at`, lid).Scan(&e.LessonID, &e.DeletedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			// Deleted by a transaction that held the course lock before us.
			return "", ErrNotFound
		}
		if err != nil {
			return "", err
		}
		// Drafts too: Core may hold progress from before the lesson was unpublished.
		if err := outbox.Add(ctx, tx, kafka.TopicLessonDeleted, courseID, e); err != nil {
			return "", err
		}
		return courseID, nil
	})
	if err != nil {
		return fmt.Errorf("delete lesson: %w", err)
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
