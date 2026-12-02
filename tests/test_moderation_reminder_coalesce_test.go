package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-moderation-10"
)

func mustRoster(t *testing.T, m *impl.ModerationReminderCoalesce, rosterID string, members []string) {
	t.Helper()
	if err := m.SetRoster(rosterID, members); err != nil {
		t.Fatalf("set roster %s: %v", rosterID, err)
	}
}

func mustCase(t *testing.T, m *impl.ModerationReminderCoalesce, caseID string, thresholds []int) {
	t.Helper()
	if err := m.RegisterCase(caseID, thresholds); err != nil {
		t.Fatalf("register case %s: %v", caseID, err)
	}
}

func mustTick(t *testing.T, m *impl.ModerationReminderCoalesce, caseID string, age int, now int64) []impl.Reminder {
	t.Helper()
	reminders, err := m.Tick(caseID, age, now)
	if err != nil {
		t.Fatalf("tick %s: %v", caseID, err)
	}
	return reminders
}

func TestSetRosterValidates(t *testing.T) {
	m := impl.NewModerationReminderCoalesce()
	if err := m.SetRoster("", []string{"alice"}); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty roster id: got %v", err)
	}
	if err := m.SetRoster("r1", nil); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty members: got %v", err)
	}
	if err := m.SetRoster("r1", []string{"alice", "alice"}); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("duplicate members: got %v", err)
	}
	mustRoster(t, m, "r1", []string{"alice", "bob"})
	roster, err := m.RosterSnapshot()
	if err != nil {
		t.Fatalf("roster snapshot: %v", err)
	}
	if roster.ID != "r1" || len(roster.Members) != 2 {
		t.Fatalf("roster = %+v", roster)
	}
}

func TestRegisterCaseValidates(t *testing.T) {
	m := impl.NewModerationReminderCoalesce()
	if err := m.RegisterCase("", []int{30}); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty case: got %v", err)
	}
	if err := m.RegisterCase("c1", nil); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty thresholds: got %v", err)
	}
	if err := m.RegisterCase("c1", []int{60, 30}); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("descending thresholds: got %v", err)
	}
	if err := m.RegisterCase("c1", []int{30, 30}); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("duplicate thresholds: got %v", err)
	}
	mustCase(t, m, "c1", []int{30, 60})
	if err := m.RegisterCase("c1", []int{30}); !errors.Is(err, impl.ErrCaseExists) {
		t.Fatalf("duplicate case: got %v", err)
	}
}

func TestTickBelowThresholdProducesNothing(t *testing.T) {
	m := impl.NewModerationReminderCoalesce()
	mustRoster(t, m, "r1", []string{"alice"})
	mustCase(t, m, "c1", []int{30})
	reminders := mustTick(t, m, "c1", 10, 100)
	if len(reminders) != 0 {
		t.Fatalf("reminders below threshold = %d, want 0", len(reminders))
	}
	if _, err := m.ReminderState("c1"); !errors.Is(err, impl.ErrReminderNotFound) {
		t.Fatalf("reminder state: got %v", err)
	}
}

func TestTickGeneratesSingleReminder(t *testing.T) {
	m := impl.NewModerationReminderCoalesce()
	mustRoster(t, m, "r1", []string{"alice"})
	mustCase(t, m, "c1", []int{30})
	reminders := mustTick(t, m, "c1", 30, 100)
	if len(reminders) != 1 {
		t.Fatalf("reminders = %d, want 1", len(reminders))
	}
	rem := reminders[0]
	if rem.CaseID != "c1" || rem.State != impl.ReminderPending || rem.RosterID != "r1" {
		t.Fatalf("reminder = %+v", rem)
	}
	if !reflect.DeepEqual(rem.Thresholds, []int{30}) {
		t.Fatalf("thresholds = %v, want [30]", rem.Thresholds)
	}
	if rem.GeneratedAt != 100 {
		t.Fatalf("generated at = %d, want 100", rem.GeneratedAt)
	}
}

