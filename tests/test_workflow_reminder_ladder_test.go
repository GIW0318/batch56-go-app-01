package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-workflow-10"
)

func newLadder(t *testing.T) *impl.WorkflowReminderLadder {
	t.Helper()
	return impl.NewWorkflowReminderLadder()
}

func createInstance(t *testing.T, w *impl.WorkflowReminderLadder, instanceID, assignee string, deadline int64) impl.ApprovalInstance {
	t.Helper()
	inst, err := w.CreateInstance(instanceID, assignee, deadline)
	if err != nil {
		t.Fatalf("CreateInstance(%q, %q, %d) failed: %v", instanceID, assignee, deadline, err)
	}
	return inst
}

func scheduleReminder(t *testing.T, w *impl.WorkflowReminderLadder, instanceID string, lead int64) impl.ReminderPlan {
	t.Helper()
	plan, err := w.ScheduleReminder(instanceID, lead)
	if err != nil {
		t.Fatalf("ScheduleReminder(%q, %d) failed: %v", instanceID, lead, err)
	}
	return plan
}

func fireReminder(t *testing.T, w *impl.WorkflowReminderLadder, instanceID string, now int64) impl.ReminderPlan {
	t.Helper()
	plan, err := w.FireReminder(instanceID, now)
	if err != nil {
		t.Fatalf("FireReminder(%q, %d) failed: %v", instanceID, now, err)
	}
	return plan
}

func TestCreateInstanceValidation(t *testing.T) {
	w := newLadder(t)
	if _, err := w.CreateInstance("", "alice", 1000); !errors.Is(err, impl.ErrInvalidInstance) {
		t.Fatalf("empty instance id error = %v, want ErrInvalidInstance", err)
	}
	if _, err := w.CreateInstance("ap-1", "", 1000); !errors.Is(err, impl.ErrInvalidInstance) {
		t.Fatalf("empty assignee error = %v, want ErrInvalidInstance", err)
	}
	if _, err := w.CreateInstance("ap-1", "alice", 0); !errors.Is(err, impl.ErrInvalidInstance) {
		t.Fatalf("zero deadline error = %v, want ErrInvalidInstance", err)
	}
	inst := createInstance(t, w, "ap-1", "alice", 1000)
	if inst.State != impl.InstancePending || inst.Assignee != "alice" {
		t.Fatalf("created instance = %+v, want pending for alice", inst)
	}
	if _, err := w.CreateInstance("ap-1", "alice", 1000); !errors.Is(err, impl.ErrInstanceExists) {
		t.Fatalf("duplicate instance error = %v, want ErrInstanceExists", err)
	}
}

func TestGetInstanceAndDeadline(t *testing.T) {
	w := newLadder(t)
	createInstance(t, w, "ap-1", "alice", 1000)
	inst, err := w.GetInstance("ap-1")
	if err != nil {
		t.Fatalf("GetInstance failed: %v", err)
	}
	if inst.Deadline != 1000 || inst.Assignee != "alice" {
		t.Fatalf("instance = %+v, want deadline 1000 for alice", inst)
	}
	deadline, err := w.GetDeadline("ap-1")
	if err != nil {
		t.Fatalf("GetDeadline failed: %v", err)
	}
	if deadline != 1000 {
		t.Fatalf("deadline = %d, want 1000", deadline)
	}
	if _, err := w.GetInstance("missing"); !errors.Is(err, impl.ErrInstanceNotFound) {
		t.Fatalf("unknown instance error = %v, want ErrInstanceNotFound", err)
	}
	if _, err := w.GetDeadline("missing"); !errors.Is(err, impl.ErrInstanceNotFound) {
		t.Fatalf("unknown deadline error = %v, want ErrInstanceNotFound", err)
	}
}

func TestScheduleReminderComputesFireAt(t *testing.T) {
	w := newLadder(t)
	createInstance(t, w, "ap-1", "alice", 1000)
	plan := scheduleReminder(t, w, "ap-1", 200)
	if plan.InstanceID != "ap-1" || plan.Lead != 200 || plan.FireAt != 800 {
		t.Fatalf("reminder plan = %+v, want fire at 800", plan)
	}
	if plan.State != impl.ReminderScheduled {
		t.Fatalf("reminder state = %q, want scheduled", plan.State)
	}
}

