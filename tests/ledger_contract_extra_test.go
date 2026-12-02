package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch56-go-app-calendar-09"
)

var extraBase = time.Date(2026, time.June, 10, 1, 0, 0, 0, time.UTC)

func extraLedger(t *testing.T, maxAttempts int) *impl.CalendarReminderDeliveryLedger {
	t.Helper()
	ledger, err := impl.NewCalendarReminderDeliveryLedger(maxAttempts)
	if err != nil {
		t.Fatalf("NewCalendarReminderDeliveryLedger(%d) failed: %v", maxAttempts, err)
	}
	return ledger
}

func extraKeyByRecipient(t *testing.T, reminders []impl.Reminder) map[string]string {
	t.Helper()
	keys := make(map[string]string, len(reminders))
	for _, reminder := range reminders {
		keys[reminder.Recipient] = reminder.Key
	}
	return keys
}

func TestExtraConstructorRejectsNonPositiveMaxAttempts(t *testing.T) {
	for _, maxAttempts := range []int{0, -1, -7} {
		if _, err := impl.NewCalendarReminderDeliveryLedger(maxAttempts); !errors.Is(err, impl.ErrInvalidMaxAttempts) {
			t.Fatalf("New(%d) error = %v, want ErrInvalidMaxAttempts", maxAttempts, err)
		}
	}
	if ledger, err := impl.NewCalendarReminderDeliveryLedger(1); err != nil || ledger == nil {
		t.Fatalf("New(1) = %v, %v; want ledger", ledger, err)
	}
}

func TestExtraPlanValidationMatrix(t *testing.T) {
	occurrence := extraBase.Add(time.Hour)
	ledger := extraLedger(t, 3)

	cases := []struct {
		name       string
		eventID    string
		occurrence time.Time
		lead       time.Duration
		recipients []string
		want       error
	}{
		{"empty event", "", occurrence, time.Minute, []string{"a"}, impl.ErrInvalidEvent},
		{"zero occurrence", "evt", time.Time{}, time.Minute, []string{"a"}, impl.ErrInvalidOccurrence},
		{"negative lead", "evt", occurrence, -time.Second, []string{"a"}, impl.ErrInvalidLead},
		{"nil recipients", "evt", occurrence, time.Minute, nil, impl.ErrNoRecipients},
		{"empty recipients", "evt", occurrence, time.Minute, []string{}, impl.ErrNoRecipients},
		{"blank recipient", "evt", occurrence, time.Minute, []string{"a", ""}, impl.ErrInvalidRecipient},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ledger.PlanReminders(tc.eventID, tc.occurrence, tc.lead, tc.recipients); !errors.Is(err, tc.want) {
				t.Fatalf("PlanReminders error = %v, want %v", err, tc.want)
			}
		})
	}

	reminders, err := ledger.PlanReminders("evt-dedup", occurrence, time.Minute, []string{"a", "a", "b", "a"})
	if err != nil {
		t.Fatalf("dedup plan failed: %v", err)
	}
	if len(reminders) != 2 {
		t.Fatalf("dedup reminder count = %d, want 2", len(reminders))
	}
	if stored := ledger.Reminders("evt-dedup"); len(stored) != 2 {
		t.Fatalf("stored count = %d, want 2", len(stored))
	}
}

