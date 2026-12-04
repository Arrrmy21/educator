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

	repo := enrollment.NewRepository(db)
	if ok, err := repo.IsEnrolled(ctx, e.UserID, e.CourseID); err != nil || !ok {
		t.Errorf("IsEnrolled = %v, %v; want true", ok, err)
	}
	if ok, err := repo.IsEnrolled(ctx, e.UserID, "33333333-3333-3333-3333-333333333333"); err != nil || ok {
		t.Errorf("IsEnrolled for another course = %v, %v; want false", ok, err)
	}

	if err := svc.HandleUserEnrolled(ctx, events.Envelope{}, events.UserEnrolled{UserID: "bad", CourseID: e.CourseID}); err == nil {
		t.Error("a malformed user ID was accepted")
	}
}

// With several Core replicas, user.enrolled and course.deleted for one course can be
// handled at once. The enrollment must wait for the deletion and then be dropped, or
// the deletion's cleanup would miss it.
func TestAddWaitsForConcurrentCourseDelete(t *testing.T) {
	db := testdb.Migrated(t, migrations.FS)
	repo := enrollment.NewRepository(db)
	ctx := context.Background()
	const courseID = "22222222-2222-2222-2222-222222222222"

	// What course.DeleteCourse does first: the course lock, then the tombstone.
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, courseID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO course_cache (course_id, title, version, deleted_at) VALUES ($1, '', 1, now())`, courseID); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		done <- repo.Add(ctx, events.UserEnrolled{UserID: "11111111-1111-1111-1111-111111111111", CourseID: courseID, EnrolledAt: time.Now()})
	}()
	deadline := time.Now().Add(10 * time.Second)
	for {
		select {
		case err := <-done:
			t.Fatalf("Add returned before the deletion committed: %v", err)
		default:
		}
		var waiting int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE wait_event_type = 'Lock' AND query LIKE '%pg_advisory_xact_lock%' AND pid <> pg_backend_pid()`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Add never waited for the course lock")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM enrollments`).Scan(&n); err != nil || n != 0 {
		t.Errorf("enrollments = %d, %v; want 0 for a deleted course", n, err)
	}
}
