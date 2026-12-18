package db

import (
	"math"
	"testing"
)

func clearApplications(t *testing.T) {
	t.Helper()
	if _, err := testDB.Exec(`DELETE FROM job_applications`); err != nil {
		t.Fatalf("clearing applications: %v", err)
	}
}

func sameFloat(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// With nothing in the database every rate is 0, not a division by zero (NaN does not encode as JSON).
func TestGetFunnelSummary_Empty(t *testing.T) {
	clearApplications(t)

	got, err := GetFunnelSummary(t.Context(), testDB)
	if err != nil {
		t.Fatalf("GetFunnelSummary returned error: %v", err)
	}
	if got != (FunnelSummary{}) {
		t.Errorf("summary = %+v, want all zeros", got)
	}
}

// Exact numbers, which the before/after style of the other stats tests cannot give for a rate.
func TestGetFunnelSummary(t *testing.T) {
	clearApplications(t)

	newTestApplication(t, "Funnel Waiting", "Role") // applied only
	twoRounds := newTestApplication(t, "Funnel Two Rounds", "Role")
	addEvent(t, twoRounds.ID, "interviewing")
	addEvent(t, twoRounds.ID, "interviewing") // a second round must not count the application twice
	offered := newTestApplication(t, "Funnel Offered", "Role")
	addEvent(t, offered.ID, "interviewing")
	addEvent(t, offered.ID, "offer")
	rejected := newTestApplication(t, "Funnel Rejected", "Role")
	addEvent(t, rejected.ID, "rejected")

	got, err := GetFunnelSummary(t.Context(), testDB)
	if err != nil {
		t.Fatalf("GetFunnelSummary returned error: %v", err)
	}

	if got.TotalApplications != 4 || got.Interviewed != 2 || got.Offered != 1 {
		t.Errorf("counts = total %d, interviewed %d, offered %d, want 4, 2, 1",
			got.TotalApplications, got.Interviewed, got.Offered)
	}
	if !sameFloat(got.InterviewRate, 50) {
		t.Errorf("InterviewRate = %v, want 50", got.InterviewRate)
	}
	if !sameFloat(got.OfferRateOfTotal, 25) {
		t.Errorf("OfferRateOfTotal = %v, want 25", got.OfferRateOfTotal)
	}
	if !sameFloat(got.OfferRateOfInterviews, 50) {
		t.Errorf("OfferRateOfInterviews = %v, want 50", got.OfferRateOfInterviews)
	}
}

// Applications exist but nobody has been interviewed: the interview-based rate stays 0.
func TestGetFunnelSummary_NoInterviews(t *testing.T) {
	clearApplications(t)
	newTestApplication(t, "Funnel Solo", "Role")

	got, err := GetFunnelSummary(t.Context(), testDB)
	if err != nil {
		t.Fatalf("GetFunnelSummary returned error: %v", err)
	}
	if got.TotalApplications != 1 || got.Interviewed != 0 || got.OfferRateOfInterviews != 0 || got.InterviewRate != 0 {
		t.Errorf("summary = %+v, want 1 application and zero rates", got)
	}
}

// An offer that did not come after an interview (a direct hire, or an offer logged without an
// "interviewing" event) is still an offer, but it must not count toward "of the interviews, how many
// became offers", or that rate passes 100%.
func TestGetFunnelSummary_OfferWithoutInterview(t *testing.T) {
	clearApplications(t)

	interviewedAndOffered := newTestApplication(t, "Funnel Both", "Role")
	addEvent(t, interviewedAndOffered.ID, "interviewing")
	addEvent(t, interviewedAndOffered.ID, "offer")
	interviewedOnly := newTestApplication(t, "Funnel Interview Only", "Role")
	addEvent(t, interviewedOnly.ID, "interviewing")
	for _, name := range []string{"Funnel Direct One", "Funnel Direct Two"} {
		direct := newTestApplication(t, name, "Role")
		addEvent(t, direct.ID, "offer")
	}

	got, err := GetFunnelSummary(t.Context(), testDB)
	if err != nil {
		t.Fatalf("GetFunnelSummary returned error: %v", err)
	}

	// All three offers are offers: the Overview page's "Offers" figure and the rate of all
	// applications are about them.
	if got.TotalApplications != 4 || got.Interviewed != 2 || got.Offered != 3 {
		t.Errorf("counts = total %d, interviewed %d, offered %d, want 4, 2, 3",
			got.TotalApplications, got.Interviewed, got.Offered)
	}
	if !sameFloat(got.OfferRateOfTotal, 75) {
		t.Errorf("OfferRateOfTotal = %v, want 75", got.OfferRateOfTotal)
	}
	// Of the two interviewed applications, one got an offer.
	if !sameFloat(got.OfferRateOfInterviews, 50) {
		t.Errorf("OfferRateOfInterviews = %v, want 50", got.OfferRateOfInterviews)
	}
}
