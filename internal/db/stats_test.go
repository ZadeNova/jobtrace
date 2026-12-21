package db

import "testing"

func TestGetStatusBreakdown(t *testing.T) {
	statusCount := func() map[string]int {
		counts, err := GetStatusBreakdown(t.Context(), testDB)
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

	appA, err := CreateJobApplication(t.Context(), testDB, "Breakdown A", "Role", nil, nil)
	if err != nil {
		t.Fatalf("CreateJobApplication (A) returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, appA.ID)
	})

	appB, err := CreateJobApplication(t.Context(), testDB, "Breakdown B", "Role", nil, nil)
	if err != nil {
		t.Fatalf("CreateJobApplication (B) returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, appB.ID)
	})

	if _, err := CreateApplicationEvent(t.Context(), testDB, appB.ID, "rejected", nil, nil); err != nil {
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

func TestGetApplicationFlow_NoUpdateYet(t *testing.T) {
	edgeCount := func(from, to string) int {
		edges, err := GetApplicationFlow(t.Context(), testDB)
		if err != nil {
			t.Fatalf("GetApplicationFlow returned error: %v", err)
		}
		for _, e := range edges {
			if e.From == from && e.To == to {
				return e.Count
			}
		}
		return 0
	}

	waitingBefore := edgeCount("applied", FlowNoUpdateYet)
	interviewBefore := edgeCount("applied", "interviewing_round_1")

	waiting, err := CreateJobApplication(t.Context(), testDB, "Flow Waiting", "Role", nil, nil)
	if err != nil {
		t.Fatalf("CreateJobApplication (waiting) returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, waiting.ID)
	})

	moved, err := CreateJobApplication(t.Context(), testDB, "Flow Moved", "Role", nil, nil)
	if err != nil {
		t.Fatalf("CreateJobApplication (moved) returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, moved.ID)
	})
	if _, err := CreateApplicationEvent(t.Context(), testDB, moved.ID, "interviewing", nil, nil); err != nil {
		t.Fatalf("CreateApplicationEvent returned error: %v", err)
	}

	// Only the application with a single event is "no update yet"; the one that moved
	// contributes a real transition instead.
	if got := edgeCount("applied", FlowNoUpdateYet) - waitingBefore; got != 1 {
		t.Errorf("applied -> %s delta = %d, want 1", FlowNoUpdateYet, got)
	}
	if got := edgeCount("applied", "interviewing_round_1") - interviewBefore; got != 1 {
		t.Errorf("applied -> interviewing_round_1 delta = %d, want 1", got)
	}
}
