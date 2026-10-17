package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	jobtracedb "github.com/ZadeNova/jobtrace/internal/db"
	"github.com/ZadeNova/jobtrace/internal/middleware"
)

func TestCreateJobApplicationHandler(t *testing.T) {
	handler := CreateJobApplicationHandler(testDB)

	req := httptest.NewRequest("POST", "/job-applications", strings.NewReader(`{"company":"Acme","role_title":"SRE"}`))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d, body: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	var app jobtracedb.JobApplication
	if err := json.Unmarshal(rec.Body.Bytes(), &app); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID)
	})

	if app.Company != "Acme" {
		t.Errorf("Company = %q, want %q", app.Company, "Acme")
	}
}

func TestCreateJobApplicationHandler_MissingCompany(t *testing.T) {
	handler := CreateJobApplicationHandler(testDB)

	req := httptest.NewRequest("POST", "/job-applications", strings.NewReader(`{"role_title":"SRE"}`))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestListJobApplicationsHandler_Envelope(t *testing.T) {
	app, err := jobtracedb.CreateJobApplication(t.Context(), testDB, "EnvelopeCo", "SRE", nil)
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID)
	})

	handler := ListJobApplicationsHandler(testDB)
	req := httptest.NewRequest("GET", "/job-applications?company=EnvelopeCo&page_size=500", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}

	var resp listJobApplicationsResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if resp.Total != 1 || len(resp.Items) != 1 {
		t.Errorf("total = %d, items = %d, want 1 and 1", resp.Total, len(resp.Items))
	}
	if resp.Page != 1 {
		t.Errorf("page = %d, want 1", resp.Page)
	}
	if resp.PageSize != maxPageSize {
		t.Errorf("page_size = %d, want %d (capped)", resp.PageSize, maxPageSize)
	}
}

func TestListJobApplicationsHandler_InvalidPagination(t *testing.T) {
	handler := ListJobApplicationsHandler(testDB)

	for _, query := range []string{"page=0", "page=abc", "page_size=-1", "page_size=x"} {
		req := httptest.NewRequest("GET", "/job-applications?"+query, nil)
		rec := httptest.NewRecorder()
		handler(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want %d", query, rec.Code, http.StatusBadRequest)
		}
	}
}

func TestCreateJobApplicationHandler_BodyTooLarge(t *testing.T) {
	handler := middleware.MaxBodyBytes(32)(CreateJobApplicationHandler(testDB))

	body := `{"company":"Acme","role_title":"SRE","notes":"` + strings.Repeat("x", 100) + `"}`
	req := httptest.NewRequest("POST", "/api/job-applications", strings.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusRequestEntityTooLarge)
	}
}

func TestCreateJobApplicationHandler_MalformedBody(t *testing.T) {
	handler := CreateJobApplicationHandler(testDB)

	req := httptest.NewRequest("POST", "/api/job-applications", strings.NewReader(`{not json`))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}
