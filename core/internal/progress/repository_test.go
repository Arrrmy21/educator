package progress_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"educator/core/internal/course"
	"educator/core/internal/enrollment"
	"educator/core/internal/progress"
	"educator/core/migrations"
	"educator/pkg/events"
	"educator/pkg/testdb"
)

func newUser(t *testing.T, db *pgxpool.Pool, email string) string {
	t.Helper()
	var id string
	if err := db.QueryRow(context.Background(),
		`INSERT INTO users (email, password_hash) VALUES ($1, 'x') RETURNING id`, email).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// publish stores a course snapshot with the given lesson IDs and titles.
func publish(t *testing.T, db *pgxpool.Pool, courseID, title string, lessons ...events.LessonRef) {
	t.Helper()
	if lessons == nil {
		lessons = []events.LessonRef{}
	}
	if _, err := course.NewRepository(db).Apply(context.Background(),
		events.CoursePublished{Version: 1, CourseID: courseID, Title: title, Lessons: lessons}); err != nil {
		t.Fatal(err)
	}
}

func enroll(t *testing.T, db *pgxpool.Pool, userID, courseID string, at time.Time) {
	t.Helper()
	if err := enrollment.NewRepository(db).Add(context.Background(),
		events.UserEnrolled{UserID: userID, CourseID: courseID, EnrolledAt: at}); err != nil {
		t.Fatal(err)
	}
}

// completedEvents returns the lesson.completed payloads waiting in the outbox and
// removes them.
func completedEvents(t *testing.T, db *pgxpool.Pool) []events.LessonCompleted {
	t.Helper()
	ctx := context.Background()
	rows, err := db.Query(ctx, `DELETE FROM outbox WHERE topic = 'lesson.completed' RETURNING key, payload`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []events.LessonCompleted
	for rows.Next() {
		var key string
		var e events.LessonCompleted
		if err := rows.Scan(&key, &e); err != nil {
			t.Fatal(err)
		}
		if key != e.UserID {
			t.Errorf("key = %q, want the user ID %q", key, e.UserID)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRecordProgress(t *testing.T) {
	db := testdb.Migrated(t, migrations.FS)
	repo := progress.NewRepository(db)
	ctx := context.Background()
	user := newUser(t, db, "rec@example.com")
	publish(t, db, courseID, "Go", events.LessonRef{ID: lessonID, Title: "Intro"})

	steps := []struct {
		name       string
		status     progress.Status
		wantStatus progress.Status
		wantEvents int
	}{
		{"start", progress.StatusStarted, progress.StatusStarted, 0},
		{"start again", progress.StatusStarted, progress.StatusStarted, 0},
		{"complete", progress.StatusCompleted, progress.StatusCompleted, 1},
		{"complete again", progress.StatusCompleted, progress.StatusCompleted, 0},
		{"started after completed", progress.StatusStarted, progress.StatusCompleted, 0},
	}
	var completedAt time.Time
	for _, st := range steps {
		p, err := repo.Record(ctx, user, lessonID, courseID, st.status)
		if err != nil {
			t.Fatalf("%s: %v", st.name, err)
		}
		evs := completedEvents(t, db)
		if p.Status != st.wantStatus || len(evs) != st.wantEvents {
			t.Errorf("%s: status = %s, events = %d; want %s, %d", st.name, p.Status, len(evs), st.wantStatus, st.wantEvents)
		}
		if p.Status == progress.StatusCompleted {
			if p.CompletedAt == nil {
				t.Fatalf("%s: completed without completed_at", st.name)
			}
			if completedAt.IsZero() {
				completedAt = *p.CompletedAt
			} else if !p.CompletedAt.Equal(completedAt) {
				t.Errorf("%s: completed_at moved from %v to %v", st.name, completedAt, *p.CompletedAt)
			}
		}
		if len(evs) == 1 && (evs[0].UserID != user || evs[0].LessonID != lessonID || evs[0].CourseID != courseID || !evs[0].CompletedAt.Equal(completedAt)) {
			t.Errorf("%s: event = %+v", st.name, evs[0])
		}
	}

	var rows int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM user_progress`).Scan(&rows); err != nil || rows != 1 {
		t.Errorf("rows = %d, %v; want 1", rows, err)
	}

	t.Run("completing without starting", func(t *testing.T) {
		other := newUser(t, db, "direct@example.com")
		p, err := repo.Record(ctx, other, lessonID, courseID, progress.StatusCompleted)
		if err != nil || p.Status != progress.StatusCompleted || p.CompletedAt == nil {
			t.Fatalf("Record = %+v, %v", p, err)
		}
		if evs := completedEvents(t, db); len(evs) != 1 {
			t.Errorf("events = %d, want 1", len(evs))
		}
	})

	t.Run("concurrent completions emit one event", func(t *testing.T) {
		for _, startFirst := range []bool{false, true} {
			u := newUser(t, db, "race"+map[bool]string{false: "a", true: "b"}[startFirst]+"@example.com")
			if startFirst {
				if _, err := repo.Record(ctx, u, lessonID, courseID, progress.StatusStarted); err != nil {
					t.Fatal(err)
				}
			}
			var wg sync.WaitGroup
			for range 8 {
				wg.Go(func() {
					if _, err := repo.Record(ctx, u, lessonID, courseID, progress.StatusCompleted); err != nil {
						t.Error(err)
					}
				})
			}
			wg.Wait()
			if evs := completedEvents(t, db); len(evs) != 1 {
				t.Errorf("started first = %v: events = %d, want 1", startFirst, len(evs))
			}
		}
	})
}

func TestListCourses(t *testing.T) {
	db := testdb.Migrated(t, migrations.FS)
	repo := progress.NewRepository(db)
	ctx := context.Background()
	user := newUser(t, db, "list@example.com")
	other := newUser(t, db, "other@example.com")

	const (
		older   = "a1000000-0000-0000-0000-000000000000"
		newer   = "a2000000-0000-0000-0000-000000000000"
		pending = "a3000000-0000-0000-0000-000000000000" // enrolled, snapshot not arrived
		l1, l2  = "b1000000-0000-0000-0000-000000000000", "b2000000-0000-0000-0000-000000000000"
		otherL  = "b3000000-0000-0000-0000-000000000000"
	)
	publish(t, db, older, "Older", events.LessonRef{ID: l2, Title: "Second", SortOrder: 2}, events.LessonRef{ID: l1, Title: "First", SortOrder: 1})
	publish(t, db, newer, "Newer", events.LessonRef{ID: otherL, Title: "Only"})
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	enroll(t, db, user, older, base)
	enroll(t, db, user, newer, base.Add(time.Hour))
	enroll(t, db, user, pending, base.Add(2*time.Hour))
	enroll(t, db, other, older, base)

	if _, err := repo.Record(ctx, user, l2, older, progress.StatusCompleted); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Record(ctx, other, l1, older, progress.StatusStarted); err != nil {
		t.Fatal(err)
	}

	var got []progress.CourseProgress
	cursor := ""
	for pages := 0; ; pages++ {
		items, next, err := repo.ListCourses(ctx, user, cursor, 2)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, items...)
		if next == "" {
			if pages != 1 {
				t.Errorf("pages = %d, want 2", pages+1)
			}
			break
		}
		cursor = next
	}
	if len(got) != 3 || got[0].CourseID != pending || got[1].CourseID != newer || got[2].CourseID != older {
		t.Fatalf("courses = %+v, want pending, newer, older", got)
	}
	if got[0].Title != "" || len(got[0].Lessons) != 0 || got[0].Lessons == nil {
		t.Errorf("course without snapshot = %+v, want no title and an empty lesson list", got[0])
	}
	o := got[2]
	if o.Title != "Older" || !o.EnrolledAt.Equal(base) || len(o.Lessons) != 2 ||
		o.Lessons[0].LessonID != l1 || o.Lessons[0].Status != progress.StatusNotStarted || o.Lessons[0].CompletedAt != nil ||
		o.Lessons[1].LessonID != l2 || o.Lessons[1].Status != progress.StatusCompleted || o.Lessons[1].CompletedAt == nil {
		t.Errorf("older course = %+v; another user's progress must not show", o)
	}

	t.Run("same enrollment time: course ID breaks the tie", func(t *testing.T) {
		tied := newUser(t, db, "tied@example.com")
		ids := []string{"c3000000-0000-0000-0000-000000000000", "c1000000-0000-0000-0000-000000000000", "c2000000-0000-0000-0000-000000000000"}
		for _, id := range ids {
			enroll(t, db, tied, id, base)
		}
		var seen []string
		cursor := ""
		for {
			items, next, err := repo.ListCourses(ctx, tied, cursor, 1)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range items {
				seen = append(seen, c.CourseID)
			}
			if next == "" {
				break
			}
			cursor = next
		}
		want := []string{ids[0], ids[2], ids[1]}
		if !slices.Equal(seen, want) {
			t.Errorf("pages = %v, want %v (each once, course ID descending)", seen, want)
		}
	})

	if cp := o.Completion(); cp != (progress.Completion{TotalLessons: 2, CompletedLessons: 1, Percent: 50}) {
		t.Errorf("older course completion = %+v", cp)
	}

	t.Run("one course", func(t *testing.T) {
		c, err := repo.GetCourse(ctx, user, older)
		if err != nil {
			t.Fatal(err)
		}
		if c.Title != "Older" || len(c.Lessons) != 2 || c.Lessons[1].Status != progress.StatusCompleted {
			t.Errorf("GetCourse = %+v", c)
		}
		if p, err := repo.GetCourse(ctx, user, pending); err != nil || p.Title != "" || len(p.Lessons) != 0 {
			t.Errorf("course without snapshot = %+v, %v", p, err)
		}
		for _, id := range []string{newer, "not-a-uuid"} {
			if _, err := repo.GetCourse(ctx, other, id); !errors.Is(err, progress.ErrNotEnrolled) {
				t.Errorf("%s: err = %v, want ErrNotEnrolled", id, err)
			}
		}
	})

	if _, _, err := repo.ListCourses(ctx, user, "not-a-cursor", 2); err != progress.ErrInvalidCursor {
		t.Errorf("bad cursor: err = %v, want ErrInvalidCursor", err)
	}
	if items, next, err := repo.ListCourses(ctx, newUser(t, db, "none@example.com"), "", 2); err != nil || len(items) != 0 || next != "" {
		t.Errorf("no enrollments: %v, %q, %v", items, next, err)
	}
}

// A progress write racing a lesson deletion must not leave a row the deletion's cleanup
// missed: the write waits for the deletion and then reports the lesson as not found.
func TestRecordWaitsForConcurrentLessonDelete(t *testing.T) {
	db := testdb.Migrated(t, migrations.FS)
	repo := progress.NewRepository(db)
	ctx := context.Background()
	user := newUser(t, db, "race@example.com")
	publish(t, db, courseID, "Go", events.LessonRef{ID: lessonID, Title: "Intro"})

	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM course_cache_lessons WHERE lesson_id = $1`, lessonID); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := repo.Record(ctx, user, lessonID, courseID, progress.StatusCompleted)
		done <- err
	}()
	deadline := time.Now().Add(10 * time.Second)
	for {
		select {
		case err := <-done:
			t.Fatalf("Record returned before the deletion committed: %v", err)
		default:
		}
		var waiting int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE wait_event_type = 'Lock' AND query LIKE '%course_cache_lessons%FOR SHARE%'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Record never waited for the deletion")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, course.ErrLessonNotFound) {
		t.Errorf("err = %v, want ErrLessonNotFound", err)
	}
	var n int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM user_progress`).Scan(&n); err != nil || n != 0 {
		t.Errorf("progress rows = %d, %v; want 0", n, err)
	}
	if evs := completedEvents(t, db); len(evs) != 0 {
		t.Errorf("events = %d, want 0", len(evs))
	}
}
