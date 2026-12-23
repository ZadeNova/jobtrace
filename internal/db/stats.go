package db

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
)

type FunnelSummary struct {
	TotalApplications     int     `json:"total_applications"`
	Interviewed           int     `json:"interviewed"`
	InterviewRate         float64 `json:"interview_rate"`
	Offered               int     `json:"offered"`
	OfferRateOfTotal      float64 `json:"offer_rate_of_total"`
	OfferRateOfInterviews float64 `json:"offer_rate_of_interviews"`
}

type StatusCount struct {
	Status string `json:"status"`
	Count  int    `json:"count"`
}

type FlowEdge struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Count int    `json:"count"`
}

func GetFunnelSummary(ctx context.Context, db *sql.DB) (FunnelSummary, error) {
	var s FunnelSummary

	// offeredAfterInterview counts the offers that belong to an interviewed application. An offer
	// with no interview (a direct hire) is still an offer, so Offered includes it, but it must stay
	// out of the offer rate of interviews, or that rate could pass 100%.
	var offeredAfterInterview int

	err := db.QueryRowContext(ctx,
		`SELECT
			(SELECT COUNT(*) FROM job_applications),
			(SELECT COUNT(DISTINCT job_application_id) FROM application_events WHERE status = 'interviewing'),
			(SELECT COUNT(DISTINCT job_application_id) FROM application_events WHERE status = 'offer'),
			(SELECT COUNT(DISTINCT o.job_application_id) FROM application_events o
				WHERE o.status = 'offer'
				AND EXISTS (SELECT 1 FROM application_events i
					WHERE i.job_application_id = o.job_application_id AND i.status = 'interviewing'))`,
	).Scan(&s.TotalApplications, &s.Interviewed, &s.Offered, &offeredAfterInterview)
	if err != nil {
		return FunnelSummary{}, fmt.Errorf("querying funnel summary: %w", err)
	}

	// Prevent the zero division eorror
	if s.TotalApplications > 0 {
		s.InterviewRate = float64(s.Interviewed) / float64(s.TotalApplications) * 100
		s.OfferRateOfTotal = float64(s.Offered) / float64(s.TotalApplications) * 100
	}
	if s.Interviewed > 0 {
		s.OfferRateOfInterviews = float64(offeredAfterInterview) / float64(s.Interviewed) * 100
	}

	return s, nil
}

// FlowWaiting is a synthetic stage: where an application that has not ended yet stops. With it
// every application's path ends in exactly one place, so the ends add up to the total.
const FlowWaiting = "waiting"

// flowPath is the route one application takes through the flow chart. statuses are oldest first.
// The steps are applied, an assessment, interviews (one stage, however many rounds) and an offer
// that no interview came after. The path ends at the latest status if that ended the application,
// and at FlowWaiting if it has not. Only the latest status can end it, so histories from before
// the status order was enforced still draw.
func flowPath(statuses []string) []string {
	var assessed, interviewed, offered bool
	for _, status := range statuses {
		switch status {
		case "assessment":
			assessed = true
		case "interviewing":
			interviewed, offered = true, false
		case "offer":
			offered = true
		}
	}

	path := []string{"applied"}
	if assessed {
		path = append(path, "assessment")
	}
	if interviewed {
		path = append(path, "interviewing")
	}
	if offered {
		path = append(path, "offer")
	}

	last := ""
	if len(statuses) > 0 {
		last = statuses[len(statuses)-1]
	}
	switch last {
	case "accepted", "rejected", "withdrawn", "ghosted":
		return append(path, last)
	default:
		return append(path, FlowWaiting)
	}
}

// GetApplicationFlow counts, for each pair of neighbouring stages, the applications that went
// from one to the other. The result is ordered by count, then by name.
func GetApplicationFlow(ctx context.Context, db *sql.DB) ([]FlowEdge, error) {
	rows, err := db.QueryContext(ctx,
		`SELECT job_application_id, status
		 FROM application_events ORDER BY job_application_id, occurred_at, id`)
	if err != nil {
		return nil, fmt.Errorf("querying application flow: %w", err)
	}
	defer rows.Close()

	counts := map[FlowEdge]int{} // keyed by From and To, with Count left 0
	countPath := func(statuses []string) {
		if len(statuses) == 0 {
			return
		}
		path := flowPath(statuses)
		for i := 1; i < len(path); i++ {
			counts[FlowEdge{From: path[i-1], To: path[i]}]++
		}
	}

	var current int64
	var statuses []string
	for rows.Next() {
		var id int64
		var status string
		if err := rows.Scan(&id, &status); err != nil {
			return nil, fmt.Errorf("scanning flow event: %w", err)
		}
		if id != current {
			countPath(statuses)
			current, statuses = id, statuses[:0]
		}
		statuses = append(statuses, status)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating flow events: %w", err)
	}
	countPath(statuses)

	edges := []FlowEdge{}
	for edge, count := range counts {
		edge.Count = count
		edges = append(edges, edge)
	}
	slices.SortFunc(edges, func(a, b FlowEdge) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To))
	})
	return edges, nil
}

func GetStatusBreakdown(ctx context.Context, db *sql.DB) ([]StatusCount, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT current_status, COUNT(*) AS count
		FROM job_application_summary
		WHERE current_status IS NOT NULL
		GROUP BY current_status
		ORDER BY count DESC, current_status
	`)
	if err != nil {
		return nil, fmt.Errorf("querying status breakdown: %w", err)
	}
	defer rows.Close()

	counts := []StatusCount{}
	for rows.Next() {
		var c StatusCount
		if err := rows.Scan(&c.Status, &c.Count); err != nil {
			return nil, fmt.Errorf("scanning status count: %w", err)
		}
		counts = append(counts, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating status counts: %w", err)
	}

	return counts, nil
}
