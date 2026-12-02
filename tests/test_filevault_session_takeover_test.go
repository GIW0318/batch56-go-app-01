package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-filevault-02"
)

func mustTakeover(t *testing.T, max int) *impl.FilevaultSessionTakeover {
	t.Helper()
	v, err := impl.NewFilevaultSessionTakeover(max)
	if err != nil {
		t.Fatalf("new takeover: %v", err)
	}
	return v
}

func mustOpen(t *testing.T, v *impl.FilevaultSessionTakeover, key, owner string, blocks int) impl.UploadSession {
	t.Helper()
	s, err := v.OpenSession(key, owner, blocks)
	if err != nil {
		t.Fatalf("open %s: %v", key, err)
	}
	return s
}

func mustSubmit(t *testing.T, v *impl.FilevaultSessionTakeover, sessionID string, index int, digest string) {
	t.Helper()
	if err := v.SubmitChunk(sessionID, index, digest); err != nil {
		t.Fatalf("submit %s block %d: %v", sessionID, index, err)
	}
}

func acceptAll(index int, digest string) bool { return true }

func TestNewTakeoverRejectsNonPositiveLimit(t *testing.T) {
	if _, err := impl.NewFilevaultSessionTakeover(0); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("want ErrInvalidConfig for zero limit, got %v", err)
	}
	if _, err := impl.NewFilevaultSessionTakeover(-3); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("want ErrInvalidConfig for negative limit, got %v", err)
	}
	if _, err := impl.NewFilevaultSessionTakeover(4); err != nil {
		t.Fatalf("valid limit rejected: %v", err)
	}
}

func TestOpenSessionRejectsInvalidParams(t *testing.T) {
	v := mustTakeover(t, 4)
	if _, err := v.OpenSession("", "owner-a", 4); !errors.Is(err, impl.ErrInvalidSession) {
		t.Fatalf("want ErrInvalidSession for empty key, got %v", err)
	}
	if _, err := v.OpenSession("file-1", "", 4); !errors.Is(err, impl.ErrInvalidSession) {
		t.Fatalf("want ErrInvalidSession for empty owner, got %v", err)
	}
	if _, err := v.OpenSession("file-1", "owner-a", 0); !errors.Is(err, impl.ErrInvalidSession) {
		t.Fatalf("want ErrInvalidSession for zero blocks, got %v", err)
	}
	if got := len(v.ListSessions("file-1")); got != 0 {
		t.Fatalf("invalid opens must not create sessions, got %d", got)
	}
}

func TestOpenSessionCreatesActiveSession(t *testing.T) {
	v := mustTakeover(t, 4)
	s := mustOpen(t, v, "file-1", "owner-a", 3)
	if s.SessionID == "" || s.FileKey != "file-1" || s.Owner != "owner-a" {
		t.Fatalf("session = %+v", s)
	}
	if s.Generation != 1 || s.BlockCount != 3 || s.Status != impl.SessionActive {
		t.Fatalf("session = %+v", s)
	}
	active, ok := v.ActiveSession("file-1")
	if !ok || active.SessionID != s.SessionID {
		t.Fatalf("active session = %+v, ok=%v", active, ok)
	}
	if got := len(v.ListSessions("file-1")); got != 1 {
		t.Fatalf("want 1 session, got %d", got)
	}
}

func TestOpenSessionRejectsSecondActiveForSameKey(t *testing.T) {
	v := mustTakeover(t, 4)
	mustOpen(t, v, "file-1", "owner-a", 3)
	if _, err := v.OpenSession("file-1", "owner-b", 3); !errors.Is(err, impl.ErrActiveSession) {
		t.Fatalf("want ErrActiveSession, got %v", err)
	}
	if got := len(v.ListSessions("file-1")); got != 1 {
		t.Fatalf("want 1 session, got %d", got)
	}
}

func TestSubmitChunkConfirmsAndBitmapSorted(t *testing.T) {
	v := mustTakeover(t, 4)
	s := mustOpen(t, v, "file-1", "owner-a", 3)
	mustSubmit(t, v, s.SessionID, 2, "digest-2")
	mustSubmit(t, v, s.SessionID, 0, "digest-0")
	bitmap := v.Bitmap("file-1")
	if len(bitmap) != 2 || bitmap[0] != 0 || bitmap[1] != 2 {
		t.Fatalf("bitmap = %v", bitmap)
	}
	if got := v.ChunkStatus("file-1", 0); got != impl.ChunkConfirmed {
		t.Fatalf("chunk 0 status = %s", got)
	}
	if !v.VerifyChunk("file-1", 0, "digest-0") {
		t.Fatalf("verify must accept stored digest")
	}
	if v.VerifyChunk("file-1", 0, "other") {
		t.Fatalf("verify must reject different digest")
	}
	if got := v.ChunkStatus("file-1", 1); got != impl.ChunkPending {
		t.Fatalf("chunk 1 status = %s", got)
	}
}

