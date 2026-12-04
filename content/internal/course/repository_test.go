package course_test

import (
	"context"
	"errors"
	"testing"

	"educator/content/internal/course"
	"educator/content/migrations"
	"educator/pkg/testdb"
)

func TestRepository(t *testing.T) {
	repo := course.NewRepository(testdb.Migrated(t, migrations.FS))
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

	if err := repo.Delete(ctx, created.ID); err != nil {
		t.Fatalf("Delete: %v", err)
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
