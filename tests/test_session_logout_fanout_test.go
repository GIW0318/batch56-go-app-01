package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-session-07"
)

func newFanout(t *testing.T) *impl.LogoutRevocationSets {
	t.Helper()
	fanout := impl.NewLogoutRevocationSets()
	if fanout == nil {
		t.Fatalf("NewLogoutRevocationSets returned nil")
	}
	return fanout
}

func mustDevice(t *testing.T, fanout *impl.LogoutRevocationSets, deviceID, accountID string) {
	t.Helper()
	if err := fanout.RegisterDevice(deviceID, accountID); err != nil {
		t.Fatalf("RegisterDevice(%q, %q) failed: %v", deviceID, accountID, err)
	}
}

func mustSession(t *testing.T, fanout *impl.LogoutRevocationSets, deviceID, sessionID string, epoch int64) {
	t.Helper()
	if err := fanout.RegisterSession(deviceID, sessionID, epoch); err != nil {
		t.Fatalf("RegisterSession(%q, %q, %d) failed: %v", deviceID, sessionID, epoch, err)
	}
}

func mustLogout(t *testing.T, fanout *impl.LogoutRevocationSets, eventID, accountID, scope, target string, epoch int64) impl.LogoutEvent {
	t.Helper()
	event, err := fanout.AppendLogout(eventID, accountID, scope, target, epoch)
	if err != nil {
		t.Fatalf("AppendLogout(%q, %q, %q, %q, %d) failed: %v", eventID, accountID, scope, target, epoch, err)
	}
	return event
}

func mustMerge(t *testing.T, fanout *impl.LogoutRevocationSets, deviceID, eventID string) impl.DeviceState {
	t.Helper()
	state, err := fanout.MergeIntoDevice(deviceID, eventID)
	if err != nil {
		t.Fatalf("MergeIntoDevice(%q, %q) failed: %v", deviceID, eventID, err)
	}
	return state
}

func mustDeviceState(t *testing.T, fanout *impl.LogoutRevocationSets, deviceID string) impl.DeviceState {
	t.Helper()
	state, err := fanout.GetDevice(deviceID)
	if err != nil {
		t.Fatalf("GetDevice(%q) failed: %v", deviceID, err)
	}
	return state
}

func equalStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestRegisterDeviceRejectsDuplicate(t *testing.T) {
	fanout := newFanout(t)
	mustDevice(t, fanout, "device-1", "acct-1")
	if err := fanout.RegisterDevice("device-1", "acct-1"); !errors.Is(err, impl.ErrDeviceExists) {
		t.Fatalf("duplicate device error = %v, want ErrDeviceExists", err)
	}
	if err := fanout.RegisterDevice("", "acct-1"); !errors.Is(err, impl.ErrInvalidDevice) {
		t.Fatalf("empty device error = %v, want ErrInvalidDevice", err)
	}
}

func TestRegisterSessionRejectsDuplicate(t *testing.T) {
	fanout := newFanout(t)
	mustDevice(t, fanout, "device-1", "acct-1")
	mustSession(t, fanout, "device-1", "sess-1", 1)
	if err := fanout.RegisterSession("device-1", "sess-1", 1); !errors.Is(err, impl.ErrSessionExists) {
		t.Fatalf("duplicate session error = %v, want ErrSessionExists", err)
	}
	if err := fanout.RegisterSession("device-1", "sess-2", -1); !errors.Is(err, impl.ErrInvalidSession) {
		t.Fatalf("negative epoch error = %v, want ErrInvalidSession", err)
	}
	if err := fanout.RegisterSession("device-404", "sess-3", 1); !errors.Is(err, impl.ErrDeviceNotFound) {
		t.Fatalf("unknown device error = %v, want ErrDeviceNotFound", err)
	}
}

func TestAppendLogoutRejectsUnknownScope(t *testing.T) {
	fanout := newFanout(t)
	mustDevice(t, fanout, "device-1", "acct-1")
	mustSession(t, fanout, "device-1", "sess-1", 1)
	if _, err := fanout.AppendLogout("ev-1", "acct-1", "tenant", "acct-1", 1); !errors.Is(err, impl.ErrInvalidScope) {
		t.Fatalf("unknown scope error = %v, want ErrInvalidScope", err)
	}
	if _, err := fanout.AppendLogout("ev-2", "acct-1", impl.ScopeSession, "sess-404", 1); !errors.Is(err, impl.ErrUnknownTarget) {
		t.Fatalf("unknown target error = %v, want ErrUnknownTarget", err)
	}
}

