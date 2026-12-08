package stats

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository reads the figures from core_db.
type Repository struct {
	db *pgxpool.Pool
}

// NewRepository returns a Repository backed by db.
func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

// Enrolled students, joined to users so admins and deleted users (whose enrollment
// copy stays) do not count. Progress on lessons that are no longer published is ignored.
const totalsQuery = `
WITH ids AS (
	SELECT DISTINCT unnest($1::uuid[]) AS course_id
), lessons AS (
	SELECT course_id, count(*)::int AS total
	FROM course_cache_lessons
	WHERE course_id IN (SELECT course_id FROM ids)
	GROUP BY course_id
), per_student AS (
	SELECT e.course_id, e.user_id,
		count(p.id)::int AS touched,
		count(p.id) FILTER (WHERE p.status = 'completed')::int AS done
	FROM enrollments e
	JOIN users u ON u.id = e.user_id AND u.role = 'student'
	LEFT JOIN course_cache_lessons l ON l.course_id = e.course_id
	LEFT JOIN user_progress p ON p.user_id = e.user_id AND p.lesson_id = l.lesson_id
	WHERE e.course_id IN (SELECT course_id FROM ids)
	GROUP BY e.course_id, e.user_id
)
SELECT i.course_id::text, COALESCE(l.total, 0),
	count(s.user_id)::int,
	count(s.user_id) FILTER (WHERE s.touched = 0)::int,
	count(s.user_id) FILTER (WHERE s.touched > 0 AND s.done < l.total)::int,
	count(s.user_id) FILTER (WHERE l.total > 0 AND s.done = l.total)::int,
	COALESCE(sum(s.done), 0)::int
FROM ids i
LEFT JOIN lessons l ON l.course_id = i.course_id
LEFT JOIN per_student s ON s.course_id = i.course_id
GROUP BY i.course_id, l.total`

// Totals returns the counts of each course in courseIDs, in no particular order.
// A course Core knows nothing about has all zeros. The IDs must be UUIDs.
func (r *Repository) Totals(ctx context.Context, courseIDs []string) ([]CourseTotals, error) {
	rows, err := r.db.Query(ctx, totalsQuery, courseIDs)
	if err != nil {
		return nil, fmt.Errorf("course totals: %w", err)
	}
	defer rows.Close()
	var out []CourseTotals
	for rows.Next() {
		var t CourseTotals
		if err := rows.Scan(&t.CourseID, &t.TotalLessons, &t.Enrolled, &t.NotStarted, &t.InProgress, &t.Completed, &t.CompletedLessons); err != nil {
			return nil, fmt.Errorf("course totals: %w", err)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("course totals: %w", err)
	}
	return out, nil
}

// Lessons returns the published lessons of a course in order, with how many
// enrolled students started and completed each.
func (r *Repository) Lessons(ctx context.Context, courseID string) ([]LessonTotals, error) {
	rows, err := r.db.Query(ctx, `
		SELECT l.lesson_id::text, l.title,
			count(s.user_id) FILTER (WHERE p.status = 'started')::int,
			count(s.user_id) FILTER (WHERE p.status = 'completed')::int
		FROM course_cache_lessons l
		LEFT JOIN user_progress p ON p.lesson_id = l.lesson_id
		LEFT JOIN (
			SELECT e.user_id FROM enrollments e
			JOIN users u ON u.id = e.user_id AND u.role = 'student'
			WHERE e.course_id = $1
		) s ON s.user_id = p.user_id
		WHERE l.course_id = $1
		GROUP BY l.lesson_id, l.title, l.sort_order
		ORDER BY l.sort_order, l.lesson_id`, courseID)
	if err != nil {
		return nil, fmt.Errorf("lesson totals: %w", err)
	}
	defer rows.Close()
	out := []LessonTotals{}
	for rows.Next() {
		var l LessonTotals
		if err := rows.Scan(&l.LessonID, &l.Title, &l.Started, &l.Completed); err != nil {
			return nil, fmt.Errorf("lesson totals: %w", err)
		}
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("lesson totals: %w", err)
	}
	return out, nil
}
