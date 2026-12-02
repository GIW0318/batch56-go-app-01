package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch56-go-app-scheduler-09"
)

var schedBase = time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)

func mustKeyStore(t *testing.T, retention time.Duration, maxKeys int) *impl.SchedulingOccurrenceKey {
	t.Helper()
	store, err := impl.NewSchedulingOccurrenceKey(impl.OccurrenceKeyOptions{
		Retention:      retention,
		MaxKeysPerPlan: maxKeys,
	})
	if err != nil {
		t.Fatalf("NewSchedulingOccurrenceKey failed: %v", err)
	}
	if store == nil {
		t.Fatal("NewSchedulingOccurrenceKey returned a nil store")
	}
	return store
}

func mustSubmit(t *testing.T, store *impl.SchedulingOccurrenceKey, planID string, nominal time.Time, params map[string]string, source string, now time.Time) impl.OccurrenceResult {
	t.Helper()
	result, err := store.SubmitOccurrence(planID, nominal, params, source, now)
	if err != nil {
		t.Fatalf("SubmitOccurrence(%s, %s) failed: %v", planID, nominal.Format(time.RFC3339), err)
	}
	return result
}

func TestDeriveKeyIsDeterministic(t *testing.T) {
	store := mustKeyStore(t, time.Hour, 64)
	first, err := store.DeriveKey("plan-a", schedBase, map[string]string{"b": "2", "a": "1"})
	if err != nil {
		t.Fatalf("DeriveKey failed: %v", err)
	}
	second, err := store.DeriveKey("plan-a", schedBase, map[string]string{"a": "1", "b": "2"})
	if err != nil {
		t.Fatalf("DeriveKey reordered map failed: %v", err)
	}
	if first == "" {
		t.Fatal("derived key is empty")
	}
	if first != second {
		t.Fatalf("derived key changed with map order: %q vs %q", first, second)
	}
}

func TestDeriveKeyDiffersOnParamChange(t *testing.T) {
	store := mustKeyStore(t, time.Hour, 64)
	base, err := store.DeriveKey("plan-a", schedBase, map[string]string{"region": "cn"})
	if err != nil {
		t.Fatalf("DeriveKey failed: %v", err)
	}
	changed, err := store.DeriveKey("plan-a", schedBase, map[string]string{"region": "us"})
	if err != nil {
		t.Fatalf("DeriveKey changed params failed: %v", err)
	}
	extended, err := store.DeriveKey("plan-a", schedBase, map[string]string{"region": "cn", "wave": "2"})
	if err != nil {
		t.Fatalf("DeriveKey extended params failed: %v", err)
	}
	if base == changed || base == extended || changed == extended {
		t.Fatalf("parameter changes must produce distinct keys, got %q %q %q", base, changed, extended)
	}
}

func TestDeriveKeyDiffersOnPlan(t *testing.T) {
	store := mustKeyStore(t, time.Hour, 64)
	params := map[string]string{"region": "cn"}
	first, err := store.DeriveKey("plan-a", schedBase, params)
	if err != nil {
		t.Fatalf("DeriveKey plan-a failed: %v", err)
	}
	second, err := store.DeriveKey("plan-b", schedBase, params)
	if err != nil {
		t.Fatalf("DeriveKey plan-b failed: %v", err)
	}
	if first == second {
		t.Fatalf("different plans share a key: %q", first)
	}
}

func TestDeriveKeyDiffersOnNominal(t *testing.T) {
	store := mustKeyStore(t, time.Hour, 64)
	params := map[string]string{"region": "cn"}
	first, err := store.DeriveKey("plan-a", schedBase, params)
	if err != nil {
		t.Fatalf("DeriveKey failed: %v", err)
	}
	second, err := store.DeriveKey("plan-a", schedBase.Add(time.Minute), params)
	if err != nil {
		t.Fatalf("DeriveKey shifted nominal failed: %v", err)
	}
	if first == second {
		t.Fatalf("different nominal instants share a key: %q", first)
	}
}

