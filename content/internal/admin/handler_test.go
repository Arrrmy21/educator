package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"
	"time"

	"educator/content/internal/admin"
	"educator/content/internal/apierr"
	"educator/content/internal/course"
	"educator/content/internal/lesson"
	"educator/content/internal/lessonmedia"
	"educator/pkg/httpx"
)

// memStore is an in-memory admin.Store. Its cursor is the index of the next course, so it
// checks the handler's paging plumbing; keyset paging is covered by the repository test.
type memStore struct {
	list      []course.Course
	courses   map[string]admin.Course
	err       error
	gotLimit  int
	gotCursor string
}

func (m *memStore) List(_ context.Context, cursor string, limit int) ([]course.Course, string, error) {
	m.gotCursor, m.gotLimit = cursor, limit
	if m.err != nil {
		return nil, "", m.err
	}
	start := 0
	if cursor != "" {
		n, err := strconv.Atoi(cursor)
		if err != nil || n < 0 || n > len(m.list) {
			return nil, "", admin.ErrInvalidCursor
		}
		start = n
	}
	end := min(start+limit, len(m.list))
	next := ""
	if end < len(m.list) {
		next = strconv.Itoa(end)
	}
	return m.list[start:end], next, nil
}

func (m *memStore) Get(_ context.Context, id string) (admin.Course, error) {
	if m.err != nil {
		return admin.Course{}, m.err
	}
	c, ok := m.courses[id]
	if !ok {
		return admin.Course{}, admin.ErrNotFound
	}
	return c, nil
}

var created = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func newServer(store *memStore) *http.ServeMux {
	mux := http.NewServeMux()
	resp := httpx.NewResponder(apierr.Map, slog.New(slog.NewTextHandler(io.Discard, nil)))
	admin.NewHandler(admin.NewService(store), resp).Register(mux)
	return mux
}

func newStore() *memStore {
	draft := course.Course{ID: "c2", Title: "Go", Description: "Types", Status: course.StatusDraft, CreatedAt: created, UpdatedAt: created}
	return &memStore{
		list: []course.Course{
			{ID: "c3", Title: "Rust", Status: course.StatusPublished, CreatedAt: created, UpdatedAt: created},
			draft,
			{ID: "c1", Title: "SQL", Status: course.StatusPublished, CreatedAt: created, UpdatedAt: created},
		},
		courses: map[string]admin.Course{
			"c2": {Course: draft, Lessons: []admin.Lesson{
				{Lesson: lesson.Lesson{ID: "l1", CourseID: "c2", Title: "Intro", Content: "Hello", SortOrder: 0, Status: lesson.StatusPublished, CreatedAt: created, UpdatedAt: created},
					Media: []lessonmedia.Media{
						{ID: "m1", Type: lessonmedia.TypeVideo, Status: lessonmedia.StatusReady},
						{ID: "m2", Status: lessonmedia.StatusProcessing},
					}},
				{Lesson: lesson.Lesson{ID: "l2", CourseID: "c2", Title: "Types", Content: "int, string", SortOrder: 1, Status: lesson.StatusDraft, CreatedAt: created, UpdatedAt: created}},
			}},
			"empty": {Course: course.Course{ID: "empty", Title: "Soon", Status: course.StatusDraft, CreatedAt: created, UpdatedAt: created}},
		},
	}
}

func do(mux *http.ServeMux, path, role string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if role != "" {
		req.Header.Set("X-User-ID", "u1")
		req.Header.Set("X-User-Role", role)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

type errorBody struct {
	Error struct {
		Code   string            `json:"code"`
		Fields map[string]string `json:"fields"`
	} `json:"error"`
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v
}

func TestAccess(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		role       string
		wantStatus int
		wantCode   string
	}{
		{"list needs a user", "/admin/courses", "", http.StatusUnauthorized, "unauthenticated"},
		{"get needs a user", "/admin/courses/c2", "", http.StatusUnauthorized, "unauthenticated"},
		{"student cannot list", "/admin/courses", "student", http.StatusForbidden, "forbidden"},
		{"student cannot get", "/admin/courses/c2", "student", http.StatusForbidden, "forbidden"},
		{"admin lists", "/admin/courses", "admin", http.StatusOK, ""},
		{"admin gets", "/admin/courses/c2", "admin", http.StatusOK, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(newServer(newStore()), tt.path, tt.role)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if tt.wantCode != "" {
				if code := decode[errorBody](t, rec).Error.Code; code != tt.wantCode {
					t.Errorf("code = %q, want %q", code, tt.wantCode)
				}
			}
		})
	}
}

