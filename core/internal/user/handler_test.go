package user_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"educator/core/internal/apierr"
	"educator/core/internal/httpx"
	"educator/core/internal/user"
)

type fakeStore struct {
	users map[string]user.User
	err   error
}

func (f fakeStore) GetByID(_ context.Context, id string) (user.User, error) {
	if f.err != nil {
		return user.User{}, f.err
	}
	u, ok := f.users[id]
	if !ok {
		return user.User{}, user.ErrNotFound
	}
	return u, nil
}

func TestMe(t *testing.T) {
	alice := user.User{
		ID: "11111111-1111-1111-1111-111111111111", Email: "alice@example.com", PasswordHash: "secret-hash",
		Role: user.RoleStudent, CreatedAt: time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC),
	}

	tests := []struct {
		name       string
		userID     string
		storeErr   error
		wantStatus int
		wantCode   string
	}{
		{name: "current user", userID: alice.ID, wantStatus: http.StatusOK},
		{name: "missing header", wantStatus: http.StatusUnauthorized, wantCode: "unauthenticated"},
		{name: "user no longer exists", userID: "22222222-2222-2222-2222-222222222222", wantStatus: http.StatusNotFound, wantCode: "user_not_found"},
		{name: "storage failure", userID: alice.ID, storeErr: errors.New("db down"), wantStatus: http.StatusInternalServerError, wantCode: "internal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := fakeStore{users: map[string]user.User{alice.ID: alice}, err: tt.storeErr}
			mux := http.NewServeMux()
			resp := httpx.NewResponder(apierr.Map, slog.New(slog.NewTextHandler(io.Discard, nil)))
			user.NewHandler(user.NewService(store), resp).Register(mux)

			req := httptest.NewRequest(http.MethodGet, "/users/me", nil)
			if tt.userID != "" {
				req.Header.Set("X-User-ID", tt.userID)
			}
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			var body map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if tt.wantCode != "" {
				if code, _ := body["error"].(map[string]any)["code"].(string); code != tt.wantCode {
					t.Errorf("body = %v, want code %q", body, tt.wantCode)
				}
				return
			}
			want := map[string]any{"id": alice.ID, "email": alice.Email, "role": "student", "created_at": "2026-12-04T12:00:00Z"}
			for k, v := range want {
				if body[k] != v {
					t.Errorf("%s = %v, want %v", k, body[k], v)
				}
			}
			if _, leaked := body["password_hash"]; leaked || len(body) != len(want) {
				t.Errorf("body = %v, want exactly %v", body, want)
			}
		})
	}
}
