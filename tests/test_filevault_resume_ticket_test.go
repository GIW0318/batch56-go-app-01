package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-filevault-03"
)

func mustCreateSession(t *testing.T, f *impl.FilevaultResumeTicket, sessionID string) impl.Session {
	t.Helper()
	sess, err := f.CreateSession(sessionID)
	if err != nil {
		t.Fatalf("CreateSession(%q) failed: %v", sessionID, err)
	}
	return sess
}

func mustIssueTicket(t *testing.T, f *impl.FilevaultResumeTicket, sessionID string, now int64) impl.Ticket {
	t.Helper()
	ticket, err := f.IssueTicket(sessionID, now)
	if err != nil {
		t.Fatalf("IssueTicket(%q) failed: %v", sessionID, err)
	}
	return ticket
}

func mustConfirm(t *testing.T, f *impl.FilevaultResumeTicket, sessionID string, chunk int) {
	t.Helper()
	if err := f.ConfirmChunk(sessionID, chunk); err != nil {
		t.Fatalf("ConfirmChunk(%q, %d) failed: %v", sessionID, chunk, err)
	}
}

func TestCreateSessionUsesCurrentRule(t *testing.T) {
	f := impl.NewFilevaultResumeTicket(1024, 10, 60000)
	sess := mustCreateSession(t, f, "s1")
	if sess.RuleVersion != 1 || sess.ChunkSize != 1024 || sess.TotalChunks != 10 {
		t.Fatalf("session = %+v, want rule 1 with 10 chunks of 1024", sess)
	}
	bitmap, err := f.GetBitmap("s1")
	if err != nil {
		t.Fatalf("GetBitmap failed: %v", err)
	}
	if len(bitmap.Confirmed) != 0 || bitmap.Digest == "" {
		t.Fatalf("fresh bitmap = %+v, want no confirmed chunks and a non-empty digest", bitmap)
	}
	if _, err := f.GetBitmap("ghost"); !errors.Is(err, impl.ErrUnknownSession) {
		t.Fatalf("GetBitmap(ghost) error = %v, want %v", err, impl.ErrUnknownSession)
	}
}

func TestTicketBindsSessionRuleAndDigest(t *testing.T) {
	f := impl.NewFilevaultResumeTicket(1024, 10, impl.MaxTicketTTLMillis*2)
	mustCreateSession(t, f, "s1")
	bitmap, err := f.GetBitmap("s1")
	if err != nil {
		t.Fatalf("GetBitmap failed: %v", err)
	}
	ticket := mustIssueTicket(t, f, "s1", 1000)
	if ticket.SessionID != "s1" || ticket.RuleVersion != 1 {
		t.Fatalf("ticket = %+v, want session s1 under rule 1", ticket)
	}
	if ticket.BitmapDigest != bitmap.Digest {
		t.Fatalf("ticket digest = %q, want %q", ticket.BitmapDigest, bitmap.Digest)
	}
	if ticket.State != impl.TicketActive {
		t.Fatalf("ticket state = %q, want %q", ticket.State, impl.TicketActive)
	}
	if ticket.IssuedAt != 1000 || ticket.ExpiresAt != 1000+impl.MaxTicketTTLMillis {
		t.Fatalf("ticket validity = [%d,%d], want the seven day ceiling from 1000", ticket.IssuedAt, ticket.ExpiresAt)
	}
}

func TestIssueTicketRejectsSecondActiveTicket(t *testing.T) {
	f := impl.NewFilevaultResumeTicket(1024, 10, 60000)
	mustCreateSession(t, f, "s1")
	mustIssueTicket(t, f, "s1", 1000)
	if _, err := f.IssueTicket("s1", 2000); !errors.Is(err, impl.ErrTicketActive) {
		t.Fatalf("second IssueTicket error = %v, want %v", err, impl.ErrTicketActive)
	}
}

func TestResumeStartsAfterConfirmedChunks(t *testing.T) {
	f := impl.NewFilevaultResumeTicket(512, 8, 600000)
	mustCreateSession(t, f, "s1")
	mustConfirm(t, f, "s1", 0)
	mustConfirm(t, f, "s1", 1)
	mustConfirm(t, f, "s1", 2)
	ticket := mustIssueTicket(t, f, "s1", 1000)
	bitmap, err := f.GetBitmap("s1")
	if err != nil {
		t.Fatalf("GetBitmap failed: %v", err)
	}

	res, err := f.Resume(ticket.ID, 0, 2000)
	if err != nil {
		t.Fatalf("Resume failed: %v", err)
	}
	if res.StartChunk != 3 || res.StartOffset != 3*512 {
		t.Fatalf("resume start = chunk %d offset %d, want chunk 3 offset %d", res.StartChunk, res.StartOffset, 3*512)
	}
	if res.ConfirmedCount != 3 {
		t.Fatalf("confirmed count = %d, want 3", res.ConfirmedCount)
	}
	if res.BitmapDigest != bitmap.Digest {
		t.Fatalf("resume digest = %q, want %q", res.BitmapDigest, bitmap.Digest)
	}
}

