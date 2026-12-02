package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
)

var (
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
	mu sync.Mutex

	nextSeq     int64
	nextOfferID int64

	entries  map[int64]*WaitlistEntry
	queues   map[int][]int64
	batches  map[string]*batchRuntime
	offers   map[int64]*Offer
	active   map[string]int64
	quotas   map[int]int
	pending  map[int]int
	rotation int
	limit    int
	window   int64
}

type batchRuntime struct {
	info     ReleaseBatch
	lastTier int
	streak   int
}

// NewWaitlist builds an empty waitlist.
func NewWaitlist() *WaitlistPriority {
	w := &WaitlistPriority{}
	w.initLocked()
	return w
}

// Join appends one candidate to the queue of its tier.
func (w *WaitlistPriority) Join(candidate string, tier int, expiresAt int64) (WaitlistEntry, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()

	if strings.TrimSpace(candidate) == "" {
		return WaitlistEntry{}, ErrInvalidCandidate
	}
	if tier < 1 {
		return WaitlistEntry{}, ErrInvalidTier
	}
	if expiresAt <= 0 {
		return WaitlistEntry{}, ErrInvalidExpiry
	}
	if _, exists := w.active[candidate]; exists {
		return WaitlistEntry{}, ErrDuplicateCandidate
	}
	if len(w.active) >= w.limit {
		return WaitlistEntry{}, ErrQueueFull
	}

	w.nextSeq++
	entry := &WaitlistEntry{
		Seq:       w.nextSeq,
		Candidate: candidate,
		Tier:      tier,
		ExpiresAt: expiresAt,
		State:     EntryStateQueued,
	}
	w.entries[entry.Seq] = entry
	w.queues[tier] = append(w.queues[tier], entry.Seq)
	w.active[candidate] = entry.Seq
	return *entry, nil
}

// SetTierQuota sets the outstanding-offer quota of one tier.
func (w *WaitlistPriority) SetTierQuota(tier, quota int) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()

	if tier < 1 {
		return ErrInvalidTier
	}
	if quota < UnlimitedQuota {
		return ErrInvalidQuota
	}
	w.quotas[tier] = quota
	return nil
}

// TierQuota returns the configured quota of one tier.
func (w *WaitlistPriority) TierQuota(tier int) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()

	if quota, ok := w.quotas[tier]; ok {
		return quota
	}
	return UnlimitedQuota
}

// SetRotationThreshold sets how many consecutive offers trigger one yield.
func (w *WaitlistPriority) SetRotationThreshold(threshold int) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()

	if threshold <= 0 {
		return ErrInvalidRotation
	}
	w.rotation = threshold
	return nil
}

// RotationThreshold returns the configured yield threshold.
func (w *WaitlistPriority) RotationThreshold() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()
	return w.rotation
}

// SetQueueLimit caps how many entries the whole waitlist may hold.
func (w *WaitlistPriority) SetQueueLimit(limit int) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()

	if limit <= 0 {
		return ErrInvalidQueueLimit
	}
	w.limit = limit
	return nil
}

// SetResponseWindow sets how long one offer stays acceptable.
func (w *WaitlistPriority) SetResponseWindow(window int64) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()

	if window <= 0 {
		return ErrInvalidResponse
	}
	w.window = window
	return nil
}

// ReleaseSeat opens or extends one release batch.
func (w *WaitlistPriority) ReleaseSeat(batchID string, seats int) (ReleaseBatch, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()

	if strings.TrimSpace(batchID) == "" {
		return ReleaseBatch{}, ErrInvalidBatch
	}
	if seats <= 0 || seats > MaxBatchSeats {
		return ReleaseBatch{}, ErrInvalidSeats
	}

	batch, exists := w.batches[batchID]
	if exists {
		if batch.info.State == BatchStateClosed {
			return ReleaseBatch{}, ErrBatchClosed
		}
		if batch.info.Seats > MaxBatchSeats-seats {
			return ReleaseBatch{}, ErrInvalidSeats
		}
		batch.info.Seats += seats
		batch.info.Remaining += seats
		return batch.info, nil
	}

	batch = &batchRuntime{
		info: ReleaseBatch{
			BatchID:   batchID,
			Seats:     seats,
			Remaining: seats,
			State:     BatchStatePending,
		},
	}
	w.batches[batchID] = batch
	return batch.info, nil
}

