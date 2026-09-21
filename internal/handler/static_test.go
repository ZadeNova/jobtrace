package handler

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newStaticHandler(t *testing.T) http.Handler {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>home</h1>"), 0o644); err != nil {
		t.Fatalf("writing index.html: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app.js"), []byte("// js"), 0o644); err != nil {
		t.Fatalf("writing app.js: %v", err)
	}
	return StaticHandler(dir)
}

func TestStaticHandler_ServesIndexWithNoCache(t *testing.T) {
	rec := httptest.NewRecorder()
	newStaticHandler(t).ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if !strings.Contains(rec.Body.String(), "home") {
		t.Errorf("body = %q, want index.html contents", rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("Cache-Control = %q, want %q", got, "no-cache")
	}
}

func TestStaticHandler_ServesOtherFiles(t *testing.T) {
	rec := httptest.NewRecorder()
	newStaticHandler(t).ServeHTTP(rec, httptest.NewRequest("GET", "/app.js", nil))

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusOK)
	}
}

func TestStaticHandler_UnknownFileIs404(t *testing.T) {
	rec := httptest.NewRecorder()
	newStaticHandler(t).ServeHTTP(rec, httptest.NewRequest("GET", "/missing.css", nil))

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestStaticHandler_UnknownAPIPathIsJSON404(t *testing.T) {
	rec := httptest.NewRecorder()
	newStaticHandler(t).ServeHTTP(rec, httptest.NewRequest("GET", "/api/nope", nil))

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	if !strings.Contains(rec.Body.String(), `"error"`) {
		t.Errorf("body = %q, want a JSON error object", rec.Body.String())
	}
}
