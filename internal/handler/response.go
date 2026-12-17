package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"

	"github.com/ZadeNova/jobtrace/internal/middleware"
)

// logError records a handler failure against the request's ID. The same ID goes out in the
// X-Request-Id header and is shown to the user on a 500, so this is what makes that
// reference findable in the logs.
//
// A request whose client has gone away (closed the tab, navigated on) has a cancelled
// context, and the database call fails with it. Nothing is broken, so that is logged at info
// and not as an error, which would bury the failures that matter.
func logError(r *http.Request, msg string, err error) {
	if errors.Is(r.Context().Err(), context.Canceled) || errors.Is(err, context.Canceled) {
		slog.InfoContext(r.Context(), "request cancelled by the client",
			"request_id", middleware.RequestIDFromContext(r.Context()),
			"handler", msg,
		)
		return
	}
	slog.ErrorContext(r.Context(), msg,
		"request_id", middleware.RequestIDFromContext(r.Context()),
		"error", err,
	)
}

func writeError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

// writeInvalidBody answers a failed request-body decode: 413 if the body hit the
// size limit set by middleware.MaxBodyBytes, otherwise 400.
func writeInvalidBody(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}
	writeError(w, http.StatusBadRequest, "invalid request body")
}

// decodeJSON reads the request body into dst and reports whether it succeeded; if not, it has
// already written the error response. It insists on Content-Type: application/json, which a
// web page on another site cannot send without a CORS preflight that this server refuses. Any
// other type (text/plain, a form post) is a request the browser would send without asking.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
		return false
	}
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		writeInvalidBody(w, err)
		return false
	}
	return true
}
