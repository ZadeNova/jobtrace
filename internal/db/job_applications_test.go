package db

import (
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestCreateJobApplication(t *testing.T) {
	notes := "Referred by a friend"
	app, err := CreateJobApplication(t.Context(), testDB, "Acme Corp", "Backend Engineer", &notes, nil)
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID)
	})

	if app.ID == 0 {
		t.Error("expected a generated ID, got 0")
	}
	if app.Company != "Acme Corp" {
		t.Errorf("Company = %q, want %q", app.Company, "Acme Corp")
	}
	if app.RoleTitle != "Backend Engineer" {
		t.Errorf("RoleTitle = %q, want %q", app.RoleTitle, "Backend Engineer")
	}
	if app.Notes == nil || *app.Notes != notes {
		t.Errorf("Notes = %v, want %q", app.Notes, notes)
	}

	var status string
	err = testDB.QueryRow(
		`SELECT status FROM application_events WHERE job_application_id = $1`,
		app.ID,
	).Scan(&status)
	if err != nil {
		t.Fatalf("querying initial event: %v", err)
	}
	if status != "applied" {
		t.Errorf("initial event status = %q, want %q", status, "applied")
	}
}

func TestListJobApplications(t *testing.T) {

	app, err := CreateJobApplication(t.Context(), testDB, "ByteDance", "SRE Intern", nil, nil)
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID)
	})

	apps, _, err := ListJobApplications(t.Context(), testDB, JobApplicationFilter{}, 1, 100)
	if err != nil {
		t.Fatalf("ListJobApplications returned error: %v", err)
	}

	var found *JobApplicationSummary
	for i := range apps {
		if apps[i].ID == app.ID {
			found = &apps[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("created application (id=%d) not found in list", app.ID)
	}

	if found.Company != "ByteDance" {
		t.Errorf("Company = %q, want %q", found.Company, "Globex")
	}
	if found.CurrentStatus == nil || *found.CurrentStatus != "applied" {
		t.Errorf("CurrentStatus = %v, want %q", found.CurrentStatus, "applied")
	}
	if found.CurrentRound != nil {
		t.Errorf("CurrentRound = %v, want nil", found.CurrentRound)
	}

}

func TestGetJobApplication(t *testing.T) {
	app, err := CreateJobApplication(t.Context(), testDB, "Initech", "Platform Engineer", nil, nil)
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID)
	})

	detail, err := GetJobApplication(t.Context(), testDB, app.ID)
	if err != nil {
		t.Fatalf("GetJobApplication returned error: %v", err)
	}

	if detail.Company != "Initech" {
		t.Errorf("Company = %q, want %q", detail.Company, "Initech")
	}
	if detail.CurrentStatus == nil || *detail.CurrentStatus != "applied" {
		t.Errorf("CurrentStatus = %v, want %q", detail.CurrentStatus, "applied")
	}
	if len(detail.Events) != 1 {
		t.Fatalf("len(Events) = %d, want 1", len(detail.Events))
	}
	if detail.Events[0].Status != "applied" {
		t.Errorf("Events[0].Status = %q, want %q", detail.Events[0].Status, "applied")
	}
}

func TestGetJobApplication_NotFound(t *testing.T) {
	_, err := GetJobApplication(t.Context(), testDB, -1)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("err = %v, want sql.ErrNoRows", err)
	}
}

func TestUpdateJobApplication(t *testing.T) {
	app, err := CreateJobApplication(t.Context(), testDB, "VISA", "Software Engineer Intern", nil, nil)
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}

	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID)
	})

	newNotes := "Updated after phone screen"
	updated, err := UpdateJobApplication(t.Context(), testDB, app.ID, nil, nil, &newNotes, nil)
	if err != nil {
		t.Fatalf("UpdateJobApplication returned error: %v", err)
	}
	if updated.Company != "VISA" {
		t.Errorf("Company = %q, want %q (should be unchanged)", updated.Company, "VISA")
	}
	if updated.RoleTitle != "Software Engineer Intern" {
		t.Errorf("RoleTitle = %q, want %q (should be unchanged)", updated.RoleTitle, "Software Engineer Intern")
	}
	if updated.Notes == nil || *updated.Notes != newNotes {
		t.Errorf("Notes = %v, want %q", updated.Notes, newNotes)
	}
	if !updated.UpdatedAt.After(updated.CreatedAt) {
		t.Errorf("UpdatedAt (%v) should be after CreatedAt (%v)", updated.UpdatedAt, updated.CreatedAt)
	}
}

