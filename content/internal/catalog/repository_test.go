package catalog_test

import (
	"context"
	"encoding/base64"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"educator/content/internal/catalog"
	"educator/content/internal/lessonmedia"
	"educator/content/migrations"
	"educator/pkg/testdb"
)

type seed struct {
	db *pgxpool.Pool
	t  *testing.T
}

// course inserts a course created at the given offset (seconds) from a fixed time, so
// tests control the list order; equal offsets make created_at ties.
func (s seed) course(title, status string, at int, deleted bool) string {
	s.t.Helper()
	var id string
	err := s.db.QueryRow(context.Background(), `
		INSERT INTO courses (title, description, status, created_at, deleted_at)
		VALUES ($1, $1 || ' description', $2,
		        '2026-12-01T00:00:00Z'::timestamptz + make_interval(secs => $3),
		        CASE WHEN $4 THEN now() END)
		RETURNING id`, title, status, at, deleted).Scan(&id)
	if err != nil {
		s.t.Fatal(err)
	}
	return id
}

func (s seed) lesson(courseID, title, status string, sortOrder int, deleted bool) string {
	s.t.Helper()
	var id string
	err := s.db.QueryRow(context.Background(), `
		INSERT INTO lessons (course_id, title, content, sort_order, status, deleted_at)
		VALUES ($1, $2, $2 || ' body', $3, $4, CASE WHEN $5 THEN now() END)
		RETURNING id`, courseID, title, sortOrder, status, deleted).Scan(&id)
	if err != nil {
		s.t.Fatal(err)
	}
	return id
}

func TestRepositoryList(t *testing.T) {
	db := testdb.Migrated(t, migrations.FS)
	repo := catalog.NewRepository(db)
	ctx := context.Background()
	s := seed{db: db, t: t}

	if items, next, err := repo.List(ctx, "", 20); err != nil || len(items) != 0 || next != "" {
		t.Fatalf("empty catalog: items = %v, next = %q, err = %v", items, next, err)
	}

	newest := s.course("Newest", "published", 30, false)
	s.course("Draft", "draft", 25, false)
	s.course("Deleted", "published", 22, true)
	tieA := s.course("Tie A", "published", 20, false)
	tieB := s.course("Tie B", "published", 20, false)
	tieC := s.course("Tie C", "published", 20, false)
	oldest := s.course("Oldest", "published", 10, false)

	ties := []string{tieA, tieB, tieC}
	slices.Sort(ties)
	slices.Reverse(ties) // id DESC within equal created_at
	want := append(append([]string{newest}, ties...), oldest)

	t.Run("one page holds everything", func(t *testing.T) {
		items, next, err := repo.List(ctx, "", 20)
		if err != nil {
			t.Fatal(err)
		}
		if got := ids(items); !slices.Equal(got, want) || next != "" {
			t.Errorf("ids = %v, next = %q; want %v and no next page", got, next, want)
		}
		if items[0].Title != "Newest" || items[0].Description != "Newest description" || items[0].CreatedAt.IsZero() {
			t.Errorf("first item = %+v", items[0])
		}
	})

	t.Run("pages split inside created_at ties", func(t *testing.T) {
		for _, limit := range []int{1, 2, 3, 4} {
			var got []string
			cursor := ""
			for pages := 0; ; pages++ {
				if pages > len(want) {
					t.Fatalf("limit %d: paging does not terminate", limit)
				}
				items, next, err := repo.List(ctx, cursor, limit)
				if err != nil {
					t.Fatalf("limit %d: %v", limit, err)
				}
				if len(items) > limit {
					t.Fatalf("limit %d: page has %d items", limit, len(items))
				}
				got = append(got, ids(items)...)
				if next == "" {
					break
				}
				cursor = next
			}
			if !slices.Equal(got, want) {
				t.Errorf("limit %d: ids = %v, want %v", limit, got, want)
			}
		}
	})

	t.Run("exact fit has no next page", func(t *testing.T) {
		if _, next, err := repo.List(ctx, "", len(want)); err != nil || next != "" {
			t.Errorf("next = %q, err = %v; want no next page", next, err)
		}
	})

	t.Run("invalid cursors", func(t *testing.T) {
		b64 := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
		for _, c := range []string{
			"not base64!",
			b64("no separator"),
			b64("yesterday|" + newest),
			b64("2026-12-01T00:00:00Z|not-a-uuid"),
		} {
			if _, _, err := repo.List(ctx, c, 20); !errors.Is(err, catalog.ErrInvalidCursor) {
				t.Errorf("cursor %q: err = %v, want ErrInvalidCursor", c, err)
			}
		}
	})
}

