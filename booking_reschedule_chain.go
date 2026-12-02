package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidChain       = errors.New("invalid reschedule chain")
	ErrPriceUnavailable   = errors.New("slot price unavailable in confirmed snapshot")
	ErrSameSlot           = errors.New("target slot equals current slot")
	ErrSwapInProgress     = errors.New("another swap is already in progress")
	ErrNoSwapInProgress   = errors.New("no swap is in progress")
	ErrUnknownHold        = errors.New("unknown hold token")
	ErrSlotUnavailable    = errors.New("slot unavailable")
	ErrReleaseFailed      = errors.New("old slot release failed")
	ErrChangeLimitReached = errors.New("reschedule change limit reached")
	ErrChainClosed        = errors.New("reschedule chain closed")
	ErrBadSnapshot        = errors.New("malformed reschedule snapshot")
)

// Chain status values.
const (
	StatusConfirmed     = "confirmed"
	StatusSwapping      = "swapping"
	StatusPendingManual = "pending_manual"
	StatusClosed        = "closed"
)

// Revision status values.
const (
	RevisionCommitted  = "committed"
	RevisionRolledBack = "rolled_back"
)

// PriceSnapshot is the confirmed price picture frozen when the booking was made.
type PriceSnapshot struct {
	Version       int
	PolicyVersion string
	SlotPrices    map[string]int64
}

// SlotLedger is the calendar port the chain uses to hold and release slots.
type SlotLedger interface {
	Hold(slotID string) error
	Release(slotID string) error
}

// ChainOptions carries everything needed to start one reschedule chain.
type ChainOptions struct {
	BookingID    string
	InitialSlot  string
	Snapshot     PriceSnapshot
	MaxChanges   int
	ConfirmedAt  int64
	CancelWindow int64
	Ledger       SlotLedger
}

// HoldToken identifies one pending hold on a new slot.
type HoldToken struct {
	ID     string
	SlotID string
}

// RescheduleQuote is the trial calculation for one target slot.
type RescheduleQuote struct {
	FromSlot        string
	ToSlot          string
	Delta           int64
	SnapshotVersion int
	PolicyVersion   string
	Allowed         bool
	Reason          string
}

// Revision is one committed entry of the reschedule chain.
type Revision struct {
	Number          int
	FromSlot        string
	ToSlot          string
	Delta           int64
	SnapshotVersion int
	PolicyVersion   string
	Status          string
}

// RescheduleSnapshot is the recoverable picture of one chain.
type RescheduleSnapshot struct {
	BookingID    string
	InitialSlot  string
	CurrentSlot  string
	Snapshot     PriceSnapshot
	MaxChanges   int
	Status       string
	ConfirmedAt  int64
	CancelWindow int64
	WindowStart  int64
	Holds        []HoldToken
	Revisions    []Revision
}

// RescheduleChain keeps the revision history of one booking.
type RescheduleChain struct {
}

// NewChain validates the booking picture and starts a confirmed chain.
func NewChain(opts ChainOptions) (*RescheduleChain, error) {
	return &RescheduleChain{}, errNotImplemented
}

// QuoteReschedule calculates the price difference for a target slot.
func (c *RescheduleChain) QuoteReschedule(toSlot string) (RescheduleQuote, error) {
	return RescheduleQuote{}, errNotImplemented
}

// HoldNewSlot occupies the target slot before the swap is committed.
func (c *RescheduleChain) HoldNewSlot(toSlot string) (HoldToken, error) {
	return HoldToken{}, errNotImplemented
}

// CommitSwap releases the current slot and commits the held slot in one step.
func (c *RescheduleChain) CommitSwap(token HoldToken, at int64) (Revision, error) {
	return Revision{}, errNotImplemented
}

// RollbackSwap releases a pending target hold without touching the current slot.
func (c *RescheduleChain) RollbackSwap(token HoldToken) error {
	return errNotImplemented
}

// PriceDelta returns the difference against the initially confirmed snapshot.
func (c *RescheduleChain) PriceDelta(toSlot string) (int64, error) {
	return 0, errNotImplemented
}

// RemainingChanges reports how many reschedules are still allowed.
func (c *RescheduleChain) RemainingChanges() int {
	return 0
}

// History returns the committed revisions in order.
func (c *RescheduleChain) History() []Revision {
	return nil
}

// CurrentSlot reports the slot the booking currently occupies.
func (c *RescheduleChain) CurrentSlot() string {
	return ""
}

// Status reports the chain status.
func (c *RescheduleChain) Status() string {
	return ""
}

// CancelWindowEnd reports when the cancellation window of the current slot ends.
func (c *RescheduleChain) CancelWindowEnd() int64 {
	return 0
}

// Cancel closes the chain so that only a new booking is possible.
func (c *RescheduleChain) Cancel() error {
	return errNotImplemented
}

// Snapshot exports the recoverable state of the chain.
func (c *RescheduleChain) Snapshot() RescheduleSnapshot {
	return RescheduleSnapshot{}
}

// Restore replaces the chain state with a validated snapshot.
func (c *RescheduleChain) Restore(snap RescheduleSnapshot) error {
	return errNotImplemented
}
