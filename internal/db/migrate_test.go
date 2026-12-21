package db

import (
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/golang-migrate/migrate/v4"
)

const migrationsDir = "../../migrations"

// Every down migration is only ever run when a rollback is needed, which is the worst moment to
// find one broken. This runs them all, one by one, in a database of its own, then applies the
// whole set again to prove that rolling back left nothing behind.
func TestMigrationsGoUpDownAndUpAgain(t *testing.T) {
	ups, err := filepath.Glob(filepath.Join(migrationsDir, "*.up.sql"))
	if err != nil || len(ups) == 0 {
		t.Fatalf("finding migrations: %v (found %d)", err, len(ups))
	}
	count := len(ups)

	m, dsn := scratchMigrator(t, "jobtrace_migrate_test")

	if err := m.Up(); err != nil {
		t.Fatalf("first Up: %v", err)
	}
	if v, dirty, err := m.Version(); err != nil || dirty || int(v) != count {
		t.Fatalf("after Up: version %d, dirty %v, err %v, want version %d and clean", v, dirty, err, count)
	}

	for i := count; i >= 1; i-- {
		if err := m.Steps(-1); err != nil {
			t.Fatalf("rolling back migration %d: %v", i, err)
		}
	}
	if _, _, err := m.Version(); !errors.Is(err, migrate.ErrNilVersion) {
		t.Fatalf("after rolling everything back, Version err = %v, want ErrNilVersion", err)
	}

	// Rolled all the way back, the database holds no table, view or function of ours.
	var left int
	err = testDBFor(t, dsn).QueryRow(`
		SELECT (SELECT count(*) FROM information_schema.tables
		        WHERE table_schema = 'public' AND table_name <> 'schema_migrations')
		     + (SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
		        WHERE n.nspname = 'public')`).Scan(&left)
	if err != nil {
		t.Fatalf("counting what the rollback left behind: %v", err)
	}
	if left != 0 {
		t.Errorf("rollback left %d tables, views or functions behind, want 0", left)
	}

	if err := m.Up(); err != nil {
		t.Fatalf("Up after rolling back: %v", err)
	}
	if v, dirty, err := m.Version(); err != nil || dirty || int(v) != count {
		t.Errorf("after second Up: version %d, dirty %v, err %v, want version %d and clean", v, dirty, err, count)
	}
}

// Going back to the previous release after a newer one has migrated: the older release does not
// have the newest migration file, and must start anyway and leave the database alone.
func TestRunMigrations_DatabaseNewerThanRelease(t *testing.T) {
	m, dsn := scratchMigrator(t, "jobtrace_newer_test")
	if err := m.Up(); err != nil {
		t.Fatalf("Up: %v", err)
	}
	before, _, err := m.Version()
	if err != nil {
		t.Fatalf("Version: %v", err)
	}
	older := migrationsWithoutNewest(t)

	if err := RunMigrations(dsn, older); err != nil {
		t.Errorf("older release on a newer database: %v, want it to start", err)
	}
	if after, dirty, err := m.Version(); err != nil || dirty || after != before {
		t.Errorf("version %d, dirty %v, err %v, want %d, clean and unchanged", after, dirty, err, before)
	}

	// The newest migration failed halfway: starting would hide a half-changed database.
	if _, err := testDBFor(t, dsn).Exec(`UPDATE schema_migrations SET dirty = true`); err != nil {
		t.Fatalf("marking the database dirty: %v", err)
	}
	var dirtyErr migrate.ErrDirty
	if err := RunMigrations(dsn, older); !errors.As(err, &dirtyErr) {
		t.Errorf("older release on a dirty database: %v, want ErrDirty", err)
	}
}

// A release without its migration files is broken. It must not pass for one that is merely older.
func TestRunMigrations_NoMigrationFiles(t *testing.T) {
	if err := RunMigrations(testDSN, t.TempDir()); err == nil {
		t.Error("RunMigrations with no migration files succeeded, want an error")
	}
}

// migrationsWithoutNewest copies the up migrations, except the newest, to a temporary directory.
func migrationsWithoutNewest(t *testing.T) string {
	t.Helper()
	ups, err := filepath.Glob(filepath.Join(migrationsDir, "*.up.sql"))
	if err != nil || len(ups) < 2 {
		t.Fatalf("finding migrations: %v (found %d)", err, len(ups))
	}
	dir := t.TempDir()
	for _, up := range ups[:len(ups)-1] { // Glob sorts, and the names start with the number
		body, err := os.ReadFile(up)
		if err != nil {
			t.Fatalf("reading %s: %v", up, err)
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(up)), body, 0o600); err != nil {
			t.Fatalf("copying %s: %v", up, err)
		}
	}
	return dir
}

// scratchMigrator creates an empty database of the given name, a migrator for it, and removes
// the database when the test ends. It also returns the database's connection string.
func scratchMigrator(t *testing.T, name string) (*migrate.Migrate, string) {
	t.Helper()
	if _, err := testDB.Exec(`DROP DATABASE IF EXISTS ` + name + ` WITH (FORCE)`); err != nil {
		t.Fatalf("dropping %s: %v", name, err)
	}
	if _, err := testDB.Exec(`CREATE DATABASE ` + name); err != nil {
		t.Fatalf("creating %s: %v", name, err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DROP DATABASE IF EXISTS ` + name + ` WITH (FORCE)`)
	})

	u, err := url.Parse(testDSN)
	if err != nil {
		t.Fatalf("parsing the test DSN: %v", err)
	}
	u.Path = "/" + name

	m, err := migrate.New("file://"+migrationsDir, u.String())
	if err != nil {
		t.Fatalf("migrate.New: %v", err)
	}
	t.Cleanup(func() { m.Close() })
	return m, u.String()
}

// testDBFor opens a second connection pool, for a database other than the shared test one.
func testDBFor(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatalf("opening %s: %v", dsn, err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}
