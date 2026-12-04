package lesson_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"educator/content/internal/apierr"
	"educator/content/internal/lesson"
	"educator/pkg/httpx"
)

var fixedTime = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

// memStore mirrors the repository's visibility rules: deleted lessons and lessons of
// deleted courses do not exist.
type memStore struct {
	courses        map[string]bool // id -> deleted
	lessons        map[string]lesson.Lesson
	deletedLessons map[string]bool
}

func (m *memStore) visible(id string) (lesson.Lesson, bool) {
	l, ok := m.lessons[id]
	if !ok || m.deletedLessons[id] {
		return lesson.Lesson{}, false
	}
	if deleted, ok := m.courses[l.CourseID]; !ok || deleted {
		return lesson.Lesson{}, false
	}
	return l, true
}

func (m *memStore) Create(_ context.Context, courseID, title, content string, sortOrder *int) (lesson.Lesson, error) {
	if deleted, ok := m.courses[courseID]; !ok || deleted {
		return lesson.Lesson{}, lesson.ErrCourseNotFound
	}
	order := 0
	for id, l := range m.lessons {
		if _, ok := m.visible(id); ok && l.CourseID == courseID && l.SortOrder >= order {
			order = l.SortOrder + 1
		}
	}
	if sortOrder != nil {
		order = *sortOrder
	}
	l := lesson.Lesson{ID: "l-new", CourseID: courseID, Title: title, Content: content, SortOrder: order, Status: lesson.StatusDraft, CreatedAt: fixedTime, UpdatedAt: fixedTime}
	m.lessons[l.ID] = l
	return l, nil
}

func (m *memStore) Update(_ context.Context, id, title, content string, sortOrder int, status lesson.Status) (lesson.Lesson, error) {
	l, ok := m.visible(id)
	if !ok {
		return lesson.Lesson{}, lesson.ErrNotFound
	}
	l.Title, l.Content, l.SortOrder, l.Status, l.UpdatedAt = title, content, sortOrder, status, fixedTime.Add(time.Hour)
	m.lessons[id] = l
	return l, nil
}

func (m *memStore) Delete(_ context.Context, id string) error {
	if _, ok := m.visible(id); !ok {
		return lesson.ErrNotFound
	}
	m.deletedLessons[id] = true
	return nil
}

type server struct {
	mux   *http.ServeMux
	store *memStore
}

func newServer(t *testing.T) server {
	t.Helper()
	store := &memStore{
		courses: map[string]bool{"c1": false, "c-deleted": true},
		lessons: map[string]lesson.Lesson{
			"l1":       {ID: "l1", CourseID: "c1", Title: "Intro", SortOrder: 3, Status: lesson.StatusPublished, CreatedAt: fixedTime, UpdatedAt: fixedTime},
			"l-gone":   {ID: "l-gone", CourseID: "c1", Title: "Old", SortOrder: 9},
			"l-orphan": {ID: "l-orphan", CourseID: "c-deleted", Title: "Hidden"},
		},
		deletedLessons: map[string]bool{"l-gone": true},
	}
	mux := http.NewServeMux()
	resp := httpx.NewResponder(apierr.Map, slog.New(slog.NewTextHandler(io.Discard, nil)))
	lesson.NewHandler(lesson.NewService(store), resp).Register(mux)
	return server{mux: mux, store: store}
}

type call struct {
	method, path, body, role string
	noUser                   bool
}

func (s server) do(c call) *httptest.ResponseRecorder {
	req := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
	if c.body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if !c.noUser {
		req.Header.Set("X-User-ID", "u1")
		req.Header.Set("X-User-Role", c.role)
	}
	rec := httptest.NewRecorder()
	s.mux.ServeHTTP(rec, req)
	return rec
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return body
}

func errorOf(body map[string]any) (code string, fields map[string]any) {
	e, _ := body["error"].(map[string]any)
	code, _ = e["code"].(string)
	fields, _ = e["fields"].(map[string]any)
	return code, fields
}

func TestAccess(t *testing.T) {
	// Invalid bodies and unknown IDs too: the role check comes before anything else.
	routes := []call{
		{method: http.MethodPost, path: "/courses/c1/lessons", body: `{"title":"x"}`},
		{method: http.MethodPost, path: "/courses/c1/lessons", body: `{"title":""}`},
		{method: http.MethodPost, path: "/courses/nope/lessons", body: `{"title":"x"}`},
		{method: http.MethodPut, path: "/lessons/l1", body: `{"title":"x","sort_order":1,"status":"draft"}`},
		{method: http.MethodPut, path: "/lessons/l1", body: `not json`},
		{method: http.MethodDelete, path: "/lessons/l1"},
		{method: http.MethodDelete, path: "/lessons/nope"},
	}
	for _, rt := range routes {
		t.Run(rt.method+" "+rt.path+" "+rt.body, func(t *testing.T) {
			s := newServer(t)
			student := rt
			student.role = "student"
			if rec := s.do(student); rec.Code != http.StatusForbidden {
				t.Errorf("student: status = %d, want 403", rec.Code)
			}
			anon := rt
			anon.noUser = true
			if rec := s.do(anon); rec.Code != http.StatusUnauthorized {
				t.Errorf("no user: status = %d, want 401", rec.Code)
			}
			if len(s.store.lessons) != 3 || s.store.lessons["l1"].Title != "Intro" || s.store.deletedLessons["l1"] {
				t.Error("a rejected request changed the store")
			}
		})
	}
}