func TestScheduleReminderValidation(t *testing.T) {
	w := newLadder(t)
	createInstance(t, w, "ap-1", "alice", 1000)
	if _, err := w.ScheduleReminder("ap-1", 0); !errors.Is(err, impl.ErrInvalidLead) {
		t.Fatalf("zero lead error = %v, want ErrInvalidLead", err)
	}
	if _, err := w.ScheduleReminder("ap-1", 1000); !errors.Is(err, impl.ErrInvalidLead) {
		t.Fatalf("lead equal to deadline error = %v, want ErrInvalidLead", err)
	}
	if _, err := w.ScheduleReminder("missing", 100); !errors.Is(err, impl.ErrInstanceNotFound) {
		t.Fatalf("unknown instance schedule error = %v, want ErrInstanceNotFound", err)
	}
}

func TestScheduleReminderRejectsSecondSchedule(t *testing.T) {
	w := newLadder(t)
	createInstance(t, w, "ap-1", "alice", 1000)
	scheduleReminder(t, w, "ap-1", 200)
	if _, err := w.ScheduleReminder("ap-1", 300); !errors.Is(err, impl.ErrReminderExists) {
		t.Fatalf("second schedule error = %v, want ErrReminderExists", err)
	}
}

func TestFireReminderTooEarly(t *testing.T) {
	w := newLadder(t)
	createInstance(t, w, "ap-1", "alice", 1000)
	scheduleReminder(t, w, "ap-1", 200)
	if _, err := w.FireReminder("ap-1", 799); !errors.Is(err, impl.ErrTooEarly) {
		t.Fatalf("early fire error = %v, want ErrTooEarly", err)
	}
	if got := len(w.SentMessages()); got != 0 {
		t.Fatalf("messages after rejected fire = %d, want 0", got)
	}
}

func TestFireReminderEmitsOnce(t *testing.T) {
	w := newLadder(t)
	createInstance(t, w, "ap-1", "alice", 1000)
	scheduleReminder(t, w, "ap-1", 200)
	first := fireReminder(t, w, "ap-1", 800)
	if first.State != impl.ReminderFired || first.FiredAt != 800 {
		t.Fatalf("first fire = %+v, want fired at 800", first)
	}
	second := fireReminder(t, w, "ap-1", 950)
	if second.FiredAt != 800 {
		t.Fatalf("repeat fire changed fired instant to %d, want 800", second.FiredAt)
	}
	messages := w.SentMessages()
	if len(messages) != 1 {
		t.Fatalf("message count = %d, want 1", len(messages))
	}
	if messages[0].Kind != impl.MessageReminder || messages[0].At != 800 {
		t.Fatalf("message = %+v, want reminder at 800", messages[0])
	}
}

func TestFireReminderWithoutSchedule(t *testing.T) {
	w := newLadder(t)
	createInstance(t, w, "ap-1", "alice", 1000)
	if _, err := w.FireReminder("ap-1", 800); !errors.Is(err, impl.ErrNoReminder) {
		t.Fatalf("fire without schedule error = %v, want ErrNoReminder", err)
	}
}

func TestAckReminderRequiresFired(t *testing.T) {
	w := newLadder(t)
	createInstance(t, w, "ap-1", "alice", 1000)
	scheduleReminder(t, w, "ap-1", 200)
	if _, err := w.AckReminder("ap-1", 850); !errors.Is(err, impl.ErrReminderState) {
		t.Fatalf("ack before fire error = %v, want ErrReminderState", err)
	}
	fireReminder(t, w, "ap-1", 800)
	acked, err := w.AckReminder("ap-1", 900)
	if err != nil {
		t.Fatalf("AckReminder failed: %v", err)
	}
	if acked.State != impl.ReminderAcked {
		t.Fatalf("acked reminder state = %q, want acked", acked.State)
	}
}

func TestEscalateRequiresDeadline(t *testing.T) {
	w := newLadder(t)
	createInstance(t, w, "ap-1", "alice", 1000)
	if _, err := w.Escalate("ap-1", 999); !errors.Is(err, impl.ErrNotDue) {
		t.Fatalf("early escalation error = %v, want ErrNotDue", err)
	}
	record, err := w.Escalate("ap-1", 1000)
	if err != nil {
		t.Fatalf("Escalate failed: %v", err)
	}
	if record.Level != 1 || record.EscalatedAt != 1000 {
		t.Fatalf("escalation record = %+v, want level 1 at 1000", record)
	}
}

