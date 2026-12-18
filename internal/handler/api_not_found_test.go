package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A router shaped like the real one: API routes with a method each, and the frontend as a GET
// catch-all behind them.
func newTestRouter() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/things", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, http.StatusOK, []int{}) })
	mux.HandleFunc("GET /api/things/{id}", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, http.StatusOK, 1) })
	mux.HandleFunc("PATCH /api/things/{id}", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, http.StatusOK, 1) })
	mux.Handle("GET /", StaticHandler(".."))
	return APINotFound(mux)
}

func TestAPINotFound(t *testing.T) {
	tests := []struct {
		name        string
		method      string
		path        string
		wantStatus  int
		wantJSON404 bool
		wantAllow   string
	}{
		{"real route", "GET", "/api/things/7", http.StatusOK, false, ""},
		{"unknown API path, GET", "GET", "/api/typo", http.StatusNotFound, true, ""},
		{"unknown API path, POST", "POST", "/api/typo", http.StatusNotFound, true, ""},
		{"unknown nested API path, DELETE", "DELETE", "/api/things/7/nothing", http.StatusNotFound, true, ""},
		{"unknown API path under a real prefix, PATCH", "PATCH", "/api/thing", http.StatusNotFound, true, ""},
		{"real route, wrong method", "POST", "/api/things/7", http.StatusMethodNotAllowed, false, "GET, HEAD, PATCH"},
		{"real route without id, wrong method", "DELETE", "/api/things", http.StatusMethodNotAllowed, false, "GET, HEAD"},
		{"frontend path, wrong method", "POST", "/index.html", http.StatusMethodNotAllowed, false, "GET, HEAD"},
	}
	router := newTestRouter()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, strings.NewReader("")))

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d, body: %q", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if tt.wantJSON404 {
				var body map[string]string
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["error"] != "not found" {
					t.Errorf("body = %q, want the JSON error {\"error\":\"not found\"}", rec.Body.String())
				}
				if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
					t.Errorf("Content-Type = %q, want application/json", ct)
				}
			}
			if tt.wantAllow != "" {
				if got := rec.Header().Get("Allow"); got != tt.wantAllow {
					t.Errorf("Allow = %q, want %q", got, tt.wantAllow)
				}
			}
		})
	}
}

// The router records the matched route on the request it is given. Logging, metrics and tracing read
// it after the handler returns, so the wrapper must hand the mux the caller's request, not a copy.
func TestAPINotFound_KeepsTheMatchedRouteOnTheRequest(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/things/7", nil)
	newTestRouter().ServeHTTP(httptest.NewRecorder(), req)

	if req.Pattern != "GET /api/things/{id}" {
		t.Errorf("Pattern = %q, want %q", req.Pattern, "GET /api/things/{id}")
	}
}
