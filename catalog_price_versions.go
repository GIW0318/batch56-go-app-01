package task

import (
	"errors"
	"sort"
	"sync"
	"time"
)

var (
	ErrInvalidSKU          = errors.New("invalid sku id")
	ErrInvalidPrice        = errors.New("price must not be negative")
	ErrInvalidWindow       = errors.New("invalid price window")
	ErrVersionOrder        = errors.New("price version must increase")
	ErrVersionExists       = errors.New("price version already scheduled")
	ErrVersionNotFound     = errors.New("price version not found")
	ErrWindowOverlap       = errors.New("price window overlaps an existing version")
	ErrVersionEffective    = errors.New("price version is already effective")
	ErrVersionNotScheduled = errors.New("price version is not scheduled")
	ErrNoEffectivePrice    = errors.New("no price version covers the instant")
	ErrInvalidOrder        = errors.New("invalid order id")
	ErrOrderExists         = errors.New("order snapshot already exists")
)

const (
	PriceScheduled = "scheduled"
	PriceEffective = "effective"
	PriceExpired   = "expired"
	PriceCancelled = "cancelled"
)

// PriceVersion is one scheduled price window of one SKU.
type PriceVersion struct {
	SKUID     string
	Version   int
	Price     int64
	From      time.Time
	To        time.Time
	State     string
	CreatedAt time.Time
}

// PriceWindow is one proposed effective interval for validation.
type PriceWindow struct {
	SKUID   string
	Version int
	From    time.Time
	To      time.Time
}

// OrderPriceSnapshot is the immutable price taken for one order.
type OrderPriceSnapshot struct {
	OrderID string
	SKUID   string
	Version int
	Price   int64
	TakenAt time.Time
}

// VersionDiff reports the differences between two price versions.
type VersionDiff struct {
	SKUID        string
	VersionA     int
	VersionB     int
	PriceA       int64
	PriceB       int64
	PriceChanged bool
	FromChanged  bool
	ToChanged    bool
}

// PriceEffectiveQueue owns SKU price versions and order price snapshots.
type PriceEffectiveQueue struct {
	mu       sync.Mutex
	versions map[string][]PriceVersion
	orders   map[string]OrderPriceSnapshot
}

// NewPriceEffectiveQueue builds an empty price version queue.
func NewPriceEffectiveQueue() *PriceEffectiveQueue {
	return &PriceEffectiveQueue{
		versions: make(map[string][]PriceVersion),
		orders:   make(map[string]OrderPriceSnapshot),
	}
}

// isValidWindow reports whether [from, to) is a well-formed window starting
// no earlier than now. A zero to means an open-ended window.
func isValidWindow(from, to, now time.Time) bool {
	if from.Before(now) {
		return false
	}
	if !to.IsZero() && !from.Before(to) {
		return false
	}
	return true
}

// windowsOverlap reports whether two half-open windows intersect.
// Adjacent windows (one ends exactly where the other starts) do not overlap.
func windowsOverlap(fromA, toA, fromB, toB time.Time) bool {
	if !toA.IsZero() && !fromB.Before(toA) {
		return false
	}
	if !toB.IsZero() && !fromA.Before(toB) {
		return false
	}
	return true
}

// windowContains reports whether the half-open window [from, to) covers at.
func windowContains(from, to, at time.Time) bool {
	if at.Before(from) {
		return false
	}
	if !to.IsZero() && !at.Before(to) {
		return false
	}
	return true
}

// findVersionLocked returns the version entry and its index for a SKU.
func (q *PriceEffectiveQueue) findVersionLocked(skuID string, version int) (PriceVersion, int) {
	for idx, entry := range q.versions[skuID] {
		if entry.Version == version {
			return entry, idx
		}
	}
	return PriceVersion{}, -1
}