func TestResumeIgnoresClientOffsetHint(t *testing.T) {
	f := impl.NewFilevaultResumeTicket(512, 8, 600000)
	mustCreateSession(t, f, "s1")
	for chunk := 0; chunk < 5; chunk++ {
		mustConfirm(t, f, "s1", chunk)
	}
	ticket := mustIssueTicket(t, f, "s1", 1000)

	res, err := f.Resume(ticket.ID, 1, 2000)
	if err != nil {
		t.Fatalf("Resume failed: %v", err)
	}
	if res.StartChunk != 5 {
		t.Fatalf("resume start chunk = %d, want the server bitmap next chunk 5, not the client hint", res.StartChunk)
	}
}

func TestResumeOccupiesTicketExclusively(t *testing.T) {
	f := impl.NewFilevaultResumeTicket(512, 8, 600000)
	mustCreateSession(t, f, "s1")
	ticket := mustIssueTicket(t, f, "s1", 1000)
	if _, err := f.Resume(ticket.ID, 0, 2000); err != nil {
		t.Fatalf("first Resume failed: %v", err)
	}
	state, err := f.TicketState(ticket.ID)
	if err != nil {
		t.Fatalf("TicketState failed: %v", err)
	}
	if state.State != impl.TicketOccupied {
		t.Fatalf("ticket state = %q, want %q", state.State, impl.TicketOccupied)
	}
	if _, err := f.Resume(ticket.ID, 0, 3000); !errors.Is(err, impl.ErrTicketOccupied) {
		t.Fatalf("second Resume error = %v, want %v", err, impl.ErrTicketOccupied)
	}
}

func TestReleaseTicketAllowsResumeAgain(t *testing.T) {
	f := impl.NewFilevaultResumeTicket(512, 8, 600000)
	mustCreateSession(t, f, "s1")
	ticket := mustIssueTicket(t, f, "s1", 1000)
	if _, err := f.Resume(ticket.ID, 0, 2000); err != nil {
		t.Fatalf("first Resume failed: %v", err)
	}
	if err := f.ReleaseTicket(ticket.ID); err != nil {
		t.Fatalf("ReleaseTicket failed: %v", err)
	}
	state, err := f.TicketState(ticket.ID)
	if err != nil {
		t.Fatalf("TicketState failed: %v", err)
	}
	if state.State != impl.TicketActive {
		t.Fatalf("ticket state after release = %q, want %q", state.State, impl.TicketActive)
	}
	if _, err := f.Resume(ticket.ID, 0, 3000); err != nil {
		t.Fatalf("Resume after release failed: %v", err)
	}
}

func TestApplyChunkRuleInvalidatesActiveTickets(t *testing.T) {
	f := impl.NewFilevaultResumeTicket(512, 8, 600000)
	mustCreateSession(t, f, "s1")
	ticket := mustIssueTicket(t, f, "s1", 1000)
	if err := f.ApplyChunkRule(2); err != nil {
		t.Fatalf("ApplyChunkRule failed: %v", err)
	}
	state, err := f.TicketState(ticket.ID)
	if err != nil {
		t.Fatalf("TicketState failed: %v", err)
	}
	if state.State != impl.TicketInvalid {
		t.Fatalf("ticket state = %q, want %q", state.State, impl.TicketInvalid)
	}
	if _, err := f.Resume(ticket.ID, 0, 2000); !errors.Is(err, impl.ErrRuleVersionChanged) {
		t.Fatalf("Resume after rule change error = %v, want %v", err, impl.ErrRuleVersionChanged)
	}
}

func TestExpiredTicketRejected(t *testing.T) {
	f := impl.NewFilevaultResumeTicket(512, 8, 60000)
	mustCreateSession(t, f, "s1")
	ticket := mustIssueTicket(t, f, "s1", 1000)
	if _, err := f.Resume(ticket.ID, 0, 1000+60001); !errors.Is(err, impl.ErrTicketExpired) {
		t.Fatalf("Resume after expiry error = %v, want %v", err, impl.ErrTicketExpired)
	}
	state, err := f.TicketState(ticket.ID)
	if err != nil {
		t.Fatalf("TicketState failed: %v", err)
	}
	if state.State != impl.TicketExpired {
		t.Fatalf("ticket state = %q, want %q", state.State, impl.TicketExpired)
	}
}

