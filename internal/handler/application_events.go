package handler

import (
	"database/sql"
	"errors"
	"net/http"

	jobtracedb "github.com/ZadeNova/jobtrace/internal/db"
	"github.com/lib/pq"
)

var validStatuses = map[string]bool{
	"applied":      true,
	"assessment":   true,
	"interviewing": true,
	"offer":        true,
	"accepted":     true,
	"rejected":     true,
	"withdrawn":    true,
	"ghosted":      true,
}

type createApplicationEventRequest struct {
	Status string  `json:"status"`
	Notes  *string `json:"notes"`
	// OccurredAt is the date, YYYY-MM-DD, that the update is recorded under; today if absent.
	OccurredAt *string `json:"occurred_at"`
}

func CreateApplicationEventHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {

		jobApplicationID, ok := pathID(w, r, "id")
		if !ok {
			return
		}

		var req createApplicationEventRequest
		if !decodeJSON(w, r, &req) {
			return
		}

		if !validStatuses[req.Status] {
			writeError(w, http.StatusBadRequest, "invalid status")
			return
		}

		if msg := firstTextProblem(textField{"notes", req.Notes, maxNotesChars}); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}

		occurredOn, msg := parseDateField("occurred_at", req.OccurredAt)
		if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}

		event, err := jobtracedb.CreateApplicationEvent(r.Context(), db, jobApplicationID, req.Status, req.Notes, occurredOn)

		if err != nil {
			if writeDateProblem(w, "occurred_at", err) {
				return
			}

			var orderErr *jobtracedb.StatusOrderError
			if errors.As(err, &orderErr) {
				writeError(w, http.StatusConflict, orderErr.Error())
				return
			}

			// Check existence first so a bad jobApplicationID surfaces as sql.ErrNoRows,

			if errors.Is(err, sql.ErrNoRows) {
				writeError(w, http.StatusNotFound, "job application not found")
				return
			}

			// 23505 is Postgres's unique-violation code: application_events_unique_round
			// rejecting a duplicate round from a race, not an unexpected failure.

			var pqErr *pq.Error
			if errors.As(err, &pqErr) && pqErr.Code == "23505" {
				writeError(w, http.StatusConflict, "round already recorded, please retry")
				return
			}

			serverError(w, r, "create_application_event_handler failed", "failed to create application event", err)
			return
		}

		writeJSON(w, http.StatusCreated, event)

	}
}

// The status is not here: it cannot be changed, and decodeJSON refuses a key it does not know.
type updateApplicationEventRequest struct {
	Notes      *string `json:"notes"`
	OccurredAt *string `json:"occurred_at"`
}

func UpdateApplicationEventHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		jobApplicationID, ok := pathID(w, r, "id")
		if !ok {
			return
		}

		eventID, ok := pathID(w, r, "event_id")
		if !ok {
			return
		}

		var req updateApplicationEventRequest
		if !decodeJSON(w, r, &req) {
			return
		}

		if msg := firstTextProblem(textField{"notes", req.Notes, maxNotesChars}); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}

		occurredOn, msg := parseDateField("occurred_at", req.OccurredAt)
		if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}

		event, err := jobtracedb.UpdateApplicationEvent(r.Context(), db, jobApplicationID, eventID, req.Notes, occurredOn)
		if err != nil {
			if writeDateProblem(w, "occurred_at", err) {
				return
			}

			if errors.Is(err, sql.ErrNoRows) {
				writeError(w, http.StatusNotFound, "application event not found")
				return
			}

			if errors.Is(err, jobtracedb.ErrFirstEventNotEditable) {
				writeError(w, http.StatusConflict, err.Error())
				return
			}

			serverError(w, r, "update_application_event_handler failed", "failed to update application event", err)
			return
		}

		writeJSON(w, http.StatusOK, event)
	}
}

func DeleteApplicationEventHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		jobApplicationID, ok := pathID(w, r, "id")
		if !ok {
			return
		}

		eventID, ok := pathID(w, r, "event_id")
		if !ok {
			return
		}

		err := jobtracedb.DeleteApplicationEvent(r.Context(), db, jobApplicationID, eventID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				writeError(w, http.StatusNotFound, "application event not found")
				return
			}

			if errors.Is(err, jobtracedb.ErrEventNotDeletable) {
				writeError(w, http.StatusConflict, err.Error())
				return
			}

			serverError(w, r, "delete_application_event_handler failed", "failed to delete application event", err)
			return
		}

		w.WriteHeader(http.StatusNoContent)
	}
}
