package handler

import (
	"net/http"
	"strings"
)

// StaticHandler serves the frontend from dir. Directory paths are 404, so http.FileServer
// never generates a file listing; only "/" is served, as index.html.
// no-cache makes browsers revalidate on every load, so edits show up without a hard
// refresh (there is no build step to fingerprint filenames).
func StaticHandler(dir string) http.Handler {
	files := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})
}
