package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
	ErrInvalidTicket       = errors.New("invalid ticket")
	ErrTicketNotFound      = errors.New("ticket not found")
	ErrTicketExpired       = errors.New("ticket expired")
	ErrTicketRevoked       = errors.New("ticket revoked")
	ErrAudienceMismatch    = errors.New("ticket audience mismatch")
	ErrReplayWindowExpired = errors.New("replay outside the idempotency window")
	ErrSessionNotFound     = errors.New("session not found")
	ErrInvalidApp          = errors.New("invalid application")
	ErrTicketExists        = errors.New("ticket already exists")
)

// Ticket lifecycle states.
const (
	TicketIssued   = "issued"
	TicketConsumed = "consumed"
	TicketExpired  = "expired"
	TicketRevoked  = "revoked"
)

// Ticket is one single sign-on ticket issued by the identity center.
type Ticket struct {
	ID         string
	UserID     string
	Audience   string
	IssuedAt   int64
	ExpiresAt  int64
	Status     string
	ConsumedBy string
	ConsumedAt int64
}

// Session is one application session derived from one ticket.
type Session struct {
	ID        string
	TicketID  string
	AppID     string
	UserID    string
	CreatedAt int64
	Active    bool
}

// ExchangeResult reports the session behind one exchange, replayed or fresh.
type ExchangeResult struct {
	Session  Session
	Replayed bool
}

// SSOTicketExchange issues tickets and exchanges them for app sessions.
//
// mu guards every map and the ticket/session state transitions. Holding it
// across the whole exchange decision serializes concurrent exchanges of the
// same ticket: exactly one caller creates the derived session, and every
// other caller inside the idempotency window receives that same session.
type SSOTicketExchange struct {
	mu       sync.Mutex
	window   int64
	tickets  map[string]Ticket
	sessions map[string]Session
	byTicket map[string][]string
}

// NewTicketExchange builds an exchange with the given idempotency window in
// seconds. A negative window is normalized to zero, so only repeats at the
// same anchor instant stay inside the window.
func NewTicketExchange(idempotencyWindow int64) *SSOTicketExchange {
	if idempotencyWindow < 0 {
		idempotencyWindow = 0
	}
	return &SSOTicketExchange{
		window:   idempotencyWindow,
		tickets:  make(map[string]Ticket),
		sessions: make(map[string]Session),
		byTicket: make(map[string][]string),
	}
}

// IssueTicket signs one ticket bound to one audience and lifetime. A
// duplicate ticket ID is rejected without overwriting the original ticket.
func (e *SSOTicketExchange) IssueTicket(id, userID, audience string, issuedAt, expiresAt int64) (Ticket, error) {
	if id == "" || userID == "" || audience == "" || expiresAt <= issuedAt {
		return Ticket{}, ErrInvalidTicket
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	if _, exists := e.tickets[id]; exists {
		return Ticket{}, ErrTicketExists
	}

	ticket := Ticket{
		ID:        id,
		UserID:    userID,
		Audience:  audience,
		IssuedAt:  issuedAt,
		ExpiresAt: expiresAt,
		Status:    TicketIssued,
	}
	e.tickets[id] = ticket
	return ticket, nil
}

// BindAudience checks that one application may exchange one ticket.
func (e *SSOTicketExchange) BindAudience(ticketID, appID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	ticket, ok := e.tickets[ticketID]
	if !ok {
		return ErrTicketNotFound
	}
	if appID == "" {
		return ErrInvalidApp
	}
	if appID != ticket.Audience {
		return ErrAudienceMismatch
	}
	return nil
}

// ExchangeTicket consumes one ticket and returns the derived session.
func (e *SSOTicketExchange) ExchangeTicket(ticketID, appID string, at int64) (ExchangeResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	ticket, ok := e.tickets[ticketID]
	if !ok {
		return ExchangeResult{}, ErrTicketNotFound
	}
	if appID == "" {
		return ExchangeResult{}, ErrInvalidApp
	}
	if appID != ticket.Audience {
		return ExchangeResult{}, ErrAudienceMismatch
	}

	switch ticket.Status {
	case TicketRevoked:
		return ExchangeResult{}, ErrTicketRevoked
	case TicketExpired:
		return ExchangeResult{}, ErrTicketExpired
	}

	// Reaching the expiry instant is already past validity: at == ExpiresAt
	// is rejected and the ticket is moved to the expired state.
	if at >= ticket.ExpiresAt {
		ticket.Status = TicketExpired
		e.tickets[ticketID] = ticket
		return ExchangeResult{}, ErrTicketExpired
	}

	if ticket.Status == TicketConsumed {
		return e.replayLocked(ticket, at)
	}

	// Fresh exchange: the one-time ticket derives exactly one session, whose
	// ID is the ticket ID plus a per-ticket sequence number.
	sessionID := fmt.Sprintf("%s-%d", ticketID, len(e.byTicket[ticketID])+1)
	session := Session{
		ID:        sessionID,
		TicketID:  ticketID,
		AppID:     appID,
		UserID:    ticket.UserID,
		CreatedAt: at,
		Active:    true,
	}
	e.sessions[sessionID] = session
	e.byTicket[ticketID] = append(e.byTicket[ticketID], sessionID)

	ticket.Status = TicketConsumed
	ticket.ConsumedBy = appID
	ticket.ConsumedAt = at
	e.tickets[ticketID] = ticket

	return ExchangeResult{Session: session, Replayed: false}, nil
}

// replayLocked returns the single session already derived from a consumed
// ticket when the repeat falls inside the idempotency window. The window is
// anchored at the first exchange (ConsumedAt); a replay never refreshes it.
func (e *SSOTicketExchange) replayLocked(ticket Ticket, at int64) (ExchangeResult, error) {
	sessionIDs := e.byTicket[ticket.ID]
	if len(sessionIDs) == 0 {
		return ExchangeResult{}, ErrSessionNotFound
	}

	if at-ticket.ConsumedAt > e.window {
		return ExchangeResult{}, ErrReplayWindowExpired
	}

	return ExchangeResult{
		Session:  e.sessions[sessionIDs[0]],
		Replayed: true,
	}, nil
}

// RejectReplay reports whether a repeat exchange at `at` is still inside the
// idempotency window anchored at the ticket's first consumption.
func (e *SSOTicketExchange) RejectReplay(ticketID string, at int64) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	ticket, ok := e.tickets[ticketID]
	if !ok {
		return ErrTicketNotFound
	}
	if ticket.Status != TicketConsumed {
		return nil
	}
	if at-ticket.ConsumedAt > e.window {
		return ErrReplayWindowExpired
	}
	return nil
}

