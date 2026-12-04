package identity_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"educator/pkg/httpx"
	"educator/pkg/identity"
)

func TestRequire(t *testing.T) {
	resp := httpx.NewResponder(func(error) (*httpx.Problem, bool) { return nil, false }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	var seen identity.Identity
	ok := func(w http.ResponseWriter, r *http.Request) {
		seen, _ = identity.FromContext(r.Context())
		w.WriteHeader(http.StatusNoContent)
	}

	tests := []struct {
		name       string
		wrap       func(httpx.Responder, http.HandlerFunc) http.HandlerFunc
		userID     string
		role       string
		enrolled   string
		wantStatus int
		wantCode   string
	}{
		{"user: any role passes", identity.RequireUser, "u1", "student", "", http.StatusNoContent, ""},
		{"user: missing ID", identity.RequireUser, "", "admin", "", http.StatusUnauthorized, "unauthenticated"},
		{"admin: admin passes", identity.RequireAdmin, "u1", "admin", "", http.StatusNoContent, ""},
		{"admin: student rejected", identity.RequireAdmin, "u1", "student", "", http.StatusForbidden, "forbidden"},
		{"admin: missing role rejected", identity.RequireAdmin, "u1", "", "", http.StatusForbidden, "forbidden"},
		{"admin: role is case-sensitive", identity.RequireAdmin, "u1", "Admin", "", http.StatusForbidden, "forbidden"},
		{"admin: missing ID is 401, not 403", identity.RequireAdmin, "", "admin", "", http.StatusUnauthorized, "unauthenticated"},
		{"enrollment: verified passes", identity.RequireEnrollment, "u1", "student", "true", http.StatusNoContent, ""},
		{"enrollment: admin needs it too", identity.RequireEnrollment, "u1", "admin", "", http.StatusForbidden, "not_enrolled"},
		{"enrollment: any other value rejected", identity.RequireEnrollment, "u1", "student", "1", http.StatusForbidden, "not_enrolled"},
		{"enrollment: missing ID is 401, not 403", identity.RequireEnrollment, "", "student", "true", http.StatusUnauthorized, "unauthenticated"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			seen = identity.Identity{}
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.userID != "" {
				req.Header.Set("X-User-ID", tt.userID)
			}
			if tt.role != "" {
				req.Header.Set("X-User-Role", tt.role)
			}
			if tt.enrolled != "" {
				req.Header.Set("X-Enrollment-Verified", tt.enrolled)
			}
			rec := httptest.NewRecorder()
			tt.wrap(resp, ok)(rec, req)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if tt.wantCode == "" {
				if seen != (identity.Identity{UserID: tt.userID, Role: tt.role}) {
					t.Errorf("identity in context = %+v", seen)
				}
				return
			}
			var body struct {
				Error struct{ Code string } `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Error.Code != tt.wantCode {
				t.Errorf("body = %s, want code %q", rec.Body.String(), tt.wantCode)
			}
		})
	}
}
