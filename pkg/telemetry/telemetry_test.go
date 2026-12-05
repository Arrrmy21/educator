package telemetry_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"educator/pkg/logging"
	"educator/pkg/telemetry"
)

const incomingTraceID = "5b8efff798038103d269b633813fc60c"

// newServer returns the middleware around a mux with a few routes, the span recorder
// and the log output.
func newServer(t *testing.T) (http.Handler, *telemetry.Metrics, *tracetest.SpanRecorder, *bytes.Buffer) {
	t.Helper()
	var logs bytes.Buffer
	log := logging.New(&logs, new(slog.LevelVar))
	m := telemetry.NewMetrics()
	rec := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

	mux := http.NewServeMux()
	mux.HandleFunc("POST /items", func(w http.ResponseWriter, r *http.Request) {
		log.InfoContext(r.Context(), "item created")
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("GET /items/{id}", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "item")
	})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {})
	mux.HandleFunc("GET /panic", func(http.ResponseWriter, *http.Request) { panic("boom") })
	mux.Handle("GET "+telemetry.MetricsPath, m.Handler())
	return telemetry.Middleware(mux, m, tp), m, rec, &logs
}

func do(t *testing.T, h http.Handler, method, path string, header map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestMetrics(t *testing.T) {
	h, _, _, _ := newServer(t)
	do(t, h, http.MethodPost, "/items", nil)
	do(t, h, http.MethodGet, "/items/1", nil)
	do(t, h, http.MethodGet, "/items/2", nil)
	do(t, h, http.MethodGet, "/no/such/path", nil)
	do(t, h, "MADEUP1", "/items", nil)
	do(t, h, "MADEUP2", "/items", nil)
	do(t, h, http.MethodGet, telemetry.MetricsPath, nil)
	func() {
		defer func() {
			if recover() == nil {
				t.Error("the handler's panic was swallowed")
			}
		}()
		do(t, h, http.MethodGet, "/panic", nil)
	}()

	out := do(t, h, http.MethodGet, telemetry.MetricsPath, nil).Body.String()
	for _, want := range []string{
		`http_requests_total{code="201",method="POST",route="POST /items"} 1`,
		// One series per pattern, not per path.
		`http_requests_total{code="200",method="GET",route="GET /items/{id}"} 2`,
		`http_requests_total{code="404",method="GET",route="unmatched"} 1`,
		// Made-up methods share one series.
		`http_requests_total{code="405",method="OTHER",route="unmatched"} 2`,
		`http_requests_total{code="500",method="GET",route="GET /panic"} 1`,
		`http_request_duration_seconds_count{method="GET",route="GET /items/{id}"} 2`,
		"go_goroutines",
		"process_",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("metrics lack %q", want)
		}
	}
	if strings.Contains(out, `route="GET /metrics"`) {
		t.Error("scrapes of /metrics are counted")
	}
}

func TestTracing(t *testing.T) {
	h, _, rec, logs := newServer(t)
	parent := "00-" + incomingTraceID + "-eee19b7ec3c1b174-01"
	resp := do(t, h, http.MethodPost, "/items", map[string]string{"traceparent": parent, logging.RequestIDHeader: "rid-1"})
	do(t, h, http.MethodGet, "/health", nil)

	spans := rec.Ended()
	if len(spans) != 1 {
		t.Fatalf("got %d spans, want 1 (health checks are not traced)", len(spans))
	}
	span := spans[0]
	// A client's traceparent is not trusted: a new trace, linked to the client's.
	if span.Name() != "POST /items" || span.Parent().IsValid() || span.SpanContext().TraceID().String() == incomingTraceID {
		t.Errorf("span %q in trace %s (parent %v), want a new root span named POST /items",
			span.Name(), span.SpanContext().TraceID(), span.Parent().IsValid())
	}
	if links := span.Links(); len(links) != 1 || links[0].SpanContext.TraceID().String() != incomingTraceID {
		t.Errorf("span links = %v, want one link to the incoming trace", links)
	}
	attrs := map[string]string{}
	for _, a := range span.Attributes() {
		attrs[string(a.Key)] = a.Value.String()
	}
	if attrs["request.id"] != "rid-1" || attrs["http.route"] != "POST /items" {
		t.Errorf("span attributes = %v, want request.id rid-1 and http.route", attrs)
	}
	if resp.Header().Get(logging.RequestIDHeader) != "rid-1" {
		t.Errorf("response request ID = %q, want rid-1", resp.Header().Get(logging.RequestIDHeader))
	}

	var entry map[string]any
	if err := json.Unmarshal(logs.Bytes(), &entry); err != nil {
		t.Fatalf("log output %q: %v", logs, err)
	}
	if entry["request_id"] != "rid-1" || entry["trace_id"] != span.SpanContext().TraceID().String() ||
		entry["span_id"] != span.SpanContext().SpanID().String() {
		t.Errorf("log entry = %v, want the request ID and the span's trace and span IDs", entry)
	}
}

func TestDisabledTracing(t *testing.T) {
	tr, err := telemetry.NewTracing(context.Background(), "svc", "", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	log := logging.New(&logs, new(slog.LevelVar))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /x", func(_ http.ResponseWriter, r *http.Request) { log.InfoContext(r.Context(), "x") })
	h := telemetry.Middleware(mux, telemetry.NewMetrics(), tr.Provider)
	do(t, h, http.MethodGet, "/x", map[string]string{"traceparent": "00-" + incomingTraceID + "-eee19b7ec3c1b174-01"})
	// No spans, and the client's trace ID does not show up as if it were ours.
	if strings.Contains(logs.String(), "trace_id") {
		t.Errorf("log %q has a trace_id while tracing is off", logs.String())
	}
	if err := tr.Shutdown(context.Background()); err != nil {
		t.Errorf("Shutdown: %v", err)
	}
}

// The upload handler lifts the server's timeouts with http.ResponseController; every
// writer the middleware wraps must let that through.
func TestResponseControllerThroughMiddleware(t *testing.T) {
	m := telemetry.NewMetrics()
	tp := sdktrace.NewTracerProvider()
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })
	mux := http.NewServeMux()
	mux.HandleFunc("POST /upload", func(w http.ResponseWriter, _ *http.Request) {
		rc := http.NewResponseController(w)
		deadline := time.Now().Add(time.Hour)
		if err := rc.SetReadDeadline(deadline); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if err := rc.SetWriteDeadline(deadline); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	srv := httptest.NewServer(telemetry.Middleware(mux, m, tp))
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/upload", "text/plain", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}
}
