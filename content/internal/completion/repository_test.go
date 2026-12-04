package completion_test

import (
	"context"
	"testing"
	"time"

	"educator/content/internal/completion"
	"educator/content/migrations"
	"educator/pkg/events"
	"educator/pkg/testdb"
)

func TestRecordIsIdempotent(t *testing.T) {
	db := testdb.Migrated(t, migrations.FS)
	svc := completion.NewService(completion.NewRepository(db))
	ctx := context.Background()

	first := events.LessonCompleted{
		UserID:      "11111111-1111-1111-1111-111111111111",
		CourseID:    "22222222-2222-2222-2222-222222222222",
		LessonID:    "33333333-3333-3333-3333-333333333333",
		CompletedAt: time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC),
	}
	again := first
	again.CompletedAt = first.CompletedAt.Add(time.Hour)
	for _, c := range []events.LessonCompleted{first, again, first} {
		if err := svc.HandleLessonCompleted(ctx, events.Envelope{}, c); err != nil {
			t.Fatalf("HandleLessonCompleted: %v", err)
		}
	}

	var n int
	var completedAt time.Time
	if err := db.QueryRow(ctx, `SELECT count(*), min(completed_at) FROM lesson_completions`).Scan(&n, &completedAt); err != nil {
		t.Fatal(err)
	}
	if n != 1 || !completedAt.Equal(first.CompletedAt) {
		t.Errorf("rows = %d, completed_at = %v; want one row keeping the first time", n, completedAt)
	}

	other := first
	other.UserID = "44444444-4444-4444-4444-444444444444"
	if err := svc.HandleLessonCompleted(ctx, events.Envelope{}, other); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT count(*) FROM lesson_completions WHERE lesson_id = $1`, first.LessonID).Scan(&n); err != nil || n != 2 {
		t.Errorf("completions of the lesson = %d, %v; want 2", n, err)
	}
}
