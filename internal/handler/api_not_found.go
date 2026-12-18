package handler

import (
	"net/http"
	"strings"
)

// methods tried when asking whether a path is a real API route for some other method.
var methods = []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}

// APINotFound sits in front of the router and gives a request to an /api/ path that no route
// serves a JSON 404.
//
// Without it the router answers such a request with 405 Method Not Allowed whenever the method is
// not GET. That is because the frontend is registered as "GET /", which matches every path, so
// the router believes the path exists and only the method is wrong. "POST /api/typo" then says
// "method not allowed" when the truth is "no such endpoint".
//
// A real route used with the wrong method (PATCH on a stats endpoint) still gets the router's 405
// and its Allow header. Paths outside /api/ are the frontend's, where 405 is right: only GET works.
//
// mux.ServeHTTP gets the caller's own request, not a copy. The router records the matched route on
// it, and logging, metrics and tracing read that after the handler returns.
func APINotFound(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") && !servedByAPIRoute(mux, r) {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// servedByAPIRoute reports whether an /api/ route exists for the request's path, with its method
// or with another one.
func servedByAPIRoute(mux *http.ServeMux, r *http.Request) bool {
	if _, pattern := mux.Handler(r); isAPIPattern(pattern) {
		return true
	}
	for _, method := range methods {
		probe := r.Clone(r.Context())
		probe.Method = method
		if _, pattern := mux.Handler(probe); isAPIPattern(pattern) {
			return true
		}
	}
	return false
}

// isAPIPattern is true for a registered route such as "GET /api/things/{id}", and false for the
// frontend's "GET /" and for no match at all (an empty pattern).
func isAPIPattern(pattern string) bool {
	path := pattern
	if _, rest, found := strings.Cut(pattern, " "); found {
		path = rest
	}
	return strings.HasPrefix(path, "/api/")
}
