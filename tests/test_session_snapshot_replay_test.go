package task

import (
	"errors"
	"sort"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-session-06"
)

func standardReplay(t *testing.T) *impl.SessionSnapshotReplay {
	t.Helper()
	replay, err := impl.NewSessionSnapshotReplay(impl.ReplayOptions{MaxPending: 16})
	if err != nil {
		t.Fatalf("NewSessionSnapshotReplay failed: %v", err)
	}
	return replay
}

func mustLogin(t *testing.T, replay *impl.SessionSnapshotReplay, sessionID, userID string, expiry int64) impl.Operation {
	t.Helper()
	op, err := replay.Login(sessionID, userID, expiry)
	if err != nil {
		t.Fatalf("Login(%q, %q, %d) failed: %v", sessionID, userID, expiry, err)
	}
	return op
}

func mustRenew(t *testing.T, replay *impl.SessionSnapshotReplay, sessionID string, expiry int64) impl.Operation {
	t.Helper()
	op, err := replay.Renew(sessionID, expiry)
	if err != nil {
		t.Fatalf("Renew(%q, %d) failed: %v", sessionID, expiry, err)
	}
	return op
}

func mustLogout(t *testing.T, replay *impl.SessionSnapshotReplay, sessionID string) impl.Operation {
	t.Helper()
	op, err := replay.Logout(sessionID)
	if err != nil {
		t.Fatalf("Logout(%q) failed: %v", sessionID, err)
	}
	return op
}

func mustSnapshot(t *testing.T, replay *impl.SessionSnapshotReplay) impl.Snapshot {
	t.Helper()
	snap, err := replay.TakeSnapshot()
	if err != nil {
		t.Fatalf("TakeSnapshot failed: %v", err)
	}
	return snap
}

func mustRestore(t *testing.T, replay *impl.SessionSnapshotReplay, snap impl.Snapshot) impl.RestorePlan {
	t.Helper()
	plan, err := replay.RestoreFromSnapshot(snap)
	if err != nil {
		t.Fatalf("RestoreFromSnapshot failed: %v", err)
	}
	return plan
}

func viewOf(t *testing.T, replay *impl.SessionSnapshotReplay, sessionID string) impl.SessionView {
	t.Helper()
	view, ok := replay.SessionState(sessionID)
	if !ok {
		t.Fatalf("SessionState(%q) missing", sessionID)
	}
	return view
}

func TestNewReplayRejectsInvalidOptions(t *testing.T) {
	for _, maxPending := range []int{0, -1} {
		if _, err := impl.NewSessionSnapshotReplay(impl.ReplayOptions{MaxPending: maxPending}); !errors.Is(err, impl.ErrInvalidOptions) {
			t.Fatalf("MaxPending %d error = %v, want ErrInvalidOptions", maxPending, err)
		}
	}
	if _, err := impl.NewSessionSnapshotReplay(impl.ReplayOptions{MaxPending: 4}); err != nil {
		t.Fatalf("valid options error = %v, want nil", err)
	}
}

func TestLoginValidatesInputAndAssignsSequence(t *testing.T) {
	replay := standardReplay(t)
	if _, err := replay.Login("", "user-a", 100); !errors.Is(err, impl.ErrInvalidSession) {
		t.Fatalf("empty session error = %v, want ErrInvalidSession", err)
	}
	if _, err := replay.Login("s1", "", 100); !errors.Is(err, impl.ErrInvalidSession) {
		t.Fatalf("empty user error = %v, want ErrInvalidSession", err)
	}
	if _, err := replay.Login("s1", "user-a", 0); !errors.Is(err, impl.ErrInvalidExpiry) {
		t.Fatalf("zero expiry error = %v, want ErrInvalidExpiry", err)
	}
	first := mustLogin(t, replay, "s1", "user-a", 100)
	if first.Seq != 1 || first.Generation != 0 || first.Kind != impl.OpLogin {
		t.Fatalf("first op = %+v, want seq 1 generation 0 login", first)
	}
	if _, err := replay.Login("s1", "user-a", 200); !errors.Is(err, impl.ErrSessionExists) {
		t.Fatalf("duplicate login error = %v, want ErrSessionExists", err)
	}
	view := viewOf(t, replay, "s1")
	if !view.Valid || view.UserID != "user-a" || view.Expiry != 100 || view.LastSeq != 1 {
		t.Fatalf("session view = %+v, want valid user-a expiry 100 last seq 1", view)
	}
	second := mustLogin(t, replay, "s2", "user-b", 300)
	if second.Seq != 2 || second.Generation != 0 {
		t.Fatalf("second op = %+v, want seq 2 generation 0", second)
	}
	if sessions := replay.Sessions(); len(sessions) != 2 {
		t.Fatalf("session count = %d, want 2", len(sessions))
	}
}

