package middleware

import (
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	httpRequestsTotal = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Total number of HTTP requests processed, labeled by route and status.",
		},
		[]string{"route", "status"},
	)

	httpRequestDuration = promauto.NewHistogramVec(
		prometheus.HistogramOpts{
			Name: "http_request_duration_seconds",
			Help: "HTTP request duration in seconds, labeled by route.",
			// DefBuckets start at 5ms, and nearly every request here finishes under that, so
			// percentiles would be interpolated inside one bucket. 0.1 is the "slow" threshold.
			Buckets: []float64{0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5},
		},
		[]string{"route"},
	)
)

// It has no labels on purpose, so that it exists, at 0, from the moment the app starts. A series
// of httpRequestsTotal only appears with its first request, so increase() and rate() see nothing
// for the first error of a route.
var httpServerErrors = promauto.NewCounter(prometheus.CounterOpts{
	Name: "http_server_errors_total",
	Help: "Requests answered with a 5xx status, health checks and metrics scrapes excluded.",
})

// isProbe reports whether route is one that machines call on a timer: the health checks and the
// metrics scrape.
func isProbe(route string) bool {
	return route == "GET /healthz" || route == "GET /readyz" || route == "GET /metrics"
}

func countRequest(route string, status int) {
	httpRequestsTotal.WithLabelValues(route, strconv.Itoa(status)).Inc()
	if status >= http.StatusInternalServerError && !isProbe(route) {
		httpServerErrors.Inc()
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (rec *statusRecorder) WriteHeader(status int) {
	rec.status = status
	rec.ResponseWriter.WriteHeader(status)
}

func Logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

		next.ServeHTTP(rec, r)

		duration := time.Since(start)

		countRequest(r.Pattern, rec.status)
		httpRequestDuration.WithLabelValues(r.Pattern).Observe(duration.Seconds())

		// A probe that succeeded says nothing new, and every few seconds it would bury the real
		// requests. It is still counted above, and a failing one is still logged.
		if isProbe(r.Pattern) && rec.status < http.StatusBadRequest {
			return
		}

		// InfoContext, not Info: the context carries the span, which is how the log handler
		// adds trace_id and span_id.
		slog.InfoContext(r.Context(),
			"request completed",
			"request_id", RequestIDFromContext(r.Context()),
			"method", r.Method,
			// The pattern that matched, e.g. "GET /api/job-applications/{id}", so that requests
			// can be filtered and grouped whatever IDs their paths have.
			"route", r.Pattern,
			"path", r.URL.Path,
			"status", rec.status,
			"duration_ms", float64(duration)/float64(time.Millisecond),
		)

	})
}
