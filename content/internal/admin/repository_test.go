package admin_test

import (
	"context"
	"encoding/base64"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"educator/content/internal/admin"
	"educator/content/internal/course"
	"educator/content/internal/lesson"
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
	repo := admin.NewRepository(db)
	ctx := context.Background()
	s := seed{db: db, t: t}

	oldest := s.course("Oldest", "published", 0, false)
	tieA := s.course("Tie A", "draft", 10, false)
	tieB := s.course("Tie B", "published", 10, false)
	s.course("Deleted", "draft", 20, true)
	newest := s.course("Newest", "draft", 30, false)
	// Newest first; within the created_at tie, the larger ID first.
	ties := []string{tieA, tieB}
	slices.Sort(ties)
	want := []string{newest, ties[1], ties[0], oldest}

	t.Run("one page holds every status, deleted excluded", func(t *testing.T) {
		items, next, err := repo.List(ctx, "", 20)
		if err != nil {
			t.Fatal(err)
		}
		if got := courseIDs(items); !slices.Equal(got, want) || next != "" {
			t.Fatalf("ids = %v next = %q, want %v and no next", got, next, want)
		}
		if c := items[0]; c.Status != course.StatusDraft || c.Title != "Newest" || c.CreatedAt.IsZero() || c.UpdatedAt.IsZero() {
			t.Errorf("first = %+v", c)
		}
	})

	t.Run("pages split inside created_at ties", func(t *testing.T) {
		var got []string
		cursor := ""
		for range 10 {
			items, next, err := repo.List(ctx, cursor, 2)
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, courseIDs(items)...)
			if next == "" {
				break
			}
			cursor = next
		}
		if !slices.Equal(got, want) {
			t.Errorf("paged ids = %v, want %v", got, want)
		}
	})

	t.Run("invalid cursors", func(t *testing.T) {
		b64 := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
		for _, c := range []string{"not base64!", b64("no separator"), b64("2026-12-01T00:00:00Z|not-a-uuid")} {
			if _, _, err := repo.List(ctx, c, 20); !errors.Is(err, admin.ErrInvalidCursor) {
				t.Errorf("cursor %q: err = %v, want ErrInvalidCursor", c, err)
			}
		}
	})
}

func TestRepositoryGet(t *testing.T) {
	db := testdb.Migrated(t, migrations.FS)
	repo := admin.NewRepository(db)
	ctx := context.Background()
	s := seed{db: db, t: t}

	draft := s.course("Go", "draft", 0, false)
	third := s.lesson(draft, "Third", "published", 5, false)
	first := s.lesson(draft, "First", "draft", 0, false)
	second := s.lesson(draft, "Second", "published", 1, false)
	s.lesson(draft, "Deleted", "published", 2, true)
	other := s.course("Other", "published", 0, false)
	s.lesson(other, "Elsewhere", "published", 0, false)

	t.Run("draft course with draft lessons and bodies in order", func(t *testing.T) {
		c, err := repo.Get(ctx, draft)
		if err != nil {
			t.Fatal(err)
		}
		if c.ID != draft || c.Title != "Go" || c.Description != "Go description" || c.Status != course.StatusDraft {
			t.Errorf("course = %+v", c.Course)
		}
		if got, want := lessonIDs(c.Lessons), []string{first, second, third}; !slices.Equal(got, want) {
			t.Fatalf("lessons = %v, want %v", got, want)
		}
		l := c.Lessons[0]
		if l.Title != "First" || l.Content != "First body" || l.Status != lesson.StatusDraft || l.CourseID != draft || l.CreatedAt.IsZero() {
			t.Errorf("first lesson = %+v", l)
		}
	})

	t.Run("lesson media of every status in order", func(t *testing.T) {
		const (
			ready   = "11111111-1111-1111-1111-111111111111"
			failed  = "22222222-2222-2222-2222-222222222222"
			pending = "33333333-3333-3333-3333-333333333333"
		)
		for _, q := range []string{
			`INSERT INTO lesson_media (lesson_id, media_id, sort_order) VALUES ('` + second + `', '` + failed + `', 1), ('` + second + `', '` + pending + `', 2), ('` + second + `', '` + ready + `', 0)`,
			`INSERT INTO media_cache (media_id, type, status) VALUES ('` + ready + `', 'video', 'ready'), ('` + failed + `', 'image', 'failed')`,
		} {
			if _, err := db.Exec(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
		c, err := repo.Get(ctx, draft)
		if err != nil {
			t.Fatal(err)
		}
		want := []lessonmedia.Media{
			{ID: ready, Type: lessonmedia.TypeVideo, Status: lessonmedia.StatusReady},
			{ID: failed, Type: lessonmedia.TypeImage, Status: lessonmedia.StatusFailed},
			{ID: pending, Status: lessonmedia.StatusProcessing},
		}
		if got := c.Lessons[1].Media; !slices.Equal(got, want) {
			t.Errorf("media = %+v, want %+v", got, want)
		}
		if got := c.Lessons[0].Media; len(got) != 0 {
			t.Errorf("first lesson media = %+v, want none", got)
		}
	})

	t.Run("course without lessons", func(t *testing.T) {
		empty := s.course("Empty", "draft", 0, false)
		c, err := repo.Get(ctx, empty)
		if err != nil || c.ID != empty || len(c.Lessons) != 0 {
			t.Errorf("course = %+v, err = %v; want course with no lessons", c, err)
		}
	})

	deleted := s.course("Deleted", "published", 0, true)
	for name, id := range map[string]string{
		"deleted course": deleted,
		"unknown course": "00000000-0000-0000-0000-000000000000",
		"malformed ID":   "not-a-uuid",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := repo.Get(ctx, id); !errors.Is(err, admin.ErrNotFound) {
				t.Errorf("err = %v, want ErrNotFound", err)
			}
		})
	}
}

func courseIDs(items []course.Course) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, it.ID)
	}
	return out
}

func lessonIDs(lessons []admin.Lesson) []string {
	out := []string{}
	for _, l := range lessons {
		out = append(out, l.ID)
	}
	return out
}
