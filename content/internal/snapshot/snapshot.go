// Package snapshot writes course.published events: a snapshot of a published course and
// its published lessons, stored in the outbox in the transaction of the change that
// produced it (docs/adr/0005-transactional-outbox.md).
package snapshot

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"educator/pkg/events"
	"educator/pkg/kafka"
	"educator/pkg/outbox"
)

// Tx is the part of pgx.Tx the snapshot needs.
type Tx interface {
	outbox.Execer
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// LockCourse locks an active course's row until tx ends and returns its ID. Every write
// that may emit a snapshot calls it before changing anything, so concurrent changes of
// one course are serialized and their outbox versions follow commit order. It returns
// pgx.ErrNoRows for a missing or deleted course.
func LockCourse(ctx context.Context, tx Tx, courseID any) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `SELECT id FROM courses WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, courseID).Scan(&id)
	return id, err
}

// LockCourseOfLesson is LockCourse for the course of an active lesson.
func LockCourseOfLesson(ctx context.Context, tx Tx, lessonID any) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `
		SELECT c.id FROM lessons l JOIN courses c ON c.id = l.course_id
		WHERE l.id = $1 AND l.deleted_at IS NULL AND c.deleted_at IS NULL
		FOR UPDATE OF c`, lessonID).Scan(&id)
	return id, err
}

// CoursePublished stores a course.published snapshot of courseID if the course is
// published and active after the changes made in tx; otherwise it does nothing. The
// caller must hold the course lock (LockCourse).
func CoursePublished(ctx context.Context, tx Tx, courseID string) error {
	var snap events.CoursePublished
	err := tx.QueryRow(ctx, `
		UPDATE courses SET snapshot_version = snapshot_version + 1
		WHERE id = $1 AND status = 'published' AND deleted_at IS NULL
		RETURNING id, title, snapshot_version`,
		courseID).Scan(&snap.CourseID, &snap.Title, &snap.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("snapshot course: %w", err)
	}
	rows, err := tx.Query(ctx, `
		SELECT id, title, sort_order FROM lessons
		WHERE course_id = $1 AND status = 'published' AND deleted_at IS NULL
		ORDER BY sort_order, created_at, id`, courseID)
	if err != nil {
		return fmt.Errorf("snapshot lessons: %w", err)
	}
	snap.Lessons, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (events.LessonRef, error) {
		var l events.LessonRef
		err := row.Scan(&l.ID, &l.Title, &l.SortOrder)
		return l, err
	})
	if err != nil {
		return fmt.Errorf("snapshot lessons: %w", err)
	}
	if snap.Lessons == nil {
		snap.Lessons = []events.LessonRef{}
	}
	return outbox.Add(ctx, tx, kafka.TopicCoursePublished, snap.CourseID, snap)
}
