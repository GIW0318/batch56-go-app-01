package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-session-09"
)

func mustOpenMerge(t *testing.T, m *impl.AccountMergeSession, mergeID, from, to string) impl.Merge {
	t.Helper()
	merge, err := m.OpenMerge(mergeID, from, to)
	if err != nil {
		t.Fatalf("open merge: %v", err)
	}
	return merge
}

func mustIssue(t *testing.T, m *impl.AccountMergeSession, accountID, deviceID string) impl.Session {
	t.Helper()
	session, err := m.IssueSession(accountID, deviceID)
	if err != nil {
		t.Fatalf("issue session: %v", err)
	}
	return session
}

func mustFreeze(t *testing.T, m *impl.AccountMergeSession, mergeID string) {
	t.Helper()
	if err := m.FreezeTarget(mergeID); err != nil {
		t.Fatalf("freeze target: %v", err)
	}
}

func mustCommit(t *testing.T, m *impl.AccountMergeSession, mergeID string) int {
	t.Helper()
	count, err := m.CommitMerge(mergeID)
	if err != nil {
		t.Fatalf("commit merge: %v", err)
	}
	return count
}

func TestOpenMergeRejectsSameAccount(t *testing.T) {
	m := impl.NewAccountMergeSession()
	if _, err := m.OpenMerge("merge-1", "acc-a", "acc-a"); !errors.Is(err, impl.ErrSameAccount) {
		t.Fatalf("want ErrSameAccount, got %v", err)
	}
}

func TestOpenMergeRejectsDuplicateMergeID(t *testing.T) {
	m := impl.NewAccountMergeSession()
	mustOpenMerge(t, m, "merge-1", "acc-a", "acc-b")
	if _, err := m.OpenMerge("merge-1", "acc-c", "acc-d"); !errors.Is(err, impl.ErrMergeExists) {
		t.Fatalf("want ErrMergeExists, got %v", err)
	}
}

func TestIssueSessionBeforeFreeze(t *testing.T) {
	m := impl.NewAccountMergeSession()
	session := mustIssue(t, m, "acc-a", "device-1")
	if session.SessionID == "" || session.AccountID != "acc-a" || session.State != impl.SessionActive {
		t.Fatalf("unexpected session: %+v", session)
	}
}

func TestFreezeBlocksSourceAccountIssuance(t *testing.T) {
	m := impl.NewAccountMergeSession()
	mustOpenMerge(t, m, "merge-1", "acc-a", "acc-b")
	mustFreeze(t, m, "merge-1")
	if _, err := m.IssueSession("acc-a", "device-2"); !errors.Is(err, impl.ErrLoginBlocked) {
		t.Fatalf("want ErrLoginBlocked, got %v", err)
	}
}

func TestFreezeBlocksTargetAccountIssuance(t *testing.T) {
	m := impl.NewAccountMergeSession()
	mustOpenMerge(t, m, "merge-1", "acc-a", "acc-b")
	mustFreeze(t, m, "merge-1")
	if _, err := m.IssueSession("acc-b", "device-2"); !errors.Is(err, impl.ErrLoginBlocked) {
		t.Fatalf("want ErrLoginBlocked, got %v", err)
	}
}

func TestRejectNewLoginRoutesToRetainedAccount(t *testing.T) {
	m := impl.NewAccountMergeSession()
	mustOpenMerge(t, m, "merge-1", "acc-a", "acc-b")
	mustFreeze(t, m, "merge-1")
	if _, err := m.RejectNewLogin("merge-1", "acc-a"); !errors.Is(err, impl.ErrLoginBlocked) {
		t.Fatalf("want ErrLoginBlocked for source account, got %v", err)
	}
	session, err := m.RejectNewLogin("merge-1", "acc-b")
	if err != nil {
		t.Fatalf("retained account login: %v", err)
	}
	if session.AccountID != "acc-b" || session.MergeID != "merge-1" || session.State != impl.SessionActive {
		t.Fatalf("unexpected merge-window session: %+v", session)
	}
}

