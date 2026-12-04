package snapshot_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"educator/content/internal/snapshot"
	"educator/content/migrations"
	"educator/pkg/events"
	"educator/pkg/testdb"
)

func exec(t *testing.T, db *pgxpool.Pool, sql string, args ...any) string {
	t.Helper()
	var id string
	if err := db.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// snapshotOf runs CoursePublished for courseID in its own transaction and returns the
// events it stored.
func snapshotOf(t *testing.T, db *pgxpool.Pool, courseID string) []events.CoursePublished {
	t.Helper()
	ctx := context.Background()
	if _, err := db.Exec(ctx, `DELETE FROM outbox`); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := snapshot.LockCourse(ctx, tx, courseID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal(err)
	}
	if err := snapshot.CoursePublished(ctx, tx, courseID); err != nil {
		t.Fatalf("CoursePublished: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(ctx, `SELECT topic, key, payload FROM outbox ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []events.CoursePublished
	for rows.Next() {
		var topic, key string
		var payload []byte
		if err := rows.Scan(&topic, &key, &payload); err != nil {
			t.Fatal(err)
		}
		var snap events.CoursePublished
		if err := json.Unmarshal(payload, &snap); err != nil {
			t.Fatal(err)
		}
		if topic != "course.published" || key != snap.CourseID {
			t.Errorf("topic = %q, key = %q; want course.published keyed by %s", topic, key, snap.CourseID)
		}
		out = append(out, snap)
	}
	return out
}

func TestCoursePublished(t *testing.T) {
	db := testdb.Migrated(t, migrations.FS)

	published := exec(t, db, `INSERT INTO courses (title, status) VALUES ('Go', 'published') RETURNING id`)
	second := exec(t, db, `INSERT INTO lessons (course_id, title, sort_order, status) VALUES ($1, 'Second', 2, 'published') RETURNING id`, published)
	first := exec(t, db, `INSERT INTO lessons (course_id, title, sort_order, status) VALUES ($1, 'First', 1, 'published') RETURNING id`, published)
	exec(t, db, `INSERT INTO lessons (course_id, title, sort_order) VALUES ($1, 'Draft', 0) RETURNING id`, published)
	exec(t, db, `INSERT INTO lessons (course_id, title, sort_order, status, deleted_at) VALUES ($1, 'Gone', 0, 'published', now()) RETURNING id`, published)

	t.Run("published course: published lessons in order", func(t *testing.T) {
		got := snapshotOf(t, db, published)
		if len(got) != 1 {
			t.Fatalf("events = %+v, want one", got)
		}
		s := got[0]
		if s.CourseID != published || s.Title != "Go" || len(s.Lessons) != 2 ||
			s.Lessons[0].ID != first || s.Lessons[0].Title != "First" || s.Lessons[0].SortOrder != 1 || s.Lessons[1].ID != second {
			t.Errorf("snapshot = %+v", s)
		}
	})

	t.Run("each snapshot has the next version", func(t *testing.T) {
		a, b := snapshotOf(t, db, published), snapshotOf(t, db, published)
		if len(a) != 1 || len(b) != 1 || a[0].Version < 1 || b[0].Version != a[0].Version+1 {
			t.Errorf("versions = %+v then %+v, want consecutive", a, b)
		}
	})

	t.Run("published course without lessons has an empty list", func(t *testing.T) {
		empty := exec(t, db, `INSERT INTO courses (title, status) VALUES ('Empty', 'published') RETURNING id`)
		got := snapshotOf(t, db, empty)
		if len(got) != 1 || got[0].Lessons == nil || len(got[0].Lessons) != 0 {
			t.Errorf("events = %+v, want one with an empty lesson list", got)
		}
	})

	for name, sql := range map[string]string{
		"draft course":   `INSERT INTO courses (title) VALUES ('Draft') RETURNING id`,
		"deleted course": `INSERT INTO courses (title, status, deleted_at) VALUES ('Gone', 'published', now()) RETURNING id`,
	} {
		t.Run(name+": no event", func(t *testing.T) {
			if got := snapshotOf(t, db, exec(t, db, sql)); len(got) != 0 {
				t.Errorf("events = %+v, want none", got)
			}
		})
	}
}

func TestLockCourseOfLesson(t *testing.T) {
	db := testdb.Migrated(t, migrations.FS)
	ctx := context.Background()
	course := exec(t, db, `INSERT INTO courses (title) VALUES ('Go') RETURNING id`)
	lesson := exec(t, db, `INSERT INTO lessons (course_id, title, sort_order) VALUES ($1, 'L', 0) RETURNING id`, course)
	deletedLesson := exec(t, db, `INSERT INTO lessons (course_id, title, sort_order, deleted_at) VALUES ($1, 'L', 0, now()) RETURNING id`, course)

	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if got, err := snapshot.LockCourseOfLesson(ctx, tx, lesson); err != nil || got != course {
		t.Errorf("LockCourseOfLesson = %q, %v; want %s", got, err, course)
	}
	if _, err := snapshot.LockCourseOfLesson(ctx, tx, deletedLesson); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("deleted lesson: err = %v, want ErrNoRows", err)
	}
}
