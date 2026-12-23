package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

type ApplicationEvent struct {
	ID               int64     `json:"id"`
	JobApplicationID int64     `json:"job_application_id"`
	Status           string    `json:"status"`
	RoundNumber      *int      `json:"round_number"`
	OccurredAt       time.Time `json:"occurred_at"`
	Notes            *string   `json:"notes"`
}

// CreateApplicationEvent adds an event to an application. occurredOn is the calendar date it is
// recorded under (nil means today, Singapore time). It may be any date up to today, but not
// earlier than the application's latest event, so the order events were logged in is always the
// order of their dates: the current status, the round numbers and the flow chart all rely on it.
// Events on the same date are ordered by id. status must be one that may follow the latest event's
// (see NextStatuses), or a *StatusOrderError is returned.
func CreateApplicationEvent(ctx context.Context, db *sql.DB, jobApplicationID int64, status string, notes *string, occurredOn *time.Time) (ApplicationEvent, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return ApplicationEvent{}, fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback()

	// Locking the parent row serialises concurrent inserts for this application, so the
	// round number read below cannot go stale between the SELECT and the INSERT. It also
	// doubles as the existence check: a missing application gives sql.ErrNoRows.
	var lockedID int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM job_applications WHERE id = $1 FOR UPDATE`, jobApplicationID).Scan(&lockedID)
	if err != nil {
		return ApplicationEvent{}, fmt.Errorf("checking job application exists: %w", err)
	}

	today, err := todaySGT(ctx, tx)
	if err != nil {
		return ApplicationEvent{}, err
	}
	date := today
	if occurredOn != nil {
		date = *occurredOn
	}
	if date.After(today) {
		return ApplicationEvent{}, ErrDateInFuture
	}

	// The parent row is locked, so no other event can be added between this read and the insert.
	var latestStatus string
	var latest time.Time
	err = tx.QueryRowContext(ctx,
		`SELECT status, occurred_at FROM application_events
		 WHERE job_application_id = $1 ORDER BY occurred_at DESC, id DESC LIMIT 1`, jobApplicationID,
	).Scan(&latestStatus, &latest)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// The API never leaves an application without an event, so there is nothing to follow.
	case err != nil:
		return ApplicationEvent{}, fmt.Errorf("finding the latest event: %w", err)
	default:
		if err := checkStatusOrder(latestStatus, status); err != nil {
			return ApplicationEvent{}, err
		}
		if date.Before(latest) {
			return ApplicationEvent{}, &DateOrderError{Field: "occurred_at", Limit: latest}
		}
	}

	// round_number is computed here, not accepted from the client, so it can't
	// be set out of sequence with the application's actual interview history.
	var roundNumber *int
	if status == "interviewing" {
		var next int
		err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(MAX(round_number), 0) + 1
			 FROM application_events
			 WHERE job_application_id = $1 AND status = 'interviewing'`,
			jobApplicationID,
		).Scan(&next)
		if err != nil {
			return ApplicationEvent{}, fmt.Errorf("computing next round number: %w", err)
		}
		roundNumber = &next
	}

	var event ApplicationEvent
	err = tx.QueryRowContext(ctx,
		`INSERT INTO application_events (job_application_id, status, round_number, occurred_at, notes)
		 VALUES ($1, $2, $3, $4, $5)
		 RETURNING id, job_application_id, status, round_number, occurred_at, notes`,
		jobApplicationID, status, roundNumber, date, notes,
	).Scan(&event.ID, &event.JobApplicationID, &event.Status, &event.RoundNumber, &event.OccurredAt, &event.Notes)
	if err != nil {
		return ApplicationEvent{}, fmt.Errorf("inserting application event: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return ApplicationEvent{}, fmt.Errorf("committing transaction: %w", err)
	}

	return event, nil
}

// ErrEventNotDeletable is returned when deleting an event would break the
// application's history: only the latest event can go, and never the only one.
var ErrEventNotDeletable = errors.New("only the latest event can be deleted, and never the only event")

func DeleteApplicationEvent(ctx context.Context, db *sql.DB, jobApplicationID, eventID int64) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}
	defer tx.Rollback()

	// Locking the parent row blocks concurrent event inserts (their foreign key
	// check needs a conflicting lock on it), so "latest" can't change under us.
	var lockedID int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM job_applications WHERE id = $1 FOR UPDATE`, jobApplicationID).Scan(&lockedID)
	if err != nil {
		return fmt.Errorf("locking job application: %w", err)
	}

	var latestID int64
	var total int
	err = tx.QueryRowContext(ctx,
		`SELECT id, (SELECT COUNT(*) FROM application_events WHERE job_application_id = $1)
		 FROM application_events
		 WHERE job_application_id = $1
		 ORDER BY occurred_at DESC, id DESC
		 LIMIT 1`,
		jobApplicationID,
	).Scan(&latestID, &total)
	if err != nil {
		return fmt.Errorf("finding latest event: %w", err)
	}

	if eventID != latestID {
		var exists int
		err := tx.QueryRowContext(ctx,
			`SELECT 1 FROM application_events WHERE id = $1 AND job_application_id = $2`,
			eventID, jobApplicationID,
		).Scan(&exists)
		if err != nil {
			return fmt.Errorf("checking event exists: %w", err)
		}
		return ErrEventNotDeletable
	}

	if total == 1 {
		return ErrEventNotDeletable
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM application_events WHERE id = $1`, eventID); err != nil {
		return fmt.Errorf("deleting application event: %w", err)
	}

	return tx.Commit()
}
