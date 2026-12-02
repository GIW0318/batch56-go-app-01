package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-session-05"
)

func newStepdown(t *testing.T) *impl.RiskStepdown {
	t.Helper()
	return impl.NewRiskStepdown(50, 2, 50)
}

func mustScore(t *testing.T, r *impl.RiskStepdown, accountID, loginID string, hour int, newDevice, newPlace bool) impl.RiskSnapshot {
	t.Helper()
	snapshot, err := r.ScoreLogin(accountID, loginID, "device-1", "place-1", hour, newDevice, newPlace)
	if err != nil {
		t.Fatalf("ScoreLogin(%q, %q) failed: %v", accountID, loginID, err)
	}
	return snapshot
}

func mustSession(t *testing.T, r *impl.RiskStepdown, accountID, loginID, sessionID string, hour int, newDevice, newPlace bool) impl.Session {
	t.Helper()
	mustScore(t, r, accountID, loginID, hour, newDevice, newPlace)
	session, err := r.StepDownSession(loginID, sessionID)
	if err != nil {
		t.Fatalf("StepDownSession(%q, %q) failed: %v", loginID, sessionID, err)
	}
	return session
}

func mustChallenge(t *testing.T, r *impl.RiskStepdown, sessionID string, at int64) impl.Challenge {
	t.Helper()
	challenge, err := r.RequireChallenge(sessionID, at)
	if err != nil {
		t.Fatalf("RequireChallenge(%q, %d) failed: %v", sessionID, at, err)
	}
	return challenge
}

func TestScoreLoginValidatesInput(t *testing.T) {
	r := newStepdown(t)
	if _, err := r.ScoreLogin("", "l1", "device-1", "place-1", 10, false, false); !errors.Is(err, impl.ErrInvalidAccount) {
		t.Fatalf("ScoreLogin with blank account error = %v, want ErrInvalidAccount", err)
	}
	if _, err := r.ScoreLogin("a1", " ", "device-1", "place-1", 10, false, false); !errors.Is(err, impl.ErrInvalidLogin) {
		t.Fatalf("ScoreLogin with blank login error = %v, want ErrInvalidLogin", err)
	}
	if _, err := r.ScoreLogin("a1", "l1", "device-1", "place-1", 24, false, false); !errors.Is(err, impl.ErrInvalidHour) {
		t.Fatalf("ScoreLogin with hour 24 error = %v, want ErrInvalidHour", err)
	}
}

func TestScoreLoginSnapshotsItems(t *testing.T) {
	r := newStepdown(t)
	snapshot := mustScore(t, r, "a1", "l1", 10, false, true)
	if snapshot.Total != 40 || len(snapshot.Items) != 1 {
		t.Fatalf("snapshot = %+v, want total 40 with one item", snapshot)
	}
	if snapshot.Items[0].Code != impl.RiskItemNewPlace || snapshot.Items[0].Points != impl.PointsNewPlace {
		t.Fatalf("snapshot item = %+v, want new_place 40", snapshot.Items[0])
	}
	stored, err := r.SnapshotRisk("l1")
	if err != nil {
		t.Fatalf("SnapshotRisk failed: %v", err)
	}
	if stored.Total != snapshot.Total || stored.LoginID != "l1" || stored.AccountID != "a1" {
		t.Fatalf("stored snapshot = %+v, want same score for a1/l1", stored)
	}
	items, err := r.ExplainScore("l1")
	if err != nil {
		t.Fatalf("ExplainScore failed: %v", err)
	}
	if len(items) != 1 || items[0].Code != impl.RiskItemNewPlace {
		t.Fatalf("explained items = %+v, want new_place", items)
	}
}

func TestScoreLoginRejectsDuplicateLogin(t *testing.T) {
	r := newStepdown(t)
	mustScore(t, r, "a1", "l1", 10, false, true)
	if _, err := r.ScoreLogin("a1", "l1", "device-2", "place-2", 11, false, true); !errors.Is(err, impl.ErrLoginExists) {
		t.Fatalf("duplicate login error = %v, want ErrLoginExists", err)
	}
}

func TestStepDownSessionBelowThresholdIsNormal(t *testing.T) {
	r := newStepdown(t)
	session := mustSession(t, r, "a1", "l1", "s1", 10, true, false)
	if session.State != impl.SessionNormal {
		t.Fatalf("session state = %q, want normal", session.State)
	}
	if session.RiskTotal != 30 {
		t.Fatalf("session risk total = %d, want 30", session.RiskTotal)
	}
}

func TestStepDownSessionOverThresholdIsRestricted(t *testing.T) {
	r := newStepdown(t)
	session := mustSession(t, r, "a1", "l1", "s1", 10, true, true)
	if session.State != impl.SessionRestricted {
		t.Fatalf("session state = %q, want restricted", session.State)
	}
	if session.RiskTotal != 70 || session.AccountID != "a1" || session.LoginID != "l1" {
		t.Fatalf("restricted session = %+v, want risk 70 for a1/l1", session)
	}
	if session.ChallengeID != "" {
		t.Fatalf("new restricted session challenge = %q, want empty", session.ChallengeID)
	}
}

