package db

import (
	"errors"
	"testing"
	"time"
)

// Past dates for the tests, all well before today, so they are valid whenever the suite runs.
var (
	jan5  = date(2025, time.January, 5)
	jan9  = date(2025, time.January, 9)
	jan12 = date(2025, time.January, 12)
	jan20 = date(2025, time.January, 20)
	never = date(2999, time.January, 1) // after any real today
)

func newDatedApplication(t *testing.T, company string, appliedOn *time.Time) JobApplication {
	t.Helper()
	app, err := CreateJobApplication(t.Context(), testDB, company, "Role", nil, appliedOn)
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() { testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID) })
	return app
}

func addDatedEvent(t *testing.T, appID int64, status string, on *time.Time) (ApplicationEvent, error) {
	t.Helper()
	return CreateApplicationEvent(t.Context(), testDB, appID, status, nil, on)
}

func today(t *testing.T) time.Time {
	t.Helper()
	var d time.Time
	if err := testDB.QueryRow(`SELECT (now() AT TIME ZONE 'Asia/Singapore')::date`).Scan(&d); err != nil {
		t.Fatalf("reading today: %v", err)
	}
	return d
}

func eventDates(t *testing.T, appID int64) []time.Time {
	t.Helper()
	detail, err := GetJobApplication(t.Context(), testDB, appID)
	if err != nil {
		t.Fatalf("GetJobApplication returned error: %v", err)
	}
	dates := make([]time.Time, len(detail.Events))
	for i, e := range detail.Events {
		dates[i] = e.OccurredAt
	}
	return dates
}

func sameDay(a, b time.Time) bool { return a.Format("2006-01-02") == b.Format("2006-01-02") }

// The application's date and its first event ("applied") are one fact, so they move together.
func TestCreateJobApplication_DatesTheAppliedEvent(t *testing.T) {
	app := newDatedApplication(t, "Backfilled Co", jan5)
	if !sameDay(app.AppliedAt, *jan5) {
		t.Errorf("applied_at = %v, want 2025-01-05", app.AppliedAt)
	}
	if got := eventDates(t, app.ID); len(got) != 1 || !sameDay(got[0], *jan5) {
		t.Errorf("event dates = %v, want [2025-01-05]", got)
	}

	// No date means today, Singapore time, for both.
	now := newDatedApplication(t, "Today Co", nil)
	if !sameDay(now.AppliedAt, today(t)) {
		t.Errorf("applied_at = %v, want today %v", now.AppliedAt, today(t))
	}
	if got := eventDates(t, now.ID); !sameDay(got[0], today(t)) {
		t.Errorf("first event date = %v, want today", got[0])
	}
}

func TestCreateJobApplication_RefusesAFutureDate(t *testing.T) {
	_, err := CreateJobApplication(t.Context(), testDB, "Future Co", "Role", nil, never)
	if !errors.Is(err, ErrDateInFuture) {
		t.Fatalf("err = %v, want ErrDateInFuture", err)
	}
	var rows int
	testDB.QueryRow(`SELECT COUNT(*) FROM job_applications WHERE company = 'Future Co'`).Scan(&rows)
	if rows != 0 {
		t.Errorf("%d rows were inserted by a refused create", rows)
	}
}

