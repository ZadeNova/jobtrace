package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Use pointers when it is optional
type JobApplication struct {
	ID        int64     `json:"id"`
	Company   string    `json:"company"`
	RoleTitle string    `json:"role_title"`
	AppliedAt time.Time `json:"applied_at"`
	Notes     *string   `json:"notes"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type JobApplicationSummary struct {
	ID              int64      `json:"id"`
	Company         string     `json:"company"`
	RoleTitle       string     `json:"role_title"`
	AppliedAt       time.Time  `json:"applied_at"`
	Notes           *string    `json:"notes"`
	CurrentStatus   *string    `json:"current_status"`
	CurrentRound    *int       `json:"current_round"`
	StatusUpdatedAt *time.Time `json:"status_updated_at"`
}

type JobApplicationDetail struct {
	JobApplicationSummary
	Events []ApplicationEvent `json:"events"`
	// NextStatuses is what may be added after the current status; empty once it has ended.
	NextStatuses []string `json:"next_statuses"`
}

type JobApplicationFilter struct {
	Status        *string
	Company       *string
	RoleTitle     *string
	AppliedAfter  *time.Time
	AppliedBefore *time.Time
}

// beginSnapshot starts a read-only transaction that sees one consistent snapshot of the
// database. Postgres normally gives every statement its own snapshot (READ COMMITTED), so two
// reads that make up one answer could straddle a write, for example a total that no longer
// matches the rows listed. At REPEATABLE READ every statement in the transaction sees the data
// as it was when the first one ran. A read-only transaction cannot fail with a serialization
// error, so callers need no retry.
func beginSnapshot(ctx context.Context, db *sql.DB) (*sql.Tx, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("beginning read transaction: %w", err)
	}
	return tx, nil
}

// CreateJobApplication adds an application and its first event, "applied". appliedOn is the date
// both are recorded under (nil means today, Singapore time); it cannot be in the future.
func CreateJobApplication(ctx context.Context, db *sql.DB, company, roleTitle string, notes *string, appliedOn *time.Time) (JobApplication, error) {

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return JobApplication{}, fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback()

	today, err := todaySGT(ctx, tx)
	if err != nil {
		return JobApplication{}, err
	}
	date := today
	if appliedOn != nil {
		date = *appliedOn
	}
	if date.After(today) {
		return JobApplication{}, ErrDateInFuture
	}

	var app JobApplication

	err = tx.QueryRowContext(ctx,
		`INSERT INTO job_applications (company, role_title, applied_at, notes)
		VALUES ($1, $2, $3, $4)
		RETURNING id, company, role_title, applied_at, notes, created_at, updated_at`, company, roleTitle, date, notes,
	).Scan(&app.ID, &app.Company, &app.RoleTitle, &app.AppliedAt, &app.Notes, &app.CreatedAt, &app.UpdatedAt)

	if err != nil {
		return JobApplication{}, fmt.Errorf("inserting job application: %w", err)
	}

	_, err = tx.ExecContext(ctx,
		`INSERT INTO application_events (job_application_id, status, occurred_at) VALUES ($1, 'applied', $2)`, app.ID, date,
	)

	if err != nil {
		return JobApplication{}, fmt.Errorf("inserting initial application event: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return JobApplication{}, fmt.Errorf("committing transaction: %w", err)
	}

	return app, nil

}

// likeEscaper puts a backslash in front of the three characters LIKE treats specially.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// containsPattern turns text typed into a search box into a LIKE pattern that finds it anywhere
// in a column. The text is data, not a pattern, so % and _ (and the backslash that escapes them)
// have to match only themselves; the query says so with ESCAPE.
func containsPattern(text string) string {
	return "%" + likeEscaper.Replace(text) + "%"
}

func ListJobApplications(ctx context.Context, db *sql.DB, filter JobApplicationFilter, page, pageSize int) ([]JobApplicationSummary, int, error) {

	where := " WHERE 1=1"

	var args []any

	if filter.Status != nil {
		args = append(args, *filter.Status)
		where += fmt.Sprintf(" AND current_status = $%d", len(args))
	}

	if filter.Company != nil {
		args = append(args, containsPattern(*filter.Company))
		where += fmt.Sprintf(` AND company ILIKE $%d ESCAPE '\'`, len(args))
	}

	if filter.RoleTitle != nil {
		args = append(args, containsPattern(*filter.RoleTitle))
		where += fmt.Sprintf(` AND role_title ILIKE $%d ESCAPE '\'`, len(args))
	}

	if filter.AppliedAfter != nil {
		args = append(args, *filter.AppliedAfter)
		where += fmt.Sprintf(" AND applied_at >= $%d", len(args))
	}

	if filter.AppliedBefore != nil {
		args = append(args, *filter.AppliedBefore)
		where += fmt.Sprintf(" AND applied_at <= $%d", len(args))
	}

	// The count and the page must come from the same snapshot, or the total can disagree with
	// the rows when something is written between the two queries.
	tx, err := beginSnapshot(ctx, db)
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()

	var total int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM job_application_summary`+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting job applications: %w", err)
	}

	// id DESC breaks ties between equal applied_at values so pages never repeat or skip rows.
	args = append(args, pageSize, (page-1)*pageSize)
	query := `SELECT id, company, role_title, applied_at, notes, current_status, current_round, status_updated_at
		FROM job_application_summary` + where +
		fmt.Sprintf(" ORDER BY applied_at DESC, id DESC LIMIT $%d OFFSET $%d", len(args)-1, len(args))

	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("querying job applications: %w", err)
	}
	defer rows.Close()

	apps := []JobApplicationSummary{}
	for rows.Next() {
		var app JobApplicationSummary
		if err := rows.Scan(&app.ID, &app.Company, &app.RoleTitle, &app.AppliedAt, &app.Notes, &app.CurrentStatus, &app.CurrentRound, &app.StatusUpdatedAt); err != nil {
			return nil, 0, fmt.Errorf("scanning job application: %w", err)
		}
		apps = append(apps, app)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating job applications: %w", err)
	}
	rows.Close()

	if err := tx.Commit(); err != nil {
		return nil, 0, fmt.Errorf("committing read transaction: %w", err)
	}

	return apps, total, nil
}

func GetJobApplication(ctx context.Context, db *sql.DB, id int64) (JobApplicationDetail, error) {
	var detail JobApplicationDetail

	// The header (current status) and the timeline must describe the same moment.
	tx, err := beginSnapshot(ctx, db)
	if err != nil {
		return JobApplicationDetail{}, err
	}
	defer tx.Rollback()

	err = tx.QueryRowContext(ctx,
		`SELECT id, company, role_title, applied_at, notes, current_status, current_round, status_updated_at
		 FROM job_application_summary WHERE id = $1`, id,
	).Scan(&detail.ID, &detail.Company, &detail.RoleTitle, &detail.AppliedAt, &detail.Notes, &detail.CurrentStatus, &detail.CurrentRound, &detail.StatusUpdatedAt)
	if err != nil {
		return JobApplicationDetail{}, fmt.Errorf("querying job application: %w", err)
	}

	rows, err := tx.QueryContext(ctx,
		`SELECT id, job_application_id, status, round_number, occurred_at, notes
		 FROM application_events WHERE job_application_id = $1 ORDER BY occurred_at, id`, id,
	)
	if err != nil {
		return JobApplicationDetail{}, fmt.Errorf("querying application events: %w", err)
	}
	defer rows.Close()

	events := []ApplicationEvent{}
	for rows.Next() {
		var e ApplicationEvent
		if err := rows.Scan(&e.ID, &e.JobApplicationID, &e.Status, &e.RoundNumber, &e.OccurredAt, &e.Notes); err != nil {
			return JobApplicationDetail{}, fmt.Errorf("scanning application event: %w", err)
		}
		events = append(events, e)
	}
	if err := rows.Err(); err != nil {
		return JobApplicationDetail{}, fmt.Errorf("iterating application events: %w", err)
	}
	rows.Close()

	if err := tx.Commit(); err != nil {
		return JobApplicationDetail{}, fmt.Errorf("committing read transaction: %w", err)
	}

	detail.Events = events
	current := ""
	if detail.CurrentStatus != nil {
		current = *detail.CurrentStatus
	}
	detail.NextStatuses = NextStatuses(current)
	return detail, nil
}

// UpdateJobApplication changes the fields that are not nil. appliedOn moves the application's date
// together with its first event ("applied"), so the two never disagree. It cannot be in the future
// or after the application's next update, which would put the first event after it.
func UpdateJobApplication(ctx context.Context, db *sql.DB, id int64, company, roleTitle, notes *string, appliedOn *time.Time) (JobApplication, error) {

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return JobApplication{}, fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback()

	// Locking the row keeps events from being added while the dates are checked. It is also the
	// existence check: a missing application gives sql.ErrNoRows.
	var lockedID int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM job_applications WHERE id = $1 FOR UPDATE`, id).Scan(&lockedID)
	if err != nil {
		return JobApplication{}, fmt.Errorf("locking job application: %w", err)
	}

	if appliedOn != nil {
		today, err := todaySGT(ctx, tx)
		if err != nil {
			return JobApplication{}, err
		}
		if appliedOn.After(today) {
			return JobApplication{}, ErrDateInFuture
		}

		// The second event in order, if there is one, is the earliest the first one may not pass.
		var second time.Time
		err = tx.QueryRowContext(ctx,
			`SELECT occurred_at FROM application_events
			 WHERE job_application_id = $1 ORDER BY occurred_at, id OFFSET 1 LIMIT 1`, id,
		).Scan(&second)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return JobApplication{}, fmt.Errorf("finding the second event date: %w", err)
		}
		if err == nil && appliedOn.After(second) {
			return JobApplication{}, &DateOrderError{Field: "applied_at", Limit: second}
		}

		_, err = tx.ExecContext(ctx,
			`UPDATE application_events SET occurred_at = $2
			 WHERE id = (SELECT id FROM application_events WHERE job_application_id = $1 ORDER BY occurred_at, id LIMIT 1)`,
			id, *appliedOn,
		)
		if err != nil {
			return JobApplication{}, fmt.Errorf("moving the first event: %w", err)
		}
	}

	var app JobApplication

	err = tx.QueryRowContext(ctx,
		`UPDATE job_applications
		SET company = COALESCE($1, company),
		role_title = COALESCE($2, role_title),
		notes = COALESCE($3, notes),
		applied_at = COALESCE($4::date, applied_at)
		WHERE id = $5
		RETURNING id, company, role_title, applied_at, notes, created_at, updated_at`, company, roleTitle, notes, appliedOn, id,
	).Scan(&app.ID, &app.Company, &app.RoleTitle, &app.AppliedAt, &app.Notes, &app.CreatedAt, &app.UpdatedAt)

	if err != nil {
		return JobApplication{}, fmt.Errorf("updating job application: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return JobApplication{}, fmt.Errorf("committing transaction: %w", err)
	}

	return app, nil

}

func DeleteJobApplication(ctx context.Context, db *sql.DB, id int64) error {
	result, err := db.ExecContext(ctx, `DELETE FROM job_applications WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("deleting job application: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return sql.ErrNoRows
	}

	return nil

}
