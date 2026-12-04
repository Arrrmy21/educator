// Package health serves liveness and readiness endpoints.
package health

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

// Checker reports whether a dependency is reachable.
type Checker interface {
	Ping(ctx context.Context) error
}

// CheckerFunc adapts a function to the Checker interface.
type CheckerFunc func(ctx context.Context) error

// Ping calls f.
func (f CheckerFunc) Ping(ctx context.Context) error { return f(ctx) }

const (
	statusOK          = "ok"
	statusDegraded    = "degraded"
	statusUnavailable = "unavailable"
)

// Handler serves /health and /ready.
type Handler struct {
	required map[string]Checker
	optional map[string]Checker
	timeout  time.Duration
	log      *slog.Logger
}

// NewHandler returns a Handler whose /ready runs every named check with the given timeout.
// A failing required check makes the service unavailable (503); a failing optional
// check only marks it degraded (200), because the service can still serve requests.
func NewHandler(required, optional map[string]Checker, timeout time.Duration, log *slog.Logger) *Handler {
	return &Handler{required: required, optional: optional, timeout: timeout, log: log}
}

// Register adds the health routes to mux.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /health", h.live)
	mux.HandleFunc("GET /ready", h.ready)
}

func (h *Handler) live(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": statusOK})
}

type readyResponse struct {
	Status string            `json:"status"`
	Checks map[string]string `json:"checks"`
}

func (h *Handler) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()

	resp := readyResponse{Checks: make(map[string]string, len(h.required)+len(h.optional))}
	var requiredFailed, optionalFailed bool
	var mu sync.Mutex
	var wg sync.WaitGroup
	run := func(name string, c Checker, required bool) {
		wg.Go(func() {
			err := c.Ping(ctx)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				// Details stay in logs: /ready is reachable through the public gateway.
				h.log.WarnContext(ctx, "readiness check failed", "check", name, "required", required, "error", err)
				resp.Checks[name] = statusUnavailable
				if required {
					requiredFailed = true
				} else {
					optionalFailed = true
				}
				return
			}
			resp.Checks[name] = statusOK
		})
	}
	for name, c := range h.required {
		run(name, c, true)
	}
	for name, c := range h.optional {
		run(name, c, false)
	}
	wg.Wait()

	code := http.StatusOK
	switch {
	case requiredFailed:
		resp.Status = statusUnavailable
		code = http.StatusServiceUnavailable
	case optionalFailed:
		resp.Status = statusDegraded
	default:
		resp.Status = statusOK
	}
	writeJSON(w, code, resp)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
