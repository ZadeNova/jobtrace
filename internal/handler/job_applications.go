package handler

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"

	jobtracedb "github.com/ZadeNova/jobtrace/internal/db"
)

// Structs
type createJobApplicationRequest struct {
	Company   string  `json:"company"`
	RoleTitle string  `json:"role_title"`
	Notes     *string `json:"notes"`
	AppliedAt *string `json:"applied_at"` // YYYY-MM-DD; today if absent
}

type updateJobApplicationRequest struct {
	Company   *string `json:"company"`
	RoleTitle *string `json:"role_title"`
	Notes     *string `json:"notes"`
	AppliedAt *string `json:"applied_at"` // YYYY-MM-DD; unchanged if absent
}

func CreateJobApplicationHandler(db *sql.DB) http.HandlerFunc {

	return func(w http.ResponseWriter, r *http.Request) {

		var req createJobApplicationRequest
		if !decodeJSON(w, r, &req) {
			return
		}

		trimField(&req.Company)
		trimField(&req.RoleTitle)
		if req.Company == "" || req.RoleTitle == "" {
			writeError(w, http.StatusBadRequest, "company and role_title are required")
			return
		}

		if msg := firstTextProblem(
			textField{"company", &req.Company, maxNameChars},
			textField{"role_title", &req.RoleTitle, maxNameChars},
			textField{"notes", req.Notes, maxNotesChars},
		); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}

		appliedOn, msg := parseDateField("applied_at", req.AppliedAt)
		if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}

		app, err := jobtracedb.CreateJobApplication(r.Context(), db, req.Company, req.RoleTitle, req.Notes, appliedOn)

		if err != nil {
			if writeDateProblem(w, "applied_at", err) {
				return
			}
			writeError(w, http.StatusInternalServerError, "creation of job application failed")
			logError(r, "create_job_application_handler failed", err)
			return

		}

		writeJSON(w, http.StatusCreated, app)

	}

}

const (
	defaultPageSize = 20
	maxPageSize     = 100
)

type listJobApplicationsResponse struct {
	Items    []jobtracedb.JobApplicationSummary `json:"items"`
	Total    int                                `json:"total"`
	Page     int                                `json:"page"`
	PageSize int                                `json:"page_size"`
}

// parsePositiveInt returns def when s is empty, and an error unless s is an integer from 1 to max.
// Without a maximum, page * page_size could overflow and reach Postgres as a negative OFFSET.
func parsePositiveInt(s string, def, max int) (int, error) {
	if s == "" {
		return def, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > max {
		return 0, fmt.Errorf("not an integer from 1 to %d: %q", max, s)
	}
	return n, nil
}

func ListJobApplicationsHandler(db *sql.DB) http.HandlerFunc {

	return func(w http.ResponseWriter, r *http.Request) {

		var filter jobtracedb.JobApplicationFilter

		if status := r.URL.Query().Get("status"); status != "" {
			if !validStatuses[status] {
				writeError(w, http.StatusBadRequest, "invalid status")
				return
			}
			filter.Status = &status
		}

		if company := r.URL.Query().Get("company"); company != "" {
			if msg := firstTextProblem(textField{"company", &company, maxNameChars}); msg != "" {
				writeError(w, http.StatusBadRequest, msg)
				return
			}
			filter.Company = &company
		}

		if roleTitle := r.URL.Query().Get("role_title"); roleTitle != "" {
			if msg := firstTextProblem(textField{"role_title", &roleTitle, maxNameChars}); msg != "" {
				writeError(w, http.StatusBadRequest, msg)
				return
			}
			filter.RoleTitle = &roleTitle
		}

		if appliedAfterStr := r.URL.Query().Get("applied_after"); appliedAfterStr != "" {
			t, err := time.Parse("2006-01-02", appliedAfterStr)
			if err != nil {
				writeError(w, http.StatusBadRequest, "invalid applied_after date, expected YYYY-MM-DD")
				return
			}
			filter.AppliedAfter = &t
		}

		if appliedBeforeStr := r.URL.Query().Get("applied_before"); appliedBeforeStr != "" {

			// In Golang, we use a reference date (must be 2006-01-02 to get YYYY-MM-DD ) to get the format that we want. Interesting....
			t, err := time.Parse("2006-01-02", appliedBeforeStr)
			if err != nil {
				writeError(w, http.StatusBadRequest, "invalid applied_before date, expected YYYY-MM-DD")
				return
			}
			filter.AppliedBefore = &t
		}

		page, err := parsePositiveInt(r.URL.Query().Get("page"), 1, maxPage)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid page, expected an integer from 1 to %d", maxPage))
			return
		}

		// A page_size above the maximum is not an error: it is capped just below.
		pageSize, err := parsePositiveInt(r.URL.Query().Get("page_size"), defaultPageSize, math.MaxInt)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid page_size, expected a positive integer")
			return
		}
		pageSize = min(pageSize, maxPageSize)

		apps, total, err := jobtracedb.ListJobApplications(r.Context(), db, filter, page, pageSize)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to list job applications")
			logError(r, "list_job_applications_handler failed", err)
			return
		}

		writeJSON(w, http.StatusOK, listJobApplicationsResponse{
			Items:    apps,
			Total:    total,
			Page:     page,
			PageSize: pageSize,
		})

	}

}

