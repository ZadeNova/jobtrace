package handler

import (
	"errors"
	"net/http"
	"time"

	jobtracedb "github.com/ZadeNova/jobtrace/internal/db"
)

// earliestDate is the earliest date accepted for an application or an event. It only keeps
// obvious typos (year 0001, 0202) out; no real application is older.
var earliestDate = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// parseDateField reads an optional YYYY-MM-DD date from a request. A missing field gives nil and
// no message; otherwise it returns either the date or a message for the caller.
func parseDateField(name string, value *string) (*time.Time, string) {
	if value == nil {
		return nil, ""
	}
	date, err := time.Parse("2006-01-02", *value)
	if err != nil {
		return nil, name + " must be a date like 2026-12-01"
	}
	if date.Before(earliestDate) {
		return nil, name + " must be on or after 2000-01-01"
	}
	return &date, ""
}

// writeDateProblem answers the errors the db package returns for a date that does not fit: 400 for
// a date in the future, 409 for one that would put the application's history out of order (the
// same request could be fine after the history changes). It reports whether err was one of them.
func writeDateProblem(w http.ResponseWriter, field string, err error) bool {
	if errors.Is(err, jobtracedb.ErrDateInFuture) {
		writeError(w, http.StatusBadRequest, field+" cannot be in the future")
		return true
	}
	var order *jobtracedb.DateOrderError
	if errors.As(err, &order) {
		limit := order.Limit.Format("2006-01-02")
		switch {
		case order.Field == "applied_at":
			writeError(w, http.StatusConflict, "applied_at cannot be after the first update, which is dated "+limit)
		case order.Following:
			writeError(w, http.StatusConflict, order.Field+" cannot be after the next update, which is dated "+limit)
		default:
			writeError(w, http.StatusConflict, order.Field+" cannot be before the previous update, which is dated "+limit)
		}
		return true
	}
	return false
}
