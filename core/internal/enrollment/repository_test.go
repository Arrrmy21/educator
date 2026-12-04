package enrollment_test

import (
	"context"
	"testing"
	"time"

	"educator/core/internal/enrollment"
	"educator/core/migrations"
	"educator/pkg/events"
	"educator/pkg/testdb"
)

func TestHandleUserEnrolledIsIdempotent(t *testing.T) {
	db := testdb.Migrated(t, migrations.FS)
	svc := enrollment.NewService(enrollment.NewRepository(db))
	ctx := context.Background()

	e := events.UserEnrolled{
		UserID:     "11111111-1111-1111-1111-111111111111",
		CourseID:   "22222222-2222-2222-2222-222222222222",
		EnrolledAt: time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC),
	}
	for range 2 {
		if err := svc.HandleUserEnrolled(ctx, events.Envelope{}, e); err != nil {
			t.Fatalf("HandleUserEnrolled: %v", err)
		}
	}
	var n int
	var enrolledAt time.Time
	if err := db.QueryRow(ctx, `SELECT count(*), min(enrolled_at) FROM enrollments`).Scan(&n, &enrolledAt); err != nil {
		t.Fatal(err)
	}
	if n != 1 || !enrolledAt.Equal(e.EnrolledAt) {
		t.Errorf("rows = %d, enrolled_at = %v; want one row at %v", n, enrolledAt, e.EnrolledAt)
	}

	if err := svc.HandleUserEnrolled(ctx, events.Envelope{}, events.UserEnrolled{UserID: "bad", CourseID: e.CourseID}); err == nil {
		t.Error("a malformed user ID was accepted")
	}
}
