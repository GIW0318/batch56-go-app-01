package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch56-go-app-audit-09"
)

var alarmBase = time.Date(2026, 4, 7, 1, 20, 0, 0, time.UTC)

func mustMerger(t *testing.T, cooldown time.Duration, escalateAt int) *impl.AuditTamperAlarmMerger {
	t.Helper()
	merger, err := impl.NewAuditTamperAlarmMerger(cooldown, escalateAt)
	if err != nil {
		t.Fatalf("NewAuditTamperAlarmMerger failed: %v", err)
	}
	if merger == nil {
		t.Fatal("NewAuditTamperAlarmMerger returned a nil merger")
	}
	return merger
}

func mustRaise(t *testing.T, merger *impl.AuditTamperAlarmMerger, tenant, object, alarmRange, kind string, at time.Time) impl.Alarm {
	t.Helper()
	alarm, err := merger.Raise(tenant, object, alarmRange, kind, at)
	if err != nil {
		t.Fatalf("Raise(%s, %s, %s, %s) failed: %v", tenant, object, alarmRange, kind, err)
	}
	return alarm
}

func TestFingerprintDeterministicAndSensitiveToKind(t *testing.T) {
	merger := mustMerger(t, 10*time.Minute, 3)
	first := merger.Fingerprint("tenant-a", "object-1", "0-1024", "digest")
	second := merger.Fingerprint("tenant-a", "object-1", "0-1024", "digest")
	otherKind := merger.Fingerprint("tenant-a", "object-1", "0-1024", "checksum")
	otherTenant := merger.Fingerprint("tenant-b", "object-1", "0-1024", "digest")
	if first == "" {
		t.Fatal("fingerprint is empty")
	}
	if first != second {
		t.Fatalf("fingerprint is not deterministic: %q vs %q", first, second)
	}
	if first == otherKind {
		t.Fatalf("check kind did not change the fingerprint: %q", first)
	}
	if first == otherTenant {
		t.Fatalf("tenant did not change the fingerprint: %q", first)
	}
}

func TestFingerprintDiffersByObject(t *testing.T) {
	merger := mustMerger(t, 10*time.Minute, 3)
	first := merger.Fingerprint("tenant-a", "object-1", "0-1024", "digest")
	second := merger.Fingerprint("tenant-a", "object-2", "0-1024", "digest")
	if first == "" || second == "" || first == second {
		t.Fatalf("object must be part of the fingerprint, got %q and %q", first, second)
	}
}

func TestFingerprintDiffersByRange(t *testing.T) {
	merger := mustMerger(t, 10*time.Minute, 3)
	first := merger.Fingerprint("tenant-a", "object-1", "0-1024", "digest")
	second := merger.Fingerprint("tenant-a", "object-1", "1024-2048", "digest")
	if first == "" || second == "" || first == second {
		t.Fatalf("range must be part of the fingerprint, got %q and %q", first, second)
	}
}

func TestRaiseCreatesAlarm(t *testing.T) {
	merger := mustMerger(t, 10*time.Minute, 3)
	alarm := mustRaise(t, merger, "tenant-a", "object-1", "0-1024", "digest", alarmBase)
	if alarm.ID == "" || alarm.Fingerprint == "" || alarm.WindowID == "" {
		t.Fatalf("raised alarm is missing identity fields: %+v", alarm)
	}
	if alarm.Count != 1 || alarm.Acked {
		t.Fatalf("new alarm = %+v, want count 1 and unacked", alarm)
	}
	if got := len(merger.ListActive("tenant-a")); got != 1 {
		t.Fatalf("active alarm count = %d, want 1", got)
	}
	window, ok := merger.GetWindow("tenant-a")
	if !ok {
		t.Fatal("GetWindow reported no window after Raise")
	}
	if window.Distinct != 1 || window.TriggerCount != 1 {
		t.Fatalf("window = %+v, want one distinct and one trigger", window)
	}
	if !window.Start.Equal(alarmBase) || !window.End.Equal(alarmBase.Add(10*time.Minute)) {
		t.Fatalf("window bounds = %s..%s, want %s..%s", window.Start, window.End, alarmBase, alarmBase.Add(10*time.Minute))
	}
}

