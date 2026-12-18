package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	jobtracedb "github.com/ZadeNova/jobtrace/internal/db"
)

func decodeApplication(t *testing.T, rec *httptest.ResponseRecorder) jobtracedb.JobApplication {
	t.Helper()
	var app jobtracedb.JobApplication
	if err := json.Unmarshal(rec.Body.Bytes(), &app); err != nil {
		t.Fatalf("response is not an application: %q", rec.Body.String())
	}
	return app
}

// Names are stored trimmed, whatever sends them, so "Acme " and "Acme" are the same company and
// a stray space never has to be typed to find a row again. Notes are prose and stay as typed.
func TestCreateJobApplicationHandler_TrimsNames(t *testing.T) {
	rec := postApplication(t, `{"company":"  Trim Co \t","role_title":"\n SRE ","notes":"  keep me  \n"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201, body: %s", rec.Code, rec.Body.String())
	}
	app := decodeApplication(t, rec)
	if app.Company != "Trim Co" || app.RoleTitle != "SRE" {
		t.Errorf("stored company %q and role %q, want %q and %q", app.Company, app.RoleTitle, "Trim Co", "SRE")
	}
	if app.Notes == nil || *app.Notes != "  keep me  \n" {
		t.Errorf("notes = %v, want them exactly as typed", app.Notes)
	}

	// What the database holds, not only what the response says.
	var company string
	if err := testDB.QueryRow(`SELECT company FROM job_applications WHERE id = $1`, app.ID).Scan(&company); err != nil || company != "Trim Co" {
		t.Errorf("row company = %q (err %v), want %q", company, err, "Trim Co")
	}
}

func TestCreateJobApplicationHandler_TrimEdges(t *testing.T) {
	tests := []struct {
		name        string
		body        string
		want        int
		wantCompany string
	}{
		{"company of only spaces", `{"company":"   ","role_title":"SRE"}`, http.StatusBadRequest, ""},
		{"role of only tabs and newlines", `{"company":"Acme","role_title":"\t\n"}`, http.StatusBadRequest, ""},
		{"non-breaking spaces are trimmed too", `{"company":"\u00a0Nbsp Co\u00a0","role_title":"SRE"}`, http.StatusCreated, "Nbsp Co"},
		// The limit applies to what is stored, so padding does not count against it.
		{"200 characters plus padding", jsonBody("  "+strings.Repeat("a", 200)+"  ", "SRE", ""), http.StatusCreated, strings.Repeat("a", 200)},
		{"201 characters plus padding", jsonBody("  "+strings.Repeat("a", 201)+"  ", "SRE", ""), http.StatusBadRequest, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := postApplication(t, tt.body)
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d, body: %.200s", rec.Code, tt.want, rec.Body.String())
			}
			if tt.want == http.StatusCreated {
				if got := decodeApplication(t, rec).Company; got != tt.wantCompany {
					t.Errorf("company = %q, want %q", got, tt.wantCompany)
				}
			}
		})
	}
}

func TestUpdateJobApplicationHandler_TrimsNames(t *testing.T) {
	app := createTestApplication(t, "Before Co")
	patch := func(body string) *httptest.ResponseRecorder {
		req := jsonRequest("PATCH", "/job-applications/"+idPath(app.ID), body)
		req.SetPathValue("id", idPath(app.ID))
		rec := httptest.NewRecorder()
		UpdateJobApplicationHandler(testDB)(rec, req)
		return rec
	}

	rec := patch(`{"company":"  After Co  ","role_title":"\tNew Role\n","notes":" spaced "}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body: %s", rec.Code, rec.Body.String())
	}
	got := decodeApplication(t, rec)
	if got.Company != "After Co" || got.RoleTitle != "New Role" {
		t.Errorf("company %q and role %q, want %q and %q", got.Company, got.RoleTitle, "After Co", "New Role")
	}
	if got.Notes == nil || *got.Notes != " spaced " {
		t.Errorf("notes = %v, want them exactly as typed", got.Notes)
	}

	// Whitespace-only is still "empty", and refused without changing the row.
	for _, body := range []string{`{"company":"   "}`, `{"role_title":" \t "}`} {
		if rec := patch(body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", body, rec.Code)
		}
	}
	detail, err := jobtracedb.GetJobApplication(t.Context(), testDB, app.ID)
	if err != nil {
		t.Fatalf("GetJobApplication returned error: %v", err)
	}
	if detail.Company != "After Co" || detail.RoleTitle != "New Role" {
		t.Errorf("a refused request changed the row to %q / %q", detail.Company, detail.RoleTitle)
	}
}

// Anything after the JSON value is refused, so two objects pasted together are not quietly read
// as the first one. Whitespace after it is fine.
func TestCreateJobApplicationHandler_RefusesDataAfterTheObject(t *testing.T) {
	tests := []struct {
		name string
		body string
		want int
	}{
		{"two objects", `{"company":"Two Objects Co","role_title":"SRE"}{"company":"Other","role_title":"SRE"}`, http.StatusBadRequest},
		{"text after the object", `{"company":"Garbage Co","role_title":"SRE"} extra`, http.StatusBadRequest},
		{"newline after the object", "{\"company\":\"Newline Co\",\"role_title\":\"SRE\"}\n\n", http.StatusCreated},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := postApplication(t, tt.body)
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d, body: %.200s", rec.Code, tt.want, rec.Body.String())
			}
			if tt.want == http.StatusBadRequest && errorMessage(t, rec) == "" {
				t.Error("the 400 has no message")
			}
		})
	}
	var rows int
	testDB.QueryRow(`SELECT COUNT(*) FROM job_applications WHERE company IN ('Two Objects Co', 'Garbage Co')`).Scan(&rows)
	if rows != 0 {
		t.Errorf("%d rows from refused requests were inserted", rows)
	}
}
