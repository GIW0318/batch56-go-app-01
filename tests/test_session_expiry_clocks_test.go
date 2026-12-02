package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-session-08"
)

func newClocks(t *testing.T, idleTTL, absoluteTTL int64) *impl.SessionExpiryClocks {
	t.Helper()
	clocks, err := impl.NewSessionExpiryClocks(idleTTL, absoluteTTL)
	if err != nil {
		t.Fatalf("NewSessionExpiryClocks(%d, %d) failed: %v", idleTTL, absoluteTTL, err)
	}
	return clocks
}

func openSession(t *testing.T, c *impl.SessionExpiryClocks, sessionID, accountID string, at int64) impl.Session {
	t.Helper()
	session, err := c.OpenSession(sessionID, accountID, at)
	if err != nil {
		t.Fatalf("OpenSession(%q) failed: %v", sessionID, err)
	}
	return session
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	if _, err := impl.NewSessionExpiryClocks(0, 1000); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero idle ttl error = %v, want ErrInvalidConfig", err)
	}
	if _, err := impl.NewSessionExpiryClocks(1000, 500); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("idle longer than absolute error = %v, want ErrInvalidConfig", err)
	}
	if _, err := impl.NewSessionExpiryClocks(100, 100); err != nil {
		t.Fatalf("equal clocks rejected: %v", err)
	}
}

func TestOpenSessionSetsBothClocks(t *testing.T) {
	c := newClocks(t, 100, 1000)
	session := openSession(t, c, "s1", "acct-1", 1000)
	if session.IdleAt != 1100 || session.AbsoluteAt != 2000 {
		t.Fatalf("session = %+v, want idle at 1100 and absolute at 2000", session)
	}
	if session.State != impl.SessionActive || session.OpenedAt != 1000 || session.Version != 1 {
		t.Fatalf("session = %+v, want active session opened at 1000", session)
	}
	if session.Refreshes != 0 || session.LastActivityAt != 1000 {
		t.Fatalf("session = %+v, want zero refreshes and last activity at open time", session)
	}
}

func TestOpenSessionRejectsInvalid(t *testing.T) {
	c := newClocks(t, 100, 1000)
	if _, err := c.OpenSession("", "acct-1", 1000); !errors.Is(err, impl.ErrInvalidSession) {
		t.Fatalf("empty session id error = %v, want ErrInvalidSession", err)
	}
	openSession(t, c, "s1", "acct-1", 1000)
	if _, err := c.OpenSession("s1", "acct-1", 1200); !errors.Is(err, impl.ErrSessionExists) {
		t.Fatalf("duplicate session error = %v, want ErrSessionExists", err)
	}
}

func TestTouchActivitySlidesIdle(t *testing.T) {
	c := newClocks(t, 100, 1000)
	openSession(t, c, "s1", "acct-1", 1000)
	session, err := c.TouchActivity("s1", 1050)
	if err != nil {
		t.Fatalf("TouchActivity failed: %v", err)
	}
	if session.IdleAt != 1150 || session.AbsoluteAt != 2000 {
		t.Fatalf("session = %+v, want idle at 1150 and absolute still 2000", session)
	}
	if session.LastActivityAt != 1050 {
		t.Fatalf("last activity = %d, want 1050", session.LastActivityAt)
	}
}

func TestTouchActivityCappedByAbsolute(t *testing.T) {
	c := newClocks(t, 500, 1000)
	session := openSession(t, c, "s1", "acct-1", 0)
	if session.IdleAt != 500 || session.AbsoluteAt != 1000 {
		t.Fatalf("session = %+v, want idle 500 and absolute 1000", session)
	}
	session, err := c.TouchActivity("s1", 400)
	if err != nil {
		t.Fatalf("first TouchActivity failed: %v", err)
	}
	if session.IdleAt != 900 {
		t.Fatalf("idle deadline = %d, want 900", session.IdleAt)
	}
	session, err = c.TouchActivity("s1", 800)
	if err != nil {
		t.Fatalf("second TouchActivity failed: %v", err)
	}
	if session.IdleAt != 1000 {
		t.Fatalf("idle deadline = %d, want capped at absolute 1000", session.IdleAt)
	}
}