func TestRaiseMergesSameFingerprintTwentyTimes(t *testing.T) {
	merger := mustMerger(t, 10*time.Minute, 3)
	var last impl.Alarm
	for i := 0; i < 20; i++ {
		last = mustRaise(t, merger, "tenant-a", "object-1", "0-1024", "digest", alarmBase.Add(time.Duration(i)*10*time.Second))
	}
	if last.Count != 20 {
		t.Fatalf("merged alarm count = %d, want 20", last.Count)
	}
	if got := len(merger.ListActive("tenant-a")); got != 1 {
		t.Fatalf("active alarm count = %d, want 1", got)
	}
	window, ok := merger.GetWindow("tenant-a")
	if !ok {
		t.Fatal("GetWindow reported no window")
	}
	if window.Distinct != 1 || window.TriggerCount != 20 {
		t.Fatalf("window = %+v, want one distinct and twenty triggers", window)
	}
}

func TestMergeIntoIncrementsExisting(t *testing.T) {
	merger := mustMerger(t, 10*time.Minute, 3)
	alarm := mustRaise(t, merger, "tenant-a", "object-1", "0-1024", "digest", alarmBase)
	merged, ok, err := merger.MergeInto(alarm.ID, alarmBase.Add(5*time.Second))
	if err != nil {
		t.Fatalf("MergeInto failed: %v", err)
	}
	if !ok || merged.Count != 2 {
		t.Fatalf("MergeInto = %+v, %v; want count 2 merged", merged, ok)
	}
	if _, _, err := merger.MergeInto("missing-alarm", alarmBase); !errors.Is(err, impl.ErrAlarmNotFound) {
		t.Fatalf("MergeInto(missing) error = %v, want ErrAlarmNotFound", err)
	}
}

func TestRaiseSeparatesDistinctFingerprints(t *testing.T) {
	merger := mustMerger(t, 10*time.Minute, 3)
	mustRaise(t, merger, "tenant-a", "object-1", "0-1024", "digest", alarmBase)
	mustRaise(t, merger, "tenant-a", "object-1", "0-1024", "checksum", alarmBase.Add(time.Second))
	mustRaise(t, merger, "tenant-a", "object-1", "1024-2048", "digest", alarmBase.Add(2*time.Second))
	if got := len(merger.ListActive("tenant-a")); got != 3 {
		t.Fatalf("active alarm count = %d, want 3", got)
	}
	for _, alarm := range merger.ListActive("tenant-a") {
		if alarm.Count != 1 {
			t.Fatalf("alarm %s count = %d, want 1", alarm.ID, alarm.Count)
		}
	}
	if got := merger.ActiveCount("tenant-a"); got != 3 {
		t.Fatalf("ActiveCount = %d, want 3", got)
	}
}

func TestGetWindowReportsDistinctCount(t *testing.T) {
	merger := mustMerger(t, 10*time.Minute, 3)
	for i := 0; i < 5; i++ {
		mustRaise(t, merger, "tenant-a", "object-1", "0-1024", "digest", alarmBase.Add(time.Duration(i)*time.Second))
	}
	mustRaise(t, merger, "tenant-a", "object-2", "0-1024", "digest", alarmBase.Add(6*time.Second))
	mustRaise(t, merger, "tenant-a", "object-3", "0-1024", "digest", alarmBase.Add(7*time.Second))
	window, ok := merger.GetWindow("tenant-a")
	if !ok {
		t.Fatal("GetWindow reported no window")
	}
	if window.Distinct != 3 || window.TriggerCount != 7 {
		t.Fatalf("window = %+v, want three distinct and seven triggers", window)
	}
}

func TestAckUnknownAlarmRejected(t *testing.T) {
	merger := mustMerger(t, 10*time.Minute, 3)
	if err := merger.Ack("missing-alarm", alarmBase); !errors.Is(err, impl.ErrAlarmNotFound) {
		t.Fatalf("Ack(missing) error = %v, want ErrAlarmNotFound", err)
	}
}

func TestAckRemovesFromActive(t *testing.T) {
	merger := mustMerger(t, 10*time.Minute, 3)
	alarm := mustRaise(t, merger, "tenant-a", "object-1", "0-1024", "digest", alarmBase)
	if err := merger.Ack(alarm.ID, alarmBase.Add(time.Second)); err != nil {
		t.Fatalf("Ack failed: %v", err)
	}
	if got := len(merger.ListActive("tenant-a")); got != 0 {
		t.Fatalf("active alarm count after ack = %d, want 0", got)
	}
	if got := merger.ActiveCount("tenant-a"); got != 0 {
		t.Fatalf("ActiveCount after ack = %d, want 0", got)
	}
	stored, ok := merger.Alarm(alarm.ID)
	if !ok || !stored.Acked {
		t.Fatalf("stored alarm = %+v, %v; want acked", stored, ok)
	}
}

