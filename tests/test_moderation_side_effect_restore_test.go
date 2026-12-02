package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-moderation-04"
)

func mustEffect(t *testing.T, m *impl.ModerationSideEffectRestore, effectID, kind string, appliedAt int64) {
	t.Helper()
	if err := m.DefineEffect(effectID, kind, appliedAt); err != nil {
		t.Fatalf("DefineEffect(%q, %q) failed: %v", effectID, kind, err)
	}
}

func mustDisposition(t *testing.T, m *impl.ModerationSideEffectRestore, dispositionID string, at int64, effectIDs []string) {
	t.Helper()
	if err := m.RecordDisposition(dispositionID, at, effectIDs); err != nil {
		t.Fatalf("RecordDisposition(%q) failed: %v", dispositionID, err)
	}
}

func mustOpenRestoration(t *testing.T, m *impl.ModerationSideEffectRestore, restorationID, dispositionID string, at int64) {
	t.Helper()
	if err := m.OpenRestoration(restorationID, dispositionID, at); err != nil {
		t.Fatalf("OpenRestoration(%q, %q) failed: %v", restorationID, dispositionID, err)
	}
}

func mustRestoreItem(t *testing.T, m *impl.ModerationSideEffectRestore, restorationID, effectID string) string {
	t.Helper()
	status, err := m.RestoreItem(restorationID, effectID)
	if err != nil {
		t.Fatalf("RestoreItem(%q, %q) failed: %v", restorationID, effectID, err)
	}
	return status
}

func itemStatus(t *testing.T, items []impl.RestorationItem, effectID string) string {
	t.Helper()
	for _, item := range items {
		if item.EffectID == effectID {
			return item.Status
		}
	}
	t.Fatalf("effect %q not found in items %+v", effectID, items)
	return ""
}

func fourItemSetup(t *testing.T) (*impl.ModerationSideEffectRestore, string) {
	t.Helper()
	m := impl.NewModerationSideEffectRestore()
	mustEffect(t, m, "e-vis", impl.EffectVisibility, 1_000)
	mustEffect(t, m, "e-feat", impl.EffectFeature, 1_000)
	mustEffect(t, m, "e-quota", impl.EffectQuota, 1_000)
	mustEffect(t, m, "e-note", impl.EffectNotification, 1_000)
	mustDisposition(t, m, "d1", 2_000, []string{"e-vis", "e-feat", "e-quota", "e-note"})
	mustOpenRestoration(t, m, "r1", "d1", 2_100)
	return m, "r1"
}

func TestDefineEffectValidatesKind(t *testing.T) {
	m := impl.NewModerationSideEffectRestore()
	mustEffect(t, m, "e1", impl.EffectVisibility, 100)

	if err := m.DefineEffect("e1", impl.EffectVisibility, 100); !errors.Is(err, impl.ErrEffectExists) {
		t.Fatalf("duplicate effect error = %v, want ErrEffectExists", err)
	}
	if err := m.DefineEffect("e2", "shadow", 100); !errors.Is(err, impl.ErrInvalidKind) {
		t.Fatalf("unknown kind error = %v, want ErrInvalidKind", err)
	}
	if err := m.DefineEffect("", impl.EffectFeature, 100); !errors.Is(err, impl.ErrInvalidEffect) {
		t.Fatalf("empty effect error = %v, want ErrInvalidEffect", err)
	}
}

func TestRecordDispositionRequiresEffects(t *testing.T) {
	m := impl.NewModerationSideEffectRestore()
	mustEffect(t, m, "e1", impl.EffectVisibility, 100)
	mustDisposition(t, m, "d1", 200, []string{"e1"})

	if err := m.RecordDisposition("d1", 200, []string{"e1"}); !errors.Is(err, impl.ErrDispositionExists) {
		t.Fatalf("duplicate disposition error = %v, want ErrDispositionExists", err)
	}
	if err := m.RecordDisposition("d2", 200, []string{"missing"}); !errors.Is(err, impl.ErrEffectNotFound) {
		t.Fatalf("unknown effect error = %v, want ErrEffectNotFound", err)
	}
	if err := m.RecordDisposition("d3", 200, nil); !errors.Is(err, impl.ErrInvalidDisposition) {
		t.Fatalf("empty disposition error = %v, want ErrInvalidDisposition", err)
	}
}