func TestSubmitCreatesCompletedOccurrence(t *testing.T) {
	store := mustKeyStore(t, time.Hour, 64)
	result := mustSubmit(t, store, "plan-a", schedBase, map[string]string{"region": "cn"}, "portal", schedBase)
	if result.Key == "" || result.RunID == "" {
		t.Fatalf("occurrence is missing key or run id: %+v", result)
	}
	if result.Attempt != 1 || result.State != impl.KeyStateComplete {
		t.Fatalf("first occurrence = %+v, want attempt 1 complete", result)
	}
	if result.Reused || result.PriorExpired {
		t.Fatalf("first occurrence must not be marked reused or expired: %+v", result)
	}
	looked, ok := store.LookupResult(result.Key)
	if !ok || looked.RunID != result.RunID {
		t.Fatalf("LookupResult = %+v, %v; want run %q", looked, ok, result.RunID)
	}
	if state := store.KeyState(result.Key); state != impl.KeyStateComplete {
		t.Fatalf("KeyState = %q, want complete", state)
	}
}

func TestSubmitSameKeyReusesWithinRetention(t *testing.T) {
	store := mustKeyStore(t, time.Hour, 64)
	params := map[string]string{"region": "cn"}
	first := mustSubmit(t, store, "plan-a", schedBase, params, "portal", schedBase)
	second := mustSubmit(t, store, "plan-a", schedBase, params, "portal", schedBase.Add(time.Minute))
	if second.Key != first.Key || second.RunID != first.RunID {
		t.Fatalf("resubmission produced a different occurrence: %+v vs %+v", first, second)
	}
	if !second.Reused || second.Attempt != 1 {
		t.Fatalf("resubmission = %+v, want reused attempt 1", second)
	}
	if got := len(store.Occurrences("plan-a")); got != 1 {
		t.Fatalf("occurrence count = %d, want 1", got)
	}
}

func TestSubmitParamChangeCreatesSecondOccurrence(t *testing.T) {
	store := mustKeyStore(t, time.Hour, 64)
	first := mustSubmit(t, store, "plan-a", schedBase, map[string]string{"region": "cn"}, "portal", schedBase)
	second := mustSubmit(t, store, "plan-a", schedBase, map[string]string{"region": "us"}, "portal", schedBase.Add(time.Minute))
	if first.Key == second.Key {
		t.Fatalf("changed parameters reused key %q", first.Key)
	}
	if first.RunID == second.RunID {
		t.Fatalf("changed parameters reused run %q", first.RunID)
	}
	if got := len(store.Occurrences("plan-a")); got != 2 {
		t.Fatalf("occurrence count = %d, want 2", got)
	}
	old, ok := store.LookupResult(first.Key)
	if !ok || old.RunID != first.RunID {
		t.Fatalf("old result was replaced: %+v, %v", old, ok)
	}
}

func TestSubmitDifferentPlansDoNotShareKeys(t *testing.T) {
	store := mustKeyStore(t, time.Hour, 64)
	params := map[string]string{"region": "cn"}
	first := mustSubmit(t, store, "plan-a", schedBase, params, "portal", schedBase)
	second := mustSubmit(t, store, "plan-b", schedBase, params, "portal", schedBase.Add(time.Second))
	if first.Key == second.Key {
		t.Fatalf("different plans share key %q", first.Key)
	}
	if got := len(store.Occurrences("plan-a")); got != 1 {
		t.Fatalf("plan-a occurrence count = %d, want 1", got)
	}
	if got := len(store.Occurrences("plan-b")); got != 1 {
		t.Fatalf("plan-b occurrence count = %d, want 1", got)
	}
}

func TestLookupResultUnknownKey(t *testing.T) {
	store := mustKeyStore(t, time.Hour, 64)
	if result, ok := store.LookupResult("missing-key"); ok {
		t.Fatalf("LookupResult(missing-key) = %+v, want not found", result)
	}
	if state := store.KeyState("missing-key"); state != impl.KeyStateUnknown {
		t.Fatalf("KeyState(missing-key) = %q, want unknown", state)
	}
}

func TestRetireKeyMarksExpired(t *testing.T) {
	store := mustKeyStore(t, time.Hour, 64)
	result := mustSubmit(t, store, "plan-a", schedBase, map[string]string{"region": "cn"}, "portal", schedBase)
	if err := store.RetireKey(result.Key, schedBase.Add(time.Minute)); err != nil {
		t.Fatalf("RetireKey failed: %v", err)
	}
	if state := store.KeyState(result.Key); state != impl.KeyStateExpired {
		t.Fatalf("KeyState after retire = %q, want expired", state)
	}
	if err := store.RetireKey("missing-key", schedBase); !errors.Is(err, impl.ErrKeyNotFound) {
		t.Fatalf("RetireKey(missing) error = %v, want ErrKeyNotFound", err)
	}
}

