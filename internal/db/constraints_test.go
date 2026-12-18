package db

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/lib/pq"
)

// checkViolation is Postgres's error code for a CHECK constraint that a row breaks.
const checkViolation = "23514"

// wantConstraint fails unless err is a check violation of the named constraint.
func wantConstraint(t *testing.T, err error, constraint string) {
	t.Helper()
	var pqErr *pq.Error
	if !errors.As(err, &pqErr) {
		t.Fatalf("error = %v, want a Postgres error for constraint %s", err, constraint)
	}
	if pqErr.Code != checkViolation || pqErr.Constraint != constraint {
		t.Fatalf("error = code %s, constraint %q, want code %s, constraint %q", pqErr.Code, pqErr.Constraint, checkViolation, constraint)
	}
}

// The API never writes these rows, so only SQL run by hand, a restore or a future job could. The
// database refuses them anyway, because one 'interviewing' event with no round makes the flow
// query fail for every application.
func TestConstraints_RefuseRowsTheAPIWouldNeverWrite(t *testing.T) {
	apps := []struct {
		name, company, role, constraint string
	}{
		{"empty company", "", "SRE", "job_applications_company_not_blank"},
		{"company of spaces", "   ", "SRE", "job_applications_company_not_blank"},
		{"company of whitespace characters", " \t\r\n ", "SRE", "job_applications_company_not_blank"},
		{"empty role", "Acme", "", "job_applications_role_title_not_blank"},
		{"role of spaces", "Acme", "   ", "job_applications_role_title_not_blank"},
	}
	for _, tt := range apps {
		t.Run(tt.name, func(t *testing.T) {
			_, err := testDB.Exec(`INSERT INTO job_applications (company, role_title) VALUES ($1, $2)`, tt.company, tt.role)
			wantConstraint(t, err, tt.constraint)
		})
	}

	// Blank means no visible character; spaces around real text are the API's business (API3).
	t.Run("company with spaces around real text is accepted", func(t *testing.T) {
		var id int64
		err := testDB.QueryRow(`INSERT INTO job_applications (company, role_title) VALUES ('  Acme  ', 'SRE') RETURNING id`).Scan(&id)
		if err != nil {
			t.Fatalf("insert returned error: %v", err)
		}
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, id)
	})

	app := newTestApplication(t, "Constraints Co", "Role")
	insertEvent := func(status string, round sql.NullInt64) error {
		_, err := testDB.Exec(
			`INSERT INTO application_events (job_application_id, status, round_number) VALUES ($1, $2, $3)`,
			app.ID, status, round)
		return err
	}
	none := sql.NullInt64{}
	round := func(n int64) sql.NullInt64 { return sql.NullInt64{Int64: n, Valid: true} }

	const roundRule = "application_events_round_matches_status"
	events := []struct {
		name   string
		status string
		round  sql.NullInt64
		want   string // the constraint that must refuse it, or "" if the row is fine
	}{
		{"interviewing with no round", "interviewing", none, roundRule},
		{"interviewing round 0", "interviewing", round(0), roundRule},
		{"interviewing round -1", "interviewing", round(-1), roundRule},
		{"offer with a round", "offer", round(1), roundRule},
		{"applied with a round", "applied", round(1), roundRule},
		{"interviewing round 1", "interviewing", round(1), ""},
		{"offer with no round", "offer", none, ""},
	}
	for _, tt := range events {
		t.Run(tt.name, func(t *testing.T) {
			err := insertEvent(tt.status, tt.round)
			if tt.want == "" {
				if err != nil {
					t.Fatalf("insert returned error: %v", err)
				}
				return
			}
			wantConstraint(t, err, tt.want)
		})
	}
}

// Rolling migration 6 back must put the old, looser rules back exactly, or a rollback would leave
// the database stricter than the schema the older code expects.
func TestMigration000006_DownRestoresTheOldRules(t *testing.T) {
	m, dsn := scratchMigrator(t, "jobtrace_constraints_test")
	if err := m.Migrate(6); err != nil {
		t.Fatalf("migrating to 6: %v", err)
	}
	if err := m.Steps(-1); err != nil {
		t.Fatalf("rolling back migration 6: %v", err)
	}
	if v, dirty, err := m.Version(); err != nil || dirty || v != 5 {
		t.Fatalf("after the rollback: version %d, dirty %v, err %v, want version 5 and clean", v, dirty, err)
	}

	db := testDBFor(t, dsn)
	var id int64
	if err := db.QueryRow(`INSERT INTO job_applications (company, role_title) VALUES ('', '  ') RETURNING id`).Scan(&id); err != nil {
		t.Fatalf("with migration 6 rolled back, a blank company and role should be accepted again: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO application_events (job_application_id, status, round_number) VALUES ($1, 'interviewing', NULL)`, id); err != nil {
		t.Fatalf("with migration 6 rolled back, an interviewing event with no round should be accepted again: %v", err)
	}
	// What was always refused still is.
	if _, err := db.Exec(`INSERT INTO application_events (job_application_id, status, round_number) VALUES ($1, 'offer', 2)`, id); err == nil {
		t.Error("an offer with a round number was accepted; the 000001 rule should still refuse it")
	}
}