func TestRebindSessionsReturnsPreviewWithoutMutation(t *testing.T) {
	m := impl.NewAccountMergeSession()
	first := mustIssue(t, m, "acc-a", "device-1")
	second := mustIssue(t, m, "acc-a", "device-2")
	mustOpenMerge(t, m, "merge-1", "acc-a", "acc-b")
	mustFreeze(t, m, "merge-1")
	plan, err := m.RebindSessions("merge-1")
	if err != nil {
		t.Fatalf("rebind preview: %v", err)
	}
	if len(plan) != 2 {
		t.Fatalf("want 2 sessions in plan, got %d", len(plan))
	}
	for _, sessionID := range []string{first.SessionID, second.SessionID} {
		state, err := m.SessionState(sessionID)
		if err != nil {
			t.Fatalf("session state: %v", err)
		}
		if state.AccountID != "acc-a" || state.State != impl.SessionActive {
			t.Fatalf("preview must not mutate session: %+v", state)
		}
	}
}

func TestCommitMergeRebindsAndBlocksSource(t *testing.T) {
	m := impl.NewAccountMergeSession()
	first := mustIssue(t, m, "acc-a", "device-1")
	second := mustIssue(t, m, "acc-a", "device-2")
	mustOpenMerge(t, m, "merge-1", "acc-a", "acc-b")
	mustFreeze(t, m, "merge-1")
	if count := mustCommit(t, m, "merge-1"); count != 2 {
		t.Fatalf("want 2 rebound sessions, got %d", count)
	}
	for _, sessionID := range []string{first.SessionID, second.SessionID} {
		state, err := m.SessionState(sessionID)
		if err != nil {
			t.Fatalf("session state: %v", err)
		}
		if state.AccountID != "acc-b" || state.State != impl.SessionPending || state.MergeID != "merge-1" {
			t.Fatalf("unexpected rebound session: %+v", state)
		}
	}
	if _, err := m.IssueSession("acc-a", "device-3"); !errors.Is(err, impl.ErrLoginBlocked) {
		t.Fatalf("source account must stay blocked after commit, got %v", err)
	}
	if _, err := m.IssueSession("acc-b", "device-3"); err != nil {
		t.Fatalf("retained account issuance after commit: %v", err)
	}
}

func TestCommitMergeRequiresFreeze(t *testing.T) {
	m := impl.NewAccountMergeSession()
	mustOpenMerge(t, m, "merge-1", "acc-a", "acc-b")
	if _, err := m.CommitMerge("merge-1"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("want ErrInvalidState, got %v", err)
	}
}

func TestListPendingOnlyReboundSessions(t *testing.T) {
	m := impl.NewAccountMergeSession()
	first := mustIssue(t, m, "acc-a", "device-1")
	second := mustIssue(t, m, "acc-a", "device-2")
	targetOwn := mustIssue(t, m, "acc-b", "device-9")
	mustOpenMerge(t, m, "merge-1", "acc-a", "acc-b")
	mustFreeze(t, m, "merge-1")
	mustCommit(t, m, "merge-1")
	pending := m.ListPending("merge-1")
	if len(pending) != 2 {
		t.Fatalf("want 2 pending sessions, got %d", len(pending))
	}
	seen := map[string]bool{}
	for _, session := range pending {
		if session.State != impl.SessionPending {
			t.Fatalf("unexpected pending session state: %+v", session)
		}
		seen[session.SessionID] = true
	}
	if !seen[first.SessionID] || !seen[second.SessionID] {
		t.Fatalf("pending list missing rebound sessions: %+v", pending)
	}
	if seen[targetOwn.SessionID] {
		t.Fatalf("target account's own session must stay active, not pending")
	}
}

func TestRequireConfirmRevokesOtherPendingSessions(t *testing.T) {
	m := impl.NewAccountMergeSession()
	first := mustIssue(t, m, "acc-a", "device-1")
	second := mustIssue(t, m, "acc-a", "device-2")
	mustOpenMerge(t, m, "merge-1", "acc-a", "acc-b")
	mustFreeze(t, m, "merge-1")
	mustCommit(t, m, "merge-1")
	confirmed, err := m.RequireConfirm("merge-1", first.SessionID)
	if err != nil {
		t.Fatalf("require confirm: %v", err)
	}
	if confirmed.State != impl.SessionConfirmed {
		t.Fatalf("want confirmed session, got %+v", confirmed)
	}
	other, err := m.SessionState(second.SessionID)
	if err != nil {
		t.Fatalf("other session: %v", err)
	}
	if other.State != impl.SessionRevoked {
		t.Fatalf("other pending session must be revoked, got %q", other.State)
	}
	if pending := m.ListPending("merge-1"); len(pending) != 0 {
		t.Fatalf("want no pending sessions, got %d", len(pending))
	}
}

