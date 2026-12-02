package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidRule     = errors.New("invalid fee rule")
	ErrRuleNotFound    = errors.New("fee rule not found")
	ErrRuleInactive    = errors.New("fee rule is inactive")
	ErrInvalidPayment  = errors.New("invalid payment")
	ErrPaymentNotFound = errors.New("payment not found")
	ErrInvalidSplit    = errors.New("invalid split weights")
	ErrRefundTooLarge  = errors.New("refund exceeds payment amount")
	ErrAlreadyRefunded = errors.New("payment already refunded")
	ErrInvalidPolicy   = errors.New("invalid channel refund policy")
)

// Record lifecycle states of one booked payment.
const (
	RecordBooked   = "booked"
	RecordRefunded = "refunded"
)

// RoundingHalfUp is the fixed rounding rule of the ledger.
const RoundingHalfUp = "half-up"

// FeeRule is one channel-merchant fee rate version.
type FeeRule struct {
	Channel  string
	Merchant string
	Version  int
	RateBPS  int64
	Active   bool
}

// FeeRecord is the booked fee of one payment together with its refund state.
type FeeRecord struct {
	PaymentID   string
	Channel     string
	Merchant    string
	Amount      int64
	Fee         int64
	Net         int64
	RuleVersion int
	Refunded    int64
	FeeRefunded int64
	Status      string
}

// SplitLine is one net share, or the ledger line holding the remainder.
type SplitLine struct {
	Account string
	Net     int64
}

// RefundPolicy is the fee refund rule of one channel.
type RefundPolicy struct {
	FullRefundReturnsFee    bool
	PartialRefundReturnsFee bool
}

// RefundResult reports how one refund treated the booked fee.
type RefundResult struct {
	PaymentID    string
	RefundAmount int64
	FeeRefunded  int64
	Reason       string
}

// RoundingExplanation shows the numbers behind one booked fee.
type RoundingExplanation struct {
	PaymentID   string
	Amount      int64
	Fee         int64
	RuleVersion int
	Rounding    string
}

// FeeRoundingLedger books channel fees on whole minor units.
type FeeRoundingLedger struct {
}

// NewFeeLedger builds an empty fee ledger.
func NewFeeLedger() *FeeRoundingLedger {
	return nil
}

// SetFeeRule registers a new rate version for one channel and merchant.
func (l *FeeRoundingLedger) SetFeeRule(channel, merchant string, rateBPS int64) (FeeRule, error) {
	return FeeRule{}, errNotImplemented
}

// ResolveFeeRule returns the current active rule of one channel and merchant.
func (l *FeeRoundingLedger) ResolveFeeRule(channel, merchant string) (FeeRule, error) {
	return FeeRule{}, errNotImplemented
}

// DeactivateRule stops new payments from resolving one rule.
func (l *FeeRoundingLedger) DeactivateRule(channel, merchant string) error {
	return errNotImplemented
}

// ComputeFee prices one amount in minor units with the fixed rounding rule.
func (l *FeeRoundingLedger) ComputeFee(amount, rateBPS int64) (int64, error) {
	return 0, errNotImplemented
}

// BookFee books the fee of one successful payment.
func (l *FeeRoundingLedger) BookFee(paymentID, channel, merchant string, amount int64) (FeeRecord, error) {
	return FeeRecord{}, errNotImplemented
}

// SnapshotRule returns the rule version frozen for one booked payment.
func (l *FeeRoundingLedger) SnapshotRule(paymentID string) (FeeRule, error) {
	return FeeRule{}, errNotImplemented
}

// AllocateRemainder splits one net amount and gives the remainder to the ledger.
func (l *FeeRoundingLedger) AllocateRemainder(net int64, weights []int64) ([]SplitLine, error) {
	return nil, errNotImplemented
}

// SplitPayment splits the booked net amount of one payment.
func (l *FeeRoundingLedger) SplitPayment(paymentID string, weights []int64) ([]SplitLine, error) {
	return nil, errNotImplemented
}

// RefundFee refunds one payment and decides the fee treatment by policy.
func (l *FeeRoundingLedger) RefundFee(paymentID string, refundAmount int64) (RefundResult, error) {
	return RefundResult{}, errNotImplemented
}

// SetChannelPolicy registers the fee refund policy of one channel.
func (l *FeeRoundingLedger) SetChannelPolicy(channel string, policy RefundPolicy) error {
	return errNotImplemented
}

// ExplainRounding explains the fee booked for one payment.
func (l *FeeRoundingLedger) ExplainRounding(paymentID string) (RoundingExplanation, error) {
	return RoundingExplanation{}, errNotImplemented
}

// ListByPayment returns the fee record of one payment.
func (l *FeeRoundingLedger) ListByPayment(paymentID string) (FeeRecord, error) {
	return FeeRecord{}, errNotImplemented
}

// PaymentCount returns how many payments are booked in the ledger.
func (l *FeeRoundingLedger) PaymentCount() int {
	return 0
}
