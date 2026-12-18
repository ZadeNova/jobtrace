package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	jobtracedb "github.com/ZadeNova/jobtrace/internal/db"
)

func idPath(id int64) string { return strconv.FormatInt(id, 10) }

func TestGetJobApplicationHandler(t *testing.T) {
	app := createTestApplication(t, "GetCo")

	req := httptest.NewRequest("GET", "/job-applications/"+idPath(app.ID), nil)
	req.SetPathValue("id", idPath(app.ID))
	rec := httptest.NewRecorder()
	GetJobApplicationHandler(testDB)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var detail jobtracedb.JobApplicationDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if detail.Company != "GetCo" {
		t.Errorf("Company = %q, want %q", detail.Company, "GetCo")
	}
	// A new application starts with one "applied" event.
	if len(detail.Events) != 1 || detail.Events[0].Status != "applied" {
		t.Errorf("Events = %+v, want exactly one applied event", detail.Events)
	}
	if detail.CurrentStatus == nil || *detail.CurrentStatus != "applied" {
		t.Errorf("CurrentStatus = %v, want applied", detail.CurrentStatus)
	}
}

func TestGetJobApplicationHandler_NotFound(t *testing.T) {
	req := httptest.NewRequest("GET", "/job-applications/-1", nil)
	req.SetPathValue("id", "-1")
	rec := httptest.NewRecorder()
	GetJobApplicationHandler(testDB)(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestUpdateJobApplicationHandler(t *testing.T) {
	app := createTestApplication(t, "UpdateCo")

	req := jsonRequest("PATCH", "/job-applications/"+idPath(app.ID), `{"notes":"Phone screen booked"}`)
	req.SetPathValue("id", idPath(app.ID))
	rec := httptest.NewRecorder()
	UpdateJobApplicationHandler(testDB)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var updated jobtracedb.JobApplication
	if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if updated.Notes == nil || *updated.Notes != "Phone screen booked" {
		t.Errorf("Notes = %v, want %q", updated.Notes, "Phone screen booked")
	}
	// Fields left out of a PATCH stay as they were.
	if updated.Company != "UpdateCo" || updated.RoleTitle != "Test Role" {
		t.Errorf("Company, RoleTitle = %q, %q, want them unchanged", updated.Company, updated.RoleTitle)
	}
}

func TestUpdateJobApplicationHandler_Rejects(t *testing.T) {
	app := createTestApplication(t, "RejectCo")

	tests := []struct {
		name string
		id   string
		body string
		want int
	}{
		{"blank company", idPath(app.ID), `{"company":"   "}`, http.StatusBadRequest},
		{"empty role title", idPath(app.ID), `{"role_title":""}`, http.StatusBadRequest},
		{"malformed body", idPath(app.ID), `{`, http.StatusBadRequest},
		{"unknown application", "-1", `{"notes":"x"}`, http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := jsonRequest("PATCH", "/job-applications/"+tt.id, tt.body)
			req.SetPathValue("id", tt.id)
			rec := httptest.NewRecorder()
			UpdateJobApplicationHandler(testDB)(rec, req)

			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d, body: %s", rec.Code, tt.want, rec.Body.String())
			}
		})
	}

	// None of the rejected requests may have changed the row.
	detail, err := jobtracedb.GetJobApplication(t.Context(), testDB, app.ID)
	if err != nil {
		t.Fatalf("GetJobApplication returned error: %v", err)
	}
	if detail.Company != "RejectCo" || detail.RoleTitle != "Test Role" {
		t.Errorf("Company, RoleTitle = %q, %q, want them unchanged", detail.Company, detail.RoleTitle)
	}
}

func TestDeleteJobApplicationHandler(t *testing.T) {
	app := createTestApplication(t, "DeleteCo")

	req := httptest.NewRequest("DELETE", "/job-applications/"+idPath(app.ID), nil)
	req.SetPathValue("id", idPath(app.ID))
	rec := httptest.NewRecorder()
	DeleteJobApplicationHandler(testDB)(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d, body: %s", rec.Code, http.StatusNoContent, rec.Body.String())
	}
	if rec.Body.Len() != 0 {
		t.Errorf("body = %q, want empty", rec.Body.String())
	}
	if _, err := jobtracedb.GetJobApplication(t.Context(), testDB, app.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("after delete, GetJobApplication err = %v, want sql.ErrNoRows", err)
	}
}

func TestDeleteJobApplicationHandler_NotFound(t *testing.T) {
	req := httptest.NewRequest("DELETE", "/job-applications/-1", nil)
	req.SetPathValue("id", "-1")
	rec := httptest.NewRecorder()
	DeleteJobApplicationHandler(testDB)(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}
