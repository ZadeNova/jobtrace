package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"

	"github.com/ZadeNova/jobtrace/internal/config"
	jobtracedb "github.com/ZadeNova/jobtrace/internal/db"
	"github.com/ZadeNova/jobtrace/internal/handler"
	"github.com/ZadeNova/jobtrace/internal/middleware"
	_ "github.com/lib/pq"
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

func healthzHandler(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("ok"))
}

func readyzHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		err := db.PingContext(ctx)

		if err != nil {
			log.Printf("readyz: db ping failed %v", err)
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte("not ready"))

		} else {
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("ok"))
		}
	}
}

func main() {

	if err := godotenv.Load(); err != nil {
		log.Println("no .env file found, relying on real environment variables")
	}

	cfg, err := config.Load()

	if err != nil {
		log.Fatalf("Failed to retrieve credentials: %v", err)
	}

	dsn := fmt.Sprintf(
		"host=%s port=%s user=%s password=%s dbname=%s sslmode=disable",
		cfg.PostgresHost, cfg.PostgresPort, cfg.PostgresUser, cfg.PostgresPassword, cfg.PostgresDB,
	)

	// Migrations get a connection of their own, closed before the app's pool is opened.
	err = jobtracedb.RunMigrations(dsn, "migrations")
	if err != nil {
		log.Fatalf("failed to run migration: %v", err)
	}

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		log.Fatalf("Failed to open db: %v", err)
	}
	defer db.Close()

	db.SetMaxOpenConns(maxOpenConns)
	db.SetMaxIdleConns(maxIdleConns)
	db.SetConnMaxLifetime(connMaxLifetime)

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
	mux.HandleFunc("DELETE /api/job-applications/{id}/events/{event_id}", handler.DeleteApplicationEventHandler(db))

	// Handlers for Aggregation/Stats
	mux.HandleFunc("GET /api/stats/summary", handler.GetFunnelSummaryHandler(db))
	mux.HandleFunc("GET /api/stats/flow", handler.GetApplicationFlowHandler(db))
	mux.HandleFunc("GET /api/stats/status-breakdown", handler.GetStatusBreakdownHandler(db))

	// Frontend: everything the routes above did not match. Relative to the working
	// directory, like migrations (the Dockerfile copies web/ to /web).
	mux.Handle("GET /", handler.StaticHandler("web/static"))

	handlerChain := middleware.RequestID(middleware.Logging(middleware.MaxBodyBytes(maxBodyBytes)(mux)))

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
		log.Println("Starting server on :8080")
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	select {
	case err := <-serverErr:
		log.Fatalf("Server failed: %v", err)
	case <-ctx.Done():
	}

	// Restore default signal handling so a second Ctrl+C force-quits a stuck shutdown.
	stop()
	log.Println("Shutting down, waiting for in-flight requests to finish")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("Graceful shutdown did not complete: %v", err)
	}

	log.Println("Server stopped")
}
