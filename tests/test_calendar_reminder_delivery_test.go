package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch56-go-app-calendar-09"
)

var calBase = time.Date(2026, 6, 8, 8, 0, 0, 0, time.UTC)

func mustLedger(t *testing.T, maxAttempts int) *impl.CalendarReminderDeliveryLedger {
	t.Helper()
	ledger, err := impl.NewCalendarReminderDeliveryLedger(maxAttempts)
	if err != nil {
		t.Fatalf("NewCalendarReminderDeliveryLedger failed: %v", err)
	}
	if ledger == nil {
		t.Fatal("NewCalendarReminderDeliveryLedger returned nil")
	}
	return ledger
}

func mustPlan(t *testing.T, ledger *impl.CalendarReminderDeliveryLedger, eventID string, occurrence time.Time, lead time.Duration, recipients []string) []impl.Reminder {
	t.Helper()
	reminders, err := ledger.PlanReminders(eventID, occurrence, lead, recipients)
	if err != nil {
		t.Fatalf("PlanReminders(%s) failed: %v", eventID, err)
	}
	return reminders
}

func TestPlanCreatesKeyPerRecipient(t *testing.T) {
	ledger := mustLedger(t, 3)
	occurrence := calBase.Add(time.Hour)
	reminders := mustPlan(t, ledger, "evt-1", occurrence, 10*time.Minute, []string{"alice", "bob", "carol"})
	if len(reminders) != 3 {
		t.Fatalf("reminder count = %d, want 3", len(reminders))
	}
	seen := make(map[string]bool, len(reminders))
	for _, reminder := range reminders {
		if reminder.Key == "" {
			t.Fatalf("reminder has no key: %+v", reminder)
		}
		if seen[reminder.Key] {
			t.Fatalf("duplicate reminder key %q", reminder.Key)
		}
		seen[reminder.Key] = true
		if reminder.State != impl.ReminderPending {
			t.Fatalf("planned state = %q, want pending", reminder.State)
		}
		if !reminder.FireAt.Equal(occurrence.Add(-10 * time.Minute)) {
			t.Fatalf("fire time = %s, want %s", reminder.FireAt, occurrence.Add(-10*time.Minute))
		}
		parts, err := ledger.ExplainKey(reminder.Key)
		if err != nil {
			t.Fatalf("ExplainKey failed: %v", err)
		}
		if parts.EventID != "evt-1" || !parts.Occurrence.Equal(occurrence) || parts.Lead != 10*time.Minute {
			t.Fatalf("key parts = %+v, want evt-1 at %s with 10m lead", parts, occurrence)
		}
	}
}

func TestPlanIsIdempotentForSameEvent(t *testing.T) {
	ledger := mustLedger(t, 3)
	occurrence := calBase.Add(time.Hour)
	first := mustPlan(t, ledger, "evt-1", occurrence, 10*time.Minute, []string{"alice", "bob", "carol"})
	second := mustPlan(t, ledger, "evt-1", occurrence, 10*time.Minute, []string{"alice", "bob", "carol"})
	if len(first) != len(second) {
		t.Fatalf("replan count = %d, want %d", len(second), len(first))
	}
	keys := make(map[string]bool, len(first))
	for _, reminder := range first {
		keys[reminder.Key] = true
	}
	for _, reminder := range second {
		if !keys[reminder.Key] {
			t.Fatalf("replan produced a new key %q", reminder.Key)
		}
	}
	if got := len(ledger.Reminders("evt-1")); got != 3 {
		t.Fatalf("stored reminder count = %d, want 3", got)
	}
}

func TestPlanRejectsEmptyRecipient(t *testing.T) {
	ledger := mustLedger(t, 3)
	if _, err := ledger.PlanReminders("evt-1", calBase.Add(time.Hour), 10*time.Minute, []string{"alice", ""}); !errors.Is(err, impl.ErrInvalidRecipient) {
		t.Fatalf("empty recipient error = %v, want ErrInvalidRecipient", err)
	}
}

func TestPlanRejectsNegativeLead(t *testing.T) {
	ledger := mustLedger(t, 3)
	if _, err := ledger.PlanReminders("evt-1", calBase.Add(time.Hour), -time.Minute, []string{"alice"}); !errors.Is(err, impl.ErrInvalidLead) {
		t.Fatalf("negative lead error = %v, want ErrInvalidLead", err)
	}
}

