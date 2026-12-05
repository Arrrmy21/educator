package media_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"educator/media/internal/media"
	"educator/media/migrations"
	"educator/pkg/testdb"
)

func TestRepositoryCreate(t *testing.T) {
	db := testdb.Migrated(t, migrations.FS)
	repo := media.NewRepository(db)
	ctx := context.Background()

	in := media.Item{
		ID: "019aee5e-0000-7000-8000-000000000001", Type: media.TypeVideo, StorageKey: "019aee5e-0000-7000-8000-000000000001/original.mp4",
		ContentType: "video/mp4", SizeBytes: 1234, Status: media.StatusProcessing,
	}
	before := time.Now().Add(-time.Minute)
	got, err := repo.Create(ctx, in)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if got.CreatedAt.Before(before) {
		t.Errorf("created_at = %v, want the insert time", got.CreatedAt)
	}
	want := in
	want.CreatedAt = got.CreatedAt
	if got != want {
		t.Errorf("Create = %+v, want %+v", got, want)
	}

	var typ, key, contentType, status string
	var size int64
	err = db.QueryRow(ctx, `SELECT type, storage_key, content_type, size_bytes, status FROM media_items WHERE id = $1`, in.ID).
		Scan(&typ, &key, &contentType, &size, &status)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if typ != "video" || key != in.StorageKey || contentType != "video/mp4" || size != 1234 || status != "processing" {
		t.Errorf("row = %s %s %s %d %s, want the inserted values", typ, key, contentType, size, status)
	}

	if _, err := repo.Create(ctx, in); err == nil {
		t.Error("Create with a duplicate ID: want error")
	}

	fetched, err := repo.Get(ctx, in.ID)
	if err != nil || fetched != got {
		t.Errorf("Get = %+v, %v; want %+v", fetched, err, got)
	}
	for _, id := range []string{"019aee5e-0000-7000-8000-00000000ffff", "not-a-uuid"} {
		if _, err := repo.Get(ctx, id); !errors.Is(err, media.ErrNotFound) {
			t.Errorf("Get(%q): err = %v, want ErrNotFound", id, err)
		}
	}

	steps := []struct {
		status      media.Status
		wantChanged bool
	}{
		{media.StatusReady, true},
		{media.StatusFailed, false}, // no longer processing: the first outcome stays
	}
	for _, s := range steps {
		changed, err := repo.FinishProcessing(ctx, in.ID, s.status)
		if err != nil || changed != s.wantChanged {
			t.Errorf("FinishProcessing(%s) = %v, %v; want %v", s.status, changed, err, s.wantChanged)
		}
	}
	if fetched, _ := repo.Get(ctx, in.ID); fetched.Status != media.StatusReady {
		t.Errorf("status = %s, want ready", fetched.Status)
	}
}