func TestRenewMovesExpiryForwardOnly(t *testing.T) {
	replay := standardReplay(t)
	mustLogin(t, replay, "s1", "user-a", 100)
	renewed := mustRenew(t, replay, "s1", 200)
	if renewed.Seq != 2 || renewed.Kind != impl.OpRenew {
		t.Fatalf("renew op = %+v, want seq 2 renew", renewed)
	}
	if view := viewOf(t, replay, "s1"); view.Expiry != 200 || view.LastSeq != 2 {
		t.Fatalf("view after renew = %+v, want expiry 200 last seq 2", view)
	}
	if _, err := replay.Renew("s1", 200); !errors.Is(err, impl.ErrExpiryNotForward) {
		t.Fatalf("equal expiry error = %v, want ErrExpiryNotForward", err)
	}
	if _, err := replay.Renew("s1", 150); !errors.Is(err, impl.ErrExpiryNotForward) {
		t.Fatalf("backward expiry error = %v, want ErrExpiryNotForward", err)
	}
	if _, err := replay.Renew("s-missing", 300); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("unknown session error = %v, want ErrSessionNotFound", err)
	}
	if _, err := replay.Renew("", 300); !errors.Is(err, impl.ErrInvalidSession) {
		t.Fatalf("empty session error = %v, want ErrInvalidSession", err)
	}
	if _, err := replay.Renew("s1", 0); !errors.Is(err, impl.ErrInvalidExpiry) {
		t.Fatalf("zero expiry error = %v, want ErrInvalidExpiry", err)
	}
}

func TestLogoutCreatesTombstone(t *testing.T) {
	replay := standardReplay(t)
	mustLogin(t, replay, "s1", "user-a", 100)
	mustLogout(t, replay, "s1")
	view := viewOf(t, replay, "s1")
	if view.Valid {
		t.Fatalf("view after logout = %+v, want invalid", view)
	}
	if _, err := replay.Logout("s1"); !errors.Is(err, impl.ErrSessionLoggedOut) {
		t.Fatalf("second logout error = %v, want ErrSessionLoggedOut", err)
	}
	if _, err := replay.Logout("s-missing"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("unknown logout error = %v, want ErrSessionNotFound", err)
	}
	if sessions := replay.Sessions(); len(sessions) != 0 {
		t.Fatalf("valid session count = %d, want 0", len(sessions))
	}
}

func TestTakeSnapshotCapturesGeneration(t *testing.T) {
	replay := standardReplay(t)
	mustLogin(t, replay, "s1", "user-a", 100)
	mustLogin(t, replay, "s2", "user-b", 200)
	mustLogout(t, replay, "s2")
	snap := mustSnapshot(t, replay)
	if snap.Generation != 0 {
		t.Fatalf("snapshot generation = %d, want 0", snap.Generation)
	}
	if len(snap.Sessions) != 1 || snap.Sessions[0].SessionID != "s1" {
		t.Fatalf("snapshot sessions = %+v, want only s1", snap.Sessions)
	}
	if len(snap.Tombstones) != 1 || snap.Tombstones[0] != "s2" {
		t.Fatalf("snapshot tombstones = %v, want s2", snap.Tombstones)
	}
	if replay.CurrentGeneration() != 1 {
		t.Fatalf("current generation = %d, want 1", replay.CurrentGeneration())
	}
	second := mustSnapshot(t, replay)
	if second.Generation != 1 || replay.CurrentGeneration() != 2 {
		t.Fatalf("second snapshot generation = %d current = %d, want 1 and 2", second.Generation, replay.CurrentGeneration())
	}
}