// Dates are free to choose, but an event may not come before the one logged before it. That keeps
// the order events were logged in equal to the order of their dates, so the current status,
// the round numbers and the flow chart never disagree about what came last.
func TestCreateApplicationEvent_DatesCannotGoBackwards(t *testing.T) {
	app := newDatedApplication(t, "Ordered Co", jan5)

	first, err := addDatedEvent(t, app.ID, "interviewing", jan12)
	if err != nil {
		t.Fatalf("interview 1 on 12 Jan returned error: %v", err)
	}
	if !sameDay(first.OccurredAt, *jan12) || first.RoundNumber == nil || *first.RoundNumber != 1 {
		t.Fatalf("interview 1 = %+v, want 2025-01-12 and round 1", first)
	}

	// Interview 2 cannot be dated before interview 1.
	_, err = addDatedEvent(t, app.ID, "interviewing", jan9)
	var order *DateOrderError
	if !errors.As(err, &order) {
		t.Fatalf("err = %v, want a *DateOrderError", err)
	}
	if order.Field != "occurred_at" || !sameDay(order.Limit, *jan12) {
		t.Errorf("DateOrderError = %+v, want occurred_at with limit 2025-01-12", order)
	}
	if got := eventDates(t, app.ID); len(got) != 2 {
		t.Errorf("%d events after a refused one, want 2", len(got))
	}

	// The same date is allowed ("it came the same day"), and the later one is the latest.
	second, err := addDatedEvent(t, app.ID, "interviewing", jan12)
	if err != nil {
		t.Fatalf("interview 2 on the same day returned error: %v", err)
	}
	if second.RoundNumber == nil || *second.RoundNumber != 2 {
		t.Errorf("round = %v, want 2", second.RoundNumber)
	}
	detail, _ := GetJobApplication(t.Context(), testDB, app.ID)
	if detail.CurrentRound == nil || *detail.CurrentRound != 2 || detail.StatusUpdatedAt == nil || !sameDay(*detail.StatusUpdatedAt, *jan12) {
		t.Errorf("current round %v, updated %v, want round 2 on 2025-01-12", detail.CurrentRound, detail.StatusUpdatedAt)
	}

	// Later dates are fine, and so is "today" when none is given.
	if _, err := addDatedEvent(t, app.ID, "offer", jan20); err != nil {
		t.Errorf("an event on 20 Jan returned error: %v", err)
	}
	if _, err := addDatedEvent(t, app.ID, "withdrawn", nil); err != nil {
		t.Errorf("an event with no date returned error: %v", err)
	}
	dates := eventDates(t, app.ID)
	for i := 1; i < len(dates); i++ {
		if dates[i].Before(dates[i-1]) {
			t.Errorf("event %d is dated %v, before event %d (%v)", i, dates[i], i-1, dates[i-1])
		}
	}
}

func TestCreateApplicationEvent_RefusesAFutureDate(t *testing.T) {
	app := newDatedApplication(t, "Future Event Co", jan5)
	if _, err := addDatedEvent(t, app.ID, "rejected", never); !errors.Is(err, ErrDateInFuture) {
		t.Fatalf("err = %v, want ErrDateInFuture", err)
	}
	if got := eventDates(t, app.ID); len(got) != 1 {
		t.Errorf("%d events after a refused one, want 1", len(got))
	}
}

// After the latest event is deleted, the one before it is the latest, so an earlier date is
// allowed again. Otherwise a wrongly dated update could never be corrected.
func TestCreateApplicationEvent_AfterDeletingTheLatestAnEarlierDateIsAllowed(t *testing.T) {
	app := newDatedApplication(t, "Correct Me Co", jan5)
	wrong, err := addDatedEvent(t, app.ID, "interviewing", jan20)
	if err != nil {
		t.Fatalf("adding the event returned error: %v", err)
	}
	var dateErr *DateOrderError
	if _, err := addDatedEvent(t, app.ID, "rejected", jan12); !errors.As(err, &dateErr) {
		t.Fatalf("adding an event before the latest: err = %v, want a date order error", err)
	}
	if err := DeleteApplicationEvent(t.Context(), testDB, app.ID, wrong.ID); err != nil {
		t.Fatalf("deleting the wrongly dated event returned error: %v", err)
	}
	if _, err := addDatedEvent(t, app.ID, "rejected", jan12); err != nil {
		t.Errorf("re-adding it with the right date returned error: %v", err)
	}
}

func TestUpdateJobApplication_MovesTheAppliedDateAndItsFirstEvent(t *testing.T) {
	app := newDatedApplication(t, "Moved Co", jan9)
	if _, err := addDatedEvent(t, app.ID, "interviewing", jan12); err != nil {
		t.Fatalf("adding the event returned error: %v", err)
	}

	got, err := UpdateJobApplication(t.Context(), testDB, app.ID, nil, nil, nil, jan5)
	if err != nil {
		t.Fatalf("UpdateJobApplication returned error: %v", err)
	}
	if !sameDay(got.AppliedAt, *jan5) {
		t.Errorf("applied_at = %v, want 2025-01-05", got.AppliedAt)
	}
	dates := eventDates(t, app.ID)
	if !sameDay(dates[0], *jan5) || !sameDay(dates[1], *jan12) {
		t.Errorf("event dates = %v, want [2025-01-05 2025-01-12]", dates)
	}

	// Up to the date of the next update is fine, including the same day.
	if _, err := UpdateJobApplication(t.Context(), testDB, app.ID, nil, nil, nil, jan12); err != nil {
		t.Errorf("moving to the day of the next update returned error: %v", err)
	}

	// Past the next update is not: the application would be dated after its own history.
	_, err = UpdateJobApplication(t.Context(), testDB, app.ID, nil, nil, nil, jan20)
	var order *DateOrderError
	if !errors.As(err, &order) || order.Field != "applied_at" || !sameDay(order.Limit, *jan12) {
		t.Fatalf("err = %v, want a DateOrderError for applied_at with limit 2025-01-12", err)
	}
	if after := eventDates(t, app.ID); !sameDay(after[0], *jan12) {
		t.Errorf("a refused update moved the first event to %v", after[0])
	}

	if _, err := UpdateJobApplication(t.Context(), testDB, app.ID, nil, nil, nil, never); !errors.Is(err, ErrDateInFuture) {
		t.Errorf("future date: err = %v, want ErrDateInFuture", err)
	}
}

