package db

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source"
	"github.com/golang-migrate/migrate/v4/source/file"
)

// RunMigrations applies any pending migrations using a connection pool of its own, which it
// closes before returning. golang-migrate keeps one connection checked out until it is
// closed, and closing it also closes the *sql.DB it was given, so sharing the application's
// pool would either leak a connection or shut the pool down.
//
// A database newer than the newest migration here is left as it is, with a warning, so that an
// older release can be started again after a newer one has migrated. That relies on every
// migration keeping the previous release working. A migration that failed halfway (a dirty
// database) is still an error, whatever its version.
func RunMigrations(dsn, migrationsPath string) error {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return fmt.Errorf("opening migration connection: %w", err)
	}

	driver, err := postgres.WithInstance(db, &postgres.Config{})
	if err != nil {
		db.Close()
		return fmt.Errorf("creating migrate driver: %w", err)
	}

	files, err := (&file.File{}).Open("file://" + migrationsPath)
	if err != nil {
		driver.Close()
		return fmt.Errorf("opening migrations: %w", err)
	}

	m, err := migrate.NewWithInstance("file", files, "postgres", driver)
	if err != nil {
		files.Close()
		driver.Close()
		return fmt.Errorf("creating migrator: %w", err)
	}
	// Closes the files, the driver, its connection and db.
	defer m.Close()

	newest, err := newestMigration(files)
	if err != nil {
		return fmt.Errorf("finding the newest migration: %w", err)
	}
	current, dirty, err := m.Version()
	if err != nil && !errors.Is(err, migrate.ErrNilVersion) { // ErrNilVersion: nothing applied yet
		return fmt.Errorf("reading the database version: %w", err)
	}
	if current > newest && !dirty {
		slog.Warn("database is newer than this release, not migrating",
			"database_version", current, "newest_migration", newest)
		return nil
	}

	err = m.Up()
	if err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("running migrations: %w", err)
	}

	return nil
}

// newestMigration returns the highest version among the migration files. Having none is an error.
func newestMigration(files source.Driver) (uint, error) {
	version, err := files.First()
	if err != nil {
		return 0, err
	}
	for {
		next, err := files.Next(version)
		if errors.Is(err, fs.ErrNotExist) { // version was the last one
			return version, nil
		}
		if err != nil {
			return 0, err
		}
		version = next
	}
}