func TestCreate(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		body       string
		wantStatus int
		wantCode   string
		wantField  string
		wantOrder  float64
	}{
		{name: "appends after the last lesson", path: "/courses/c1/lessons", body: `{"title":" Setup ","content":"Install Go"}`, wantStatus: http.StatusCreated, wantOrder: 4},
		{name: "explicit position", path: "/courses/c1/lessons", body: `{"title":"Setup","sort_order":0}`, wantStatus: http.StatusCreated, wantOrder: 0},
		{name: "negative position", path: "/courses/c1/lessons", body: `{"title":"Setup","sort_order":-1}`, wantStatus: http.StatusBadRequest, wantCode: "validation_failed", wantField: "sort_order"},
		{name: "fractional position", path: "/courses/c1/lessons", body: `{"title":"Setup","sort_order":1.5}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_json"},
		{name: "missing title", path: "/courses/c1/lessons", body: `{"content":"x"}`, wantStatus: http.StatusBadRequest, wantCode: "validation_failed", wantField: "title"},
		{name: "null position appends", path: "/courses/c1/lessons", body: `{"title":"Setup","sort_order":null}`, wantStatus: http.StatusCreated, wantOrder: 4},
		{name: "status cannot be set on create", path: "/courses/c1/lessons", body: `{"title":"x","status":"published"}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_json"},
		{name: "unknown course", path: "/courses/nope/lessons", body: `{"title":"x"}`, wantStatus: http.StatusNotFound, wantCode: "course_not_found"},
		{name: "deleted course", path: "/courses/c-deleted/lessons", body: `{"title":"x"}`, wantStatus: http.StatusNotFound, wantCode: "course_not_found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newServer(t)
			rec := s.do(call{method: http.MethodPost, path: tt.path, body: tt.body, role: "admin"})
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			body := decode(t, rec)
			if tt.wantCode != "" {
				code, fields := errorOf(body)
				if code != tt.wantCode {
					t.Errorf("code = %q, want %q", code, tt.wantCode)
				}
				if _, ok := fields[tt.wantField]; tt.wantField != "" && !ok {
					t.Errorf("fields = %v, want %q", fields, tt.wantField)
				}
				return
			}
			if body["status"] != "draft" || body["course_id"] != "c1" || body["sort_order"] != tt.wantOrder || body["title"] != "Setup" {
				t.Errorf("body = %v", body)
			}
		})
	}
}

func TestUpdate(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		body       string
		wantStatus int
		wantCode   string
		wantField  string
	}{
		{name: "replace and unpublish", path: "/lessons/l1", body: `{"title":"Intro 2","content":"New","sort_order":7,"status":"draft"}`, wantStatus: http.StatusOK},
		{name: "sort_order required", path: "/lessons/l1", body: `{"title":"x","status":"draft"}`, wantStatus: http.StatusBadRequest, wantCode: "validation_failed", wantField: "sort_order"},
		{name: "null sort_order", path: "/lessons/l1", body: `{"title":"x","sort_order":null,"status":"draft"}`, wantStatus: http.StatusBadRequest, wantCode: "validation_failed", wantField: "sort_order"},
		{name: "position too large", path: "/lessons/l1", body: `{"title":"x","sort_order":1000001,"status":"draft"}`, wantStatus: http.StatusBadRequest, wantCode: "validation_failed", wantField: "sort_order"},
		{name: "missing status", path: "/lessons/l1", body: `{"title":"x","sort_order":1}`, wantStatus: http.StatusBadRequest, wantCode: "validation_failed", wantField: "status"},
		{name: "unknown lesson", path: "/lessons/nope", body: `{"title":"x","sort_order":1,"status":"draft"}`, wantStatus: http.StatusNotFound, wantCode: "lesson_not_found"},
		{name: "deleted lesson", path: "/lessons/l-gone", body: `{"title":"x","sort_order":1,"status":"draft"}`, wantStatus: http.StatusNotFound, wantCode: "lesson_not_found"},
		{name: "lesson of a deleted course", path: "/lessons/l-orphan", body: `{"title":"x","sort_order":1,"status":"draft"}`, wantStatus: http.StatusNotFound, wantCode: "lesson_not_found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newServer(t)
			rec := s.do(call{method: http.MethodPut, path: tt.path, body: tt.body, role: "admin"})
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			body := decode(t, rec)
			if tt.wantCode != "" {
				code, fields := errorOf(body)
				if code != tt.wantCode {
					t.Errorf("code = %q, want %q", code, tt.wantCode)
				}
				if _, ok := fields[tt.wantField]; tt.wantField != "" && (!ok || len(fields) != 1) {
					t.Errorf("fields = %v, want only %q", fields, tt.wantField)
				}
				return
			}
			want := map[string]any{"title": "Intro 2", "content": "New", "sort_order": float64(7), "status": "draft", "updated_at": "2026-12-04T13:00:00Z"}
			for k, v := range want {
				if body[k] != v {
					t.Errorf("%s = %v, want %v", k, body[k], v)
				}
			}
		})
	}
}

func TestDelete(t *testing.T) {
	tests := []struct {
		path       string
		wantStatus int
	}{
		{"/lessons/l1", http.StatusNoContent},
		{"/lessons/l-gone", http.StatusNotFound},
		{"/lessons/l-orphan", http.StatusNotFound},
		{"/lessons/nope", http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			s := newServer(t)
			if rec := s.do(call{method: http.MethodDelete, path: tt.path, role: "admin"}); rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
		})
	}
}
