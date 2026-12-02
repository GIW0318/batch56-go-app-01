package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-session-10"
)

func newTicketExchange(t *testing.T, window int64) *impl.SSOTicketExchange {
	t.Helper()
	exchange := impl.NewTicketExchange(window)
	if exchange == nil {
		t.Fatalf("NewTicketExchange(%d) returned nil", window)
	}
	return exchange
}

func mustIssueTicket(t *testing.T, exchange *impl.SSOTicketExchange, id, userID, audience string, issuedAt, expiresAt int64) impl.Ticket {
	t.Helper()
	ticket, err := exchange.IssueTicket(id, userID, audience, issuedAt, expiresAt)
	if err != nil {
		t.Fatalf("IssueTicket(%q) failed: %v", id, err)
	}
	return ticket
}

func issueStandardTicket(t *testing.T, exchange *impl.SSOTicketExchange, id string) impl.Ticket {
	t.Helper()
	return mustIssueTicket(t, exchange, id, "u1", "app-a", 100, 1000)
}

func mustExchangeTicket(t *testing.T, exchange *impl.SSOTicketExchange, ticketID, appID string, at int64) impl.ExchangeResult {
	t.Helper()
	result, err := exchange.ExchangeTicket(ticketID, appID, at)
	if err != nil {
		t.Fatalf("ExchangeTicket(%q,%q,%d) failed: %v", ticketID, appID, at, err)
	}
	return result
}

func TestIssueTicketRejectsEmptyFields(t *testing.T) {
	exchange := newTicketExchange(t, 10)
	if _, err := exchange.IssueTicket("", "u1", "app-a", 100, 1000); !errors.Is(err, impl.ErrInvalidTicket) {
		t.Fatalf("empty id error = %v, want ErrInvalidTicket", err)
	}
	if _, err := exchange.IssueTicket("t1", "", "app-a", 100, 1000); !errors.Is(err, impl.ErrInvalidTicket) {
		t.Fatalf("empty user error = %v, want ErrInvalidTicket", err)
	}
	if _, err := exchange.IssueTicket("t1", "u1", "", 100, 1000); !errors.Is(err, impl.ErrInvalidTicket) {
		t.Fatalf("empty audience error = %v, want ErrInvalidTicket", err)
	}
}

func TestIssueTicketRejectsNonPositiveLifetime(t *testing.T) {
	exchange := newTicketExchange(t, 10)
	if _, err := exchange.IssueTicket("t1", "u1", "app-a", 100, 100); !errors.Is(err, impl.ErrInvalidTicket) {
		t.Fatalf("zero lifetime error = %v, want ErrInvalidTicket", err)
	}
	if _, err := exchange.IssueTicket("t1", "u1", "app-a", 100, 99); !errors.Is(err, impl.ErrInvalidTicket) {
		t.Fatalf("negative lifetime error = %v, want ErrInvalidTicket", err)
	}
	ticket := issueStandardTicket(t, exchange, "t1")
	if ticket.Status != impl.TicketIssued || ticket.Audience != "app-a" || ticket.UserID != "u1" {
		t.Fatalf("issued ticket = %+v, want issued app-a ticket for u1", ticket)
	}
}

func TestBindAudienceChecksMatch(t *testing.T) {
	exchange := newTicketExchange(t, 10)
	issueStandardTicket(t, exchange, "t1")
	if err := exchange.BindAudience("t1", "app-a"); err != nil {
		t.Fatalf("BindAudience matching app failed: %v", err)
	}
	if err := exchange.BindAudience("t1", "app-b"); !errors.Is(err, impl.ErrAudienceMismatch) {
		t.Fatalf("audience mismatch error = %v, want ErrAudienceMismatch", err)
	}
	if err := exchange.BindAudience("missing", "app-a"); !errors.Is(err, impl.ErrTicketNotFound) {
		t.Fatalf("unknown ticket bind error = %v, want ErrTicketNotFound", err)
	}
}

func TestExchangeRejectsUnknownTicketAndEmptyApp(t *testing.T) {
	exchange := newTicketExchange(t, 10)
	issueStandardTicket(t, exchange, "t1")
	if _, err := exchange.ExchangeTicket("missing", "app-a", 200); !errors.Is(err, impl.ErrTicketNotFound) {
		t.Fatalf("unknown ticket exchange error = %v, want ErrTicketNotFound", err)
	}
	if _, err := exchange.ExchangeTicket("t1", "", 200); !errors.Is(err, impl.ErrInvalidApp) {
		t.Fatalf("empty app exchange error = %v, want ErrInvalidApp", err)
	}
}