func TestExtraKeyCompositionAndEscaping(t *testing.T) {
	ledger := extraLedger(t, 3)
	occurrence := extraBase.Add(2 * time.Hour)
	lead := 15 * time.Minute
	recipients := []string{"zhang|wei", "screen/3F", "a%b"}

	reminders, err := ledger.PlanReminders("evt-key/01", occurrence, lead, recipients)
	if err != nil {
		t.Fatalf("plan failed: %v", err)
	}
	if len(reminders) != 3 {
		t.Fatalf("reminder count = %d, want 3", len(reminders))
	}
	for _, reminder := range reminders {
		parts, err := ledger.ExplainKey(reminder.Key)
		if err != nil {
			t.Fatalf("ExplainKey(%q) failed: %v", reminder.Key, err)
		}
		if parts.EventID != "evt-key/01" || !parts.Occurrence.Equal(occurrence) || parts.Lead != lead {
			t.Fatalf("parts = %+v, want original tuple", parts)
		}
		if parts.Recipient != reminder.Recipient {
			t.Fatalf("recipient round trip = %q, want %q", parts.Recipient, reminder.Recipient)
		}
	}

	same, err := ledger.PlanReminders("evt-key/01", occurrence, lead, []string{recipients[0]})
	if err != nil || len(same) != 1 || same[0].Key != reminders[0].Key {
		t.Fatalf("identical tuple replan must reuse key: %+v err=%v", same, err)
	}

	otherLead, err := ledger.PlanReminders("evt-key/01", occurrence, time.Minute, []string{recipients[0]})
	if err != nil || otherLead[0].Key == reminders[0].Key {
		t.Fatal("different lead must produce a different key")
	}
	otherOccurrence, err := ledger.PlanReminders("evt-key/01", occurrence.Add(time.Hour), lead, []string{recipients[0]})
	if err != nil || otherOccurrence[0].Key == reminders[0].Key {
		t.Fatal("different occurrence must produce a different key")
	}
	otherEvent, err := ledger.PlanReminders("evt-key/02", occurrence, lead, []string{recipients[0]})
	if err != nil || otherEvent[0].Key == reminders[0].Key {
		t.Fatal("different event must produce a different key")
	}

	decoded, err := ledger.ExplainKey("CR1|evt-manual|2026-06-10T03:00:00Z|15m0s|bob")
	if err != nil {
		t.Fatalf("ExplainKey on well-formed key failed: %v", err)
	}
	if decoded.EventID != "evt-manual" || decoded.Recipient != "bob" || decoded.Lead != 15*time.Minute {
		t.Fatalf("decoded parts = %+v", decoded)
	}
	for _, missing := range []string{"missing-key", "CR1|garbage", "CR1|a|b|c"} {
		if _, err := ledger.ExplainKey(missing); !errors.Is(err, impl.ErrReminderNotFound) {
			t.Fatalf("ExplainKey(%q) error = %v, want ErrReminderNotFound", missing, err)
		}
	}
}

func TestExtraRetryWindowBoundary(t *testing.T) {
	ledger := extraLedger(t, 5)
	occurrence := extraBase.Add(time.Hour)
	fireAt := occurrence.Add(-10 * time.Minute)
	reminders, err := ledger.PlanReminders("evt-window", occurrence, 10*time.Minute, []string{"edge"})
	if err != nil {
		t.Fatalf("plan failed: %v", err)
	}
	key := reminders[0].Key

	if _, err := ledger.FireReminder(key, fireAt); err != nil {
		t.Fatalf("fire 1 failed: %v", err)
	}
	if failed, err := ledger.FailReminder(key, "boom", fireAt.Add(time.Minute)); err != nil || failed.State != impl.ReminderPending || failed.Attempts != 1 {
		t.Fatalf("fail 1 = %+v err=%v, want pending attempt 1", failed, err)
	}
	if _, err := ledger.FireReminder(key, fireAt.Add(5*time.Minute)); err != nil {
		t.Fatalf("fire 2 failed: %v", err)
	}
	atOccurrence, err := ledger.FailReminder(key, "boom", occurrence)
	if err != nil || atOccurrence.State != impl.ReminderPending {
		t.Fatalf("failure exactly at occurrence = %+v err=%v, want pending (boundary inclusive)", atOccurrence, err)
	}
	if _, err := ledger.FireReminder(key, occurrence); err != nil {
		t.Fatalf("fire 3 at occurrence failed: %v", err)
	}
	afterWindow, err := ledger.FailReminder(key, "boom", occurrence.Add(time.Second))
	if err != nil {
		t.Fatalf("window-closing fail returned error: %v", err)
	}
	if afterWindow.State != impl.ReminderVoided || afterWindow.Attempts != 3 || afterWindow.Reason == "" {
		t.Fatalf("window fail outcome = %+v, want voided at attempt 3 with reason", afterWindow)
	}
	if stored, ok := ledger.Reminder(key); !ok || stored.State != impl.ReminderVoided || stored.Reason == "" {
		t.Fatalf("stored = %+v ok=%v, want voided with reason", stored, ok)
	}
	if _, err := ledger.FireReminder(key, occurrence.Add(2*time.Minute)); !errors.Is(err, impl.ErrReminderVoided) {
		t.Fatalf("fire after window = %v, want ErrReminderVoided", err)
	}
	if _, err := ledger.AckReminder(key, occurrence.Add(2*time.Minute)); !errors.Is(err, impl.ErrNotDelivering) {
		t.Fatalf("late ack on voided = %v, want ErrNotDelivering", err)
	}
	if _, err := ledger.FailReminder(key, "late", occurrence.Add(2*time.Minute)); !errors.Is(err, impl.ErrReminderVoided) {
		t.Fatalf("late fail on voided = %v, want ErrReminderVoided", err)
	}
}

