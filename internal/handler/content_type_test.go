package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDecodeJSONChecksContentType(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		wantOK      bool
	}{
		{"plain JSON", "application/json", true},
		{"with charset", "application/json; charset=utf-8", true},
		{"mixed case", "Application/JSON", true},
		{"missing", "", false},
		{"text/plain, which a browser sends cross-site without asking", "text/plain", false},
		{"form post", "application/x-www-form-urlencoded", false},
		{"multipart form", "multipart/form-data; boundary=x", false},
		{"unparseable", "application/json;;;=", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/", strings.NewReader(`{"a":"b"}`))
			if tt.contentType != "" {
				req.Header.Set("Content-Type", tt.contentType)
			}
			rec := httptest.NewRecorder()

			var dst map[string]string
			ok := decodeJSON(rec, req, &dst)

			if ok != tt.wantOK {
				t.Fatalf("decodeJSON = %v, want %v", ok, tt.wantOK)
			}
			if tt.wantOK && dst["a"] != "b" {
				t.Errorf("decoded %v, want a=b", dst)
			}
			if !tt.wantOK && rec.Code != http.StatusUnsupportedMediaType {
				t.Errorf("status = %d, want %d", rec.Code, http.StatusUnsupportedMediaType)
			}
		})
	}
}

// Every handler that reads a body must refuse a non-JSON one before touching the database.
func TestBodyHandlersRejectNonJSON(t *testing.T) {
	tests := []struct {
		name    string
		method  string
		handler http.HandlerFunc
	}{
		{"create application", "POST", CreateJobApplicationHandler(testDB)},
		{"update application", "PATCH", UpdateJobApplicationHandler(testDB)},
		{"create event", "POST", CreateApplicationEventHandler(testDB)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, "/", strings.NewReader(`{"company":"Acme","role_title":"SRE","status":"applied"}`))
			req.Header.Set("Content-Type", "text/plain")
			req.SetPathValue("id", "1")
			rec := httptest.NewRecorder()
			tt.handler(rec, req)

			if rec.Code != http.StatusUnsupportedMediaType {
				t.Errorf("status = %d, want %d", rec.Code, http.StatusUnsupportedMediaType)
			}
		})
	}
}
