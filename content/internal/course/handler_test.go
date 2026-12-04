package course_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"educator/content/internal/apierr"
	"educator/content/internal/course"
	"educator/pkg/httpx"
)

// memStore is an in-memory course.Store with the same not-found rules as the repository.
type memStore struct {
	courses map[string]course.Course
	deleted map[string]bool
	err     error
}

func newMemStore() *memStore {
	return &memStore{courses: map[string]course.Course{}, deleted: map[string]bool{}}
}

var fixedTime = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

func (m *memStore) Create(_ context.Context, title, description string) (course.Course, error) {
	if m.err != nil {
		return course.Course{}, m.err
	}
	c := course.Course{ID: "c-new", Title: title, Description: description, Status: course.StatusDraft, CreatedAt: fixedTime, UpdatedAt: fixedTime}
	m.courses[c.ID] = c
	return c, nil
}

func (m *memStore) Update(_ context.Context, id, title, description string, status course.Status) (course.Course, error) {
	c, ok := m.courses[id]
	if !ok || m.deleted[id] {
		return course.Course{}, course.ErrNotFound
	}
	c.Title, c.Description, c.Status, c.UpdatedAt = title, description, status, fixedTime.Add(time.Hour)
	m.courses[id] = c
	return c, nil
}

func (m *memStore) Delete(_ context.Context, id string) error {
	if _, ok := m.courses[id]; !ok || m.deleted[id] {
		return course.ErrNotFound
	}
	m.deleted[id] = true
	return nil
}

type server struct {
	mux   *http.ServeMux
	store *memStore
}

func newServer(t *testing.T) server {
	t.Helper()
	store := newMemStore()
	store.courses["c1"] = course.Course{ID: "c1", Title: "Go", Status: course.StatusDraft, CreatedAt: fixedTime, UpdatedAt: fixedTime}
	store.courses["published"] = course.Course{ID: "published", Title: "Live", Status: course.StatusPublished, CreatedAt: fixedTime, UpdatedAt: fixedTime}
	store.courses["gone"] = course.Course{ID: "gone", Title: "Old", Status: course.StatusDraft}
	store.deleted["gone"] = true

	mux := http.NewServeMux()
	resp := httpx.NewResponder(apierr.Map, slog.New(slog.NewTextHandler(io.Discard, nil)))
	course.NewHandler(course.NewService(store), resp).Register(mux)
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
	// Invalid bodies too: the role check must come before decoding and validation, so a
	// student learns nothing about the input rules.
	routes := []call{
		{method: http.MethodPost, path: "/courses", body: `{"title":"x"}`},
		{method: http.MethodPost, path: "/courses", body: `{"title":""}`},
		{method: http.MethodPost, path: "/courses", body: `not json`},
		{method: http.MethodPut, path: "/courses/c1", body: `{"title":"x","status":"draft"}`},
		{method: http.MethodPut, path: "/courses/c1", body: `{"title":"x","status":"archived"}`},
		{method: http.MethodDelete, path: "/courses/c1"},
		{method: http.MethodDelete, path: "/courses/nope"},
	}
	for _, rt := range routes {
		t.Run(rt.method+" "+rt.path+" "+rt.body, func(t *testing.T) {
			s := newServer(t)

			student := rt
			student.role = "student"
			if rec := s.do(student); rec.Code != http.StatusForbidden {
				t.Errorf("student: status = %d, want 403", rec.Code)
			} else if code, _ := errorOf(decode(t, rec)); code != "forbidden" {
				t.Errorf("student: code = %q, want forbidden", code)
			}

			anon := rt
			anon.noUser = true
			if rec := s.do(anon); rec.Code != http.StatusUnauthorized {
				t.Errorf("no user: status = %d, want 401", rec.Code)
			}
			if s.store.courses["c1"].Title != "Go" || s.store.deleted["c1"] || len(s.store.courses) != 3 {
				t.Error("a rejected request changed the store")
			}
		})
	}
}