func TestSubmitChunkRejectsDuplicateAndRange(t *testing.T) {
	v := mustTakeover(t, 4)
	s := mustOpen(t, v, "file-1", "owner-a", 2)
	mustSubmit(t, v, s.SessionID, 0, "digest-0")
	if err := v.SubmitChunk(s.SessionID, 0, "digest-0"); !errors.Is(err, impl.ErrChunkAlreadyConfirmed) {
		t.Fatalf("want ErrChunkAlreadyConfirmed, got %v", err)
	}
	if err := v.SubmitChunk(s.SessionID, 5, "digest-5"); !errors.Is(err, impl.ErrChunkRange) {
		t.Fatalf("want ErrChunkRange, got %v", err)
	}
	if err := v.SubmitChunk(s.SessionID, 1, ""); !errors.Is(err, impl.ErrInvalidChunk) {
		t.Fatalf("want ErrInvalidChunk, got %v", err)
	}
	if got := len(v.Bitmap("file-1")); got != 1 {
		t.Fatalf("bitmap must stay at 1, got %d", got)
	}
}

func TestSubmitChunkRejectsUnknownSession(t *testing.T) {
	v := mustTakeover(t, 4)
	if err := v.SubmitChunk("missing", 0, "digest-0"); !errors.Is(err, impl.ErrSessionUnknown) {
		t.Fatalf("want ErrSessionUnknown, got %v", err)
	}
}

func TestTakeOverFreezesPreviousSession(t *testing.T) {
	v := mustTakeover(t, 4)
	first := mustOpen(t, v, "file-1", "owner-a", 4)
	mustSubmit(t, v, first.SessionID, 0, "digest-0")
	mustSubmit(t, v, first.SessionID, 1, "digest-1")
	res, err := v.TakeOver("file-1", "owner-b")
	if err != nil {
		t.Fatalf("takeover: %v", err)
	}
	if res.Previous.SessionID != first.SessionID || res.Previous.Status != impl.SessionTakenOver {
		t.Fatalf("previous = %+v", res.Previous)
	}
	if res.Current.Generation != 2 || res.Current.Status != impl.SessionActive || res.Current.Owner != "owner-b" {
		t.Fatalf("current = %+v", res.Current)
	}
	if res.Candidates != 2 || res.TakeoverCount != 1 {
		t.Fatalf("takeover result = %+v", res)
	}
	if got := v.TakeoverCount("file-1"); got != 1 {
		t.Fatalf("want takeover count 1, got %d", got)
	}
	sessions := v.ListSessions("file-1")
	if len(sessions) != 2 || sessions[0].Status != impl.SessionTakenOver || sessions[1].Status != impl.SessionActive {
		t.Fatalf("sessions = %+v", sessions)
	}
}

func TestTakeOverRejectsAtLimit(t *testing.T) {
	v := mustTakeover(t, 1)
	mustOpen(t, v, "file-1", "owner-a", 3)
	if _, err := v.TakeOver("file-1", "owner-b"); err != nil {
		t.Fatalf("first takeover: %v", err)
	}
	second, err := v.TakeOver("file-1", "owner-c")
	if !errors.Is(err, impl.ErrTakeoverLimit) {
		t.Fatalf("want ErrTakeoverLimit, got %v", err)
	}
	if second.Current.SessionID != "" {
		t.Fatalf("failed takeover must not return a session: %+v", second)
	}
	if got := v.TakeoverCount("file-1"); got != 1 {
		t.Fatalf("takeover count must stay 1, got %d", got)
	}
	active, ok := v.ActiveSession("file-1")
	if !ok || active.Generation != 2 {
		t.Fatalf("active session changed: %+v ok=%v", active, ok)
	}
}

