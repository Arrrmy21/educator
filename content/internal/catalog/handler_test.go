package catalog_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"educator/content/internal/apierr"
	"educator/content/internal/catalog"
	"educator/content/internal/lessonmedia"
	"educator/pkg/httpx"
)

// memStore is an in-memory catalog.Store holding only what students may see. Its cursor
// is the index of the next course, so it can check the handler's paging plumbing; the
// real keyset paging is covered by the repository test.
type memStore struct {
	list      []catalog.Summary
	courses   map[string]catalog.Course
	err       error
	gotLimit  int
	gotCursor string
}

func (m *memStore) List(_ context.Context, cursor string, limit int) ([]catalog.Summary, string, error) {
	m.gotCursor, m.gotLimit = cursor, limit
	if m.err != nil {
		return nil, "", m.err
	}
	start := 0
	if cursor != "" {
		n, err := strconv.Atoi(cursor)
		if err != nil || n < 0 || n > len(m.list) {
			return nil, "", catalog.ErrInvalidCursor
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

func (m *memStore) Get(_ context.Context, id string, withContent bool) (catalog.Course, error) {
	if m.err != nil {
		return catalog.Course{}, m.err
	}
	c, ok := m.courses[id]
	if !ok {
		return catalog.Course{}, catalog.ErrNotFound
	}
	lessons := make([]catalog.Lesson, 0, len(c.Lessons))
	for _, l := range c.Lessons {
		if !withContent {
			l.Content, l.Media = "", nil
		}
		lessons = append(lessons, l)
	}
	c.Lessons = lessons
	return c, nil
}

type server struct {
	mux   *http.ServeMux
	store *memStore
}

func newServer(t *testing.T) server {
	t.Helper()
	store := &memStore{
		list: []catalog.Summary{
			{ID: "c3", Title: "Rust", Description: "Ownership"},
			{ID: "c2", Title: "Go", Description: "Types"},
			{ID: "c1", Title: "SQL"},
		},
		courses: map[string]catalog.Course{
			"c2": {ID: "c2", Title: "Go", Description: "Types", Lessons: []catalog.Lesson{
				{ID: "l1", Title: "Intro", Content: "Hello", SortOrder: 0, Media: []lessonmedia.Media{{ID: "m1", Type: lessonmedia.TypeVideo, Status: lessonmedia.StatusReady}}},
				{ID: "l2", Title: "Types", Content: "int, string", SortOrder: 1},
			}},
			"empty": {ID: "empty", Title: "Soon"},
		},
	}
	mux := http.NewServeMux()
	resp := httpx.NewResponder(apierr.Map, slog.New(slog.NewTextHandler(io.Discard, nil)))
	catalog.NewHandler(catalog.NewService(store), resp).Register(mux)
	return server{mux: mux, store: store}
}

type call struct {
	path     string
	role     string
	enrolled bool
	noUser   bool
}

func (s server) do(c call) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, c.path, nil)
	if !c.noUser {
		req.Header.Set("X-User-ID", "u1")
		req.Header.Set("X-User-Role", c.role)
	}
	if c.enrolled {
		req.Header.Set("X-Enrollment-Verified", "true")
	}
	rec := httptest.NewRecorder()
	s.mux.ServeHTTP(rec, req)
	return rec
}

func errorOf(t *testing.T, rec *httptest.ResponseRecorder) (code string, fields map[string]string) {
	t.Helper()
	var body struct {
		Error struct {
			Code   string            `json:"code"`
			Fields map[string]string `json:"fields"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return body.Error.Code, body.Error.Fields
}

func TestAccess(t *testing.T) {
	tests := []struct {
		name       string
		call       call
		wantStatus int
		wantCode   string
	}{
		{"list needs a user", call{path: "/courses", noUser: true}, http.StatusUnauthorized, "unauthenticated"},
		{"preview needs a user", call{path: "/courses/c2", noUser: true}, http.StatusUnauthorized, "unauthenticated"},
		{"content needs a user", call{path: "/courses/c2/content", noUser: true, enrolled: true}, http.StatusUnauthorized, "unauthenticated"},
		{"student lists", call{path: "/courses", role: "student"}, http.StatusOK, ""},
		{"student previews", call{path: "/courses/c2", role: "student"}, http.StatusOK, ""},
		{"content needs enrollment", call{path: "/courses/c2/content", role: "student"}, http.StatusForbidden, "not_enrolled"},
		{"admin is not exempt from enrollment", call{path: "/courses/c2/content", role: "admin"}, http.StatusForbidden, "not_enrolled"},
		{"enrolled student reads content", call{path: "/courses/c2/content", role: "student", enrolled: true}, http.StatusOK, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := newServer(t).do(tt.call)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if tt.wantCode != "" {
				if code, _ := errorOf(t, rec); code != tt.wantCode {
					t.Errorf("code = %q, want %q", code, tt.wantCode)
				}
			}
		})
	}
}

func TestList(t *testing.T) {
	type listBody struct {
		Data       []map[string]any `json:"data"`
		NextCursor *string          `json:"next_cursor"`
	}
	tests := []struct {
		name       string
		query      string
		wantStatus int
		wantLimit  int
		wantIDs    []string
		wantNext   *string
		wantField  string
	}{
		{name: "default limit, single page", query: "", wantStatus: http.StatusOK, wantLimit: 20, wantIDs: []string{"c3", "c2", "c1"}},
		{name: "first page", query: "?limit=2", wantStatus: http.StatusOK, wantLimit: 2, wantIDs: []string{"c3", "c2"}, wantNext: ptr("2")},
		{name: "following page", query: "?limit=2&cursor=2", wantStatus: http.StatusOK, wantLimit: 2, wantIDs: []string{"c1"}},
		{name: "past the end is empty", query: "?cursor=3", wantStatus: http.StatusOK, wantLimit: 20, wantIDs: []string{}},
		{name: "limit above max", query: "?limit=101", wantStatus: http.StatusBadRequest, wantField: "limit"},
		{name: "limit not a number", query: "?limit=all", wantStatus: http.StatusBadRequest, wantField: "limit"},
		{name: "unknown cursor", query: "?cursor=bogus", wantStatus: http.StatusBadRequest, wantField: "cursor"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newServer(t)
			rec := s.do(call{path: "/courses" + tt.query, role: "student"})
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if tt.wantField != "" {
				code, fields := errorOf(t, rec)
				if _, ok := fields[tt.wantField]; code != "validation_failed" || !ok {
					t.Errorf("code = %q, fields = %v; want validation_failed on %s", code, fields, tt.wantField)
				}
				return
			}
			if s.store.gotLimit != tt.wantLimit {
				t.Errorf("store limit = %d, want %d", s.store.gotLimit, tt.wantLimit)
			}
			var body listBody
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Data == nil {
				t.Fatalf("data is null in %s, want an array", rec.Body.String())
			}
			ids := []string{}
			for _, item := range body.Data {
				ids = append(ids, item["id"].(string))
			}
			if strings.Join(ids, ",") != strings.Join(tt.wantIDs, ",") {
				t.Errorf("ids = %v, want %v", ids, tt.wantIDs)
			}
			if (body.NextCursor == nil) != (tt.wantNext == nil) || (body.NextCursor != nil && *body.NextCursor != *tt.wantNext) {
				t.Errorf("next_cursor = %v, want %v", deref(body.NextCursor), deref(tt.wantNext))
			}
			if !strings.Contains(rec.Body.String(), `"next_cursor":`) {
				t.Errorf("body %s has no next_cursor key", rec.Body.String())
			}
		})
	}
}

func TestListItemShape(t *testing.T) {
	rec := newServer(t).do(call{path: "/courses?limit=1", role: "student"})
	want := `{"data":[{"id":"c3","title":"Rust","description":"Ownership"}],"next_cursor":"1"}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Errorf("body = %s, want %s", got, want)
	}
}

func TestPreview(t *testing.T) {
	tests := []struct {
		name       string
		id         string
		wantStatus int
		wantBody   string
	}{
		{
			name: "titles and count, no bodies", id: "c2", wantStatus: http.StatusOK,
			wantBody: `{"id":"c2","title":"Go","description":"Types","lesson_count":2,"lessons":[` +
				`{"id":"l1","title":"Intro","sort_order":0},{"id":"l2","title":"Types","sort_order":1}]}`,
		},
		{
			name: "no lessons is an empty array", id: "empty", wantStatus: http.StatusOK,
			wantBody: `{"id":"empty","title":"Soon","description":"","lesson_count":0,"lessons":[]}`,
		},
		{name: "hidden or missing course", id: "draft", wantStatus: http.StatusNotFound, wantBody: `course_not_found`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := newServer(t).do(call{path: "/courses/" + tt.id, role: "student"})
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if tt.wantStatus != http.StatusOK {
				if code, _ := errorOf(t, rec); code != tt.wantBody {
					t.Errorf("code = %q, want %q", code, tt.wantBody)
				}
				return
			}
			if got := strings.TrimSpace(rec.Body.String()); got != tt.wantBody {
				t.Errorf("body = %s, want %s", got, tt.wantBody)
			}
		})
	}
}

func TestContent(t *testing.T) {
	tests := []struct {
		name       string
		id         string
		wantStatus int
		wantBody   string
	}{
		{
			name: "lesson bodies and media included", id: "c2", wantStatus: http.StatusOK,
			wantBody: `{"id":"c2","title":"Go","description":"Types","lessons":[` +
				`{"id":"l1","title":"Intro","content":"Hello","sort_order":0,"media":[{"id":"m1","type":"video","status":"ready"}]},` +
				`{"id":"l2","title":"Types","content":"int, string","sort_order":1,"media":[]}]}`,
		},
		{
			name: "no lessons is an empty array", id: "empty", wantStatus: http.StatusOK,
			wantBody: `{"id":"empty","title":"Soon","description":"","lessons":[]}`,
		},
		{name: "hidden or missing course", id: "draft", wantStatus: http.StatusNotFound, wantBody: `course_not_found`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := newServer(t).do(call{path: "/courses/" + tt.id + "/content", role: "student", enrolled: true})
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if tt.wantStatus != http.StatusOK {
				if code, _ := errorOf(t, rec); code != tt.wantBody {
					t.Errorf("code = %q, want %q", code, tt.wantBody)
				}
				return
			}
			if got := strings.TrimSpace(rec.Body.String()); got != tt.wantBody {
				t.Errorf("body = %s, want %s", got, tt.wantBody)
			}
		})
	}
}

func TestStoreFailureIsOpaque(t *testing.T) {
	for _, path := range []string{"/courses", "/courses/c2", "/courses/c2/content"} {
		t.Run(path, func(t *testing.T) {
			s := newServer(t)
			s.store.err = errors.New("connection refused to 10.0.0.5")
			rec := s.do(call{path: path, role: "student", enrolled: true})
			if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "10.0.0.5") {
				t.Errorf("status = %d, body %s; want opaque 500", rec.Code, rec.Body.String())
			}
		})
	}
}

func ptr(s string) *string { return &s }

func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}
