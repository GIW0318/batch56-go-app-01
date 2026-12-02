package task

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// Ticket states.
const (
	TicketActive   = "active"
	TicketOccupied = "occupied"
	TicketInvalid  = "invalid"
	TicketExpired  = "expired"
)

// MaxTicketTTLMillis is the hard ceiling of a resume ticket lifetime: seven days.
const MaxTicketTTLMillis int64 = 7 * 24 * 60 * 60 * 1000

// Errors returned by FilevaultResumeTicket.
var (
	ErrInvalidArgument         = errors.New("invalid argument")
	ErrUnknownSession          = errors.New("unknown session")
	ErrDuplicateSession        = errors.New("duplicate session")
	ErrUnknownTicket           = errors.New("unknown ticket")
	ErrTicketActive            = errors.New("an active ticket already exists for the session")
	ErrTicketOccupied          = errors.New("ticket is occupied by another resume")
	ErrTicketInvalid           = errors.New("ticket is invalid")
	ErrTicketExpired           = errors.New("ticket expired")
	ErrRuleVersionChanged      = errors.New("chunk rule version changed")
	ErrBitmapDigestMismatch    = errors.New("bitmap digest mismatch")
	ErrRuleVersionNotAdvancing = errors.New("chunk rule version does not advance")
	ErrChunkOutOfRange         = errors.New("chunk out of range")
)

// Ticket is a resume credential bound to a session, a chunk rule version and a
// server side bitmap digest.
type Ticket struct {
	ID           string
	SessionID    string
	RuleVersion  int
	BitmapDigest string
	IssuedAt     int64
	ExpiresAt    int64
	State        string
	Reason       string
}

// Session is one resumable upload session.
type Session struct {
	ID          string
	RuleVersion int
	ChunkSize   int
	TotalChunks int
}

// Bitmap is the server side view of confirmed chunks.
type Bitmap struct {
	ChunkSize   int
	TotalChunks int
	Confirmed   []int
	Digest      string
}

// ResumeResult tells the caller where the resumed transfer starts.
type ResumeResult struct {
	TicketID       string
	SessionID      string
	StartChunk     int
	StartOffset    int64
	ConfirmedCount int
	BitmapDigest   string
}

// FilevaultResumeTicket issues and validates resume tickets for chunked uploads.
type FilevaultResumeTicket struct {
	mu sync.Mutex

	chunkSize          int
	totalChunks        int
	ticketTTLMillis    int64
	currentRuleVersion int
	nextTicketID       uint64
	sessions           map[string]*sessionState
	tickets            map[string]*ticketState
}

type sessionState struct {
	Session
	confirmed      map[int]struct{}
	digest         string
	ticketIDs      []string
	activeTicketID string
}

type ticketState struct {
	Ticket
	invalidCause error
}

// NewFilevaultResumeTicket creates a ticket issuer. Chunk size and chunk count
// below one are treated as one, and the ticket lifetime is capped at
// MaxTicketTTLMillis.
func NewFilevaultResumeTicket(chunkSize, totalChunks int, ticketTTLMillis int64) *FilevaultResumeTicket {
	if chunkSize < 1 {
		chunkSize = 1
	}
	if totalChunks < 1 {
		totalChunks = 1
	}
	if ticketTTLMillis > MaxTicketTTLMillis {
		ticketTTLMillis = MaxTicketTTLMillis
	}
	if ticketTTLMillis < 0 {
		ticketTTLMillis = 0
	}
	return &FilevaultResumeTicket{
		chunkSize:          chunkSize,
		totalChunks:        totalChunks,
		ticketTTLMillis:    ticketTTLMillis,
		currentRuleVersion: 1,
		sessions:           make(map[string]*sessionState),
		tickets:            make(map[string]*ticketState),
	}
}

