package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-session-01"
)

func newEvictor(t *testing.T) *impl.DeviceSlotEvictor {
	t.Helper()
	d := impl.NewDeviceSlotEvictor()
	if d == nil {
		t.Fatal("NewDeviceSlotEvictor returned nil")
	}
	return d
}

func mustLimit(t *testing.T, d *impl.DeviceSlotEvictor, account string, limit int) {
	t.Helper()
	if err := d.SetSlotLimit(account, limit); err != nil {
		t.Fatalf("SetSlotLimit(%q, %d) failed: %v", account, limit, err)
	}
}

func mustRegister(t *testing.T, d *impl.DeviceSlotEvictor, account, device, fingerprint string, trusted bool, at int64) impl.Device {
	t.Helper()
	dev, err := d.RegisterDevice(account, device, fingerprint, trusted, at)
	if err != nil {
		t.Fatalf("RegisterDevice(%q, %q) failed: %v", account, device, err)
	}
	return dev
}

func mustOccupy(t *testing.T, d *impl.DeviceSlotEvictor, account, device string, at int64) impl.Session {
	t.Helper()
	session, err := d.OccupySlot(account, device, at)
	if err != nil {
		t.Fatalf("OccupySlot(%q, %q, %d) failed: %v", account, device, at, err)
	}
	return session
}

func mustRenew(t *testing.T, d *impl.DeviceSlotEvictor, sessionID string, at int64) impl.Session {
	t.Helper()
	session, err := d.RenewSession(sessionID, at)
	if err != nil {
		t.Fatalf("RenewSession(%q, %d) failed: %v", sessionID, at, err)
	}
	return session
}

func mustSlotState(t *testing.T, d *impl.DeviceSlotEvictor, account string) impl.SlotView {
	t.Helper()
	view, err := d.SlotState(account)
	if err != nil {
		t.Fatalf("SlotState(%q) failed: %v", account, err)
	}
	return view
}

func mustExplain(t *testing.T, d *impl.DeviceSlotEvictor, account string) impl.Eviction {
	t.Helper()
	eviction, ok := d.ExplainEviction(account)
	if !ok {
		t.Fatalf("ExplainEviction(%q) reported no eviction", account)
	}
	return eviction
}

func TestOccupyWithinLimitCreatesDistinctSessions(t *testing.T) {
	d := newEvictor(t)
	mustLimit(t, d, "acct", 3)
	mustRegister(t, d, "acct", "d1", "fp1", true, 1)
	mustRegister(t, d, "acct", "d2", "fp2", true, 2)
	mustRegister(t, d, "acct", "d3", "fp3", true, 3)
	first := mustOccupy(t, d, "acct", "d1", 10)
	second := mustOccupy(t, d, "acct", "d2", 20)
	third := mustOccupy(t, d, "acct", "d3", 30)
	if first.SessionID == second.SessionID || second.SessionID == third.SessionID {
		t.Fatalf("session ids are not distinct: %q %q %q", first.SessionID, second.SessionID, third.SessionID)
	}
	if first.State != impl.SessionActive || first.CreatedAt != 10 || first.LastActiveAt != 10 {
		t.Fatalf("first session = %+v, want an active session created at 10", first)
	}
	view := mustSlotState(t, d, "acct")
	if view.Limit != 3 || view.Occupied != 3 || view.Reserved != 0 {
		t.Fatalf("slot view = %+v, want three occupied slots of a limit of three", view)
	}
	active := d.ListActive("acct")
	if len(active) != 3 || active[0].DeviceID != "d1" || active[2].DeviceID != "d3" {
		t.Fatalf("active sessions = %+v, want d1 to d3 in creation order", active)
	}
	again := mustRegister(t, d, "acct", "d1", "fp1", true, 99)
	if again.FirstSeenAt != 1 {
		t.Fatalf("re-registered device first seen = %d, want the original 1", again.FirstSeenAt)
	}
}

