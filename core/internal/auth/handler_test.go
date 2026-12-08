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

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"educator/core/internal/apierr"
	"educator/core/internal/auth"
	"educator/core/internal/user"
	"educator/pkg/httpx"
)

var secret = []byte("test-secret-that-is-at-least-32-bytes-long")

type server struct {
	*httptest.Server
	mux     *http.ServeMux
	store   *auth.MemStore
	refresh *auth.MemRefreshStore
	tokens  *auth.TokenIssuer
}

func newServer(t *testing.T) server {
	t.Helper()
	return newServerWith(t, true)
}

func newServerWith(t *testing.T, secureCookie bool) server {
	t.Helper()
	store, refresh := auth.NewMemStore(), auth.NewMemRefreshStore()
	tokens := auth.NewTokenIssuer(secret, 15*time.Minute)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc, err := auth.NewService(store, tokens, refresh, auth.Options{RefreshTTL: 7 * 24 * time.Hour, BcryptCost: bcrypt.MinCost}, log)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	auth.NewHandler(svc, httpx.NewResponder(apierr.Map, log), secureCookie).Register(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return server{Server: srv, mux: mux, store: store, refresh: refresh, tokens: tokens}
}

// send posts to path with an optional refresh cookie and returns the raw response.
func (s server) send(t *testing.T, path, body, cookie string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, s.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: "refresh_token", Value: cookie})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func refreshCookieOf(t *testing.T, resp *http.Response) *http.Cookie {
	t.Helper()
	for _, c := range resp.Cookies() {
		if c.Name == "refresh_token" {
			return c
		}
	}
	return nil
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

func TestSessionCookieFlow(t *testing.T) {
	s := newServer(t)
	if status, body := s.post(t, "/auth/register", `{"email":"alice@example.com","password":"correct horse"}`); status != http.StatusCreated {
		t.Fatalf("register: %d %v", status, body)
	}

	login := s.send(t, "/auth/login", `{"email":"alice@example.com","password":"correct horse"}`, "")
	if login.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d", login.StatusCode)
	}
	if cc := login.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cc)
	}
	c := refreshCookieOf(t, login)
	if c == nil || c.Value == "" {
		t.Fatal("login did not set refresh_token cookie")
	}
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || c.Path != "/api/v1/auth" || c.MaxAge != 7*24*3600 {
		t.Errorf("cookie attributes = %+v, want HttpOnly, Secure, SameSite=Strict, Path=/api/v1/auth, Max-Age=604800", c)
	}
	var loginBody map[string]any
	if err := json.NewDecoder(login.Body).Decode(&loginBody); err != nil {
		t.Fatal(err)
	}
	if _, inBody := loginBody["refresh_token"]; inBody {
		t.Error("refresh token must not appear in the response body")
	}

	refreshed := s.send(t, "/auth/refresh", "", c.Value)
	if refreshed.StatusCode != http.StatusOK {
		t.Fatalf("refresh status = %d", refreshed.StatusCode)
	}
	next := refreshCookieOf(t, refreshed)
	if next == nil || next.Value == "" || next.Value == c.Value {
		t.Fatalf("refresh did not rotate the cookie: %+v", next)
	}
	var body map[string]any
	if err := json.NewDecoder(refreshed.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if tok, _ := body["access_token"].(string); tok == "" {
		t.Errorf("refresh body = %v, want access_token", body)
	} else if _, err := s.tokens.Parse(tok); err != nil {
		t.Errorf("refreshed access token invalid: %v", err)
	}

	reused := s.send(t, "/auth/refresh", "", c.Value)
	if reused.StatusCode != http.StatusUnauthorized {
		t.Errorf("reused cookie status = %d, want 401", reused.StatusCode)
	}
	// A losing concurrent refresh also gets this 401; clearing the cookie here could
	// delete the new cookie the winning response just set.
	if c := refreshCookieOf(t, reused); c != nil {
		t.Errorf("401 must not touch the cookie, got %+v", c)
	}

	logout := s.send(t, "/auth/logout", "", next.Value)
	if logout.StatusCode != http.StatusNoContent {
		t.Errorf("logout status = %d, want 204", logout.StatusCode)
	}
	if cleared := refreshCookieOf(t, logout); cleared == nil || cleared.MaxAge >= 0 || cleared.Path != "/api/v1/auth" {
		t.Errorf("logout must clear the cookie on its path, got %+v", cleared)
	}
	if resp := s.send(t, "/auth/refresh", "", next.Value); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("refresh after logout status = %d, want 401", resp.StatusCode)
	}
}

