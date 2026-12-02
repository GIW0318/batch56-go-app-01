package task

import (
	"errors"
	"fmt"
	"sort"
	"sync/atomic"
)

var (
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
	bookingID    string
	initialSlot  string
	currentSlot  string
	snapshot     PriceSnapshot
	maxChanges   int
	status       string
	confirmedAt  int64
	cancelWindow int64
	windowStart  int64
	hold         *HoldToken
	revisions    []Revision
	slotLedger   SlotLedger
}

var holdSequence uint64

// NewChain validates the booking picture and starts a confirmed chain.
func NewChain(opts ChainOptions) (*RescheduleChain, error) {
	if opts.BookingID == "" ||
		opts.InitialSlot == "" ||
		opts.MaxChanges <= 0 ||
		opts.Snapshot.Version <= 0 ||
		opts.Ledger == nil {
		return nil, ErrInvalidChain
	}
	if _, ok := opts.Snapshot.SlotPrices[opts.InitialSlot]; !ok {
		return nil, ErrPriceUnavailable
	}

	return &RescheduleChain{
		bookingID:    opts.BookingID,
		initialSlot:  opts.InitialSlot,
		currentSlot:  opts.InitialSlot,
		snapshot:     clonePriceSnapshot(opts.Snapshot),
		maxChanges:   opts.MaxChanges,
		status:       StatusConfirmed,
		confirmedAt:  opts.ConfirmedAt,
		cancelWindow: opts.CancelWindow,
		windowStart:  opts.ConfirmedAt,
		slotLedger:   opts.Ledger,
	}, nil
}

// QuoteReschedule calculates the price difference for a target slot.
func (c *RescheduleChain) QuoteReschedule(toSlot string) (RescheduleQuote, error) {
	if c == nil {
		return RescheduleQuote{}, ErrInvalidChain
	}
	if c.status == StatusClosed {
		return RescheduleQuote{}, ErrChainClosed
	}
	if c.RemainingChanges() <= 0 {
		return RescheduleQuote{}, ErrChangeLimitReached
	}
	if toSlot == c.currentSlot {
		return RescheduleQuote{}, ErrSameSlot
	}

	delta, err := c.PriceDelta(toSlot)
	if err != nil {
		return RescheduleQuote{}, err
	}

	return RescheduleQuote{
		FromSlot:        c.currentSlot,
		ToSlot:          toSlot,
		Delta:           delta,
		SnapshotVersion: c.snapshot.Version,
		PolicyVersion:   c.snapshot.PolicyVersion,
		Allowed:         true,
	}, nil
}

// HoldNewSlot occupies the target slot before the swap is committed.
func (c *RescheduleChain) HoldNewSlot(toSlot string) (HoldToken, error) {
	if c == nil {
		return HoldToken{}, ErrInvalidChain
	}
	switch c.status {
	case StatusClosed:
		return HoldToken{}, ErrChainClosed
	case StatusSwapping, StatusPendingManual:
		return HoldToken{}, ErrSwapInProgress
	}
	if c.RemainingChanges() <= 0 {
		return HoldToken{}, ErrChangeLimitReached
	}
	if toSlot == c.currentSlot {
		return HoldToken{}, ErrSameSlot
	}
	if _, err := c.PriceDelta(toSlot); err != nil {
		return HoldToken{}, err
	}

	token := HoldToken{
		ID:     fmt.Sprintf("%s-hold-%d", c.bookingID, atomic.AddUint64(&holdSequence, 1)),
		SlotID: toSlot,
	}
	if err := c.ledger().Hold(toSlot); err != nil {
		return HoldToken{}, fmt.Errorf("%w: %v", ErrSlotUnavailable, err)
	}

	c.hold = &token
	c.status = StatusSwapping
	return token, nil
}

// CommitSwap releases the current slot and commits the held slot in one step.
func (c *RescheduleChain) CommitSwap(token HoldToken, at int64) (Revision, error) {
	if c == nil {
		return Revision{}, ErrInvalidChain
	}
	if c.status == StatusClosed {
		return Revision{}, ErrChainClosed
	}
	if c.status != StatusSwapping || !c.validHold(token) {
		return Revision{}, ErrUnknownHold
	}
	if c.RemainingChanges() <= 0 {
		return Revision{}, ErrChangeLimitReached
	}

	delta, err := c.PriceDelta(token.SlotID)
	if err != nil {
		return Revision{}, err
	}

	oldSlot := c.currentSlot
	if err := c.ledger().Release(oldSlot); err != nil {
		rollbackErr := c.ledger().Release(token.SlotID)
		if rollbackErr == nil {
			c.hold = nil
			c.status = StatusConfirmed
			return Revision{}, fmt.Errorf("%w: %v", ErrReleaseFailed, err)
		}

		c.status = StatusPendingManual
		return Revision{}, fmt.Errorf(
			"%w: old slot release failed (%v), new hold rollback failed (%v)",
			ErrReleaseFailed, err, rollbackErr,
		)
	}

	revision := Revision{
		Number:          len(c.revisions) + 1,
		FromSlot:        oldSlot,
		ToSlot:          token.SlotID,
		Delta:           delta,
		SnapshotVersion: c.snapshot.Version,
		PolicyVersion:   c.snapshot.PolicyVersion,
		Status:          RevisionCommitted,
	}
	c.revisions = append(c.revisions, revision)
	c.currentSlot = token.SlotID
	c.hold = nil
	c.status = StatusConfirmed
	c.windowStart = at

	return revision, nil
}

