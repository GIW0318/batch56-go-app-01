package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Disposition tiers derived from the current credit score.
const (
	TierTrusted    = "trusted"
	TierNormal     = "normal"
	TierRestricted = "restricted"
)

// Errors returned by ModerationCreditDailyCap.
var (
	ErrDayClosed = errors.New("day already settled")
)

// LedgerEntry is the immutable record of one credit event.
type LedgerEntry struct {
	EventKey string
	AuthorID string
	Delta    int
	Applied  int
	Pooled   int
	Day      time.Time
}

// ModerationCreditDailyCap tracks daily credit changes and the pending pool of
// one moderation service.
type ModerationCreditDailyCap struct {
	mu sync.Mutex
}

// NewModerationCreditDailyCap creates a credit book with the given starting
// credit and the two daily net-change caps.
func NewModerationCreditDailyCap(startCredit, dailyDeductCap, dailyAddCap int) *ModerationCreditDailyCap {
	return &ModerationCreditDailyCap{}
}

// PostEvent records one credit event and applies as much of it as the daily cap
// allows.
func (m *ModerationCreditDailyCap) PostEvent(authorID, eventKey string, delta int, at time.Time) (LedgerEntry, error) {
	return LedgerEntry{}, errNotImplemented
}

// SettleDay closes a natural day and returns the net change applied that day.
func (m *ModerationCreditDailyCap) SettleDay(authorID string, day time.Time) (int, error) {
	return 0, errNotImplemented
}

// ReleasePool releases pooled credit against the remaining daily quota.
func (m *ModerationCreditDailyCap) ReleasePool(authorID string, day time.Time) (int, error) {
	return 0, errNotImplemented
}

// CreditOf returns the current credit score of an author.
func (m *ModerationCreditDailyCap) CreditOf(authorID string) int {
	return 0
}

// PendingPool returns the credit still waiting in the pending pool.
func (m *ModerationCreditDailyCap) PendingPool(authorID string) int {
	return 0
}

// AdjustManual records a manual adjustment.
func (m *ModerationCreditDailyCap) AdjustManual(authorID string, delta int, at time.Time) error {
	return errNotImplemented
}

// Ledger returns the event entries of an author in submission order.
func (m *ModerationCreditDailyCap) Ledger(authorID string) []LedgerEntry {
	return nil
}

// TierOf returns the disposition tier implied by the current credit score.
func (m *ModerationCreditDailyCap) TierOf(authorID string) string {
	return ""
}

// Snapshot serializes credit, pending pool and ledger.
func (m *ModerationCreditDailyCap) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore loads a snapshot produced by Snapshot.
func (m *ModerationCreditDailyCap) Restore(data []byte) error {
	return errNotImplemented
}
