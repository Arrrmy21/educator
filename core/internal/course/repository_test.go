package course_test

import (
	"context"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"educator/core/internal/course"
	"educator/core/migrations"
	"educator/pkg/events"
	"educator/pkg/testdb"
)

const courseID = "22222222-2222-2222-2222-222222222222"

func lessonsOf(t *testing.T, db *pgxpool.Pool) (title string, lessons []string) {
	t.Helper()
	ctx := context.Background()
	if err := db.QueryRow(ctx, `SELECT title FROM course_cache WHERE course_id = $1`, courseID).Scan(&title); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(ctx, `SELECT title FROM course_cache_lessons WHERE course_id = $1 ORDER BY sort_order`, courseID)
	if err != nil {
		t.Fatal(err)
	}
	lessons, err = pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return title, lessons
}

func snap(version int64, title string, lessons ...string) events.CoursePublished {
	ids := []string{
		"a0000000-0000-0000-0000-000000000001",
		"a0000000-0000-0000-0000-000000000002",
		"a0000000-0000-0000-0000-000000000003",
	}
	s := events.CoursePublished{Version: version, CourseID: courseID, Title: title, Lessons: []events.LessonRef{}}
	for i, l := range lessons {
		s.Lessons = append(s.Lessons, events.LessonRef{ID: ids[i], Title: l, SortOrder: i})
	}
	return s
}

func TestApply(t *testing.T) {
	db := testdb.Migrated(t, migrations.FS)
	repo := course.NewRepository(db)
	svc := course.NewService(repo)
	ctx := context.Background()

	steps := []struct {
		name        string
		snap        events.CoursePublished
		wantApplied bool
		wantTitle   string
		wantLessons []string
	}{
		{"first snapshot", snap(5, "Go", "Intro", "Types"), true, "Go", []string{"Intro", "Types"}},
		{"redelivered", snap(5, "Go", "Intro", "Types"), false, "Go", []string{"Intro", "Types"}},
		{"newer replaces lessons", snap(9, "Go 2", "Intro", "Types", "Maps"), true, "Go 2", []string{"Intro", "Types", "Maps"}},
		{"older arrives late", snap(7, "Go old", "Intro"), false, "Go 2", []string{"Intro", "Types", "Maps"}},
		{"newest removes lessons", snap(12, "Go 3", "Types"), true, "Go 3", []string{"Types"}},
		{"all lessons unpublished", snap(13, "Go 3"), true, "Go 3", []string{}},
	}
	for _, st := range steps {
		applied, err := repo.Apply(ctx, st.snap)
		if err != nil {
			t.Fatalf("%s: Apply: %v", st.name, err)
		}
		title, lessons := lessonsOf(t, db)
		if applied != st.wantApplied || title != st.wantTitle || !slices.Equal(lessons, st.wantLessons) {
			t.Errorf("%s: applied = %v, title = %q, lessons = %v; want %v, %q, %v",
				st.name, applied, title, lessons, st.wantApplied, st.wantTitle, st.wantLessons)
		}
	}

	if err := svc.HandleCoursePublished(ctx, events.Envelope{}, snap(20, "Go 4", "Intro")); err != nil {
		t.Fatal(err)
	}
	if title, lessons := lessonsOf(t, db); title != "Go 4" || !slices.Equal(lessons, []string{"Intro"}) {
		t.Errorf("via the handler: title = %q, lessons = %v", title, lessons)
	}
}