func TestStepDownRequiresSnapshot(t *testing.T) {
	r := newStepdown(t)
	if _, err := r.StepDownSession("missing", "s1"); !errors.Is(err, impl.ErrLoginNotFound) {
		t.Fatalf("StepDownSession on missing login error = %v, want ErrLoginNotFound", err)
	}
	mustScore(t, r, "a1", "l1", 10, true, true)
	if _, err := r.StepDownSession("l1", "s1"); err != nil {
		t.Fatalf("StepDownSession failed: %v", err)
	}
	if _, err := r.StepDownSession("l1", "s1"); !errors.Is(err, impl.ErrSessionExists) {
		t.Fatalf("duplicate session error = %v, want ErrSessionExists", err)
	}
}

func TestRequireChallengeOnlyForRestricted(t *testing.T) {
	r := newStepdown(t)
	mustSession(t, r, "a1", "l1", "s-normal", 10, true, false)
	if _, err := r.RequireChallenge("s-normal", 100); !errors.Is(err, impl.ErrSessionState) {
		t.Fatalf("RequireChallenge on normal session error = %v, want ErrSessionState", err)
	}
	mustSession(t, r, "a2", "l2", "s-restricted", 10, true, true)
	challenge := mustChallenge(t, r, "s-restricted", 100)
	if challenge.State != impl.ChallengePending || challenge.MaxAttempts != 2 || challenge.ExpiresAt != 150 {
		t.Fatalf("challenge = %+v, want pending max 2 expires 150", challenge)
	}
	if _, err := r.RequireChallenge("s-restricted", 101); !errors.Is(err, impl.ErrChallengeExists) {
		t.Fatalf("second RequireChallenge error = %v, want ErrChallengeExists", err)
	}
	session, err := r.GetSession("s-restricted")
	if err != nil {
		t.Fatalf("GetSession failed: %v", err)
	}
	if session.ChallengeID != challenge.ChallengeID {
		t.Fatalf("session challenge = %q, want %q", session.ChallengeID, challenge.ChallengeID)
	}
}

func TestClearChallengeUpgradesOnlyCurrentSession(t *testing.T) {
	r := newStepdown(t)
	mustSession(t, r, "a1", "l1", "s1", 10, true, true)
	mustSession(t, r, "a2", "l2", "s2", 10, true, true)
	challenge := mustChallenge(t, r, "s1", 100)
	upgraded, err := r.ClearChallenge(challenge.ChallengeID)
	if err != nil {
		t.Fatalf("ClearChallenge failed: %v", err)
	}
	if upgraded.State != impl.SessionNormal {
		t.Fatalf("upgraded session state = %q, want normal", upgraded.State)
	}
	other, err := r.GetSession("s2")
	if err != nil {
		t.Fatalf("GetSession(s2) failed: %v", err)
	}
	if other.State != impl.SessionRestricted {
		t.Fatalf("other session state = %q, want restricted", other.State)
	}
}

func TestFailChallengeClosesAfterLimit(t *testing.T) {
	r := newStepdown(t)
	mustSession(t, r, "a1", "l1", "s1", 10, true, true)
	challenge := mustChallenge(t, r, "s1", 100)
	first, err := r.FailChallenge(challenge.ChallengeID, 110)
	if err != nil {
		t.Fatalf("first FailChallenge failed: %v", err)
	}
	if first.Attempts != 1 || first.State != impl.ChallengePending {
		t.Fatalf("challenge after first failure = %+v, want attempts 1 pending", first)
	}
	second, err := r.FailChallenge(challenge.ChallengeID, 120)
	if err != nil {
		t.Fatalf("second FailChallenge failed: %v", err)
	}
	if second.Attempts != 2 || second.State != impl.ChallengeFailed {
		t.Fatalf("challenge after second failure = %+v, want attempts 2 failed", second)
	}
	session, err := r.GetSession("s1")
	if err != nil {
		t.Fatalf("GetSession failed: %v", err)
	}
	if session.State != impl.SessionClosed {
		t.Fatalf("session state after failures = %q, want closed", session.State)
	}
}

func TestFailChallengeRejectsUnknownAndClosed(t *testing.T) {
	r := newStepdown(t)
	if _, err := r.FailChallenge("missing", 10); !errors.Is(err, impl.ErrChallengeNotFound) {
		t.Fatalf("FailChallenge on missing challenge error = %v, want ErrChallengeNotFound", err)
	}
	mustSession(t, r, "a1", "l1", "s1", 10, true, true)
	challenge := mustChallenge(t, r, "s1", 100)
	if _, err := r.FailChallenge(challenge.ChallengeID, 110); err != nil {
		t.Fatalf("FailChallenge failed: %v", err)
	}
	if _, err := r.FailChallenge(challenge.ChallengeID, 120); err != nil {
		t.Fatalf("second FailChallenge failed: %v", err)
	}
	if _, err := r.FailChallenge(challenge.ChallengeID, 130); !errors.Is(err, impl.ErrChallengeState) {
		t.Fatalf("FailChallenge after failure error = %v, want ErrChallengeState", err)
	}
}