// OfferNext offers the next released seat to one eligible candidate.
func (w *WaitlistPriority) OfferNext(batchID string, now int64) (Offer, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()

	batch, ok := w.batches[batchID]
	if !ok {
		return Offer{}, ErrBatchNotFound
	}
	if batch.info.State == BatchStateClosed {
		return Offer{}, ErrBatchClosed
	}
	if batch.info.Remaining <= 0 {
		return Offer{}, ErrBatchExhausted
	}

	w.expireQueuedLocked(now)
	tier := w.nextTierLocked(batch)
	if tier == 0 {
		return Offer{}, ErrNoEligibleEntry
	}

	seq := w.queues[tier][0]
	entry := w.entries[seq]
	entry.State = EntryStateOffered
	w.queues[tier] = w.queues[tier][1:]

	w.nextOfferID++
	offer := &Offer{
		OfferID:   w.nextOfferID,
		BatchID:   batchID,
		Candidate: entry.Candidate,
		Tier:      entry.Tier,
		Seq:       entry.Seq,
		ExpiresAt: now + w.window,
		State:     OfferStatePending,
	}
	w.offers[offer.OfferID] = offer
	w.pending[tier]++
	batch.info.Remaining--
	batch.lastTier = tier
	batch.streak++
	return *offer, nil
}

// AcceptOffer converts one pending offer into a confirmed place.
func (w *WaitlistPriority) AcceptOffer(offerID int64, now int64) (Offer, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()

	offer, ok := w.offers[offerID]
	if !ok {
		return Offer{}, ErrOfferNotFound
	}
	if offer.State != OfferStatePending {
		return Offer{}, ErrOfferNotPending
	}

	if now >= offer.ExpiresAt {
		offer.State = OfferStateExpired
		w.finishEntryLocked(offer.Seq, EntryStateExpired)
		w.decrementPendingLocked(offer.Tier)
		w.returnSeatLocked(offer.BatchID)
		return *offer, ErrOfferExpired
	}

	offer.State = OfferStateAccepted
	w.finishEntryLocked(offer.Seq, EntryStateConverted)
	w.decrementPendingLocked(offer.Tier)
	return *offer, nil
}

// DeclineOffer gives one pending offer back to its release batch.
func (w *WaitlistPriority) DeclineOffer(offerID int64) (Offer, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()

	offer, ok := w.offers[offerID]
	if !ok {
		return Offer{}, ErrOfferNotFound
	}
	if offer.State != OfferStatePending {
		return Offer{}, ErrOfferNotPending
	}

	offer.State = OfferStateDeclined
	w.finishEntryLocked(offer.Seq, EntryStateDeclined)
	w.decrementPendingLocked(offer.Tier)
	w.returnSeatLocked(offer.BatchID)
	return *offer, nil
}

// ExpireEntries removes queued entries whose absolute expiry has passed.
func (w *WaitlistPriority) ExpireEntries(now int64) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()
	return w.expireQueuedLocked(now)
}

// CloseBatch closes one release batch.
func (w *WaitlistPriority) CloseBatch(batchID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()

	batch, ok := w.batches[batchID]
	if !ok {
		return ErrBatchNotFound
	}
	batch.info.State = BatchStateClosed
	batch.lastTier = 0
	batch.streak = 0
	return nil
}

// RotationCount returns the consecutive offer count of one tier in one batch.
func (w *WaitlistPriority) RotationCount(batchID string, tier int) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()

	batch, ok := w.batches[batchID]
	if !ok || batch.lastTier != tier {
		return 0
	}
	return batch.streak
}

// TierRotation returns the tier due to receive the next offer in one batch.
func (w *WaitlistPriority) TierRotation(batchID string) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()

	batch, ok := w.batches[batchID]
	if !ok {
		return 0, ErrBatchNotFound
	}
	if batch.info.State == BatchStateClosed {
		return 0, ErrBatchClosed
	}
	tier := w.nextTierLocked(batch)
	if tier == 0 {
		return 0, ErrNoEligibleEntry
	}
	return tier, nil
}