func TestExchangeRejectsWrongAudience(t *testing.T) {
	exchange := newTicketExchange(t, 10)
	issueStandardTicket(t, exchange, "t1")
	if _, err := exchange.ExchangeTicket("t1", "app-b", 200); !errors.Is(err, impl.ErrAudienceMismatch) {
		t.Fatalf("wrong audience exchange error = %v, want ErrAudienceMismatch", err)
	}
	ticket, err := exchange.GetTicket("t1")
	if err != nil {
		t.Fatalf("GetTicket failed: %v", err)
	}
	if ticket.Status != impl.TicketIssued || ticket.ConsumedBy != "" {
		t.Fatalf("ticket after rejected exchange = %+v, want still issued", ticket)
	}
	if got := exchange.ActiveSessionCount("app-b"); got != 0 {
		t.Fatalf("app-b session count = %d, want 0", got)
	}
}

func TestExchangeCreatesSessionAndConsumesTicket(t *testing.T) {
	exchange := newTicketExchange(t, 10)
	issueStandardTicket(t, exchange, "t1")
	result := mustExchangeTicket(t, exchange, "t1", "app-a", 200)
	if result.Replayed {
		t.Fatalf("first exchange marked as replay")
	}
	session := result.Session
	if !session.Active || session.AppID != "app-a" || session.TicketID != "t1" || session.UserID != "u1" || session.ID == "" {
		t.Fatalf("session = %+v, want active app-a session for t1", session)
	}
	ticket, err := exchange.GetTicket("t1")
	if err != nil {
		t.Fatalf("GetTicket failed: %v", err)
	}
	if ticket.Status != impl.TicketConsumed || ticket.ConsumedBy != "app-a" || ticket.ConsumedAt != 200 {
		t.Fatalf("ticket = %+v, want consumed by app-a at 200", ticket)
	}
	if got := exchange.ActiveSessionCount("app-a"); got != 1 {
		t.Fatalf("app-a session count = %d, want 1", got)
	}
}

func TestReplayWithinWindowReturnsSameSession(t *testing.T) {
	exchange := newTicketExchange(t, 10)
	issueStandardTicket(t, exchange, "t1")
	first := mustExchangeTicket(t, exchange, "t1", "app-a", 200)
	second := mustExchangeTicket(t, exchange, "t1", "app-a", 205)
	if !second.Replayed {
		t.Fatalf("repeated exchange not marked as replay")
	}
	if second.Session.ID != first.Session.ID {
		t.Fatalf("replay session = %q, want %q", second.Session.ID, first.Session.ID)
	}
	if got := exchange.ActiveSessionCount("app-a"); got != 1 {
		t.Fatalf("session count after replay = %d, want 1", got)
	}
	if got := len(exchange.ListSessions("t1")); got != 1 {
		t.Fatalf("derived session count = %d, want 1", got)
	}
}

func TestReplayOutsideWindowIsRejected(t *testing.T) {
	exchange := newTicketExchange(t, 10)
	issueStandardTicket(t, exchange, "t1")
	first := mustExchangeTicket(t, exchange, "t1", "app-a", 200)
	boundary := mustExchangeTicket(t, exchange, "t1", "app-a", 210)
	if boundary.Session.ID != first.Session.ID {
		t.Fatalf("boundary replay session = %q, want %q", boundary.Session.ID, first.Session.ID)
	}
	if _, err := exchange.ExchangeTicket("t1", "app-a", 211); !errors.Is(err, impl.ErrReplayWindowExpired) {
		t.Fatalf("late replay error = %v, want ErrReplayWindowExpired", err)
	}
	if err := exchange.RejectReplay("t1", 210); err != nil {
		t.Fatalf("RejectReplay at boundary failed: %v", err)
	}
	if err := exchange.RejectReplay("t1", 211); !errors.Is(err, impl.ErrReplayWindowExpired) {
		t.Fatalf("RejectReplay outside window error = %v, want ErrReplayWindowExpired", err)
	}
	if got := exchange.ActiveSessionCount("app-a"); got != 1 {
		t.Fatalf("session count after rejected replay = %d, want 1", got)
	}
}

