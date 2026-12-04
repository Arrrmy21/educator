package auth_test

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"educator/core/internal/apierr"
	"educator/core/internal/auth"
	"educator/core/internal/httpx"
)

var secret = []byte("test-secret-that-is-at-least-32-bytes-long")

type server struct {
	*httptest.Server
	store  *auth.MemStore
	tokens *auth.TokenIssuer
}

func newServer(t *testing.T) server {
	t.Helper()
	store := auth.NewMemStore()
	tokens := auth.NewTokenIssuer(secret, 15*time.Minute)
	svc, err := auth.NewService(store, tokens, bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	resp := httpx.NewResponder(apierr.Map, slog.New(slog.NewTextHandler(io.Discard, nil)))
	auth.NewHandler(svc, resp).Register(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return server{Server: srv, store: store, tokens: tokens}
}

func (s server) post(t *testing.T, path, body string) (int, map[string]any) {
	t.Helper()
	resp, err := http.Post(s.URL+path, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return resp.StatusCode, out
}

func errorCode(body map[string]any) string {
	e, _ := body["error"].(map[string]any)
	code, _ := e["code"].(string)
	return code
}

func TestRegisterEndpoint(t *testing.T) {
	s := newServer(t)

	status, body := s.post(t, "/auth/register", `{"email":"Alice@Example.com","password":"correct horse"}`)
	if status != http.StatusCreated {
		t.Fatalf("status = %d, body = %v, want 201", status, body)
	}
	id, _ := body["id"].(string)
	createdAt, _ := body["created_at"].(string)
	if body["email"] != "alice@example.com" || body["role"] != "student" || id == "" || createdAt == "" {
		t.Errorf("body = %v, want email, role, non-empty id and created_at", body)
	}
	if _, leaked := body["password_hash"]; leaked {
		t.Error("response exposes password_hash")
	}

	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantCode   string
	}{
		{name: "duplicate email", body: `{"email":"alice@example.com","password":"another pass"}`, wantStatus: http.StatusConflict, wantCode: "email_taken"},
		{name: "validation", body: `{"email":"nope","password":"short"}`, wantStatus: http.StatusBadRequest, wantCode: "validation_failed"},
		{name: "unknown field", body: `{"email":"b@example.com","password":"correct horse","role":"admin"}`, wantStatus: http.StatusBadRequest, wantCode: "invalid_json"},
		{name: "malformed JSON", body: `{"email":`, wantStatus: http.StatusBadRequest, wantCode: "invalid_json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, body := s.post(t, "/auth/register", tt.body)
			if status != tt.wantStatus || errorCode(body) != tt.wantCode {
				t.Errorf("got %d %v, want %d %q", status, body, tt.wantStatus, tt.wantCode)
			}
		})
	}

	t.Run("validation lists fields", func(t *testing.T) {
		_, body := s.post(t, "/auth/register", `{"email":"nope","password":"short"}`)
		fields, _ := body["error"].(map[string]any)["fields"].(map[string]any)
		if fields["email"] == nil || fields["password"] == nil {
			t.Errorf("fields = %v, want email and password", fields)
		}
	})
}

func TestLoginEndpoint(t *testing.T) {
	s := newServer(t)
	if status, body := s.post(t, "/auth/register", `{"email":"alice@example.com","password":"correct horse"}`); status != http.StatusCreated {
		t.Fatalf("register: %d %v", status, body)
	}

	status, body := s.post(t, "/auth/login", `{"email":"alice@example.com","password":"correct horse"}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %v, want 200", status, body)
	}
	if body["token_type"] != "Bearer" || body["expires_in"] != float64(900) {
		t.Errorf("body = %v", body)
	}
	token, _ := body["access_token"].(string)
	claims, err := s.tokens.Parse(token)
	if err != nil {
		t.Fatalf("access_token does not parse: %v", err)
	}
	if claims.Role != "student" || claims.Subject == "" {
		t.Errorf("claims = %+v", claims)
	}

	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantCode   string
	}{
		{name: "wrong password", body: `{"email":"alice@example.com","password":"wrong horse"}`, wantStatus: http.StatusUnauthorized, wantCode: "invalid_credentials"},
		{name: "unknown email", body: `{"email":"bob@example.com","password":"correct horse"}`, wantStatus: http.StatusUnauthorized, wantCode: "invalid_credentials"},
		{name: "missing fields", body: `{}`, wantStatus: http.StatusBadRequest, wantCode: "validation_failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, body := s.post(t, "/auth/login", tt.body)
			if status != tt.wantStatus || errorCode(body) != tt.wantCode {
				t.Errorf("got %d %v, want %d %q", status, body, tt.wantStatus, tt.wantCode)
			}
		})
	}

	t.Run("storage failure returns opaque 500", func(t *testing.T) {
		s.store.Err = errors.New("dial tcp postgres: connection refused")
		defer func() { s.store.Err = nil }()
		status, body := s.post(t, "/auth/login", `{"email":"alice@example.com","password":"correct horse"}`)
		if status != http.StatusInternalServerError || errorCode(body) != "internal" {
			t.Errorf("got %d %v, want 500 internal", status, body)
		}
	})
}

func TestWrongMethod(t *testing.T) {
	s := newServer(t)
	resp, err := http.Get(s.URL + "/auth/login")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want 405", resp.StatusCode)
	}
}
