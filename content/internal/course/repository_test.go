package course_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"educator/content/internal/course"
	"educator/content/migrations"
	"educator/pkg/testdb"
)

// takeEvents returns the topic and key of every outbox row, oldest first, and empties
// the outbox.
func takeEvents(t *testing.T, db *pgxpool.Pool) []string {
	t.Helper()
	ctx := context.Background()
	rows, err := db.Query(ctx, `SELECT topic || ' ' || key FROM outbox ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM outbox`); err != nil {
		t.Fatal(err)
	}
	if out == nil {
		out = []string{}
	}
	return out
}

func TestRepository(t *testing.T) {
	db := testdb.Migrated(t, migrations.FS)
	repo := course.NewRepository(db)
	ctx := context.Background()

	created, err := repo.Create(ctx, "Go basics", "Intro")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID == "" || created.Status != course.StatusDraft || !created.CreatedAt.Equal(created.UpdatedAt) {
		t.Errorf("created = %+v, want generated ID, draft, updated_at = created_at", created)
	}

	updated, err := repo.Update(ctx, created.ID, "Go 2", "", course.StatusPublished)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Title != "Go 2" || updated.Description != "" || updated.Status != course.StatusPublished {
		t.Errorf("updated = %+v", updated)
	}
	if !updated.CreatedAt.Equal(created.CreatedAt) || !updated.UpdatedAt.After(created.UpdatedAt) {
		t.Errorf("timestamps: created %v/%v, updated %v/%v; want created_at kept, updated_at later",
			created.CreatedAt, created.UpdatedAt, updated.CreatedAt, updated.UpdatedAt)
	}

	if got := takeEvents(t, db); !slices.Equal(got, []string{"course.published " + created.ID}) {
		t.Errorf("events after publishing = %v, want one snapshot", got)
	}
	if _, err := repo.Update(ctx, created.ID, "Go 2", "", course.StatusDraft); err != nil {
		t.Fatal(err)
	}
	if got := takeEvents(t, db); len(got) != 0 {
		t.Errorf("events after unpublishing = %v, want none", got)
	}

	if err := repo.Delete(ctx, created.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	var payload struct {
		Version  int64  `json:"version"`
		CourseID string `json:"course_id"`
	}
	if err := db.QueryRow(ctx, `SELECT payload FROM outbox WHERE topic = 'course.deleted' AND key = $1`, created.ID).Scan(&payload); err != nil {
		t.Fatalf("course.deleted not stored: %v", err)
	}
	// One snapshot (version 1) was emitted above; the deletion must come after it.
	if payload.CourseID != created.ID || payload.Version != 2 {
		t.Errorf("course.deleted = %+v, want version 2 for %s", payload, created.ID)
	}
	if got := takeEvents(t, db); len(got) != 1 {
		t.Errorf("events after deleting = %v, want only course.deleted", got)
	}

	notFound := []struct {
		name string
		run  func() error
	}{
		{"update deleted", func() error {
			_, err := repo.Update(ctx, created.ID, "x", "", course.StatusDraft)
			return err
		}},
		{"delete deleted", func() error { return repo.Delete(ctx, created.ID) }},
		{"update unknown", func() error {
			_, err := repo.Update(ctx, "00000000-0000-0000-0000-000000000000", "x", "", course.StatusDraft)
			return err
		}},
		{"delete unknown", func() error { return repo.Delete(ctx, "00000000-0000-0000-0000-000000000000") }},
		{"update malformed ID", func() error {
			_, err := repo.Update(ctx, "not-a-uuid", "x", "", course.StatusDraft)
			return err
		}},
		{"delete malformed ID", func() error { return repo.Delete(ctx, "not-a-uuid") }},
	}
	for _, nf := range notFound {
		if err := nf.run(); !errors.Is(err, course.ErrNotFound) {
			t.Errorf("%s: err = %v, want ErrNotFound", nf.name, err)
		}
	}
}
