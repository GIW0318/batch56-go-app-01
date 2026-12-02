package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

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
	mu         sync.Mutex
	receipts   map[string]*Receipt
	order      []string
	identities map[string]string
	orders     map[string]*PaymentOrder
	nextID     int
}

// NewCallbackReceiptLedger creates an empty ledger.
func NewCallbackReceiptLedger() *CallbackReceiptLedger {
	return &CallbackReceiptLedger{
		receipts:   make(map[string]*Receipt),
		identities: make(map[string]string),
		orders:     make(map[string]*PaymentOrder),
		nextID:     1,
	}
}

func identityKey(n Notification) string {
	return n.Channel + "|" + n.MerchantID + "|" + n.ChannelTxnID + "|" + n.NotifyType
}

// AcceptNotification records one inbound notification under its four part
// identity.
func (l *CallbackReceiptLedger) AcceptNotification(n Notification) (Receipt, error) {
	if n.Channel == "" || n.MerchantID == "" || n.ChannelTxnID == "" || n.NotifyType == "" {
		return Receipt{}, ErrInvalidNotification
	}
	if n.Digest == "" {
		return Receipt{}, ErrDigestRequired
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	key := identityKey(n)
	if id, ok := l.identities[key]; ok {
		existing := l.receipts[id]
		if existing.Digest != n.Digest {
			return Receipt{}, ErrDigestMismatch
		}
		existing.DuplicateCount++
		return *existing, nil
	}

	receipt := &Receipt{
		ReceiptID:    fmt.Sprintf("rcpt-%d", l.nextID),
		Channel:      n.Channel,
		MerchantID:   n.MerchantID,
		ChannelTxnID: n.ChannelTxnID,
		NotifyType:   n.NotifyType,
		OrderID:      n.OrderID,
		EventSeq:     n.EventSeq,
		EventAt:      n.EventAt,
		Digest:       n.Digest,
		State:        ReceiptReceived,
		Authority:    true,
	}
	l.nextID++
	l.receipts[receipt.ReceiptID] = receipt
	l.order = append(l.order, receipt.ReceiptID)
	l.identities[key] = receipt.ReceiptID
	if _, ok := l.orders[n.OrderID]; !ok {
		l.orders[n.OrderID] = &PaymentOrder{OrderID: n.OrderID, State: OrderPending}
	}
	return *receipt, nil
}

// VerifyDigest checks a supplied digest against the authoritative receipt.
func (l *CallbackReceiptLedger) VerifyDigest(receiptID, digest string) (Receipt, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	receipt, ok := l.receipts[receiptID]
	if !ok {
		return Receipt{}, ErrReceiptNotFound
	}
	if receipt.Digest != digest {
		return Receipt{}, ErrDigestMismatch
	}
	if receipt.State == ReceiptReceived {
		receipt.State = ReceiptVerified
	}
	return *receipt, nil
}

// ApplyReceipt advances the payment order when the event is newer than the
// applied one.
func (l *CallbackReceiptLedger) ApplyReceipt(receiptID string) (PaymentOrder, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	receipt, ok := l.receipts[receiptID]
	if !ok {
		return PaymentOrder{}, ErrReceiptNotFound
	}
	if receipt.State != ReceiptVerified {
		return PaymentOrder{}, ErrReceiptState
	}
	order, ok := l.orders[receipt.OrderID]
	if !ok {
		return PaymentOrder{}, ErrOrderNotFound
	}

	if order.State != OrderPending {
		cmp := compareEvents(receipt.EventSeq, receipt.EventAt, order.AppliedSeq, order.AppliedAt)
		if cmp <= 0 {
			receipt.State = ReceiptLate
			return *order, ErrStaleEvent
		}
	}

	order.State = OrderPaid
	order.AppliedSeq = receipt.EventSeq
	order.AppliedAt = receipt.EventAt
	receipt.State = ReceiptApplied
	receipt.AppliedAt = receipt.EventAt
	return *order, nil
}

// MarkDuplicate counts one more arrival of an already seen notification.
func (l *CallbackReceiptLedger) MarkDuplicate(receiptID string, at int64) (Receipt, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	receipt, ok := l.receipts[receiptID]
	if !ok {
		return Receipt{}, ErrReceiptNotFound
	}
	receipt.DuplicateCount++
	return *receipt, nil
}

func compareEvents(seqA, atA, seqB, atB int64) int {
	if seqA != seqB {
		if seqA > seqB {
			return 1
		}
		return -1
	}
	if atA != atB {
		if atA > atB {
			return 1
		}
		return -1
	}
	return 0
}

// ResolveOrdering compares two events: 1 when the left one is newer, -1 when
// the right one is newer, 0 when they are indistinguishable.
func (l *CallbackReceiptLedger) ResolveOrdering(seqA int64, atA int64, seqB int64, atB int64) int {
	return compareEvents(seqA, atA, seqB, atB)
}

// ListByPayment lists every receipt of one payment order.
func (l *CallbackReceiptLedger) ListByPayment(orderID string) []Receipt {
	l.mu.Lock()
	defer l.mu.Unlock()

	var out []Receipt
	for _, id := range l.order {
		if r := l.receipts[id]; r.OrderID == orderID {
			out = append(out, *r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].EventSeq < out[j].EventSeq
	})
	return out
}

// ListReceipts lists every receipt in creation order.
func (l *CallbackReceiptLedger) ListReceipts() []Receipt {
	l.mu.Lock()
	defer l.mu.Unlock()

	out := make([]Receipt, 0, len(l.order))
	for _, id := range l.order {
		out = append(out, *l.receipts[id])
	}
	return out
}

// SealReceipt seals an applied receipt.
func (l *CallbackReceiptLedger) SealReceipt(receiptID string) (Receipt, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	receipt, ok := l.receipts[receiptID]
	if !ok {
		return Receipt{}, ErrReceiptNotFound
	}
	if receipt.State != ReceiptApplied {
		return Receipt{}, ErrReceiptState
	}
	receipt.State = ReceiptSealed
	return *receipt, nil
}

// ReplayPending lists the receipts that are verified but not applied yet.
func (l *CallbackReceiptLedger) ReplayPending() []Receipt {
	l.mu.Lock()
	defer l.mu.Unlock()

	var out []Receipt
	for _, id := range l.order {
		if r := l.receipts[id]; r.State == ReceiptVerified {
			out = append(out, *r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].EventSeq < out[j].EventSeq
	})
	return out
}

// GetOrder returns one payment order.
func (l *CallbackReceiptLedger) GetOrder(orderID string) (PaymentOrder, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	order, ok := l.orders[orderID]
	if !ok {
		return PaymentOrder{}, ErrOrderNotFound
	}
	return *order, nil
}

// MarkRefunded moves a paid order into the refunded state.
func (l *CallbackReceiptLedger) MarkRefunded(orderID string) (PaymentOrder, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	order, ok := l.orders[orderID]
	if !ok {
		return PaymentOrder{}, ErrOrderNotFound
	}
	if order.State != OrderPaid {
		return PaymentOrder{}, ErrReceiptState
	}
	order.State = OrderRefunded
	return *order, nil
}

type snapshot struct {
	Receipts []Receipt      `json:"receipts"`
	Orders   []PaymentOrder `json:"orders"`
	NextID   int            `json:"next_id"`
}

// Snapshot serializes receipts, duplicate counters and payment orders.
func (l *CallbackReceiptLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	snap := snapshot{NextID: l.nextID}
	for _, id := range l.order {
		snap.Receipts = append(snap.Receipts, *l.receipts[id])
	}
	for _, order := range l.orders {
		snap.Orders = append(snap.Orders, *order)
	}
	sort.Slice(snap.Orders, func(i, j int) bool {
		return snap.Orders[i].OrderID < snap.Orders[j].OrderID
	})
	return json.Marshal(snap)
}

// Restore loads receipts, duplicate counters and payment orders.
func (l *CallbackReceiptLedger) Restore(data []byte) error {
	var snap snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return err
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.receipts = make(map[string]*Receipt)
	l.identities = make(map[string]string)
	l.orders = make(map[string]*PaymentOrder)
	l.order = nil
	l.nextID = snap.NextID
	if l.nextID < 1 {
		l.nextID = 1
	}
	for i := range snap.Receipts {
		receipt := snap.Receipts[i]
		l.receipts[receipt.ReceiptID] = &receipt
		l.order = append(l.order, receipt.ReceiptID)
		key := receipt.Channel + "|" + receipt.MerchantID + "|" + receipt.ChannelTxnID + "|" + receipt.NotifyType
		l.identities[key] = receipt.ReceiptID
	}
	for i := range snap.Orders {
		order := snap.Orders[i]
		l.orders[order.OrderID] = &order
	}
	return nil
}
