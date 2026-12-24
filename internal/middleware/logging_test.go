package middleware

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/ZadeNova/jobtrace/internal/telemetry"
)

// requestLog sends one GET through RequestID, Tracing and Logging and returns the decoded
// "request completed" log line along with the spans that were recorded.
func requestLog(t *testing.T, path string) (map[string]any, []sdktrace.ReadOnlySpan) {
	t.Helper()

	// Both the tracer provider and the default logger are process-wide, so put them back.
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(telemetry.NewTraceHandler(slog.NewJSONHandler(&buf, nil))))
	t.Cleanup(func() {
		otel.SetTracerProvider(noop.NewTracerProvider())
		slog.SetDefault(previous)
	})

	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {})
	handler := RequestID(Tracing(Logging(mux)))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil))

	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("expected one JSON log line, got %q: %v", buf.String(), err)
	}
	return line, recorder.Ended()
}

func TestRequestLogCarriesTheTraceOfAnAPIRequest(t *testing.T) {
	line, spans := requestLog(t, "/api/job-applications")

	if len(spans) != 1 {
		t.Fatalf("expected 1 span, got %d", len(spans))
	}
	span := spans[0]

	if got := line["trace_id"]; got != span.SpanContext().TraceID().String() {
		t.Errorf("log trace_id = %v, want %s", got, span.SpanContext().TraceID())
	}
	if got := line["span_id"]; got != span.SpanContext().SpanID().String() {
		t.Errorf("log span_id = %v, want %s", got, span.SpanContext().SpanID())
	}

	// The span carries the same request ID as the log line, so either can be searched for.
	var spanRequestID string
	for _, a := range span.Attributes() {
		if a.Key == "request_id" {
			spanRequestID = a.Value.AsString()
		}
	}
	if spanRequestID == "" || spanRequestID != line["request_id"] {
		t.Errorf("span request_id = %q, log request_id = %v, want them equal and non-empty", spanRequestID, line["request_id"])
	}
}

func TestRequestLogHasNoTraceFieldsOutsideTheAPI(t *testing.T) {
	line, spans := requestLog(t, "/app.js")

	if len(spans) != 0 {
		t.Fatalf("expected no span for a static file, got %d", len(spans))
	}
	for _, key := range []string{"trace_id", "span_id"} {
		if _, ok := line[key]; ok {
			t.Errorf("a request with no span should not log %s, got line %v", key, line)
		}
	}
}

// serveOnce sends one GET through Logging to a handler that answers pattern with status, and
// returns what was logged.
func serveOnce(t *testing.T, pattern, path string, status int) string {
	t.Helper()
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	mux := http.NewServeMux()
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) })
	Logging(mux).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil))
	return buf.String()
}

func TestProbesAreLoggedOnlyWhenTheyFail(t *testing.T) {
	for _, path := range []string{"/healthz", "/readyz", "/metrics"} {
		if got := serveOnce(t, "GET "+path, path, http.StatusOK); got != "" {
			t.Errorf("a successful %s was logged: %s", path, got)
		}
		if got := serveOnce(t, "GET "+path, path, http.StatusServiceUnavailable); got == "" {
			t.Errorf("a failing %s was not logged", path)
		}
	}
}

func TestRequestLogCarriesTheRoute(t *testing.T) {
	got := serveOnce(t, "GET /things/{id}", "/things/7", http.StatusOK)
	if !strings.Contains(got, `"route":"GET /things/{id}"`) || !strings.Contains(got, `"path":"/things/7"`) {
		t.Errorf("log = %s, want the route pattern and the path", got)
	}
}

func TestServerErrorCounter(t *testing.T) {
	for _, tt := range []struct {
		route  string
		status int
		want   float64
	}{
		{"GET /ok", http.StatusOK, 0},
		{"GET /missing", http.StatusNotFound, 0},
		{"GET /gone-client", 499, 0},
		{"GET /broken", http.StatusInternalServerError, 1},
		{"GET /readyz", http.StatusServiceUnavailable, 0},
	} {
		path := strings.TrimPrefix(tt.route, "GET ")
		before := counterValue(t, httpServerErrors)
		serveOnce(t, tt.route, path, tt.status)
		if got := counterValue(t, httpServerErrors) - before; got != tt.want {
			t.Errorf("%s %d: http_server_errors_total rose by %v, want %v", tt.route, tt.status, got, tt.want)
		}
	}
}