func TestRepeatedTickDoesNotDuplicate(t *testing.T) {
	m := impl.NewModerationReminderCoalesce()
	mustRoster(t, m, "r1", []string{"alice"})
	mustCase(t, m, "c1", []int{30})
	mustTick(t, m, "c1", 30, 100)
	again := mustTick(t, m, "c1", 45, 200)
	if len(again) != 1 {
		t.Fatalf("second tick reminders = %d, want 1", len(again))
	}
	state, err := m.ReminderState("c1")
	if err != nil {
		t.Fatalf("reminder state: %v", err)
	}
	if !reflect.DeepEqual(state.Thresholds, []int{30}) {
		t.Fatalf("thresholds = %v, want [30]", state.Thresholds)
	}
	if state.GeneratedAt != 100 {
		t.Fatalf("generated at = %d, want 100", state.GeneratedAt)
	}
}

func TestCoalesceAcrossThresholds(t *testing.T) {
	m := impl.NewModerationReminderCoalesce()
	mustRoster(t, m, "r1", []string{"alice"})
	mustCase(t, m, "c1", []int{30, 60, 90})
	first := mustTick(t, m, "c1", 65, 100)
	if len(first) != 1 || !reflect.DeepEqual(first[0].Thresholds, []int{30, 60}) {
		t.Fatalf("first tick = %+v, want thresholds [30 60]", first)
	}
	second := mustTick(t, m, "c1", 95, 200)
	if len(second) != 1 {
		t.Fatalf("second tick reminders = %d, want 1", len(second))
	}
	if !reflect.DeepEqual(second[0].Thresholds, []int{30, 60, 90}) {
		t.Fatalf("thresholds = %v, want [30 60 90]", second[0].Thresholds)
	}
	if second[0].GeneratedAt != 100 {
		t.Fatalf("generated at = %d, want first generation time 100", second[0].GeneratedAt)
	}
}

func TestReminderDoesNotChangeCaseState(t *testing.T) {
	m := impl.NewModerationReminderCoalesce()
	mustRoster(t, m, "r1", []string{"alice"})
	mustCase(t, m, "c1", []int{30})
	mustTick(t, m, "c1", 30, 100)
	before, err := m.CaseState("c1")
	if err != nil {
		t.Fatalf("case state: %v", err)
	}
	if before.Status != impl.CaseOpen {
		t.Fatalf("status = %q, want open", before.Status)
	}
	if _, err := m.Dispatch("c1", 200); err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	after, err := m.CaseState("c1")
	if err != nil {
		t.Fatalf("case state: %v", err)
	}
	if after.Status != impl.CaseOpen {
		t.Fatalf("reminder changed case status to %q", after.Status)
	}
	if after.ReminderStatus != impl.ReminderDispatched {
		t.Fatalf("reminder status = %q, want dispatched", after.ReminderStatus)
	}
}

func TestWithdrawBeforeDispatch(t *testing.T) {
	m := impl.NewModerationReminderCoalesce()
	mustRoster(t, m, "r1", []string{"alice"})
	mustCase(t, m, "c1", []int{30})
	mustTick(t, m, "c1", 30, 100)
	rem, err := m.Withdraw("c1", "false-positive")
	if err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	if rem.State != impl.ReminderWithdrawn || rem.Reason != "false-positive" {
		t.Fatalf("withdrawn reminder = %+v", rem)
	}
	if _, err := m.Dispatch("c1", 200); !errors.Is(err, impl.ErrReminderWithdrawn) {
		t.Fatalf("dispatch withdrawn: got %v", err)
	}
}

func TestHandleCaseWithdrawsPendingReminder(t *testing.T) {
	m := impl.NewModerationReminderCoalesce()
	mustRoster(t, m, "r1", []string{"alice"})
	mustCase(t, m, "c1", []int{30})
	mustTick(t, m, "c1", 30, 100)
	result, err := m.HandleCase("c1", 200)
	if err != nil {
		t.Fatalf("handle case: %v", err)
	}
	if !result.Withdrawn || result.Reason != impl.ReasonCaseHandled {
		t.Fatalf("handle result = %+v, want withdrawal for case-handled", result)
	}
	view, err := m.CaseState("c1")
	if err != nil {
		t.Fatalf("case state: %v", err)
	}
	if view.Status != impl.CaseHandled {
		t.Fatalf("case status = %q, want handled", view.Status)
	}
	if view.ReminderStatus != impl.ReminderWithdrawn {
		t.Fatalf("reminder status = %q, want withdrawn", view.ReminderStatus)
	}
}

