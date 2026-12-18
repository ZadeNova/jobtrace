package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	jobtracedb "github.com/ZadeNova/jobtrace/internal/db"
)

// postApplication sends a create request and, if it was created, deletes the row when the test ends.
func postApplication(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	CreateJobApplicationHandler(testDB)(rec, jsonRequest("POST", "/job-applications", body))
	if rec.Code == http.StatusCreated {
		var app jobtracedb.JobApplication
		if err := json.Unmarshal(rec.Body.Bytes(), &app); err == nil {
			t.Cleanup(func() { testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID) })
		}
	}
	return rec
}

func jsonBody(company, role, notes string) string {
	b, _ := json.Marshal(map[string]string{"company": company, "role_title": role, "notes": notes})
	return string(b)
}

// What Postgres cannot store (a NUL character, bytes that are not UTF-8) must be a 400 that names
// the field, not a 500 from the database. Over-long text is refused too, at limits that fit any real
// company, role or note. Limits count characters, so accented text and emoji are not cut short.
func TestCreateJobApplicationHandler_TextLimits(t *testing.T) {
	long := func(n int) string { return strings.Repeat("a", n) }

	tests := []struct {
		name string
		body string
		want int
	}{
		{"NUL in company", `{"company":"A\u0000B","role_title":"SRE"}`, http.StatusBadRequest},
		{"NUL in role title", `{"company":"Acme","role_title":"S\u0000RE"}`, http.StatusBadRequest},
		{"NUL in notes", `{"company":"Acme","role_title":"SRE","notes":"x\u0000y"}`, http.StatusBadRequest},
		{"company at the limit", jsonBody(long(200), "SRE", ""), http.StatusCreated},
		{"company over the limit", jsonBody(long(201), "SRE", ""), http.StatusBadRequest},
		{"role title at the limit", jsonBody("Acme", long(200), ""), http.StatusCreated},
		{"role title over the limit", jsonBody("Acme", long(201), ""), http.StatusBadRequest},
		{"notes at the limit", jsonBody("Acme", "SRE", long(10000)), http.StatusCreated},
		{"notes over the limit", jsonBody("Acme", "SRE", long(10001)), http.StatusBadRequest},
		{"limit counts characters, not bytes", jsonBody(strings.Repeat("é", 200), "SRE", ""), http.StatusCreated},
		{"emoji count as one each", jsonBody(strings.Repeat("😀", 200), "SRE", ""), http.StatusCreated},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := postApplication(t, tt.body)
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d, body: %.200s", rec.Code, tt.want, rec.Body.String())
			}
			if tt.want == http.StatusBadRequest && errorMessage(t, rec) == "" {
				t.Error("the 400 has no message saying what is wrong")
			}
		})
	}
}

func TestCreateJobApplicationHandler_TextErrorNamesTheField(t *testing.T) {
	rec := postApplication(t, `{"company":"Acme","role_title":"S\u0000RE"}`)

	if msg := errorMessage(t, rec); !strings.Contains(msg, "role_title") {
		t.Errorf("error message = %q, want it to name role_title", msg)
	}
}

func TestUpdateJobApplicationHandler_TextLimits(t *testing.T) {
	app := createTestApplication(t, "LimitCo")

	tests := []struct {
		name string
		body string
	}{
		{"NUL in company", `{"company":"A\u0000B"}`},
		{"NUL in role title", `{"role_title":"S\u0000RE"}`},
		{"NUL in notes", `{"notes":"x\u0000y"}`},
		{"company over the limit", `{"company":"` + strings.Repeat("a", 201) + `"}`},
		{"role title over the limit", `{"role_title":"` + strings.Repeat("a", 201) + `"}`},
		{"notes over the limit", `{"notes":"` + strings.Repeat("a", 10001) + `"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := jsonRequest("PATCH", "/job-applications/"+idPath(app.ID), tt.body)
			req.SetPathValue("id", idPath(app.ID))
			rec := httptest.NewRecorder()
			UpdateJobApplicationHandler(testDB)(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want %d, body: %.200s", rec.Code, http.StatusBadRequest, rec.Body.String())
			}
		})
	}

	// The limits are inclusive, and a refused request changes nothing.
	req := jsonRequest("PATCH", "/job-applications/"+idPath(app.ID), `{"notes":"`+strings.Repeat("a", 10000)+`"}`)
	req.SetPathValue("id", idPath(app.ID))
	rec := httptest.NewRecorder()
	UpdateJobApplicationHandler(testDB)(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("notes at the limit: status = %d, want %d", rec.Code, http.StatusOK)
	}
	detail, err := jobtracedb.GetJobApplication(t.Context(), testDB, app.ID)
	if err != nil {
		t.Fatalf("GetJobApplication returned error: %v", err)
	}
	if detail.Company != "LimitCo" {
		t.Errorf("Company = %q, want it unchanged", detail.Company)
	}
}

func TestCreateApplicationEventHandler_NotesLimits(t *testing.T) {
	app := createTestApplication(t, "EventLimitCo")

	tests := []struct {
		name string
		body string
		want int
	}{
		{"NUL in notes", `{"status":"rejected","notes":"x\u0000y"}`, http.StatusBadRequest},
		{"notes over the limit", `{"status":"rejected","notes":"` + strings.Repeat("a", 10001) + `"}`, http.StatusBadRequest},
		{"notes at the limit", `{"status":"rejected","notes":"` + strings.Repeat("a", 10000) + `"}`, http.StatusCreated},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := jsonRequest("POST", "/job-applications/"+idPath(app.ID)+"/events", tt.body)
			req.SetPathValue("id", idPath(app.ID))
			rec := httptest.NewRecorder()
			CreateApplicationEventHandler(testDB)(rec, req)

			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d, body: %.200s", rec.Code, tt.want, rec.Body.String())
			}
		})
	}
}

// Search text goes into a query too: NUL and bytes that are not UTF-8 are a 400, not a 500.
func TestListJobApplicationsHandler_SearchTextLimits(t *testing.T) {
	for _, query := range []string{
		"company=%00",
		"company=a%00b",
		"role_title=%00",
		"company=%ff",
		"role_title=%c3%28",
		"company=" + strings.Repeat("a", 201),
		"role_title=" + strings.Repeat("a", 201),
	} {
		t.Run(query[:min(len(query), 30)], func(t *testing.T) {
			rec := httptest.NewRecorder()
			ListJobApplicationsHandler(testDB)(rec, httptest.NewRequest("GET", "/job-applications?"+query, nil))

			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want %d, body: %.200s", rec.Code, http.StatusBadRequest, rec.Body.String())
			}
		})
	}
}

// A page number so large that page*page_size overflows used to reach Postgres as a negative OFFSET.
func TestListJobApplicationsHandler_PageNumberLimit(t *testing.T) {
	tests := []struct {
		name  string
		query string
		want  int
	}{
		{"largest int64", "page=9223372036854775807", http.StatusBadRequest},
		{"overflows when multiplied", "page=92233720368547758&page_size=100", http.StatusBadRequest},
		{"one past the limit", "page=1000001", http.StatusBadRequest},
		{"at the limit", "page=1000000", http.StatusOK},
		{"ordinary page", "page=3", http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			ListJobApplicationsHandler(testDB)(rec, httptest.NewRequest("GET", "/job-applications?"+tt.query, nil))

			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d, body: %.200s", rec.Code, tt.want, rec.Body.String())
			}
		})
	}
}