// RollbackSwap releases a pending target hold without touching the current slot.
func (c *RescheduleChain) RollbackSwap(token HoldToken) error {
	if c == nil {
		return ErrInvalidChain
	}
	if c.status != StatusSwapping || !c.validHold(token) {
		return ErrUnknownHold
	}
	if err := c.ledger().Release(token.SlotID); err != nil {
		return fmt.Errorf("%w: %v", ErrReleaseFailed, err)
	}

	c.hold = nil
	c.status = StatusConfirmed
	return nil
}

// PriceDelta returns the difference against the initially confirmed snapshot.
func (c *RescheduleChain) PriceDelta(toSlot string) (int64, error) {
	if c == nil {
		return 0, ErrInvalidChain
	}
	targetPrice, ok := c.snapshot.SlotPrices[toSlot]
	if !ok {
		return 0, ErrPriceUnavailable
	}
	initialPrice, ok := c.snapshot.SlotPrices[c.initialSlot]
	if !ok {
		return 0, ErrPriceUnavailable
	}
	return targetPrice - initialPrice, nil
}

// RemainingChanges reports how many reschedules are still allowed.
func (c *RescheduleChain) RemainingChanges() int {
	if c == nil {
		return 0
	}
	remaining := c.maxChanges - len(c.revisions)
	if remaining < 0 {
		return 0
	}
	return remaining
}

// History returns the committed revisions in order.
func (c *RescheduleChain) History() []Revision {
	if c == nil || len(c.revisions) == 0 {
		return nil
	}
	history := append([]Revision(nil), c.revisions...)
	sort.Slice(history, func(i, j int) bool {
		return history[i].Number < history[j].Number
	})
	return history
}

// CurrentSlot reports the slot the booking currently occupies.
func (c *RescheduleChain) CurrentSlot() string {
	if c == nil {
		return ""
	}
	return c.currentSlot
}

// Status reports the chain status.
func (c *RescheduleChain) Status() string {
	if c == nil {
		return ""
	}
	return c.status
}

// CancelWindowEnd reports when the cancellation window of the current slot ends.
func (c *RescheduleChain) CancelWindowEnd() int64 {
	if c == nil {
		return 0
	}
	return c.windowStart + c.cancelWindow
}

// Cancel closes the chain so that only a new booking is possible.
func (c *RescheduleChain) Cancel() error {
	if c == nil {
		return ErrInvalidChain
	}
	if c.status == StatusClosed {
		return ErrChainClosed
	}
	if c.hold != nil {
		if err := c.ledger().Release(c.hold.SlotID); err != nil {
			return fmt.Errorf("%w: %v", ErrReleaseFailed, err)
		}
		c.hold = nil
	}
	c.status = StatusClosed
	return nil
}

// Snapshot exports the recoverable state of the chain.
func (c *RescheduleChain) Snapshot() RescheduleSnapshot {
	if c == nil {
		return RescheduleSnapshot{}
	}
	snapshot := RescheduleSnapshot{
		BookingID:    c.bookingID,
		InitialSlot:  c.initialSlot,
		CurrentSlot:  c.currentSlot,
		Snapshot:     clonePriceSnapshot(c.snapshot),
		MaxChanges:   c.maxChanges,
		Status:       c.status,
		ConfirmedAt:  c.confirmedAt,
		CancelWindow: c.cancelWindow,
		WindowStart:  c.windowStart,
		Revisions:    append([]Revision(nil), c.revisions...),
	}
	if c.hold != nil {
		snapshot.Holds = []HoldToken{*c.hold}
	}
	return snapshot
}

