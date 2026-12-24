package db

import (
	"fmt"
	"slices"
)

// Statuses is every status an event can have. The check constraint on application_events holds the
// same list.
var Statuses = []string{"applied", "assessment", "interviewing", "offer", "accepted", "rejected", "withdrawn", "ghosted"}

// statusAfter lists which statuses may follow each one. A status that is not a key ends the
// application: accepted, rejected, withdrawn and ghosted. Nothing leads back to applied. To reopen
// an application, or to correct a mistake, the latest event is deleted.
var statusAfter = map[string][]string{
	"applied":      {"assessment", "interviewing", "offer", "rejected", "ghosted", "withdrawn"},
	"assessment":   {"interviewing", "offer", "rejected", "ghosted", "withdrawn"},
	"interviewing": {"interviewing", "offer", "rejected", "ghosted", "withdrawn"},
	"offer":        {"accepted", "rejected", "withdrawn"},
}

// NextStatuses returns the statuses that may follow current, in the order the page offers them.
// It is never nil, so an ended application is [] in JSON and not null.
func NextStatuses(current string) []string {
	return append([]string{}, statusAfter[current]...)
}

// StatusOrderError is returned when an event's status cannot follow the latest one.
type StatusOrderError struct {
	From, To string
}

func (e *StatusOrderError) Error() string {
	return fmt.Sprintf("%s cannot follow %s", e.To, e.From)
}

func checkStatusOrder(from, to string) error {
	if !slices.Contains(statusAfter[from], to) {
		return &StatusOrderError{From: from, To: to}
	}
	return nil
}
