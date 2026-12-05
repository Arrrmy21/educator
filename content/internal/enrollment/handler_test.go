package enrollment_test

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
	"educator/content/internal/enrollment"
	"educator/pkg/httpx"
)

var fixedTime = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

// memStore is an in-memory enrollment.Store. courses holds the published courses;
// enrolled maps "user|course" to the enrollment time.
// media maps "course|media" to true for media shown to students in that course.
type memStore struct {
	courses  map[string]bool
	enrolled map[string]time.Time
	media    map[string]bool // "course|media" on a lesson students can see
	drafts   map[string]bool // "course|media" on a lesson students cannot see
	err      error
}

func (m *memStore) Create(_ context.Context, userID, courseID string) (enrollment.Enrollment, error) {
	if m.err != nil {
		return enrollment.Enrollment{}, m.err
	}
	if !m.courses[courseID] {
		return enrollment.Enrollment{}, enrollment.ErrCourseNotFound
	}
	if _, ok := m.enrolled[userID+"|"+courseID]; ok {
		return enrollment.Enrollment{}, enrollment.ErrAlreadyEnrolled
	}
	m.enrolled[userID+"|"+courseID] = fixedTime
	return enrollment.Enrollment{UserID: userID, CourseID: courseID, EnrolledAt: fixedTime}, nil
}

func (m *memStore) Get(_ context.Context, userID, courseID string) (*enrollment.Enrollment, error) {
	if m.err != nil {
		return nil, m.err
	}
	if !m.courses[courseID] {
		return nil, enrollment.ErrCourseNotFound
	}
	at, ok := m.enrolled[userID+"|"+courseID]
	if !ok {
		return nil, nil
	}
	return &enrollment.Enrollment{UserID: userID, CourseID: courseID, EnrolledAt: at}, nil
}

func (m *memStore) Exists(_ context.Context, userID, courseID string) (bool, error) {
	if m.err != nil {
		return false, m.err
	}
	if userID == "bad" {
		return false, enrollment.ErrInvalidUser
	}
	_, ok := m.enrolled[userID+"|"+courseID]
	return ok, nil
}

func (m *memStore) ExistsWithMedia(ctx context.Context, userID, courseID, mediaID string) (bool, error) {
	ok, err := m.Exists(ctx, userID, courseID)
	return ok && m.media[courseID+"|"+mediaID], err
}

func (m *memStore) MediaInCourse(_ context.Context, courseID, mediaID string) (bool, error) {
	if m.err != nil {
		return false, m.err
	}
	return m.media[courseID+"|"+mediaID] || m.drafts[courseID+"|"+mediaID], nil
}

func (m *memStore) EnrolledWithMedia(_ context.Context, userID, mediaID string) (bool, error) {
	if m.err != nil {
		return false, m.err
	}
	if userID == "bad" {
		return false, enrollment.ErrInvalidUser
	}
	for key := range m.media {
		courseID, id, _ := strings.Cut(key, "|")
		if _, enrolled := m.enrolled[userID+"|"+courseID]; enrolled && id == mediaID {
			return true, nil
		}
	}
	return false, nil
}

type server struct {
	mux   *http.ServeMux
	store *memStore
}

func newServer(t *testing.T) server {
	t.Helper()
	store := &memStore{
		courses:  map[string]bool{"c1": true, "c2": true},
		enrolled: map[string]time.Time{"u1|c2": fixedTime.Add(-time.Hour)},
		media:    map[string]bool{"c1|m1": true, "c2|m2": true},
		drafts:   map[string]bool{"c3|m3": true},
	}
	mux := http.NewServeMux()
	resp := httpx.NewResponder(apierr.Map, slog.New(slog.NewTextHandler(io.Discard, nil)))
	enrollment.NewHandler(enrollment.NewService(store), resp).Register(mux)
	return server{mux: mux, store: store}
}

func (s server) do(method, path, userID string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if userID != "" {
		req.Header.Set("X-User-ID", userID)
		req.Header.Set("X-User-Role", "student")
	}
	rec := httptest.NewRecorder()
	s.mux.ServeHTTP(rec, req)
	return rec
}