func TestExplainKeyUnknownReminder(t *testing.T) {
	ledger := mustLedger(t, 3)
	if _, err := ledger.ExplainKey("missing-key"); !errors.Is(err, impl.ErrReminderNotFound) {
		t.Fatalf("ExplainKey(missing) error = %v, want ErrReminderNotFound", err)
	}
}

func TestFireAndAckDeliversOnce(t *testing.T) {
	ledger := mustLedger(t, 3)
	reminders := mustPlan(t, ledger, "evt-1", calBase.Add(time.Hour), 10*time.Minute, []string{"alice"})
	key := reminders[0].Key
	outcome, err := ledger.FireReminder(key, calBase.Add(50*time.Minute))
	if err != nil {
		t.Fatalf("FireReminder failed: %v", err)
	}
	if outcome.State != impl.ReminderDelivering || outcome.Attempts != 1 {
		t.Fatalf("fire outcome = %+v, want delivering attempt 1", outcome)
	}
	acked, err := ledger.AckReminder(key, calBase.Add(51*time.Minute))
	if err != nil {
		t.Fatalf("AckReminder failed: %v", err)
	}
	if !acked.Delivered || acked.State != impl.ReminderDelivered {
		t.Fatalf("ack outcome = %+v, want delivered", acked)
	}
	if got := ledger.DeliveryCount(); got != 1 {
		t.Fatalf("delivery count = %d, want 1", got)
	}
	if state, ok := ledger.GetDeliveryState(key); !ok || state != impl.ReminderDelivered {
		t.Fatalf("delivery state = %q, %v; want delivered", state, ok)
	}
}

func TestFireDeliveredKeyIsDuplicate(t *testing.T) {
	ledger := mustLedger(t, 3)
	reminders := mustPlan(t, ledger, "evt-1", calBase.Add(time.Hour), 10*time.Minute, []string{"alice"})
	key := reminders[0].Key
	if _, err := ledger.FireReminder(key, calBase.Add(50*time.Minute)); err != nil {
		t.Fatalf("first fire failed: %v", err)
	}
	if _, err := ledger.AckReminder(key, calBase.Add(51*time.Minute)); err != nil {
		t.Fatalf("ack failed: %v", err)
	}
	replay, err := ledger.FireReminder(key, calBase.Add(52*time.Minute))
	if err != nil {
		t.Fatalf("replayed fire failed: %v", err)
	}
	if !replay.Duplicate || replay.Delivered {
		t.Fatalf("replayed fire outcome = %+v, want duplicate without delivery", replay)
	}
	if got := ledger.DeliveryCount(); got != 1 {
		t.Fatalf("delivery count after replay = %d, want 1", got)
	}
	if got := ledger.Duplicates(key); got != 1 {
		t.Fatalf("duplicate count = %d, want 1", got)
	}
}

func TestAckRequiresDelivering(t *testing.T) {
	ledger := mustLedger(t, 3)
	reminders := mustPlan(t, ledger, "evt-1", calBase.Add(time.Hour), 10*time.Minute, []string{"alice"})
	if _, err := ledger.AckReminder(reminders[0].Key, calBase.Add(50*time.Minute)); !errors.Is(err, impl.ErrNotDelivering) {
		t.Fatalf("Ack before fire error = %v, want ErrNotDelivering", err)
	}
}

func TestFireBeforeDueTimeRejected(t *testing.T) {
	ledger := mustLedger(t, 3)
	reminders := mustPlan(t, ledger, "evt-1", calBase.Add(time.Hour), 10*time.Minute, []string{"alice"})
	if _, err := ledger.FireReminder(reminders[0].Key, calBase.Add(49*time.Minute)); !errors.Is(err, impl.ErrNotDue) {
		t.Fatalf("early fire error = %v, want ErrNotDue", err)
	}
}