func TestVerifyGenerationAndRejectStale(t *testing.T) {
	replay := standardReplay(t)
	loginA := mustLogin(t, replay, "s1", "user-a", 100)
	snap := mustSnapshot(t, replay)
	loginB := mustLogin(t, replay, "s2", "user-b", 200)
	if loginB.Generation != 1 {
		t.Fatalf("post snapshot generation = %d, want 1", loginB.Generation)
	}
	if err := replay.VerifyGeneration(0); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("generation 0 error = %v, want ErrStaleGeneration", err)
	}
	if err := replay.VerifyGeneration(1); err != nil {
		t.Fatalf("generation 1 error = %v, want nil", err)
	}
	if err := replay.VerifyGeneration(-1); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("negative generation error = %v, want ErrStaleGeneration", err)
	}
	kept, err := replay.RejectStale([]impl.Operation{loginB, loginA})
	if err != nil {
		t.Fatalf("RejectStale failed: %v", err)
	}
	if len(kept) != 1 || kept[0].SessionID != "s2" {
		t.Fatalf("kept ops = %+v, want only the post snapshot login", kept)
	}
	if snap.Generation != 0 {
		t.Fatalf("snapshot generation changed to %d", snap.Generation)
	}
}

func TestRestoreFromSnapshotLoadsCut(t *testing.T) {
	replay := standardReplay(t)
	mustLogin(t, replay, "s1", "user-a", 100)
	mustLogin(t, replay, "s2", "user-b", 200)
	mustLogout(t, replay, "s2")
	snap := mustSnapshot(t, replay)
	plan := mustRestore(t, replay, snap)
	if plan.SnapshotGeneration != 0 || plan.ReplayFloor != 0 || plan.SessionCount != 1 || plan.TombstoneCount != 1 {
		t.Fatalf("restore plan = %+v, want generation 0 floor 0 one session one tombstone", plan)
	}
	if view := viewOf(t, replay, "s1"); !view.Valid {
		t.Fatalf("s1 after restore = %+v, want valid", view)
	}
	if view := viewOf(t, replay, "s2"); view.Valid {
		t.Fatalf("s2 after restore = %+v, want tombstoned", view)
	}
	if _, ok := replay.SessionState("s-missing"); ok {
		t.Fatalf("unknown session reported as known")
	}
}

func TestReplayLoginAfterSnapshot(t *testing.T) {
	replay := standardReplay(t)
	mustLogin(t, replay, "s1", "user-a", 100)
	snap := mustSnapshot(t, replay)
	loginB := mustLogin(t, replay, "s2", "user-b", 200)
	mustRestore(t, replay, snap)
	applied, err := replay.ReplayOperations([]impl.Operation{loginB})
	if err != nil {
		t.Fatalf("ReplayOperations failed: %v", err)
	}
	if applied != 1 {
		t.Fatalf("applied = %d, want 1", applied)
	}
	view := viewOf(t, replay, "s2")
	if !view.Valid || view.UserID != "user-b" || view.Expiry != 200 {
		t.Fatalf("replayed session = %+v, want valid user-b expiry 200", view)
	}
	if view := viewOf(t, replay, "s1"); !view.Valid {
		t.Fatalf("snapshot session = %+v, want valid", view)
	}
}

func TestReplayLogoutKillsSnapshotSession(t *testing.T) {
	replay := standardReplay(t)
	mustLogin(t, replay, "s1", "user-a", 100)
	snap := mustSnapshot(t, replay)
	logout := mustLogout(t, replay, "s1")
	mustRestore(t, replay, snap)
	applied, err := replay.ReplayOperations([]impl.Operation{logout})
	if err != nil {
		t.Fatalf("ReplayOperations failed: %v", err)
	}
	if applied != 1 {
		t.Fatalf("applied = %d, want 1", applied)
	}
	if view := viewOf(t, replay, "s1"); view.Valid {
		t.Fatalf("session after replayed logout = %+v, want invalid", view)
	}
}