// CreateSession opens a resumable session under the current chunk rule.
func (f *FilevaultResumeTicket) CreateSession(sessionID string) (Session, error) {
	if sessionID == "" {
		return Session{}, ErrInvalidArgument
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if _, exists := f.sessions[sessionID]; exists {
		return Session{}, ErrDuplicateSession
	}
	sess := &sessionState{
		Session: Session{
			ID:          sessionID,
			RuleVersion: f.currentRuleVersion,
			ChunkSize:   f.chunkSize,
			TotalChunks: f.totalChunks,
		},
		confirmed: make(map[int]struct{}),
	}
	sess.digest = digestBitmap(sess.ChunkSize, sess.TotalChunks, sess.confirmed)
	f.sessions[sessionID] = sess
	return sess.Session, nil
}

// IssueTicket issues a resume ticket bound to the session bitmap and rule version.
func (f *FilevaultResumeTicket) IssueTicket(sessionID string, now int64) (Ticket, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	sess, exists := f.sessions[sessionID]
	if !exists {
		return Ticket{}, ErrUnknownSession
	}
	if sess.RuleVersion != f.currentRuleVersion {
		return Ticket{}, ErrRuleVersionChanged
	}

	if current := f.tickets[sess.activeTicketID]; current != nil {
		switch current.State {
		case TicketActive, TicketOccupied:
			if now > current.ExpiresAt {
				f.expireTicketLocked(sess, current)
			} else {
				return Ticket{}, ErrTicketActive
			}
		default:
			sess.activeTicketID = ""
		}
	}

	f.nextTicketID++
	id := fmt.Sprintf("ticket-%d", f.nextTicketID)
	ticket := &ticketState{
		Ticket: Ticket{
			ID:           id,
			SessionID:    sessionID,
			RuleVersion:  sess.RuleVersion,
			BitmapDigest: sess.digest,
			IssuedAt:     now,
			ExpiresAt:    addMillisCapped(now, f.ticketTTLMillis),
			State:        TicketActive,
		},
	}
	f.tickets[id] = ticket
	sess.ticketIDs = append(sess.ticketIDs, id)
	sess.activeTicketID = id
	return ticket.Ticket, nil
}

// Resume validates the ticket and reports the first chunk still missing on the
// server. The client offset is only a hint.
func (f *FilevaultResumeTicket) Resume(ticketID string, clientOffset int64, now int64) (ResumeResult, error) {
	_ = clientOffset

	f.mu.Lock()
	defer f.mu.Unlock()

	ticket, exists := f.tickets[ticketID]
	if !exists {
		return ResumeResult{}, ErrUnknownTicket
	}
	if ticket.State == TicketInvalid {
		return ResumeResult{}, ticket.invalidError()
	}
	if ticket.State == TicketExpired {
		return ResumeResult{}, ErrTicketExpired
	}
	if now > ticket.ExpiresAt {
		f.expireTicketLocked(f.sessions[ticket.SessionID], ticket)
		return ResumeResult{}, ErrTicketExpired
	}
	if ticket.RuleVersion != f.currentRuleVersion {
		f.invalidateTicketLocked(ticket, ErrRuleVersionChanged, "chunk rule version changed")
		return ResumeResult{}, ErrRuleVersionChanged
	}

	sess, exists := f.sessions[ticket.SessionID]
	if !exists {
		return ResumeResult{}, ErrUnknownSession
	}
	if sess.RuleVersion != ticket.RuleVersion {
		f.invalidateTicketLocked(ticket, ErrRuleVersionChanged, "chunk rule version changed")
		return ResumeResult{}, ErrRuleVersionChanged
	}
	if ticket.State == TicketOccupied {
		return ResumeResult{}, ErrTicketOccupied
	}
	if ticket.BitmapDigest != sess.digest {
		return ResumeResult{}, ErrBitmapDigestMismatch
	}

	startChunk := sess.TotalChunks
	for chunk := 0; chunk < sess.TotalChunks; chunk++ {
		if _, confirmed := sess.confirmed[chunk]; !confirmed {
			startChunk = chunk
			break
		}
	}

	ticket.State = TicketOccupied
	return ResumeResult{
		TicketID:       ticket.ID,
		SessionID:      sess.ID,
		StartChunk:     startChunk,
		StartOffset:    int64(startChunk) * int64(sess.ChunkSize),
		ConfirmedCount: len(sess.confirmed),
		BitmapDigest:   sess.digest,
	}, nil
}

// ApplyChunkRule switches the active chunk rule version and invalidates tickets
// bound to the previous version.
func (f *FilevaultResumeTicket) ApplyChunkRule(ruleVersion int) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if ruleVersion <= f.currentRuleVersion {
		return ErrRuleVersionNotAdvancing
	}
	f.currentRuleVersion = ruleVersion
	for _, ticket := range f.tickets {
		if ticket.RuleVersion < f.currentRuleVersion &&
			(ticket.State == TicketActive || ticket.State == TicketOccupied) {
			f.invalidateTicketLocked(ticket, ErrRuleVersionChanged, "chunk rule version changed")
		}
	}
	return nil
}

// GetBitmap returns the server side bitmap of a session.
func (f *FilevaultResumeTicket) GetBitmap(sessionID string) (Bitmap, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	sess, exists := f.sessions[sessionID]
	if !exists {
		return Bitmap{}, ErrUnknownSession
	}
	return Bitmap{
		ChunkSize:   sess.ChunkSize,
		TotalChunks: sess.TotalChunks,
		Confirmed:   confirmedChunks(sess.confirmed),
		Digest:      sess.digest,
	}, nil
}