func TestOpenRestorationRequiresDisposition(t *testing.T) {
	m := impl.NewModerationSideEffectRestore()
	mustEffect(t, m, "e1", impl.EffectVisibility, 100)
	mustDisposition(t, m, "d1", 200, []string{"e1"})

	if err := m.OpenRestoration("r1", "missing", 300); !errors.Is(err, impl.ErrDispositionNotFound) {
		t.Fatalf("unknown disposition error = %v, want ErrDispositionNotFound", err)
	}
	mustOpenRestoration(t, m, "r1", "d1", 300)
}

func TestOpenRestorationSetsDeadline(t *testing.T) {
	m := impl.NewModerationSideEffectRestore()
	mustEffect(t, m, "e1", impl.EffectVisibility, 100)
	mustDisposition(t, m, "d1", 5_000, []string{"e1"})
	mustOpenRestoration(t, m, "r1", "d1", 5_100)

	deadline, err := m.Deadline("r1")
	if err != nil {
		t.Fatalf("Deadline(r1) failed: %v", err)
	}
	if deadline != 5_000+impl.RestorationWindowSeconds {
		t.Fatalf("deadline = %d, want %d", deadline, 5_000+impl.RestorationWindowSeconds)
	}
}

func TestOpenRestorationTwiceRejected(t *testing.T) {
	m := impl.NewModerationSideEffectRestore()
	mustEffect(t, m, "e1", impl.EffectVisibility, 100)
	mustDisposition(t, m, "d1", 200, []string{"e1"})
	mustOpenRestoration(t, m, "r1", "d1", 300)

	if err := m.OpenRestoration("r2", "d1", 400); !errors.Is(err, impl.ErrRestorationExists) {
		t.Fatalf("second restoration error = %v, want ErrRestorationExists", err)
	}
}

func TestListSideEffectsShowsAllKinds(t *testing.T) {
	m, restorationID := fourItemSetup(t)
	items, err := m.ListSideEffects(restorationID)
	if err != nil {
		t.Fatalf("ListSideEffects failed: %v", err)
	}
	if len(items) != 4 {
		t.Fatalf("items = %d, want 4", len(items))
	}
	want := map[string]string{
		"e-vis":   impl.EffectVisibility,
		"e-feat":  impl.EffectFeature,
		"e-quota": impl.EffectQuota,
		"e-note":  impl.EffectNotification,
	}
	for _, item := range items {
		if want[item.EffectID] != item.Kind {
			t.Fatalf("item %+v kind mismatch", item)
		}
		if item.Status != impl.EffectApplied {
			t.Fatalf("item %q status = %q, want %q", item.EffectID, item.Status, impl.EffectApplied)
		}
	}
}

func TestRestoreVisibilityItemPartial(t *testing.T) {
	m, restorationID := fourItemSetup(t)
	if status := mustRestoreItem(t, m, restorationID, "e-vis"); status != impl.EffectRestored {
		t.Fatalf("restore status = %q, want %q", status, impl.EffectRestored)
	}
	items, err := m.Items(restorationID)
	if err != nil {
		t.Fatalf("Items failed: %v", err)
	}
	if got := itemStatus(t, items, "e-vis"); got != impl.EffectRestored {
		t.Fatalf("visibility status = %q, want %q", got, impl.EffectRestored)
	}
	state, err := m.RestorationState(restorationID)
	if err != nil {
		t.Fatalf("RestorationState failed: %v", err)
	}
	if state != impl.RestorationPartial {
		t.Fatalf("state = %q, want %q", state, impl.RestorationPartial)
	}
	if err := m.AssignManual(restorationID, "e-feat"); !errors.Is(err, impl.ErrNotExpired) {
		t.Fatalf("manual on applied item error = %v, want ErrNotExpired", err)
	}
}

