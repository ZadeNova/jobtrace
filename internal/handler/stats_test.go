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
