package task

import (
	"errors"
	"sync"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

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
	mu sync.Mutex
}

// NewPriceEffectiveQueue builds an empty price version queue.
func NewPriceEffectiveQueue() *PriceEffectiveQueue {
	return &PriceEffectiveQueue{}
}

// SchedulePrice schedules one future price version for a SKU.
func (q *PriceEffectiveQueue) SchedulePrice(skuID string, version int, price int64, from, to, now time.Time) (PriceVersion, error) {
	return PriceVersion{}, errNotImplemented
}

// ValidateWindow checks a proposed window against existing versions.
func (q *PriceEffectiveQueue) ValidateWindow(skuID string, from, to time.Time) error {
	return errNotImplemented
}

// PublishDue publishes the versions whose effective instant has arrived.
func (q *PriceEffectiveQueue) PublishDue(skuID string, now time.Time) ([]PriceVersion, error) {
	return nil, errNotImplemented
}

// CancelScheduled cancels one not-yet-effective version.
func (q *PriceEffectiveQueue) CancelScheduled(skuID string, version int) (PriceVersion, error) {
	return PriceVersion{}, errNotImplemented
}

// ResolveAt resolves the unique price version covering one instant.
func (q *PriceEffectiveQueue) ResolveAt(skuID string, at time.Time) (PriceVersion, error) {
	return PriceVersion{}, errNotImplemented
}

// SnapshotForOrder writes the immutable price snapshot of one order.
func (q *PriceEffectiveQueue) SnapshotForOrder(orderID, skuID string, at time.Time) (OrderPriceSnapshot, error) {
	return OrderPriceSnapshot{}, errNotImplemented
}

// OrderSnapshot returns one order price snapshot.
func (q *PriceEffectiveQueue) OrderSnapshot(orderID string) (OrderPriceSnapshot, bool) {
	return OrderPriceSnapshot{}, false
}

// CompareVersions compares two price versions of one SKU.
func (q *PriceEffectiveQueue) CompareVersions(skuID string, versionA, versionB int) (VersionDiff, error) {
	return VersionDiff{}, errNotImplemented
}

// ListEffective lists the currently effective versions of one SKU.
func (q *PriceEffectiveQueue) ListEffective(skuID string, now time.Time) []PriceVersion {
	return nil
}

// ListScheduled lists the scheduled versions of one SKU.
func (q *PriceEffectiveQueue) ListScheduled(skuID string, now time.Time) []PriceVersion {
	return nil
}

// VersionAt returns one price version of one SKU.
func (q *PriceEffectiveQueue) VersionAt(skuID string, version int) (PriceVersion, bool) {
	return PriceVersion{}, false
}