func TestLimitEvictionPrefersUntrustedDevice(t *testing.T) {
	d := newEvictor(t)
	mustLimit(t, d, "acct", 2)
	mustRegister(t, d, "acct", "x", "fpX", true, 1)
	mustRegister(t, d, "acct", "y", "fpY", false, 2)
	mustRegister(t, d, "acct", "z", "fpZ", true, 3)
	mustOccupy(t, d, "acct", "x", 10)
	untrusted := mustOccupy(t, d, "acct", "y", 20)
	mustOccupy(t, d, "acct", "z", 30)
	eviction := mustExplain(t, d, "acct")
	if eviction.DeviceID != "y" || eviction.SessionID != untrusted.SessionID {
		t.Fatalf("eviction = %+v, want the untrusted device y", eviction)
	}
	if eviction.Reason != impl.ReasonUntrusted {
		t.Fatalf("eviction reason = %q, want %q", eviction.Reason, impl.ReasonUntrusted)
	}
	view := mustSlotState(t, d, "acct")
	if view.Occupied != 2 {
		t.Fatalf("occupied slots = %d, want 2 after the eviction", view.Occupied)
	}
	for _, session := range d.ListActive("acct") {
		if session.SessionID == untrusted.SessionID {
			t.Fatalf("evicted session %q is still listed as active", session.SessionID)
		}
	}
}

func TestEvictionUsesActivityThenCreation(t *testing.T) {
	d := newEvictor(t)
	mustLimit(t, d, "acct", 2)
	mustRegister(t, d, "acct", "a", "fpA", true, 1)
	mustRegister(t, d, "acct", "b", "fpB", true, 2)
	mustRegister(t, d, "acct", "c", "fpC", true, 3)
	older := mustOccupy(t, d, "acct", "a", 10)
	mustRenew(t, d, older.SessionID, 30)
	newer := mustOccupy(t, d, "acct", "b", 20)
	mustOccupy(t, d, "acct", "c", 40)
	eviction := mustExplain(t, d, "acct")
	if eviction.DeviceID != "b" || eviction.SessionID != newer.SessionID {
		t.Fatalf("eviction = %+v, want the least recently active device b", eviction)
	}
	if eviction.Reason != impl.ReasonLeastActive {
		t.Fatalf("eviction reason = %q, want %q", eviction.Reason, impl.ReasonLeastActive)
	}
}

func TestEvictionTieBreaksOnCreationTime(t *testing.T) {
	d := newEvictor(t)
	mustLimit(t, d, "acct", 2)
	mustRegister(t, d, "acct", "a", "fpA", true, 1)
	mustRegister(t, d, "acct", "b", "fpB", true, 2)
	mustRegister(t, d, "acct", "c", "fpC", true, 3)
	mustOccupy(t, d, "acct", "a", 20)
	oldest := mustOccupy(t, d, "acct", "b", 10)
	mustRenew(t, d, oldest.SessionID, 20)
	mustOccupy(t, d, "acct", "c", 40)
	eviction := mustExplain(t, d, "acct")
	if eviction.SessionID != oldest.SessionID || eviction.DeviceID != "b" {
		t.Fatalf("eviction = %+v, want the session created earliest", eviction)
	}
}

func TestReuseSlotKeepsOneSlot(t *testing.T) {
	d := newEvictor(t)
	mustLimit(t, d, "acct", 3)
	mustRegister(t, d, "acct", "d1", "fp1", true, 1)
	first := mustOccupy(t, d, "acct", "d1", 10)
	reused, err := d.ReuseSlot("acct", "d1", 25)
	if err != nil {
		t.Fatalf("ReuseSlot failed: %v", err)
	}
	if reused.SessionID != first.SessionID {
		t.Fatalf("reused session id = %q, want the original %q", reused.SessionID, first.SessionID)
	}
	if reused.LastActiveAt != 25 {
		t.Fatalf("reused last active = %d, want 25", reused.LastActiveAt)
	}
	view := mustSlotState(t, d, "acct")
	if view.Occupied != 1 {
		t.Fatalf("occupied slots = %d, want one after three logins of the same device", view.Occupied)
	}
	if active := d.ListActive("acct"); len(active) != 1 {
		t.Fatalf("active sessions = %d, want 1", len(active))
	}
}

