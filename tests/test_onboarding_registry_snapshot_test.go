package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-onboarding-09"
)

func freezeBase(t *testing.T, reg *impl.OnboardingRegistrySnapshot, subjectID string, fields map[string]string) impl.RegistrySnapshot {
	t.Helper()
	snap, err := reg.FreezeSnapshot(subjectID, fields, "2026-01-01T00:00:00Z")
	if err != nil {
		t.Fatalf("freeze snapshot: %v", err)
	}
	return snap
}

func TestFreezeSnapshotCreatesCurrentVersionOne(t *testing.T) {
	reg := impl.NewOnboardingRegistrySnapshot()
	snap, err := reg.FreezeSnapshot("S-1", map[string]string{"name": "alpha", "addr": "A"}, "2026-01-01T00:00:00Z")
	if err != nil {
		t.Fatalf("freeze snapshot: %v", err)
	}
	if snap.Version != 1 || !snap.ReadOnly || snap.SnapshotID == "" {
		t.Fatalf("snapshot = %+v", snap)
	}
	if snap.Fields["name"] != "alpha" || snap.Fields["addr"] != "A" || len(snap.Fields) != 2 {
		t.Fatalf("snapshot fields = %v", snap.Fields)
	}
	current, err := reg.CurrentSnapshot("S-1")
	if err != nil {
		t.Fatalf("current snapshot: %v", err)
	}
	if current.SnapshotID != snap.SnapshotID || current.Version != 1 {
		t.Fatalf("current = %+v", current)
	}
}

func TestFreezeSnapshotRejectsSecondCurrentSnapshot(t *testing.T) {
	reg := impl.NewOnboardingRegistrySnapshot()
	freezeBase(t, reg, "S-2", map[string]string{"name": "alpha"})
	if _, err := reg.FreezeSnapshot("S-2", map[string]string{"name": "beta"}, "2026-01-02T00:00:00Z"); !errors.Is(err, impl.ErrSnapshotExists) {
		t.Fatalf("want ErrSnapshotExists, got %v", err)
	}
}

func TestUpdateFieldRejectedOnFrozenSnapshot(t *testing.T) {
	reg := impl.NewOnboardingRegistrySnapshot()
	freezeBase(t, reg, "S-3", map[string]string{"name": "alpha"})
	if err := reg.UpdateField("S-3", "name", "beta"); !errors.Is(err, impl.ErrSnapshotImmutable) {
		t.Fatalf("want ErrSnapshotImmutable, got %v", err)
	}
}

func TestOpenChangeOrderRequiresExistingSubject(t *testing.T) {
	reg := impl.NewOnboardingRegistrySnapshot()
	if _, err := reg.OpenChangeOrder("S-missing", "O-1", map[string]string{"name": "beta"}); !errors.Is(err, impl.ErrSubjectUnknown) {
		t.Fatalf("want ErrSubjectUnknown, got %v", err)
	}
}

func TestOpenChangeOrderRejectsEmptyChangeSet(t *testing.T) {
	reg := impl.NewOnboardingRegistrySnapshot()
	freezeBase(t, reg, "S-4", map[string]string{"name": "alpha"})
	if _, err := reg.OpenChangeOrder("S-4", "O-1", map[string]string{}); !errors.Is(err, impl.ErrEmptyChange) {
		t.Fatalf("want ErrEmptyChange, got %v", err)
	}
}

func TestOpenChangeOrderRejectsDuplicateOrderID(t *testing.T) {
	reg := impl.NewOnboardingRegistrySnapshot()
	freezeBase(t, reg, "S-5", map[string]string{"name": "alpha"})
	if _, err := reg.OpenChangeOrder("S-5", "O-1", map[string]string{"name": "beta"}); err != nil {
		t.Fatalf("open change order: %v", err)
	}
	if _, err := reg.OpenChangeOrder("S-5", "O-1", map[string]string{"addr": "B"}); !errors.Is(err, impl.ErrOrderExists) {
		t.Fatalf("want ErrOrderExists, got %v", err)
	}
}

func TestApplyChangeRejectsUnlistedField(t *testing.T) {
	reg := impl.NewOnboardingRegistrySnapshot()
	freezeBase(t, reg, "S-6", map[string]string{"name": "alpha", "addr": "A"})
	if _, err := reg.OpenChangeOrder("S-6", "O-1", map[string]string{"name": "beta"}); err != nil {
		t.Fatalf("open change order: %v", err)
	}
	if err := reg.ApplyChange("O-1", "addr", "B"); !errors.Is(err, impl.ErrFieldNotListed) {
		t.Fatalf("want ErrFieldNotListed, got %v", err)
	}
}

