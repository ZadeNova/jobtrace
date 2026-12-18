package main

import (
	"database/sql"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/joho/godotenv"

	"github.com/ZadeNova/jobtrace/internal/config"
	_ "github.com/lib/pq"
)

// openTestDB connects to the test database the other packages use. Same rules as theirs: localhost
// unless TEST_POSTGRES_HOST says otherwise, and never the real database.
func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	_ = godotenv.Load("../../.env")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("loading config: %v", err)
	}
	cfg.PostgresHost = "localhost"
	if host := os.Getenv("TEST_POSTGRES_HOST"); host != "" {
		cfg.PostgresHost = host
	}
	cfg.PostgresDB = "jobtrace_test"

	db, err := sql.Open("postgres", cfg.DSN())
	if err != nil {
		t.Fatalf("opening the test database: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func probe(t *testing.T, handler http.HandlerFunc, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	handler(rec, httptest.NewRequest("GET", target, nil))
	return rec
}

// Liveness only says the process is up. It must not depend on the database, or a database outage
// would make Kubernetes restart a healthy app.
func TestHealthzDoesNotTouchTheDatabase(t *testing.T) {
	rec := probe(t, healthzHandler, "/healthz")

	if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
		t.Errorf("got %d %q, want 200 \"ok\"", rec.Code, rec.Body.String())
	}
}

func TestReadyzReportsTheDatabase(t *testing.T) {
	t.Run("database reachable", func(t *testing.T) {
		rec := probe(t, readyzHandler(openTestDB(t)), "/readyz")

		if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
			t.Errorf("got %d %q, want 200 \"ok\"", rec.Code, rec.Body.String())
		}
	})

	t.Run("database gone", func(t *testing.T) {
		// The handler logs the failed ping; keep that out of the test output.
		previous := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
		t.Cleanup(func() { slog.SetDefault(previous) })

		db := openTestDB(t)
		db.Close()
		rec := probe(t, readyzHandler(db), "/readyz")

		if rec.Code != http.StatusServiceUnavailable || rec.Body.String() != "not ready" {
			t.Errorf("got %d %q, want 503 \"not ready\"", rec.Code, rec.Body.String())
		}
	})
}
