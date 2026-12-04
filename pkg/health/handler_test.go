package health

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func newTestServer(t *testing.T, required, optional map[string]Checker, timeout time.Duration) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	NewHandler(required, optional, timeout, slog.New(slog.NewTextHandler(io.Discard, nil))).Register(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

var (
	okCheck   = CheckerFunc(func(context.Context) error { return nil })
	failCheck = CheckerFunc(func(context.Context) error { return errors.New("connection refused") })
	slowCheck = CheckerFunc(func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	})
)

func TestLive(t *testing.T) {
	srv := newTestServer(t, map[string]Checker{"db": failCheck}, nil, time.Second)

	resp, err := http.Get(srv.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200 (liveness must not depend on checks)", resp.StatusCode)
	}
	var body map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["status"] != "ok" {
		t.Errorf("body = %v, want status ok", body)
	}
}

func TestReady(t *testing.T) {
	tests := []struct {
		name       string
		required   map[string]Checker
		optional   map[string]Checker
		wantCode   int
		wantStatus string
		wantChecks map[string]string
	}{
		{
			name:       "all checks pass",
			required:   map[string]Checker{"postgres": okCheck},
			optional:   map[string]Checker{"redis": okCheck},
			wantCode:   http.StatusOK,
			wantStatus: "ok",
			wantChecks: map[string]string{"postgres": "ok", "redis": "ok"},
		},
		{
			name:       "optional check fails",
			required:   map[string]Checker{"postgres": okCheck},
			optional:   map[string]Checker{"redis": failCheck},
			wantCode:   http.StatusOK,
			wantStatus: "degraded",
			wantChecks: map[string]string{"postgres": "ok", "redis": "unavailable"},
		},
		{
			name:       "required check fails",
			required:   map[string]Checker{"postgres": failCheck},
			optional:   map[string]Checker{"redis": okCheck},
			wantCode:   http.StatusServiceUnavailable,
			wantStatus: "unavailable",
			wantChecks: map[string]string{"postgres": "unavailable", "redis": "ok"},
		},
		{
			name:       "required and optional fail",
			required:   map[string]Checker{"postgres": failCheck},
			optional:   map[string]Checker{"redis": failCheck},
			wantCode:   http.StatusServiceUnavailable,
			wantStatus: "unavailable",
			wantChecks: map[string]string{"postgres": "unavailable", "redis": "unavailable"},
		},
		{
			name:       "required check exceeds timeout",
			required:   map[string]Checker{"postgres": slowCheck},
			optional:   map[string]Checker{"redis": okCheck},
			wantCode:   http.StatusServiceUnavailable,
			wantStatus: "unavailable",
			wantChecks: map[string]string{"postgres": "unavailable", "redis": "ok"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := newTestServer(t, tt.required, tt.optional, 50*time.Millisecond)

			resp, err := http.Get(srv.URL + "/ready")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()

			if resp.StatusCode != tt.wantCode {
				t.Errorf("status = %d, want %d", resp.StatusCode, tt.wantCode)
			}
			if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", ct)
			}
			var body readyResponse
			if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body.Status != tt.wantStatus {
				t.Errorf("status field = %q, want %q", body.Status, tt.wantStatus)
			}
			if !maps.Equal(body.Checks, tt.wantChecks) {
				t.Errorf("checks = %v, want %v", body.Checks, tt.wantChecks)
			}
		})
	}
}

// Each check waits until the other has started, so the request only succeeds
// if the checks run concurrently; run one after another, both time out.
func TestReadyRunsChecksConcurrently(t *testing.T) {
	var started sync.WaitGroup
	started.Add(2)
	barrier := CheckerFunc(func(ctx context.Context) error {
		started.Done()
		done := make(chan struct{})
		go func() { started.Wait(); close(done) }()
		select {
		case <-done:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	srv := newTestServer(t, map[string]Checker{"a": barrier}, map[string]Checker{"b": barrier}, time.Second)

	resp, err := http.Get(srv.URL + "/ready")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200 (checks must run concurrently)", resp.StatusCode)
	}
}

func TestRoutesRejectWrongMethod(t *testing.T) {
	srv := newTestServer(t, map[string]Checker{"db": okCheck}, nil, time.Second)

	resp, err := http.Post(srv.URL+"/health", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want 405", resp.StatusCode)
	}
}