// SchedulePrice schedules one future price version for a SKU.
func (q *PriceEffectiveQueue) SchedulePrice(skuID string, version int, price int64, from, to, now time.Time) (PriceVersion, error) {
	if skuID == "" {
		return PriceVersion{}, ErrInvalidSKU
	}
	if price < 0 {
		return PriceVersion{}, ErrInvalidPrice
	}

	q.mu.Lock()
	defer q.mu.Unlock()

	entries := q.versions[skuID]
	if _, idx := q.findVersionLocked(skuID, version); idx >= 0 {
		return PriceVersion{}, ErrVersionExists
	}
	maxVersion := 0
	for _, entry := range entries {
		if entry.Version > maxVersion {
			maxVersion = entry.Version
		}
	}
	if version <= 0 || version <= maxVersion {
		return PriceVersion{}, ErrVersionOrder
	}
	if !isValidWindow(from, to, now) {
		return PriceVersion{}, ErrInvalidWindow
	}
	for _, entry := range entries {
		if entry.State == PriceCancelled {
			continue
		}
		if windowsOverlap(from, to, entry.From, entry.To) {
			return PriceVersion{}, ErrWindowOverlap
		}
	}

	scheduled := PriceVersion{
		SKUID:     skuID,
		Version:   version,
		Price:     price,
		From:      from,
		To:        to,
		State:     PriceScheduled,
		CreatedAt: now,
	}
	q.versions[skuID] = append(entries, scheduled)
	return scheduled, nil
}

// ValidateWindow checks a proposed window against existing versions.
func (q *PriceEffectiveQueue) ValidateWindow(skuID string, from, to time.Time) error {
	if !isValidWindow(from, to, from) {
		return ErrInvalidWindow
	}

	q.mu.Lock()
	defer q.mu.Unlock()

	for _, entry := range q.versions[skuID] {
		if entry.State == PriceCancelled {
			continue
		}
		if windowsOverlap(from, to, entry.From, entry.To) {
			return ErrWindowOverlap
		}
	}
	return nil
}

// PublishDue publishes the versions whose effective instant has arrived.
func (q *PriceEffectiveQueue) PublishDue(skuID string, now time.Time) ([]PriceVersion, error) {
	q.mu.Lock()
	defer q.mu.Unlock()

	entries := q.versions[skuID]
	due := make([]int, 0)
	for idx, entry := range entries {
		if entry.State == PriceScheduled && !now.Before(entry.From) {
			due = append(due, idx)
		}
	}
	sort.Ints(due)

	published := make([]PriceVersion, 0, len(due))
	for _, idx := range due {
		entry := entries[idx]
		if !entry.To.IsZero() && !now.Before(entry.To) {
			entry.State = PriceExpired
		} else {
			for otherIdx, other := range entries {
				if otherIdx != idx && other.State == PriceEffective {
					other.State = PriceExpired
					entries[otherIdx] = other
				}
			}
			entry.State = PriceEffective
		}
		entries[idx] = entry
		published = append(published, entry)
	}
	q.versions[skuID] = entries
	return published, nil
}

// CancelScheduled cancels one not-yet-effective version.
func (q *PriceEffectiveQueue) CancelScheduled(skuID string, version int) (PriceVersion, error) {
	q.mu.Lock()
	defer q.mu.Unlock()

	entry, idx := q.findVersionLocked(skuID, version)
	if idx < 0 {
		return PriceVersion{}, ErrVersionNotFound
	}
	switch entry.State {
	case PriceEffective:
		return PriceVersion{}, ErrVersionEffective
	case PriceScheduled:
		entry.State = PriceCancelled
		q.versions[skuID][idx] = entry
		return entry, nil
	default:
		return PriceVersion{}, ErrVersionNotScheduled
	}
}

// ResolveAt resolves the unique price version covering one instant.
func (q *PriceEffectiveQueue) ResolveAt(skuID string, at time.Time) (PriceVersion, error) {
	q.mu.Lock()
	defer q.mu.Unlock()

	for _, entry := range q.versions[skuID] {
		if entry.State == PriceCancelled || entry.State == PriceScheduled {
			continue
		}
		if windowContains(entry.From, entry.To, at) {
			return entry, nil
		}
	}
	return PriceVersion{}, ErrNoEffectivePrice
}

