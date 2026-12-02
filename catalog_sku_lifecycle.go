package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidSKU        = errors.New("invalid sku id")
	ErrInvalidCode       = errors.New("invalid sku code")
	ErrSKUExists         = errors.New("sku already exists")
	ErrSKUNotFound       = errors.New("sku not found")
	ErrCodeInUse         = errors.New("sku code already in use")
	ErrCodeTombstoned    = errors.New("sku code is a tombstone")
	ErrIllegalTransition = errors.New("sku state transition is not allowed")
	ErrArchiveBlocked    = errors.New("sku archive is blocked")
	ErrInvalidInput      = errors.New("invalid archive input")
)

// SKU lifecycle states.
const (
	SKUDraft         = "draft"
	SKUPendingReview = "pending_review"
	SKUOnSale        = "on_sale"
	SKUSuspended     = "suspended"
	SKUArchived      = "archived"
)

// Archive blocker kinds.
const (
	BlockerOpenOrders     = "open_orders"
	BlockerActiveChannels = "active_channels"
	BlockerSellableStock  = "sellable_stock"
)

// SKU is one catalog item and its lifecycle state.
type SKU struct {
	SKUID           string
	Code            string
	State           string
	OpenOrders      int
	ActiveChannels  int
	PendingChannels int
	SellableStock   int64
}

// Blocker is one reason that prevents archiving a SKU.
type Blocker struct {
	Kind  string
	Count int
}

// ArchiveCheck is the complete result of an archive precondition check.
type ArchiveCheck struct {
	SKUID    string
	Blocked  bool
	Blockers []Blocker
}

// ArchiveRecord is one completed archive action.
type ArchiveRecord struct {
	SKUID      string
	Code       string
	Operator   string
	ArchivedAt int64
	Tombstone  bool
}

// CodeResolution explains how a SKU code resolves after archiving.
type CodeResolution struct {
	Code      string
	Found     bool
	Tombstone bool
	SKUID     string
}

// TransitionCheck explains whether one lifecycle move is allowed.
type TransitionCheck struct {
	From    string
	To      string
	Allowed bool
	Reason  string
}

// SKULifecycleArchive owns SKU states, archive prechecks and code tombstones.
type SKULifecycleArchive struct {
}

// NewSKULifecycleArchive builds an empty SKU lifecycle registry.
func NewSKULifecycleArchive() *SKULifecycleArchive {
	return &SKULifecycleArchive{}
}

// RegisterSKU creates one SKU in draft state with a unique code.
func (a *SKULifecycleArchive) RegisterSKU(skuID, code string) (SKU, error) {
	return SKU{}, errNotImplemented
}

// GetSKU returns one SKU record.
func (a *SKULifecycleArchive) GetSKU(skuID string) (SKU, error) {
	return SKU{}, errNotImplemented
}

// Transition moves one SKU along the lifecycle ladder.
func (a *SKULifecycleArchive) Transition(skuID, to, operator string) (SKU, error) {
	return SKU{}, errNotImplemented
}

// BlockTransition reports whether a move is allowed and why not.
func (a *SKULifecycleArchive) BlockTransition(skuID, to string) (TransitionCheck, error) {
	return TransitionCheck{}, errNotImplemented
}

// Suspend moves an on-sale SKU to suspended.
func (a *SKULifecycleArchive) Suspend(skuID, reason string) (SKU, error) {
	return SKU{}, errNotImplemented
}

// Resume moves a suspended SKU back to on sale with the same code.
func (a *SKULifecycleArchive) Resume(skuID string) (SKU, error) {
	return SKU{}, errNotImplemented
}

// SetArchiveInputs updates the archive preconditions of one SKU.
func (a *SKULifecycleArchive) SetArchiveInputs(skuID string, openOrders, activeChannels, pendingChannels int, sellableStock int64) (SKU, error) {
	return SKU{}, errNotImplemented
}

// PrecheckArchive lists every blocker that prevents archiving.
func (a *SKULifecycleArchive) PrecheckArchive(skuID string) (ArchiveCheck, error) {
	return ArchiveCheck{}, errNotImplemented
}

// Archive seals one suspended SKU when every precondition is clear.
func (a *SKULifecycleArchive) Archive(skuID, operator string, at int64) (ArchiveRecord, error) {
	return ArchiveRecord{}, errNotImplemented
}

// ResolveCode resolves one SKU code, including archived tombstones.
func (a *SKULifecycleArchive) ResolveCode(code string) (CodeResolution, error) {
	return CodeResolution{}, errNotImplemented
}

// ListArchived returns archive records in archive order.
func (a *SKULifecycleArchive) ListArchived() []ArchiveRecord {
	return nil
}
