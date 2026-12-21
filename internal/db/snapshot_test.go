package db

import (
	"sync"
	"testing"
)

// The reads that make up one answer must come from one snapshot. Nothing here can hold a write
// between two statements, so these tests run writers flat out while a reader checks that its
// answer is consistent. With each statement on its own snapshot a mismatch shows up within a
// few hundred reads; in one transaction it never can.
const snapshotReads = 1500

// runWithWriters runs writer in a few goroutines until check has finished.
func runWithWriters(t *testing.T, writers int, writer func(stop <-chan struct{}), check func()) {
	t.Helper()
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			writer(stop)
		}()
	}
	// Deferred, so the writers are also stopped when check ends the test with t.Fatalf.
	defer func() {
		close(stop)
		wg.Wait()
	}()
	check()
}

// While applications are being created and deleted, the total must always equal the number of
// rows returned. The page size is larger than the most rows that can exist at once.
func TestListJobApplications_TotalMatchesRowsDuringWrites(t *testing.T) {
	const marker = "SnapshotListCo"
	ctx := t.Context()

	writer := func(stop <-chan struct{}) {
		for {
			select {
			case <-stop:
				return
			default:
			}
			app, err := CreateJobApplication(ctx, testDB, marker, "Role", nil, nil)
			if err != nil {
				t.Errorf("CreateJobApplication returned error: %v", err)
				return
			}
			if err := DeleteJobApplication(ctx, testDB, app.ID); err != nil {
				t.Errorf("DeleteJobApplication returned error: %v", err)
				return
			}
		}
	}

	runWithWriters(t, 4, writer, func() {
		for i := 0; i < snapshotReads; i++ {
			apps, total, err := ListJobApplications(ctx, testDB, JobApplicationFilter{Company: ptr(marker)}, 1, 100)
			if err != nil {
				t.Fatalf("ListJobApplications returned error: %v", err)
			}
			if total != len(apps) {
				t.Fatalf("read %d: total is %d but %d rows came back", i, total, len(apps))
			}
		}
	})
}

// While events are being added and removed, the current status in the header must always be the
// status of the last event in the timeline.
func TestGetJobApplication_HeaderMatchesTimelineDuringWrites(t *testing.T) {
	app := newTestApplication(t, "SnapshotDetailCo", "Role")
	ctx := t.Context()

	writer := func(stop <-chan struct{}) {
		for {
			select {
			case <-stop:
				return
			default:
			}
			if _, err := CreateApplicationEvent(ctx, testDB, app.ID, "rejected", nil, nil); err != nil {
				t.Errorf("CreateApplicationEvent returned error: %v", err)
				return
			}
			if err := DeleteApplicationEvent(ctx, testDB, app.ID, latestEventID(t, app.ID)); err != nil {
				t.Errorf("DeleteApplicationEvent returned error: %v", err)
				return
			}
		}
	}

	runWithWriters(t, 1, writer, func() {
		for i := 0; i < snapshotReads; i++ {
			detail, err := GetJobApplication(ctx, testDB, app.ID)
			if err != nil {
				t.Fatalf("GetJobApplication returned error: %v", err)
			}
			if len(detail.Events) == 0 || detail.CurrentStatus == nil {
				t.Fatalf("read %d: no events or no current status", i)
			}
			last := detail.Events[len(detail.Events)-1]
			if *detail.CurrentStatus != last.Status {
				t.Fatalf("read %d: header says %q but the last event is %q", i, *detail.CurrentStatus, last.Status)
			}
		}
	})
}

func latestEventID(t *testing.T, appID int64) int64 {
	t.Helper()
	var id int64
	err := testDB.QueryRowContext(t.Context(),
		`SELECT id FROM application_events WHERE job_application_id = $1 ORDER BY occurred_at DESC, id DESC LIMIT 1`, appID,
	).Scan(&id)
	if err != nil {
		t.Errorf("finding the latest event: %v", err)
	}
	return id
}
