package db

import "testing"

func TestGetStatusBreakdown(t *testing.T) {
	statusCount := func() map[string]int {
		counts, err := GetStatusBreakdown(testDB)
		if err != nil {
			t.Fatalf("GetStatusBreakdown returned error: %v", err)
		}
		m := map[string]int{}
		for _, c := range counts {
			m[c.Status] = c.Count
		}
		return m
	}

	before := statusCount()

	appA, err := CreateJobApplication(testDB, "Breakdown A", "Role", nil)
	if err != nil {
		t.Fatalf("CreateJobApplication (A) returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, appA.ID)
	})

	appB, err := CreateJobApplication(testDB, "Breakdown B", "Role", nil)
	if err != nil {
		t.Fatalf("CreateJobApplication (B) returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, appB.ID)
	})

	if _, err := CreateApplicationEvent(testDB, appB.ID, "rejected", nil); err != nil {
		t.Fatalf("CreateApplicationEvent returned error: %v", err)
	}

	after := statusCount()

	// A stays "applied"; B moved from "applied" to "rejected", so it counts once, under its latest status.
	if got := after["applied"] - before["applied"]; got != 1 {
		t.Errorf("applied delta = %d, want 1", got)
	}
	if got := after["rejected"] - before["rejected"]; got != 1 {
		t.Errorf("rejected delta = %d, want 1", got)
	}
}