// Restore replaces the chain state with a validated snapshot.
func (c *RescheduleChain) Restore(snap RescheduleSnapshot) error {
	if c == nil {
		return ErrInvalidChain
	}

	restored, err := validateSnapshot(snap)
	if err != nil {
		return err
	}

	c.bookingID = restored.bookingID
	c.initialSlot = restored.initialSlot
	c.currentSlot = restored.currentSlot
	c.snapshot = restored.snapshot
	c.maxChanges = restored.maxChanges
	c.status = restored.status
	c.confirmedAt = restored.confirmedAt
	c.cancelWindow = restored.cancelWindow
	c.windowStart = restored.windowStart
	c.hold = restored.hold
	c.revisions = restored.revisions
	return nil
}

func clonePriceSnapshot(snapshot PriceSnapshot) PriceSnapshot {
	clone := PriceSnapshot{
		Version:       snapshot.Version,
		PolicyVersion: snapshot.PolicyVersion,
	}
	if snapshot.SlotPrices != nil {
		clone.SlotPrices = make(map[string]int64, len(snapshot.SlotPrices))
		for slot, price := range snapshot.SlotPrices {
			clone.SlotPrices[slot] = price
		}
	}
	return clone
}

func (c *RescheduleChain) ledger() SlotLedger {
	return c.slotLedger
}

func (c *RescheduleChain) validHold(token HoldToken) bool {
	return c.hold != nil && token.ID != "" && c.hold.ID == token.ID && c.hold.SlotID == token.SlotID
}

func validateSnapshot(snap RescheduleSnapshot) (*RescheduleChain, error) {
	if snap.BookingID == "" ||
		snap.InitialSlot == "" ||
		snap.CurrentSlot == "" ||
		snap.MaxChanges <= 0 ||
		snap.Snapshot.Version <= 0 ||
		!validStatus(snap.Status) {
		return nil, ErrBadSnapshot
	}

	initialPrice, ok := snap.Snapshot.SlotPrices[snap.InitialSlot]
	if !ok {
		return nil, ErrBadSnapshot
	}
	if _, ok := snap.Snapshot.SlotPrices[snap.CurrentSlot]; !ok {
		return nil, ErrBadSnapshot
	}

	revisions := append([]Revision(nil), snap.Revisions...)
	sort.Slice(revisions, func(i, j int) bool {
		return revisions[i].Number < revisions[j].Number
	})
	if len(revisions) > snap.MaxChanges {
		return nil, ErrBadSnapshot
	}

	previousSlot := snap.InitialSlot
	for index, revision := range revisions {
		if revision.Number != index+1 ||
			revision.FromSlot == "" ||
			revision.ToSlot == "" ||
			revision.FromSlot != previousSlot ||
			revision.Status != RevisionCommitted ||
			revision.SnapshotVersion != snap.Snapshot.Version ||
			revision.PolicyVersion != snap.Snapshot.PolicyVersion {
			return nil, ErrBadSnapshot
		}
		targetPrice, ok := snap.Snapshot.SlotPrices[revision.ToSlot]
		if !ok || revision.Delta != targetPrice-initialPrice {
			return nil, ErrBadSnapshot
		}
		previousSlot = revision.ToSlot
	}
	if previousSlot != snap.CurrentSlot {
		return nil, ErrBadSnapshot
	}

	holds := append([]HoldToken(nil), snap.Holds...)
	if len(holds) > 1 {
		return nil, ErrBadSnapshot
	}
	for _, hold := range holds {
		if hold.ID == "" || hold.SlotID == "" || hold.SlotID == snap.CurrentSlot {
			return nil, ErrBadSnapshot
		}
		if _, ok := snap.Snapshot.SlotPrices[hold.SlotID]; !ok {
			return nil, ErrBadSnapshot
		}
	}
	if (snap.Status == StatusSwapping || snap.Status == StatusPendingManual) && len(holds) != 1 {
		return nil, ErrBadSnapshot
	}
	if (snap.Status == StatusConfirmed || snap.Status == StatusClosed) && len(holds) != 0 {
		return nil, ErrBadSnapshot
	}

	var hold *HoldToken
	if len(holds) == 1 {
		token := holds[0]
		hold = &token
	}

	return &RescheduleChain{
		bookingID:    snap.BookingID,
		initialSlot:  snap.InitialSlot,
		currentSlot:  snap.CurrentSlot,
		snapshot:     clonePriceSnapshot(snap.Snapshot),
		maxChanges:   snap.MaxChanges,
		status:       snap.Status,
		confirmedAt:  snap.ConfirmedAt,
		cancelWindow: snap.CancelWindow,
		windowStart:  snap.WindowStart,
		hold:         hold,
		revisions:    revisions,
	}, nil
}

func validStatus(status string) bool {
	switch status {
	case StatusConfirmed, StatusSwapping, StatusPendingManual, StatusClosed:
		return true
	default:
		return false
	}
}
