package stats_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"educator/core/internal/course"
	"educator/core/internal/enrollment"
	"educator/core/internal/stats"
	"educator/core/migrations"
	"educator/pkg/events"
	"educator/pkg/testdb"
)

const (
	courseA = "aaaaaaaa-0000-0000-0000-000000000000"
	courseB = "bbbbbbbb-0000-0000-0000-000000000000"
	lesson1 = "11111111-0000-0000-0000-000000000000"
	lesson2 = "22222222-0000-0000-0000-000000000000"
	lessonB = "33333333-0000-0000-0000-000000000000"
	gone    = "99999999-0000-0000-0000-000000000000"
)

type fixture struct {
	t  *testing.T
	db *pgxpool.Pool
}

func (f fixture) user(email, role string) string {
	f.t.Helper()
	var id string
	if err := f.db.QueryRow(context.Background(),
		`INSERT INTO users (email, password_hash, role) VALUES ($1, 'x', $2) RETURNING id`, email, role).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f fixture) enroll(userID, courseID string) {
	f.t.Helper()
	if err := enrollment.NewRepository(f.db).Add(context.Background(),
		events.UserEnrolled{UserID: userID, CourseID: courseID, EnrolledAt: time.Now()}); err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) progress(userID, courseID, lessonID, status string) {
	f.t.Helper()
	if _, err := f.db.Exec(context.Background(), `
		INSERT INTO user_progress (user_id, lesson_id, course_id, status, completed_at)
		VALUES ($1, $2, $3, $4, CASE WHEN $4 = 'completed' THEN now() END)`,
		userID, lessonID, courseID, status); err != nil {
		f.t.Fatal(err)
	}
}

func TestRepository(t *testing.T) {
	db := testdb.Migrated(t, migrations.FS)
	f := fixture{t: t, db: db}
	ctx := context.Background()

	for _, c := range []events.CoursePublished{
		{Version: 1, CourseID: courseA, Title: "A", Lessons: []events.LessonRef{
			{ID: lesson2, Title: "Second", SortOrder: 2},
			{ID: lesson1, Title: "First", SortOrder: 1},
		}},
		{Version: 1, CourseID: courseB, Title: "B", Lessons: []events.LessonRef{{ID: lessonB, Title: "Only", SortOrder: 1}}},
	} {
		if _, err := course.NewRepository(db).Apply(ctx, c); err != nil {
			t.Fatal(err)
		}
	}

	idle := f.user("idle@example.com", "student")
	half := f.user("half@example.com", "student")
	started := f.user("started@example.com", "student")
	done := f.user("done@example.com", "student")
	admin := f.user("admin@example.com", "admin")
	for _, u := range []string{idle, half, started, done, admin} {
		f.enroll(u, courseA)
	}
	f.progress(half, courseA, lesson1, "completed")
	f.progress(half, courseA, gone, "completed") // lesson no longer published: ignored
	f.progress(started, courseA, lesson2, "started")
	f.progress(done, courseA, lesson1, "completed")
	f.progress(done, courseA, lesson2, "completed")
	f.progress(admin, courseA, lesson1, "completed") // admins never count
	f.enroll(done, courseB)
	// An enrollment copy whose user was deleted in Core.
	f.enroll("dddddddd-0000-0000-0000-000000000000", courseA)

	repo := stats.NewRepository(db)
	unknown := "cccccccc-0000-0000-0000-000000000000"
	totals, err := repo.Totals(ctx, []string{courseA, courseB, unknown})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]stats.CourseTotals{}
	for _, tt := range totals {
		got[tt.CourseID] = tt
	}
	want := map[string]stats.CourseTotals{
		courseA: {CourseID: courseA, TotalLessons: 2, Enrolled: 4, NotStarted: 1, InProgress: 2, Completed: 1, CompletedLessons: 3},
		courseB: {CourseID: courseB, TotalLessons: 1, Enrolled: 1, NotStarted: 1},
		unknown: {CourseID: unknown},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Totals =\n%+v\nwant\n%+v", got, want)
	}

	lessons, err := repo.Lessons(ctx, courseA)
	if err != nil {
		t.Fatal(err)
	}
	wantLessons := []stats.LessonTotals{
		{LessonID: lesson1, Title: "First", Started: 0, Completed: 2},
		{LessonID: lesson2, Title: "Second", Started: 1, Completed: 1},
	}
	if !reflect.DeepEqual(lessons, wantLessons) {
		t.Errorf("Lessons = %+v, want %+v", lessons, wantLessons)
	}

	if lessons, err := repo.Lessons(ctx, unknown); err != nil || len(lessons) != 0 {
		t.Errorf("Lessons of unknown course = %v, %v; want none", lessons, err)
	}
}
