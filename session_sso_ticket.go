package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidTicket       = errors.New("invalid ticket")
	ErrTicketNotFound      = errors.New("ticket not found")
	ErrTicketExpired       = errors.New("ticket expired")
	ErrTicketRevoked       = errors.New("ticket revoked")
	ErrAudienceMismatch    = errors.New("ticket audience mismatch")
	ErrReplayWindowExpired = errors.New("replay outside the idempotency window")
	ErrSessionNotFound     = errors.New("session not found")
	ErrInvalidApp          = errors.New("invalid application")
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
type SSOTicketExchange struct {
}

// NewTicketExchange builds an exchange with the given idempotency window in
// seconds.
func NewTicketExchange(idempotencyWindow int64) *SSOTicketExchange {
	return nil
}

// IssueTicket signs one ticket bound to one audience and lifetime.
func (e *SSOTicketExchange) IssueTicket(id, userID, audience string, issuedAt, expiresAt int64) (Ticket, error) {
	return Ticket{}, errNotImplemented
}

// BindAudience checks that one application may exchange one ticket.
func (e *SSOTicketExchange) BindAudience(ticketID, appID string) error {
	return errNotImplemented
}

// ExchangeTicket consumes one ticket and returns the derived session.
func (e *SSOTicketExchange) ExchangeTicket(ticketID, appID string, at int64) (ExchangeResult, error) {
	return ExchangeResult{}, errNotImplemented
}

// RejectReplay tells whether a repeated exchange would fall outside the
// idempotency window.
func (e *SSOTicketExchange) RejectReplay(ticketID string, at int64) error {
	return errNotImplemented
}

// ExpireTicket marks one ticket as expired.
func (e *SSOTicketExchange) ExpireTicket(ticketID string) error {
	return errNotImplemented
}

// RevokeTicket marks one ticket as revoked.
func (e *SSOTicketExchange) RevokeTicket(ticketID string) error {
	return errNotImplemented
}

// LogoutApp revokes every active session of one application.
func (e *SSOTicketExchange) LogoutApp(appID string) (int, error) {
	return 0, errNotImplemented
}

// LogoutAll revokes every active session derived from one ticket.
func (e *SSOTicketExchange) LogoutAll(ticketID string) (int, error) {
	return 0, errNotImplemented
}

// ListSessions returns the sessions derived from one ticket.
func (e *SSOTicketExchange) ListSessions(ticketID string) []Session {
	return nil
}

// GetTicket returns the current state of one ticket.
func (e *SSOTicketExchange) GetTicket(ticketID string) (Ticket, error) {
	return Ticket{}, errNotImplemented
}

// SessionState returns one session.
func (e *SSOTicketExchange) SessionState(sessionID string) (Session, error) {
	return Session{}, errNotImplemented
}

// ActiveSessionCount returns the active session count of one application.
func (e *SSOTicketExchange) ActiveSessionCount(appID string) int {
	return 0
}
