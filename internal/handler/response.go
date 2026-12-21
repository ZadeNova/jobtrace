package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"

	"github.com/ZadeNova/jobtrace/internal/middleware"
)

// statusClientClosedRequest is the code nginx uses for a request whose client hung up before the
// answer was ready. It is not an official status, so net/http has no constant for it. Nobody
// receives it: it exists so that the request metrics and logs do not count these as server errors.
const statusClientClosedRequest = 499

// serverError answers a request that failed for a reason that is not the caller's mistake, and
// records why against the request's ID. The same ID goes out in the X-Request-Id header and is
// shown to the user on a 500, so this is what makes that reference findable in the logs. logMsg
// says where it failed; message is what the client is told, without the cause.
//
// A request whose client has gone away (closed the tab, navigated on) has a cancelled context,
// and the database call fails with it. Nothing is broken, so that is a 499 logged at info, not a
// 500 logged as an error, which would bury the failures that matter.
func serverError(w http.ResponseWriter, r *http.Request, logMsg, message string, err error) {
	if errors.Is(r.Context().Err(), context.Canceled) || errors.Is(err, context.Canceled) {
		slog.InfoContext(r.Context(), "request cancelled by the client",
			"request_id", middleware.RequestIDFromContext(r.Context()),
			"handler", logMsg,
		)
		writeError(w, statusClientClosedRequest, "request cancelled by the client")
		return
	}
	slog.ErrorContext(r.Context(), logMsg,
		"request_id", middleware.RequestIDFromContext(r.Context()),
		"error", err,
	)
	writeError(w, http.StatusInternalServerError, message)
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

// unknownFieldPrefix starts the error encoding/json returns for a key the target struct does not
// have. It is a plain error with no type to match on, so the text is all there is to go on.
const unknownFieldPrefix = "json: unknown field "

// writeInvalidBody answers a failed request-body decode: 413 if the body hit the
// size limit set by middleware.MaxBodyBytes, 400 naming the field if the body has a key the
// request does not take, otherwise a plain 400.
func writeInvalidBody(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}
	if name, ok := strings.CutPrefix(err.Error(), unknownFieldPrefix); ok {
		writeError(w, http.StatusBadRequest, "unknown field "+name)
		return
	}
	writeError(w, http.StatusBadRequest, "invalid request body")
}

// decodeJSON reads the request body into dst and reports whether it succeeded; if not, it has
// already written the error response. It insists on Content-Type: application/json, which a
// web page on another site cannot send without a CORS preflight that this server refuses. Any
// other type (text/plain, a form post) is a request the browser would send without asking.
// It also refuses keys the request does not take, so a typo such as "compnay" is a 400 and not a
// 200 that quietly changed nothing, and refuses anything after the JSON value, so two objects
// pasted together are not read as the first one.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
		return false
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		writeInvalidBody(w, err)
		return false
	}
	// Decode stops after the first value. Only whitespace may follow it: another Decode must find
	// the end of the body. A RawMessage takes any value, and unlike a struct it is not subject to
	// DisallowUnknownFields, which would otherwise report the extra object's keys as unknown.
	var extra json.RawMessage
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			writeError(w, http.StatusBadRequest, "request body must be a single JSON value")
		} else {
			writeInvalidBody(w, err)
		}
		return false
	}
	return true
}