func TestFailAllowsRetryWithinWindow(t *testing.T) {
	ledger := mustLedger(t, 3)
	reminders := mustPlan(t, ledger, "evt-1", calBase.Add(time.Hour), 10*time.Minute, []string{"alice"})
	key := reminders[0].Key
	if _, err := ledger.FireReminder(key, calBase.Add(50*time.Minute)); err != nil {
		t.Fatalf("first fire failed: %v", err)
	}
	failed, err := ledger.FailReminder(key, "smtp unavailable", calBase.Add(51*time.Minute))
	if err != nil {
		t.Fatalf("FailReminder failed: %v", err)
	}
	if failed.State != impl.ReminderPending || failed.Attempts != 1 {
		t.Fatalf("failed outcome = %+v, want pending attempt 1", failed)
	}
	if _, err := ledger.FireReminder(key, calBase.Add(55*time.Minute)); err != nil {
		t.Fatalf("retry fire failed: %v", err)
	}
	final, err := ledger.AckReminder(key, calBase.Add(56*time.Minute))
	if err != nil {
		t.Fatalf("retry ack failed: %v", err)
	}
	if !final.Delivered || final.Attempts != 2 {
		t.Fatalf("retry outcome = %+v, want delivered on attempt 2", final)
	}
	if got := ledger.DeliveryCount(); got != 1 {
		t.Fatalf("delivery count = %d, want 1", got)
	}
}

func TestFailBeyondAttemptsVoids(t *testing.T) {
	ledger := mustLedger(t, 2)
	reminders := mustPlan(t, ledger, "evt-1", calBase.Add(time.Hour), 10*time.Minute, []string{"alice"})
	key := reminders[0].Key
	if _, err := ledger.FireReminder(key, calBase.Add(50*time.Minute)); err != nil {
		t.Fatalf("first fire failed: %v", err)
	}
	if _, err := ledger.FailReminder(key, "timeout", calBase.Add(51*time.Minute)); err != nil {
		t.Fatalf("first failure failed: %v", err)
	}
	if _, err := ledger.FireReminder(key, calBase.Add(55*time.Minute)); err != nil {
		t.Fatalf("second fire failed: %v", err)
	}
	exhausted, err := ledger.FailReminder(key, "timeout", calBase.Add(56*time.Minute))
	if err != nil {
		t.Fatalf("second failure failed: %v", err)
	}
	if exhausted.State != impl.ReminderVoided || exhausted.Reason == "" {
		t.Fatalf("exhausted outcome = %+v, want voided with a reason", exhausted)
	}
	stored, ok := ledger.Reminder(key)
	if !ok || stored.State != impl.ReminderVoided || stored.Reason == "" {
		t.Fatalf("stored reminder = %+v, %v; want voided with a reason", stored, ok)
	}
	if _, err := ledger.FireReminder(key, calBase.Add(57*time.Minute)); !errors.Is(err, impl.ErrReminderVoided) {
		t.Fatalf("fire on voided reminder error = %v, want ErrReminderVoided", err)
	}
}

func TestCancelVoidsPendingOnly(t *testing.T) {
	ledger := mustLedger(t, 3)
	reminders := mustPlan(t, ledger, "evt-1", calBase.Add(time.Hour), 10*time.Minute, []string{"alice", "bob", "carol"})
	deliveredKey := reminders[0].Key
	if _, err := ledger.FireReminder(deliveredKey, calBase.Add(50*time.Minute)); err != nil {
		t.Fatalf("fire failed: %v", err)
	}
	if _, err := ledger.AckReminder(deliveredKey, calBase.Add(51*time.Minute)); err != nil {
		t.Fatalf("ack failed: %v", err)
	}
	cancelled, err := ledger.CancelReminders("evt-1")
	if err != nil {
		t.Fatalf("CancelReminders failed: %v", err)
	}
	if cancelled != 2 {
		t.Fatalf("cancelled count = %d, want 2", cancelled)
	}
	for _, reminder := range ledger.Reminders("evt-1") {
		if reminder.Key == deliveredKey {
			if reminder.State != impl.ReminderDelivered {
				t.Fatalf("delivered reminder state = %q, want delivered", reminder.State)
			}
			continue
		}
		if reminder.State != impl.ReminderVoided {
			t.Fatalf("cancelled reminder state = %q, want voided", reminder.State)
		}
	}
	if got := ledger.DeliveryCount(); got != 1 {
		t.Fatalf("delivery count = %d, want 1", got)
	}
	again, err := ledger.CancelReminders("evt-1")
	if err != nil {
		t.Fatalf("second CancelReminders failed: %v", err)
	}
	if again != 0 {
		t.Fatalf("second cancelled count = %d, want 0", again)
	}
}

