package handler

import (
	"database/sql"
	"net/http"

	jobtracedb "github.com/ZadeNova/jobtrace/internal/db"
)

func GetFunnelSummaryHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		summary, err := jobtracedb.GetFunnelSummary(r.Context(), db)

		if err != nil {
			logError(r, "get_funnel_summary_handler failed", err)
			writeError(w, http.StatusInternalServerError, "failed to get funnel summary")
			return
		}

		writeJSON(w, http.StatusOK, summary)
	}
}

func GetApplicationFlowHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		edges, err := jobtracedb.GetApplicationFlow(r.Context(), db)
		if err != nil {
			logError(r, "get_application_flow_handler failed", err)
			writeError(w, http.StatusInternalServerError, "failed to get application flow")
			return
		}

		writeJSON(w, http.StatusOK, edges)
	}
}

func GetStatusBreakdownHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		counts, err := jobtracedb.GetStatusBreakdown(r.Context(), db)
		if err != nil {
			logError(r, "get_status_breakdown_handler failed", err)
			writeError(w, http.StatusInternalServerError, "failed to get status breakdown")
			return
		}

		writeJSON(w, http.StatusOK, counts)
	}
}