func TestRestoreAllRestorableItemsDone(t *testing.T) {
	m := impl.NewModerationSideEffectRestore()
	mustEffect(t, m, "e-vis", impl.EffectVisibility, 1_000)
	mustEffect(t, m, "e-feat", impl.EffectFeature, 1_000)
	mustEffect(t, m, "e-quota", impl.EffectQuota, 1_000)
	mustDisposition(t, m, "d1", 2_000, []string{"e-vis", "e-feat", "e-quota"})
	mustOpenRestoration(t, m, "r1", "d1", 2_100)

	for _, effectID := range []string{"e-vis", "e-feat", "e-quota"} {
		if status := mustRestoreItem(t, m, "r1", effectID); status != impl.EffectRestored {
			t.Fatalf("restore %q status = %q, want %q", effectID, status, impl.EffectRestored)
		}
	}
	state, err := m.RestorationState("r1")
	if err != nil {
		t.Fatalf("RestorationState failed: %v", err)
	}
	if state != impl.RestorationDone {
		t.Fatalf("state = %q, want %q", state, impl.RestorationDone)
	}
}

func TestCoveredEffectSkipped(t *testing.T) {
	m, restorationID := fourItemSetup(t)
	if err := m.CoverEffect("e-feat"); err != nil {
		t.Fatalf("CoverEffect failed: %v", err)
	}
	if status := mustRestoreItem(t, m, restorationID, "e-feat"); status != impl.EffectSkipped {
		t.Fatalf("covered restore status = %q, want %q", status, impl.EffectSkipped)
	}
	items, err := m.Items(restorationID)
	if err != nil {
		t.Fatalf("Items failed: %v", err)
	}
	if got := itemStatus(t, items, "e-feat"); got != impl.EffectSkipped {
		t.Fatalf("covered status = %q, want %q", got, impl.EffectSkipped)
	}
}

func TestRestoreUnknownItemRejected(t *testing.T) {
	m, restorationID := fourItemSetup(t)
	if _, err := m.RestoreItem(restorationID, "e-missing"); !errors.Is(err, impl.ErrItemNotInScope) {
		t.Fatalf("unknown item error = %v, want ErrItemNotInScope", err)
	}
	if _, err := m.RestoreItem("r-missing", "e-vis"); !errors.Is(err, impl.ErrRestorationNotFound) {
		t.Fatalf("unknown restoration error = %v, want ErrRestorationNotFound", err)
	}
}

func TestIrreversibleNotificationBecomesResidual(t *testing.T) {
	m := impl.NewModerationSideEffectRestore()
	mustEffect(t, m, "e-vis", impl.EffectVisibility, 1_000)
	mustEffect(t, m, "e-note", impl.EffectNotification, 1_000)
	mustDisposition(t, m, "d1", 2_000, []string{"e-vis", "e-note"})
	mustOpenRestoration(t, m, "r1", "d1", 2_100)

	mustRestoreItem(t, m, "r1", "e-vis")
	if status := mustRestoreItem(t, m, "r1", "e-note"); status != impl.EffectResidual {
		t.Fatalf("notification status = %q, want %q", status, impl.EffectResidual)
	}
	items, err := m.Items("r1")
	if err != nil {
		t.Fatalf("Items failed: %v", err)
	}
	if got := itemStatus(t, items, "e-note"); got != impl.EffectResidual {
		t.Fatalf("notification stored status = %q, want %q", got, impl.EffectResidual)
	}
	state, err := m.RestorationState("r1")
	if err != nil {
		t.Fatalf("RestorationState failed: %v", err)
	}
	if state != impl.RestorationDone {
		t.Fatalf("state = %q, want %q", state, impl.RestorationDone)
	}
}