func TestAppendLogoutIsIdempotentByEventID(t *testing.T) {
	fanout := newFanout(t)
	mustDevice(t, fanout, "device-1", "acct-1")
	mustSession(t, fanout, "device-1", "sess-1", 1)
	mustSession(t, fanout, "device-1", "sess-2", 2)
	first := mustLogout(t, fanout, "ev-1", "acct-1", impl.ScopeSession, "sess-1", 1)
	second := mustLogout(t, fanout, "ev-1", "acct-1", impl.ScopeSession, "sess-1", 1)
	if first.Seq == 0 || second.Seq != first.Seq {
		t.Fatalf("event seq = %d then %d, want the same non-zero seq", first.Seq, second.Seq)
	}
	if _, err := fanout.AppendLogout("ev-1", "acct-1", impl.ScopeSession, "sess-2", 1); !errors.Is(err, impl.ErrEventExists) {
		t.Fatalf("conflicting event error = %v, want ErrEventExists", err)
	}
}

func TestBuildRevocationSetForSessionScope(t *testing.T) {
	fanout := newFanout(t)
	mustDevice(t, fanout, "device-1", "acct-1")
	mustSession(t, fanout, "device-1", "sess-1", 1)
	mustSession(t, fanout, "device-1", "sess-2", 2)
	mustLogout(t, fanout, "ev-1", "acct-1", impl.ScopeSession, "sess-2", 3)
	set, err := fanout.BuildRevocationSet("ev-1")
	if err != nil {
		t.Fatalf("BuildRevocationSet failed: %v", err)
	}
	if !equalStrings(set.Sessions, []string{"sess-2"}) {
		t.Fatalf("session scope set = %v, want [sess-2]", set.Sessions)
	}
	if set.AccountID != "acct-1" || set.Epoch != 3 {
		t.Fatalf("set = %+v, want account acct-1 at epoch 3", set)
	}
}

func TestBuildRevocationSetForDeviceScope(t *testing.T) {
	fanout := newFanout(t)
	mustDevice(t, fanout, "device-1", "acct-1")
	mustDevice(t, fanout, "device-2", "acct-1")
	mustSession(t, fanout, "device-1", "sess-1", 1)
	mustSession(t, fanout, "device-1", "sess-2", 2)
	mustSession(t, fanout, "device-2", "sess-3", 3)
	mustLogout(t, fanout, "ev-1", "acct-1", impl.ScopeDevice, "device-1", 4)
	set, err := fanout.BuildRevocationSet("ev-1")
	if err != nil {
		t.Fatalf("BuildRevocationSet failed: %v", err)
	}
	if !equalStrings(set.Sessions, []string{"sess-1", "sess-2"}) {
		t.Fatalf("device scope set = %v, want [sess-1 sess-2]", set.Sessions)
	}
}

func TestBuildRevocationSetForAccountScopeListsAllSessions(t *testing.T) {
	fanout := newFanout(t)
	mustDevice(t, fanout, "device-1", "acct-1")
	mustDevice(t, fanout, "device-2", "acct-1")
	mustSession(t, fanout, "device-1", "sess-1", 1)
	mustSession(t, fanout, "device-2", "sess-2", 2)
	mustSession(t, fanout, "device-2", "sess-3", 3)
	mustLogout(t, fanout, "ev-1", "acct-1", impl.ScopeAccount, "acct-1", 5)
	set, err := fanout.BuildRevocationSet("ev-1")
	if err != nil {
		t.Fatalf("BuildRevocationSet failed: %v", err)
	}
	if !equalStrings(set.Sessions, []string{"sess-1", "sess-2", "sess-3"}) {
		t.Fatalf("account scope set = %v, want all three sessions sorted", set.Sessions)
	}
}