// ExpireTicket marks one ticket as expired and blocks further exchanges.
func (e *SSOTicketExchange) ExpireTicket(ticketID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	ticket, ok := e.tickets[ticketID]
	if !ok {
		return ErrTicketNotFound
	}
	ticket.Status = TicketExpired
	e.tickets[ticketID] = ticket
	return nil
}

// RevokeTicket marks one ticket as revoked and blocks further exchanges.
// Sessions already derived before revocation stay active by design.
func (e *SSOTicketExchange) RevokeTicket(ticketID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	ticket, ok := e.tickets[ticketID]
	if !ok {
		return ErrTicketNotFound
	}
	ticket.Status = TicketRevoked
	e.tickets[ticketID] = ticket
	return nil
}

// LogoutApp revokes every active session belonging to one application.
// Sessions of other applications and all ticket states are untouched.
func (e *SSOTicketExchange) LogoutApp(appID string) (int, error) {
	if appID == "" {
		return 0, ErrInvalidApp
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	revoked := 0
	for sessionID, session := range e.sessions {
		if session.AppID == appID && session.Active {
			session.Active = false
			e.sessions[sessionID] = session
			revoked++
		}
	}
	return revoked, nil
}

// LogoutAll revokes every active session derived from one ticket. Sessions
// derived from other tickets — including other tickets of the same
// application — are untouched, and the ticket itself is not revoked.
func (e *SSOTicketExchange) LogoutAll(ticketID string) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if _, ok := e.tickets[ticketID]; !ok {
		return 0, ErrTicketNotFound
	}

	revoked := 0
	for sessionID, session := range e.sessions {
		if session.TicketID == ticketID && session.Active {
			session.Active = false
			e.sessions[sessionID] = session
			revoked++
		}
	}
	return revoked, nil
}

// ListSessions returns the sessions derived from one ticket, ordered by
// creation time and then by session ID.
func (e *SSOTicketExchange) ListSessions(ticketID string) []Session {
	e.mu.Lock()
	defer e.mu.Unlock()

	sessionIDs := e.byTicket[ticketID]
	sessions := make([]Session, 0, len(sessionIDs))
	for _, sessionID := range sessionIDs {
		sessions = append(sessions, e.sessions[sessionID])
	}
	sort.SliceStable(sessions, func(i, j int) bool {
		if sessions[i].CreatedAt != sessions[j].CreatedAt {
			return sessions[i].CreatedAt < sessions[j].CreatedAt
		}
		return sessions[i].ID < sessions[j].ID
	})
	return sessions
}

// GetTicket returns the current state of one ticket.
func (e *SSOTicketExchange) GetTicket(ticketID string) (Ticket, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	ticket, ok := e.tickets[ticketID]
	if !ok {
		return Ticket{}, ErrTicketNotFound
	}
	return ticket, nil
}

// SessionState returns one session.
func (e *SSOTicketExchange) SessionState(sessionID string) (Session, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	session, ok := e.sessions[sessionID]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	return session, nil
}

// ActiveSessionCount returns the number of currently active sessions of one
// application.
func (e *SSOTicketExchange) ActiveSessionCount(appID string) int {
	e.mu.Lock()
	defer e.mu.Unlock()

	count := 0
	for _, session := range e.sessions {
		if session.AppID == appID && session.Active {
			count++
		}
	}
	return count
}
