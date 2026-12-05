package logging_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"

	"educator/pkg/logging"
)

func TestParseLevel(t *testing.T) {
	tests := []struct {
		in      string
		want    slog.Level
		wantErr bool
	}{
		{"", slog.LevelInfo, false},
		{"debug", slog.LevelDebug, false},
		{"INFO", slog.LevelInfo, false},
		{"Warn", slog.LevelWarn, false},
		{"error", slog.LevelError, false},
		{"verbose", 0, true},
		{"info+2", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := logging.ParseLevel(tt.in)
			if (err != nil) != tt.wantErr || (!tt.wantErr && got != tt.want) {
				t.Errorf("ParseLevel(%q) = %v, %v; want %v, error %v", tt.in, got, err, tt.want, tt.wantErr)
			}
		})
	}
}

// entries decodes the JSON lines in buf.
func entries(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("not JSON: %q", line)
		}
		out = append(out, m)
	}
	return out
}

func TestLoggerLevelAndRequestID(t *testing.T) {
	var buf bytes.Buffer
	level := new(slog.LevelVar)
	log := logging.New(&buf, level).With("service", "test")

	ctx := logging.WithRequestID(context.Background(), "req-1")
	log.DebugContext(ctx, "hidden at info")
	log.InfoContext(ctx, "with id")
	log.Info("without context")
	level.Set(slog.LevelDebug)
	log.WithGroup("g").DebugContext(ctx, "now visible", "k", "v")

	got := entries(t, &buf)
	if len(got) != 3 {
		t.Fatalf("got %d entries, want 3: %v", len(got), got)
	}
	if got[0]["msg"] != "with id" || got[0]["request_id"] != "req-1" || got[0]["service"] != "test" {
		t.Errorf("entry 0 = %v, want request_id req-1 and the With attribute", got[0])
	}
	if _, ok := got[1]["request_id"]; ok {
		t.Errorf("entry without a request context has request_id: %v", got[1])
	}
	if got[2]["msg"] != "now visible" {
		t.Errorf("entry 2 = %v, want the debug entry after raising the level", got[2])
	}
}

func TestLoggerTraceIDs(t *testing.T) {
	var buf bytes.Buffer
	log := logging.New(&buf, new(slog.LevelVar))
	tp := sdktrace.NewTracerProvider()
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })
	ctx, span := tp.Tracer("test").Start(context.Background(), "op")
	defer span.End()
	traceID, _ := trace.TraceIDFromHex("5b8efff798038103d269b633813fc60c")
	spanID, _ := trace.SpanIDFromHex("eee19b7ec3c1b174")
	// A span context that nothing records, like a client's traceparent with tracing off.
	remote := trace.ContextWithSpanContext(context.Background(),
		trace.NewSpanContext(trace.SpanContextConfig{TraceID: traceID, SpanID: spanID, TraceFlags: trace.FlagsSampled, Remote: true}))

	log.InfoContext(ctx, "in a span")
	log.InfoContext(context.Background(), "no span")
	log.InfoContext(remote, "remote span context only")

	got := entries(t, &buf)
	sc := span.SpanContext()
	if got[0]["trace_id"] != sc.TraceID().String() || got[0]["span_id"] != sc.SpanID().String() {
		t.Errorf("entry in a span = %v, want trace_id and span_id", got[0])
	}
	for _, e := range got[1:] {
		if _, ok := e["trace_id"]; ok {
			t.Errorf("entry without a recorded span has trace_id: %v", e)
		}
	}
}

func TestRequestIDMiddleware(t *testing.T) {
	uuidV7 := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	tests := []struct {
		name, header string
		keep         bool
	}{
		{"gateway id kept", "4f6c1b0e9a7d4c2e8b5a3f1d0c9e8b7a", true},
		{"missing", "", false},
		{"forged log content", "x\n{\"level\":\"ERROR\"}", false},
		{"too long", strings.Repeat("a", 65), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var seen string
			h := logging.RequestID(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				seen = logging.RequestIDFrom(r.Context())
			}))
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.header != "" {
				req.Header.Set(logging.RequestIDHeader, tt.header)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Header().Get(logging.RequestIDHeader) != seen {
				t.Errorf("response header %q != context ID %q", rec.Header().Get(logging.RequestIDHeader), seen)
			}
			if tt.keep && seen != tt.header {
				t.Errorf("ID = %q, want the gateway's %q", seen, tt.header)
			}
			if !tt.keep && !uuidV7.MatchString(seen) {
				t.Errorf("ID = %q, want a new UUIDv7", seen)
			}
		})
	}
}