func TestDispatchUsesGenerationRoster(t *testing.T) {
	m := impl.NewModerationReminderCoalesce()
	mustRoster(t, m, "r1", []string{"alice"})
	mustCase(t, m, "c1", []int{30})
	mustTick(t, m, "c1", 30, 100)
	mustRoster(t, m, "r2", []string{"bob"})
	rem, err := m.Dispatch("c1", 200)
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if rem.RosterID != "r1" {
		t.Fatalf("dispatch roster = %q, want r1", rem.RosterID)
	}
	if rem.State != impl.ReminderDispatched {
		t.Fatalf("dispatched reminder = %+v", rem)
	}
}

func TestDispatchTwiceRejected(t *testing.T) {
	m := impl.NewModerationReminderCoalesce()
	mustRoster(t, m, "r1", []string{"alice"})
	mustCase(t, m, "c1", []int{30})
	mustTick(t, m, "c1", 30, 100)
	if _, err := m.Dispatch("c1", 200); err != nil {
		t.Fatalf("first dispatch: %v", err)
	}
	if _, err := m.Dispatch("c1", 300); !errors.Is(err, impl.ErrReminderDispatched) {
		t.Fatalf("second dispatch: got %v", err)
	}
}

func TestSnapshotRestoreKeepsReminders(t *testing.T) {
	m := impl.NewModerationReminderCoalesce()
	mustRoster(t, m, "r1", []string{"alice", "bob"})
	mustCase(t, m, "c1", []int{30})
	mustTick(t, m, "c1", 30, 100)
	if _, err := m.Dispatch("c1", 200); err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := impl.NewModerationReminderCoalesce()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	rem, err := restored.ReminderState("c1")
	if err != nil {
		t.Fatalf("restored reminder: %v", err)
	}
	if rem.State != impl.ReminderDispatched || rem.RosterID != "r1" {
		t.Fatalf("restored reminder = %+v", rem)
	}
	view, err := restored.CaseState("c1")
	if err != nil {
		t.Fatalf("restored case: %v", err)
	}
	if view.Status != impl.CaseOpen || view.ReminderStatus != impl.ReminderDispatched {
		t.Fatalf("restored case view = %+v", view)
	}
}

func TestConcurrentTickSingleReminder(t *testing.T) {
	m := impl.NewModerationReminderCoalesce()
	mustRoster(t, m, "r1", []string{"alice"})
	mustCase(t, m, "c1", []int{30})
	const workers = 8
	counts := make([]int, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			reminders, err := m.Tick("c1", 40, 100)
			if err != nil {
				errs[idx] = err
				return
			}
			counts[idx] = len(reminders)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d: %v", i, err)
		}
	}
	for i, count := range counts {
		if count != 1 {
			t.Fatalf("worker %d saw %d reminders, want 1", i, count)
		}
	}
	state, err := m.ReminderState("c1")
	if err != nil {
		t.Fatalf("reminder state: %v", err)
	}
	if !reflect.DeepEqual(state.Thresholds, []int{30}) {
		t.Fatalf("thresholds = %v, want [30]", state.Thresholds)
	}
}

func TestDispatchWithoutReminderFails(t *testing.T) {
	m := impl.NewModerationReminderCoalesce()
	mustRoster(t, m, "r1", []string{"alice"})
	mustCase(t, m, "c1", []int{30})
	if _, err := m.Dispatch("c1", 100); !errors.Is(err, impl.ErrReminderNotFound) {
		t.Fatalf("dispatch without reminder: got %v", err)
	}
	if _, err := m.Withdraw("c1", "no-reminder"); !errors.Is(err, impl.ErrReminderNotFound) {
		t.Fatalf("withdraw without reminder: got %v", err)
	}
}

func TestUnknownCaseErrors(t *testing.T) {
	m := impl.NewModerationReminderCoalesce()
	mustRoster(t, m, "r1", []string{"alice"})
	if _, err := m.Tick("nope", 10, 100); !errors.Is(err, impl.ErrCaseNotFound) {
		t.Fatalf("tick unknown case: got %v", err)
	}
	if _, err := m.CaseState("nope"); !errors.Is(err, impl.ErrCaseNotFound) {
		t.Fatalf("case state unknown: got %v", err)
	}
	if _, err := m.ReminderState("nope"); !errors.Is(err, impl.ErrCaseNotFound) {
		t.Fatalf("reminder state unknown: got %v", err)
	}
	if _, err := m.HandleCase("nope", 100); !errors.Is(err, impl.ErrCaseNotFound) {
		t.Fatalf("handle unknown case: got %v", err)
	}
}