func TestExchangeRejectsExpiredTicket(t *testing.T) {
	exchange := newTicketExchange(t, 10)
	mustIssueTicket(t, exchange, "t1", "u1", "app-a", 100, 300)
	if _, err := exchange.ExchangeTicket("t1", "app-a", 300); !errors.Is(err, impl.ErrTicketExpired) {
		t.Fatalf("expired exchange error = %v, want ErrTicketExpired", err)
	}
	ticket, err := exchange.GetTicket("t1")
	if err != nil {
		t.Fatalf("GetTicket failed: %v", err)
	}
	if ticket.Status != impl.TicketExpired {
		t.Fatalf("ticket status = %q, want expired", ticket.Status)
	}
	mustIssueTicket(t, exchange, "t2", "u1", "app-a", 100, 300)
	if _, err := exchange.ExchangeTicket("t2", "app-a", 299); err != nil {
		t.Fatalf("exchange before expiry failed: %v", err)
	}
}

func TestExpireTicketBlocksExchange(t *testing.T) {
	exchange := newTicketExchange(t, 10)
	issueStandardTicket(t, exchange, "t1")
	if err := exchange.ExpireTicket("t1"); err != nil {
		t.Fatalf("ExpireTicket failed: %v", err)
	}
	if _, err := exchange.ExchangeTicket("t1", "app-a", 200); !errors.Is(err, impl.ErrTicketExpired) {
		t.Fatalf("exchange after expire error = %v, want ErrTicketExpired", err)
	}
	if err := exchange.ExpireTicket("missing"); !errors.Is(err, impl.ErrTicketNotFound) {
		t.Fatalf("expire unknown ticket error = %v, want ErrTicketNotFound", err)
	}
}

func TestLogoutAppOnlyAffectsThatApp(t *testing.T) {
	exchange := newTicketExchange(t, 10)
	issueStandardTicket(t, exchange, "t1")
	mustIssueTicket(t, exchange, "t2", "u2", "app-b", 100, 1000)
	first := mustExchangeTicket(t, exchange, "t1", "app-a", 200)
	second := mustExchangeTicket(t, exchange, "t2", "app-b", 200)
	revoked, err := exchange.LogoutApp("app-a")
	if err != nil {
		t.Fatalf("LogoutApp failed: %v", err)
	}
	if revoked != 1 {
		t.Fatalf("revoked sessions = %d, want 1", revoked)
	}
	firstState, err := exchange.SessionState(first.Session.ID)
	if err != nil {
		t.Fatalf("SessionState of app-a session failed: %v", err)
	}
	if firstState.Active {
		t.Fatalf("app-a session still active after logout")
	}
	secondState, err := exchange.SessionState(second.Session.ID)
	if err != nil {
		t.Fatalf("SessionState of app-b session failed: %v", err)
	}
	if !secondState.Active {
		t.Fatalf("app-b session revoked by app-a logout")
	}
	if got := exchange.ActiveSessionCount("app-b"); got != 1 {
		t.Fatalf("app-b session count = %d, want 1", got)
	}
	if _, err := exchange.LogoutApp(""); !errors.Is(err, impl.ErrInvalidApp) {
		t.Fatalf("empty app logout error = %v, want ErrInvalidApp", err)
	}
}

func TestLogoutAllOnlyAffectsDerivedSessions(t *testing.T) {
	exchange := newTicketExchange(t, 10)
	mustIssueTicket(t, exchange, "t1", "u1", "app-a", 100, 1000)
	mustIssueTicket(t, exchange, "t2", "u2", "app-a", 100, 1000)
	first := mustExchangeTicket(t, exchange, "t1", "app-a", 200)
	second := mustExchangeTicket(t, exchange, "t2", "app-a", 200)
	revoked, err := exchange.LogoutAll("t1")
	if err != nil {
		t.Fatalf("LogoutAll failed: %v", err)
	}
	if revoked != 1 {
		t.Fatalf("revoked sessions = %d, want 1", revoked)
	}
	firstState, err := exchange.SessionState(first.Session.ID)
	if err != nil {
		t.Fatalf("SessionState of t1 session failed: %v", err)
	}
	if firstState.Active {
		t.Fatalf("session of t1 still active after LogoutAll")
	}
	secondState, err := exchange.SessionState(second.Session.ID)
	if err != nil {
		t.Fatalf("SessionState of t2 session failed: %v", err)
	}
	if !secondState.Active {
		t.Fatalf("session of t2 revoked by LogoutAll on t1")
	}
	if _, err := exchange.LogoutAll("missing"); !errors.Is(err, impl.ErrTicketNotFound) {
		t.Fatalf("logout all on unknown ticket error = %v, want ErrTicketNotFound", err)
	}
}

