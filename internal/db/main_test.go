package db

import (
	"database/sql"
	"log"
	"os"
	"testing"

	"github.com/ZadeNova/jobtrace/internal/testdb"
)

var testDB *sql.DB

// testDSN connects to the test database; the migration test derives another database from it.
var testDSN string

// New Test function to apply migrations to the test database.
// This is done to ensure that both the database and test databasee sync.
func TestMain(m *testing.M) {
	var dsn string
	var err error
	testDB, dsn, err = testdb.Open()
	if err != nil {
		log.Fatalf("failed to open test db: %v", err)
	}
	testDSN = dsn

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
