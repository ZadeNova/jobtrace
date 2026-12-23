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
