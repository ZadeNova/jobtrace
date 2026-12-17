package middleware

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
)

// writeTracker remembers whether the handler has started its response. Once the status line or
// any body bytes are on the wire, a 500 can no longer replace the response.
type writeTracker struct {
	http.ResponseWriter
	wrote bool
}

func (t *writeTracker) WriteHeader(status int) {
	t.wrote = true
	t.ResponseWriter.WriteHeader(status)
}

func (t *writeTracker) Write(b []byte) (int, error) {
	t.wrote = true
	return t.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the real writer (for Flush and the like).
func (t *writeTracker) Unwrap() http.ResponseWriter { return t.ResponseWriter }

// Recover turns a panic in a handler into a logged error and a 500 response. It sits inside
// Logging, so the 500 is counted in the request metrics like any other failure. Without it,
// net/http recovers the panic itself, prints the stack to stderr as plain text, and drops the
// connection: the client gets no response, and Logging never runs, so the request is neither
// logged as a failure nor counted.
//
// If the handler had already started its response, there is no 500 to send: writing one would
// append an error object to a half-sent body under a 200 status. The panic is logged and counted
// here and then re-raised as http.ErrAbortHandler, so the connection is cut and the client sees a
// failed response, not a complete-looking one.
func Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tw := &writeTracker{ResponseWriter: w}
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			// net/http uses this panic value to abort a response on purpose, and expects it
			// to reach the server.
			if v == http.ErrAbortHandler {
				panic(v)
			}

			slog.ErrorContext(r.Context(), "panic in handler",
				"request_id", RequestIDFromContext(r.Context()),
				"method", r.Method,
				"path", r.URL.Path,
				"panic", fmt.Sprint(v),
				"stack", string(debug.Stack()),
				"response_already_started", tw.wrote,
			)

			if tw.wrote {
				// The abort skips Logging, which would have counted the request, so count it here.
				httpRequestsTotal.WithLabelValues(r.Pattern, strconv.Itoa(http.StatusInternalServerError)).Inc()
				panic(http.ErrAbortHandler)
			}

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(`{"error":"internal server error"}` + "\n"))
		}()
		next.ServeHTTP(tw, r)
	})
}
