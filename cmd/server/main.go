package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/joho/godotenv"

	"github.com/ZadeNova/jobtrace/internal/config"
	jobtracedb "github.com/ZadeNova/jobtrace/internal/db"
	"github.com/ZadeNova/jobtrace/internal/handler"
	"github.com/ZadeNova/jobtrace/internal/middleware"
	_ "github.com/lib/pq"
	"github.com/prometheus/client_golang/prometheus/promhttp"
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

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		log.Fatalf("Failed to open db: %v", err)
	}
	defer db.Close()

	err = jobtracedb.RunMigrations(db, "migrations")
	if err != nil {
		log.Fatalf("failed to run migration: %v", err)
	}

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

	handlerChain := middleware.RequestID(middleware.Logging(mux))

	log.Println("Starting server on :8080")
	if err := http.ListenAndServe(":8080", handlerChain); err != nil {
		log.Fatalf("Server failed: %v", err)
	}

}
