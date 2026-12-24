package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"

	jobtracedb "github.com/ZadeNova/jobtrace/internal/db"
)

func TestCreateApplicationEventHandler_InvalidStatus(t *testing.T) {
	app, err := jobtracedb.CreateJobApplication(t.Context(), testDB, "Acme", "SRE", nil, nil)
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID)
	})

	handler := CreateApplicationEventHandler(testDB)
	idStr := strconv.FormatInt(app.ID, 10)

	req := jsonRequest("POST", "/job-applications/"+idStr+"/events", `{"status":"banana"}`)
	req.SetPathValue("id", idStr)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestCreateApplicationEventHandler_NotFound(t *testing.T) {
	handler := CreateApplicationEventHandler(testDB)

	req := jsonRequest("POST", "/job-applications/-1/events", `{"status":"applied"}`)
	req.SetPathValue("id", "-1")
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

// Interview rounds added at the same moment must not be given the same number. The row lock in
// CreateApplicationEvent makes them take turns, with the unique index behind it.
func TestCreateApplicationEventHandler_RoundConflict(t *testing.T) {
	app, err := jobtracedb.CreateJobApplication(t.Context(), testDB, "Conflict Co", "Test Role", nil, nil)
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID)
	})

	handler := CreateApplicationEventHandler(testDB)
	idStr := strconv.FormatInt(app.ID, 10)

	// Every request succeeds, and the rounds are exactly 1..n.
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
			req := jsonRequest("POST", fmt.Sprintf("/job-applications/%s/events", idStr), `{"status":"interviewing"}`)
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
	app, err := jobtracedb.CreateJobApplication(t.Context(), testDB, "Conflict Delete Co", "Test Role", nil, nil)
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID)
	})

	first, err := jobtracedb.CreateApplicationEvent(t.Context(), testDB, app.ID, "interviewing", nil, nil)
	if err != nil {
		t.Fatalf("first CreateApplicationEvent returned error: %v", err)
	}
	if _, err := jobtracedb.CreateApplicationEvent(t.Context(), testDB, app.ID, "interviewing", nil, nil); err != nil {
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
