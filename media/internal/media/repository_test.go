package media_test

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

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
	// Storage keys are built from the returned ID, so it must not echo the caller's spelling.
	if upper, err := repo.Get(ctx, strings.ToUpper(in.ID)); err != nil || upper.ID != in.ID {
		t.Errorf("Get(uppercase ID) = %q, %v; want ID %q", upper.ID, err, in.ID)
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

// takeOutbox returns "topic key payload" for every outbox row, oldest first, and
// empties the outbox.
func takeOutbox(t *testing.T, db *pgxpool.Pool) []string {
	t.Helper()
	rows, err := db.Query(context.Background(), `DELETE FROM outbox RETURNING id, topic || ' ' || key || ' ' || payload::text`)
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		ID   int64
		Text string
	}
	got, err := pgx.CollectRows(rows, pgx.RowToStructByPos[row])
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(got, func(a, b row) int { return cmp.Compare(a.ID, b.ID) })
	out := []string{}
	for _, r := range got {
		out = append(out, r.Text)
	}
	return out
}

func TestRepositoryEvents(t *testing.T) {
	db := testdb.Migrated(t, migrations.FS)
	repo := media.NewRepository(db)
	ctx := context.Background()
	const videoID, imageID = "019aee5e-0000-7000-8000-0000000000b1", "019aee5e-0000-7000-8000-0000000000b2"

	if _, err := repo.Create(ctx, media.Item{ID: videoID, Type: media.TypeVideo, StorageKey: videoID + "/original.mp4",
		ContentType: "video/mp4", SizeBytes: 10, Status: media.StatusProcessing}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Create(ctx, media.Item{ID: imageID, Type: media.TypeImage, StorageKey: imageID + "/original.png",
		ContentType: "image/png", SizeBytes: 10, Status: media.StatusReady}); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`media.uploaded ` + videoID + ` {"media_id": "` + videoID + `"}`,
		`media.processed ` + imageID + ` {"type": "image", "status": "ready", "media_id": "` + imageID + `"}`,
	}
	if got := takeOutbox(t, db); !slices.Equal(got, want) {
		t.Errorf("after Create: outbox = %q, want %q", got, want)
	}

	for range 2 { // the second call finds the video no longer processing: no second event
		if _, err := repo.FinishProcessing(ctx, videoID, media.StatusFailed); err != nil {
			t.Fatal(err)
		}
	}
	want = []string{`media.processed ` + videoID + ` {"type": "video", "status": "failed", "media_id": "` + videoID + `"}`}
	if got := takeOutbox(t, db); !slices.Equal(got, want) {
		t.Errorf("after FinishProcessing: outbox = %q, want %q", got, want)
	}

	// A failed insert leaves no event behind.
	if _, err := repo.Create(ctx, media.Item{ID: videoID, Type: media.TypeVideo, StorageKey: "other", ContentType: "video/mp4",
		SizeBytes: 1, Status: media.StatusProcessing}); err == nil {
		t.Fatal("Create with a duplicate ID: want error")
	}
	if got := takeOutbox(t, db); len(got) != 0 {
		t.Errorf("outbox after a failed Create = %q, want empty", got)
	}
}