func TestReplayRenewIsIdempotent(t *testing.T) {
	replay := standardReplay(t)
	mustLogin(t, replay, "s1", "user-a", 100)
	snap := mustSnapshot(t, replay)
	renew := mustRenew(t, replay, "s1", 200)
	mustRestore(t, replay, snap)
	applied, err := replay.ReplayOperations([]impl.Operation{renew})
	if err != nil {
		t.Fatalf("first replay failed: %v", err)
	}
	if applied != 1 {
		t.Fatalf("first applied = %d, want 1", applied)
	}
	if view := viewOf(t, replay, "s1"); view.Expiry != 200 {
		t.Fatalf("expiry after first replay = %d, want 200", view.Expiry)
	}
	applied, err = replay.ReplayOperations([]impl.Operation{renew})
	if err != nil {
		t.Fatalf("second replay failed: %v", err)
	}
	if applied != 0 {
		t.Fatalf("second applied = %d, want 0", applied)
	}
	if view := viewOf(t, replay, "s1"); view.Expiry != 200 {
		t.Fatalf("expiry after second replay = %d, want 200", view.Expiry)
	}
}

func TestReplaySortsBySequence(t *testing.T) {
	replay := standardReplay(t)
	mustLogin(t, replay, "s1", "user-a", 100)
	snap := mustSnapshot(t, replay)
	older := mustRenew(t, replay, "s1", 150)
	newer := mustRenew(t, replay, "s1", 200)
	mustRestore(t, replay, snap)
	applied, err := replay.ReplayOperations([]impl.Operation{newer, older})
	if err != nil {
		t.Fatalf("ReplayOperations failed: %v", err)
	}
	if applied != 2 {
		t.Fatalf("applied = %d, want 2", applied)
	}
	view := viewOf(t, replay, "s1")
	if view.Expiry != 200 || view.LastSeq != newer.Seq {
		t.Fatalf("view after out of order replay = %+v, want expiry 200 last seq %d", view, newer.Seq)
	}
}

func TestTombstoneBlocksLaterLogin(t *testing.T) {
	replay := standardReplay(t)
	mustLogin(t, replay, "s1", "user-a", 100)
	snap := mustSnapshot(t, replay)
	loginB := mustLogin(t, replay, "s2", "user-b", 200)
	mustRestore(t, replay, snap)
	if err := replay.ApplyTombstone("s2"); err != nil {
		t.Fatalf("ApplyTombstone failed: %v", err)
	}
	applied, err := replay.ReplayOperations([]impl.Operation{loginB})
	if err != nil {
		t.Fatalf("ReplayOperations failed: %v", err)
	}
	if applied != 0 {
		t.Fatalf("applied = %d, want 0 for tombstoned login", applied)
	}
	if view := viewOf(t, replay, "s2"); view.Valid {
		t.Fatalf("tombstoned session revived: %+v", view)
	}
}

func TestQueuedLoginAppliedOnceOnSeal(t *testing.T) {
	replay := standardReplay(t)
	mustLogin(t, replay, "s1", "user-a", 100)
	snap := mustSnapshot(t, replay)
	mustRestore(t, replay, snap)
	queued := mustLogin(t, replay, "s2", "user-b", 200)
	if len(replay.PendingOps()) != 1 || replay.PendingOps()[0].SessionID != "s2" {
		t.Fatalf("pending ops = %+v, want one login for s2", replay.PendingOps())
	}
	if _, ok := replay.SessionState("s2"); ok {
		t.Fatalf("queued login applied before seal")
	}
	applied, err := replay.SealRestore()
	if err != nil {
		t.Fatalf("SealRestore failed: %v", err)
	}
	if applied != 1 {
		t.Fatalf("sealed applied = %d, want 1", applied)
	}
	if len(replay.PendingOps()) != 0 {
		t.Fatalf("pending ops after seal = %+v, want empty", replay.PendingOps())
	}
	view := viewOf(t, replay, "s2")
	if !view.Valid || view.UserID != "user-b" || view.LastSeq != queued.Seq {
		t.Fatalf("sealed session = %+v, want valid user-b seq %d", view, queued.Seq)
	}
	if _, err := replay.SealRestore(); !errors.Is(err, impl.ErrRestoreSealed) {
		t.Fatalf("second seal error = %v, want ErrRestoreSealed", err)
	}
	direct := mustLogin(t, replay, "s3", "user-c", 300)
	if direct.Seq != queued.Seq+1 {
		t.Fatalf("post seal seq = %d, want %d", direct.Seq, queued.Seq+1)
	}
	if view := viewOf(t, replay, "s3"); !view.Valid {
		t.Fatalf("post seal login = %+v, want applied immediately", view)
	}
}

