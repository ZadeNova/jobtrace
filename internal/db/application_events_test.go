package db

import (
	"database/sql"
	"errors"
	"testing"
)

func TestCreateApplicationEvent(t *testing.T) {
	app, err := CreateJobApplication(t.Context(), testDB, "Avengers Corp", "Software Engineer Intern", nil, nil)
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID)
	})

	event, err := CreateApplicationEvent(t.Context(), testDB, app.ID, "rejected", nil, nil)
	if err != nil {
		t.Fatalf("CreateApplicationEvent returned error: %v", err)
	}

	if event.Status != "rejected" {
		t.Errorf("Status = %q, want %q", event.Status, "rejected")
	}
	if event.RoundNumber != nil {
		t.Errorf("RoundNumber = %v, want nil", event.RoundNumber)
	}
	if event.JobApplicationID != app.ID {
		t.Errorf("JobApplicationID = %d, want %d", event.JobApplicationID, app.ID)
	}
}

func TestCreateApplicationEvent_RoundIncrement(t *testing.T) {
	app, err := CreateJobApplication(t.Context(), testDB, "LexCorp", "Site Reliability Engineer", nil, nil)
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID)
	})

	first, err := CreateApplicationEvent(t.Context(), testDB, app.ID, "interviewing", nil, nil)
	if err != nil {
		t.Fatalf("first CreateApplicationEvent returned error: %v", err)
	}
	if first.RoundNumber == nil || *first.RoundNumber != 1 {
		t.Errorf("first RoundNumber = %v, want 1", first.RoundNumber)
	}

	second, err := CreateApplicationEvent(t.Context(), testDB, app.ID, "interviewing", nil, nil)
	if err != nil {
		t.Fatalf("second CreateApplicationEvent returned error: %v", err)
	}
	if second.RoundNumber == nil || *second.RoundNumber != 2 {
		t.Errorf("second RoundNumber = %v, want 2", second.RoundNumber)
	}
}

func TestCreateApplicationEvent_NotFound(t *testing.T) {
	_, err := CreateApplicationEvent(t.Context(), testDB, -1, "applied", nil, nil)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("err = %v, want sql.ErrNoRows", err)
	}
}

func TestDeleteApplicationEvent(t *testing.T) {
	app, err := CreateJobApplication(t.Context(), testDB, "Oscorp", "Research Scientist", nil, nil)
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID)
	})

	event, err := CreateApplicationEvent(t.Context(), testDB, app.ID, "interviewing", nil, nil)
	if err != nil {
		t.Fatalf("CreateApplicationEvent returned error: %v", err)
	}

	if err := DeleteApplicationEvent(t.Context(), testDB, app.ID, event.ID); err != nil {
		t.Fatalf("DeleteApplicationEvent returned error: %v", err)
	}

	var count int
	err = testDB.QueryRow(`SELECT count(*) FROM application_events WHERE id = $1`, event.ID).Scan(&count)
	if err != nil {
		t.Fatalf("querying event count: %v", err)
	}
	if count != 0 {
		t.Errorf("event count after delete = %d, want 0", count)
	}
}

func TestDeleteApplicationEvent_NotFound(t *testing.T) {
	err := DeleteApplicationEvent(t.Context(), testDB, -1, -1)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("err = %v, want sql.ErrNoRows", err)
	}
}

func TestDeleteApplicationEvent_WrongApplication(t *testing.T) {
	appA, err := CreateJobApplication(t.Context(), testDB, "Company A", "Role A", nil, nil)
	if err != nil {
		t.Fatalf("CreateJobApplication (A) returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, appA.ID)
	})

	appB, err := CreateJobApplication(t.Context(), testDB, "Company B", "Role B", nil, nil)
	if err != nil {
		t.Fatalf("CreateJobApplication (B) returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, appB.ID)
	})

	eventA, err := CreateApplicationEvent(t.Context(), testDB, appA.ID, "interviewing", nil, nil)
	if err != nil {
		t.Fatalf("CreateApplicationEvent returned error: %v", err)
	}

	err = DeleteApplicationEvent(t.Context(), testDB, appB.ID, eventA.ID)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("err = %v, want sql.ErrNoRows", err)
	}

	var count int
	err = testDB.QueryRow(`SELECT count(*) FROM application_events WHERE id = $1`, eventA.ID).Scan(&count)
	if err != nil {
		t.Fatalf("querying event count: %v", err)
	}
	if count != 1 {
		t.Errorf("event count = %d, want 1 (should not have been deleted)", count)
	}
}

