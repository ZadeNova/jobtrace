package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	jobtracedb "github.com/ZadeNova/jobtrace/internal/db"
)

// A bad filter value is the caller's mistake: 400, before the database is touched (a closed
// database would turn any query into a 500).
func TestListJobApplicationsHandler_RejectsBadFilters(t *testing.T) {
	db := closedDB(t)

	for _, query := range []string{
		"status=banana",
		"applied_after=2025-13-01",
		"applied_after=yesterday",
		"applied_before=10/03/2025",
		"applied_before=2025-02-30",
	} {
		t.Run(query, func(t *testing.T) {
			rec := httptest.NewRecorder()
			ListJobApplicationsHandler(db)(rec, httptest.NewRequest("GET", "/job-applications?"+query, nil))

			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want %d, body: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
			}
		})
	}
}

// Each query parameter has to reach the filter it names; a typo in a parameter name would
// otherwise ignore the filter without any error.
func TestListJobApplicationsHandler_PassesFiltersThrough(t *testing.T) {
	rejected := createTestApplication(t, "ParamCo Rejected")
	createTestApplication(t, "ParamCo Waiting")
	if _, err := jobtracedb.CreateApplicationEvent(t.Context(), testDB, rejected.ID, "rejected", nil, nil); err != nil {
		t.Fatalf("CreateApplicationEvent returned error: %v", err)
	}

	tests := []struct {
		name  string
		query string
		want  int
	}{
		{"company only", "company=ParamCo", 2},
		{"status", "company=ParamCo&status=rejected", 1},
		{"role_title", "company=ParamCo&role_title=test+role", 2},
		{"role_title with no match", "company=ParamCo&role_title=nothing", 0},
		{"applied_after in the past", "company=ParamCo&applied_after=2000-01-01", 2},
		{"applied_after in the future", "company=ParamCo&applied_after=2999-01-01", 0},
		{"applied_before in the past", "company=ParamCo&applied_before=2000-01-01", 0},
		{"applied_before in the future", "company=ParamCo&applied_before=2999-01-01", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			ListJobApplicationsHandler(testDB)(rec, httptest.NewRequest("GET", "/job-applications?"+tt.query, nil))

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d, body: %s", rec.Code, http.StatusOK, rec.Body.String())
			}
			var resp listJobApplicationsResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("decoding response: %v", err)
			}
			if resp.Total != tt.want || len(resp.Items) != tt.want {
				t.Errorf("total = %d, items = %d, want %d", resp.Total, len(resp.Items), tt.want)
			}
		})
	}
}