func TestApplyChangeUpdatesListedField(t *testing.T) {
	reg := impl.NewOnboardingRegistrySnapshot()
	freezeBase(t, reg, "S-7", map[string]string{"name": "alpha"})
	if _, err := reg.OpenChangeOrder("S-7", "O-1", map[string]string{"name": "beta"}); err != nil {
		t.Fatalf("open change order: %v", err)
	}
	if err := reg.ApplyChange("O-1", "name", "gamma"); err != nil {
		t.Fatalf("apply change: %v", err)
	}
	snap, err := reg.ApproveChange("O-1", "2026-02-01T00:00:00Z")
	if err != nil {
		t.Fatalf("approve change: %v", err)
	}
	if snap.Fields["name"] != "gamma" || snap.Version != 2 {
		t.Fatalf("approved snapshot = %+v", snap)
	}
}

func TestApproveChangeInheritsUnlistedFields(t *testing.T) {
	reg := impl.NewOnboardingRegistrySnapshot()
	freezeBase(t, reg, "S-8", map[string]string{"name": "alpha", "addr": "A", "contact": "c"})
	if _, err := reg.OpenChangeOrder("S-8", "O-1", map[string]string{"addr": "B"}); err != nil {
		t.Fatalf("open change order: %v", err)
	}
	snap, err := reg.ApproveChange("O-1", "2026-02-01T00:00:00Z")
	if err != nil {
		t.Fatalf("approve change: %v", err)
	}
	if snap.Fields["addr"] != "B" {
		t.Fatalf("addr = %q", snap.Fields["addr"])
	}
	if snap.Fields["name"] != "alpha" || snap.Fields["contact"] != "c" {
		t.Fatalf("unlisted fields not inherited: %v", snap.Fields)
	}
	if len(snap.Fields) != 3 {
		t.Fatalf("field count = %d", len(snap.Fields))
	}
}

