package db

import (
	"database/sql"
	"errors"
	"testing"
	"time"
)

func TestUpdateApplicationEvent(t *testing.T) {
	day := func(value string) *time.Time {
		date, err := time.Parse("2006-01-02", value)
		if err != nil {
			t.Fatalf("bad date %q: %v", value, err)
		}
		return &date
	}
	text := func(s string) *string { return &s }

	app, err := CreateJobApplication(t.Context(), testDB, "Edit Co", "Role", nil, day("2026-01-01"))
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() { testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID) })
	add := func(status, date string) ApplicationEvent {
		event, err := CreateApplicationEvent(t.Context(), testDB, app.ID, status, nil, day(date))
		if err != nil {
			t.Fatalf("adding %s on %s: %v", status, date, err)
		}
		return event
	}
	first := add("interviewing", "2026-01-10")
	second := add("interviewing", "2026-01-20")

	update := func(eventID int64, notes *string, date *time.Time) (ApplicationEvent, error) {
		return UpdateApplicationEvent(t.Context(), testDB, app.ID, eventID, notes, date)
	}

	// Notes alone leave the date, and the other way round.
	got, err := update(first.ID, text("asked about indexes"), nil)
	if err != nil || got.Notes == nil || *got.Notes != "asked about indexes" || !got.OccurredAt.Equal(first.OccurredAt) {
		t.Fatalf("notes only: %+v, %v", got, err)
	}
	got, err = update(first.ID, nil, day("2026-01-05"))
	if err != nil || got.Notes == nil || got.OccurredAt.Format("2006-01-02") != "2026-01-05" {
		t.Fatalf("date only: %+v, %v", got, err)
	}
	if got, err = update(first.ID, text(""), nil); err != nil || got.Notes == nil || *got.Notes != "" {
		t.Fatalf("clearing the notes: %+v, %v", got, err)
	}

	// The same day as a neighbour is allowed, and keeps the order.
	for _, date := range []string{"2026-01-01", "2026-01-20"} {
		if _, err := update(first.ID, nil, day(date)); err != nil {
			t.Errorf("moving to a neighbour's date %s: %v", date, err)
		}
	}
	detail, err := GetJobApplication(t.Context(), testDB, app.ID)
	if err != nil {
		t.Fatalf("GetJobApplication: %v", err)
	}
	if detail.Events[1].ID != first.ID || detail.Events[2].ID != second.ID {
		t.Errorf("order changed: %+v", detail.Events)
	}

	for _, tt := range []struct {
		name      string
		eventID   int64
		date      string
		following bool
	}{
		{"before the previous one", first.ID, "2025-12-31", false},
		{"after the next one", first.ID, "2026-01-21", true},
		{"latest before the previous one", second.ID, "2026-01-19", false},
	} {
		var order *DateOrderError
		if _, err := update(tt.eventID, text("not saved"), day(tt.date)); !errors.As(err, &order) || order.Following != tt.following {
			t.Errorf("%s: err = %v, want a date order error with Following = %v", tt.name, err, tt.following)
		}
	}
	tomorrow := time.Now().AddDate(0, 0, 2)
	if _, err := update(second.ID, nil, &tomorrow); !errors.Is(err, ErrDateInFuture) {
		t.Errorf("a date in the future: err = %v", err)
	}

	if _, err := update(detail.Events[0].ID, text("x"), nil); !errors.Is(err, ErrFirstEventNotEditable) {
		t.Errorf("the applied event: err = %v", err)
	}
	other := newTestApplication(t, "Edit Other Co", "Role")
	if _, err := UpdateApplicationEvent(t.Context(), testDB, other.ID, first.ID, text("x"), nil); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("another application's event: err = %v, want sql.ErrNoRows", err)
	}

	// Nothing above that was refused changed anything.
	detail, err = GetJobApplication(t.Context(), testDB, app.ID)
	if err != nil {
		t.Fatalf("GetJobApplication: %v", err)
	}
	for _, e := range detail.Events {
		if e.Notes != nil && *e.Notes == "not saved" {
			t.Errorf("a refused update was saved: %+v", e)
		}
	}
}