// SnapshotForOrder writes the immutable price snapshot of one order.
func (q *PriceEffectiveQueue) SnapshotForOrder(orderID, skuID string, at time.Time) (OrderPriceSnapshot, error) {
	if orderID == "" {
		return OrderPriceSnapshot{}, ErrInvalidOrder
	}

	q.mu.Lock()
	defer q.mu.Unlock()

	if existing, ok := q.orders[orderID]; ok {
		return existing, nil
	}

	resolved, err := func() (PriceVersion, error) {
		for _, entry := range q.versions[skuID] {
			if entry.State == PriceCancelled || entry.State == PriceScheduled {
				continue
			}
			if windowContains(entry.From, entry.To, at) {
				return entry, nil
			}
		}
		return PriceVersion{}, ErrNoEffectivePrice
	}()
	if err != nil {
		return OrderPriceSnapshot{}, err
	}

	snapshot := OrderPriceSnapshot{
		OrderID: orderID,
		SKUID:   skuID,
		Version: resolved.Version,
		Price:   resolved.Price,
		TakenAt: at,
	}
	q.orders[orderID] = snapshot
	return snapshot, nil
}

// OrderSnapshot returns one order price snapshot.
func (q *PriceEffectiveQueue) OrderSnapshot(orderID string) (OrderPriceSnapshot, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	snapshot, ok := q.orders[orderID]
	return snapshot, ok
}

// CompareVersions compares two price versions of one SKU.
func (q *PriceEffectiveQueue) CompareVersions(skuID string, versionA, versionB int) (VersionDiff, error) {
	q.mu.Lock()
	defer q.mu.Unlock()

	entryA, idxA := q.findVersionLocked(skuID, versionA)
	if idxA < 0 {
		return VersionDiff{}, ErrVersionNotFound
	}
	entryB, idxB := q.findVersionLocked(skuID, versionB)
	if idxB < 0 {
		return VersionDiff{}, ErrVersionNotFound
	}
	return VersionDiff{
		SKUID:        skuID,
		VersionA:     versionA,
		VersionB:     versionB,
		PriceA:       entryA.Price,
		PriceB:       entryB.Price,
		PriceChanged: entryA.Price != entryB.Price,
		FromChanged:  !entryA.From.Equal(entryB.From),
		ToChanged:    !entryA.To.Equal(entryB.To),
	}, nil
}

// ListEffective lists the currently effective versions of one SKU.
func (q *PriceEffectiveQueue) ListEffective(skuID string, now time.Time) []PriceVersion {
	q.mu.Lock()
	defer q.mu.Unlock()

	effective := make([]PriceVersion, 0)
	for _, entry := range q.versions[skuID] {
		if entry.State == PriceEffective {
			effective = append(effective, entry)
		}
	}
	sort.Slice(effective, func(i, j int) bool {
		return effective[i].Version < effective[j].Version
	})
	return effective
}

// ListScheduled lists the scheduled versions of one SKU.
func (q *PriceEffectiveQueue) ListScheduled(skuID string, now time.Time) []PriceVersion {
	q.mu.Lock()
	defer q.mu.Unlock()

	scheduled := make([]PriceVersion, 0)
	for _, entry := range q.versions[skuID] {
		if entry.State == PriceScheduled {
			scheduled = append(scheduled, entry)
		}
	}
	sort.Slice(scheduled, func(i, j int) bool {
		return scheduled[i].Version < scheduled[j].Version
	})
	return scheduled
}

// VersionAt returns one price version of one SKU.
func (q *PriceEffectiveQueue) VersionAt(skuID string, version int) (PriceVersion, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	entry, idx := q.findVersionLocked(skuID, version)
	if idx < 0 {
		return PriceVersion{}, false
	}
	return entry, true
}
