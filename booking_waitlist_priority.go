package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidCandidate   = errors.New("invalid candidate")
	ErrInvalidTier        = errors.New("invalid tier")
	ErrInvalidExpiry      = errors.New("invalid expiry")
	ErrInvalidQuota       = errors.New("invalid tier quota")
	ErrInvalidRotation    = errors.New("invalid rotation threshold")
	ErrInvalidQueueLimit  = errors.New("invalid queue limit")
	ErrInvalidSeats       = errors.New("invalid seat count")
	ErrInvalidBatch       = errors.New("invalid release batch")
	ErrInvalidResponse    = errors.New("invalid response window")
	ErrDuplicateCandidate = errors.New("candidate already holds a waitlist place")
	ErrQueueFull          = errors.New("waitlist queue is full")
	ErrBatchNotFound      = errors.New("release batch not found")
	ErrBatchClosed        = errors.New("release batch is closed")
	ErrBatchExhausted     = errors.New("release batch has no remaining seat")
	ErrNoEligibleEntry    = errors.New("no eligible waitlist entry")
	ErrOfferNotFound      = errors.New("offer not found")
	ErrOfferNotPending    = errors.New("offer is not pending")
	ErrOfferExpired       = errors.New("offer response deadline passed")
)

// Entry states.
const (
	EntryStateQueued    = "queued"
	EntryStateOffered   = "offered"
	EntryStateConverted = "converted"
	EntryStateDeclined  = "declined"
	EntryStateExpired   = "expired"
)

// Release batch states.
const (
	BatchStatePending = "pending"
	BatchStateClosed  = "closed"
)

// Offer states.
const (
	OfferStatePending  = "pending"
	OfferStateAccepted = "accepted"
	OfferStateDeclined = "declined"
	OfferStateExpired  = "expired"
)

// Limits and defaults.
const (
	UnlimitedQuota           = -1
	MaxBatchSeats            = 500
	DefaultQueueLimit        = 10000
	DefaultRotationThreshold = 2
	DefaultResponseWindow    = 30
)

// WaitlistEntry is one candidate waiting for a released seat.
type WaitlistEntry struct {
	Seq       int64
	Candidate string
	Tier      int
	ExpiresAt int64
	State     string
}

// ReleaseBatch is one batch of seats released for assignment.
type ReleaseBatch struct {
	BatchID   string
	Seats     int
	Remaining int
	State     string
}

// Offer is one seat offered to a waitlisted candidate.
type Offer struct {
	OfferID   int64
	BatchID   string
	Candidate string
	Tier      int
	Seq       int64
	ExpiresAt int64
	State     string
}

// WaitlistPriority owns tiered waitlists and seat release batches.
type WaitlistPriority struct {
}

// NewWaitlist builds an empty waitlist.
func NewWaitlist() *WaitlistPriority {
	return &WaitlistPriority{}
}

// Join appends one candidate to the queue of its tier.
func (w *WaitlistPriority) Join(candidate string, tier int, expiresAt int64) (WaitlistEntry, error) {
	return WaitlistEntry{}, errNotImplemented
}

// SetTierQuota sets the outstanding-offer quota of one tier.
func (w *WaitlistPriority) SetTierQuota(tier, quota int) error {
	return errNotImplemented
}

// TierQuota returns the configured quota of one tier.
func (w *WaitlistPriority) TierQuota(tier int) int {
	return 0
}

// SetRotationThreshold sets how many consecutive offers trigger one yield.
func (w *WaitlistPriority) SetRotationThreshold(threshold int) error {
	return errNotImplemented
}

// RotationThreshold returns the configured yield threshold.
func (w *WaitlistPriority) RotationThreshold() int {
	return 0
}

// SetQueueLimit caps how many entries the whole waitlist may hold.
func (w *WaitlistPriority) SetQueueLimit(limit int) error {
	return errNotImplemented
}

// SetResponseWindow sets how long one offer stays acceptable.
func (w *WaitlistPriority) SetResponseWindow(window int64) error {
	return errNotImplemented
}

// ReleaseSeat opens or extends one release batch.
func (w *WaitlistPriority) ReleaseSeat(batchID string, seats int) (ReleaseBatch, error) {
	return ReleaseBatch{}, errNotImplemented
}

// OfferNext offers the next released seat to one eligible candidate.
func (w *WaitlistPriority) OfferNext(batchID string, now int64) (Offer, error) {
	return Offer{}, errNotImplemented
}

// AcceptOffer converts one pending offer into a confirmed place.
func (w *WaitlistPriority) AcceptOffer(offerID int64, now int64) (Offer, error) {
	return Offer{}, errNotImplemented
}

// DeclineOffer gives one pending offer back to its release batch.
func (w *WaitlistPriority) DeclineOffer(offerID int64) (Offer, error) {
	return Offer{}, errNotImplemented
}

// ExpireEntries removes queued entries whose absolute expiry has passed.
func (w *WaitlistPriority) ExpireEntries(now int64) int {
	return 0
}

// CloseBatch closes one release batch.
func (w *WaitlistPriority) CloseBatch(batchID string) error {
	return errNotImplemented
}

// RotationCount returns the consecutive offer count of one tier in one batch.
func (w *WaitlistPriority) RotationCount(batchID string, tier int) int {
	return 0
}

// TierRotation returns the tier due to receive the next offer in one batch.
func (w *WaitlistPriority) TierRotation(batchID string) (int, error) {
	return 0, errNotImplemented
}

// Entry returns one entry by sequence number.
func (w *WaitlistPriority) Entry(seq int64) (WaitlistEntry, bool) {
	return WaitlistEntry{}, false
}

// Queue lists queued entries of one tier in sequence order.
func (w *WaitlistPriority) Queue(tier int) []WaitlistEntry {
	return nil
}

// Batch returns one release batch by identifier.
func (w *WaitlistPriority) Batch(batchID string) (ReleaseBatch, bool) {
	return ReleaseBatch{}, false
}