func TestQueuedOpsKeepOrderAndCapacity(t *testing.T) {
	replay := standardReplay(t)
	mustLogin(t, replay, "s1", "user-a", 100)
	snap := mustSnapshot(t, replay)
	mustRestore(t, replay, snap)
	older := mustRenew(t, replay, "s1", 150)
	newer := mustRenew(t, replay, "s1", 200)
	pending := replay.PendingOps()
	if len(pending) != 2 || pending[0].Seq >= pending[1].Seq {
		t.Fatalf("pending ops = %+v, want two ordered ops", pending)
	}
	applied, err := replay.SealRestore()
	if err != nil {
		t.Fatalf("SealRestore failed: %v", err)
	}
	if applied != 2 {
		t.Fatalf("applied = %d, want 2", applied)
	}
	view := viewOf(t, replay, "s1")
	if !view.Valid || view.Expiry != 200 || view.LastSeq != newer.Seq {
		t.Fatalf("queued session = %+v, want valid expiry 200 last seq %d", view, newer.Seq)
	}
	if older.Seq >= newer.Seq {
		t.Fatalf("queued older seq %d not before newer seq %d", older.Seq, newer.Seq)
	}
	small, err := impl.NewSessionSnapshotReplay(impl.ReplayOptions{MaxPending: 1})
	if err != nil {
		t.Fatalf("small replay failed: %v", err)
	}
	mustLogin(t, small, "s1", "user-a", 100)
	smallSnap := mustSnapshot(t, small)
	mustRestore(t, small, smallSnap)
	mustLogin(t, small, "s2", "user-b", 100)
	if _, err := small.Login("s3", "user-c", 100); !errors.Is(err, impl.ErrPendingQueueFull) {
		t.Fatalf("queue full error = %v, want ErrPendingQueueFull", err)
	}
	if len(small.PendingOps()) != 1 {
		t.Fatalf("small pending = %+v, want only s2", small.PendingOps())
	}
}

func TestConcurrentLoginsDuringRestore(t *testing.T) {
	replay := standardReplay(t)
	mustLogin(t, replay, "seed", "user-seed", 100)
	snap := mustSnapshot(t, replay)
	mustRestore(t, replay, snap)
	const workers = 8
	var wg sync.WaitGroup
	ops := make(chan impl.Operation, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			op, err := replay.Login("s-"+string(rune('a'+index)), "user", 200)
			if err != nil {
				errs <- err
				return
			}
			ops <- op
		}(i)
	}
	wg.Wait()
	close(ops)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent queued login failed: %v", err)
	}
	seqs := make([]int64, 0, workers)
	for op := range ops {
		seqs = append(seqs, op.Seq)
	}
	if len(seqs) != workers {
		t.Fatalf("queued op count = %d, want %d", len(seqs), workers)
	}
	sort.Slice(seqs, func(i, j int) bool { return seqs[i] < seqs[j] })
	for i := 1; i < len(seqs); i++ {
		if seqs[i] == seqs[i-1] {
			t.Fatalf("duplicate seq %d in queued logins", seqs[i])
		}
	}
	if len(replay.PendingOps()) != workers {
		t.Fatalf("pending count = %d, want %d", len(replay.PendingOps()), workers)
	}
	applied, err := replay.SealRestore()
	if err != nil {
		t.Fatalf("SealRestore failed: %v", err)
	}
	if applied != workers {
		t.Fatalf("applied = %d, want %d", applied, workers)
	}
	if sessions := replay.Sessions(); len(sessions) != workers+1 {
		t.Fatalf("session count = %d, want %d", len(sessions), workers+1)
	}
}