func TestList(t *testing.T) {
	type listBody struct {
		Data       []course.View `json:"data"`
		NextCursor *string       `json:"next_cursor"`
	}
	tests := []struct {
		name       string
		query      string
		wantStatus int
		wantLimit  int
		wantCursor string
		wantIDs    []string
		wantNext   string
		wantField  string
	}{
		{name: "default limit, single page", wantStatus: http.StatusOK, wantLimit: 20, wantIDs: []string{"c3", "c2", "c1"}},
		{name: "first page", query: "?limit=2", wantStatus: http.StatusOK, wantLimit: 2, wantIDs: []string{"c3", "c2"}, wantNext: "2"},
		{name: "following page", query: "?limit=2&cursor=2", wantStatus: http.StatusOK, wantLimit: 2, wantCursor: "2", wantIDs: []string{"c1"}},
		{name: "limit above max", query: "?limit=101", wantStatus: http.StatusBadRequest, wantField: "limit"},
		{name: "unknown cursor", query: "?cursor=bogus", wantStatus: http.StatusBadRequest, wantField: "cursor"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newStore()
			rec := do(newServer(store), "/admin/courses"+tt.query, "admin")
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if tt.wantField != "" {
				e := decode[errorBody](t, rec).Error
				if _, ok := e.Fields[tt.wantField]; e.Code != "validation_failed" || !ok {
					t.Errorf("error = %+v, want validation_failed on %s", e, tt.wantField)
				}
				return
			}
			if store.gotLimit != tt.wantLimit || store.gotCursor != tt.wantCursor {
				t.Errorf("store got limit %d cursor %q, want %d %q", store.gotLimit, store.gotCursor, tt.wantLimit, tt.wantCursor)
			}
			body := decode[listBody](t, rec)
			var got []string
			for _, c := range body.Data {
				got = append(got, c.ID)
			}
			if !slices.Equal(got, tt.wantIDs) {
				t.Errorf("ids = %v, want %v", got, tt.wantIDs)
			}
			next := ""
			if body.NextCursor != nil {
				next = *body.NextCursor
			}
			if next != tt.wantNext {
				t.Errorf("next_cursor = %q, want %q", next, tt.wantNext)
			}
		})
	}

	t.Run("items carry status and timestamps", func(t *testing.T) {
		rec := do(newServer(newStore()), "/admin/courses", "admin")
		item := decode[struct {
			Data []map[string]any `json:"data"`
		}](t, rec).Data[1]
		if item["status"] != "draft" || item["created_at"] != "2026-12-01T00:00:00Z" || item["updated_at"] == nil {
			t.Errorf("item = %v", item)
		}
	})
}

func TestGet(t *testing.T) {
	t.Run("course with draft lessons and bodies", func(t *testing.T) {
		rec := do(newServer(newStore()), "/admin/courses/c2", "admin")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d; body %s", rec.Code, rec.Body.String())
		}
		got := decode[admin.CourseView](t, rec)
		if got.ID != "c2" || got.Status != course.StatusDraft || len(got.Lessons) != 2 {
			t.Fatalf("course = %+v", got)
		}
		if l := got.Lessons[1]; l.ID != "l2" || l.Content != "int, string" || l.Status != lesson.StatusDraft || l.CourseID != "c2" {
			t.Errorf("lesson = %+v", l)
		}
	})

	t.Run("media of every status, type null while unknown", func(t *testing.T) {
		rec := do(newServer(newStore()), "/admin/courses/c2", "admin")
		var body struct {
			Lessons []struct {
				Media []map[string]any `json:"media"`
			} `json:"lessons"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		media := body.Lessons[0].Media
		if len(media) != 2 || media[0]["id"] != "m1" || media[0]["type"] != "video" || media[0]["status"] != "ready" {
			t.Fatalf("media = %v", media)
		}
		if typ, ok := media[1]["type"]; !ok || typ != nil || media[1]["status"] != "processing" {
			t.Errorf("unknown item = %v, want type null and processing", media[1])
		}
		if m := body.Lessons[1].Media; m == nil || len(m) != 0 {
			t.Errorf("lesson without media: media = %#v, want []", m)
		}
	})

	t.Run("no lessons is an empty array", func(t *testing.T) {
		rec := do(newServer(newStore()), "/admin/courses/empty", "admin")
		body := decode[map[string]any](t, rec)
		if lessons, ok := body["lessons"].([]any); !ok || len(lessons) != 0 {
			t.Errorf("lessons = %#v, want []", body["lessons"])
		}
	})

	t.Run("missing course", func(t *testing.T) {
		rec := do(newServer(newStore()), "/admin/courses/nope", "admin")
		if code := decode[errorBody](t, rec).Error.Code; rec.Code != http.StatusNotFound || code != "course_not_found" {
			t.Errorf("status = %d, code = %q; want 404 course_not_found", rec.Code, code)
		}
	})

	t.Run("store failure is an opaque 500", func(t *testing.T) {
		store := newStore()
		store.err = errors.New("db down")
		rec := do(newServer(store), "/admin/courses/c2", "admin")
		if code := decode[errorBody](t, rec).Error.Code; rec.Code != http.StatusInternalServerError || code != "internal" {
			t.Errorf("status = %d, code = %q", rec.Code, code)
		}
	})
}
