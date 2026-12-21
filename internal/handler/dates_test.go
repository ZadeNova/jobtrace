package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	jobtracedb "github.com/ZadeNova/jobtrace/internal/db"
)

func postEventOn(t *testing.T, appID int64, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := jsonRequest("POST", "/job-applications/"+idPath(appID)+"/events", body)
	req.SetPathValue("id", idPath(appID))
	rec := httptest.NewRecorder()
	CreateApplicationEventHandler(testDB)(rec, req)
	return rec
}

func patchApplication(t *testing.T, appID int64, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := jsonRequest("PATCH", "/job-applications/"+idPath(appID), body)
	req.SetPathValue("id", idPath(appID))
	rec := httptest.NewRecorder()
	UpdateJobApplicationHandler(testDB)(rec, req)
	return rec
}

func wantDay(t *testing.T, what, got, want string) {
	t.Helper()
	if !strings.HasPrefix(got, want) {
		t.Errorf("%s = %q, want the day %s", what, got, want)
	}
}

// The date is optional, and a date that is not written as YYYY-MM-DD, is before 2000 or is in the
// future is a 400 that names the field. An application can be recorded as sent on a past day.
func TestCreateJobApplicationHandler_AppliedDate(t *testing.T) {
	tests := []struct {
		name string
		body string
		want int
	}{
		{"a past date", `{"company":"Dated Co","role_title":"SRE","applied_at":"2025-03-10"}`, http.StatusCreated},
		{"no date", `{"company":"Undated Co","role_title":"SRE"}`, http.StatusCreated},
		{"null is the same as no date", `{"company":"Null Date Co","role_title":"SRE","applied_at":null}`, http.StatusCreated},
		{"day first", `{"company":"Bad Date Co","role_title":"SRE","applied_at":"10/03/2025"}`, http.StatusBadRequest},
		{"no zero padding", `{"company":"Bad Date Co","role_title":"SRE","applied_at":"2025-3-1"}`, http.StatusBadRequest},
		{"empty string", `{"company":"Bad Date Co","role_title":"SRE","applied_at":""}`, http.StatusBadRequest},
		{"a timestamp, not a date", `{"company":"Bad Date Co","role_title":"SRE","applied_at":"2025-03-10T09:00:00Z"}`, http.StatusBadRequest},
		{"before 2000", `{"company":"Old Co","role_title":"SRE","applied_at":"1999-12-31"}`, http.StatusBadRequest},
		{"in the future", `{"company":"Future Co","role_title":"SRE","applied_at":"2999-01-01"}`, http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := postApplication(t, tt.body)
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d, body: %.200s", rec.Code, tt.want, rec.Body.String())
			}
			if tt.want == http.StatusBadRequest {
				if msg := errorMessage(t, rec); !strings.Contains(msg, "applied_at") {
					t.Errorf("message %q does not name applied_at", msg)
				}
			}
		})
	}

	// A number where a string belongs is stopped by the decoder, like any wrong type, so the
	// message is the generic one.
	if rec := postApplication(t, `{"company":"Bad Date Co","role_title":"SRE","applied_at":20250310}`); rec.Code != http.StatusBadRequest {
		t.Errorf("a number: status = %d, want 400", rec.Code)
	}

	rec := postApplication(t, `{"company":"Checked Date Co","role_title":"SRE","applied_at":"2025-03-10"}`)
	app := decodeApplication(t, rec)
	wantDay(t, "applied_at", app.AppliedAt.Format("2006-01-02"), "2025-03-10")
	detail, err := jobtracedb.GetJobApplication(t.Context(), testDB, app.ID)
	if err != nil || len(detail.Events) != 1 {
		t.Fatalf("GetJobApplication: %v, %d events", err, len(detail.Events))
	}
	wantDay(t, "first event", detail.Events[0].OccurredAt.Format("2006-01-02"), "2025-03-10")
}

