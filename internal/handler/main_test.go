package handler

import (
	"database/sql"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/joho/godotenv"

	"github.com/ZadeNova/jobtrace/internal/config"
	jobtracedb "github.com/ZadeNova/jobtrace/internal/db"
	_ "github.com/lib/pq"
)

var testDB *sql.DB

func TestMain(m *testing.M) {
	_ = godotenv.Load("../../.env")

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}

	// The tests run against their own database, never the real one. The server is localhost
	// unless TEST_POSTGRES_HOST names another (a database in another container or machine).
	cfg.PostgresHost = "localhost"
	if host := os.Getenv("TEST_POSTGRES_HOST"); host != "" {
		cfg.PostgresHost = host
	}
	cfg.PostgresDB = "jobtrace_test"
	dsn := cfg.DSN()

	testDB, err = sql.Open("postgres", dsn)
	if err != nil {
		log.Fatalf("failed to open test db: %v", err)
	}

	if err := jobtracedb.RunMigrations(dsn, "../../migrations"); err != nil {
		log.Fatalf("failed to run migrations on test db: %v", err)
	}

	// Start from empty tables, so rows an earlier run left behind (it crashed before its
	// cleanup ran) cannot affect this one. Events go with their applications (ON DELETE CASCADE).
	if _, err := testDB.Exec(`DELETE FROM job_applications`); err != nil {
		log.Fatalf("failed to clear test db: %v", err)
	}

	code := m.Run()

	testDB.Close()
	os.Exit(code)
}

// jsonRequest builds a request carrying a JSON body with the Content-Type the handlers require.
func jsonRequest(method, target, body string) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return req
}

// createTestApplication inserts an application and deletes it when the test ends.
func createTestApplication(t *testing.T, company string) jobtracedb.JobApplication {
	t.Helper()
	app, err := jobtracedb.CreateJobApplication(t.Context(), testDB, company, "Test Role", nil, nil)
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID)
	})
	return app
}
