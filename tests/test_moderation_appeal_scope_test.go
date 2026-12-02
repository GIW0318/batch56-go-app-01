package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-moderation-03"
)

func mustModerationCase(t *testing.T) *impl.ModerationAppealScope {
	t.Helper()
	c, err := impl.NewModerationAppealScope("case-9", 1000, 100)
	if err != nil {
		t.Fatalf("NewModerationAppealScope failed: %v", err)
	}
	return c
}

func mustFileAppeal(t *testing.T, c *impl.ModerationAppealScope, at int64) impl.Appeal {
	t.Helper()
	appeal, err := c.FileAppeal(at)
	if err != nil {
		t.Fatalf("FileAppeal failed: %v", err)
	}
	return appeal
}

func mustAcceptAppeal(t *testing.T, c *impl.ModerationAppealScope, at int64) {
	t.Helper()
	if err := c.AcceptAppeal(at); err != nil {
		t.Fatalf("AcceptAppeal failed: %v", err)
	}
}

func mustRestoreWindow(t *testing.T, c *impl.ModerationAppealScope, now, expiresAt int64) impl.RestoreWindow {
	t.Helper()
	window, err := c.RequestTemporaryRestore(now, expiresAt)
	if err != nil {
		t.Fatalf("RequestTemporaryRestore(%d,%d) failed: %v", now, expiresAt, err)
	}
	return window
}

func acceptedAppealCase(t *testing.T) *impl.ModerationAppealScope {
	t.Helper()
	c := mustModerationCase(t)
	mustFileAppeal(t, c, 1010)
	mustAcceptAppeal(t, c, 1011)
	return c
}

func TestNewModerationCaseRejectsInvalidInput(t *testing.T) {
	if _, err := impl.NewModerationAppealScope("", 1000, 100); !errors.Is(err, impl.ErrInvalidCase) {
		t.Fatalf("blank case error = %v, want ErrInvalidCase", err)
	}
	if _, err := impl.NewModerationAppealScope("case-1", -1, 100); !errors.Is(err, impl.ErrInvalidCase) {
		t.Fatalf("negative effective time error = %v, want ErrInvalidCase", err)
	}
	if _, err := impl.NewModerationAppealScope("case-1", 1000, 0); !errors.Is(err, impl.ErrInvalidCase) {
		t.Fatalf("zero duration error = %v, want ErrInvalidCase", err)
	}
	if _, err := impl.NewModerationAppealScope("case-1", 1000, -10); !errors.Is(err, impl.ErrInvalidCase) {
		t.Fatalf("negative duration error = %v, want ErrInvalidCase", err)
	}
}

func TestNewModerationCaseStartsActive(t *testing.T) {
	c := mustModerationCase(t)
	if got := c.State(); got != impl.CaseActive {
		t.Fatalf("state = %q, want %q", got, impl.CaseActive)
	}
	if got := c.AppealState(); got != "" {
		t.Fatalf("appeal status = %q, want empty", got)
	}
	if c.ContentVisible(1000) || c.ContentVisible(1100) {
		t.Fatalf("content must stay hidden while the original decision is active")
	}
	if got := c.ModerationEndAt(); got != 1100 {
		t.Fatalf("moderation end = %d, want 1100", got)
	}
	if got := len(c.RestoreWindows()); got != 0 {
		t.Fatalf("restore windows = %d, want 0", got)
	}
	effects := c.SideEffects()
	if len(effects) != 3 {
		t.Fatalf("side effects = %+v, want three effects", effects)
	}
	wantNames := []string{"visibility", "recommendation", "search_index"}
	for i, effect := range effects {
		if effect.Name != wantNames[i] || !effect.Removed {
			t.Fatalf("side effect %d = %+v, want %q removed", i, effect, wantNames[i])
		}
	}
}

func TestFileAppealOnlyAfterModerationStarts(t *testing.T) {
	c := mustModerationCase(t)
	if _, err := c.FileAppeal(900); !errors.Is(err, impl.ErrAppealNotAllowed) {
		t.Fatalf("early appeal error = %v, want ErrAppealNotAllowed", err)
	}
	appeal := mustFileAppeal(t, c, 1000)
	if appeal.ID == "" || appeal.FiledAt != 1000 || appeal.State != impl.AppealFiledState {
		t.Fatalf("appeal = %+v, want a filed appeal at 1000", appeal)
	}
	if got := c.State(); got != impl.CaseAppealFiled {
		t.Fatalf("state = %q, want %q", got, impl.CaseAppealFiled)
	}
}