func TestRescheduleVoidsOldAndPlansNew(t *testing.T) {
	ledger := mustLedger(t, 3)
	original := calBase.Add(time.Hour)
	reminders := mustPlan(t, ledger, "evt-1", original, 10*time.Minute, []string{"alice", "bob"})
	rescheduled, err := ledger.RescheduleReminders("evt-1", calBase.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("RescheduleReminders failed: %v", err)
	}
	if len(rescheduled) != 2 {
		t.Fatalf("rescheduled count = %d, want 2", len(rescheduled))
	}
	oldKeys := make(map[string]bool, len(reminders))
	for _, reminder := range reminders {
		oldKeys[reminder.Key] = true
		stored, ok := ledger.Reminder(reminder.Key)
		if !ok || stored.State != impl.ReminderVoided {
			t.Fatalf("old reminder = %+v, %v; want voided", stored, ok)
		}
	}
	for _, reminder := range rescheduled {
		if oldKeys[reminder.Key] {
			t.Fatalf("reschedule kept old key %q", reminder.Key)
		}
		if reminder.State != impl.ReminderPending {
			t.Fatalf("new reminder state = %q, want pending", reminder.State)
		}
		if !reminder.FireAt.Equal(calBase.Add(110 * time.Minute)) {
			t.Fatalf("new fire time = %s, want %s", reminder.FireAt, calBase.Add(110*time.Minute))
		}
	}
	if got := len(ledger.ListDue(calBase.Add(time.Hour))); got != 0 {
		t.Fatalf("due count after reschedule = %d, want 0", got)
	}
}

func TestListDueFiltersByFireAt(t *testing.T) {
	ledger := mustLedger(t, 3)
	mustPlan(t, ledger, "evt-early", calBase.Add(time.Hour), 30*time.Minute, []string{"alice", "bob"})
	mustPlan(t, ledger, "evt-late", calBase.Add(time.Hour), 10*time.Minute, []string{"carol"})
	early := ledger.ListDue(calBase.Add(40 * time.Minute))
	if len(early) != 2 {
		t.Fatalf("due count at 40m = %d, want 2", len(early))
	}
	for _, reminder := range early {
		if reminder.EventID != "evt-early" {
			t.Fatalf("unexpected due reminder for %s", reminder.EventID)
		}
	}
	all := ledger.ListDue(calBase.Add(55 * time.Minute))
	if len(all) != 3 {
		t.Fatalf("due count at 55m = %d, want 3", len(all))
	}
	for i := 1; i < len(all); i++ {
		if all[i].FireAt.Before(all[i-1].FireAt) {
			t.Fatalf("due list is not ordered by fire time: %+v", all)
		}
	}
}

func TestConcurrentAckSingleDelivery(t *testing.T) {
	ledger := mustLedger(t, 3)
	reminders := mustPlan(t, ledger, "evt-1", calBase.Add(time.Hour), 10*time.Minute, []string{"alice"})
	key := reminders[0].Key
	if _, err := ledger.FireReminder(key, calBase.Add(50*time.Minute)); err != nil {
		t.Fatalf("fire failed: %v", err)
	}
	const workers = 6
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	rejected := 0
	failures := make([]error, 0, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := ledger.AckReminder(key, calBase.Add(51*time.Minute))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				successes++
			case errors.Is(err, impl.ErrNotDelivering):
				rejected++
			default:
				failures = append(failures, err)
			}
		}()
	}
	wg.Wait()
	if len(failures) != 0 {
		t.Fatalf("unexpected ack errors: %v", failures)
	}
	if successes != 1 || rejected != workers-1 {
		t.Fatalf("successes=%d rejected=%d, want one success and %d rejections", successes, rejected, workers-1)
	}
	if got := ledger.DeliveryCount(); got != 1 {
		t.Fatalf("delivery count = %d, want 1", got)
	}
}
