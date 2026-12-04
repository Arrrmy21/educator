package lesson_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"educator/content/internal/lesson"
	"educator/content/migrations"
	"educator/pkg/testdb"
)

func newCourse(t *testing.T, db *pgxpool.Pool) string {
	t.Helper()
	var id string
	if err := db.QueryRow(context.Background(), `INSERT INTO courses (title) VALUES ('Go') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func deleteCourse(t *testing.T, db *pgxpool.Pool, id string) {
	t.Helper()
	if _, err := db.Exec(context.Background(), `UPDATE courses SET deleted_at = now() WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
}

func TestRepository(t *testing.T) {
	db := testdb.Migrated(t, migrations.FS)
	repo := lesson.NewRepository(db)
	ctx := context.Background()
	courseID := newCourse(t, db)
	ptr := func(n int) *int { return &n }

	t.Run("create appends and keeps explicit positions", func(t *testing.T) {
		first, err := repo.Create(ctx, courseID, "Intro", "", nil)
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if first.SortOrder != 0 || first.Status != lesson.StatusDraft || first.CourseID != courseID {
			t.Errorf("first = %+v, want sort_order 0, draft, course %s", first, courseID)
		}
		if _, err := repo.Create(ctx, courseID, "Later", "", ptr(10)); err != nil {
			t.Fatal(err)
		}
		appended, err := repo.Create(ctx, courseID, "Appended", "", nil)
		if err != nil {
			t.Fatal(err)
		}
		if appended.SortOrder != 11 {
			t.Errorf("appended sort_order = %d, want 11 (after the highest)", appended.SortOrder)
		}
	})

	t.Run("append stays within the position limit", func(t *testing.T) {
		other := newCourse(t, db)
		if _, err := repo.Create(ctx, other, "Last allowed", "", ptr(1_000_000)); err != nil {
			t.Fatal(err)
		}
		next, err := repo.Create(ctx, other, "Appended", "", nil)
		if err != nil {
			t.Fatal(err)
		}
		// 1_000_001 would be stored but rejected by validation on every later PUT.
		if next.SortOrder != 1_000_000 {
			t.Errorf("sort_order = %d, want 1000000 (a tie at the limit)", next.SortOrder)
		}
	})

	t.Run("deleted lessons do not count when appending", func(t *testing.T) {
		other := newCourse(t, db)
		l, err := repo.Create(ctx, other, "Only", "", ptr(5))
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.Delete(ctx, l.ID); err != nil {
			t.Fatal(err)
		}
		next, err := repo.Create(ctx, other, "Next", "", nil)
		if err != nil {
			t.Fatal(err)
		}
		if next.SortOrder != 0 {
			t.Errorf("sort_order = %d, want 0", next.SortOrder)
		}
	})

	t.Run("update and delete", func(t *testing.T) {
		l, err := repo.Create(ctx, courseID, "Draft", "", nil)
		if err != nil {
			t.Fatal(err)
		}
		updated, err := repo.Update(ctx, l.ID, "Final", "Body", 2, lesson.StatusPublished)
		if err != nil {
			t.Fatalf("Update: %v", err)
		}
		if updated.Title != "Final" || updated.Content != "Body" || updated.SortOrder != 2 || updated.Status != lesson.StatusPublished ||
			!updated.UpdatedAt.After(l.UpdatedAt) || !updated.CreatedAt.Equal(l.CreatedAt) {
			t.Errorf("updated = %+v, created = %+v", updated, l)
		}
		if err := repo.Delete(ctx, l.ID); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		if _, err := repo.Update(ctx, l.ID, "x", "", 0, lesson.StatusDraft); !errors.Is(err, lesson.ErrNotFound) {
			t.Errorf("update deleted: err = %v, want ErrNotFound", err)
		}
		if err := repo.Delete(ctx, l.ID); !errors.Is(err, lesson.ErrNotFound) {
			t.Errorf("delete deleted: err = %v, want ErrNotFound", err)
		}
	})

	t.Run("a deleted course hides its lessons and takes no new ones", func(t *testing.T) {
		gone := newCourse(t, db)
		l, err := repo.Create(ctx, gone, "Orphan", "", nil)
		if err != nil {
			t.Fatal(err)
		}
		deleteCourse(t, db, gone)

		if _, err := repo.Create(ctx, gone, "x", "", nil); !errors.Is(err, lesson.ErrCourseNotFound) {
			t.Errorf("create in deleted course: err = %v, want ErrCourseNotFound", err)
		}
		if _, err := repo.Update(ctx, l.ID, "x", "", 0, lesson.StatusDraft); !errors.Is(err, lesson.ErrNotFound) {
			t.Errorf("update: err = %v, want ErrNotFound", err)
		}
		if err := repo.Delete(ctx, l.ID); !errors.Is(err, lesson.ErrNotFound) {
			t.Errorf("delete: err = %v, want ErrNotFound", err)
		}
	})

	t.Run("unknown and malformed IDs", func(t *testing.T) {
		const unknown = "00000000-0000-0000-0000-000000000000"
		for _, id := range []string{unknown, "not-a-uuid"} {
			if _, err := repo.Create(ctx, id, "x", "", nil); !errors.Is(err, lesson.ErrCourseNotFound) {
				t.Errorf("create in %q: err = %v, want ErrCourseNotFound", id, err)
			}
			if _, err := repo.Update(ctx, id, "x", "", 0, lesson.StatusDraft); !errors.Is(err, lesson.ErrNotFound) {
				t.Errorf("update %q: err = %v, want ErrNotFound", id, err)
			}
			if err := repo.Delete(ctx, id); !errors.Is(err, lesson.ErrNotFound) {
				t.Errorf("delete %q: err = %v, want ErrNotFound", id, err)
			}
		}
	})
}

// A course delete that is in progress when a lesson is added must not end with a new
// lesson under a deleted course: the insert waits for the delete and then fails.
func TestCreateWaitsForConcurrentCourseDelete(t *testing.T) {
	db := testdb.Migrated(t, migrations.FS)
	repo := lesson.NewRepository(db)
	ctx := context.Background()
	courseID := newCourse(t, db)

	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `UPDATE courses SET deleted_at = now() WHERE id = $1`, courseID); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := repo.Create(ctx, courseID, "Racing", "", nil)
		done <- err
	}()

	// Commit only once the insert is provably waiting on the course row lock; a fixed
	// sleep would let a slow machine commit first and pass without testing the lock.
	deadline := time.Now().Add(10 * time.Second)
	for {
		select {
		case err := <-done:
			t.Fatalf("Create returned before the course delete committed: %v", err)
		default:
		}
		var waiting int
		err := db.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE wait_event_type = 'Lock' AND query LIKE '%INSERT INTO lessons%' AND pid <> pg_backend_pid()`).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Create never waited for the course row lock")
		}
		time.Sleep(10 * time.Millisecond)
	}

	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, lesson.ErrCourseNotFound) {
			t.Fatalf("Create after concurrent delete: err = %v, want ErrCourseNotFound", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Create still blocked after the delete committed")
	}

	var n int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM lessons WHERE course_id = $1`, courseID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("lessons under the deleted course = %d, want 0", n)
	}
}