func TestExpireChallengeClosesSession(t *testing.T) {
	r := newStepdown(t)
	mustSession(t, r, "a1", "l1", "s1", 10, true, true)
	challenge := mustChallenge(t, r, "s1", 100)
	if _, err := r.ExpireChallenge(challenge.ChallengeID, 150); !errors.Is(err, impl.ErrChallengeNotExpired) {
		t.Fatalf("ExpireChallenge at deadline error = %v, want ErrChallengeNotExpired", err)
	}
	expired, err := r.ExpireChallenge(challenge.ChallengeID, 151)
	if err != nil {
		t.Fatalf("ExpireChallenge failed: %v", err)
	}
	if expired.State != impl.ChallengeExpired {
		t.Fatalf("expired challenge state = %q, want expired", expired.State)
	}
	session, err := r.GetSession("s1")
	if err != nil {
		t.Fatalf("GetSession failed: %v", err)
	}
	if session.State != impl.SessionClosed {
		t.Fatalf("session state after expiry = %q, want closed", session.State)
	}
}

func TestClearChallengeAfterExpiryRejected(t *testing.T) {
	r := newStepdown(t)
	mustSession(t, r, "a1", "l1", "s1", 10, true, true)
	challenge := mustChallenge(t, r, "s1", 100)
	if _, err := r.ExpireChallenge(challenge.ChallengeID, 151); err != nil {
		t.Fatalf("ExpireChallenge failed: %v", err)
	}
	if _, err := r.ClearChallenge(challenge.ChallengeID); !errors.Is(err, impl.ErrChallengeState) {
		t.Fatalf("ClearChallenge on expired challenge error = %v, want ErrChallengeState", err)
	}
	session, err := r.GetSession("s1")
	if err != nil {
		t.Fatalf("GetSession failed: %v", err)
	}
	if session.State != impl.SessionClosed {
		t.Fatalf("session state = %q, want closed", session.State)
	}
}

func TestSessionRiskSnapshotNotRecalculated(t *testing.T) {
	r := newStepdown(t)
	mustSession(t, r, "a1", "l1", "s1", 10, true, true)
	challenge := mustChallenge(t, r, "s1", 100)
	if _, err := r.FailChallenge(challenge.ChallengeID, 110); err != nil {
		t.Fatalf("FailChallenge failed: %v", err)
	}
	session, err := r.GetSession("s1")
	if err != nil {
		t.Fatalf("GetSession failed: %v", err)
	}
	if session.RiskTotal != 70 || session.State != impl.SessionRestricted {
		t.Fatalf("session after failed attempt = %+v, want risk 70 restricted", session)
	}
	if _, err := r.ClearChallenge(challenge.ChallengeID); err != nil {
		t.Fatalf("ClearChallenge failed: %v", err)
	}
	upgraded, err := r.GetSession("s1")
	if err != nil {
		t.Fatalf("GetSession failed: %v", err)
	}
	if upgraded.State != impl.SessionNormal || upgraded.RiskTotal != 70 {
		t.Fatalf("upgraded session = %+v, want normal with risk 70", upgraded)
	}
	snapshot, err := r.SnapshotRisk("l1")
	if err != nil {
		t.Fatalf("SnapshotRisk failed: %v", err)
	}
	if snapshot.Total != 70 || len(snapshot.Items) != 2 {
		t.Fatalf("snapshot after challenge = %+v, want total 70 with two items", snapshot)
	}
}

func TestListFlaggedReturnsRestrictedCopies(t *testing.T) {
	r := newStepdown(t)
	mustSession(t, r, "a1", "l1", "s1", 10, true, true)
	mustSession(t, r, "a1", "l2", "s2", 11, true, true)
	mustSession(t, r, "a1", "l3", "s3", 12, true, false)
	flagged := r.ListFlagged("a1")
	if len(flagged) != 2 {
		t.Fatalf("flagged sessions = %d, want 2", len(flagged))
	}
	for _, session := range flagged {
		if session.State != impl.SessionRestricted {
			t.Fatalf("flagged session = %+v, want restricted", session)
		}
	}
	flagged[0].State = "tampered"
	again := r.ListFlagged("a1")
	if again[0].State != impl.SessionRestricted {
		t.Fatalf("ListFlagged exposed internal session")
	}
}

func TestCloseSessionIsSingleStep(t *testing.T) {
	r := newStepdown(t)
	mustSession(t, r, "a1", "l1", "s1", 10, true, true)
	closed, err := r.CloseSession("s1")
	if err != nil {
		t.Fatalf("CloseSession failed: %v", err)
	}
	if closed.State != impl.SessionClosed {
		t.Fatalf("closed session state = %q, want closed", closed.State)
	}
	if _, err := r.CloseSession("s1"); !errors.Is(err, impl.ErrSessionState) {
		t.Fatalf("second CloseSession error = %v, want ErrSessionState", err)
	}
	if _, err := r.RequireChallenge("s1", 100); !errors.Is(err, impl.ErrSessionState) {
		t.Fatalf("RequireChallenge on closed session error = %v, want ErrSessionState", err)
	}
}