func TestRequireConfirmOnlyOnce(t *testing.T) {
	m := impl.NewAccountMergeSession()
	first := mustIssue(t, m, "acc-a", "device-1")
	mustOpenMerge(t, m, "merge-1", "acc-a", "acc-b")
	mustFreeze(t, m, "merge-1")
	mustCommit(t, m, "merge-1")
	if _, err := m.RequireConfirm("merge-1", first.SessionID); err != nil {
		t.Fatalf("first confirm: %v", err)
	}
	if _, err := m.RequireConfirm("merge-1", first.SessionID); !errors.Is(err, impl.ErrNotPending) {
		t.Fatalf("want ErrNotPending, got %v", err)
	}
}

func TestCancelMergeRestoresIssuance(t *testing.T) {
	m := impl.NewAccountMergeSession()
	mustOpenMerge(t, m, "merge-1", "acc-a", "acc-b")
	mustFreeze(t, m, "merge-1")
	if err := m.CancelMerge("merge-1"); err != nil {
		t.Fatalf("cancel merge: %v", err)
	}
	state, err := m.MergeState("merge-1")
	if err != nil {
		t.Fatalf("merge state: %v", err)
	}
	if state != impl.MergeCancelled {
		t.Fatalf("want cancelled merge, got %q", state)
	}
	if _, err := m.IssueSession("acc-a", "device-1"); err != nil {
		t.Fatalf("source issuance after cancel: %v", err)
	}
	if _, err := m.IssueSession("acc-b", "device-1"); err != nil {
		t.Fatalf("target issuance after cancel: %v", err)
	}
}

func TestCancelMergeDoesNotRestoreRevokedSession(t *testing.T) {
	m := impl.NewAccountMergeSession()
	session := mustIssue(t, m, "acc-a", "device-1")
	if err := m.RevokeSession(session.SessionID); err != nil {
		t.Fatalf("revoke session: %v", err)
	}
	mustOpenMerge(t, m, "merge-1", "acc-a", "acc-b")
	mustFreeze(t, m, "merge-1")
	if err := m.CancelMerge("merge-1"); err != nil {
		t.Fatalf("cancel merge: %v", err)
	}
	state, err := m.SessionState(session.SessionID)
	if err != nil {
		t.Fatalf("session state: %v", err)
	}
	if state.State != impl.SessionRevoked {
		t.Fatalf("revoked session must stay revoked, got %q", state.State)
	}
}

func TestConcurrentConfirmLeavesSingleIdentity(t *testing.T) {
	m := impl.NewAccountMergeSession()
	first := mustIssue(t, m, "acc-a", "device-1")
	second := mustIssue(t, m, "acc-a", "device-2")
	mustOpenMerge(t, m, "merge-1", "acc-a", "acc-b")
	mustFreeze(t, m, "merge-1")
	mustCommit(t, m, "merge-1")
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, sessionID := range []string{first.SessionID, second.SessionID} {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			if _, err := m.RequireConfirm("merge-1", id); err != nil {
				errs <- err
			}
		}(sessionID)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if !errors.Is(err, impl.ErrNotPending) {
			t.Fatalf("unexpected confirm error: %v", err)
		}
	}
	confirmed := 0
	revoked := 0
	for _, sessionID := range []string{first.SessionID, second.SessionID} {
		state, err := m.SessionState(sessionID)
		if err != nil {
			t.Fatalf("session state: %v", err)
		}
		switch state.State {
		case impl.SessionConfirmed:
			confirmed++
		case impl.SessionRevoked:
			revoked++
		}
	}
	if confirmed != 1 || revoked != 1 {
		t.Fatalf("want one confirmed and one revoked, got confirmed=%d revoked=%d", confirmed, revoked)
	}
}
