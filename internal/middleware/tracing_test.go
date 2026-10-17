package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"
)

func TestTracingOnlyTracesAPIPaths(t *testing.T) {
	// otelhttp reads the global provider, so swap in one that records spans in memory and put
	// a no-op back afterwards so later tests are not affected.
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	handler := Tracing(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	tests := []struct {
		name       string
		path       string
		wantTraced bool
	}{
		{"API route", "/api/job-applications/7", true},
		{"API path that matches no route", "/api/nope", true},
		{"Prometheus scrape", "/metrics", false},
		{"liveness probe", "/healthz", false},
		{"readiness probe", "/readyz", false},
		{"frontend page", "/", false},
		{"frontend script", "/app.js", false},
		{"frontend font", "/fonts/inter.woff2", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := len(recorder.Ended())
			handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", tt.path, nil))

			if got := len(recorder.Ended()) > before; got != tt.wantTraced {
				t.Errorf("GET %s traced = %v, want %v", tt.path, got, tt.wantTraced)
			}
		})
	}
}

func TestTracingSkipsAnEmptyRequestID(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	// No RequestID middleware in front, so the context has no request ID.
	handler := Tracing(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/x", nil))

	spans := recorder.Ended()
	if len(spans) != 1 {
		t.Fatalf("expected 1 span, got %d", len(spans))
	}
	for _, a := range spans[0].Attributes() {
		if a.Key == "request_id" {
			t.Errorf("span has request_id=%q, want the attribute left off", a.Value.AsString())
		}
	}
}