func TestEscalateOnlyOneLevel(t *testing.T) {
	w := newLadder(t)
	createInstance(t, w, "ap-1", "alice", 1000)
	if _, err := w.Escalate("ap-1", 1000); err != nil {
		t.Fatalf("first Escalate failed: %v", err)
	}
	second, err := w.Escalate("ap-1", 5000)
	if err != nil {
		t.Fatalf("second Escalate failed: %v", err)
	}
	if second.Level != 1 || second.EscalatedAt != 1000 {
		t.Fatalf("repeat escalation = %+v, want the first level-1 record", second)
	}
	records, err := w.ListEscalations("ap-1")
	if err != nil {
		t.Fatalf("ListEscalations failed: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("escalation record count = %d, want 1", len(records))
	}
	messages := w.SentMessages()
	if len(messages) != 1 || messages[0].Kind != impl.MessageEscalation || messages[0].Level != 1 {
		t.Fatalf("messages = %+v, want one level-1 escalation", messages)
	}
}

func TestEscalationKeepsDeadlineAndAssignee(t *testing.T) {
	w := newLadder(t)
	createInstance(t, w, "ap-1", "alice", 1000)
	if _, err := w.Escalate("ap-1", 1000); err != nil {
		t.Fatalf("Escalate failed: %v", err)
	}
	deadline, err := w.GetDeadline("ap-1")
	if err != nil {
		t.Fatalf("GetDeadline failed: %v", err)
	}
	if deadline != 1000 {
		t.Fatalf("deadline after escalation = %d, want 1000", deadline)
	}
	inst, err := w.GetInstance("ap-1")
	if err != nil {
		t.Fatalf("GetInstance failed: %v", err)
	}
	if inst.Assignee != "alice" {
		t.Fatalf("assignee after escalation = %q, want alice", inst.Assignee)
	}
}

func TestHandleApprovalUsesOriginalDeadline(t *testing.T) {
	w := newLadder(t)
	createInstance(t, w, "on-time", "alice", 1000)
	createInstance(t, w, "late", "bob", 1000)
	onTime, err := w.HandleApproval("on-time", 900)
	if err != nil {
		t.Fatalf("HandleApproval on time failed: %v", err)
	}
	if !onTime.OnTime || onTime.Deadline != 1000 || onTime.HandledAt != 900 {
		t.Fatalf("on-time result = %+v", onTime)
	}
	late, err := w.HandleApproval("late", 1100)
	if err != nil {
		t.Fatalf("HandleApproval late failed: %v", err)
	}
	if late.OnTime {
		t.Fatalf("late result marked on time: %+v", late)
	}
	if late.Deadline != 1000 {
		t.Fatalf("late result deadline = %d, want 1000", late.Deadline)
	}
	if _, err := w.HandleApproval("on-time", 1200); !errors.Is(err, impl.ErrAlreadyHandled) {
		t.Fatalf("second handle error = %v, want ErrAlreadyHandled", err)
	}
}

func TestResetLadderAllowsReschedule(t *testing.T) {
	w := newLadder(t)
	createInstance(t, w, "ap-1", "alice", 1000)
	scheduleReminder(t, w, "ap-1", 200)
	if _, err := w.ResetLadder("ap-1"); err != nil {
		t.Fatalf("ResetLadder before firing failed: %v", err)
	}
	again := scheduleReminder(t, w, "ap-1", 300)
	if again.FireAt != 700 || again.Lead != 300 {
		t.Fatalf("rescheduled reminder = %+v, want fire at 700", again)
	}
	createInstance(t, w, "ap-2", "bob", 1000)
	scheduleReminder(t, w, "ap-2", 200)
	fireReminder(t, w, "ap-2", 800)
	if _, err := w.ResetLadder("ap-2"); !errors.Is(err, impl.ErrLadderLocked) {
		t.Fatalf("reset after firing error = %v, want ErrLadderLocked", err)
	}
}

func TestConcurrentFireAndEscalateProduceSingleRecords(t *testing.T) {
	w := newLadder(t)
	createInstance(t, w, "ap-1", "alice", 1000)
	scheduleReminder(t, w, "ap-1", 200)
	const workers = 8
	errs := make(chan error, workers*2)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := w.FireReminder("ap-1", 800); err != nil {
				errs <- err
			}
		}()
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := w.Escalate("ap-1", 1000); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent trigger failed: %v", err)
	}
	messages := w.SentMessages()
	if len(messages) != 2 {
		t.Fatalf("message count = %d, want one reminder and one escalation", len(messages))
	}
	reminders := 0
	escalations := 0
	for _, msg := range messages {
		switch msg.Kind {
		case impl.MessageReminder:
			reminders++
		case impl.MessageEscalation:
			escalations++
		}
	}
	if reminders != 1 || escalations != 1 {
		t.Fatalf("message kinds = %d reminders and %d escalations, want 1/1", reminders, escalations)
	}
	records, err := w.ListEscalations("ap-1")
	if err != nil {
		t.Fatalf("ListEscalations failed: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("escalation record count = %d, want 1", len(records))
	}
}