func TestAcceptAppealSuspendsIncrementsOnly(t *testing.T) {
	c := mustModerationCase(t)
	if err := c.AcceptAppeal(1010); !errors.Is(err, impl.ErrAppealNotFiled) {
		t.Fatalf("accept without filing error = %v, want ErrAppealNotFiled", err)
	}
	mustFileAppeal(t, c, 1010)
	mustAcceptAppeal(t, c, 1011)
	if got := c.State(); got != impl.CaseAppealAccepted {
		t.Fatalf("state = %q, want %q", got, impl.CaseAppealAccepted)
	}
	if err := c.ApplyIncrement("tag-post"); !errors.Is(err, impl.ErrIncrementSuspended) {
		t.Fatalf("increment during appeal error = %v, want ErrIncrementSuspended", err)
	}
	if c.ContentVisible(1011) {
		t.Fatalf("already-effective moderation must keep the content hidden")
	}
}

func TestRequestTemporaryRestoreOpensWindow(t *testing.T) {
	c := mustModerationCase(t)
	if _, err := c.RequestTemporaryRestore(1010, 1040); !errors.Is(err, impl.ErrAppealNotAccepted) {
		t.Fatalf("restore before acceptance error = %v, want ErrAppealNotAccepted", err)
	}
	mustFileAppeal(t, c, 1010)
	mustAcceptAppeal(t, c, 1011)
	window := mustRestoreWindow(t, c, 1020, 1040)
	if window.ID == "" || window.StartAt != 1020 || window.ExpiresAt != 1040 || window.State != impl.WindowActive {
		t.Fatalf("window = %+v, want an active window from 1020 to 1040", window)
	}
	if window.ClosedAt != 0 {
		t.Fatalf("closed at = %d, want 0 for an open window", window.ClosedAt)
	}
	if !c.ContentVisible(1020) || !c.ContentVisible(1039) {
		t.Fatalf("content must be visible inside the restore window")
	}
	if c.ContentVisible(1040) {
		t.Fatalf("content must be hidden from the absolute expiry moment")
	}
}

func TestRequestTemporaryRestoreRejectsInvalidWindow(t *testing.T) {
	c := acceptedAppealCase(t)
	if _, err := c.RequestTemporaryRestore(1020, 1020); !errors.Is(err, impl.ErrInvalidWindow) {
		t.Fatalf("zero-length window error = %v, want ErrInvalidWindow", err)
	}
	if _, err := c.RequestTemporaryRestore(1020, 1010); !errors.Is(err, impl.ErrInvalidWindow) {
		t.Fatalf("backwards window error = %v, want ErrInvalidWindow", err)
	}
	if _, err := c.RequestTemporaryRestore(900, 950); !errors.Is(err, impl.ErrInvalidWindow) {
		t.Fatalf("window before effective time error = %v, want ErrInvalidWindow", err)
	}
	if _, err := c.RequestTemporaryRestore(1100, 1120); !errors.Is(err, impl.ErrInvalidWindow) {
		t.Fatalf("window after moderation end error = %v, want ErrInvalidWindow", err)
	}
}

func TestOnlyOneTemporaryRestoreWindowAtATime(t *testing.T) {
	c := acceptedAppealCase(t)
	mustRestoreWindow(t, c, 1020, 1040)
	if _, err := c.RequestTemporaryRestore(1030, 1050); !errors.Is(err, impl.ErrRestoreExists) {
		t.Fatalf("second active window error = %v, want ErrRestoreExists", err)
	}
	if got := len(c.RestoreWindows()); got != 1 {
		t.Fatalf("restore windows = %d, want 1", got)
	}
}

func TestExpireRestoreReclaimsWindowAutomatically(t *testing.T) {
	c := acceptedAppealCase(t)
	mustRestoreWindow(t, c, 1020, 1040)
	if count, err := c.ExpireRestore(1039); err != nil || count != 0 {
		t.Fatalf("early expiry = %d, %v, want 0 and no error", count, err)
	}
	if !c.ContentVisible(1039) {
		t.Fatalf("content must stay visible before expiry")
	}
	if count, err := c.ExpireRestore(1040); err != nil || count != 1 {
		t.Fatalf("expiry = %d, %v, want 1 and no error", count, err)
	}
	windows := c.RestoreWindows()
	if len(windows) != 1 || windows[0].State != impl.WindowExpired || windows[0].ClosedAt != 1040 {
		t.Fatalf("expired window = %+v, want expired at 1040", windows)
	}
	if c.ContentVisible(1040) {
		t.Fatalf("content must be hidden after expiry")
	}
	if count, err := c.ExpireRestore(1050); err != nil || count != 0 {
		t.Fatalf("second expiry = %d, %v, want 0 and no error", count, err)
	}
	mustRestoreWindow(t, c, 1050, 1060)
}