func GetJobApplicationHandler(db *sql.DB) http.HandlerFunc {

	return func(w http.ResponseWriter, r *http.Request) {

		idStr := r.PathValue("id")
		id, err := strconv.ParseInt(idStr, 10, 64)

		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid id")
			return
		}

		detail, err := jobtracedb.GetJobApplication(r.Context(), db, id)

		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				writeError(w, http.StatusNotFound, "job application not found")
				return
			}

			logError(r, "get_job_application_handler failed", err)
			writeError(w, http.StatusInternalServerError, "failed to get job application")
			return
		}

		writeJSON(w, http.StatusOK, detail)

	}

}

func UpdateJobApplicationHandler(db *sql.DB) http.HandlerFunc {

	return func(w http.ResponseWriter, r *http.Request) {
		idStr := r.PathValue("id")
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid id")
			return
		}

		var req updateJobApplicationRequest
		if !decodeJSON(w, r, &req) {
			return
		}

		// Check the fields. Company and Roletitle literally cannot be empty
		trimField(req.Company)
		trimField(req.RoleTitle)
		if req.Company != nil && *req.Company == "" {
			writeError(w, http.StatusBadRequest, "company cannot be empty")
			return
		}
		if req.RoleTitle != nil && *req.RoleTitle == "" {
			writeError(w, http.StatusBadRequest, "role_title cannot be empty")
			return
		}
		if msg := firstTextProblem(
			textField{"company", req.Company, maxNameChars},
			textField{"role_title", req.RoleTitle, maxNameChars},
			textField{"notes", req.Notes, maxNotesChars},
		); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}

		appliedOn, msg := parseDateField("applied_at", req.AppliedAt)
		if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}

		// Call the Database function to update the JobApplication!
		app, err := jobtracedb.UpdateJobApplication(r.Context(), db, id, req.Company, req.RoleTitle, req.Notes, appliedOn)
		if err != nil {
			if writeDateProblem(w, "applied_at", err) {
				return
			}
			if errors.Is(err, sql.ErrNoRows) {
				writeError(w, http.StatusNotFound, "job application not found")
				return
			}
			logError(r, "update_job_application_handler failed", err)
			writeError(w, http.StatusInternalServerError, "failed to update job application")
			return
		}

		writeJSON(w, http.StatusOK, app)
	}

}

func DeleteJobApplicationHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {

		idStr := r.PathValue("id")
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid id")
			return
		}

		err = jobtracedb.DeleteJobApplication(r.Context(), db, id)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				writeError(w, http.StatusNotFound, "job application not found")
				return
			}
			logError(r, "delete_job_application_handler failed", err)
			writeError(w, http.StatusInternalServerError, "failed to delete job application")
			return
		}

		w.WriteHeader(http.StatusNoContent)
	}
}