func TestRefreshWithoutCookie(t *testing.T) {
	s := newServer(t)
	resp := s.send(t, "/auth/refresh", "", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if errorCode(body) != "invalid_refresh_token" {
		t.Errorf("body = %v, want invalid_refresh_token", body)
	}
}

func TestLogoutWithoutCookie(t *testing.T) {
	s := newServer(t)
	if resp := s.send(t, "/auth/logout", "", ""); resp.StatusCode != http.StatusNoContent {
		t.Errorf("status = %d, want 204", resp.StatusCode)
	}
}

func TestStoreDown(t *testing.T) {
	s := newServer(t)
	if status, body := s.post(t, "/auth/register", `{"email":"alice@example.com","password":"correct horse"}`); status != http.StatusCreated {
		t.Fatalf("register: %d %v", status, body)
	}
	c := refreshCookieOf(t, s.send(t, "/auth/login", `{"email":"alice@example.com","password":"correct horse"}`, ""))
	s.refresh.Down = true

	login := s.send(t, "/auth/login", `{"email":"alice@example.com","password":"correct horse"}`, "")
	if login.StatusCode != http.StatusOK {
		t.Errorf("login with store down: status = %d, want 200", login.StatusCode)
	}
	if lc := refreshCookieOf(t, login); lc == nil || lc.Value != "" || lc.MaxAge >= 0 || lc.Path != "/api/v1/auth" {
		t.Errorf("login with store down must clear the cookie on its path, got %+v", lc)
	}

	refreshed := s.send(t, "/auth/refresh", "", c.Value)
	if refreshed.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("refresh with store down: status = %d, want 503", refreshed.StatusCode)
	}
	if rc := refreshCookieOf(t, refreshed); rc != nil {
		t.Errorf("503 must keep the cookie for a retry, got %+v", rc)
	}

	logout := s.send(t, "/auth/logout", "", c.Value)
	if logout.StatusCode != http.StatusNoContent {
		t.Errorf("logout with store down: status = %d, want 204", logout.StatusCode)
	}
	if lc := refreshCookieOf(t, logout); lc == nil || lc.MaxAge >= 0 {
		t.Errorf("logout with store down must still clear the cookie, got %+v", lc)
	}
}

func TestInsecureCookieOption(t *testing.T) {
	s := newServerWith(t, false)
	if status, body := s.post(t, "/auth/register", `{"email":"alice@example.com","password":"correct horse"}`); status != http.StatusCreated {
		t.Fatalf("register: %d %v", status, body)
	}
	c := refreshCookieOf(t, s.send(t, "/auth/login", `{"email":"alice@example.com","password":"correct horse"}`, ""))
	if c == nil || c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
		t.Errorf("cookie = %+v, want HttpOnly, SameSite=Strict, without Secure", c)
	}
}

func TestValidateEndpoint(t *testing.T) {
	s := newServer(t)
	valid, err := s.tokens.Issue("11111111-1111-1111-1111-111111111111", user.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	expired, err := auth.NewTokenIssuer(secret, -time.Minute).Issue("u", user.RoleStudent)
	if err != nil {
		t.Fatal(err)
	}
	forged, err := auth.NewTokenIssuer([]byte("another-secret-another-secret-123"), time.Minute).Issue("u", user.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	none, err := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{
		"sub": "u", "role": "admin", "iss": "educator-core", "exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name       string
		authHeader string
		wantStatus int
	}{
		{name: "valid", authHeader: "Bearer " + valid.Token, wantStatus: http.StatusOK},
		{name: "scheme is case-insensitive", authHeader: "bearer " + valid.Token, wantStatus: http.StatusOK},
		{name: "missing header", wantStatus: http.StatusUnauthorized},
		{name: "not bearer", authHeader: "Basic dXNlcjpwYXNz", wantStatus: http.StatusUnauthorized},
		{name: "expired", authHeader: "Bearer " + expired.Token, wantStatus: http.StatusUnauthorized},
		{name: "wrong signature", authHeader: "Bearer " + forged.Token, wantStatus: http.StatusUnauthorized},
		{name: "alg none", authHeader: "Bearer " + none, wantStatus: http.StatusUnauthorized},
		{name: "garbage", authHeader: "Bearer not-a-jwt", wantStatus: http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, s.URL+"/auth/validate", nil)
			if err != nil {
				t.Fatal(err)
			}
			if tt.authHeader != "" {
				req.Header.Set("Authorization", tt.authHeader)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()

			if resp.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tt.wantStatus)
			}
			gotID, gotRole := resp.Header.Get("X-User-ID"), resp.Header.Get("X-User-Role")
			if tt.wantStatus == http.StatusOK {
				if gotID != "11111111-1111-1111-1111-111111111111" || gotRole != "admin" {
					t.Errorf("identity headers = %q, %q", gotID, gotRole)
				}
				// The token lives 15 minutes, so the gateway may cache the answer the full 60 s
				// (59 if the second turned over during the test).
				if got := resp.Header.Get("X-Accel-Expires"); got != "60" && got != "59" {
					t.Errorf("X-Accel-Expires = %q, want 60", got)
				}
				return
			}
			if gotID != "" || gotRole != "" {
				t.Errorf("401 must not carry identity headers, got %q, %q", gotID, gotRole)
			}
			if got := resp.Header.Get("X-Accel-Expires"); got != "" {
				t.Errorf("a rejection must not be cacheable, X-Accel-Expires = %q", got)
			}
			var body map[string]any
			if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if errorCode(body) != "invalid_token" {
				t.Errorf("body = %v, want invalid_token", body)
			}
		})
	}
}

// The HTTP client and server trim trailing spaces from header values, so "Bearer "
// is sent through the mux directly to reach the empty-token check.
func TestValidateEmptyBearerToken(t *testing.T) {
	s := newServer(t)
	req := httptest.NewRequest(http.MethodGet, "/auth/validate", nil)
	req.Header["Authorization"] = []string{"Bearer "}
	rec := httptest.NewRecorder()
	s.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("X-User-ID") != "" {
		t.Errorf("status = %d, X-User-ID = %q; want 401 without identity", rec.Code, rec.Header().Get("X-User-ID"))
	}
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