func TestMergeIntoDeviceUnionsAndCountsCleanupOnce(t *testing.T) {
	fanout := newFanout(t)
	mustDevice(t, fanout, "device-1", "acct-1")
	mustSession(t, fanout, "device-1", "sess-1", 1)
	mustSession(t, fanout, "device-1", "sess-2", 2)
	mustLogout(t, fanout, "ev-1", "acct-1", impl.ScopeDevice, "device-1", 2)
	mustSession(t, fanout, "device-1", "sess-3", 3)
	mustLogout(t, fanout, "ev-2", "acct-1", impl.ScopeSession, "sess-3", 3)
	first := mustMerge(t, fanout, "device-1", "ev-1")
	if !equalStrings(first.Revoked, []string{"sess-1", "sess-2"}) || first.Cleanups != 1 {
		t.Fatalf("state after first merge = %+v, want two sessions and one cleanup", first)
	}
	repeated := mustMerge(t, fanout, "device-1", "ev-1")
	if !equalStrings(repeated.Revoked, first.Revoked) || repeated.Cleanups != 1 {
		t.Fatalf("state after repeated merge = %+v, want unchanged set and one cleanup", repeated)
	}
	third := mustMerge(t, fanout, "device-1", "ev-2")
	if !equalStrings(third.Revoked, []string{"sess-1", "sess-2", "sess-3"}) || third.Cleanups != 2 {
		t.Fatalf("state after second event = %+v, want three sessions and two cleanups", third)
	}
}

func TestMergeOrderDoesNotChangeUnion(t *testing.T) {
	build := func(reverse bool) []string {
		fanout := newFanout(t)
		mustDevice(t, fanout, "device-1", "acct-1")
		mustSession(t, fanout, "device-1", "sess-1", 1)
		mustSession(t, fanout, "device-1", "sess-2", 2)
		mustLogout(t, fanout, "ev-1", "acct-1", impl.ScopeSession, "sess-1", 2)
		mustLogout(t, fanout, "ev-2", "acct-1", impl.ScopeSession, "sess-2", 3)
		if reverse {
			mustMerge(t, fanout, "device-1", "ev-2")
			mustMerge(t, fanout, "device-1", "ev-1")
		} else {
			mustMerge(t, fanout, "device-1", "ev-1")
			mustMerge(t, fanout, "device-1", "ev-2")
		}
		return fanout.QueryRevoked("device-1")
	}
	forward := build(false)
	backward := build(true)
	if !equalStrings(forward, []string{"sess-1", "sess-2"}) {
		t.Fatalf("forward order set = %v, want [sess-1 sess-2]", forward)
	}
	if !equalStrings(backward, forward) {
		t.Fatalf("reverse order set = %v, want %v", backward, forward)
	}
}

func TestApplyScopeRejectsNarrowing(t *testing.T) {
	fanout := newFanout(t)
	mustDevice(t, fanout, "device-1", "acct-1")
	mustSession(t, fanout, "device-1", "sess-1", 1)
	mustSession(t, fanout, "device-1", "sess-2", 2)
	mustLogout(t, fanout, "ev-1", "acct-1", impl.ScopeDevice, "device-1", 2)
	mustMerge(t, fanout, "device-1", "ev-1")
	if err := fanout.ApplyScope("device-1", impl.ScopeSession, []string{"sess-1"}); !errors.Is(err, impl.ErrScopeNarrowing) {
		t.Fatalf("narrowing scope error = %v, want ErrScopeNarrowing", err)
	}
	if err := fanout.ApplyScope("device-1", impl.ScopeDevice, []string{"sess-1", "sess-2"}); err != nil {
		t.Fatalf("widening scope error = %v, want nil", err)
	}
}

func TestApplyScopeSessionRequiresSingleSession(t *testing.T) {
	fanout := newFanout(t)
	mustDevice(t, fanout, "device-1", "acct-1")
	mustSession(t, fanout, "device-1", "sess-1", 1)
	mustSession(t, fanout, "device-1", "sess-2", 2)
	if err := fanout.ApplyScope("device-1", impl.ScopeSession, []string{"sess-1", "sess-2"}); !errors.Is(err, impl.ErrInvalidScope) {
		t.Fatalf("two-session scope error = %v, want ErrInvalidScope", err)
	}
	if err := fanout.ApplyScope("device-1", "tenant", []string{"sess-1"}); !errors.Is(err, impl.ErrInvalidScope) {
		t.Fatalf("unknown scope error = %v, want ErrInvalidScope", err)
	}
}

func TestSealEventBlocksConflictingReappend(t *testing.T) {
	fanout := newFanout(t)
	mustDevice(t, fanout, "device-1", "acct-1")
	mustSession(t, fanout, "device-1", "sess-1", 1)
	mustLogout(t, fanout, "ev-1", "acct-1", impl.ScopeSession, "sess-1", 1)
	sealed, err := fanout.SealEvent("ev-1")
	if err != nil {
		t.Fatalf("SealEvent failed: %v", err)
	}
	if !sealed.Sealed {
		t.Fatalf("sealed event = %+v, want the sealed flag", sealed)
	}
	if _, err := fanout.AppendLogout("ev-1", "acct-1", impl.ScopeSession, "sess-1", 2); !errors.Is(err, impl.ErrEventSealed) {
		t.Fatalf("conflicting append to sealed event error = %v, want ErrEventSealed", err)
	}
	if _, err := fanout.SealEvent("ev-1"); !errors.Is(err, impl.ErrEventSealed) {
		t.Fatalf("second seal error = %v, want ErrEventSealed", err)
	}
	set, err := fanout.BuildRevocationSet("ev-1")
	if err != nil || !equalStrings(set.Sessions, []string{"sess-1"}) {
		t.Fatalf("sealed set = %+v, %v, want [sess-1]", set, err)
	}
}