func TestReuseSlotRejectsUnknownDeviceOrSession(t *testing.T) {
	d := newEvictor(t)
	mustRegister(t, d, "acct", "d1", "fp1", true, 1)
	if _, err := d.ReuseSlot("acct", "d1", 10); !errors.Is(err, impl.ErrNoActiveSession) {
		t.Fatalf("reuse without a session error = %v, want ErrNoActiveSession", err)
	}
	if _, err := d.ReuseSlot("acct", "ghost", 10); !errors.Is(err, impl.ErrDeviceNotFound) {
		t.Fatalf("reuse of an unregistered device error = %v, want ErrDeviceNotFound", err)
	}
	if _, err := d.RegisterDevice("", "d1", "fp1", true, 1); !errors.Is(err, impl.ErrInvalidAccount) {
		t.Fatalf("blank account error = %v, want ErrInvalidAccount", err)
	}
	if _, err := d.RegisterDevice("acct", "", "fp1", true, 1); !errors.Is(err, impl.ErrInvalidDevice) {
		t.Fatalf("blank device error = %v, want ErrInvalidDevice", err)
	}
}

func TestEvictedSessionCannotBeRenewed(t *testing.T) {
	d := newEvictor(t)
	mustLimit(t, d, "acct", 1)
	mustRegister(t, d, "acct", "a", "fpA", true, 1)
	mustRegister(t, d, "acct", "b", "fpB", true, 2)
	evicted := mustOccupy(t, d, "acct", "a", 10)
	mustOccupy(t, d, "acct", "b", 20)
	view := mustSlotState(t, d, "acct")
	if view.Occupied != 1 {
		t.Fatalf("occupied slots = %d, want 1", view.Occupied)
	}
	eviction := mustExplain(t, d, "acct")
	if eviction.RevocationGen != 1 {
		t.Fatalf("revocation generation = %d, want 1", eviction.RevocationGen)
	}
	if _, err := d.RenewSession(evicted.SessionID, 30); !errors.Is(err, impl.ErrSessionNotActive) {
		t.Fatalf("renew of an evicted session error = %v, want ErrSessionNotActive", err)
	}
	if _, err := d.ReuseSlot("acct", "a", 40); !errors.Is(err, impl.ErrNoActiveSession) {
		t.Fatalf("reuse after eviction error = %v, want ErrNoActiveSession", err)
	}
}

func TestRenewSessionRefreshesActivity(t *testing.T) {
	d := newEvictor(t)
	mustLimit(t, d, "acct", 2)
	mustRegister(t, d, "acct", "a", "fpA", true, 1)
	session := mustOccupy(t, d, "acct", "a", 10)
	renewed := mustRenew(t, d, session.SessionID, 50)
	if renewed.LastActiveAt != 50 || renewed.State != impl.SessionActive {
		t.Fatalf("renewed session = %+v, want active at 50", renewed)
	}
	if _, err := d.RenewSession("ghost", 60); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("renew of an unknown session error = %v, want ErrSessionNotFound", err)
	}
}

func TestReleaseSlotFreesCapacity(t *testing.T) {
	d := newEvictor(t)
	mustLimit(t, d, "acct", 2)
	mustRegister(t, d, "acct", "a", "fpA", true, 1)
	mustRegister(t, d, "acct", "b", "fpB", true, 2)
	mustRegister(t, d, "acct", "c", "fpC", true, 3)
	first := mustOccupy(t, d, "acct", "a", 10)
	mustOccupy(t, d, "acct", "b", 20)
	if err := d.ReleaseSlot(first.SessionID, 30); err != nil {
		t.Fatalf("ReleaseSlot failed: %v", err)
	}
	if view := mustSlotState(t, d, "acct"); view.Occupied != 1 {
		t.Fatalf("occupied slots after release = %d, want 1", view.Occupied)
	}
	mustOccupy(t, d, "acct", "c", 40)
	if _, ok := d.ExplainEviction("acct"); ok {
		t.Fatal("a new login after a release evicted a session anyway")
	}
	if view := mustSlotState(t, d, "acct"); view.Occupied != 2 {
		t.Fatalf("occupied slots = %d, want 2 without eviction", view.Occupied)
	}
}