func TestUpdateJobApplication_NotFound(t *testing.T) {
	notes := "doesn't matter"
	_, err := UpdateJobApplication(t.Context(), testDB, -1, nil, nil, &notes, nil)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("err = %v, want sql.ErrNoRows", err)
	}
}

func TestDeleteJobApplication(t *testing.T) {
	app, err := CreateJobApplication(t.Context(), testDB, "Wayne Corp", "DevOps Engineer", nil, nil)
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID)
	})

	if _, err := CreateApplicationEvent(t.Context(), testDB, app.ID, "interviewing", nil, nil); err != nil {
		t.Fatalf("CreateApplicationEvent returned error: %v", err)
	}

	if err := DeleteJobApplication(t.Context(), testDB, app.ID); err != nil {
		t.Fatalf("DeleteJobApplication returned error: %v", err)
	}

	_, err = GetJobApplication(t.Context(), testDB, app.ID)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("GetJobApplication after delete: err = %v, want sql.ErrNoRows", err)
	}

	var count int
	err = testDB.QueryRow(`SELECT count(*) FROM application_events WHERE job_application_id = $1`, app.ID).Scan(&count)
	if err != nil {
		t.Fatalf("querying application_events count: %v", err)
	}
	if count != 0 {
		t.Errorf("application_events count after delete = %d, want 0 (cascade should remove them)", count)
	}
}

func TestDeleteJobApplication_NotFound(t *testing.T) {
	err := DeleteJobApplication(t.Context(), testDB, -1)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("err = %v, want sql.ErrNoRows", err)
	}
}

func TestListJobApplications_Pagination(t *testing.T) {
	marker := "PaginationCo"
	for i := 0; i < 3; i++ {
		app, err := CreateJobApplication(t.Context(), testDB, marker, fmt.Sprintf("Role %d", i), nil, nil)
		if err != nil {
			t.Fatalf("CreateJobApplication returned error: %v", err)
		}
		t.Cleanup(func() {
			testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID)
		})
	}

	filter := JobApplicationFilter{Company: &marker}

	page1, total, err := ListJobApplications(t.Context(), testDB, filter, 1, 2)
	if err != nil {
		t.Fatalf("page 1 returned error: %v", err)
	}
	if total != 3 {
		t.Errorf("total = %d, want 3", total)
	}
	if len(page1) != 2 {
		t.Errorf("page 1 length = %d, want 2", len(page1))
	}

	page2, total, err := ListJobApplications(t.Context(), testDB, filter, 2, 2)
	if err != nil {
		t.Fatalf("page 2 returned error: %v", err)
	}
	if total != 3 {
		t.Errorf("page 2 total = %d, want 3", total)
	}
	if len(page2) != 1 {
		t.Errorf("page 2 length = %d, want 1", len(page2))
	}
	for _, a := range page1 {
		if a.ID == page2[0].ID {
			t.Errorf("application %d appears on both pages", a.ID)
		}
	}

	page3, total, err := ListJobApplications(t.Context(), testDB, filter, 3, 2)
	if err != nil {
		t.Fatalf("page 3 returned error: %v", err)
	}
	if len(page3) != 0 || total != 3 {
		t.Errorf("past-the-end page: len = %d, total = %d, want 0 and 3", len(page3), total)
	}
}

func TestJobApplicationsAppliedAtDefaultIsSGT(t *testing.T) {
	tx, err := testDB.Begin()
	if err != nil {
		t.Fatalf("beginning transaction: %v", err)
	}
	defer tx.Rollback()

	// The default must not depend on the session timezone. Honolulu is 18 hours behind
	// Singapore, so CURRENT_DATE would disagree with the Singapore date most of the time.
	if _, err := tx.Exec(`SET LOCAL timezone = 'Pacific/Honolulu'`); err != nil {
		t.Fatalf("setting session timezone: %v", err)
	}

	var appliedAt, sgtToday time.Time
	err = tx.QueryRow(
		`INSERT INTO job_applications (company, role_title) VALUES ('SGT Default Co', 'Role')
		 RETURNING applied_at, (now() AT TIME ZONE 'Asia/Singapore')::date`,
	).Scan(&appliedAt, &sgtToday)
	if err != nil {
		t.Fatalf("inserting job application: %v", err)
	}

	if got, want := appliedAt.Format("2006-01-02"), sgtToday.Format("2006-01-02"); got != want {
		t.Errorf("applied_at = %s, want the Singapore date %s", got, want)
	}
}