func TestInheritBlocksVerifiesEachBlock(t *testing.T) {
	v := mustTakeover(t, 4)
	first := mustOpen(t, v, "file-1", "owner-a", 3)
	mustSubmit(t, v, first.SessionID, 0, "digest-0")
	mustSubmit(t, v, first.SessionID, 1, "digest-1")
	mustSubmit(t, v, first.SessionID, 2, "digest-2")
	res, err := v.TakeOver("file-1", "owner-b")
	if err != nil {
		t.Fatalf("takeover: %v", err)
	}
	inherit, err := v.InheritBlocks(res.Current.SessionID, func(index int, digest string) bool {
		return index != 1
	})
	if err != nil {
		t.Fatalf("inherit: %v", err)
	}
	if len(inherit.Inherited) != 2 || inherit.Inherited[0] != 0 || inherit.Inherited[1] != 2 {
		t.Fatalf("inherited = %v", inherit.Inherited)
	}
	if len(inherit.Rejected) != 1 || inherit.Rejected[0] != 1 {
		t.Fatalf("rejected = %v", inherit.Rejected)
	}
	bitmap := v.Bitmap("file-1")
	if len(bitmap) != 2 || bitmap[0] != 0 || bitmap[1] != 2 {
		t.Fatalf("bitmap after inherit = %v", bitmap)
	}
	if !v.VerifyChunk("file-1", 2, "digest-2") {
		t.Fatalf("inherited block must keep its digest")
	}
	if v.VerifyChunk("file-1", 1, "digest-1") {
		t.Fatalf("rejected block must not be visible in the new session")
	}
}

func TestInheritBlocksRequiresSource(t *testing.T) {
	v := mustTakeover(t, 4)
	s := mustOpen(t, v, "file-1", "owner-a", 2)
	if _, err := v.InheritBlocks(s.SessionID, acceptAll); !errors.Is(err, impl.ErrNothingToInherit) {
		t.Fatalf("want ErrNothingToInherit, got %v", err)
	}
}

func TestOldSessionSubmitRejectedAfterTakeover(t *testing.T) {
	v := mustTakeover(t, 4)
	first := mustOpen(t, v, "file-1", "owner-a", 3)
	mustSubmit(t, v, first.SessionID, 0, "digest-0")
	if _, err := v.TakeOver("file-1", "owner-b"); err != nil {
		t.Fatalf("takeover: %v", err)
	}
	if err := v.SubmitChunk(first.SessionID, 2, "late-digest"); !errors.Is(err, impl.ErrSessionTakenOver) {
		t.Fatalf("want ErrSessionTakenOver, got %v", err)
	}
}

func TestCloseSessionRequiresAllBlocks(t *testing.T) {
	v := mustTakeover(t, 4)
	s := mustOpen(t, v, "file-1", "owner-a", 2)
	mustSubmit(t, v, s.SessionID, 0, "digest-0")
	if _, err := v.CloseSession(s.SessionID); !errors.Is(err, impl.ErrIncompleteUpload) {
		t.Fatalf("want ErrIncompleteUpload, got %v", err)
	}
	mustSubmit(t, v, s.SessionID, 1, "digest-1")
	closed, err := v.CloseSession(s.SessionID)
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	if closed != 2 {
		t.Fatalf("want 2 closed blocks, got %d", closed)
	}
	if _, ok := v.ActiveSession("file-1"); ok {
		t.Fatalf("closed session must not stay active")
	}
	if err := v.SubmitChunk(s.SessionID, 0, "digest-0"); !errors.Is(err, impl.ErrSessionClosed) {
		t.Fatalf("want ErrSessionClosed, got %v", err)
	}
}

func TestAbortSessionReleasesFileKey(t *testing.T) {
	v := mustTakeover(t, 4)
	first := mustOpen(t, v, "file-1", "owner-a", 3)
	mustSubmit(t, v, first.SessionID, 0, "digest-0")
	if err := v.AbortSession(first.SessionID); err != nil {
		t.Fatalf("abort: %v", err)
	}
	if _, ok := v.ActiveSession("file-1"); ok {
		t.Fatalf("aborted session must not stay active")
	}
	if got := len(v.Bitmap("file-1")); got != 0 {
		t.Fatalf("aborted session must not expose a bitmap, got %v", v.Bitmap("file-1"))
	}
	second := mustOpen(t, v, "file-1", "owner-b", 3)
	if second.Generation != 2 || second.Status != impl.SessionActive {
		t.Fatalf("second session = %+v", second)
	}
}

func TestConcurrentOpenKeepsSingleActive(t *testing.T) {
	v := mustTakeover(t, 4)
	var mu sync.Mutex
	created := 0
	rejected := 0
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			_, err := v.OpenSession("file-1", "owner-"+string(rune('a'+w)), 2)
			mu.Lock()
			switch {
			case err == nil:
				created++
			case errors.Is(err, impl.ErrActiveSession):
				rejected++
			}
			mu.Unlock()
		}(w)
	}
	wg.Wait()
	if created != 1 || rejected != 7 {
		t.Fatalf("want 1 created and 7 rejected, got %d and %d", created, rejected)
	}
	if got := len(v.ListSessions("file-1")); got != 1 {
		t.Fatalf("want exactly 1 session, got %d", got)
	}
}
