package progress_test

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

	"educator/core/internal/apierr"
	"educator/core/internal/course"
	"educator/core/internal/progress"
	"educator/pkg/httpx"
)

const (
	userID   = "11111111-1111-1111-1111-111111111111"
	courseID = "22222222-2222-2222-2222-222222222222"
	lessonID = "33333333-3333-3333-3333-333333333333"
)

type fakeLessons map[string]string

func (f fakeLessons) CourseOfLesson(_ context.Context, lessonID string) (string, error) {
	if c, ok := f[lessonID]; ok {
		return c, nil
	}
	return "", course.ErrLessonNotFound
}

type fakeEnrollments map[string]bool

func (f fakeEnrollments) IsEnrolled(_ context.Context, userID, courseID string) (bool, error) {
	return f[userID+"/"+courseID], nil
}

type fakeStore struct {
	recorded  []progress.Status
	err       error
	gotCursor string
	gotLimit  int
}

func (f *fakeStore) Record(_ context.Context, userID, lessonID, courseID string, status progress.Status) (progress.Progress, error) {
	if f.err != nil {
		return progress.Progress{}, f.err
	}
	f.recorded = append(f.recorded, status)
	return progress.Progress{UserID: userID, LessonID: lessonID, CourseID: courseID, Status: status, UpdatedAt: time.Now()}, nil
}

func (f *fakeStore) ListCourses(_ context.Context, _, cursor string, limit int) ([]progress.CourseProgress, string, error) {
	f.gotCursor, f.gotLimit = cursor, limit
	if cursor == "bad" {
		return nil, "", progress.ErrInvalidCursor
	}
	return []progress.CourseProgress{{CourseID: courseID, Title: "Go", Lessons: []progress.LessonProgress{
		{LessonID: lessonID, Title: "Intro", Status: progress.StatusNotStarted},
	}}}, "next", nil
}

func (f *fakeStore) GetCourse(_ context.Context, _, id string) (progress.CourseProgress, error) {
	if id != courseID {
		return progress.CourseProgress{}, progress.ErrNotEnrolled
	}
	return progress.CourseProgress{CourseID: courseID, Title: "Go", Lessons: []progress.LessonProgress{
		{LessonID: lessonID, Title: "Intro", Status: progress.StatusCompleted},
	}}, nil
}

func TestCourse(t *testing.T) {
	tests := []struct {
		name       string
		target     string
		userID     string
		wantStatus int
		wantCode   string
	}{
		{"enrolled", "/users/me/progress/" + courseID, userID, http.StatusOK, ""},
		{"not enrolled (yet)", "/users/me/progress/44444444-4444-4444-4444-444444444444", userID, http.StatusForbidden, "not_enrolled"},
		{"no caller", "/users/me/progress/" + courseID, "", http.StatusUnauthorized, "unauthenticated"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := serve(&fakeStore{}, http.MethodGet, tt.target, tt.userID, "")
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tt.wantStatus, rec.Body)
			}
			if tt.wantCode != "" {
				if got := errorCode(t, rec); got != tt.wantCode {
					t.Errorf("code = %q, want %q", got, tt.wantCode)
				}
				return
			}
			var v progress.CourseView
			if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil || v.CourseID != courseID || !v.Completed || v.CompletionPercent != 100 {
				t.Errorf("view = %+v, %v", v, err)
			}
		})
	}
}