func TestListSessionsAndSessionState(t *testing.T) {
	exchange := newTicketExchange(t, 10)
	issueStandardTicket(t, exchange, "t1")
	result := mustExchangeTicket(t, exchange, "t1", "app-a", 200)
	sessions := exchange.ListSessions("t1")
	if len(sessions) != 1 || sessions[0].ID != result.Session.ID {
		t.Fatalf("sessions = %+v, want one session %q", sessions, result.Session.ID)
	}
	state, err := exchange.SessionState(result.Session.ID)
	if err != nil {
		t.Fatalf("SessionState failed: %v", err)
	}
	if state.ID != result.Session.ID || state.TicketID != "t1" || !state.Active {
		t.Fatalf("session state = %+v, want active session of t1", state)
	}
	if _, err := exchange.SessionState("missing"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("unknown session error = %v, want ErrSessionNotFound", err)
	}
	if got := len(exchange.ListSessions("missing")); got != 0 {
		t.Fatalf("sessions of unknown ticket = %d, want 0", got)
	}
}

func TestRevokeTicketBlocksFurtherExchange(t *testing.T) {
	exchange := newTicketExchange(t, 10)
	issueStandardTicket(t, exchange, "t1")
	if err := exchange.RevokeTicket("t1"); err != nil {
		t.Fatalf("RevokeTicket failed: %v", err)
	}
	if _, err := exchange.ExchangeTicket("t1", "app-a", 200); !errors.Is(err, impl.ErrTicketRevoked) {
		t.Fatalf("exchange of revoked ticket error = %v, want ErrTicketRevoked", err)
	}
	if err := exchange.RevokeTicket("missing"); !errors.Is(err, impl.ErrTicketNotFound) {
		t.Fatalf("revoke unknown ticket error = %v, want ErrTicketNotFound", err)
	}

	consumed := newTicketExchange(t, 10)
	issueStandardTicket(t, consumed, "t2")
	result := mustExchangeTicket(t, consumed, "t2", "app-a", 200)
	if err := consumed.RevokeTicket("t2"); err != nil {
		t.Fatalf("RevokeTicket after consumption failed: %v", err)
	}
	if _, err := consumed.ExchangeTicket("t2", "app-a", 205); !errors.Is(err, impl.ErrTicketRevoked) {
		t.Fatalf("replay of revoked ticket error = %v, want ErrTicketRevoked", err)
	}
	state, err := consumed.SessionState(result.Session.ID)
	if err != nil {
		t.Fatalf("SessionState failed: %v", err)
	}
	if !state.Active {
		t.Fatalf("session revoked together with ticket")
	}
}

func TestConcurrentExchangeCreatesSingleSession(t *testing.T) {
	exchange := newTicketExchange(t, 10)
	issueStandardTicket(t, exchange, "t1")
	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	sessionIDs := map[string]int{}
	fresh := 0
	replays := 0
	errs := make([]error, 0, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := exchange.ExchangeTicket("t1", "app-a", 200)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
				return
			}
			sessionIDs[result.Session.ID]++
			if result.Replayed {
				replays++
			} else {
				fresh++
			}
		}()
	}
	wg.Wait()
	if len(errs) != 0 {
		t.Fatalf("concurrent exchange errors: %v", errs)
	}
	if len(sessionIDs) != 1 || fresh != 1 || replays != workers-1 {
		t.Fatalf("sessions = %v fresh = %d replays = %d, want one session, one fresh, %d replays", sessionIDs, fresh, replays, workers-1)
	}
	if got := exchange.ActiveSessionCount("app-a"); got != 1 {
		t.Fatalf("active session count = %d, want 1", got)
	}
	if got := len(exchange.ListSessions("t1")); got != 1 {
		t.Fatalf("derived sessions = %d, want 1", got)
	}
}
