package course

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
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

// ErrLessonNotFound is returned for a lesson that is not in any cached snapshot.
var ErrLessonNotFound = errors.New("lesson not found")

const pgInvalidTextRepresentation = "22P02"

// CourseOfLesson returns the course of a lesson in the cached snapshots, which hold the
// published lessons of each course's last published snapshot. A course moved back to
// draft keeps its last snapshot (ADR-0005), so its lessons are still found. It returns
// ErrLessonNotFound for any other lesson and for an ID that is not a UUID.
func (r *Repository) CourseOfLesson(ctx context.Context, lessonID string) (string, error) {
	var courseID string
	err := r.db.QueryRow(ctx, `SELECT course_id FROM course_cache_lessons WHERE lesson_id = $1`, lessonID).Scan(&courseID)
	var pgErr *pgconn.PgError
	if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == pgInvalidTextRepresentation) {
		return "", ErrLessonNotFound
	}
	if err != nil {
		return "", fmt.Errorf("find course of lesson: %w", err)
	}
	return courseID, nil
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
		WHERE course_cache.version < EXCLUDED.version AND course_cache.deleted_at IS NULL`,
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
		FROM unnest($2::uuid[], $3::text[], $4::integer[]) AS l (id, title, sort_order)
		WHERE NOT EXISTS (SELECT 1 FROM course_cache_deleted_lessons d WHERE d.lesson_id = l.id)`,
		snap.CourseID, ids, titles, orders)
	if err != nil {
		return false, fmt.Errorf("replace lessons: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("apply course snapshot: %w", err)
	}
	return true, nil
}

// DeleteCourse applies a course deletion: the cache row becomes a tombstone with the
// deletion's version, and the course's lessons, enrollments and progress are removed.
// Repeating it changes nothing.
func (r *Repository) DeleteCourse(ctx context.Context, e events.CourseDeleted) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("delete course: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Same per-course lock as enrollment.Add: an enrollment handled concurrently
	// either commits first (and is removed below) or sees the tombstone.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, e.CourseID); err != nil {
		return fmt.Errorf("lock course: %w", err)
	}
	// Takes the row lock first, so a snapshot being applied concurrently either
	// finishes before (and its lessons are removed below) or sees the tombstone.
	_, err = tx.Exec(ctx, `
		INSERT INTO course_cache (course_id, title, version, deleted_at) VALUES ($1, '', $2, $3)
		ON CONFLICT (course_id) DO UPDATE
		SET version = GREATEST(course_cache.version, EXCLUDED.version),
		    deleted_at = COALESCE(course_cache.deleted_at, EXCLUDED.deleted_at),
		    updated_at = now()`,
		e.CourseID, e.Version, e.DeletedAt)
	if err != nil {
		return fmt.Errorf("store course tombstone: %w", err)
	}
	// Lessons first, as in DeleteLesson: this waits for progress writes holding them.
	for _, sql := range []string{
		`DELETE FROM course_cache_lessons WHERE course_id = $1`,
		`DELETE FROM enrollments WHERE course_id = $1`,
		`DELETE FROM user_progress WHERE course_id = $1`,
	} {
		if _, err := tx.Exec(ctx, sql, e.CourseID); err != nil {
			return fmt.Errorf("delete course data: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("delete course: %w", err)
	}
	return nil
}

// DeleteLesson applies a lesson deletion: the lesson leaves the cache, so no new
// progress is accepted for it, and its progress is removed. Removing it here, and not
// only through the next snapshot, matters for a course moved back to draft, which
// emits no snapshots. A tombstone keeps older snapshots from adding it back.
func (r *Repository) DeleteLesson(ctx context.Context, e events.LessonDeleted) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("delete lesson: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `
		INSERT INTO course_cache_deleted_lessons (lesson_id, course_id, deleted_at) VALUES ($1, $2, $3)
		ON CONFLICT (lesson_id) DO NOTHING`, e.LessonID, e.CourseID, e.DeletedAt)
	if err != nil {
		return fmt.Errorf("store lesson tombstone: %w", err)
	}
	// The cache row goes first: progress.Record holds it FOR SHARE while it writes, so
	// this waits for such a write, and the progress delete below then sees its row.
	for _, sql := range []string{
		`DELETE FROM course_cache_lessons WHERE lesson_id = $1`,
		`DELETE FROM user_progress WHERE lesson_id = $1`,
	} {
		if _, err := tx.Exec(ctx, sql, e.LessonID); err != nil {
			return fmt.Errorf("delete lesson data: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("delete lesson: %w", err)
	}
	return nil
}
