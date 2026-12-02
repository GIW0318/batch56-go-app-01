package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch56-go-app-scheduler-09"
)

func TestRetentionBoundaryIsExclusiveAndUnique(t *testing.T) {
	store := mustKeyStore(t, 30*time.Minute, 8)
	params := map[string]string{"region": "cn"}
	first := mustSubmit(t, store, "plan-a", schedBase, params, "portal", schedBase)

	atDeadline := mustSubmit(t, store, "plan-a", schedBase, params, "batch", schedBase.Add(30*time.Minute))
	if atDeadline.Reused || atDeadline.Attempt != 2 || !atDeadline.PriorExpired {
		t.Fatalf("submission at deadline = %+v, want a new attempt", atDeadline)
	}
	if atDeadline.RunID == first.RunID {
		t.Fatalf("submission at deadline reused expired run %q", first.RunID)
	}

	again := mustSubmit(t, store, "plan-a", schedBase, params, "batch", schedBase.Add(30*time.Minute))
	if !again.Reused || again.RunID != atDeadline.RunID || again.Attempt != 2 {
		t.Fatalf("same-instant resubmission = %+v, want reuse of %q", again, atDeadline.RunID)
	}
	if got := len(store.Occurrences("plan-a")); got != 2 {
		t.Fatalf("occurrence count = %d, want 2", got)
	}
}

func TestKeyLimitRejectsNewKeysButNotRegisteredOnes(t *testing.T) {
	store := mustKeyStore(t, time.Hour, 2)
	first := mustSubmit(t, store, "plan-a", schedBase, map[string]string{"region": "cn"}, "portal", schedBase)
	mustSubmit(t, store, "plan-a", schedBase, map[string]string{"region": "us"}, "portal", schedBase)

	_, err := store.SubmitOccurrence("plan-a", schedBase, map[string]string{"region": "eu"}, "portal", schedBase)
	if !errors.Is(err, impl.ErrKeyLimitReached) {
		t.Fatalf("third key error = %v, want ErrKeyLimitReached", err)
	}

	reused := mustSubmit(t, store, "plan-a", schedBase, map[string]string{"region": "cn"}, "portal", schedBase.Add(time.Minute))
	if !reused.Reused || reused.Key != first.Key {
		t.Fatalf("registered key after limit = %+v, want reuse of %q", reused, first.Key)
	}
}

func TestSnapshotPreservesRetiredStateAndRunSequence(t *testing.T) {
	store := mustKeyStore(t, time.Hour, 8)
	params := map[string]string{"region": "cn"}
	first := mustSubmit(t, store, "plan-a", schedBase, params, "portal", schedBase)
	if err := store.RetireKey(first.Key, schedBase.Add(time.Minute)); err != nil {
		t.Fatalf("RetireKey failed: %v", err)
	}

	data, err := store.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := mustKeyStore(t, time.Hour, 8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if state := restored.KeyState(first.Key); state != impl.KeyStateExpired {
		t.Fatalf("restored state = %q, want expired", state)
	}

	next := mustSubmit(t, restored, "plan-a", schedBase, params, "portal", schedBase.Add(2*time.Minute))
	if next.Attempt != 2 || next.RunID == first.RunID || !next.PriorExpired {
		t.Fatalf("post-restore submission = %+v, want new attempt 2", next)
	}
	if got := len(restored.Occurrences("plan-a")); got != 2 {
		t.Fatalf("restored occurrence count = %d, want 2", got)
	}
}

func TestSourceAndLocationDoNotChangeIdentity(t *testing.T) {
	store := mustKeyStore(t, time.Hour, 8)
	params := map[string]string{"region": "cn"}
	cst := time.FixedZone("CST", 8*60*60)
	utc := schedBase
	local := utc.In(cst)

	derivedUTC, err := store.DeriveKey("plan-a", utc, params)
	if err != nil {
		t.Fatalf("DeriveKey UTC failed: %v", err)
	}
	derivedLocal, err := store.DeriveKey("plan-a", local, params)
	if err != nil {
		t.Fatalf("DeriveKey local failed: %v", err)
	}
	if derivedUTC != derivedLocal {
		t.Fatalf("same instant in different locations derived %q vs %q", derivedUTC, derivedLocal)
	}

	first := mustSubmit(t, store, "plan-a", local, params, "portal", utc)
	second := mustSubmit(t, store, "plan-a", utc, params, "open-api", utc.Add(time.Minute))
	if first.Key != second.Key || first.RunID != second.RunID || !second.Reused {
		t.Fatalf("source/location changed identity: %+v vs %+v", first, second)
	}
	if got := len(store.Occurrences("plan-a")); got != 1 {
		t.Fatalf("occurrence count = %d, want 1", got)
	}
}
