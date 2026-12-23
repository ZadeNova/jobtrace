package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	jobtracedb "github.com/ZadeNova/jobtrace/internal/db"
)

func getApplicationBody(t *testing.T, appID int64) string {
	t.Helper()
	req := httptest.NewRequest("GET", "/job-applications/"+idPath(appID), nil)
	req.SetPathValue("id", idPath(appID))
	rec := httptest.NewRecorder()
	GetJobApplicationHandler(testDB)(rec, req)
	return rec.Body.String()
}

// A status that cannot follow the latest one is a 409 that says why, and the page is told what can
// follow: a list that is empty, not null, once the application has ended.
func TestStatusOrderOverHTTP(t *testing.T) {
	app, err := jobtracedb.CreateJobApplication(t.Context(), testDB, "Order Handler Co", "Role", nil, nil)
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() { testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID) })

	want := `"next_statuses":["assessment","interviewing","offer","rejected","ghosted","withdrawn"]`
	if body := getApplicationBody(t, app.ID); !strings.Contains(body, want) {
		t.Errorf("body = %s, want it to contain %s", body, want)
	}

	rec := postEventOn(t, app.ID, `{"status":"accepted"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "accepted cannot follow applied") {
		t.Errorf("accepted before an offer: %d %s, want 409 naming both statuses", rec.Code, rec.Body)
	}

	for _, status := range []string{"assessment", "offer", "accepted"} {
		if rec := postEventOn(t, app.ID, `{"status":"`+status+`"}`); rec.Code != http.StatusCreated {
			t.Fatalf("adding %s: %d %s", status, rec.Code, rec.Body)
		}
	}
	if body := getApplicationBody(t, app.ID); !strings.Contains(body, `"next_statuses":[]`) {
		t.Errorf("body = %s, want an empty next_statuses list", body)
	}
}

func TestUpdateApplicationEventHandler(t *testing.T) {
	app, err := jobtracedb.CreateJobApplication(t.Context(), testDB, "Edit Handler Co", "Role", nil, nil)
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() { testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID) })
	if rec := postEventOn(t, app.ID, `{"status":"interviewing"}`); rec.Code != http.StatusCreated {
		t.Fatalf("adding an interview: %d %s", rec.Code, rec.Body)
	}
	detail, err := jobtracedb.GetJobApplication(t.Context(), testDB, app.ID)
	if err != nil {
		t.Fatalf("GetJobApplication returned error: %v", err)
	}
	applied, interview := detail.Events[0].ID, detail.Events[1].ID

	patch := func(eventID int64, body string) *httptest.ResponseRecorder {
		req := jsonRequest("PATCH", "/job-applications/"+idPath(app.ID)+"/events/"+idPath(eventID), body)
		req.SetPathValue("id", idPath(app.ID))
		req.SetPathValue("event_id", idPath(eventID))
		rec := httptest.NewRecorder()
		UpdateApplicationEventHandler(testDB)(rec, req)
		return rec
	}

	for _, tt := range []struct {
		name    string
		eventID int64
		body    string
		code    int
		want    string
	}{
		{"notes", interview, `{"notes":"two engineers"}`, http.StatusOK, `"notes":"two engineers"`},
		{"status is not editable", interview, `{"status":"offer"}`, http.StatusBadRequest, "status"},
		{"not a date", interview, `{"occurred_at":"soon"}`, http.StatusBadRequest, "occurred_at must be a date"},
		{"before applying", interview, `{"occurred_at":"2000-01-02"}`, http.StatusConflict, "cannot be before the previous update"},
		{"the applied event", applied, `{"notes":"x"}`, http.StatusConflict, "editing the application"},
		{"no such event", 1 << 40, `{"notes":"x"}`, http.StatusNotFound, "application event not found"},
	} {
		rec := patch(tt.eventID, tt.body)
		if rec.Code != tt.code || !strings.Contains(rec.Body.String(), tt.want) {
			t.Errorf("%s: %d %s, want %d containing %q", tt.name, rec.Code, rec.Body, tt.code, tt.want)
		}
	}
}
