package middleware

import (
	"net/http"
	"strings"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// Tracing starts a span for each API request. Everything else is skipped: the frontend's
// static files, and the probes and Prometheus scrape, which would only add noise to Tempo.
// The span also carries the request ID, so a trace can be found from the ID the UI shows on
// a 500.
func Tracing(next http.Handler) http.Handler {
	withRequestID := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id := RequestIDFromContext(r.Context()); id != "" {
			trace.SpanFromContext(r.Context()).SetAttributes(attribute.String("request_id", id))
		}
		next.ServeHTTP(w, r)
	})

	return otelhttp.NewHandler(withRequestID, "http.server", otelhttp.WithFilter(func(r *http.Request) bool {
		return strings.HasPrefix(r.URL.Path, "/api/")
	}))
}