// Entry returns one entry by sequence number.
func (w *WaitlistPriority) Entry(seq int64) (WaitlistEntry, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()

	entry, ok := w.entries[seq]
	if !ok {
		return WaitlistEntry{}, false
	}
	return *entry, true
}

// Queue lists queued entries of one tier in sequence order.
func (w *WaitlistPriority) Queue(tier int) []WaitlistEntry {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()

	seqs := w.queues[tier]
	result := make([]WaitlistEntry, 0, len(seqs))
	for _, seq := range seqs {
		entry, ok := w.entries[seq]
		if ok && entry.State == EntryStateQueued {
			result = append(result, *entry)
		}
	}
	return result
}

// Batch returns one release batch by identifier.
func (w *WaitlistPriority) Batch(batchID string) (ReleaseBatch, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()

	batch, ok := w.batches[batchID]
	if !ok {
		return ReleaseBatch{}, false
	}
	return batch.info, true
}

func (w *WaitlistPriority) initLocked() {
	if w.entries == nil {
		w.entries = make(map[int64]*WaitlistEntry)
	}
	if w.queues == nil {
		w.queues = make(map[int][]int64)
	}
	if w.batches == nil {
		w.batches = make(map[string]*batchRuntime)
	}
	if w.offers == nil {
		w.offers = make(map[int64]*Offer)
	}
	if w.active == nil {
		w.active = make(map[string]int64)
	}
	if w.quotas == nil {
		w.quotas = make(map[int]int)
	}
	if w.pending == nil {
		w.pending = make(map[int]int)
	}
	if w.rotation <= 0 {
		w.rotation = DefaultRotationThreshold
	}
	if w.limit <= 0 {
		w.limit = DefaultQueueLimit
	}
	if w.window <= 0 {
		w.window = DefaultResponseWindow
	}
}

func (w *WaitlistPriority) expireQueuedLocked(now int64) int {
	expired := 0
	for tier, seqs := range w.queues {
		kept := seqs[:0]
		for _, seq := range seqs {
			entry, ok := w.entries[seq]
			if !ok || entry.State != EntryStateQueued {
				continue
			}
			if now >= entry.ExpiresAt {
				entry.State = EntryStateExpired
				delete(w.active, entry.Candidate)
				expired++
				continue
			}
			kept = append(kept, seq)
		}
		w.queues[tier] = kept
	}
	return expired
}

func (w *WaitlistPriority) nextTierLocked(batch *batchRuntime) int {
	if batch.lastTier > 0 && batch.streak >= w.rotation {
		for tier := batch.lastTier - 1; tier >= 1; tier-- {
			if w.tierAvailableLocked(tier) {
				return tier
			}
		}
	}

	for _, tier := range w.sortedTiersLocked() {
		if w.tierAvailableLocked(tier) {
			return tier
		}
	}
	return 0
}

func (w *WaitlistPriority) tierAvailableLocked(tier int) bool {
	if quota, ok := w.quotas[tier]; ok && quota != UnlimitedQuota && w.pending[tier] >= quota {
		return false
	}
	for _, seq := range w.queues[tier] {
		entry, ok := w.entries[seq]
		if ok && entry.State == EntryStateQueued {
			return true
		}
	}
	return false
}

func (w *WaitlistPriority) sortedTiersLocked() []int {
	tiers := make([]int, 0, len(w.queues))
	for tier := range w.queues {
		if tier >= 1 {
			tiers = append(tiers, tier)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(tiers)))
	return tiers
}

func (w *WaitlistPriority) finishEntryLocked(seq int64, state string) {
	entry, ok := w.entries[seq]
	if !ok {
		return
	}
	entry.State = state
	delete(w.active, entry.Candidate)
}

func (w *WaitlistPriority) decrementPendingLocked(tier int) {
	if w.pending[tier] > 0 {
		w.pending[tier]--
	}
}

func (w *WaitlistPriority) returnSeatLocked(batchID string) {
	batch, ok := w.batches[batchID]
	if !ok {
		return
	}
	if batch.info.Remaining < batch.info.Seats {
		batch.info.Remaining++
	}
}
