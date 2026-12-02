package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidBillID      = errors.New("invalid bill id")
	ErrInvalidLine        = errors.New("invalid bill line")
	ErrDuplicateLineKey   = errors.New("duplicate bill line key")
	ErrBillNotFound       = errors.New("bill not found")
	ErrVersionNotFound    = errors.New("bill version not found")
	ErrNoChanges          = errors.New("no changed lines")
	ErrDeltaNotFound      = errors.New("delta bill not found")
	ErrInvalidReason      = errors.New("invalid reason code")
	ErrMissingReason      = errors.New("delta line missing reason code")
	ErrDeltaState         = errors.New("delta bill state does not allow this operation")
	ErrInvalidRedrawLimit = errors.New("invalid redraw limit")
	ErrRedrawLimit        = errors.New("redraw limit reached")
	ErrDeltaLineNotFound  = errors.New("delta line not found")
	ErrInvalidVersion     = errors.New("invalid bill version")
)

// Bill version states.
const (
	BillStateSent     = "sent"
	BillStateAdjusted = "adjusted"
)

// Delta bill states.
const (
	DeltaStateDraft     = "draft"
	DeltaStateSent      = "sent"
	DeltaStateConfirmed = "confirmed"
	DeltaStateRejected  = "rejected"
)

// Delta line kinds.
const (
	DeltaKindAdded   = "added"
	DeltaKindRemoved = "removed"
	DeltaKindChanged = "changed"
)

// DefaultRedrawLimit is the default number of delta bills per original bill.
const DefaultRedrawLimit = 3

// BillLine is one keyed line of a bill version.
type BillLine struct {
	LineKey     string
	Description string
	Amount      int64
}

// BillVersion is one immutable snapshot of a bill.
type BillVersion struct {
	BillID  string
	Version int
	Lines   []BillLine
	Total   int64
	State   string
}

// DeltaLine is one added, removed or changed line of a delta bill.
type DeltaLine struct {
	LineKey    string
	Kind       string
	OldAmount  int64
	NewAmount  int64
	ReasonCode string
}

// DeltaBillRecord is one drafted delta bill against a base version.
type DeltaBillRecord struct {
	DeltaID     string
	BillID      string
	BaseVersion int
	Lines       []DeltaLine
	State       string
}

// DeltaBill owns original bill versions and delta bill records.
type DeltaBill struct {
}

// NewDeltaBillBook builds an empty bill book.
func NewDeltaBillBook() *DeltaBill {
	return &DeltaBill{}
}

// RecordBill appends one new sent version of a bill.
func (b *DeltaBill) RecordBill(billID string, lines []BillLine) (BillVersion, error) {
	return BillVersion{}, errNotImplemented
}

// BillAt returns one bill version.
func (b *DeltaBill) BillAt(billID string, version int) (BillVersion, bool) {
	return BillVersion{}, false
}

// LatestBill returns the newest version of a bill.
func (b *DeltaBill) LatestBill(billID string) (BillVersion, bool) {
	return BillVersion{}, false
}

// CompareVersions lists only the changed lines between two versions.
func (b *DeltaBill) CompareVersions(billID string, fromVersion, toVersion int) ([]DeltaLine, error) {
	return nil, errNotImplemented
}

// DraftDelta creates one draft delta bill against the previous version.
func (b *DeltaBill) DraftDelta(billID string) (DeltaBillRecord, error) {
	return DeltaBillRecord{}, errNotImplemented
}

// AttachReason sets the reason code of one delta line.
func (b *DeltaBill) AttachReason(deltaID, lineKey, reason string) error {
	return errNotImplemented
}

// SendDelta freezes one draft delta bill and marks it sent.
func (b *DeltaBill) SendDelta(deltaID string) (DeltaBillRecord, error) {
	return DeltaBillRecord{}, errNotImplemented
}

// ConfirmDelta marks one sent delta bill as confirmed by the customer.
func (b *DeltaBill) ConfirmDelta(deltaID string) (DeltaBillRecord, error) {
	return DeltaBillRecord{}, errNotImplemented
}

// RejectDelta marks one sent delta bill as rejected by the customer.
func (b *DeltaBill) RejectDelta(deltaID string) (DeltaBillRecord, error) {
	return DeltaBillRecord{}, errNotImplemented
}

// MarkOriginalAdjusted marks the newest version of a bill as adjusted.
func (b *DeltaBill) MarkOriginalAdjusted(billID string) error {
	return errNotImplemented
}

// SetRedrawLimit sets the remaining redraw budget of one bill.
func (b *DeltaBill) SetRedrawLimit(billID string, limit int) error {
	return errNotImplemented
}

// RemainingRedraws returns the remaining redraw budget of one bill.
func (b *DeltaBill) RemainingRedraws(billID string) int {
	return 0
}

// Delta returns one delta bill record.
func (b *DeltaBill) Delta(deltaID string) (DeltaBillRecord, bool) {
	return DeltaBillRecord{}, false
}

// Deltas lists all delta bill records of one bill in creation order.
func (b *DeltaBill) Deltas(billID string) []DeltaBillRecord {
	return nil
}