func TestExtraMaxAttemptsOneVoidsImmediately(t *testing.T) {
	ledger := extraLedger(t, 1)
	occurrence := extraBase.Add(time.Hour)
	reminders, _ := ledger.PlanReminders("evt-cap1", occurrence, time.Minute, []string{"only"})
	key := reminders[0].Key
	if _, err := ledger.FireReminder(key, occurrence.Add(-time.Minute)); err != nil {
		t.Fatalf("fire failed: %v", err)
	}
	failed, err := ledger.FailReminder(key, "down", occurrence.Add(-30*time.Second))
	if err != nil || failed.State != impl.ReminderVoided || failed.Attempts != 1 {
		t.Fatalf("cap fail = %+v err=%v, want voided attempt 1", failed, err)
	}
}

func TestExtraSnapshotRestorePreservesEveryKey(t *testing.T) {
	original := extraLedger(t, 3)
	occurrence := extraBase.Add(time.Hour)
	fireAt := occurrence.Add(-10 * time.Minute)
	recipients := []string{"done1", "retry-done", "pending-retry", "cap-void", "window-void", "replayed"}
	reminders, err := original.PlanReminders("evt-snap", occurrence, 10*time.Minute, recipients)
	if err != nil {
		t.Fatalf("plan failed: %v", err)
	}
	keys := extraKeyByRecipient(t, reminders)

	mustFireAck := func(recipient string, fireAt, ackAt time.Time, attempt int) {
		t.Helper()
		key := keys[recipient]
		if outcome, err := original.FireReminder(key, fireAt); err != nil || outcome.Attempts != attempt {
			t.Fatalf("fire %s = %+v err=%v", recipient, outcome, err)
		}
		if _, err := original.AckReminder(key, ackAt); err != nil {
			t.Fatalf("ack %s failed: %v", recipient, err)
		}
	}

	mustFireAck("done1", fireAt, fireAt.Add(time.Minute), 1)

	keyRetry := keys["retry-done"]
	if _, err := original.FireReminder(keyRetry, fireAt); err != nil {
		t.Fatalf("retry-done fire 1: %v", err)
	}
	if _, err := original.FailReminder(keyRetry, "flaky", fireAt.Add(time.Minute)); err != nil {
		t.Fatalf("retry-done fail 1: %v", err)
	}
	if outcome, err := original.FireReminder(keyRetry, fireAt.Add(5*time.Minute)); err != nil || outcome.Attempts != 2 {
		t.Fatalf("retry-done fire 2 = %+v err=%v", outcome, err)
	}
	if _, err := original.AckReminder(keyRetry, fireAt.Add(6*time.Minute)); err != nil {
		t.Fatalf("retry-done ack: %v", err)
	}

	keyPending := keys["pending-retry"]
	if _, err := original.FireReminder(keyPending, fireAt); err != nil {
		t.Fatalf("pending-retry fire: %v", err)
	}
	if failed, err := original.FailReminder(keyPending, "flaky", fireAt.Add(time.Minute)); err != nil || failed.State != impl.ReminderPending || failed.Attempts != 1 {
		t.Fatalf("pending-retry fail = %+v err=%v", failed, err)
	}

	keyCap := keys["cap-void"]
	for attempt := 1; attempt <= 3; attempt++ {
		when := fireAt.Add(time.Duration(attempt-1) * 4 * time.Minute)
		if outcome, err := original.FireReminder(keyCap, when); err != nil || outcome.Attempts != attempt {
			t.Fatalf("cap fire %d = %+v err=%v", attempt, outcome, err)
		}
		failed, err := original.FailReminder(keyCap, "timeout", when.Add(time.Minute))
		if err != nil {
			t.Fatalf("cap fail %d: %v", attempt, err)
		}
		if attempt < 3 && failed.State != impl.ReminderPending {
			t.Fatalf("cap fail %d state = %q, want pending", attempt, failed.State)
		}
		if attempt == 3 && failed.State != impl.ReminderVoided {
			t.Fatalf("cap fail 3 state = %q, want voided", failed.State)
		}
	}

	keyWindow := keys["window-void"]
	if _, err := original.FireReminder(keyWindow, fireAt); err != nil {
		t.Fatalf("window fire 1: %v", err)
	}
	if _, err := original.FailReminder(keyWindow, "offline", fireAt.Add(time.Minute)); err != nil {
		t.Fatalf("window fail 1: %v", err)
	}
	if _, err := original.FireReminder(keyWindow, fireAt.Add(5*time.Minute)); err != nil {
		t.Fatalf("window fire 2: %v", err)
	}
	if failed, err := original.FailReminder(keyWindow, "offline", occurrence.Add(time.Second)); err != nil || failed.State != impl.ReminderVoided {
		t.Fatalf("window fail = %+v err=%v, want voided", failed, err)
	}

	keyReplayed := keys["replayed"]
	mustFireAck("replayed", fireAt, fireAt.Add(time.Minute), 1)
	if replay, err := original.FireReminder(keyReplayed, fireAt.Add(2*time.Minute)); err != nil || !replay.Duplicate {
		t.Fatalf("replay = %+v err=%v, want duplicate", replay, err)
	}

	if got := original.DeliveryCount(); got != 3 {
		t.Fatalf("original delivery count = %d, want 3", got)
	}
	if got := original.Duplicates(keyReplayed); got != 1 {
		t.Fatalf("original duplicates = %d, want 1", got)
	}

	data, err := original.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}

	restored := extraLedger(t, 3)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}

	if got := restored.DeliveryCount(); got != 3 {
		t.Fatalf("restored delivery count = %d, want 3", got)
	}
	if got := restored.Duplicates(keyReplayed); got != 1 {
		t.Fatalf("restored duplicates = %d, want 1", got)
	}

	for recipient, key := range keys {
		before, ok := original.Reminder(key)
		if !ok {
			t.Fatalf("original missing %s", recipient)
		}
		after, ok := restored.Reminder(key)
		if !ok {
			t.Fatalf("restored missing %s", recipient)
		}
		if after.State != before.State || after.Attempts != before.Attempts ||
			!after.FireAt.Equal(before.FireAt) || !after.Occurrence.Equal(before.Occurrence) ||
			after.Lead != before.Lead || after.Reason != before.Reason || after.LastError != before.LastError {
			t.Fatalf("restore mismatch for %s:\nbefore=%+v\nafter =%+v", recipient, before, after)
		}
		if state, ok := restored.GetDeliveryState(key); !ok || state != before.State {
			t.Fatalf("restored state for %s = %q,%v want %q", recipient, state, ok, before.State)
		}
	}

	if _, err := restored.FireReminder(keys["cap-void"], occurrence.Add(5*time.Minute)); !errors.Is(err, impl.ErrReminderVoided) {
		t.Fatalf("restored cap-void fire = %v, want ErrReminderVoided", err)
	}
	if _, err := restored.FireReminder(keys["window-void"], occurrence.Add(5*time.Minute)); !errors.Is(err, impl.ErrReminderVoided) {
		t.Fatalf("restored window-void fire = %v, want ErrReminderVoided", err)
	}
	if replay, err := restored.FireReminder(keys["done1"], occurrence.Add(5*time.Minute)); err != nil || !replay.Duplicate {
		t.Fatalf("restored delivered replay = %+v err=%v, want duplicate", replay, err)
	}
	if got := restored.DeliveryCount(); got != 3 {
		t.Fatalf("delivery count after restored replay = %d, want 3", got)
	}
	if got := restored.Duplicates(keyReplayed); got != 1 {
		t.Fatalf("duplicates before extra replay = %d, want 1", got)
	}
	if replay, err := restored.FireReminder(keyReplayed, occurrence.Add(6*time.Minute)); err != nil || !replay.Duplicate {
		t.Fatalf("second restored replay = %+v err=%v", replay, err)
	}
	if got := restored.Duplicates(keyReplayed); got != 2 {
		t.Fatalf("restored duplicates after replay = %d, want 2", got)
	}

	due := restored.ListDue(fireAt)
	foundPending := false
	for _, reminder := range due {
		if reminder.Key == keyPending && reminder.State == impl.ReminderPending && reminder.Attempts == 1 {
			foundPending = true
		}
	}
	if !foundPending {
		t.Fatalf("restored pending-retry not due with attempts preserved: %+v", due)
	}
	if outcome, err := restored.FireReminder(keyPending, fireAt.Add(8*time.Minute)); err != nil || outcome.Attempts != 2 {
		t.Fatalf("post-restore pending fire = %+v err=%v, want attempts 2", outcome, err)
	}
	if failed, err := restored.FailReminder(keyPending, "still flaky", fireAt.Add(9*time.Minute)); err != nil || failed.State != impl.ReminderPending {
		t.Fatalf("post-restore pending fail = %+v err=%v, want pending", failed, err)
	}
	if outcome, err := restored.FireReminder(keyPending, fireAt.Add(10*time.Minute)); err != nil || outcome.Attempts != 3 {
		t.Fatalf("post-restore final fire = %+v err=%v, want attempts 3", outcome, err)
	}
	if failed, err := restored.FailReminder(keyPending, "still flaky", fireAt.Add(11*time.Minute)); err != nil || failed.State != impl.ReminderVoided {
		t.Fatalf("post-restore cap fail = %+v err=%v, want voided", failed, err)
	}

	fresh := extraLedger(t, 1)
	if err := fresh.Restore([]byte("{not-json")); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("corrupt restore error = %v, want ErrInvalidSnapshot", err)
	}
	if err := fresh.Restore([]byte(`{"version":99,"max_attempts":1}`)); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("version restore error = %v, want ErrInvalidSnapshot", err)
	}
	if got := fresh.DeliveryCount(); got != 0 {
		t.Fatalf("failed restore mutated ledger, count = %d", got)
	}

	emptyData, err := extraLedger(t, 2).Snapshot()
	if err != nil {
		t.Fatalf("empty snapshot failed: %v", err)
	}
	emptyRestore := extraLedger(t, 9)
	if err := emptyRestore.Restore(emptyData); err != nil {
		t.Fatalf("empty restore failed: %v", err)
	}
	if len(emptyRestore.Reminders("")) != 0 || emptyRestore.DeliveryCount() != 0 {
		t.Fatal("empty snapshot restore did not yield an empty ledger")
	}

	newOccurrence := occurrence.Add(2 * time.Hour)
	replanned, err := restored.RescheduleReminders("evt-snap", newOccurrence)
	if err != nil {
		t.Fatalf("reschedule after restore failed: %v", err)
	}
	if len(replanned) != len(recipients) {
		t.Fatalf("post-restore reschedule count = %d, want %d", len(replanned), len(recipients))
	}
	for _, reminder := range replanned {
		if reminder.State != impl.ReminderPending || reminder.Lead != 10*time.Minute ||
			!reminder.FireAt.Equal(newOccurrence.Add(-10*time.Minute)) {
			t.Fatalf("post-restore reschedule reminder wrong: %+v", reminder)
		}
	}
}

