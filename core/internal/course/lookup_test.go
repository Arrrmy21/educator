package course_test

import (
	"context"
	"errors"
	"testing"

	"educator/core/internal/course"
	"educator/core/migrations"
	"educator/pkg/testdb"
)

func TestCourseOfLesson(t *testing.T) {
	db := testdb.Migrated(t, migrations.FS)
	repo := course.NewRepository(db)
	ctx := context.Background()
	if _, err := repo.Apply(ctx, snap(1, "Go", "Intro")); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.CourseOfLesson(ctx, "a0000000-0000-0000-0000-000000000001"); err != nil || got != courseID {
		t.Errorf("published lesson: %q, %v; want %s", got, err, courseID)
	}
	for _, id := range []string{"a0000000-0000-0000-0000-000000000009", "not-a-uuid"} {
		if _, err := repo.CourseOfLesson(ctx, id); !errors.Is(err, course.ErrLessonNotFound) {
			t.Errorf("%q: err = %v, want ErrLessonNotFound", id, err)
		}
	}
	// A newer snapshot without the lesson (unpublished or deleted) removes it.
	if _, err := repo.Apply(ctx, snap(2, "Go")); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CourseOfLesson(ctx, "a0000000-0000-0000-0000-000000000001"); !errors.Is(err, course.ErrLessonNotFound) {
		t.Errorf("after removal: err = %v, want ErrLessonNotFound", err)
	}
}