func TestUpholdOffsetsRestoreAgainstModeration(t *testing.T) {
	c := acceptedAppealCase(t)
	mustRestoreWindow(t, c, 1020, 1040)
	result, err := c.Uphold(1030)
	if err != nil {
		t.Fatalf("Uphold failed: %v", err)
	}
	if result.Outcome != impl.OutcomeUpheld || result.Voided {
		t.Fatalf("result = %+v, want upheld and not voided", result)
	}
	if result.Offset != 10 {
		t.Fatalf("offset = %d, want 10 for the restored period", result.Offset)
	}
	if result.EndAt != 1100 {
		t.Fatalf("end = %d, want the original moderation end 1100", result.EndAt)
	}
	if got := c.State(); got != impl.CaseUpheld {
		t.Fatalf("state = %q, want %q", got, impl.CaseUpheld)
	}
	if c.ContentVisible(1030) {
		t.Fatalf("content must be hidden again after uphold")
	}
	for _, effect := range c.SideEffects() {
		if !effect.Removed {
			t.Fatalf("side effect %q must stay removed after uphold", effect.Name)
		}
	}
	windows := c.RestoreWindows()
	if len(windows) != 1 || windows[0].State != impl.WindowClosed || windows[0].ClosedAt != 1030 {
		t.Fatalf("closed window = %+v, want closed at 1030", windows)
	}
	if err := c.ApplyIncrement("tag-post"); err != nil {
		t.Fatalf("increment after uphold failed: %v", err)
	}
}

func TestUpholdWithoutRestoreHasZeroOffset(t *testing.T) {
	c := acceptedAppealCase(t)
	result, err := c.Uphold(1030)
	if err != nil {
		t.Fatalf("Uphold failed: %v", err)
	}
	if result.Offset != 0 || result.EndAt != 1100 || result.Voided {
		t.Fatalf("result = %+v, want zero offset and the original end", result)
	}
}

func TestRevokeVoidsDecisionAndRestoresEffects(t *testing.T) {
	c := acceptedAppealCase(t)
	mustRestoreWindow(t, c, 1020, 1040)
	result, err := c.Revoke(1030)
	if err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	if result.Outcome != impl.OutcomeRevoked || !result.Voided {
		t.Fatalf("result = %+v, want revoked and voided", result)
	}
	if result.EndAt != 0 {
		t.Fatalf("end = %d, want 0 for a void decision", result.EndAt)
	}
	wantRestored := []string{"visibility", "recommendation", "search_index"}
	if len(result.Restored) != len(wantRestored) {
		t.Fatalf("restored = %v, want %v", result.Restored, wantRestored)
	}
	for i, name := range wantRestored {
		if result.Restored[i] != name {
			t.Fatalf("restored[%d] = %q, want %q", i, result.Restored[i], name)
		}
	}
	if got := c.State(); got != impl.CaseRevoked {
		t.Fatalf("state = %q, want %q", got, impl.CaseRevoked)
	}
	if !c.ContentVisible(1030) {
		t.Fatalf("content must be visible after revocation")
	}
	for _, effect := range c.SideEffects() {
		if effect.Removed {
			t.Fatalf("side effect %q must be restored after revocation", effect.Name)
		}
	}
	if err := c.ApplyIncrement("tag-post"); err != nil {
		t.Fatalf("increment after revocation failed: %v", err)
	}
	windows := c.RestoreWindows()
	if len(windows) != 1 || windows[0].State != impl.WindowRevoked {
		t.Fatalf("window = %+v, want revoked", windows)
	}
}

func TestReviewErrorsBeforeConclusion(t *testing.T) {
	c := mustModerationCase(t)
	if _, err := c.Revoke(1010); !errors.Is(err, impl.ErrAppealNotFiled) {
		t.Fatalf("revoke without filing error = %v, want ErrAppealNotFiled", err)
	}
	if err := c.AcceptAppeal(1010); !errors.Is(err, impl.ErrAppealNotFiled) {
		t.Fatalf("accept without filing error = %v, want ErrAppealNotFiled", err)
	}
	mustFileAppeal(t, c, 1010)
	mustAcceptAppeal(t, c, 1011)
	if _, err := c.ReviewAppeal("bogus", 1020); !errors.Is(err, impl.ErrInvalidOutcome) {
		t.Fatalf("invalid outcome error = %v, want ErrInvalidOutcome", err)
	}
	if got := c.State(); got != impl.CaseAppealAccepted {
		t.Fatalf("state after invalid outcome = %q, want %q", got, impl.CaseAppealAccepted)
	}
}

