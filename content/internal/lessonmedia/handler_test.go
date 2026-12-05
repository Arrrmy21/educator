package lessonmedia_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"educator/content/internal/apierr"
	"educator/content/internal/lesson"
	"educator/content/internal/lessonmedia"
	"educator/pkg/httpx"
)

const (
	lessonID = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	m1       = "11111111-1111-1111-1111-111111111111"
	m2       = "22222222-2222-2222-2222-222222222222"
	m3       = "33333333-3333-3333-3333-333333333333"
)

// memStore is an in-memory lessonmedia.Store holding one lesson's media in order.
type memStore struct {
	attached []string
	err      error
}

func (m *memStore) Attach(_ context.Context, lid, mediaID string) (lessonmedia.Media, error) {
	if m.err != nil {
		return lessonmedia.Media{}, m.err
	}
	if lid != lessonID {
		return lessonmedia.Media{}, lesson.ErrNotFound
	}
	if slices.Contains(m.attached, mediaID) {
		return lessonmedia.Media{}, lessonmedia.ErrAlreadyAttached
	}
	m.attached = append(m.attached, mediaID)
	return lessonmedia.Media{ID: mediaID, Status: lessonmedia.StatusProcessing}, nil
}

func (m *memStore) Detach(_ context.Context, lid, mediaID string) error {
	if m.err != nil {
		return m.err
	}
	if lid != lessonID {
		return lesson.ErrNotFound
	}
	i := slices.Index(m.attached, mediaID)
	if i < 0 {
		return lessonmedia.ErrNotAttached
	}
	m.attached = slices.Delete(m.attached, i, i+1)
	return nil
}

func (m *memStore) Reorder(_ context.Context, lid string, ids []string) ([]lessonmedia.Media, error) {
	if m.err != nil {
		return nil, m.err
	}
	if lid != lessonID {
		return nil, lesson.ErrNotFound
	}
	a, b := slices.Sorted(slices.Values(m.attached)), slices.Sorted(slices.Values(ids))
	if !slices.Equal(a, b) {
		return nil, lessonmedia.ErrListMismatch
	}
	m.attached = slices.Clone(ids)
	items := []lessonmedia.Media{}
	for _, id := range ids {
		items = append(items, lessonmedia.Media{ID: id, Type: lessonmedia.TypeVideo, Status: lessonmedia.StatusReady})
	}
	return items, nil
}

func (m *memStore) Record(context.Context, string, lessonmedia.Type, lessonmedia.Status) error {
	return m.err
}

func newServer(store *memStore) *http.ServeMux {
	mux := http.NewServeMux()
	resp := httpx.NewResponder(apierr.Map, slog.New(slog.NewTextHandler(io.Discard, nil)))
	lessonmedia.NewHandler(lessonmedia.NewService(store), resp).Register(mux)
	return mux
}

