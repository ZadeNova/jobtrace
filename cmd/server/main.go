package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/XSAM/otelsql"
	"github.com/joho/godotenv"

	"github.com/ZadeNova/jobtrace/internal/config"
	jobtracedb "github.com/ZadeNova/jobtrace/internal/db"
	"github.com/ZadeNova/jobtrace/internal/handler"
	"github.com/ZadeNova/jobtrace/internal/middleware"
	"github.com/ZadeNova/jobtrace/internal/telemetry"
	_ "github.com/lib/pq"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const (
	maxBodyBytes = 1 << 20 // 1 MiB; real payloads are a few hundred bytes to a few KB of notes

	// Postgres connections cost memory on a small shared machine. The busiest page (Stats)
	// needs three at once; a request over the cap waits a few milliseconds, it does not fail.
	// Only maxIdleConns stay open between bursts, so the pool shrinks back after one.
	maxOpenConns    = 3
	maxIdleConns    = 2
	connMaxLifetime = 30 * time.Minute

	// Docker sends SIGKILL 10s after SIGTERM by default, so finish before that.
	shutdownTimeout = 8 * time.Second
)

// What the last readiness check found, for the dashboard. A gauge, because the question is whether
// the database is reachable now, which a count of failed checks cannot answer.
var databaseReady = promauto.NewGauge(prometheus.GaugeOpts{
	Name: "database_ready",
	Help: "1 if the last readiness check reached Postgres, 0 if it did not.",
})

func healthzHandler(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("ok"))
}

func readyzHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		// The ping has its own goroutine because the context alone does not bound it: when it
		// expires, lib/pq asks Postgres to cancel and then waits for the reply, which a frozen
		// server never sends. The channel is buffered so that a late ping can still finish.
		ping := make(chan error, 1)
		go func() { ping <- db.PingContext(ctx) }()

		var err error
		select {
		case err = <-ping:
		case <-ctx.Done():
			err = ctx.Err()
		}

		if err != nil {
			databaseReady.Set(0)
			slog.Error("readyz: db ping failed", "error", err)
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte("not ready"))

		} else {
			databaseReady.Set(1)
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("ok"))
		}
	}
}

func main() {

	// JSON on stdout so Alloy can parse the fields into Loki. Set first, so every line the
	// process writes (including the log package's) is JSON. The trace handler adds trace_id
	// and span_id to lines logged with a context that carries a span.
	slog.SetDefault(slog.New(telemetry.NewTraceHandler(slog.NewJSONHandler(os.Stdout, nil))))

	if err := godotenv.Load(); err != nil {
		slog.Info("no .env file found, relying on real environment variables")
	}

	cfg, err := config.Load()

	if err != nil {
		slog.Error("failed to retrieve credentials", "error", err)
		os.Exit(1)
	}

	dsn := cfg.DSN()

	// Migrations get a connection of their own, closed before the app's pool is opened.
	err = jobtracedb.RunMigrations(dsn, "migrations")
	if err != nil {
		slog.Error("failed to run migrations", "error", err)
		os.Exit(1)
	}

	// Spans are batched and sent in the background, so a Tempo outage cannot stop requests.
	// Init only fails on bad configuration, never on an unreachable collector.
	shutdownTracing, err := telemetry.Init(context.Background())
	if err != nil {
		slog.Error("failed to set up tracing", "error", err)
		os.Exit(1)
	}

	// The pool resets a connection before reusing it. For the readiness ping there is no request to
	// attach that to, so each check would be stored as a trace of its own.
	db, err := otelsql.Open("postgres", dsn, otelsql.WithSpanOptions(otelsql.SpanOptions{OmitConnResetSession: true}))
	if err != nil {
		slog.Error("failed to open db", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	db.SetMaxOpenConns(maxOpenConns)
	db.SetMaxIdleConns(maxIdleConns)
	db.SetConnMaxLifetime(connMaxLifetime)

	// Exposes db.Stats() as go_sql_* metrics, read at scrape time, so pool saturation
	// (in-use connections, requests that had to wait) shows up in Prometheus.
	prometheus.MustRegister(collectors.NewDBStatsCollector(db, "jobtrace"))
	// The migrations have just reached the database, so do not report it down until a check does.
	databaseReady.Set(1)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthzHandler)
	mux.HandleFunc("GET /readyz", readyzHandler(db))

	// Prometheus
	mux.Handle("GET /metrics", promhttp.Handler())

	// CRUD handlers for Job Application
	mux.HandleFunc("POST /api/job-applications", handler.CreateJobApplicationHandler(db))
	mux.HandleFunc("GET /api/job-applications", handler.ListJobApplicationsHandler(db))
	mux.HandleFunc("GET /api/job-applications/{id}", handler.GetJobApplicationHandler(db))
	mux.HandleFunc("PATCH /api/job-applications/{id}", handler.UpdateJobApplicationHandler(db))
	mux.HandleFunc("DELETE /api/job-applications/{id}", handler.DeleteJobApplicationHandler(db))

	// Handlers for Applications events
	mux.HandleFunc("POST /api/job-applications/{id}/events", handler.CreateApplicationEventHandler(db))
	mux.HandleFunc("PATCH /api/job-applications/{id}/events/{event_id}", handler.UpdateApplicationEventHandler(db))
	mux.HandleFunc("DELETE /api/job-applications/{id}/events/{event_id}", handler.DeleteApplicationEventHandler(db))

	// Handlers for Aggregation/Stats
	mux.HandleFunc("GET /api/stats/summary", handler.GetFunnelSummaryHandler(db))
	mux.HandleFunc("GET /api/stats/flow", handler.GetApplicationFlowHandler(db))
	mux.HandleFunc("GET /api/stats/status-breakdown", handler.GetStatusBreakdownHandler(db))

	// Frontend: everything the routes above did not match. Relative to the working
	// directory, like migrations (the Dockerfile copies web/ to /web).
	mux.Handle("GET /", handler.StaticHandler("web/static"))

	// Tracing sits just inside RequestID, not outside it: RequestID passes on a copy of the
	// request, and the mux records the matched route on the request it is given. With a copy
	// in between, otelhttp never sees the route and every span is named just "GET".
	// SecurityHeaders is outermost so every response carries its headers. Recover is inside
	// Logging so a panic is logged and counted as the 500 it turns into. APINotFound wraps the mux
	// itself: it turns a request to an unknown /api/ path into a JSON 404 and hands every other
	// request to the mux unchanged.
	handlerChain := middleware.SecurityHeaders(middleware.RequestID(middleware.Tracing(middleware.Logging(middleware.Recover(middleware.MaxBodyBytes(maxBodyBytes)(handler.APINotFound(mux)))))))

	srv := &http.Server{
		Addr:              ":8080",
		Handler:           handlerChain,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serverErr := make(chan error, 1)
	go func() {
		slog.Info("starting server", "addr", srv.Addr)
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	select {
	case err := <-serverErr:
		slog.Error("server failed", "error", err)
		os.Exit(1)
	case <-ctx.Done():
	}

	// Restore default signal handling so a second Ctrl+C force-quits a stuck shutdown.
	stop()
	slog.Info("shutting down, waiting for in-flight requests to finish")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("graceful shutdown did not complete", "error", err)
	}

	// Flush the spans of the requests that just finished. It shares shutdownCtx so the server
	// and the flush together stay inside the deadline Docker allows before SIGKILL.
	if err := shutdownTracing(shutdownCtx); err != nil {
		slog.Error("flushing traces failed", "error", err)
	}

	slog.Info("server stopped")
}