func TestRefreshDoesNotExtendIdle(t *testing.T) {
	c := newClocks(t, 100, 1000)
	openSession(t, c, "s1", "acct-1", 1000)
	if _, err := c.RefreshToken("s1", 1050); err != nil {
		t.Fatalf("first refresh failed: %v", err)
	}
	session, err := c.RefreshToken("s1", 1060)
	if err != nil {
		t.Fatalf("second refresh failed: %v", err)
	}
	if session.IdleAt != 1100 {
		t.Fatalf("idle deadline = %d, want 1100 untouched by refreshes", session.IdleAt)
	}
	if session.Refreshes != 2 {
		t.Fatalf("refreshes = %d, want 2", session.Refreshes)
	}
}

func TestRefreshAfterDeadlineExpires(t *testing.T) {
	c := newClocks(t, 100, 1000)
	openSession(t, c, "s1", "acct-1", 1000)
	if _, err := c.RefreshToken("s1", 1100); !errors.Is(err, impl.ErrSessionExpired) {
		t.Fatalf("refresh at deadline error = %v, want ErrSessionExpired", err)
	}
	session, _ := c.GetSession("s1")
	if session.State != impl.SessionExpired {
		t.Fatalf("state = %q, want %q", session.State, impl.SessionExpired)
	}
	if _, err := c.RestoreExpired("s1"); !errors.Is(err, impl.ErrSessionExpired) {
		t.Fatalf("restore error = %v, want ErrSessionExpired", err)
	}
}

func TestComputeDeadlinePicksEarlier(t *testing.T) {
	c := newClocks(t, 100, 1000)
	openSession(t, c, "s1", "acct-1", 1000)
	deadline, err := c.ComputeDeadline("s1")
	if err != nil {
		t.Fatalf("ComputeDeadline failed: %v", err)
	}
	if deadline.IdleAt != 1100 || deadline.AbsoluteAt != 2000 || deadline.EffectiveAt != 1100 {
		t.Fatalf("deadline = %+v, want idle 1100, absolute 2000, effective 1100", deadline)
	}
	if _, err := c.ExtendIdle("s1", 5000, 1000); err != nil {
		t.Fatalf("ExtendIdle failed: %v", err)
	}
	deadline, _ = c.ComputeDeadline("s1")
	if deadline.EffectiveAt != 2000 || deadline.IdleAt != 2000 {
		t.Fatalf("deadline = %+v, want effective at absolute 2000", deadline)
	}
}

func TestExtendIdleCapped(t *testing.T) {
	c := newClocks(t, 100, 1000)
	openSession(t, c, "s1", "acct-1", 1000)
	session, err := c.ExtendIdle("s1", 10000, 1000)
	if err != nil {
		t.Fatalf("ExtendIdle failed: %v", err)
	}
	if session.IdleAt != 2000 {
		t.Fatalf("idle deadline = %d, want 2000 capped by absolute", session.IdleAt)
	}
	if _, err := c.ExtendIdle("s1", 0, 1000); !errors.Is(err, impl.ErrInvalidDuration) {
		t.Fatalf("zero extension error = %v, want ErrInvalidDuration", err)
	}
}

func TestCapAbsoluteClamps(t *testing.T) {
	c := newClocks(t, 100, 1000)
	openSession(t, c, "s1", "acct-1", 1000)
	capped, err := c.CapAbsolute("s1", 5000)
	if err != nil {
		t.Fatalf("CapAbsolute failed: %v", err)
	}
	if capped != 2000 {
		t.Fatalf("capped deadline = %d, want absolute 2000", capped)
	}
	if _, err := c.CapAbsolute("s1", 0); !errors.Is(err, impl.ErrInvalidDuration) {
		t.Fatalf("zero request error = %v, want ErrInvalidDuration", err)
	}
}