func TestReviewAppealRoutesToBothOutcomes(t *testing.T) {
	upheld := acceptedAppealCase(t)
	result, err := upheld.ReviewAppeal(impl.OutcomeUpheld, 1030)
	if err != nil {
		t.Fatalf("ReviewAppeal(upheld) failed: %v", err)
	}
	if result.Outcome != impl.OutcomeUpheld || result.Voided {
		t.Fatalf("upheld result = %+v", result)
	}
	if got := upheld.State(); got != impl.CaseUpheld {
		t.Fatalf("upheld state = %q, want %q", got, impl.CaseUpheld)
	}

	revoked := acceptedAppealCase(t)
	result, err = revoked.ReviewAppeal(impl.OutcomeRevoked, 1030)
	if err != nil {
		t.Fatalf("ReviewAppeal(revoked) failed: %v", err)
	}
	if result.Outcome != impl.OutcomeRevoked || !result.Voided {
		t.Fatalf("revoked result = %+v", result)
	}
	if got := revoked.State(); got != impl.CaseRevoked {
		t.Fatalf("revoked state = %q, want %q", got, impl.CaseRevoked)
	}
}

func TestConcludedAppealIsOneWay(t *testing.T) {
	c := acceptedAppealCase(t)
	mustRestoreWindow(t, c, 1020, 1040)
	if _, err := c.Uphold(1030); err != nil {
		t.Fatalf("Uphold failed: %v", err)
	}
	if err := c.AcceptAppeal(1040); !errors.Is(err, impl.ErrAppealConcluded) {
		t.Fatalf("accept after conclusion error = %v, want ErrAppealConcluded", err)
	}
	if _, err := c.RequestTemporaryRestore(1040, 1050); !errors.Is(err, impl.ErrAppealConcluded) {
		t.Fatalf("restore after conclusion error = %v, want ErrAppealConcluded", err)
	}
	if _, err := c.Uphold(1040); !errors.Is(err, impl.ErrAppealConcluded) {
		t.Fatalf("second uphold error = %v, want ErrAppealConcluded", err)
	}
	if _, err := c.Revoke(1040); !errors.Is(err, impl.ErrAppealConcluded) {
		t.Fatalf("revoke after uphold error = %v, want ErrAppealConcluded", err)
	}
	if count, err := c.ExpireRestore(1100); err != nil || count != 0 {
		t.Fatalf("expiry after conclusion = %d, %v, want 0 and no error", count, err)
	}
}

func TestSnapshotRestoreKeepsAppealState(t *testing.T) {
	c := acceptedAppealCase(t)
	mustRestoreWindow(t, c, 1020, 1040)

	snap := c.Snapshot()
	if snap.CaseID != "case-9" || snap.EffectiveAt != 1000 || snap.Duration != 100 {
		t.Fatalf("snapshot identity = %+v", snap)
	}
	if snap.State != impl.CaseAppealAccepted || snap.Appeal.State != impl.AppealAcceptedState {
		t.Fatalf("snapshot states = %+v, want an accepted appeal", snap)
	}
	if len(snap.Windows) != 1 || snap.Windows[0].ExpiresAt != 1040 || snap.Windows[0].State != impl.WindowActive {
		t.Fatalf("snapshot windows = %+v, want one active window ending at 1040", snap.Windows)
	}

	fresh := mustModerationCase(t)
	if err := fresh.Restore(snap); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := fresh.State(); got != impl.CaseAppealAccepted {
		t.Fatalf("restored state = %q, want %q", got, impl.CaseAppealAccepted)
	}
	if got := fresh.ModerationEndAt(); got != 1100 {
		t.Fatalf("restored moderation end = %d, want 1100", got)
	}
	if !fresh.ContentVisible(1025) || fresh.ContentVisible(1040) {
		t.Fatalf("restored window visibility is inconsistent")
	}
	windows := fresh.RestoreWindows()
	if len(windows) != 1 || windows[0].StartAt != 1020 || windows[0].ExpiresAt != 1040 {
		t.Fatalf("restored windows = %+v, want 1020 to 1040", windows)
	}

	bad := snap
	bad.Duration = 0
	if err := fresh.Restore(bad); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad duration snapshot error = %v, want ErrBadSnapshot", err)
	}
	bad = snap
	bad.State = "broken"
	if err := fresh.Restore(bad); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad state snapshot error = %v, want ErrBadSnapshot", err)
	}
}
