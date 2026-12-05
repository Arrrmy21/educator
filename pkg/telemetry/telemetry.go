// Package telemetry gives the services Prometheus metrics, OpenTelemetry tracing and the
// HTTP middleware that ties both to the request ID (package logging).
package telemetry

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"educator/pkg/logging"
)

// MetricsPath is where each service serves Prometheus metrics. It is scraped on the
// compose network and must not be routable through the gateway.
const MetricsPath = "/metrics"

// unmatched is the route label of requests no pattern matched (404s, 405s), so random
// paths cannot create new series.
const unmatched = "unmatched"

// Metrics holds a service's Prometheus registry and HTTP metrics. The service label comes
// from the scrape target, so the metric names are the same in every service.
type Metrics struct {
	reg      *prometheus.Registry
	requests *prometheus.CounterVec
	duration *prometheus.HistogramVec
}

// NewMetrics returns HTTP metrics plus the Go runtime and process collectors.
func NewMetrics() *Metrics {
	m := &Metrics{
		reg: prometheus.NewRegistry(),
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "HTTP requests handled, by method, route pattern and status code.",
		}, []string{"method", "route", "code"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "http_request_duration_seconds",
			Help: "Time to handle an HTTP request, by method and route pattern.",
			// The defaults stop at 10s; uploads and slow segment fetches take longer.
			Buckets: append(prometheus.DefBuckets, 30, 120, 600),
		}, []string{"method", "route"}),
	}
	m.reg.MustRegister(m.requests, m.duration,
		collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	return m
}

// Handler serves the metrics in the Prometheus text format.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.reg, promhttp.HandlerOpts{})
}

// Tracing is a tracer provider and the function that flushes and stops it.
type Tracing struct {
	Provider trace.TracerProvider
	Shutdown func(context.Context) error
}

// NewTracing exports spans of service over OTLP/HTTP to endpoint, the full URL including
// the path (e.g. http://jaeger:4318/v1/traces). An empty endpoint disables tracing.
// OpenTelemetry's own errors (an unreachable collector) are logged to log.
func NewTracing(ctx context.Context, service, endpoint string, log *slog.Logger) (Tracing, error) {
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		log.Warn("opentelemetry error", "error", err)
	}))
	if endpoint == "" {
		return Tracing{Provider: noop.NewTracerProvider(), Shutdown: func(context.Context) error { return nil }}, nil
	}
	// Exporting is asynchronous (batched): an unreachable collector costs dropped
	// spans, never a slow request.
	exp, err := otlptracehttp.New(ctx, otlptracehttp.WithEndpointURL(endpoint))
	if err != nil {
		return Tracing{}, fmt.Errorf("create trace exporter: %w", err)
	}
	res, err := resource.Merge(resource.Default(), resource.NewSchemaless(semconv.ServiceName(service)))
	if err != nil {
		return Tracing{}, fmt.Errorf("create trace resource: %w", err)
	}
	tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(exp), sdktrace.WithResource(res))
	return Tracing{Provider: tp, Shutdown: tp.Shutdown}, nil
}

// Middleware wraps a service's mux: a server span per request, the request ID
// (logging.RequestID) recorded on the span, and request metrics. Spans and metrics are
// named after the matched route pattern, never the raw path. Health checks and metrics
// scrapes are not traced.
//
// Every request starts a new trace: the gateway passes client headers through and starts
// no trace itself, so an incoming traceparent is the client's choice. Trusting it would
// let a client merge requests into one trace or switch sampling off; it is kept only as
// a span link.
func Middleware(mux http.Handler, m *Metrics, tp trace.TracerProvider) http.Handler {
	h := m.instrument(mux)
	h = logging.RequestID(withRequestIDOnSpan(h))
	return otelhttp.NewHandler(h, "http",
		otelhttp.WithTracerProvider(tp),
		otelhttp.WithPropagators(propagation.TraceContext{}),
		otelhttp.WithPublicEndpointFn(func(*http.Request) bool { return true }),
		otelhttp.WithFilter(func(r *http.Request) bool {
			switch r.URL.Path {
			case MetricsPath, "/health", "/ready":
				return false
			}
			return true
		}),
	)
}

func withRequestIDOnSpan(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		trace.SpanFromContext(r.Context()).SetAttributes(attribute.String("request.id", logging.RequestIDFrom(r.Context())))
		next.ServeHTTP(w, r)
	})
}

// knownMethods are counted under their own name; any other method token a client sends
// is "OTHER", so made-up methods cannot create new series.
var knownMethods = map[string]bool{
	http.MethodGet: true, http.MethodHead: true, http.MethodPost: true, http.MethodPut: true, http.MethodPatch: true,
	http.MethodDelete: true, http.MethodOptions: true, http.MethodConnect: true, http.MethodTrace: true,
}

// instrument must wrap the ServeMux directly: the mux records the matched pattern on the
// request it is given (r.Pattern), which is read here after it returns. A handler that
// panics is counted as a 500 before the panic goes on to net/http.
func (m *Metrics) instrument(mux http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			if p := recover(); p != nil {
				rec.status = http.StatusInternalServerError
				m.record(r, rec.status, start)
				panic(p)
			}
		}()
		mux.ServeHTTP(rec, r)
		m.record(r, rec.status, start)
	})
}

func (m *Metrics) record(r *http.Request, status int, start time.Time) {
	route := r.Pattern
	if route == "" {
		route = unmatched
	} else {
		span := trace.SpanFromContext(r.Context())
		span.SetName(route)
		span.SetAttributes(semconv.HTTPRoute(route))
	}
	if r.URL.Path == MetricsPath {
		return
	}
	method := r.Method
	if !knownMethods[method] {
		method = "OTHER"
	}
	m.requests.WithLabelValues(method, route, strconv.Itoa(status)).Inc()
	m.duration.WithLabelValues(method, route).Observe(time.Since(start).Seconds())
}

// statusRecorder notes the response status. Unwrap keeps http.ResponseController
// working through it (the upload handler lifts its deadlines that way).
type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (s *statusRecorder) WriteHeader(code int) {
	if !s.wroteHeader {
		s.status, s.wroteHeader = code, true
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(p []byte) (int, error) {
	s.wroteHeader = true
	return s.ResponseWriter.Write(p)
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }
