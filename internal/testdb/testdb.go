// Package testdb is the one description of how tests reach their database. Only test files
// import it, so it is not part of the server binary.
//
// It does not run the migrations: that is internal/db's job, and db's own tests use this package,
// so importing db from here would be an import cycle.
package testdb

import (
	"database/sql"
	"fmt"
	"os"

	"github.com/joho/godotenv"
	_ "github.com/lib/pq" // the "postgres" driver

	"github.com/ZadeNova/jobtrace/internal/config"
)

// Open returns a handle to the test database and the connection string it was opened with. The
// login comes from the environment or the repository's .env file. The database is jobtrace_test,
// never the real one, on localhost unless TEST_POSTGRES_HOST names another (a database in
// another container or machine). Open does not connect; the first query does.
func Open() (*sql.DB, string, error) {
	// go test runs in the tested package's directory, and every package with database tests is
	// two levels below the root. No file there is fine: CI sets the variables itself.
	_ = godotenv.Load("../../.env")

	cfg, err := config.Load()
	if err != nil {
		return nil, "", fmt.Errorf("loading test config: %w", err)
	}
	cfg.PostgresHost = "localhost"
	if host := os.Getenv("TEST_POSTGRES_HOST"); host != "" {
		cfg.PostgresHost = host
	}
	cfg.PostgresDB = "jobtrace_test"
	dsn := cfg.DSN()

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, "", fmt.Errorf("opening the test database: %w", err)
	}
	return db, dsn, nil
}
