package db

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

var allStatuses = []string{"applied", "assessment", "interviewing", "offer", "accepted", "rejected", "withdrawn", "ghosted"}

// Every pair, so a rule added or dropped by accident shows up.
func TestCheckStatusOrder(t *testing.T) {
	allowed := map[string]string{
		"applied":      "assessment interviewing offer rejected withdrawn ghosted",
		"assessment":   "interviewing offer rejected withdrawn ghosted",
		"interviewing": "interviewing offer rejected withdrawn ghosted",
		"offer":        "accepted rejected withdrawn",
		"accepted":     "",
		"rejected":     "",
		"withdrawn":    "",
		"ghosted":      "",
	}
	for _, from := range allStatuses {
		for _, to := range allStatuses {
			want := slices.Contains(strings.Fields(allowed[from]), to)
			if got := checkStatusOrder(from, to) == nil; got != want {
				t.Errorf("%s -> %s allowed = %v, want %v", from, to, got, want)
			}
		}
	}
}

// The refusal comes from the data layer, nothing is stored, and deleting the latest event is what
// opens an ended application again.
func TestCreateApplicationEvent_EnforcesTheStatusOrder(t *testing.T) {
	app := newTestApplication(t, "Order Co", "Role")
	rejected, err := CreateApplicationEvent(t.Context(), testDB, app.ID, "rejected", nil, nil)
	if err != nil {
		t.Fatalf("applied -> rejected: %v", err)
	}

	var orderErr *StatusOrderError
	if _, err := CreateApplicationEvent(t.Context(), testDB, app.ID, "interviewing", nil, nil); !errors.As(err, &orderErr) {
		t.Fatalf("rejected -> interviewing: err = %v, want a status order error", err)
	}
	detail, err := GetJobApplication(t.Context(), testDB, app.ID)
	if err != nil {
		t.Fatalf("GetJobApplication: %v", err)
	}
	if len(detail.Events) != 2 {
		t.Errorf("%d events after a refused one, want 2", len(detail.Events))
	}
	if detail.NextStatuses == nil || len(detail.NextStatuses) != 0 {
		t.Errorf("NextStatuses of a rejected application = %#v, want an empty list, not nil", detail.NextStatuses)
	}

	if err := DeleteApplicationEvent(t.Context(), testDB, app.ID, rejected.ID); err != nil {
		t.Fatalf("deleting the latest event: %v", err)
	}
	if _, err := CreateApplicationEvent(t.Context(), testDB, app.ID, "interviewing", nil, nil); err != nil {
		t.Errorf("interviewing after deleting the rejection: %v", err)
	}
}
