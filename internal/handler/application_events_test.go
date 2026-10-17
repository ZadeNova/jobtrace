package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	jobtracedb "github.com/ZadeNova/jobtrace/internal/db"
)

func TestCreateApplicationEventHandler_InvalidStatus(t *testing.T) {
	app, err := jobtracedb.CreateJobApplication(t.Context(), testDB, "Acme", "SRE", nil)
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID)
	})

	handler := CreateApplicationEventHandler(testDB)
	idStr := strconv.FormatInt(app.ID, 10)

	req := httptest.NewRequest("POST", "/job-applications/"+idStr+"/events", strings.NewReader(`{"status":"banana"}`))
	req.SetPathValue("id", idStr)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestCreateApplicationEventHandler_NotFound(t *testing.T) {
	handler := CreateApplicationEventHandler(testDB)

	req := httptest.NewRequest("POST", "/job-applications/-1/events", strings.NewReader(`{"status":"applied"}`))
	req.SetPathValue("id", "-1")
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

/*
Prevents a duplicate round number for a single job application. In case a race condition occurs, where eg 2 requests are sent at almost the same time.
The unique index in postgres prevents this too.
This test case is done to check to see if the hTTP request returned is correct.
*/
func TestCreateApplicationEventHandler_RoundConflict(t *testing.T) {
	app, err := jobtracedb.CreateJobApplication(t.Context(), testDB, "Conflict Co", "Test Role", nil)
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID)
	})

	handler := CreateApplicationEventHandler(testDB)
	idStr := strconv.FormatInt(app.ID, 10)

	// CreateApplicationEvent locks the parent row, so concurrent rounds are handed out one
	// at a time: every request succeeds and the rounds are exactly 1..n with no duplicates.
	const n = 10
	type result struct {
		code  int
		round *int
	}
	results := make(chan result, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest("POST", fmt.Sprintf("/job-applications/%s/events", idStr), strings.NewReader(`{"status":"interviewing"}`))
			req.SetPathValue("id", idStr)
			rec := httptest.NewRecorder()
			handler(rec, req)

			var event jobtracedb.ApplicationEvent
			_ = json.Unmarshal(rec.Body.Bytes(), &event)
			results <- result{code: rec.Code, round: event.RoundNumber}
		}()
	}
	wg.Wait()
	close(results)

	seen := map[int]bool{}
	for res := range results {
		if res.code != http.StatusCreated {
			t.Errorf("status = %d, want %d", res.code, http.StatusCreated)
			continue
		}
		if res.round == nil {
			t.Error("interviewing event has no round number")
			continue
		}
		if seen[*res.round] {
			t.Errorf("round %d handed out twice", *res.round)
		}
		seen[*res.round] = true
	}

	for want := 1; want <= n; want++ {
		if !seen[want] {
			t.Errorf("round %d missing; got rounds %v", want, seen)
		}
	}
}

func TestDeleteApplicationEventHandler_NotLatest(t *testing.T) {
	app, err := jobtracedb.CreateJobApplication(t.Context(), testDB, "Conflict Delete Co", "Test Role", nil)
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID)
	})

	first, err := jobtracedb.CreateApplicationEvent(t.Context(), testDB, app.ID, "interviewing", nil)
	if err != nil {
		t.Fatalf("first CreateApplicationEvent returned error: %v", err)
	}
	if _, err := jobtracedb.CreateApplicationEvent(t.Context(), testDB, app.ID, "interviewing", nil); err != nil {
		t.Fatalf("second CreateApplicationEvent returned error: %v", err)
	}

	handler := DeleteApplicationEventHandler(testDB)
	idStr := strconv.FormatInt(app.ID, 10)
	eventStr := strconv.FormatInt(first.ID, 10)

	req := httptest.NewRequest("DELETE", "/job-applications/"+idStr+"/events/"+eventStr, nil)
	req.SetPathValue("id", idStr)
	req.SetPathValue("event_id", eventStr)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusConflict {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusConflict)
	}
}
