package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidBooking       = errors.New("invalid booking window")
	ErrBookingNotFound      = errors.New("booking window not found")
	ErrBookingExists        = errors.New("booking window already exists")
	ErrInvalidUnits         = errors.New("invalid cancellation units")
	ErrCancellationNotFound = errors.New("cancellation not found")
	ErrReleasePending       = errors.New("capacity release is not finished")
	ErrPenaltyPending       = errors.New("penalty is not computed")
	ErrAlreadySettled       = errors.New("penalty already settled")
	ErrBillingUnavailable   = errors.New("billing channel unavailable")
	ErrBadSnapshot          = errors.New("malformed cancellation snapshot")
)

// Window tiers ordered from the widest window to the narrowest one.
const (
	TierFree     = "free"
	TierStandard = "standard"
	TierNarrow   = "narrow"
	TierLate     = "late"
)

// Cancellation states.
const (
	StatusAccepted     = "accepted"
	StatusReleased     = "released"
	StatusPendingRetry = "pending_retry"
	StatusSettled      = "settled"
)

// Window boundaries in seconds between acceptance and resource start.
const (
	FreeWindowLeadSeconds     int64 = 72 * 3600
	StandardWindowLeadSeconds int64 = 24 * 3600
	NarrowWindowLeadSeconds   int64 = 2 * 3600
)

// BookingWindow is one confirmed resource window with its snapshot price.
type BookingWindow struct {
	ID           string
	StartAt      int64
	PricePerUnit int64
	Units        int
	Remaining    int
	CurrentPrice int64
}

// Cancellation is one cancellation request against a confirmed window.
type Cancellation struct {
	ID         string
	BookingID  string
	Units      int
	AcceptedAt int64
	Tier       string
	Released   bool
	Penalty    int64
	Status     string
}

// CancelPenaltyWindow owns confirmed windows and cancellation settlements.
type CancelPenaltyWindow struct {
}

// NewWindowBook builds an empty window book.
func NewWindowBook() *CancelPenaltyWindow {
	return &CancelPenaltyWindow{}
}

// AddWindow records one confirmed window with its snapshot price and units.
func (w *CancelPenaltyWindow) AddWindow(id string, startAt int64, pricePerUnit int64, units int) error {
	return errNotImplemented
}

// Window returns a copy of one confirmed window.
func (w *CancelPenaltyWindow) Window(id string) (BookingWindow, error) {
	return BookingWindow{}, errNotImplemented
}

// UpdatePrice changes the current price without touching the snapshot price.
func (w *CancelPenaltyWindow) UpdatePrice(id string, pricePerUnit int64) error {
	return errNotImplemented
}

// ClassifyWindow returns the tier for an acceptance instant.
func (w *CancelPenaltyWindow) ClassifyWindow(bookingID string, acceptedAt int64) (string, error) {
	return "", errNotImplemented
}

// SubmitCancellation accepts a cancellation request and fixes its tier.
func (w *CancelPenaltyWindow) SubmitCancellation(bookingID string, units int, acceptedAt int64) (Cancellation, error) {
	return Cancellation{}, errNotImplemented
}

// ReleaseUnits releases capacity units back to the window remainder.
func (w *CancelPenaltyWindow) ReleaseUnits(cancelID string) (int, error) {
	return 0, errNotImplemented
}

// ComputePenalty computes the penalty from the released units and snapshot price.
func (w *CancelPenaltyWindow) ComputePenalty(cancelID string) (int64, error) {
	return 0, errNotImplemented
}

// SettlePenalty settles one computed penalty through the billing channel.
func (w *CancelPenaltyWindow) SettlePenalty(cancelID string) error {
	return errNotImplemented
}

// SetBillingAvailable toggles the billing channel maintenance switch.
func (w *CancelPenaltyWindow) SetBillingAvailable(available bool) {
}

// RetryPending settles every cancellation waiting for billing retry.
func (w *CancelPenaltyWindow) RetryPending() (int, error) {
	return 0, errNotImplemented
}

// History returns cancellations in acceptance order.
func (w *CancelPenaltyWindow) History() []Cancellation {
	return nil
}

// Snapshot exports the whole window book.
func (w *CancelPenaltyWindow) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the window book with an exported snapshot.
func (w *CancelPenaltyWindow) Restore(data []byte) error {
	return errNotImplemented
}
