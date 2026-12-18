package db

import (
	"database/sql"
	"log"
	"os"
	"testing"

	"github.com/joho/godotenv"

	"github.com/ZadeNova/jobtrace/internal/config"
	_ "github.com/lib/pq"
)

var testDB *sql.DB

// testDSN connects to the test database; the migration test derives another database from it.
var testDSN string

// New Test function to apply migrations to the test database.
// This is done to ensure that both the database and test databasee sync.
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
	testDSN = dsn

	testDB, err = sql.Open("postgres", dsn)
	if err != nil {
		log.Fatalf("failed to open test db: %v", err)
	}

	if err := RunMigrations(dsn, "../../migrations"); err != nil {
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
