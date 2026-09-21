package handler

import (
	"net/http"
	"strings"
)

// StaticHandler serves the frontend from dir. Paths under /api/ that reached it matched
// no API route, so they get a JSON 404 instead of the file server's plain-text one. Other
// directory paths are 404 too, so http.FileServer never generates a file listing; only "/"
// is served, as index.html.
// no-cache makes browsers revalidate on every load, so edits show up without a hard
// refresh (there is no build step to fingerprint filenames).
func StaticHandler(dir string) http.Handler {
	files := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		if r.URL.Path != "/" && strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})
}
