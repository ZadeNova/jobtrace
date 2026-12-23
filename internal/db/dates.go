package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrDateInFuture is returned when an application or an event is dated after today (Singapore).
// The dates record what has happened, so a future one is a mistake.
var ErrDateInFuture = errors.New("date is in the future")

// DateOrderError is returned when a date would put an application's history out of order. For an
// event ("occurred_at") Limit is the date of the event before it, which it must not precede, or
// with Following set the date of the event after it, which it must not pass. For the
// application's own date ("applied_at") Limit is the date of its first update, which it must not
// follow.
type DateOrderError struct {
	Field     string
	Limit     time.Time
	Following bool
}

func (e *DateOrderError) Error() string {
	return fmt.Sprintf("%s is out of order with the application's history (limit %s)", e.Field, e.Limit.Format("2006-01-02"))
}

// todaySGT is today's calendar date in Singapore, asked of the database so the app never needs
// time zone data of its own and every date check uses the same clock as the column defaults.
func todaySGT(ctx context.Context, tx *sql.Tx) (time.Time, error) {
	var today time.Time
	err := tx.QueryRowContext(ctx, `SELECT (now() AT TIME ZONE 'Asia/Singapore')::date`).Scan(&today)
	if err != nil {
		return time.Time{}, fmt.Errorf("reading today's date: %w", err)
	}
	return today, nil
}