func TestCreate(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantCode   string
		wantFields []string
	}{
		{name: "created as draft", body: `{"title":"  Go basics ","description":"Intro"}`, wantStatus: http.StatusCreated},
		{name: "description optional", body: `{"title":"Go"}`, wantStatus: http.StatusCreated},
		{name: "missing title", body: `{"description":"x"}`, wantStatus: http.StatusBadRequest, wantCode: "validation_failed", wantFields: []string{"title"}},
		{name: "status cannot be set on create", body: `{"title":"Go","status":"published"}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_json"},
		{name: "not JSON", body: `title=Go`, wantStatus: http.StatusBadRequest, wantCode: "invalid_json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newServer(t)
			rec := s.do(call{method: http.MethodPost, path: "/courses", body: tt.body, role: "admin"})
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			body := decode(t, rec)
			if tt.wantCode != "" {
				code, fields := errorOf(body)
				if code != tt.wantCode {
					t.Errorf("code = %q, want %q", code, tt.wantCode)
				}
				for _, f := range tt.wantFields {
					if _, ok := fields[f]; !ok {
						t.Errorf("fields = %v, want %q", fields, f)
					}
				}
				return
			}
			if body["status"] != "draft" || body["id"] != "c-new" || body["created_at"] != "2026-12-04T12:00:00Z" {
				t.Errorf("body = %v", body)
			}
			if body["title"] != strings.TrimSpace(body["title"].(string)) {
				t.Errorf("title not trimmed: %q", body["title"])
			}
		})
	}
}

func TestCreateRejectsWrongContentType(t *testing.T) {
	s := newServer(t)
	req := httptest.NewRequest(http.MethodPost, "/courses", strings.NewReader(`{"title":"Go"}`))
	req.Header.Set("X-User-ID", "u1")
	req.Header.Set("X-User-Role", "admin")
	rec := httptest.NewRecorder()
	s.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("status = %d, want 415", rec.Code)
	}
}

func TestUpdate(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		body       string
		wantStatus int
		wantCode   string
	}{
		{name: "publish", path: "/courses/c1", body: `{"title":"Go 2","description":"New","status":"published"}`, wantStatus: http.StatusOK},
		{name: "back to draft", path: "/courses/published", body: `{"title":"Go","status":"draft"}`, wantStatus: http.StatusOK},
		{name: "status required", path: "/courses/c1", body: `{"title":"Go"}`, wantStatus: http.StatusBadRequest, wantCode: "validation_failed"},
		{name: "unknown status", path: "/courses/c1", body: `{"title":"Go","status":"archived"}`, wantStatus: http.StatusBadRequest, wantCode: "validation_failed"},
		{name: "missing course", path: "/courses/nope", body: `{"title":"Go","status":"draft"}`, wantStatus: http.StatusNotFound, wantCode: "course_not_found"},
		{name: "deleted course", path: "/courses/gone", body: `{"title":"Go","status":"draft"}`, wantStatus: http.StatusNotFound, wantCode: "course_not_found"},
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
				if code, _ := errorOf(body); code != tt.wantCode {
					t.Errorf("code = %q, want %q", code, tt.wantCode)
				}
				return
			}
			want := s.store.courses[strings.TrimPrefix(tt.path, "/courses/")]
			if body["title"] != want.Title || body["status"] != string(want.Status) || body["updated_at"] != "2026-12-04T13:00:00Z" {
				t.Errorf("body = %v, store = %+v", body, want)
			}
		})
	}
}

func TestDelete(t *testing.T) {
	s := newServer(t)
	admin := call{method: http.MethodDelete, path: "/courses/c1", role: "admin"}

	if rec := s.do(admin); rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Fatalf("first delete: status = %d, body %q; want 204, empty", rec.Code, rec.Body.String())
	}
	if !s.store.deleted["c1"] {
		t.Error("course not marked deleted")
	}
	if rec := s.do(admin); rec.Code != http.StatusNotFound {
		t.Errorf("second delete: status = %d, want 404", rec.Code)
	}
}

func TestStoreFailureIsOpaque(t *testing.T) {
	s := newServer(t)
	s.store.err = errors.New("connection refused to 10.0.0.5")
	rec := s.do(call{method: http.MethodPost, path: "/courses", body: `{"title":"Go"}`, role: "admin"})
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "10.0.0.5") {
		t.Errorf("status = %d, body %s; want opaque 500", rec.Code, rec.Body.String())
	}
}
