package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ZadeNova/jobtrace/internal/testdb"
	dto "github.com/prometheus/client_model/go"
)

// openTestDB connects to the test database the other packages use.
func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, _, err := testdb.Open()
	if err != nil {
		t.Fatalf("%v", err)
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

// frozenDatabase stands for a Postgres that is running but not answering: connecting does not
// return, whatever the context says, until release is closed.
type frozenDatabase struct{ release chan struct{} }

func (f frozenDatabase) Connect(context.Context) (driver.Conn, error) {
	<-f.release
	return nil, errors.New("released")
}

func (f frozenDatabase) Driver() driver.Driver { return nil }

func TestReadyzDoesNotWaitForAFrozenDatabase(t *testing.T) {
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	release := make(chan struct{})
	db := sql.OpenDB(frozenDatabase{release})
	t.Cleanup(func() { close(release); db.Close() })
	databaseReady.Set(1)

	answered := make(chan int, 1)
	go func() {
		rec := httptest.NewRecorder()
		readyzHandler(db)(rec, httptest.NewRequest("GET", "/readyz", nil))
		answered <- rec.Code
	}()

	select {
	case code := <-answered:
		if code != http.StatusServiceUnavailable {
			t.Errorf("status = %d, want %d", code, http.StatusServiceUnavailable)
		}
		if got := readyGauge(t); got != 0 {
			t.Errorf("database_ready = %v, want 0", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("readyz had not answered after 5s")
	}
}

func readyGauge(t *testing.T) float64 {
	t.Helper()
	var m dto.Metric
	if err := databaseReady.Write(&m); err != nil {
		t.Fatalf("reading gauge: %v", err)
	}
	return m.GetGauge().GetValue()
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
		if got := readyGauge(t); got != 1 {
			t.Errorf("database_ready = %v, want 1", got)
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
		if got := readyGauge(t); got != 0 {
			t.Errorf("database_ready = %v, want 0", got)
		}
	})
}