// ConfirmChunk marks one chunk as received by the server.
func (f *FilevaultResumeTicket) ConfirmChunk(sessionID string, chunk int) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	sess, exists := f.sessions[sessionID]
	if !exists {
		return ErrUnknownSession
	}
	if chunk < 0 || chunk >= sess.TotalChunks {
		return ErrChunkOutOfRange
	}
	if _, confirmed := sess.confirmed[chunk]; confirmed {
		return nil
	}

	sess.confirmed[chunk] = struct{}{}
	sess.digest = digestBitmap(sess.ChunkSize, sess.TotalChunks, sess.confirmed)
	for _, id := range sess.ticketIDs {
		ticket := f.tickets[id]
		if ticket == nil || ticket.State != TicketActive {
			continue
		}
		if ticket.RuleVersion == sess.RuleVersion {
			ticket.BitmapDigest = sess.digest
		}
	}
	return nil
}

// InvalidateTicket voids a ticket with a reason.
func (f *FilevaultResumeTicket) InvalidateTicket(ticketID, reason string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	ticket, exists := f.tickets[ticketID]
	if !exists {
		return ErrUnknownTicket
	}
	f.invalidateTicketLocked(ticket, ErrTicketInvalid, reason)
	return nil
}

// ReleaseTicket releases the occupancy a resume holds on a ticket.
func (f *FilevaultResumeTicket) ReleaseTicket(ticketID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	ticket, exists := f.tickets[ticketID]
	if !exists {
		return ErrUnknownTicket
	}
	switch ticket.State {
	case TicketActive:
		return nil
	case TicketOccupied:
		ticket.State = TicketActive
		return nil
	case TicketExpired:
		return ErrTicketExpired
	default:
		return ticket.invalidError()
	}
}

// ListConfirmed returns the confirmed chunk indexes of a session in ascending order.
func (f *FilevaultResumeTicket) ListConfirmed(sessionID string) []int {
	f.mu.Lock()
	defer f.mu.Unlock()

	sess, exists := f.sessions[sessionID]
	if !exists {
		return nil
	}
	return confirmedChunks(sess.confirmed)
}

// RestartSession reopens a session under the current chunk rule.
func (f *FilevaultResumeTicket) RestartSession(sessionID string) (Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	sess, exists := f.sessions[sessionID]
	if !exists {
		return Session{}, ErrUnknownSession
	}
	for _, id := range sess.ticketIDs {
		ticket := f.tickets[id]
		if ticket == nil {
			continue
		}
		if ticket.State == TicketActive || ticket.State == TicketOccupied {
			f.invalidateTicketLocked(ticket, ErrTicketInvalid, "session restarted")
		}
	}
	sess.RuleVersion = f.currentRuleVersion
	sess.activeTicketID = ""
	return sess.Session, nil
}

// TicketState returns the current state of a ticket.
func (f *FilevaultResumeTicket) TicketState(ticketID string) (Ticket, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	ticket, exists := f.tickets[ticketID]
	if !exists {
		return Ticket{}, ErrUnknownTicket
	}
	return ticket.Ticket, nil
}

func (f *FilevaultResumeTicket) invalidateTicketLocked(ticket *ticketState, cause error, reason string) {
	ticket.State = TicketInvalid
	ticket.Reason = reason
	ticket.invalidCause = cause
	if sess := f.sessions[ticket.SessionID]; sess != nil && sess.activeTicketID == ticket.ID {
		sess.activeTicketID = ""
	}
}

func (f *FilevaultResumeTicket) expireTicketLocked(sess *sessionState, ticket *ticketState) {
	ticket.State = TicketExpired
	ticket.Reason = "ticket expired"
	ticket.invalidCause = ErrTicketExpired
	if sess != nil && sess.activeTicketID == ticket.ID {
		sess.activeTicketID = ""
	}
}

func (t *ticketState) invalidError() error {
	if t.invalidCause != nil {
		return t.invalidCause
	}
	return ErrTicketInvalid
}

func digestBitmap(chunkSize, totalChunks int, confirmed map[int]struct{}) string {
	indexes := confirmedChunks(confirmed)
	hash := sha256.New()
	fmt.Fprintf(hash, "%d:%d:", chunkSize, totalChunks)
	for _, chunk := range indexes {
		fmt.Fprintf(hash, "%d,", chunk)
	}
	return fmt.Sprintf("%x", hash.Sum(nil))
}

func confirmedChunks(confirmed map[int]struct{}) []int {
	chunks := make([]int, 0, len(confirmed))
	for chunk := range confirmed {
		chunks = append(chunks, chunk)
	}
	sort.Ints(chunks)
	return chunks
}

func addMillisCapped(base, delta int64) int64 {
	const maxInt64 = int64(1<<63 - 1)
	if delta > 0 && base > maxInt64-delta {
		return maxInt64
	}
	return base + delta
}