func TestExtraCancelRescheduleInterleaveWithInFlight(t *testing.T) {
	ledger := extraLedger(t, 3)
	firstOccurrence := time.Date(2026, 6, 10, 6, 0, 0, 0, time.UTC)
	lead := 15 * time.Minute
	firstFireAt := firstOccurrence.Add(-lead)

	planned, err := ledger.PlanReminders("evt-interleave", firstOccurrence, lead,
		[]string{"host-wang", "approver-chen", "screen-b2", "host-wang"})
	if err != nil {
		t.Fatalf("plan failed: %v", err)
	}
	if len(planned) != 3 {
		t.Fatalf("dedup plan count = %d, want 3", len(planned))
	}
	keys := extraKeyByRecipient(t, planned)
	keyHost := keys["host-wang"]
	keyApprover := keys["approver-chen"]
	keyScreen := keys["screen-b2"]

	if _, err := ledger.FireReminder(keyHost, firstFireAt.Add(time.Minute)); err != nil {
		t.Fatalf("host fire: %v", err)
	}
	if _, err := ledger.AckReminder(keyHost, firstFireAt.Add(2*time.Minute)); err != nil {
		t.Fatalf("host ack: %v", err)
	}
	if _, err := ledger.FireReminder(keyApprover, firstFireAt.Add(3*time.Minute)); err != nil {
		t.Fatalf("approver fire (in flight): %v", err)
	}

	cancelled, err := ledger.CancelReminders("evt-interleave")
	if err != nil {
		t.Fatalf("cancel failed: %v", err)
	}
	if cancelled != 2 {
		t.Fatalf("first cancel count = %d, want 2 (in-flight approver + pending screen)", cancelled)
	}
	if state, _ := ledger.GetDeliveryState(keyHost); state != impl.ReminderDelivered {
		t.Fatalf("host state = %q, want delivered", state)
	}
	if state, _ := ledger.GetDeliveryState(keyApprover); state != impl.ReminderVoided {
		t.Fatalf("in-flight approver state = %q, want voided by cancel", state)
	}
	if state, _ := ledger.GetDeliveryState(keyScreen); state != impl.ReminderVoided {
		t.Fatalf("screen state = %q, want voided", state)
	}

	if _, err := ledger.AckReminder(keyApprover, firstFireAt.Add(5*time.Minute)); !errors.Is(err, impl.ErrNotDelivering) {
		t.Fatalf("late ack after cancel = %v, want ErrNotDelivering", err)
	}
	if _, err := ledger.FailReminder(keyApprover, "late failure", firstFireAt.Add(5*time.Minute)); !errors.Is(err, impl.ErrReminderVoided) {
		t.Fatalf("late fail after cancel = %v, want ErrReminderVoided", err)
	}
	if again, err := ledger.CancelReminders("evt-interleave"); err != nil || again != 0 {
		t.Fatalf("repeat cancel = %d,%v want 0,nil", again, err)
	}
	if _, err := ledger.CancelReminders("evt-missing"); !errors.Is(err, impl.ErrEventNotFound) {
		t.Fatalf("cancel unknown event = %v, want ErrEventNotFound", err)
	}
	if _, err := ledger.RescheduleReminders("evt-missing", firstOccurrence.Add(time.Hour)); !errors.Is(err, impl.ErrEventNotFound) {
		t.Fatalf("reschedule unknown event = %v, want ErrEventNotFound", err)
	}

	newOccurrence := firstOccurrence.Add(90 * time.Minute)
	rescheduled, err := ledger.RescheduleReminders("evt-interleave", newOccurrence)
	if err != nil {
		t.Fatalf("reschedule failed: %v", err)
	}
	if len(rescheduled) != 3 {
		t.Fatalf("rescheduled count = %d, want 3", len(rescheduled))
	}
	newKeys := extraKeyByRecipient(t, rescheduled)
	for _, reminder := range rescheduled {
		if reminder.State != impl.ReminderPending {
			t.Fatalf("new reminder %s state = %q, want pending", reminder.Recipient, reminder.State)
		}
		if !reminder.FireAt.Equal(newOccurrence.Add(-lead)) {
			t.Fatalf("new fireAt = %s, want %s", reminder.FireAt, newOccurrence.Add(-lead))
		}
		if _, isOld := map[string]bool{keyHost: true, keyApprover: true, keyScreen: true}[reminder.Key]; isOld {
			t.Fatalf("reschedule reused old key %q", reminder.Key)
		}
	}
	if newKeys["host-wang"] == keyHost {
		t.Fatal("rescheduled host must get a new occurrence key")
	}
	if stored, _ := ledger.Reminder(keyHost); stored.State != impl.ReminderDelivered {
		t.Fatalf("old delivered host record changed to %q", stored.State)
	}

	newFireAt := newOccurrence.Add(-lead)
	if due := ledger.ListDue(newFireAt.Add(-time.Minute)); len(due) != 0 {
		t.Fatalf("due before new fireAt = %d, want 0", len(due))
	}
	due := ledger.ListDue(newFireAt)
	if len(due) != 3 {
		t.Fatalf("due at new fireAt = %d, want 3", len(due))
	}
	for i := 1; i < len(due); i++ {
		if due[i].FireAt.Before(due[i-1].FireAt) || (due[i].FireAt.Equal(due[i-1].FireAt) && due[i].Key < due[i-1].Key) {
			t.Fatalf("due order wrong at %d: %+v", i, due)
		}
	}

	newApprover := newKeys["approver-chen"]
	if outcome, err := ledger.FireReminder(newApprover, newFireAt.Add(time.Minute)); err != nil || outcome.Attempts != 1 {
		t.Fatalf("new approver fire 1 = %+v err=%v", outcome, err)
	}
	if failed, err := ledger.FailReminder(newApprover, "gateway 502", newFireAt.Add(2*time.Minute)); err != nil || failed.State != impl.ReminderPending {
		t.Fatalf("new approver fail = %+v err=%v", failed, err)
	}
	if outcome, err := ledger.FireReminder(newApprover, newFireAt.Add(3*time.Minute)); err != nil || outcome.Attempts != 2 {
		t.Fatalf("new approver fire 2 = %+v err=%v", outcome, err)
	}
	if acked, err := ledger.AckReminder(newApprover, newFireAt.Add(4*time.Minute)); err != nil || !acked.Delivered || acked.Attempts != 2 {
		t.Fatalf("new approver ack = %+v err=%v", acked, err)
	}
	if got := ledger.DeliveryCount(); got != 2 {
		t.Fatalf("delivery count = %d, want 2 (old host + new approver)", got)
	}

	if cancelled, err := ledger.CancelReminders("evt-interleave"); err != nil || cancelled != 2 {
		t.Fatalf("post-reschedule cancel = %d,%v want 2 (new host + new screen)", cancelled, err)
	}
	if again, err := ledger.CancelReminders("evt-interleave"); err != nil || again != 0 {
		t.Fatalf("final repeat cancel = %d,%v want 0,nil", again, err)
	}

	all := ledger.Reminders("evt-interleave")
	if len(all) != 6 {
		t.Fatalf("event records = %d, want 6 (3 old + 3 new)", len(all))
	}
	states := map[string]string{}
	for _, reminder := range all {
		states[reminder.Key] = reminder.State
	}
	if states[keyHost] != impl.ReminderDelivered || states[keyApprover] != impl.ReminderVoided || states[keyScreen] != impl.ReminderVoided {
		t.Fatalf("old generation states wrong: %v", states)
	}
	if states[newKeys["host-wang"]] != impl.ReminderVoided || states[newKeys["approver-chen"]] != impl.ReminderDelivered || states[newKeys["screen-b2"]] != impl.ReminderVoided {
		t.Fatalf("new generation states wrong: %v", states)
	}
}