func TestRepositoryGet(t *testing.T) {
	db := testdb.Migrated(t, migrations.FS)
	repo := catalog.NewRepository(db)
	ctx := context.Background()
	s := seed{db: db, t: t}

	course := s.course("Go", "published", 0, false)
	third := s.lesson(course, "Third", "published", 5, false)
	first := s.lesson(course, "First", "published", 0, false)
	secondA := s.lesson(course, "Second A", "published", 1, false) // tie on sort_order: creation order
	secondB := s.lesson(course, "Second B", "published", 1, false)
	if _, err := db.Exec(ctx, `UPDATE lessons SET created_at = created_at + interval '1 second' WHERE id = $1`, secondB); err != nil {
		t.Fatal(err)
	}
	s.lesson(course, "Draft", "draft", 2, false)
	s.lesson(course, "Deleted", "published", 3, true)
	wantIDs := []string{first, secondA, secondB, third}

	t.Run("content has bodies in order", func(t *testing.T) {
		c, err := repo.Get(ctx, course, true)
		if err != nil {
			t.Fatal(err)
		}
		if c.ID != course || c.Title != "Go" || c.Description != "Go description" {
			t.Errorf("course = %+v", c)
		}
		if got := lessonIDs(c.Lessons); !slices.Equal(got, wantIDs) {
			t.Fatalf("lessons = %v, want %v", got, wantIDs)
		}
		if l := c.Lessons[0]; l.Title != "First" || l.Content != "First body" || l.SortOrder != 0 {
			t.Errorf("first lesson = %+v", l)
		}
	})

	const (
		readyVideo = "11111111-1111-1111-1111-111111111111"
		readyImage = "22222222-2222-2222-2222-222222222222"
		failed     = "33333333-3333-3333-3333-333333333333"
		pending    = "44444444-4444-4444-4444-444444444444"
	)
	for _, q := range []string{
		`INSERT INTO lesson_media (lesson_id, media_id, sort_order) VALUES
			('` + first + `', '` + readyImage + `', 1), ('` + first + `', '` + readyVideo + `', 0),
			('` + first + `', '` + failed + `', 2), ('` + first + `', '` + pending + `', 3)`,
		`INSERT INTO media_cache (media_id, type, status) VALUES
			('` + readyVideo + `', 'video', 'ready'), ('` + readyImage + `', 'image', 'ready'), ('` + failed + `', 'video', 'failed')`,
	} {
		if _, err := db.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("content has only ready media, in order", func(t *testing.T) {
		c, err := repo.Get(ctx, course, true)
		if err != nil {
			t.Fatal(err)
		}
		want := []lessonmedia.Media{
			{ID: readyVideo, Type: lessonmedia.TypeVideo, Status: lessonmedia.StatusReady},
			{ID: readyImage, Type: lessonmedia.TypeImage, Status: lessonmedia.StatusReady},
		}
		if got := c.Lessons[0].Media; !slices.Equal(got, want) {
			t.Errorf("media = %+v, want %+v", got, want)
		}
		if got := c.Lessons[1].Media; len(got) != 0 {
			t.Errorf("second lesson media = %+v, want none", got)
		}
	})

	t.Run("preview has no bodies or media", func(t *testing.T) {
		c, err := repo.Get(ctx, course, false)
		if err != nil {
			t.Fatal(err)
		}
		if got := lessonIDs(c.Lessons); !slices.Equal(got, wantIDs) {
			t.Fatalf("lessons = %v, want %v", got, wantIDs)
		}
		for _, l := range c.Lessons {
			if l.Content != "" || l.Title == "" || l.Media != nil {
				t.Errorf("lesson = %+v, want title, no content and no media", l)
			}
		}
	})

	t.Run("course without visible lessons", func(t *testing.T) {
		empty := s.course("Empty", "published", 0, false)
		s.lesson(empty, "Draft only", "draft", 0, false)
		c, err := repo.Get(ctx, empty, true)
		if err != nil || c.ID != empty || len(c.Lessons) != 0 {
			t.Errorf("course = %+v, err = %v; want course with no lessons", c, err)
		}
	})

	draft := s.course("Draft", "draft", 0, false)
	s.lesson(draft, "Published lesson", "published", 0, false)
	deleted := s.course("Deleted", "published", 0, true)
	s.lesson(deleted, "Published lesson", "published", 0, false)
	for name, id := range map[string]string{
		"draft course":   draft,
		"deleted course": deleted,
		"unknown course": "00000000-0000-0000-0000-000000000000",
		"malformed ID":   "not-a-uuid",
	} {
		t.Run(name, func(t *testing.T) {
			for _, withContent := range []bool{false, true} {
				if _, err := repo.Get(ctx, id, withContent); !errors.Is(err, catalog.ErrNotFound) {
					t.Errorf("withContent=%v: err = %v, want ErrNotFound", withContent, err)
				}
			}
		})
	}
}

func ids(items []catalog.Summary) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, it.ID)
	}
	return out
}

func lessonIDs(lessons []catalog.Lesson) []string {
	out := []string{}
	for _, l := range lessons {
		out = append(out, l.ID)
	}
	return out
}