func TestSubmitAfterRetentionStartsNewAttempt(t *testing.T) {
	store := mustKeyStore(t, 30*time.Minute, 64)
	params := map[string]string{"region": "cn"}
	first := mustSubmit(t, store, "plan-a", schedBase, params, "portal", schedBase)
	second := mustSubmit(t, store, "plan-a", schedBase, params, "portal", schedBase.Add(31*time.Minute))
	if second.RunID == first.RunID {
		t.Fatalf("expired key reused run %q", first.RunID)
	}
	if second.Attempt != 2 || !second.PriorExpired || second.Reused {
		t.Fatalf("post-retention result = %+v, want attempt 2 with prior expired", second)
	}
	if got := len(store.Occurrences("plan-a")); got != 2 {
		t.Fatalf("occurrence count = %d, want 2", got)
	}
}

func TestSubmitAfterRetireStartsNewAttempt(t *testing.T) {
	store := mustKeyStore(t, time.Hour, 64)
	params := map[string]string{"region": "cn"}
	first := mustSubmit(t, store, "plan-a", schedBase, params, "portal", schedBase)
	if err := store.RetireKey(first.Key, schedBase.Add(time.Second)); err != nil {
		t.Fatalf("RetireKey failed: %v", err)
	}
	second := mustSubmit(t, store, "plan-a", schedBase, params, "portal", schedBase.Add(time.Minute))
	if second.Attempt != 2 || !second.PriorExpired {
		t.Fatalf("resubmission after retire = %+v, want attempt 2 with prior expired", second)
	}
	if second.RunID == first.RunID {
		t.Fatalf("retired key reused run %q", first.RunID)
	}
}

func TestSnapshotRestoreKeepsRetentionWindow(t *testing.T) {
	store := mustKeyStore(t, 30*time.Minute, 64)
	params := map[string]string{"region": "cn"}
	first := mustSubmit(t, store, "plan-a", schedBase, params, "portal", schedBase)
	data, err := store.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := mustKeyStore(t, 30*time.Minute, 64)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if looked, ok := restored.LookupResult(first.Key); !ok || looked.RunID != first.RunID {
		t.Fatalf("restored lookup = %+v, %v; want run %q", looked, ok, first.RunID)
	}
	second := mustSubmit(t, restored, "plan-a", schedBase, params, "portal", schedBase.Add(10*time.Minute))
	if !second.Reused || second.RunID != first.RunID {
		t.Fatalf("post-restore resubmission = %+v, want reuse of %q", second, first.RunID)
	}
}

func TestOccurrencesScopedToPlan(t *testing.T) {
	store := mustKeyStore(t, time.Hour, 64)
	mustSubmit(t, store, "plan-a", schedBase, map[string]string{"region": "cn"}, "portal", schedBase)
	mustSubmit(t, store, "plan-a", schedBase, map[string]string{"region": "us"}, "portal", schedBase.Add(time.Second))
	mustSubmit(t, store, "plan-b", schedBase, map[string]string{"region": "cn"}, "portal", schedBase.Add(2*time.Second))
	if got := len(store.Occurrences("plan-a")); got != 2 {
		t.Fatalf("plan-a occurrence count = %d, want 2", got)
	}
	if got := len(store.Occurrences("plan-b")); got != 1 {
		t.Fatalf("plan-b occurrence count = %d, want 1", got)
	}
}

func TestConcurrentSubmitSameKeyYieldsOneRun(t *testing.T) {
	store := mustKeyStore(t, time.Hour, 64)
	params := map[string]string{"region": "cn"}
	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	runIDs := make([]string, 0, workers)
	errs := make([]error, 0, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			result, err := store.SubmitOccurrence("plan-a", schedBase, params, "portal", schedBase)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
				return
			}
			runIDs = append(runIDs, result.RunID)
		}(i)
	}
	wg.Wait()
	if len(errs) != 0 {
		t.Fatalf("concurrent submissions failed: %v", errs)
	}
	if len(runIDs) != workers {
		t.Fatalf("collected %d run ids, want %d", len(runIDs), workers)
	}
	for _, runID := range runIDs {
		if runID != runIDs[0] {
			t.Fatalf("concurrent submissions produced different runs: %v", runIDs)
		}
	}
	if got := len(store.Occurrences("plan-a")); got != 1 {
		t.Fatalf("occurrence count = %d, want 1", got)
	}
}