func TestExtraConcurrentFireStormSerialises(t *testing.T) {
	ledger := extraLedger(t, 5)
	occurrence := extraBase.Add(2 * time.Hour)
	reminders, err := ledger.PlanReminders("evt-firestorm", occurrence, 10*time.Minute, []string{"storm"})
	if err != nil {
		t.Fatalf("plan failed: %v", err)
	}
	key := reminders[0].Key
	now := occurrence.Add(-10 * time.Minute)

	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	started := 0
	rejected := 0
	var unexpected []error
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			outcome, err := ledger.FireReminder(key, now)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil && outcome.State == impl.ReminderDelivering:
				started++
			case errors.Is(err, impl.ErrReminderInFlight):
				rejected++
			default:
				unexpected = append(unexpected, err)
			}
		}()
	}
	wg.Wait()
	if len(unexpected) != 0 {
		t.Fatalf("unexpected fire errors: %v", unexpected)
	}
	if started != 1 || rejected != workers-1 {
		t.Fatalf("fire storm started=%d rejected=%d, want 1 and %d", started, rejected, workers-1)
	}
	stored, ok := ledger.Reminder(key)
	if !ok || stored.State != impl.ReminderDelivering || stored.Attempts != 1 {
		t.Fatalf("post-storm record = %+v ok=%v, want delivering attempt 1", stored, ok)
	}
	if _, err := ledger.AckReminder(key, now.Add(time.Minute)); err != nil {
		t.Fatalf("ack after storm failed: %v", err)
	}
	if got := ledger.DeliveryCount(); got != 1 {
		t.Fatalf("delivery count = %d, want 1", got)
	}
}

func TestExtraListDueTieBreaksByKey(t *testing.T) {
	ledger := extraLedger(t, 3)
	occurrence := extraBase.Add(3 * time.Hour)
	reminders, err := ledger.PlanReminders("evt-tie", occurrence, time.Hour, []string{"b-recv", "a-recv"})
	if err != nil {
		t.Fatalf("plan failed: %v", err)
	}
	fireAt := occurrence.Add(-time.Hour)
	due := ledger.ListDue(fireAt)
	if len(due) != 2 {
		t.Fatalf("due count = %d, want 2", len(due))
	}
	if due[0].Recipient != "a-recv" || due[1].Recipient != "b-recv" {
		t.Fatalf("tie ordering = %q then %q, want a-recv then b-recv", due[0].Recipient, due[1].Recipient)
	}
	if due[0].Key >= due[1].Key {
		t.Fatalf("keys not ascending: %q >= %q", due[0].Key, due[1].Key)
	}
	_ = reminders
}
