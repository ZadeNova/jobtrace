package db

import (
	"strings"
	"testing"
)

func TestFlowPath(t *testing.T) {
	// history is statuses oldest first.
	tests := []struct {
		name, history, want string
	}{
		{"no reply", "applied", "applied waiting"},
		{"mid interviews", "applied interviewing", "applied interviewing waiting"},
		{"rejected at once", "applied rejected", "applied rejected"},
		{"rounds are one stage", "applied interviewing interviewing ghosted", "applied interviewing ghosted"},
		{"assessment only", "applied assessment", "applied assessment waiting"},
		{"failed the assessment", "applied assessment rejected", "applied assessment rejected"},
		{"every stage", "applied assessment interviewing offer accepted", "applied assessment interviewing offer accepted"},
		{"offer after assessment", "applied assessment offer", "applied assessment offer waiting"},
		{"withdrawn", "applied interviewing withdrawn", "applied interviewing withdrawn"},
		{"deciding", "applied interviewing offer", "applied interviewing offer waiting"},
		{"declined", "applied offer withdrawn", "applied offer withdrawn"},
		{"offer pulled", "applied offer rejected", "applied offer rejected"},
		// Histories the rules no longer allow, which an older release could still write.
		{"old: came back", "applied ghosted interviewing rejected", "applied interviewing rejected"},
		{"old: interview after an offer", "applied offer interviewing", "applied interviewing waiting"},
		{"old: applied again", "applied rejected applied", "applied waiting"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := strings.Join(flowPath(strings.Fields(tt.history)), " "); got != tt.want {
				t.Errorf("path = %q, want %q", got, tt.want)
			}
		})
	}
}