func TestReconcileWatermarkRejectsRegression(t *testing.T) {
	fanout := newFanout(t)
	mustDevice(t, fanout, "device-1", "acct-1")
	mustSession(t, fanout, "device-1", "sess-1", 1)
	mustSession(t, fanout, "device-1", "sess-2", 5)
	advanced, err := fanout.ReconcileWatermark("device-1", 3)
	if err != nil {
		t.Fatalf("ReconcileWatermark(3) failed: %v", err)
	}
	if advanced.Watermark != 3 || !equalStrings(advanced.Revoked, []string{"sess-1"}) {
		t.Fatalf("state after advance = %+v, want watermark 3 with sess-1 revoked", advanced)
	}
	if _, err := fanout.ReconcileWatermark("device-1", 2); !errors.Is(err, impl.ErrEpochRegression) {
		t.Fatalf("regression error = %v, want ErrEpochRegression", err)
	}
	if got := mustDeviceState(t, fanout, "device-1").Watermark; got != 3 {
		t.Fatalf("watermark after rejected regression = %d, want 3", got)
	}
	second, err := fanout.ReconcileWatermark("device-1", 6)
	if err != nil {
		t.Fatalf("ReconcileWatermark(6) failed: %v", err)
	}
	if !equalStrings(second.Revoked, []string{"sess-1", "sess-2"}) {
		t.Fatalf("state after second advance = %+v, want both sessions revoked", second)
	}
}

func TestDetectMissingFillsSessionsBelowWatermark(t *testing.T) {
	fanout := newFanout(t)
	mustDevice(t, fanout, "device-1", "acct-1")
	mustSession(t, fanout, "device-1", "sess-1", 1)
	mustSession(t, fanout, "device-1", "sess-2", 5)
	mustLogout(t, fanout, "ev-1", "acct-1", impl.ScopeSession, "sess-2", 3)
	merged := mustMerge(t, fanout, "device-1", "ev-1")
	if merged.Watermark != 3 {
		t.Fatalf("watermark after merge = %d, want 3", merged.Watermark)
	}
	missing := fanout.DetectMissing("device-1")
	if !equalStrings(missing, []string{"sess-1"}) {
		t.Fatalf("missing = %v, want [sess-1] below the watermark", missing)
	}
	filled, err := fanout.ReconcileWatermark("device-1", 4)
	if err != nil {
		t.Fatalf("ReconcileWatermark failed: %v", err)
	}
	if !equalStrings(filled.Revoked, []string{"sess-1", "sess-2"}) {
		t.Fatalf("revoked after fill = %v, want both sessions", filled.Revoked)
	}
	if got := fanout.DetectMissing("device-1"); len(got) != 0 {
		t.Fatalf("missing after fill = %v, want none", got)
	}
}

func TestConcurrentMergeKeepsAllSessions(t *testing.T) {
	fanout := newFanout(t)
	mustDevice(t, fanout, "device-1", "acct-1")
	const workers = 8
	sessions := make([]string, workers)
	for i := 0; i < workers; i++ {
		session := "sess-" + string(rune('a'+i))
		sessions[i] = session
		mustSession(t, fanout, "device-1", session, 1)
		mustLogout(t, fanout, "ev-"+string(rune('a'+i)), "acct-1", impl.ScopeSession, session, 2)
	}
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			eventID := "ev-" + string(rune('a'+index))
			if _, err := fanout.MergeIntoDevice("device-1", eventID); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent merge failed: %v", err)
	}
	revoked := fanout.QueryRevoked("device-1")
	if len(revoked) != workers {
		t.Fatalf("revoked = %v, want %d sessions", revoked, workers)
	}
	state := mustDeviceState(t, fanout, "device-1")
	if state.Cleanups != workers {
		t.Fatalf("cleanups = %d, want %d", state.Cleanups, workers)
	}
}