func TestSweepExpiresDueOnly(t *testing.T) {
	c := newClocks(t, 100, 1000)
	openSession(t, c, "s1", "acct-1", 0)
	if _, err := c.OpenSession("s2", "acct-2", 400); err != nil {
		t.Fatalf("OpenSession(s2) failed: %v", err)
	}
	result, err := c.SweepExpired(100)
	if err != nil {
		t.Fatalf("SweepExpired failed: %v", err)
	}
	if result.Count != 1 || len(result.Expired) != 1 || result.Expired[0] != "s1" {
		t.Fatalf("sweep = %+v, want only s1 expired", result)
	}
	alive, _ := c.GetSession("s2")
	if alive.State != impl.SessionActive {
		t.Fatalf("s2 state = %q, want active", alive.State)
	}
}

func TestSweepIsIdempotent(t *testing.T) {
	c := newClocks(t, 100, 1000)
	openSession(t, c, "s1", "acct-1", 0)
	if _, err := c.SweepExpired(200); err != nil {
		t.Fatalf("first sweep failed: %v", err)
	}
	second, err := c.SweepExpired(300)
	if err != nil {
		t.Fatalf("second sweep failed: %v", err)
	}
	if second.Count != 0 || len(second.Expired) != 0 {
		t.Fatalf("second sweep = %+v, want nothing expired twice", second)
	}
	expired, _ := c.GetSession("s1")
	if expired.State != impl.SessionExpired || expired.ExpiredAt != 100 {
		t.Fatalf("session = %+v, want expired at its idle deadline 100", expired)
	}
}

func TestRenewedSessionSurvivesSweepAtOldDeadline(t *testing.T) {
	c := newClocks(t, 100, 1000)
	openSession(t, c, "s1", "acct-1", 0)
	if _, err := c.TouchActivity("s1", 99); err != nil {
		t.Fatalf("TouchActivity failed: %v", err)
	}
	result, err := c.SweepExpired(100)
	if err != nil {
		t.Fatalf("SweepExpired failed: %v", err)
	}
	if result.Count != 0 {
		t.Fatalf("sweep = %+v, want renewed session kept", result)
	}
	deadline, _ := c.ComputeDeadline("s1")
	if deadline.EffectiveAt != 199 {
		t.Fatalf("effective deadline = %d, want 199", deadline.EffectiveAt)
	}
}

func TestExpiredCannotBeRestored(t *testing.T) {
	c := newClocks(t, 100, 1000)
	openSession(t, c, "s1", "acct-1", 0)
	if _, err := c.SweepExpired(500); err != nil {
		t.Fatalf("SweepExpired failed: %v", err)
	}
	if _, err := c.RestoreExpired("s1"); !errors.Is(err, impl.ErrSessionExpired) {
		t.Fatalf("restore error = %v, want ErrSessionExpired", err)
	}
	if _, err := c.TouchActivity("s1", 600); !errors.Is(err, impl.ErrSessionExpired) {
		t.Fatalf("activity after expiry error = %v, want ErrSessionExpired", err)
	}
	if _, err := c.RefreshToken("s1", 600); !errors.Is(err, impl.ErrSessionExpired) {
		t.Fatalf("refresh after expiry error = %v, want ErrSessionExpired", err)
	}
	if _, err := c.RestoreExpired("s404"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("restore unknown error = %v, want ErrSessionNotFound", err)
	}
}

func TestListExpiringWindowAndLogout(t *testing.T) {
	c := newClocks(t, 100, 1000)
	openSession(t, c, "s1", "acct-1", 1000)
	if _, err := c.OpenSession("s2", "acct-2", 1400); err != nil {
		t.Fatalf("OpenSession(s2) failed: %v", err)
	}
	window := c.ListExpiring(1000, 200)
	if len(window) != 1 || window[0].SessionID != "s1" {
		t.Fatalf("window = %+v, want only s1 expiring within 200 ms", window)
	}
	session, err := c.Logout("s1", 1050)
	if err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
	if session.State != impl.SessionLoggedOut {
		t.Fatalf("state = %q, want %q", session.State, impl.SessionLoggedOut)
	}
	if _, err := c.TouchActivity("s1", 1060); !errors.Is(err, impl.ErrSessionState) {
		t.Fatalf("activity after logout error = %v, want ErrSessionState", err)
	}
	window = c.ListExpiring(1000, 600)
	if len(window) != 1 || window[0].SessionID != "s2" {
		t.Fatalf("window = %+v, want only s2 after logout", window)
	}
}
