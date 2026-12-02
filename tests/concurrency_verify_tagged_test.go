//go:build concurrencyverify

// Supplemental concurrency verification for ModerationReminderCoalesce.
// It is excluded from the default `go test ./...` run so the shipped suite
// keeps its original fifteen tests; enable it with:
//
//	go test -tags concurrencyverify -race ./tests/ -count=1 -v
package task

import (
	"fmt"
	"math/rand"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-moderation-10"
)

func cvMust(t *testing.T, err error, msg string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", msg, err)
	}
}

func cvSortedUnique(xs []int) bool {
	for i, x := range xs {
		if x <= 0 || (i > 0 && xs[i] <= xs[i-1]) {
			return false
		}
	}
	return true
}

// TestConcurrencyVerifySingleCaseBarrier releases 32 Tick goroutines at once
// against one case whose all four thresholds are crossed, while readers poll
// both query APIs. Every worker must see exactly one reminder carrying the
// full sorted threshold union and the immutable first-generation metadata.
func TestConcurrencyVerifySingleCaseBarrier(t *testing.T) {
	for round := 0; round < 25; round++ {
		m := impl.NewModerationReminderCoalesce()
		cvMust(t, m.SetRoster("r", []string{"alice", "bob"}), "roster")
		cvMust(t, m.RegisterCase("c", []int{10, 30, 60, 120}), "register")

		const workers = 32
		start := make(chan struct{})
		var wg sync.WaitGroup
		results := make([][]impl.Reminder, workers)
		errs := make([]error, workers)
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				<-start
				results[idx], errs[idx] = m.Tick("c", 120, 42)
			}(i)
		}

		stopReaders := make(chan struct{})
		var rwg sync.WaitGroup
		for i := 0; i < 6; i++ {
			rwg.Add(1)
			go func() {
				defer rwg.Done()
				for {
					select {
					case <-stopReaders:
						return
					default:
					}
					_, _ = m.ReminderState("c")
					_, _ = m.CaseState("c")
				}
			}()
		}

		close(start)
		wg.Wait()
		close(stopReaders)
		rwg.Wait()

		for i, err := range errs {
			if err != nil {
				t.Fatalf("round %d worker %d: %v", round, i, err)
			}
		}
		want := []int{10, 30, 60, 120}
		for i, rs := range results {
			if len(rs) != 1 || !reflect.DeepEqual(rs[0].Thresholds, want) {
				t.Fatalf("round %d worker %d got %+v", round, i, rs)
			}
			if rs[0].GeneratedAt != 42 || rs[0].RosterID != "r" ||
				!reflect.DeepEqual(rs[0].RosterMembers, []string{"alice", "bob"}) {
				t.Fatalf("round %d worker %d meta = %+v", round, i, rs[0])
			}
		}
		final, err := m.ReminderState("c")
		cvMust(t, err, "final reminder")
		if !reflect.DeepEqual(final.Thresholds, want) || !cvSortedUnique(final.Thresholds) {
			t.Fatalf("final thresholds = %v", final.Thresholds)
		}
		view, err := m.CaseState("c")
		cvMust(t, err, "final case view")
		if view.Status != impl.CaseOpen || view.ReminderStatus != impl.ReminderPending {
			t.Fatalf("final view = %+v", view)
		}
		if !reflect.DeepEqual(view.RosterMembers, final.RosterMembers) || view.RosterID != final.RosterID {
			t.Fatalf("views disagree on roster: case=%+v reminder=%+v", view, final)
		}
	}
	t.Log("single-case barrier OK: 25 rounds x 32 workers + concurrent readers")
}