func do(mux *http.ServeMux, method, path, role, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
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

func errorOf(t *testing.T, rec *httptest.ResponseRecorder) errorBody {
	t.Helper()
	var e errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return e
}

func TestAccess(t *testing.T) {
	routes := []struct{ method, path, body string }{
		{http.MethodPost, "/lessons/" + lessonID + "/media", `{"media_id":"` + m3 + `"}`},
		{http.MethodPut, "/lessons/" + lessonID + "/media", `{"media_ids":["` + m1 + `","` + m2 + `"]}`},
		{http.MethodDelete, "/lessons/" + lessonID + "/media/" + m1, ""},
	}
	for _, r := range routes {
		for _, tt := range []struct {
			role       string
			wantStatus int
		}{{"", http.StatusUnauthorized}, {"student", http.StatusForbidden}} {
			t.Run(r.method+" as "+tt.role, func(t *testing.T) {
				store := &memStore{attached: []string{m1, m2}}
				rec := do(newServer(store), r.method, r.path, tt.role, r.body)
				if rec.Code != tt.wantStatus {
					t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
				}
				if len(store.attached) != 2 || store.attached[0] != m1 {
					t.Errorf("store changed: %v", store.attached)
				}
			})
		}
	}
}

func TestAttach(t *testing.T) {
	tests := []struct {
		name       string
		lesson     string
		body       string
		wantStatus int
		wantCode   string
		wantField  string
	}{
		{name: "attached as processing", lesson: lessonID, body: `{"media_id":"` + m3 + `"}`, wantStatus: http.StatusCreated},
		{name: "twice is a conflict", lesson: lessonID, body: `{"media_id":"` + m1 + `"}`, wantStatus: http.StatusConflict, wantCode: "media_already_attached"},
		{name: "missing lesson", lesson: "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb", body: `{"media_id":"` + m3 + `"}`, wantStatus: http.StatusNotFound, wantCode: "lesson_not_found"},
		{name: "missing media_id", lesson: lessonID, body: `{}`, wantStatus: http.StatusBadRequest, wantField: "media_id"},
		{name: "media_id not a UUID", lesson: lessonID, body: `{"media_id":"m3"}`, wantStatus: http.StatusBadRequest, wantField: "media_id"},
		{name: "unknown field", lesson: lessonID, body: `{"media_id":"` + m3 + `","lesson_id":"x"}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &memStore{attached: []string{m1}}
			rec := do(newServer(store), http.MethodPost, "/lessons/"+tt.lesson+"/media", "admin", tt.body)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if tt.wantStatus == http.StatusCreated {
				if got := strings.TrimSpace(rec.Body.String()); got != `{"id":"`+m3+`","type":null,"status":"processing"}` {
					t.Errorf("body = %s", got)
				}
				return
			}
			e := errorOf(t, rec).Error
			if tt.wantField != "" {
				if _, ok := e.Fields[tt.wantField]; e.Code != "validation_failed" || !ok {
					t.Errorf("error = %+v, want validation_failed on %s", e, tt.wantField)
				}
			} else if tt.wantCode != "" && e.Code != tt.wantCode {
				t.Errorf("code = %q, want %q", e.Code, tt.wantCode)
			}
		})
	}
}

func TestDetach(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		wantStatus int
		wantCode   string
	}{
		{"detached", "/lessons/" + lessonID + "/media/" + m1, http.StatusNoContent, ""},
		{"not attached", "/lessons/" + lessonID + "/media/" + m3, http.StatusNotFound, "media_not_attached"},
		{"malformed media ID", "/lessons/" + lessonID + "/media/m1", http.StatusNotFound, "media_not_attached"},
		{"missing lesson", "/lessons/bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb/media/" + m1, http.StatusNotFound, "lesson_not_found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &memStore{attached: []string{m1, m2}}
			rec := do(newServer(store), http.MethodDelete, tt.path, "admin", "")
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if tt.wantCode != "" {
				if code := errorOf(t, rec).Error.Code; code != tt.wantCode {
					t.Errorf("code = %q, want %q", code, tt.wantCode)
				}
			} else if !slices.Equal(store.attached, []string{m2}) {
				t.Errorf("attached = %v, want [%s]", store.attached, m2)
			}
		})
	}
}

func TestReorder(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantCode   string
		wantField  string
	}{
		{name: "new order", body: `{"media_ids":["` + m2 + `","` + m1 + `"]}`, wantStatus: http.StatusOK},
		{name: "missing an item", body: `{"media_ids":["` + m2 + `"]}`, wantStatus: http.StatusConflict, wantCode: "media_list_mismatch"},
		{name: "unknown item", body: `{"media_ids":["` + m2 + `","` + m3 + `"]}`, wantStatus: http.StatusConflict, wantCode: "media_list_mismatch"},
		{name: "repeated item", body: `{"media_ids":["` + m1 + `","` + m1 + `"]}`, wantStatus: http.StatusBadRequest, wantField: "media_ids"},
		{name: "not a UUID", body: `{"media_ids":["` + m1 + `","m2"]}`, wantStatus: http.StatusBadRequest, wantField: "media_ids"},
		{name: "missing list", body: `{}`, wantStatus: http.StatusBadRequest, wantField: "media_ids"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &memStore{attached: []string{m1, m2}}
			rec := do(newServer(store), http.MethodPut, "/lessons/"+lessonID+"/media", "admin", tt.body)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if tt.wantStatus == http.StatusOK {
				want := `{"media":[{"id":"` + m2 + `","type":"video","status":"ready"},{"id":"` + m1 + `","type":"video","status":"ready"}]}`
				if got := strings.TrimSpace(rec.Body.String()); got != want {
					t.Errorf("body = %s, want %s", got, want)
				}
				return
			}
			e := errorOf(t, rec).Error
			if tt.wantField != "" {
				if _, ok := e.Fields[tt.wantField]; e.Code != "validation_failed" || !ok {
					t.Errorf("error = %+v, want validation_failed on %s", e, tt.wantField)
				}
			} else if e.Code != tt.wantCode {
				t.Errorf("code = %q, want %q", e.Code, tt.wantCode)
			}
		})
	}

	t.Run("empty list for a lesson without media", func(t *testing.T) {
		rec := do(newServer(&memStore{}), http.MethodPut, "/lessons/"+lessonID+"/media", "admin", `{"media_ids":[]}`)
		if got := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusOK || got != `{"media":[]}` {
			t.Errorf("status = %d, body = %s", rec.Code, got)
		}
	})
}

func TestStoreFailureIsOpaque(t *testing.T) {
	for _, r := range []struct{ method, path, body string }{
		{http.MethodPost, "/lessons/" + lessonID + "/media", `{"media_id":"` + m3 + `"}`},
		{http.MethodPut, "/lessons/" + lessonID + "/media", `{"media_ids":[]}`},
		{http.MethodDelete, "/lessons/" + lessonID + "/media/" + m1, ""},
	} {
		t.Run(r.method, func(t *testing.T) {
			rec := do(newServer(&memStore{err: errors.New("connection refused to 10.0.0.5")}), r.method, r.path, "admin", r.body)
			if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "10.0.0.5") {
				t.Errorf("status = %d, body %s; want opaque 500", rec.Code, rec.Body.String())
			}
		})
	}
}