func TestConfirmChunkAdvancesBitmapAndDigest(t *testing.T) {
	f := impl.NewFilevaultResumeTicket(512, 8, 600000)
	mustCreateSession(t, f, "s1")
	ticket := mustIssueTicket(t, f, "s1", 1000)
	mustConfirm(t, f, "s1", 4)

	bitmap, err := f.GetBitmap("s1")
	if err != nil {
		t.Fatalf("GetBitmap failed: %v", err)
	}
	if len(bitmap.Confirmed) != 1 || bitmap.Confirmed[0] != 4 {
		t.Fatalf("bitmap confirmed = %v, want [4]", bitmap.Confirmed)
	}
	res, err := f.Resume(ticket.ID, 0, 2000)
	if err != nil {
		t.Fatalf("Resume after confirm failed: %v", err)
	}
	if res.BitmapDigest != bitmap.Digest {
		t.Fatalf("resume digest = %q, want the refreshed %q", res.BitmapDigest, bitmap.Digest)
	}
	if res.ConfirmedCount != 1 {
		t.Fatalf("confirmed count = %d, want 1", res.ConfirmedCount)
	}
}

func TestConfirmChunkRangeChecked(t *testing.T) {
	f := impl.NewFilevaultResumeTicket(512, 8, 600000)
	mustCreateSession(t, f, "s1")
	if err := f.ConfirmChunk("s1", 8); !errors.Is(err, impl.ErrChunkOutOfRange) {
		t.Fatalf("ConfirmChunk(8) error = %v, want %v", err, impl.ErrChunkOutOfRange)
	}
	if err := f.ConfirmChunk("s1", -1); !errors.Is(err, impl.ErrChunkOutOfRange) {
		t.Fatalf("ConfirmChunk(-1) error = %v, want %v", err, impl.ErrChunkOutOfRange)
	}
	bitmap, err := f.GetBitmap("s1")
	if err != nil {
		t.Fatalf("GetBitmap failed: %v", err)
	}
	if len(bitmap.Confirmed) != 0 {
		t.Fatalf("bitmap confirmed = %v, want empty", bitmap.Confirmed)
	}
}

func TestListConfirmedSorted(t *testing.T) {
	f := impl.NewFilevaultResumeTicket(512, 8, 600000)
	mustCreateSession(t, f, "s1")
	mustConfirm(t, f, "s1", 4)
	mustConfirm(t, f, "s1", 0)
	mustConfirm(t, f, "s1", 2)
	got := f.ListConfirmed("s1")
	want := []int{0, 2, 4}
	if len(got) != len(want) {
		t.Fatalf("confirmed = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("confirmed = %v, want %v", got, want)
		}
	}
}

func TestInvalidateTicketBlocksResume(t *testing.T) {
	f := impl.NewFilevaultResumeTicket(512, 8, 600000)
	mustCreateSession(t, f, "s1")
	ticket := mustIssueTicket(t, f, "s1", 1000)
	if err := f.InvalidateTicket(ticket.ID, "operator"); err != nil {
		t.Fatalf("InvalidateTicket failed: %v", err)
	}
	state, err := f.TicketState(ticket.ID)
	if err != nil {
		t.Fatalf("TicketState failed: %v", err)
	}
	if state.State != impl.TicketInvalid || state.Reason != "operator" {
		t.Fatalf("ticket state = %+v, want invalid with reason operator", state)
	}
	if _, err := f.Resume(ticket.ID, 0, 2000); !errors.Is(err, impl.ErrTicketInvalid) {
		t.Fatalf("Resume after invalidation error = %v, want %v", err, impl.ErrTicketInvalid)
	}
}

func TestConcurrentResumeSingleWinner(t *testing.T) {
	f := impl.NewFilevaultResumeTicket(512, 8, 600000)
	mustCreateSession(t, f, "s1")
	ticket := mustIssueTicket(t, f, "s1", 1000)

	var mu sync.Mutex
	wins := 0
	occupied := 0
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := f.Resume(ticket.ID, 0, 2000)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				wins++
			case errors.Is(err, impl.ErrTicketOccupied):
				occupied++
			default:
				t.Errorf("unexpected concurrent Resume error: %v", err)
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("successful concurrent resumes = %d, want 1", wins)
	}
	if occupied != 7 {
		t.Fatalf("occupied errors = %d, want 7", occupied)
	}
}

func TestRestartSessionAllowsNewTicketAfterRuleChange(t *testing.T) {
	f := impl.NewFilevaultResumeTicket(512, 8, 600000)
	mustCreateSession(t, f, "s1")
	mustConfirm(t, f, "s1", 0)
	mustConfirm(t, f, "s1", 1)
	mustIssueTicket(t, f, "s1", 1000)
	if err := f.ApplyChunkRule(2); err != nil {
		t.Fatalf("ApplyChunkRule failed: %v", err)
	}
	sess, err := f.RestartSession("s1")
	if err != nil {
		t.Fatalf("RestartSession failed: %v", err)
	}
	if sess.RuleVersion != 2 {
		t.Fatalf("restarted session rule = %d, want 2", sess.RuleVersion)
	}
	ticket := mustIssueTicket(t, f, "s1", 3000)
	if ticket.RuleVersion != 2 {
		t.Fatalf("new ticket rule = %d, want 2", ticket.RuleVersion)
	}
	if _, err := f.Resume(ticket.ID, 0, 4000); err != nil {
		t.Fatalf("Resume on the restarted session failed: %v", err)
	}
}
