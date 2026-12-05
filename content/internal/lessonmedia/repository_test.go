package lessonmedia_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"educator/content/internal/lesson"
	"educator/content/internal/lessonmedia"
	"educator/content/migrations"
	"educator/pkg/testdb"
)

// newLesson inserts a lesson in a new course and returns both IDs.
func newLesson(t *testing.T, db *pgxpool.Pool) (courseID, lessonID string) {
	t.Helper()
	err := db.QueryRow(context.Background(), `
		WITH c AS (INSERT INTO courses (title) VALUES ('Go') RETURNING id)
		INSERT INTO lessons (course_id, title, sort_order) SELECT id, 'Intro', 0 FROM c RETURNING course_id, id`).Scan(&courseID, &lessonID)
	if err != nil {
		t.Fatal(err)
	}
	return courseID, lessonID
}

func mediaIDs(items []lessonmedia.Media) []string {
	out := []string{}
	for _, m := range items {
		out = append(out, m.ID)
	}
	return out
}

func TestRepository(t *testing.T) {
	db := testdb.Migrated(t, migrations.FS)
	repo := lessonmedia.NewRepository(db)
	ctx := context.Background()

	load := func(t *testing.T, lessonID string, readyOnly bool) []lessonmedia.Media {
		t.Helper()
		byLesson, err := lessonmedia.Load(ctx, db, []string{lessonID}, readyOnly)
		if err != nil {
			t.Fatal(err)
		}
		return byLesson[lessonID]
	}

	t.Run("attach appends as processing", func(t *testing.T) {
		_, l := newLesson(t, db)
		for _, id := range []string{m2, m1, m3} {
			m, err := repo.Attach(ctx, l, id)
			if err != nil {
				t.Fatal(err)
			}
			if m != (lessonmedia.Media{ID: id, Status: lessonmedia.StatusProcessing}) {
				t.Errorf("attached = %+v", m)
			}
		}
		if got := mediaIDs(load(t, l, false)); !slices.Equal(got, []string{m2, m1, m3}) {
			t.Errorf("order = %v", got)
		}
	})

	t.Run("attach twice, in any spelling", func(t *testing.T) {
		_, l := newLesson(t, db)
		if _, err := repo.Attach(ctx, l, m1); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.Attach(ctx, l, strings.ReplaceAll(m1, "-", "_")); !errors.Is(err, lessonmedia.ErrAlreadyAttached) {
			t.Errorf("err = %v, want ErrAlreadyAttached", err)
		}
	})

	t.Run("same media on two lessons", func(t *testing.T) {
		_, a := newLesson(t, db)
		_, b := newLesson(t, db)
		for _, l := range []string{a, b} {
			if _, err := repo.Attach(ctx, l, m1); err != nil {
				t.Errorf("lesson %s: %v", l, err)
			}
		}
	})

	t.Run("hidden lessons", func(t *testing.T) {
		_, deletedLesson := newLesson(t, db)
		if _, err := db.Exec(ctx, `UPDATE lessons SET deleted_at = now() WHERE id = $1`, deletedLesson); err != nil {
			t.Fatal(err)
		}
		deletedCourse, lessonOfDeleted := newLesson(t, db)
		if _, err := db.Exec(ctx, `UPDATE courses SET deleted_at = now() WHERE id = $1`, deletedCourse); err != nil {
			t.Fatal(err)
		}
		for name, l := range map[string]string{
			"deleted lesson":           deletedLesson,
			"lesson of deleted course": lessonOfDeleted,
			"unknown lesson":           "00000000-0000-0000-0000-000000000000",
			"malformed ID":             "not-a-uuid",
		} {
			t.Run(name, func(t *testing.T) {
				if _, err := repo.Attach(ctx, l, m1); !errors.Is(err, lesson.ErrNotFound) {
					t.Errorf("Attach err = %v, want lesson.ErrNotFound", err)
				}
				if err := repo.Detach(ctx, l, m1); !errors.Is(err, lesson.ErrNotFound) {
					t.Errorf("Detach err = %v, want lesson.ErrNotFound", err)
				}
				if _, err := repo.Reorder(ctx, l, []string{}); !errors.Is(err, lesson.ErrNotFound) {
					t.Errorf("Reorder err = %v, want lesson.ErrNotFound", err)
				}
			})
		}
	})

	t.Run("detach", func(t *testing.T) {
		_, l := newLesson(t, db)
		for _, id := range []string{m1, m2} {
			if _, err := repo.Attach(ctx, l, id); err != nil {
				t.Fatal(err)
			}
		}
		if err := repo.Detach(ctx, l, m1); err != nil {
			t.Fatal(err)
		}
		if err := repo.Detach(ctx, l, m1); !errors.Is(err, lessonmedia.ErrNotAttached) {
			t.Errorf("second detach err = %v, want ErrNotAttached", err)
		}
		if got := mediaIDs(load(t, l, false)); !slices.Equal(got, []string{m2}) {
			t.Errorf("left = %v, want [%s]", got, m2)
		}
		// Attaching again after a detach goes to the end.
		if _, err := repo.Attach(ctx, l, m1); err != nil {
			t.Fatal(err)
		}
		if got := mediaIDs(load(t, l, false)); !slices.Equal(got, []string{m2, m1}) {
			t.Errorf("order = %v", got)
		}
	})

	t.Run("reorder", func(t *testing.T) {
		_, l := newLesson(t, db)
		for _, id := range []string{m1, m2, m3} {
			if _, err := repo.Attach(ctx, l, id); err != nil {
				t.Fatal(err)
			}
		}
		items, err := repo.Reorder(ctx, strings.ToUpper(l), []string{m3, strings.ToUpper(m1), strings.ReplaceAll(m2, "-", "_")})
		if err != nil {
			t.Fatal(err)
		}
		want := []string{m3, m1, m2}
		if got := mediaIDs(items); !slices.Equal(got, want) {
			t.Errorf("returned = %v, want %v", got, want)
		}
		if got := mediaIDs(load(t, l, false)); !slices.Equal(got, want) {
			t.Errorf("stored = %v, want %v", got, want)
		}
		for name, ids := range map[string][]string{
			"missing an item": {m3, m1},
			"unknown item":    {m3, m1, "44444444-4444-4444-4444-444444444444"},
			"extra item":      {m3, m1, m2, "44444444-4444-4444-4444-444444444444"},
		} {
			if _, err := repo.Reorder(ctx, l, ids); !errors.Is(err, lessonmedia.ErrListMismatch) {
				t.Errorf("%s: err = %v, want ErrListMismatch", name, err)
			}
		}
		if got := mediaIDs(load(t, l, false)); !slices.Equal(got, want) {
			t.Errorf("after rejected reorders = %v, want %v", got, want)
		}
	})

	t.Run("reorder of a lesson without media", func(t *testing.T) {
		_, l := newLesson(t, db)
		items, err := repo.Reorder(ctx, l, []string{})
		if err != nil || items == nil || len(items) != 0 {
			t.Errorf("items = %#v, err = %v; want empty, non-nil", items, err)
		}
	})

	t.Run("concurrent attaches keep distinct positions", func(t *testing.T) {
		_, l := newLesson(t, db)
		ids := []string{m1, m2, m3, "44444444-4444-4444-4444-444444444444", "55555555-5555-5555-5555-555555555555"}
		var wg sync.WaitGroup
		for _, id := range ids {
			wg.Go(func() {
				if _, err := repo.Attach(ctx, l, id); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		var distinct int
		if err := db.QueryRow(ctx, `SELECT count(DISTINCT sort_order) FROM lesson_media WHERE lesson_id = $1`, l).Scan(&distinct); err != nil {
			t.Fatal(err)
		}
		if distinct != len(ids) {
			t.Errorf("distinct positions = %d, want %d", distinct, len(ids))
		}
	})

	t.Run("record and load statuses", func(t *testing.T) {
		_, l := newLesson(t, db)
		const (
			video = "66666666-6666-6666-6666-666666666666"
			image = "77777777-7777-7777-7777-777777777777"
			fail  = "88888888-8888-8888-8888-888888888888"
			wait  = "99999999-9999-9999-9999-999999999999"
		)
		for _, id := range []string{video, image, fail, wait} {
			if _, err := repo.Attach(ctx, l, id); err != nil {
				t.Fatal(err)
			}
		}
		records := []struct {
			id string
			t  lessonmedia.Type
			s  lessonmedia.Status
		}{
			{video, lessonmedia.TypeVideo, lessonmedia.StatusReady},
			{image, lessonmedia.TypeImage, lessonmedia.StatusReady},
			{fail, lessonmedia.TypeVideo, lessonmedia.StatusFailed},
			{video, lessonmedia.TypeVideo, lessonmedia.StatusReady}, // a redelivery
		}
		for _, r := range records {
			if err := repo.Record(ctx, r.id, r.t, r.s); err != nil {
				t.Fatal(err)
			}
		}
		all := []lessonmedia.Media{
			{ID: video, Type: lessonmedia.TypeVideo, Status: lessonmedia.StatusReady},
			{ID: image, Type: lessonmedia.TypeImage, Status: lessonmedia.StatusReady},
			{ID: fail, Type: lessonmedia.TypeVideo, Status: lessonmedia.StatusFailed},
			{ID: wait, Status: lessonmedia.StatusProcessing},
		}
		if got := load(t, l, false); !slices.Equal(got, all) {
			t.Errorf("all = %+v, want %+v", got, all)
		}
		if got := load(t, l, true); !slices.Equal(got, all[:2]) {
			t.Errorf("ready only = %+v, want %+v", got, all[:2])
		}
		// A media item recorded before it is attached is known at once.
		if err := repo.Record(ctx, "aaaaaaaa-0000-0000-0000-000000000000", lessonmedia.TypeImage, lessonmedia.StatusReady); err != nil {
			t.Fatal(err)
		}
		m, err := repo.Attach(ctx, l, "aaaaaaaa-0000-0000-0000-000000000000")
		if err != nil || m.Type != lessonmedia.TypeImage || m.Status != lessonmedia.StatusReady {
			t.Errorf("attach after record = %+v, %v", m, err)
		}
	})

	t.Run("load of no lessons", func(t *testing.T) {
		byLesson, err := lessonmedia.Load(ctx, db, nil, false)
		if err != nil || len(byLesson) != 0 {
			t.Errorf("Load = %v, %v", byLesson, err)
		}
	})
}
