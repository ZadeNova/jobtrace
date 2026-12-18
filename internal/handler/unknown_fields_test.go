package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	jobtracedb "github.com/ZadeNova/jobtrace/internal/db"
)

// A key the request does not take is a typo or a client out of step with the API. It used to be
// ignored, so PATCH {"compnay": "Acme"} answered 200 and changed nothing. Now it is a 400 that
// names the key, and nothing is written.
func TestBodyHandlersRejectUnknownFields(t *testing.T) {
	app := createTestApplication(t, "Unknown Fields Co")
	id := idPath(app.ID)

	tests := []struct {
		name    string
		handler http.HandlerFunc
		method  string
		body    string
		field   string
	}{
		{"create application", CreateJobApplicationHandler(testDB), "POST",
			`{"company":"Typo Co","role_title":"SRE","compnay":"x"}`, "compnay"},
		{"update application", UpdateJobApplicationHandler(testDB), "PATCH",
			`{"company":"Renamed Co","role":"SRE"}`, "role"},
		{"update application with only unknown fields", UpdateJobApplicationHandler(testDB), "PATCH",
			`{"compnay":"Renamed Co"}`, "compnay"},
		{"create event", CreateApplicationEventHandler(testDB), "POST",
			`{"status":"interviewing","round_number":3}`, "round_number"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := jsonRequest(tt.method, "/x", tt.body)
			req.SetPathValue("id", id)
			rec := httptest.NewRecorder()
			tt.handler(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400, body: %s", rec.Code, rec.Body.String())
			}
			if msg := errorMessage(t, rec); !strings.Contains(msg, `"`+tt.field+`"`) {
				t.Errorf("message %q does not name the field %q", msg, tt.field)
			}
		})
	}

	// None of the refused requests may have written anything.
	detail, err := jobtracedb.GetJobApplication(t.Context(), testDB, app.ID)
	if err != nil {
		t.Fatalf("GetJobApplication returned error: %v", err)
	}
	if detail.Company != "Unknown Fields Co" {
		t.Errorf("company = %q, a refused request changed it", detail.Company)
	}
	if len(detail.Events) != 1 {
		t.Errorf("%d events, want 1: a refused request added one", len(detail.Events))
	}
	var typoRows int
	testDB.QueryRow(`SELECT COUNT(*) FROM job_applications WHERE company = 'Typo Co'`).Scan(&typoRows)
	if typoRows != 0 {
		t.Errorf("%d applications named Typo Co, a refused create inserted one", typoRows)
	}
}

// The known fields still work, and a body that is not valid JSON keeps its own message, so the
// unknown-field message is only for that case.
func TestDecodeJSONMessages(t *testing.T) {
	type body struct {
		Name string `json:"name"`
	}
	tests := []struct {
		name    string
		body    string
		wantOK  bool
		wantMsg string
	}{
		{"known field", `{"name":"x"}`, true, ""},
		{"unknown field", `{"name":"x","nmae":"y"}`, false, `unknown field "nmae"`},
		{"not JSON", `{"name":`, false, "invalid request body"},
		{"wrong type", `{"name":5}`, false, "invalid request body"},
		{"two values", `{"name":"x"}{"name":"y"}`, false, "request body must be a single JSON value"},
		{"text after the value", `{"name":"x"} extra`, false, "invalid request body"},
		{"whitespace after the value", "{\"name\":\"x\"}\n \n", true, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			var dst body
			ok := decodeJSON(rec, jsonRequest("POST", "/", tt.body), &dst)
			if ok != tt.wantOK {
				t.Fatalf("decodeJSON = %v, want %v", ok, tt.wantOK)
			}
			if !tt.wantOK {
				if rec.Code != http.StatusBadRequest {
					t.Errorf("status = %d, want 400", rec.Code)
				}
				if msg := errorMessage(t, rec); msg != tt.wantMsg {
					t.Errorf("message = %q, want %q", msg, tt.wantMsg)
				}
			}
		})
	}
}