func TestReleaseSlotTwiceIsRejected(t *testing.T) {
	d := newEvictor(t)
	mustLimit(t, d, "acct", 2)
	mustRegister(t, d, "acct", "a", "fpA", true, 1)
	session := mustOccupy(t, d, "acct", "a", 10)
	if err := d.ReleaseSlot(session.SessionID, 20); err != nil {
		t.Fatalf("ReleaseSlot failed: %v", err)
	}
	if err := d.ReleaseSlot(session.SessionID, 30); !errors.Is(err, impl.ErrSessionNotActive) {
		t.Fatalf("second release error = %v, want ErrSessionNotActive", err)
	}
	if err := d.ReleaseSlot("ghost", 30); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("release of an unknown session error = %v, want ErrSessionNotFound", err)
	}
}

func TestReservedSlotSkipsLimitAndEviction(t *testing.T) {
	d := newEvictor(t)
	mustLimit(t, d, "acct", 1)
	mustRegister(t, d, "acct", "admin", "fpAdmin", true, 1)
	mustRegister(t, d, "acct", "a", "fpA", true, 2)
	mustRegister(t, d, "acct", "b", "fpB", true, 3)
	reserved, err := d.ReserveSlot("acct", "admin", 5)
	if err != nil {
		t.Fatalf("ReserveSlot failed: %v", err)
	}
	if reserved.State != impl.SessionReserved {
		t.Fatalf("reserved session state = %q, want %q", reserved.State, impl.SessionReserved)
	}
	mustOccupy(t, d, "acct", "a", 10)
	mustOccupy(t, d, "acct", "b", 20)
	eviction := mustExplain(t, d, "acct")
	if eviction.DeviceID != "a" {
		t.Fatalf("eviction = %+v, want the normal session of device a", eviction)
	}
	view := mustSlotState(t, d, "acct")
	if view.Occupied != 1 || view.Reserved != 1 {
		t.Fatalf("slot view = %+v, want one normal and one reserved session", view)
	}
	active := d.ListActive("acct")
	if len(active) != 2 {
		t.Fatalf("listed sessions = %d, want the normal and the reserved one", len(active))
	}
	var reservedState string
	for _, session := range active {
		if session.SessionID == reserved.SessionID {
			reservedState = session.State
		}
	}
	if reservedState != impl.SessionReserved {
		t.Fatalf("reserved session state after eviction = %q, want %q", reservedState, impl.SessionReserved)
	}
}

func TestEvictByPolicyExplainsVictim(t *testing.T) {
	d := newEvictor(t)
	mustLimit(t, d, "acct", 3)
	mustRegister(t, d, "acct", "x", "fpX", true, 1)
	mustRegister(t, d, "acct", "y", "fpY", false, 2)
	mustRegister(t, d, "acct", "admin", "fpAdmin", true, 3)
	mustOccupy(t, d, "acct", "x", 10)
	untrusted := mustOccupy(t, d, "acct", "y", 20)
	eviction, err := d.EvictByPolicy("acct", 30)
	if err != nil {
		t.Fatalf("EvictByPolicy failed: %v", err)
	}
	if eviction.DeviceID != "y" || eviction.SessionID != untrusted.SessionID || eviction.Reason != impl.ReasonUntrusted {
		t.Fatalf("eviction = %+v, want the untrusted device y", eviction)
	}
	if eviction.At != 30 || eviction.RevocationGen != 1 {
		t.Fatalf("eviction clock = %+v, want time 30 and generation 1", eviction)
	}
	explained := mustExplain(t, d, "acct")
	if explained.SessionID != eviction.SessionID {
		t.Fatalf("explained eviction = %+v, want the latest one", explained)
	}
	if _, err := d.EvictByPolicy("acct", 40); err != nil {
		t.Fatalf("second EvictByPolicy failed: %v", err)
	}
	if _, err := d.ReserveSlot("acct", "admin", 60); err != nil {
		t.Fatalf("ReserveSlot failed: %v", err)
	}
	if _, err := d.EvictByPolicy("acct", 70); !errors.Is(err, impl.ErrNoEvictionCandidate) {
		t.Fatalf("eviction with only reserved sessions error = %v, want ErrNoEvictionCandidate", err)
	}
}

