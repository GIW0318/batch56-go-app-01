package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidNotification = errors.New("invalid channel notification")
	ErrDigestRequired      = errors.New("notification digest is required")
	ErrDigestMismatch      = errors.New("notification digest does not match the authoritative receipt")
	ErrReceiptNotFound     = errors.New("receipt not found")
	ErrReceiptState        = errors.New("receipt is not in the required state")
	ErrOrderNotFound       = errors.New("payment order not found")
	ErrStaleEvent          = errors.New("notification is older than the applied event")
)

// Receipt states.
const (
	ReceiptReceived = "received"
	ReceiptVerified = "verified"
	ReceiptApplied  = "applied"
	ReceiptSealed   = "sealed"
	ReceiptLate     = "late"
)

// Payment order states.
const (
	OrderPending  = "pending"
	OrderPaid     = "paid"
	OrderRefunded = "refunded"
)

// Notification is one inbound channel notification. Its identity is the
// channel, merchant, channel transaction and notification type tuple.
type Notification struct {
	Channel      string
	MerchantID   string
	ChannelTxnID string
	NotifyType   string
	OrderID      string
	EventSeq     int64
	EventAt      int64
	Digest       string
	Payload      string
	ReceivedAt   int64
}

// Receipt is one authoritative channel receipt with its duplicate counter.
type Receipt struct {
	ReceiptID      string
	Channel        string
	MerchantID     string
	ChannelTxnID   string
	NotifyType     string
	OrderID        string
	EventSeq       int64
	EventAt        int64
	Digest         string
	State          string
	DuplicateCount int
	Authority      bool
	AppliedAt      int64
}

// PaymentOrder is the internal payment order state.
type PaymentOrder struct {
	OrderID    string
	State      string
	AppliedSeq int64
	AppliedAt  int64
}

// CallbackReceiptLedger keeps channel receipts and payment order state.
type CallbackReceiptLedger struct {
}

// NewCallbackReceiptLedger creates an empty ledger.
func NewCallbackReceiptLedger() *CallbackReceiptLedger {
	return &CallbackReceiptLedger{}
}

// AcceptNotification records one inbound notification under its four part
// identity.
func (l *CallbackReceiptLedger) AcceptNotification(n Notification) (Receipt, error) {
	return Receipt{}, errNotImplemented
}

// VerifyDigest checks a supplied digest against the authoritative receipt.
func (l *CallbackReceiptLedger) VerifyDigest(receiptID, digest string) (Receipt, error) {
	return Receipt{}, errNotImplemented
}

// ApplyReceipt advances the payment order when the event is newer than the
// applied one.
func (l *CallbackReceiptLedger) ApplyReceipt(receiptID string) (PaymentOrder, error) {
	return PaymentOrder{}, errNotImplemented
}

// MarkDuplicate counts one more arrival of an already seen notification.
func (l *CallbackReceiptLedger) MarkDuplicate(receiptID string, at int64) (Receipt, error) {
	return Receipt{}, errNotImplemented
}

// ResolveOrdering compares two events: 1 when the left one is newer, -1 when
// the right one is newer, 0 when they are indistinguishable.
func (l *CallbackReceiptLedger) ResolveOrdering(seqA int64, atA int64, seqB int64, atB int64) int {
	return 0
}

// ListByPayment lists every receipt of one payment order.
func (l *CallbackReceiptLedger) ListByPayment(orderID string) []Receipt {
	return nil
}

// ListReceipts lists every receipt in creation order.
func (l *CallbackReceiptLedger) ListReceipts() []Receipt {
	return nil
}

// SealReceipt seals an applied receipt.
func (l *CallbackReceiptLedger) SealReceipt(receiptID string) (Receipt, error) {
	return Receipt{}, errNotImplemented
}

// ReplayPending lists the receipts that are verified but not applied yet.
func (l *CallbackReceiptLedger) ReplayPending() []Receipt {
	return nil
}

// GetOrder returns one payment order.
func (l *CallbackReceiptLedger) GetOrder(orderID string) (PaymentOrder, error) {
	return PaymentOrder{}, errNotImplemented
}

// MarkRefunded moves a paid order into the refunded state.
func (l *CallbackReceiptLedger) MarkRefunded(orderID string) (PaymentOrder, error) {
	return PaymentOrder{}, errNotImplemented
}

// Snapshot serializes receipts, duplicate counters and payment orders.
func (l *CallbackReceiptLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore loads receipts, duplicate counters and payment orders.
func (l *CallbackReceiptLedger) Restore(data []byte) error {
	return errNotImplemented
}