func TestMarkResidualOnlyForIrreversible(t *testing.T) {
	m, restorationID := fourItemSetup(t)
	if err := m.MarkResidual(restorationID, "e-vis"); !errors.Is(err, impl.ErrNotIrreversible) {
		t.Fatalf("residual on visibility error = %v, want ErrNotIrreversible", err)
	}
	if err := m.MarkResidual(restorationID, "e-note"); err != nil {
		t.Fatalf("residual on notification failed: %v", err)
	}
	items, err := m.Items(restorationID)
	if err != nil {
		t.Fatalf("Items failed: %v", err)
	}
	if got := itemStatus(t, items, "e-note"); got != impl.EffectResidual {
		t.Fatalf("notification status = %q, want %q", got, impl.EffectResidual)
	}
}

func TestRestoreTwiceRejected(t *testing.T) {
	m, restorationID := fourItemSetup(t)
	mustRestoreItem(t, m, restorationID, "e-vis")
	if _, err := m.RestoreItem(restorationID, "e-vis"); !errors.Is(err, impl.ErrAlreadyRestored) {
		t.Fatalf("second restore error = %v, want ErrAlreadyRestored", err)
	}
}

func TestExpireAndManualAssignFlow(t *testing.T) {
	m, restorationID := fourItemSetup(t)
	mustRestoreItem(t, m, restorationID, "e-vis")
	deadline, err := m.Deadline(restorationID)
	if err != nil {
		t.Fatalf("Deadline failed: %v", err)
	}
	expired, err := m.Expire(restorationID, deadline+1)
	if err != nil {
		t.Fatalf("Expire failed: %v", err)
	}
	if expired != 3 {
		t.Fatalf("expired count = %d, want 3", expired)
	}
	items, err := m.Items(restorationID)
	if err != nil {
		t.Fatalf("Items failed: %v", err)
	}
	if got := itemStatus(t, items, "e-feat"); got != impl.EffectExpired {
		t.Fatalf("feature status = %q, want %q", got, impl.EffectExpired)
	}
	if _, err := m.RestoreItem(restorationID, "e-feat"); !errors.Is(err, impl.ErrExpired) {
		t.Fatalf("restore expired item error = %v, want ErrExpired", err)
	}
	if err := m.AssignManual(restorationID, "e-feat"); err != nil {
		t.Fatalf("AssignManual failed: %v", err)
	}
	items, err = m.Items(restorationID)
	if err != nil {
		t.Fatalf("Items after manual failed: %v", err)
	}
	if got := itemStatus(t, items, "e-feat"); got != impl.EffectManual {
		t.Fatalf("feature manual status = %q, want %q", got, impl.EffectManual)
	}
	state, err := m.RestorationState(restorationID)
	if err != nil {
		t.Fatalf("RestorationState failed: %v", err)
	}
	if state != impl.RestorationManual {
		t.Fatalf("state = %q, want %q", state, impl.RestorationManual)
	}
}

func TestSnapshotRestoreKeepsResiduals(t *testing.T) {
	m := impl.NewModerationSideEffectRestore()
	mustEffect(t, m, "e-vis", impl.EffectVisibility, 1_000)
	mustEffect(t, m, "e-note", impl.EffectNotification, 1_000)
	mustDisposition(t, m, "d1", 2_000, []string{"e-vis", "e-note"})
	mustOpenRestoration(t, m, "r1", "d1", 2_100)
	mustRestoreItem(t, m, "r1", "e-vis")
	mustRestoreItem(t, m, "r1", "e-note")

	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewModerationSideEffectRestore()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	items, err := restored.Items("r1")
	if err != nil {
		t.Fatalf("restored Items failed: %v", err)
	}
	if got := itemStatus(t, items, "e-vis"); got != impl.EffectRestored {
		t.Fatalf("restored visibility = %q, want %q", got, impl.EffectRestored)
	}
	if got := itemStatus(t, items, "e-note"); got != impl.EffectResidual {
		t.Fatalf("restored notification = %q, want %q", got, impl.EffectResidual)
	}
	state, err := restored.RestorationState("r1")
	if err != nil {
		t.Fatalf("restored RestorationState failed: %v", err)
	}
	if state != impl.RestorationDone {
		t.Fatalf("restored state = %q, want %q", state, impl.RestorationDone)
	}
}
