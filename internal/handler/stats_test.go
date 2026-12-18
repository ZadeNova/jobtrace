package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	jobtracedb "github.com/ZadeNova/jobtrace/internal/db"
)

func TestGetStatusBreakdownHandler(t *testing.T) {
	handler := GetStatusBreakdownHandler(testDB)

	req := httptest.NewRequest("GET", "/stats/status-breakdown", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}

	var counts []jobtracedb.StatusCount
	if err := json.NewDecoder(rec.Body).Decode(&counts); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
}

func TestGetFunnelSummaryHandler(t *testing.T) {
	createTestApplication(t, "FunnelCo")

	req := httptest.NewRequest("GET", "/stats/summary", nil)
	rec := httptest.NewRecorder()
	GetFunnelSummaryHandler(testDB)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}

	// The Overview and Stats pages read these keys by name.
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	for _, key := range []string{"total_applications", "interviewed", "interview_rate", "offered", "offer_rate_of_total", "offer_rate_of_interviews"} {
		if _, ok := raw[key]; !ok {
			t.Errorf("response has no %q key: %s", key, rec.Body.String())
		}
	}
	if total, _ := raw["total_applications"].(float64); total < 1 {
		t.Errorf("total_applications = %v, want at least 1", raw["total_applications"])
	}
}

func TestGetApplicationFlowHandler(t *testing.T) {
	createTestApplication(t, "FlowCo")

	req := httptest.NewRequest("GET", "/stats/flow", nil)
	rec := httptest.NewRecorder()
	GetApplicationFlowHandler(testDB)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var edges []jobtracedb.FlowEdge
	if err := json.Unmarshal(rec.Body.Bytes(), &edges); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	// A new application has only its "applied" event, so it is waiting for an update.
	found := false
	for _, e := range edges {
		if e.From == "applied" && e.To == jobtracedb.FlowNoUpdateYet && e.Count >= 1 {
			found = true
		}
	}
	if !found {
		t.Errorf("edges = %+v, want applied -> %s with a count of at least 1", edges, jobtracedb.FlowNoUpdateYet)
	}
}
