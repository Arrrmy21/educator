package progress

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"educator/core/internal/course"
	"educator/pkg/events"
	"educator/pkg/kafka"
	"educator/pkg/outbox"
)

// Repository stores progress in PostgreSQL (core_db).
type Repository struct {
	db *pgxpool.Pool
}

// NewRepository returns a Repository backed by db.
func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

const pgInvalidTextRepresentation = "22P02"

const progressColumns = `user_id, lesson_id, course_id, status, completed_at, updated_at`

// Record stores the user's progress on a lesson. completed is final: once set, the
// status and completed_at never change again. A repeated request changes nothing.
//
// Exactly the statement that moves the row to completed stores lesson.completed, in
// the same transaction: the insert of a new completed row, or the update guarded by
// status <> 'completed', which PostgreSQL re-checks after waiting for a concurrent
// writer. So concurrent or repeated completions emit one event.
func (r *Repository) Record(ctx context.Context, userID, lessonID, courseID string, status Status) (Progress, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return Progress{}, fmt.Errorf("record progress: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Lock the cached lesson so a concurrent lesson or course deletion (which deletes
	// this row before the progress rows) waits for this write, and its cleanup sees it.
	var one int
	err = tx.QueryRow(ctx, `SELECT 1 FROM course_cache_lessons WHERE lesson_id = $1 FOR SHARE`, lessonID).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return Progress{}, course.ErrLessonNotFound
	}
	if err != nil {
		return Progress{}, fmt.Errorf("lock lesson: %w", err)
	}

	p, err := scanProgress(tx.QueryRow(ctx, `
		INSERT INTO user_progress (user_id, lesson_id, course_id, status, completed_at)
		VALUES ($1, $2, $3, $4::text, CASE WHEN $4::text = 'completed' THEN now() END)
		ON CONFLICT (user_id, lesson_id) DO NOTHING
		RETURNING `+progressColumns,
		userID, lessonID, courseID, string(status)))
	completed := err == nil && status == StatusCompleted
	if errors.Is(err, pgx.ErrNoRows) && status == StatusCompleted {
		p, err = scanProgress(tx.QueryRow(ctx, `
			UPDATE user_progress SET status = 'completed', completed_at = now(), updated_at = now()
			WHERE user_id = $1 AND lesson_id = $2 AND status <> 'completed'
			RETURNING `+progressColumns,
			userID, lessonID))
		completed = err == nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		p, err = scanProgress(tx.QueryRow(ctx,
			`SELECT `+progressColumns+` FROM user_progress WHERE user_id = $1 AND lesson_id = $2`,
			userID, lessonID))
	}
	if err != nil {
		return Progress{}, fmt.Errorf("upsert progress: %w", err)
	}
	if completed {
		event := events.LessonCompleted{UserID: p.UserID, CourseID: p.CourseID, LessonID: p.LessonID, CompletedAt: *p.CompletedAt}
		if err := outbox.Add(ctx, tx, kafka.TopicLessonCompleted, p.UserID, event); err != nil {
			return Progress{}, fmt.Errorf("record progress: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Progress{}, fmt.Errorf("record progress: %w", err)
	}
	return p, nil
}

func scanProgress(row pgx.Row) (Progress, error) {
	var p Progress
	err := row.Scan(&p.UserID, &p.LessonID, &p.CourseID, &p.Status, &p.CompletedAt, &p.UpdatedAt)
	return p, err
}

// ListCourses pages through the user's enrollments by the (enrolled_at, course_id)
// keyset, newest first, and loads the lessons of the page's courses in one query.
// A course whose snapshot has not arrived yet has an empty title and no lessons.
func (r *Repository) ListCourses(ctx context.Context, userID, cursor string, limit int) ([]CourseProgress, string, error) {
	where := `e.user_id = $1`
	args := []any{userID, limit + 1}
	if cursor != "" {
		enrolledAt, courseID, err := decodeCursor(cursor)
		if err != nil {
			return nil, "", ErrInvalidCursor
		}
		where += ` AND (e.enrolled_at, e.course_id) < ($3, $4)`
		args = append(args, enrolledAt, courseID)
	}
	rows, err := r.db.Query(ctx, `
		SELECT e.course_id, COALESCE(c.title, ''), e.enrolled_at
		FROM enrollments e LEFT JOIN course_cache c ON c.course_id = e.course_id
		WHERE `+where+`
		ORDER BY e.enrolled_at DESC, e.course_id DESC
		LIMIT $2`, args...)
	if err != nil {
		return nil, "", fmt.Errorf("list enrolled courses: %w", err)
	}
	courses, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (CourseProgress, error) {
		var c CourseProgress
		err := row.Scan(&c.CourseID, &c.Title, &c.EnrolledAt)
		return c, err
	})
	if err != nil {
		return nil, "", fmt.Errorf("list enrolled courses: %w", err)
	}
	next := ""
	if len(courses) > limit {
		courses = courses[:limit]
		last := courses[limit-1]
		next = encodeCursor(last.EnrolledAt, last.CourseID)
	}
	if err := r.loadLessons(ctx, userID, courses); err != nil {
		return nil, "", err
	}
	return courses, next, nil
}

// GetCourse returns the user's progress in one enrolled course. It returns
// ErrNotEnrolled if Core has no such enrollment (yet), or the ID is not a UUID.
func (r *Repository) GetCourse(ctx context.Context, userID, courseID string) (CourseProgress, error) {
	var c CourseProgress
	err := r.db.QueryRow(ctx, `
		SELECT e.course_id, COALESCE(c.title, ''), e.enrolled_at
		FROM enrollments e LEFT JOIN course_cache c ON c.course_id = e.course_id
		WHERE e.user_id = $1 AND e.course_id = $2`, userID, courseID).Scan(&c.CourseID, &c.Title, &c.EnrolledAt)
	var pgErr *pgconn.PgError
	if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == pgInvalidTextRepresentation) {
		return CourseProgress{}, ErrNotEnrolled
	}
	if err != nil {
		return CourseProgress{}, fmt.Errorf("get enrolled course: %w", err)
	}
	courses := []CourseProgress{c}
	if err := r.loadLessons(ctx, userID, courses); err != nil {
		return CourseProgress{}, err
	}
	return courses[0], nil
}