// TestConcurrencyVerifyMixedStress mixes Tick/query/Dispatch/Handle/Withdraw
// across twelve cases with a concurrent roster switcher and a continuous
// snapshot/restore loop. Post-run checks verify the uniqueness, ordering and
// roster-consistency invariants that the lock must preserve.
func TestConcurrencyVerifyMixedStress(t *testing.T) {
	m := impl.NewModerationReminderCoalesce()
	cvMust(t, m.SetRoster("roster-0", []string{"member-0", "member-1"}), "initial roster")

	const caseCount = 12
	ids := make([]string, caseCount)
	for i := range ids {
		ids[i] = fmt.Sprintf("stress-%02d", i)
		cvMust(t, m.RegisterCase(ids[i], []int{10, 30, 60, 120}), "register")
	}
	ages := []int{5, 10, 29, 30, 45, 60, 90, 120, 200}

	stop := make(chan struct{})
	var bgWG sync.WaitGroup

	bgWG.Add(1)
	go func() {
		defer bgWG.Done()
		r := rand.New(rand.NewSource(7))
		for {
			select {
			case <-stop:
				return
			default:
			}
			rosterID := fmt.Sprintf("roster-%d", r.Intn(5))
			members := []string{fmt.Sprintf("p%d", r.Intn(1000)), fmt.Sprintf("q%d", r.Intn(1000))}
			_ = m.SetRoster(rosterID, members)
		}
	}()

	bgWG.Add(1)
	go func() {
		defer bgWG.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			data, err := m.Snapshot()
			if err != nil {
				t.Errorf("snapshot during stress: %v", err)
				return
			}
			restored := impl.NewModerationReminderCoalesce()
			if err := restored.Restore(data); err != nil {
				t.Errorf("restore during stress: %v", err)
				return
			}
			for _, id := range ids {
				if _, err := restored.CaseState(id); err != nil {
					t.Errorf("restored case %s: %v", id, err)
					return
				}
			}
		}
	}()

	const workers = 12
	var workerWG sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		workerWG.Add(1)
		go func(seed int) {
			defer workerWG.Done()
			r := rand.New(rand.NewSource(int64(seed*100003 + 99)))
			for i := 0; i < 1500; i++ {
				id := ids[r.Intn(caseCount)]
				switch r.Intn(8) {
				case 0, 1, 2:
					_, _ = m.Tick(id, ages[r.Intn(len(ages))], int64(1000+i))
				case 3:
					_, _ = m.ReminderState(id)
				case 4:
					_, _ = m.CaseState(id)
				case 5:
					_, _ = m.Dispatch(id, int64(2000+i))
				case 6:
					_, _ = m.HandleCase(id, int64(3000+i))
				case 7:
					_, _ = m.Withdraw(id, "stress-manual")
				}
			}
		}(worker)
	}
	workerWG.Wait()
	close(stop)
	bgWG.Wait()

	configured := []int{10, 30, 60, 120}
	for _, id := range ids {
		view, err := m.CaseState(id)
		cvMust(t, err, "stress case view")
		if !reflect.DeepEqual(view.Thresholds, configured) || !cvSortedUnique(view.Thresholds) {
			t.Fatalf("stress case %s thresholds corrupted: %v", id, view.Thresholds)
		}
		rem, err := m.ReminderState(id)
		if err != nil {
			if view.ReminderStatus != impl.ReminderNotTriggered {
				t.Fatalf("stress case %s status %q without reminder", id, view.ReminderStatus)
			}
			continue
		}
		if !cvSortedUnique(rem.Thresholds) {
			t.Fatalf("stress case %s reminder thresholds not sorted/unique: %v", id, rem.Thresholds)
		}
		for _, threshold := range rem.Thresholds {
			known := false
			for _, want := range configured {
				if threshold == want {
					known = true
				}
			}
			if !known {
				t.Fatalf("stress case %s foreign threshold %d", id, threshold)
			}
		}
		if rem.RosterID == "" || len(rem.RosterMembers) == 0 {
			t.Fatalf("stress case %s missing roster snapshot: %+v", id, rem)
		}
		if rem.RosterID != view.RosterID || !reflect.DeepEqual(rem.RosterMembers, view.RosterMembers) {
			t.Fatalf("stress case %s roster mismatch reminder=%+v view=%+v", id, rem, view)
		}
		switch rem.State {
		case impl.ReminderPending:
			if view.Status != impl.CaseOpen {
				t.Fatalf("stress case %s handled but reminder pending", id)
			}
		case impl.ReminderDispatched:
			if rem.DispatchedAt <= 0 {
				t.Fatalf("stress case %s dispatched without timestamp", id)
			}
		case impl.ReminderWithdrawn:
			if rem.Reason == "" {
				t.Fatalf("stress case %s withdrawn without reason", id)
			}
		default:
			t.Fatalf("stress case %s unknown state %q", id, rem.State)
		}
	}
	t.Log("mixed stress OK: 12 cases x 12 workers x 1500 ops + roster switches + snapshots")
}
