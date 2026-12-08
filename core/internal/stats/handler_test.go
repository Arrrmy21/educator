package stats_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"educator/core/internal/apierr"
	"educator/core/internal/stats"
	"educator/pkg/httpx"
)

type stubStore struct{}

func (stubStore) Totals(_ context.Context, ids []string) ([]stats.CourseTotals, error) {
	out := make([]stats.CourseTotals, 0, len(ids))
	for _, id := range ids {
		out = append(out, stats.CourseTotals{CourseID: id, TotalLessons: 2, Enrolled: 4, NotStarted: 1, InProgress: 2, Completed: 1, CompletedLessons: 4})
	}
	return out, nil
}

func (stubStore) Lessons(context.Context, string) ([]stats.LessonTotals, error) {
	return []stats.LessonTotals{{LessonID: "l1", Title: "One", Started: 1, Completed: 3}}, nil
}

const (
	cA = "aaaaaaaa-0000-0000-0000-000000000000"
	cB = "bbbbbbbb-0000-0000-0000-000000000000"
)

func TestHandler(t *testing.T) {
	summary := func(id string) map[string]any {
		return map[string]any{
			"course_id": id, "total_lessons": 2, "enrolled": 4,
			"not_started":                map[string]any{"count": 1, "percent": 25},
			"in_progress":                map[string]any{"count": 2, "percent": 50},
			"completed":                  map[string]any{"count": 1, "percent": 25},
			"average_completion_percent": 50,
		}
	}
	courseBody := summary(cA)
	courseBody["lessons"] = []any{map[string]any{
		"lesson_id": "l1", "title": "One",
		"started":   map[string]any{"count": 1, "percent": 25},
		"completed": map[string]any{"count": 3, "percent": 75},
	}}

	tests := []struct {
		name       string
		path       string
		role       string
		wantStatus int
		wantBody   any
		wantCode   string
	}{
		{name: "list", path: "/stats/courses?ids=" + cA + "," + cB, role: "admin", wantStatus: http.StatusOK,
			wantBody: map[string]any{"data": []any{summary(cA), summary(cB)}}},
		{name: "course", path: "/stats/courses/" + cA, role: "admin", wantStatus: http.StatusOK, wantBody: courseBody},
		{name: "list without ids", path: "/stats/courses", role: "admin", wantStatus: http.StatusBadRequest, wantCode: "validation_failed"},
		{name: "bad course id", path: "/stats/courses/nope", role: "admin", wantStatus: http.StatusBadRequest, wantCode: "validation_failed"},
		{name: "student", path: "/stats/courses/" + cA, role: "student", wantStatus: http.StatusForbidden, wantCode: "forbidden"},
		{name: "anonymous", path: "/stats/courses?ids=" + cA, wantStatus: http.StatusUnauthorized, wantCode: "unauthenticated"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log := slog.New(slog.NewTextHandler(io.Discard, nil))
			mux := http.NewServeMux()
			stats.NewHandler(stats.NewService(stubStore{}), httpx.NewResponder(apierr.Map, log)).Register(mux)

			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			if tt.role != "" {
				req.Header.Set("X-User-ID", "u1")
				req.Header.Set("X-User-Role", tt.role)
			}
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tt.wantStatus, rec.Body)
			}
			var body map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if tt.wantCode != "" {
				if code := body["error"].(map[string]any)["code"]; code != tt.wantCode {
					t.Errorf("code = %v, want %s", code, tt.wantCode)
				}
				return
			}
			got, _ := json.Marshal(body)
			want, _ := json.Marshal(tt.wantBody)
			if string(got) != string(want) {
				t.Errorf("body =\n%s\nwant\n%s", got, want)
			}
		})
	}
}