func TestDeleteApplicationEvent_NotLatest(t *testing.T) {
	app, err := CreateJobApplication(t.Context(), testDB, "Stark Industries", "Engineer", nil, nil)
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID)
	})

	first, err := CreateApplicationEvent(t.Context(), testDB, app.ID, "interviewing", nil, nil)
	if err != nil {
		t.Fatalf("first CreateApplicationEvent returned error: %v", err)
	}
	if _, err := CreateApplicationEvent(t.Context(), testDB, app.ID, "interviewing", nil, nil); err != nil {
		t.Fatalf("second CreateApplicationEvent returned error: %v", err)
	}

	err = DeleteApplicationEvent(t.Context(), testDB, app.ID, first.ID)
	if !errors.Is(err, ErrEventNotDeletable) {
		t.Errorf("err = %v, want ErrEventNotDeletable", err)
	}

	var count int
	if err := testDB.QueryRow(`SELECT count(*) FROM application_events WHERE id = $1`, first.ID).Scan(&count); err != nil {
		t.Fatalf("querying event count: %v", err)
	}
	if count != 1 {
		t.Errorf("event count = %d, want 1 (should not have been deleted)", count)
	}
}

func TestDeleteApplicationEvent_OnlyEvent(t *testing.T) {
	app, err := CreateJobApplication(t.Context(), testDB, "Wayne Enterprises", "Analyst", nil, nil)
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID)
	})

	var eventID int64
	if err := testDB.QueryRow(`SELECT id FROM application_events WHERE job_application_id = $1`, app.ID).Scan(&eventID); err != nil {
		t.Fatalf("finding initial event: %v", err)
	}

	err = DeleteApplicationEvent(t.Context(), testDB, app.ID, eventID)
	if !errors.Is(err, ErrEventNotDeletable) {
		t.Errorf("err = %v, want ErrEventNotDeletable", err)
	}
}

// occurred_at is a date, so events logged on the same day share it exactly (and, written in
// one transaction, they did when it was a timestamp). When that happens the timeline's last
// event, the summary view's current status and the event DeleteApplicationEvent accepts must
// still agree: the id breaks the tie.
func TestEventOrderTiebreakOnEqualTimestamps(t *testing.T) {
	app, err := CreateJobApplication(t.Context(), testDB, "Tiebreak Co", "Backend Engineer", nil, nil)
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID)
	})

	// Two extra events sharing one timestamp with the initial "applied" event.
	var secondID, thirdID int64
	err = testDB.QueryRow(
		`WITH ts AS (SELECT occurred_at FROM application_events WHERE job_application_id = $1)
		 INSERT INTO application_events (job_application_id, status, occurred_at)
		 SELECT $1, s.status, ts.occurred_at
		 FROM ts, (VALUES ('rejected'), ('ghosted')) AS s(status)
		 RETURNING id`, app.ID,
	).Scan(&secondID)
	if err != nil {
		t.Fatalf("inserting tied events: %v", err)
	}
	if err := testDB.QueryRow(
		`SELECT max(id) FROM application_events WHERE job_application_id = $1`, app.ID,
	).Scan(&thirdID); err != nil {
		t.Fatalf("querying newest event id: %v", err)
	}

	detail, err := GetJobApplication(t.Context(), testDB, app.ID)
	if err != nil {
		t.Fatalf("GetJobApplication returned error: %v", err)
	}
	if got := detail.Events[len(detail.Events)-1].ID; got != thirdID {
		t.Errorf("last event in timeline = %d, want %d", got, thirdID)
	}
	if detail.CurrentStatus == nil || *detail.CurrentStatus != "ghosted" {
		t.Errorf("current status = %v, want ghosted", detail.CurrentStatus)
	}

	// The event the timeline shows last is the one the server lets you delete.
	if err := DeleteApplicationEvent(t.Context(), testDB, app.ID, thirdID); err != nil {
		t.Errorf("deleting the timeline's last event returned error: %v", err)
	}
}
