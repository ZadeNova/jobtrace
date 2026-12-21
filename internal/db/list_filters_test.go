package db

import (
	"slices"
	"testing"
	"time"
)

func ptr[T any](v T) *T { return &v }

func date(year int, month time.Month, day int) *time.Time {
	d := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	return &d
}

// newTestApplication inserts an application and deletes it when the test ends.
func newTestApplication(t *testing.T, company, role string) JobApplication {
	t.Helper()
	app, err := CreateJobApplication(t.Context(), testDB, company, role, nil, nil)
	if err != nil {
		t.Fatalf("CreateJobApplication returned error: %v", err)
	}
	t.Cleanup(func() {
		testDB.Exec(`DELETE FROM job_applications WHERE id = $1`, app.ID)
	})
	return app
}

func setAppliedAt(t *testing.T, id int64, at time.Time) {
	t.Helper()
	if _, err := testDB.Exec(`UPDATE job_applications SET applied_at = $1 WHERE id = $2`, at, id); err != nil {
		t.Fatalf("setting applied_at: %v", err)
	}
}

func addEvent(t *testing.T, appID int64, status string) {
	t.Helper()
	if _, err := CreateApplicationEvent(t.Context(), testDB, appID, status, nil, nil); err != nil {
		t.Fatalf("CreateApplicationEvent(%s, nil) returned error: %v", status, err)
	}
}

func companies(apps []JobApplicationSummary) []string {
	names := make([]string, len(apps))
	for i, a := range apps {
		names[i] = a.Company
	}
	return names
}

// Every filter on its own, then together. The four applications share a company marker so other
// tests' rows never match, and have fixed dates so the date boundaries are exact.
func TestListJobApplications_Filters(t *testing.T) {
	a := newTestApplication(t, "FilterCo Alpha", "Backend Engineer")
	b := newTestApplication(t, "filterco beta", "SRE")
	c := newTestApplication(t, "FilterCo Gamma", "Backend Engineer")
	d := newTestApplication(t, "FilterCo Delta", "Platform SRE")
	setAppliedAt(t, a.ID, *date(2025, time.January, 10))
	setAppliedAt(t, b.ID, *date(2025, time.March, 10))
	setAppliedAt(t, c.ID, *date(2025, time.June, 10))
	setAppliedAt(t, d.ID, *date(2025, time.June, 10)) // same day as c: the newer id comes first
	addEvent(t, b.ID, "rejected")
	addEvent(t, c.ID, "interviewing")

	tests := []struct {
		name   string
		filter JobApplicationFilter
		want   []string
	}{
		{"company marker only, any case", JobApplicationFilter{Company: ptr("FILTERCO")},
			[]string{"FilterCo Delta", "FilterCo Gamma", "filterco beta", "FilterCo Alpha"}},
		{"company is a substring", JobApplicationFilter{Company: ptr("filterco g")},
			[]string{"FilterCo Gamma"}},
		{"role title substring, any case", JobApplicationFilter{Company: ptr("FilterCo"), RoleTitle: ptr("backend")},
			[]string{"FilterCo Gamma", "FilterCo Alpha"}},
		{"status rejected", JobApplicationFilter{Company: ptr("FilterCo"), Status: ptr("rejected")},
			[]string{"filterco beta"}},
		{"status interviewing", JobApplicationFilter{Company: ptr("FilterCo"), Status: ptr("interviewing")},
			[]string{"FilterCo Gamma"}},
		{"status applied means no later event", JobApplicationFilter{Company: ptr("FilterCo"), Status: ptr("applied")},
			[]string{"FilterCo Delta", "FilterCo Alpha"}},
		{"applied after", JobApplicationFilter{Company: ptr("FilterCo"), AppliedAfter: date(2025, time.February, 1)},
			[]string{"FilterCo Delta", "FilterCo Gamma", "filterco beta"}},
		{"applied before", JobApplicationFilter{Company: ptr("FilterCo"), AppliedBefore: date(2025, time.April, 1)},
			[]string{"filterco beta", "FilterCo Alpha"}},
		{"applied after includes its own day", JobApplicationFilter{Company: ptr("FilterCo"), AppliedAfter: date(2025, time.March, 10)},
			[]string{"FilterCo Delta", "FilterCo Gamma", "filterco beta"}},
		{"applied before includes its own day", JobApplicationFilter{Company: ptr("FilterCo"), AppliedBefore: date(2025, time.March, 10)},
			[]string{"filterco beta", "FilterCo Alpha"}},
		{"filters combine with AND", JobApplicationFilter{Company: ptr("FilterCo"), RoleTitle: ptr("backend"), AppliedAfter: date(2025, time.February, 1)},
			[]string{"FilterCo Gamma"}},
		{"nothing matches", JobApplicationFilter{Company: ptr("FilterCo"), RoleTitle: ptr("no such role")},
			[]string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			apps, total, err := ListJobApplications(t.Context(), testDB, tt.filter, 1, 100)
			if err != nil {
				t.Fatalf("ListJobApplications returned error: %v", err)
			}
			if apps == nil {
				t.Error("items is nil, want an empty slice so the JSON is [] and not null")
			}
			if got := companies(apps); !slices.Equal(got, tt.want) {
				t.Errorf("companies = %v, want %v", got, tt.want)
			}
			if total != len(tt.want) {
				t.Errorf("total = %d, want %d", total, len(tt.want))
			}
		})
	}
}

// A search is text to find, not a pattern: % and _ (and the \ that escapes them) must match
// only themselves. Without that, searching "100%" also finds "1000", and "%" finds everything.
func TestListJobApplications_SearchTextIsNotAPattern(t *testing.T) {
	newTestApplication(t, `WildCo 100% Fund`, "Role")
	newTestApplication(t, `WildCo 1000 Fund`, "Role")
	newTestApplication(t, `WildCo a_b`, "Role")
	newTestApplication(t, `WildCo axb`, "Role")
	newTestApplication(t, `WildCo back\slash`, "Role")
	newTestApplication(t, `WildCo backslash`, "Role")
	newTestApplication(t, `WildCo Plain`, `50%_off\ Role`)
	newTestApplication(t, `WildCo Other`, "50xxoff Role")

	tests := []struct {
		name   string
		filter JobApplicationFilter
		want   []string
	}{
		{"percent is literal", JobApplicationFilter{Company: ptr("WildCo 100%")}, []string{"WildCo 100% Fund"}},
		{"a lone percent finds only names that contain one", JobApplicationFilter{Company: ptr("%")}, []string{"WildCo 100% Fund"}},
		{"underscore is literal", JobApplicationFilter{Company: ptr("WildCo a_b")}, []string{"WildCo a_b"}},
		{"backslash is literal", JobApplicationFilter{Company: ptr(`back\slash`)}, []string{`WildCo back\slash`}},
		{"role title is escaped too", JobApplicationFilter{Company: ptr("WildCo"), RoleTitle: ptr(`50%_off\`)}, []string{"WildCo Plain"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			apps, total, err := ListJobApplications(t.Context(), testDB, tt.filter, 1, 100)
			if err != nil {
				t.Fatalf("ListJobApplications returned error: %v", err)
			}
			if got := companies(apps); !slices.Equal(got, tt.want) {
				t.Errorf("companies = %v, want %v", got, tt.want)
			}
			if total != len(tt.want) {
				t.Errorf("total = %d, want %d", total, len(tt.want))
			}
		})
	}
}