func codeOf(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct{ Code string } `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return body.Error.Code
}

func TestEnroll(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		userID     string
		wantStatus int
		wantCode   string
		wantBody   string
	}{
		{name: "enrolls", path: "/courses/c1/enroll", userID: "u1", wantStatus: http.StatusCreated,
			wantBody: `{"course_id":"c1","enrolled_at":"2026-12-04T12:00:00Z"}`},
		{name: "duplicate", path: "/courses/c2/enroll", userID: "u1", wantStatus: http.StatusConflict, wantCode: "already_enrolled"},
		{name: "another user may enroll", path: "/courses/c2/enroll", userID: "u2", wantStatus: http.StatusCreated},
		{name: "hidden or missing course", path: "/courses/draft/enroll", userID: "u1", wantStatus: http.StatusNotFound, wantCode: "course_not_found"},
		{name: "needs a user", path: "/courses/c1/enroll", wantStatus: http.StatusUnauthorized, wantCode: "unauthenticated"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newServer(t)
			rec := s.do(http.MethodPost, tt.path, tt.userID)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if tt.wantCode != "" {
				if code := codeOf(t, rec); code != tt.wantCode {
					t.Errorf("code = %q, want %q", code, tt.wantCode)
				}
			}
			if tt.wantBody != "" && strings.TrimSpace(rec.Body.String()) != tt.wantBody {
				t.Errorf("body = %s, want %s", rec.Body.String(), tt.wantBody)
			}
		})
	}
}

func TestEnrollThenStatus(t *testing.T) {
	s := newServer(t)
	if rec := s.do(http.MethodGet, "/courses/c1/enrollment", "u1"); strings.TrimSpace(rec.Body.String()) != `{"course_id":"c1","enrolled":false}` {
		t.Fatalf("before: %d %s", rec.Code, rec.Body.String())
	}
	if rec := s.do(http.MethodPost, "/courses/c1/enroll", "u1"); rec.Code != http.StatusCreated {
		t.Fatalf("enroll: %d %s", rec.Code, rec.Body.String())
	}
	if rec := s.do(http.MethodGet, "/courses/c1/enrollment", "u1"); strings.TrimSpace(rec.Body.String()) != `{"course_id":"c1","enrolled":true,"enrolled_at":"2026-12-04T12:00:00Z"}` {
		t.Errorf("after: %d %s", rec.Code, rec.Body.String())
	}
}

func TestStatus(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		userID     string
		wantStatus int
		wantBody   string
		wantCode   string
	}{
		{name: "enrolled", path: "/courses/c2/enrollment", userID: "u1", wantStatus: http.StatusOK,
			wantBody: `{"course_id":"c2","enrolled":true,"enrolled_at":"2026-12-04T11:00:00Z"}`},
		{name: "not enrolled", path: "/courses/c2/enrollment", userID: "u2", wantStatus: http.StatusOK,
			wantBody: `{"course_id":"c2","enrolled":false}`},
		{name: "hidden or missing course", path: "/courses/draft/enrollment", userID: "u1", wantStatus: http.StatusNotFound, wantCode: "course_not_found"},
		{name: "needs a user", path: "/courses/c2/enrollment", wantStatus: http.StatusUnauthorized, wantCode: "unauthenticated"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := newServer(t).do(http.MethodGet, tt.path, tt.userID)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if tt.wantCode != "" {
				if code := codeOf(t, rec); code != tt.wantCode {
					t.Errorf("code = %q, want %q", code, tt.wantCode)
				}
				return
			}
			if got := strings.TrimSpace(rec.Body.String()); got != tt.wantBody {
				t.Errorf("body = %s, want %s", got, tt.wantBody)
			}
		})
	}
}

func TestCheck(t *testing.T) {
	tests := []struct {
		name       string
		query      string
		wantStatus int
	}{
		{"enrolled", "?user_id=u1&course_id=c2", http.StatusNoContent},
		{"not enrolled", "?user_id=u1&course_id=c1", http.StatusForbidden},
		{"other user", "?user_id=u2&course_id=c2", http.StatusForbidden},
		{"missing user", "?course_id=c2", http.StatusBadRequest},
		{"missing course", "?user_id=u1", http.StatusBadRequest},
		// Not 401: the gateway would pass that on as "unauthenticated", and the web client
		// would refresh and retry. 400 makes the gateway fail closed with a 503.
		{"malformed user", "?user_id=bad&course_id=c2", http.StatusBadRequest},
		{"stream: media of the course", "?user_id=u1&course_id=c2&media_id=m2", http.StatusNoContent},
		// Enrollment in c2 must not unlock c1's video through a c2 URL.
		{"stream: media of another course", "?user_id=u1&course_id=c2&media_id=m1", http.StatusForbidden},
		{"stream: media of a course not enrolled in", "?user_id=u1&course_id=c1&media_id=m1", http.StatusForbidden},
		{"stream: empty media", "?user_id=u1&course_id=c2&media_id=", http.StatusForbidden},
		{"stream: malformed user", "?user_id=bad&course_id=c2&media_id=m2", http.StatusBadRequest},
		// Admins preview videos in the editor: any lesson of the course, any status, no enrollment.
		{"stream: admin, draft lesson", "?user_id=u2&role=admin&course_id=c3&media_id=m3", http.StatusNoContent},
		{"stream: admin, published lesson", "?user_id=u2&role=admin&course_id=c1&media_id=m1", http.StatusNoContent},
		{"stream: admin, media of another course", "?user_id=u2&role=admin&course_id=c1&media_id=m3", http.StatusForbidden},
		{"stream: student, draft lesson", "?user_id=u1&role=student&course_id=c3&media_id=m3", http.StatusForbidden},
		{"stream: role is case-sensitive", "?user_id=u2&role=Admin&course_id=c3&media_id=m3", http.StatusForbidden},
		// Course content is not a preview: admins still need enrollment there.
		{"admin without media_id", "?user_id=u2&role=admin&course_id=c1", http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The gateway sends no identity headers to the check: it must not need them.
			rec := newServer(t).do(http.MethodGet, "/internal/enrollment-check"+tt.query, "")
			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d; body %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
		})
	}
}

func TestMediaAccess(t *testing.T) {
	tests := []struct {
		name       string
		query      string
		wantStatus int
	}{
		{"enrolled in a course showing it", "?user_id=u1&role=student&media_id=m2", http.StatusNoContent},
		{"shown only in a course not enrolled in", "?user_id=u1&role=student&media_id=m1", http.StatusForbidden},
		{"not attached anywhere", "?user_id=u1&role=student&media_id=m9", http.StatusForbidden},
		{"no role is a student", "?user_id=u1&media_id=m1", http.StatusForbidden},
		{"admin sees any item", "?user_id=u2&role=admin&media_id=m9", http.StatusNoContent},
		{"role is case-sensitive", "?user_id=u2&role=Admin&media_id=m9", http.StatusForbidden},
		{"missing user", "?role=admin&media_id=m1", http.StatusBadRequest},
		{"missing media", "?user_id=u1&role=student", http.StatusBadRequest},
		{"malformed user", "?user_id=bad&role=student&media_id=m2", http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := newServer(t).do(http.MethodGet, "/internal/media-access"+tt.query, "")
			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d; body %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if tt.wantStatus == http.StatusForbidden {
				if code := codeOf(t, rec); code != "not_enrolled" {
					t.Errorf("code = %q, want not_enrolled", code)
				}
			}
		})
	}
}

func TestStoreFailureIsOpaque(t *testing.T) {
	for _, c := range []struct{ method, path string }{
		{http.MethodPost, "/courses/c1/enroll"},
		{http.MethodGet, "/courses/c1/enrollment"},
		{http.MethodGet, "/internal/enrollment-check?user_id=u1&course_id=c1"},
		{http.MethodGet, "/internal/enrollment-check?user_id=u1&course_id=c1&media_id=m1"},
		{http.MethodGet, "/internal/media-access?user_id=u1&role=student&media_id=m1"},
	} {
		t.Run(c.path, func(t *testing.T) {
			s := newServer(t)
			s.store.err = errors.New("connection refused to 10.0.0.5")
			rec := s.do(c.method, c.path, "u1")
			if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "10.0.0.5") {
				t.Errorf("status = %d, body %s; want opaque 500", rec.Code, rec.Body.String())
			}
		})
	}
}
