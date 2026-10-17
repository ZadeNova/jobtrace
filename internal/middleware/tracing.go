package middleware

import (
	"net/http"
	"strings"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// Tracing starts a span for each API request. Everything else is skipped: the frontend's
// static files, and the probes and Prometheus scrape, which would only add noise to Tempo.
func Tracing(next http.Handler) http.Handler {
	return otelhttp.NewHandler(next, "http.server", otelhttp.WithFilter(func(r *http.Request) bool {
		return strings.HasPrefix(r.URL.Path, "/api/")
	}))
}