func TestSetSlotLimitValidatesAndApplies(t *testing.T) {
	d := newEvictor(t)
	if err := d.SetSlotLimit("", 3); !errors.Is(err, impl.ErrInvalidAccount) {
		t.Fatalf("blank account error = %v, want ErrInvalidAccount", err)
	}
	if err := d.SetSlotLimit("acct", 0); !errors.Is(err, impl.ErrInvalidLimit) {
		t.Fatalf("zero limit error = %v, want ErrInvalidLimit", err)
	}
	mustLimit(t, d, "acct", 2)
	mustRegister(t, d, "acct", "a", "fpA", true, 1)
	mustRegister(t, d, "acct", "b", "fpB", true, 2)
	mustRegister(t, d, "acct", "c", "fpC", true, 3)
	mustOccupy(t, d, "acct", "a", 10)
	mustOccupy(t, d, "acct", "b", 20)
	if view := mustSlotState(t, d, "acct"); view.Limit != 2 {
		t.Fatalf("slot limit = %d, want 2", view.Limit)
	}
	mustOccupy(t, d, "acct", "c", 30)
	if _, ok := d.ExplainEviction("acct"); !ok {
		t.Fatal("the third login did not trigger an eviction under a limit of two")
	}
}

func TestListActiveScopedToAccount(t *testing.T) {
	d := newEvictor(t)
	mustLimit(t, d, "a", 2)
	mustLimit(t, d, "b", 2)
	mustRegister(t, d, "a", "da", "fpDa", true, 1)
	mustRegister(t, d, "b", "db", "fpDb", true, 2)
	left := mustOccupy(t, d, "a", "da", 10)
	right := mustOccupy(t, d, "b", "db", 20)
	leftActive := d.ListActive("a")
	if len(leftActive) != 1 || leftActive[0].SessionID != left.SessionID {
		t.Fatalf("account a sessions = %+v, want only its own", leftActive)
	}
	rightActive := d.ListActive("b")
	if len(rightActive) != 1 || rightActive[0].SessionID != right.SessionID {
		t.Fatalf("account b sessions = %+v, want only its own", rightActive)
	}
	if view := mustSlotState(t, d, "a"); view.AccountID != "a" || view.Occupied != 1 {
		t.Fatalf("account a slot view = %+v, want one occupied slot", view)
	}
}

func TestSnapshotRestorePreservesSlotsAndTrust(t *testing.T) {
	d := newEvictor(t)
	mustLimit(t, d, "acct", 2)
	mustRegister(t, d, "acct", "x", "fpX", true, 1)
	mustRegister(t, d, "acct", "y", "fpY", false, 2)
	mustRegister(t, d, "acct", "z", "fpZ", true, 3)
	mustOccupy(t, d, "acct", "x", 10)
	mustOccupy(t, d, "acct", "y", 20)
	mustOccupy(t, d, "acct", "z", 30)
	data, err := d.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newEvictor(t)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	view := mustSlotState(t, restored, "acct")
	if view.Limit != 2 || view.Occupied != 2 {
		t.Fatalf("restored slot view = %+v, want a limit of two with two occupied slots", view)
	}
	eviction := mustExplain(t, restored, "acct")
	if eviction.DeviceID != "y" || eviction.Reason != impl.ReasonUntrusted {
		t.Fatalf("restored eviction = %+v, want the untrusted device y", eviction)
	}
	mustRegister(t, restored, "acct", "w", "fpW", true, 31)
	mustOccupy(t, restored, "acct", "w", 40)
	next := mustExplain(t, restored, "acct")
	if next.DeviceID != "x" {
		t.Fatalf("eviction after restore = %+v, want the least active device x", next)
	}
}