// loadLessons fills in the lessons of courses, with the user's status, in one query.
func (r *Repository) loadLessons(ctx context.Context, userID string, courses []CourseProgress) error {
	if len(courses) == 0 {
		return nil
	}
	ids := make([]string, len(courses))
	index := make(map[string]int, len(courses))
	for i, c := range courses {
		ids[i], index[c.CourseID] = c.CourseID, i
		courses[i].Lessons = []LessonProgress{}
	}
	rows, err := r.db.Query(ctx, `
		SELECT l.course_id, l.lesson_id, l.title, COALESCE(p.status, 'not_started'), p.completed_at
		FROM course_cache_lessons l
		LEFT JOIN user_progress p ON p.lesson_id = l.lesson_id AND p.user_id = $1
		WHERE l.course_id = ANY($2::uuid[])
		ORDER BY l.sort_order, l.lesson_id`, userID, ids)
	if err != nil {
		return fmt.Errorf("list lesson progress: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var courseID string
		var l LessonProgress
		if err := rows.Scan(&courseID, &l.LessonID, &l.Title, &l.Status, &l.CompletedAt); err != nil {
			return fmt.Errorf("list lesson progress: %w", err)
		}
		i := index[courseID]
		courses[i].Lessons = append(courses[i].Lessons, l)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("list lesson progress: %w", err)
	}
	return nil
}

// A cursor is the base64url form of "<enrolled_at RFC 3339>|<course id>" of the last
// course on the previous page.
func encodeCursor(enrolledAt time.Time, courseID string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(enrolledAt.UTC().Format(time.RFC3339Nano) + "|" + courseID))
}

func decodeCursor(cursor string) (time.Time, pgtype.UUID, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, pgtype.UUID{}, err
	}
	ts, id, ok := strings.Cut(string(raw), "|")
	if !ok {
		return time.Time{}, pgtype.UUID{}, fmt.Errorf("cursor %q has no separator", raw)
	}
	enrolledAt, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return time.Time{}, pgtype.UUID{}, err
	}
	var uid pgtype.UUID
	if err := uid.Scan(id); err != nil {
		return time.Time{}, pgtype.UUID{}, err
	}
	return enrolledAt, uid, nil
}
