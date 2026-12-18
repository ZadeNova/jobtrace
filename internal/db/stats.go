package db

import (
	"context"
	"database/sql"
	"fmt"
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

// FlowNoUpdateYet is a synthetic stage: applications whose only event is the initial
// "applied" one. Without it they have no consecutive event pair, so they would be missing
// from the flow and the "applied" node would not add up to the total.
const FlowNoUpdateYet = "no_update_yet"

func GetApplicationFlow(ctx context.Context, db *sql.DB) ([]FlowEdge, error) {
	rows, err := db.QueryContext(ctx, `
		WITH labeled_events AS (
			SELECT
				id,
				job_application_id,
				occurred_at,
				CASE
					WHEN status = 'interviewing' THEN 'interviewing_round_' || round_number
					ELSE status
				END AS stage
			FROM application_events
		)
		SELECT from_stage, to_stage, count
		FROM (
			SELECT from_stage, to_stage, COUNT(*) AS count
			FROM (
				SELECT
					LAG(stage) OVER (PARTITION BY job_application_id ORDER BY occurred_at, id) AS from_stage,
					stage AS to_stage
				FROM labeled_events
			) transitions
			WHERE from_stage IS NOT NULL
			GROUP BY from_stage, to_stage

			UNION ALL

			SELECT 'applied', $1, COUNT(*)
			FROM job_applications ja
			WHERE (SELECT COUNT(*) FROM application_events ae WHERE ae.job_application_id = ja.id) = 1
			HAVING COUNT(*) > 0
		) edges
		ORDER BY count DESC, from_stage, to_stage
	`, FlowNoUpdateYet)
	if err != nil {
		return nil, fmt.Errorf("querying application flow: %w", err)
	}
	defer rows.Close()

	edges := []FlowEdge{}
	for rows.Next() {
		var e FlowEdge
		if err := rows.Scan(&e.From, &e.To, &e.Count); err != nil {
			return nil, fmt.Errorf("scanning flow edge: %w", err)
		}
		edges = append(edges, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating flow edges: %w", err)
	}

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
