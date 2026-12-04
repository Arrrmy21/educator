package course_test

import (
	"context"
	"errors"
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

const (
	lesson1 = "a0000000-0000-0000-0000-000000000001"
	lesson2 = "a0000000-0000-0000-0000-000000000002"
)

func count(t *testing.T, db *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// seed caches a course with two lessons and enrolls a user who has progress on both.
func seed(t *testing.T, db *pgxpool.Pool) (userID string) {
	t.Helper()
	ctx := context.Background()
	if _, err := course.NewRepository(db).Apply(ctx, snap(3, "Go", "Intro", "Types")); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO users (email, password_hash) VALUES ('del@example.com', 'x') RETURNING id`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	if err := enrollment.NewRepository(db).Add(ctx, events.UserEnrolled{UserID: userID, CourseID: courseID, EnrolledAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	pr := progress.NewRepository(db)
	for _, l := range []string{lesson1, lesson2} {
		if _, err := pr.Record(ctx, userID, l, courseID, progress.StatusStarted); err != nil {
			t.Fatal(err)
		}
	}
	return userID
}

func TestHandleLessonDeleted(t *testing.T) {
	db := testdb.Migrated(t, migrations.FS)
	repo := course.NewRepository(db)
	svc := course.NewService(repo)
	ctx := context.Background()
	seed(t, db)

	e := events.LessonDeleted{LessonID: lesson1, CourseID: courseID, DeletedAt: time.Now()}
	for range 2 { // redelivery is a no-op
		if err := svc.HandleLessonDeleted(ctx, events.Envelope{}, e); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repo.CourseOfLesson(ctx, lesson1); !errors.Is(err, course.ErrLessonNotFound) {
		t.Errorf("deleted lesson still accepts progress: err = %v", err)
	}
	if n := count(t, db, `SELECT count(*) FROM user_progress WHERE lesson_id = $1`, lesson1); n != 0 {
		t.Errorf("progress rows of the deleted lesson = %d, want 0", n)
	}
	if n := count(t, db, `SELECT count(*) FROM user_progress WHERE lesson_id = $1`, lesson2); n != 1 {
		t.Errorf("progress rows of the other lesson = %d, want 1", n)
	}
}

// lesson.deleted and course.published are on different topics, so a snapshot taken
// before the deletion can arrive after it (catch-up, replay from the DLT). It must not
// bring the lesson back: for a course in draft no later snapshot would remove it.
func TestLateSnapshotAfterLessonDeleted(t *testing.T) {
	db := testdb.Migrated(t, migrations.FS)
	repo := course.NewRepository(db)
	ctx := context.Background()
	seed(t, db) // version 3, lessons 1 and 2

	if err := repo.DeleteLesson(ctx, events.LessonDeleted{LessonID: lesson1, CourseID: courseID, DeletedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	// Taken before the deletion, but newer than what Core has.
	if applied, err := repo.Apply(ctx, snap(4, "Go", "Intro", "Types")); err != nil || !applied {
		t.Fatalf("Apply = %v, %v", applied, err)
	}
	if _, err := repo.CourseOfLesson(ctx, lesson1); !errors.Is(err, course.ErrLessonNotFound) {
		t.Errorf("deleted lesson is back: err = %v", err)
	}
	if got, err := repo.CourseOfLesson(ctx, lesson2); err != nil || got != courseID {
		t.Errorf("other lesson: %q, %v", got, err)
	}
}

func TestHandleCourseDeleted(t *testing.T) {
	db := testdb.Migrated(t, migrations.FS)
	repo := course.NewRepository(db)
	svc := course.NewService(repo)
	ctx := context.Background()
	user := seed(t, db)

	e := events.CourseDeleted{Version: 4, CourseID: courseID, DeletedAt: time.Now()}
	for range 2 {
		if err := svc.HandleCourseDeleted(ctx, events.Envelope{}, e); err != nil {
			t.Fatal(err)
		}
	}
	for _, table := range []string{"course_cache_lessons", "enrollments", "user_progress"} {
		if n := count(t, db, `SELECT count(*) FROM `+table+` WHERE course_id = $1`, courseID); n != 0 {
			t.Errorf("%s rows of the deleted course = %d, want 0", table, n)
		}
	}

	// Late events for the deleted course change nothing.
	if applied, err := repo.Apply(ctx, snap(9, "Back", "Intro")); err != nil || applied {
		t.Errorf("late snapshot: applied = %v, %v; want ignored", applied, err)
	}
	if err := enrollment.NewRepository(db).Add(ctx, events.UserEnrolled{UserID: user, CourseID: courseID, EnrolledAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, `SELECT count(*) FROM enrollments`); n != 0 {
		t.Errorf("late user.enrolled re-created %d enrollments", n)
	}
	if _, err := repo.CourseOfLesson(ctx, lesson1); !errors.Is(err, course.ErrLessonNotFound) {
		t.Errorf("lesson of a deleted course: err = %v, want ErrLessonNotFound", err)
	}

	// A deletion of a course Core never cached still leaves a tombstone.
	other := events.CourseDeleted{Version: 1, CourseID: "99999999-9999-9999-9999-999999999999", DeletedAt: time.Now()}
	if err := svc.HandleCourseDeleted(ctx, events.Envelope{}, other); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, `SELECT count(*) FROM course_cache WHERE course_id = $1 AND deleted_at IS NOT NULL`, other.CourseID); n != 1 {
		t.Errorf("tombstones for the uncached course = %d, want 1", n)
	}
}