func TestApproveChangeCreatesNewVersionAndFreezesOld(t *testing.T) {
	reg := impl.NewOnboardingRegistrySnapshot()
	first := freezeBase(t, reg, "S-9", map[string]string{"name": "alpha"})
	if _, err := reg.OpenChangeOrder("S-9", "O-1", map[string]string{"name": "beta"}); err != nil {
		t.Fatalf("open change order: %v", err)
	}
	second, err := reg.ApproveChange("O-1", "2026-02-01T00:00:00Z")
	if err != nil {
		t.Fatalf("approve change: %v", err)
	}
	if second.Version != 2 || second.SnapshotID == first.SnapshotID {
		t.Fatalf("second snapshot = %+v", second)
	}
	history, err := reg.SnapshotHistory("S-9")
	if err != nil {
		t.Fatalf("snapshot history: %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("history length = %d", len(history))
	}
	if history[0].Version != 1 || !history[0].ReadOnly || history[0].SnapshotID != first.SnapshotID {
		t.Fatalf("history v1 = %+v", history[0])
	}
	if history[1].Version != 2 || history[1].SnapshotID != second.SnapshotID {
		t.Fatalf("history v2 = %+v", history[1])
	}
}

func TestEffectiveSnapshotFollowsEffectiveTime(t *testing.T) {
	reg := impl.NewOnboardingRegistrySnapshot()
	freezeBase(t, reg, "S-10", map[string]string{"name": "alpha"})
	if _, err := reg.OpenChangeOrder("S-10", "O-1", map[string]string{"name": "beta"}); err != nil {
		t.Fatalf("open change order: %v", err)
	}
	if _, err := reg.ApproveChange("O-1", "2026-02-01T00:00:00Z"); err != nil {
		t.Fatalf("approve change: %v", err)
	}
	mid, err := reg.EffectiveSnapshot("S-10", "2026-01-15T00:00:00Z")
	if err != nil {
		t.Fatalf("effective snapshot mid: %v", err)
	}
	if mid.Version != 1 {
		t.Fatalf("mid version = %d", mid.Version)
	}
	late, err := reg.EffectiveSnapshot("S-10", "2026-03-01T00:00:00Z")
	if err != nil {
		t.Fatalf("effective snapshot late: %v", err)
	}
	if late.Version != 2 || late.Fields["name"] != "beta" {
		t.Fatalf("late snapshot = %+v", late)
	}
	current, err := reg.CurrentSnapshot("S-10")
	if err != nil {
		t.Fatalf("current snapshot: %v", err)
	}
	if current.Version != 2 {
		t.Fatalf("current version = %d", current.Version)
	}
}

func TestApproveChangeTwiceRejected(t *testing.T) {
	reg := impl.NewOnboardingRegistrySnapshot()
	freezeBase(t, reg, "S-11", map[string]string{"name": "alpha"})
	if _, err := reg.OpenChangeOrder("S-11", "O-1", map[string]string{"name": "beta"}); err != nil {
		t.Fatalf("open change order: %v", err)
	}
	if _, err := reg.ApproveChange("O-1", "2026-02-01T00:00:00Z"); err != nil {
		t.Fatalf("approve change: %v", err)
	}
	if _, err := reg.ApproveChange("O-1", "2026-02-02T00:00:00Z"); !errors.Is(err, impl.ErrOrderState) {
		t.Fatalf("want ErrOrderState, got %v", err)
	}
}

func TestRejectChangeKeepsCurrentSnapshot(t *testing.T) {
	reg := impl.NewOnboardingRegistrySnapshot()
	base := freezeBase(t, reg, "S-12", map[string]string{"name": "alpha"})
	if _, err := reg.OpenChangeOrder("S-12", "O-1", map[string]string{"name": "beta"}); err != nil {
		t.Fatalf("open change order: %v", err)
	}
	if err := reg.RejectChange("O-1"); err != nil {
		t.Fatalf("reject change: %v", err)
	}
	current, err := reg.CurrentSnapshot("S-12")
	if err != nil {
		t.Fatalf("current snapshot: %v", err)
	}
	if current.SnapshotID != base.SnapshotID || current.Version != 1 {
		t.Fatalf("current after reject = %+v", current)
	}
	history, err := reg.SnapshotHistory("S-12")
	if err != nil {
		t.Fatalf("snapshot history: %v", err)
	}
	if len(history) != 1 {
		t.Fatalf("history length = %d", len(history))
	}
	if _, err := reg.ApproveChange("O-1", "2026-02-01T00:00:00Z"); !errors.Is(err, impl.ErrOrderState) {
		t.Fatalf("want ErrOrderState after reject, got %v", err)
	}
}

func TestReopenApplicationReferencesOldSnapshot(t *testing.T) {
	reg := impl.NewOnboardingRegistrySnapshot()
	base := freezeBase(t, reg, "S-13", map[string]string{"name": "alpha"})
	result, err := reg.ReopenApplication("S-13", "APP-2")
	if err != nil {
		t.Fatalf("reopen application: %v", err)
	}
	if result.ApplicationID != "APP-2" || result.SnapshotID != base.SnapshotID || result.Status != impl.ApplicationDraft {
		t.Fatalf("reopen result = %+v", result)
	}
	current, err := reg.CurrentSnapshot("S-13")
	if err != nil {
		t.Fatalf("current snapshot: %v", err)
	}
	if current.SnapshotID != base.SnapshotID || current.Version != 1 {
		t.Fatalf("current after reopen = %+v", current)
	}
	history, err := reg.SnapshotHistory("S-13")
	if err != nil {
		t.Fatalf("snapshot history: %v", err)
	}
	if len(history) != 1 {
		t.Fatalf("history length = %d", len(history))
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	reg := impl.NewOnboardingRegistrySnapshot()
	freezeBase(t, reg, "S-14", map[string]string{"name": "alpha"})
	if _, err := reg.OpenChangeOrder("S-14", "O-1", map[string]string{"name": "beta"}); err != nil {
		t.Fatalf("open change order: %v", err)
	}
	if _, err := reg.ApproveChange("O-1", "2026-02-01T00:00:00Z"); err != nil {
		t.Fatalf("approve change: %v", err)
	}
	payload, err := reg.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := impl.NewOnboardingRegistrySnapshot()
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("restore: %v", err)
	}
	current, err := restored.CurrentSnapshot("S-14")
	if err != nil {
		t.Fatalf("current snapshot after restore: %v", err)
	}
	if current.Version != 2 || current.Fields["name"] != "beta" {
		t.Fatalf("restored current = %+v", current)
	}
	history, err := restored.SnapshotHistory("S-14")
	if err != nil {
		t.Fatalf("history after restore: %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("restored history length = %d", len(history))
	}
	if err := restored.Restore([]byte("{not-a-snapshot")); !errors.Is(err, impl.ErrInvalidPayload) {
		t.Fatalf("want ErrInvalidPayload, got %v", err)
	}
}