func serve(store *fakeStore, method, target, caller, body string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	resp := httpx.NewResponder(apierr.Map, slog.New(slog.NewTextHandler(io.Discard, nil)))
	svc := progress.NewService(fakeLessons{lessonID: courseID}, fakeEnrollments{userID + "/" + courseID: true}, store)
	progress.NewHandler(svc, resp).Register(mux)
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if caller != "" {
		req.Header.Set("X-User-ID", caller)
		req.Header.Set("X-User-Role", "student")
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	return body.Error.Code
}

func TestRecord(t *testing.T) {
	const otherUser = "44444444-4444-4444-4444-444444444444"
	tests := []struct {
		name       string
		userID     string
		body       string
		storeErr   error
		wantStatus int
		wantCode   string
	}{
		{"started", userID, `{"lesson_id":"` + lessonID + `","status":"started"}`, nil, http.StatusOK, ""},
		{"completed", userID, `{"lesson_id":"` + lessonID + `","status":"completed"}`, nil, http.StatusOK, ""},
		{"no caller", "", `{"lesson_id":"` + lessonID + `","status":"started"}`, nil, http.StatusUnauthorized, "unauthenticated"},
		{"missing fields", userID, `{}`, nil, http.StatusBadRequest, "validation_failed"},
		{"bad status", userID, `{"lesson_id":"` + lessonID + `","status":"not_started"}`, nil, http.StatusBadRequest, "validation_failed"},
		{"unknown field", userID, `{"lesson_id":"` + lessonID + `","status":"started","x":1}`, nil, http.StatusBadRequest, ""},
		{"unknown lesson", userID, `{"lesson_id":"55555555-5555-5555-5555-555555555555","status":"started"}`, nil, http.StatusNotFound, "lesson_not_found"},
		{"not enrolled", otherUser, `{"lesson_id":"` + lessonID + `","status":"started"}`, nil, http.StatusForbidden, "not_enrolled"},
		{"storage failure", userID, `{"lesson_id":"` + lessonID + `","status":"started"}`, errors.New("db down"), http.StatusInternalServerError, "internal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{err: tt.storeErr}
			rec := serve(store, http.MethodPost, "/progress", tt.userID, tt.body)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tt.wantStatus, rec.Body)
			}
			if tt.wantCode != "" {
				if got := errorCode(t, rec); got != tt.wantCode {
					t.Errorf("code = %q, want %q", got, tt.wantCode)
				}
			}
			if tt.wantStatus == http.StatusOK {
				var v progress.View
				if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil || v.LessonID != lessonID || v.CourseID != courseID {
					t.Errorf("view = %+v, %v", v, err)
				}
			} else if len(store.recorded) != 0 {
				t.Errorf("recorded %v on a rejected request", store.recorded)
			}
		})
	}
}

func TestList(t *testing.T) {
	tests := []struct {
		name       string
		target     string
		userID     string
		wantStatus int
	}{
		{"first page", "/users/me/progress", userID, http.StatusOK},
		{"next page", "/users/me/progress?cursor=abc&limit=5", userID, http.StatusOK},
		{"no caller", "/users/me/progress", "", http.StatusUnauthorized},
		{"bad limit", "/users/me/progress?limit=101", userID, http.StatusBadRequest},
		{"bad cursor", "/users/me/progress?cursor=bad", userID, http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{}
			rec := serve(store, http.MethodGet, tt.target, tt.userID, "")
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tt.wantStatus, rec.Body)
			}
			if rec.Code != http.StatusOK {
				return
			}
			q := httptest.NewRequest(http.MethodGet, tt.target, nil).URL.Query()
			wantLimit := 20
			if q.Get("limit") == "5" {
				wantLimit = 5
			}
			if store.gotCursor != q.Get("cursor") || store.gotLimit != wantLimit {
				t.Errorf("store got cursor %q, limit %d; want %q, %d", store.gotCursor, store.gotLimit, q.Get("cursor"), wantLimit)
			}
			var body struct {
				Data       []progress.CourseView `json:"data"`
				NextCursor *string               `json:"next_cursor"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if len(body.Data) == 1 {
				if c := body.Data[0]; c.TotalLessons != 1 || c.CompletedLessons != 0 || c.CompletionPercent != 0 || c.Completed {
					t.Errorf("completion fields = %+v", c)
				}
			}
			if len(body.Data) != 1 || len(body.Data[0].Lessons) != 1 || body.Data[0].Lessons[0].Status != progress.StatusNotStarted ||
				body.NextCursor == nil || *body.NextCursor != "next" {
				t.Errorf("body = %s", rec.Body)
			}
		})
	}
}