// An application with only its first event can be moved to any past date.
func TestUpdateJobApplication_AppliedDateWithNoOtherEvents(t *testing.T) {
	app := newDatedApplication(t, "Lonely Co", jan20)
	if _, err := UpdateJobApplication(t.Context(), testDB, app.ID, nil, nil, nil, jan5); err != nil {
		t.Fatalf("UpdateJobApplication returned error: %v", err)
	}
	if got := eventDates(t, app.ID); !sameDay(got[0], *jan5) {
		t.Errorf("first event = %v, want 2025-01-05", got[0])
	}
}

// Leaving the date out leaves it alone, and other fields still change.
func TestUpdateJobApplication_WithoutADateLeavesItAlone(t *testing.T) {
	app := newDatedApplication(t, "Stays Co", jan9)
	got, err := UpdateJobApplication(t.Context(), testDB, app.ID, ptr("Renamed Co"), nil, nil, nil)
	if err != nil {
		t.Fatalf("UpdateJobApplication returned error: %v", err)
	}
	if got.Company != "Renamed Co" || !sameDay(got.AppliedAt, *jan9) {
		t.Errorf("got %q applied %v, want Renamed Co and 2025-01-09", got.Company, got.AppliedAt)
	}
	if ev := eventDates(t, app.ID); !sameDay(ev[0], *jan9) {
		t.Errorf("first event = %v, want it unchanged", ev[0])
	}
}

// UpdateJobApplication checks the new date against the second event and then writes. Without its
// row lock, an event added between the two is not seen and the history ends up out of order. The
// other writer is played by a transaction here, so the two overlap the same way on every run.
func TestUpdateJobApplication_WaitsForAnEventBeingAdded(t *testing.T) {
	app := newDatedApplication(t, "Lock Order Co", jan5)

	// Stands in for CreateApplicationEvent: it holds the application's row lock and has inserted
	// an event that no other transaction can see yet.
	tx, err := testDB.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatalf("BeginTx returned error: %v", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`SELECT id FROM job_applications WHERE id = $1 FOR UPDATE`, app.ID); err != nil {
		t.Fatalf("locking the application: %v", err)
	}
	if _, err := tx.Exec(
		`INSERT INTO application_events (job_application_id, status, occurred_at) VALUES ($1, 'rejected', $2)`,
		app.ID, jan9,
	); err != nil {
		t.Fatalf("inserting the event: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := UpdateJobApplication(t.Context(), testDB, app.ID, nil, nil, nil, jan12)
		done <- err
	}()
	waitForLockWait(t, done)
	if err := tx.Commit(); err != nil {
		t.Fatalf("Commit returned error: %v", err)
	}

	// Having waited, the update sees the event of 9 January and cannot move "applied" past it.
	var order *DateOrderError
	if err := <-done; !errors.As(err, &order) {
		t.Fatalf("UpdateJobApplication returned %v, want a DateOrderError", err)
	}
}

// waitForLockWait returns once a query in the test database is waiting for a lock, and fails the
// test if the call reporting on done finishes without ever waiting.
func waitForLockWait(t *testing.T, done <-chan error) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var waiting int
		if err := testDB.QueryRow(
			`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`,
		).Scan(&waiting); err != nil {
			t.Fatalf("reading pg_stat_activity: %v", err)
		}
		if waiting > 0 {
			return
		}
		select {
		case err := <-done:
			t.Fatalf("the update finished without waiting for the lock: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
	}
	t.Fatal("no query waited for a lock within 5s")
}
