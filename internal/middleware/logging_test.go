package middleware

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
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
