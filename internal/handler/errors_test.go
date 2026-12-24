package handler

import (
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// closedDB returns a database handle that fails every query, to reach the 500 paths.
func closedDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("postgres", "postgres://unused@localhost/unused?sslmode=disable")
	if err != nil {
		t.Fatalf("sql.Open returned error: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("Close returned error: %v", err)
	}
	return db
}

// handlerCase describes one request to one handler, with its path values already filled in.
type handlerCase struct {
	name       string
	handler    func(*sql.DB) http.HandlerFunc
	method     string
	body       string
	pathValues map[string]string
}

func (c handlerCase) do(db *sql.DB) *httptest.ResponseRecorder {
	req := httptest.NewRequest(c.method, "/", strings.NewReader(c.body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range c.pathValues {
		req.SetPathValue(k, v)
	}
	rec := httptest.NewRecorder()
	c.handler(db)(rec, req)
	return rec
}

func errorMessage(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not a JSON error: %q", rec.Body.String())
	}
	return body["error"]
}

// A database failure must come out as a JSON 500 that does not leak the cause. Each handler
// has its own 500 branch, so each one is tried.
func TestHandlersAnswer500WhenTheDatabaseFails(t *testing.T) {
	// serverError writes the failure to the default logger; keep the expected ones out of the output.
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	id := map[string]string{"id": "1"}
	tests := []handlerCase{
		{"create application", CreateJobApplicationHandler, "POST", `{"company":"A","role_title":"B"}`, nil},
		{"list applications", ListJobApplicationsHandler, "GET", "", nil},
		{"get application", GetJobApplicationHandler, "GET", "", id},
		{"update application", UpdateJobApplicationHandler, "PATCH", `{"notes":"x"}`, id},
		{"delete application", DeleteJobApplicationHandler, "DELETE", "", id},
		{"create event", CreateApplicationEventHandler, "POST", `{"status":"applied"}`, id},
		{"update event", UpdateApplicationEventHandler, "PATCH", `{"notes":"x"}`, map[string]string{"id": "1", "event_id": "1"}},
		{"delete event", DeleteApplicationEventHandler, "DELETE", "", map[string]string{"id": "1", "event_id": "1"}},
		{"funnel summary", GetFunnelSummaryHandler, "GET", "", nil},
		{"application flow", GetApplicationFlowHandler, "GET", "", nil},
		{"status breakdown", GetStatusBreakdownHandler, "GET", "", nil},
	}

	db := closedDB(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := tt.do(db)
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d, want %d, body: %s", rec.Code, http.StatusInternalServerError, rec.Body.String())
			}
			msg := errorMessage(t, rec)
			if msg == "" || strings.Contains(msg, "closed") || strings.Contains(msg, "sql:") {
				t.Errorf("error message = %q, want a short message without the database's own wording", msg)
			}
		})
	}
}

// An id that is not a number is the caller's mistake: 400, before the database is touched.
func TestHandlersRejectIDsThatAreNotNumbers(t *testing.T) {
	bad := map[string]string{"id": "abc"}
	tests := []handlerCase{
		{"get application", GetJobApplicationHandler, "GET", "", bad},
		{"update application", UpdateJobApplicationHandler, "PATCH", `{"notes":"x"}`, bad},
		{"delete application", DeleteJobApplicationHandler, "DELETE", "", bad},
		{"create event", CreateApplicationEventHandler, "POST", `{"status":"applied"}`, bad},
		{"update event, bad application id", UpdateApplicationEventHandler, "PATCH", `{"notes":"x"}`, map[string]string{"id": "abc", "event_id": "1"}},
		{"update event, bad event id", UpdateApplicationEventHandler, "PATCH", `{"notes":"x"}`, map[string]string{"id": "1", "event_id": "abc"}},
		{"delete event, bad application id", DeleteApplicationEventHandler, "DELETE", "", map[string]string{"id": "abc", "event_id": "1"}},
		{"delete event, bad event id", DeleteApplicationEventHandler, "DELETE", "", map[string]string{"id": "1", "event_id": "abc"}},
	}

	// A closed database would turn any query into a 500, so a 400 proves none was attempted.
	db := closedDB(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := tt.do(db)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d, body: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
			}
			if msg := errorMessage(t, rec); !strings.HasPrefix(msg, "invalid") {
				t.Errorf("error message = %q, want it to start with %q", msg, "invalid")
			}
		})
	}
}