func TestSilenceSuppressesLaterRaise(t *testing.T) {
	merger := mustMerger(t, 10*time.Minute, 3)
	if err := merger.Silence("tenant-a", "object-1", "0-1024", "digest", alarmBase); err != nil {
		t.Fatalf("Silence failed: %v", err)
	}
	if _, err := merger.Raise("tenant-a", "object-1", "0-1024", "digest", alarmBase.Add(time.Second)); !errors.Is(err, impl.ErrFingerprintSilenced) {
		t.Fatalf("Raise on silenced fingerprint error = %v, want ErrFingerprintSilenced", err)
	}
	if got := len(merger.ListActive("tenant-a")); got != 0 {
		t.Fatalf("active alarm count = %d, want 0", got)
	}
	mustRaise(t, merger, "tenant-a", "object-1", "0-1024", "checksum", alarmBase.Add(2*time.Second))
	if got := len(merger.ListActive("tenant-a")); got != 1 {
		t.Fatalf("active alarm count for other kind = %d, want 1", got)
	}
}

func TestEscalateRequiresDistinctFingerprints(t *testing.T) {
	merger := mustMerger(t, 10*time.Minute, 3)
	for i := 0; i < 10; i++ {
		mustRaise(t, merger, "tenant-a", "object-1", "0-1024", "digest", alarmBase.Add(time.Duration(i)*time.Second))
	}
	result, err := merger.Escalate("tenant-a", alarmBase.Add(time.Minute))
	if err != nil {
		t.Fatalf("Escalate failed: %v", err)
	}
	if result.Escalated {
		t.Fatalf("single fingerprint escalated: %+v", result)
	}
	if result.Distinct != 1 {
		t.Fatalf("distinct = %d, want 1", result.Distinct)
	}
}

func TestEscalateAtThresholdMarksEscalated(t *testing.T) {
	merger := mustMerger(t, 10*time.Minute, 3)
	mustRaise(t, merger, "tenant-a", "object-1", "0-1024", "digest", alarmBase)
	mustRaise(t, merger, "tenant-a", "object-2", "0-1024", "digest", alarmBase.Add(time.Second))
	mustRaise(t, merger, "tenant-a", "object-3", "0-1024", "digest", alarmBase.Add(2*time.Second))
	first, err := merger.Escalate("tenant-a", alarmBase.Add(3*time.Second))
	if err != nil {
		t.Fatalf("Escalate failed: %v", err)
	}
	if !first.Escalated || first.Already || first.Distinct != 3 {
		t.Fatalf("first escalation = %+v, want escalated over three distinct", first)
	}
	second, err := merger.Escalate("tenant-a", alarmBase.Add(4*time.Second))
	if err != nil {
		t.Fatalf("second Escalate failed: %v", err)
	}
	if !second.Escalated || !second.Already {
		t.Fatalf("second escalation = %+v, want already escalated", second)
	}
}

func TestListActiveIsTenantScoped(t *testing.T) {
	merger := mustMerger(t, 10*time.Minute, 3)
	mustRaise(t, merger, "tenant-a", "object-1", "0-1024", "digest", alarmBase)
	mustRaise(t, merger, "tenant-b", "object-1", "0-1024", "digest", alarmBase.Add(time.Second))
	mustRaise(t, merger, "tenant-b", "object-2", "0-1024", "digest", alarmBase.Add(2*time.Second))
	if got := len(merger.ListActive("tenant-a")); got != 1 {
		t.Fatalf("tenant-a active count = %d, want 1", got)
	}
	if got := len(merger.ListActive("tenant-b")); got != 2 {
		t.Fatalf("tenant-b active count = %d, want 2", got)
	}
}

func TestConcurrentRaiseMergesToOne(t *testing.T) {
	merger := mustMerger(t, 10*time.Minute, 3)
	const workers = 10
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			if _, err := merger.Raise("tenant-a", "object-1", "0-1024", "digest", alarmBase); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Raise failed: %v", err)
	}
	active := merger.ListActive("tenant-a")
	if len(active) != 1 {
		t.Fatalf("active alarm count = %d, want 1", len(active))
	}
	if active[0].Count != workers {
		t.Fatalf("merged count = %d, want %d", active[0].Count, workers)
	}
}