func TestCreateApplicationEventHandler_Dates(t *testing.T) {
	app, err := jobtracedb.CreateJobApplication(t.Context(), testDB, "Event Dates Co", "SRE", nil, mustDate(t, "2025-01-05"))
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() { testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID) })

	rec := postEventOn(t, app.ID, `{"status":"interviewing","occurred_at":"2025-01-12"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("a dated event: status = %d, body: %s", rec.Code, rec.Body.String())
	}
	var event jobtracedb.ApplicationEvent
	json.Unmarshal(rec.Body.Bytes(), &event)
	wantDay(t, "occurred_at", event.OccurredAt.Format("2006-01-02"), "2025-01-12")

	// Interview 2 cannot come before interview 1: a 409 that says which date is in the way.
	rec = postEventOn(t, app.ID, `{"status":"interviewing","occurred_at":"2025-01-09"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("an event before the previous one: status = %d, want 409, body: %s", rec.Code, rec.Body.String())
	}
	if msg := errorMessage(t, rec); !strings.Contains(msg, "occurred_at") || !strings.Contains(msg, "2025-01-12") {
		t.Errorf("message %q should name occurred_at and the date 2025-01-12", msg)
	}

	// The same day is fine.
	if rec := postEventOn(t, app.ID, `{"status":"interviewing","occurred_at":"2025-01-12"}`); rec.Code != http.StatusCreated {
		t.Errorf("the same day: status = %d, body: %s", rec.Code, rec.Body.String())
	}
	// No date means today.
	if rec := postEventOn(t, app.ID, `{"status":"offer"}`); rec.Code != http.StatusCreated {
		t.Errorf("no date: status = %d, body: %s", rec.Code, rec.Body.String())
	}

	for _, body := range []string{
		`{"status":"rejected","occurred_at":"12 Jan 2025"}`,
		`{"status":"rejected","occurred_at":""}`,
		`{"status":"rejected","occurred_at":"1999-01-01"}`,
		`{"status":"rejected","occurred_at":"2999-01-01"}`,
	} {
		rec := postEventOn(t, app.ID, body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", body, rec.Code)
			continue
		}
		if msg := errorMessage(t, rec); !strings.Contains(msg, "occurred_at") {
			t.Errorf("%s: message %q does not name occurred_at", body, msg)
		}
	}
}

func TestUpdateJobApplicationHandler_AppliedDate(t *testing.T) {
	app, err := jobtracedb.CreateJobApplication(t.Context(), testDB, "Move Date Co", "SRE", nil, mustDate(t, "2025-01-09"))
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() { testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID) })
	if rec := postEventOn(t, app.ID, `{"status":"interviewing","occurred_at":"2025-01-12"}`); rec.Code != http.StatusCreated {
		t.Fatalf("adding the event: status = %d, body: %s", rec.Code, rec.Body.String())
	}

	rec := patchApplication(t, app.ID, `{"applied_at":"2025-01-05"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("an earlier date: status = %d, body: %s", rec.Code, rec.Body.String())
	}
	wantDay(t, "applied_at", decodeApplication(t, rec).AppliedAt.Format("2006-01-02"), "2025-01-05")

	// After the next update: a 409 naming the date that is in the way.
	rec = patchApplication(t, app.ID, `{"applied_at":"2025-01-20"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("a date after the first update: status = %d, want 409, body: %s", rec.Code, rec.Body.String())
	}
	if msg := errorMessage(t, rec); !strings.Contains(msg, "applied_at") || !strings.Contains(msg, "2025-01-12") {
		t.Errorf("message %q should name applied_at and the date 2025-01-12", msg)
	}

	for body, want := range map[string]int{
		`{"applied_at":"January 5"}`:  http.StatusBadRequest,
		`{"applied_at":"2999-01-01"}`: http.StatusBadRequest,
		`{"applied_at":"1999-12-31"}`: http.StatusBadRequest,
	} {
		if rec := patchApplication(t, app.ID, body); rec.Code != want {
			t.Errorf("%s: status = %d, want %d", body, rec.Code, want)
		}
	}

	// A date for an application that does not exist is a 404, not a date error.
	if rec := patchApplication(t, -1, `{"applied_at":"2025-01-05"}`); rec.Code != http.StatusNotFound {
		t.Errorf("missing application: status = %d, want 404", rec.Code)
	}
}

func mustDate(t *testing.T, s string) *time.Time {
	t.Helper()
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		t.Fatalf("parsing %q: %v", s, err)
	}
	return &d
}
