package task

import (
	"errors"
	"fmt"
	"sync"
)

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
	mu      sync.RWMutex
	rules   map[ruleKey]*ruleEntry
	records map[string]*FeeRecord
	rates   map[string]int64
	policy  map[string]RefundPolicy
}

type ruleKey struct {
	channel  string
	merchant string
}

type ruleEntry struct {
	channel  string
	merchant string
	version  int
	rateBPS  int64
	active   bool
}

// NewFeeLedger builds an empty fee ledger.
func NewFeeLedger() *FeeRoundingLedger {
	return &FeeRoundingLedger{
		rules:   make(map[ruleKey]*ruleEntry),
		records: make(map[string]*FeeRecord),
		rates:   make(map[string]int64),
		policy:  make(map[string]RefundPolicy),
	}
}

// SetFeeRule registers a new rate version for one channel and merchant.
func (l *FeeRoundingLedger) SetFeeRule(channel, merchant string, rateBPS int64) (FeeRule, error) {
	if channel == "" || merchant == "" || rateBPS < 0 || rateBPS > 10000 {
		return FeeRule{}, ErrInvalidRule
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	key := ruleKey{channel: channel, merchant: merchant}
	entry, ok := l.rules[key]
	if !ok {
		entry = &ruleEntry{channel: channel, merchant: merchant}
		l.rules[key] = entry
	}
	entry.version++
	entry.rateBPS = rateBPS
	entry.active = true

	return FeeRule{
		Channel:  channel,
		Merchant: merchant,
		Version:  entry.version,
		RateBPS:  rateBPS,
		Active:   true,
	}, nil
}

// ResolveFeeRule returns the current active rule of one channel and merchant.
func (l *FeeRoundingLedger) ResolveFeeRule(channel, merchant string) (FeeRule, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	entry, ok := l.rules[ruleKey{channel: channel, merchant: merchant}]
	if !ok {
		return FeeRule{}, ErrRuleNotFound
	}
	if !entry.active {
		return FeeRule{}, ErrRuleInactive
	}
	return FeeRule{
		Channel:  entry.channel,
		Merchant: entry.merchant,
		Version:  entry.version,
		RateBPS:  entry.rateBPS,
		Active:   entry.active,
	}, nil
}

// DeactivateRule stops new payments from resolving one rule.
func (l *FeeRoundingLedger) DeactivateRule(channel, merchant string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	entry, ok := l.rules[ruleKey{channel: channel, merchant: merchant}]
	if !ok {
		return ErrRuleNotFound
	}
	entry.active = false
	return nil
}

// ComputeFee prices one amount in minor units with the fixed rounding rule.
func (l *FeeRoundingLedger) ComputeFee(amount, rateBPS int64) (int64, error) {
	if amount <= 0 {
		return 0, ErrInvalidPayment
	}
	if rateBPS < 0 || rateBPS > 10000 {
		return 0, ErrInvalidRule
	}
	return halfUp(amount*rateBPS, 10000), nil
}

// BookFee books the fee of one successful payment.
func (l *FeeRoundingLedger) BookFee(paymentID, channel, merchant string, amount int64) (FeeRecord, error) {
	if amount <= 0 {
		return FeeRecord{}, ErrInvalidPayment
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	if existing, ok := l.records[paymentID]; ok {
		return *existing, nil
	}

	entry, ok := l.rules[ruleKey{channel: channel, merchant: merchant}]
	if !ok {
		return FeeRecord{}, ErrRuleNotFound
	}
	if !entry.active {
		return FeeRecord{}, ErrRuleInactive
	}

	fee := halfUp(amount*entry.rateBPS, 10000)
	record := FeeRecord{
		PaymentID:   paymentID,
		Channel:     channel,
		Merchant:    merchant,
		Amount:      amount,
		Fee:         fee,
		Net:         amount - fee,
		RuleVersion: entry.version,
		Refunded:    0,
		FeeRefunded: 0,
		Status:      RecordBooked,
	}
	l.records[paymentID] = &record
	l.rates[paymentID] = entry.rateBPS
	return record, nil
}

// SnapshotRule returns the rule version frozen for one booked payment.
func (l *FeeRoundingLedger) SnapshotRule(paymentID string) (FeeRule, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	record, ok := l.records[paymentID]
	if !ok {
		return FeeRule{}, ErrPaymentNotFound
	}
	return FeeRule{
		Channel:  record.Channel,
		Merchant: record.Merchant,
		Version:  record.RuleVersion,
		RateBPS:  l.rates[paymentID],
		Active:   true,
	}, nil
}

// AllocateRemainder splits one net amount and gives the remainder to the ledger.
func (l *FeeRoundingLedger) AllocateRemainder(net int64, weights []int64) ([]SplitLine, error) {
	if net <= 0 || len(weights) == 0 {
		return nil, ErrInvalidSplit
	}
	var totalWeight int64
	for _, weight := range weights {
		if weight < 0 {
			return nil, ErrInvalidSplit
		}
		totalWeight += weight
	}
	if totalWeight == 0 {
		return nil, ErrInvalidSplit
	}

	lines := make([]SplitLine, 0, len(weights)+1)
	allocated := int64(0)
	for index, weight := range weights {
		share := (net * weight) / totalWeight
		lines = append(lines, SplitLine{
			Account: fmt.Sprintf("share-%d", index+1),
			Net:     share,
		})
		allocated += share
	}
	if remainder := net - allocated; remainder > 0 {
		lines = append(lines, SplitLine{Account: "ledger", Net: remainder})
	}
	return lines, nil
}

// SplitPayment splits the booked net amount of one payment.
func (l *FeeRoundingLedger) SplitPayment(paymentID string, weights []int64) ([]SplitLine, error) {
	l.mu.RLock()
	record, ok := l.records[paymentID]
	if !ok {
		l.mu.RUnlock()
		return nil, ErrPaymentNotFound
	}
	net := record.Net
	l.mu.RUnlock()

	return l.AllocateRemainder(net, weights)
}

// RefundFee refunds one payment and decides the fee treatment by policy.
func (l *FeeRoundingLedger) RefundFee(paymentID string, refundAmount int64) (RefundResult, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	record, ok := l.records[paymentID]
	if !ok {
		return RefundResult{}, ErrPaymentNotFound
	}
	if record.Status == RecordRefunded {
		return RefundResult{}, ErrAlreadyRefunded
	}
	if refundAmount > record.Amount {
		return RefundResult{}, ErrRefundTooLarge
	}

	policy, hasPolicy := l.policy[record.Channel]
	fullRefund := refundAmount == record.Amount

	var feeRefund int64
	var reason string
	switch {
	case !hasPolicy:
		feeRefund = 0
		reason = "channel policy not registered: fee is non-refundable"
	case fullRefund:
		if policy.FullRefundReturnsFee {
			feeRefund = record.Fee
			reason = "full refund with policy allowing fee return"
		} else {
			feeRefund = 0
			reason = "full refund but channel policy keeps the fee"
		}
	case policy.PartialRefundReturnsFee:
		feeRefund = halfUp(record.Fee*refundAmount, record.Amount)
		if feeRefund > record.Fee {
			feeRefund = record.Fee
		}
		reason = "partial refund fee prorated by refund share"
	default:
		feeRefund = 0
		reason = "partial refund but channel policy keeps the fee"
	}

	record.Refunded = refundAmount
	record.FeeRefunded = feeRefund
	record.Status = RecordRefunded

	return RefundResult{
		PaymentID:    paymentID,
		RefundAmount: refundAmount,
		FeeRefunded:  feeRefund,
		Reason:       reason,
	}, nil
}

// SetChannelPolicy registers the fee refund policy of one channel.
func (l *FeeRoundingLedger) SetChannelPolicy(channel string, policy RefundPolicy) error {
	if channel == "" {
		return ErrInvalidPolicy
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.policy[channel] = policy
	return nil
}

// ExplainRounding explains the fee booked for one payment.
func (l *FeeRoundingLedger) ExplainRounding(paymentID string) (RoundingExplanation, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	record, ok := l.records[paymentID]
	if !ok {
		return RoundingExplanation{}, ErrPaymentNotFound
	}
	return RoundingExplanation{
		PaymentID:   paymentID,
		Amount:      record.Amount,
		Fee:         record.Fee,
		RuleVersion: record.RuleVersion,
		Rounding:    RoundingHalfUp,
	}, nil
}

// ListByPayment returns the fee record of one payment.
func (l *FeeRoundingLedger) ListByPayment(paymentID string) (FeeRecord, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	record, ok := l.records[paymentID]
	if !ok {
		return FeeRecord{}, ErrPaymentNotFound
	}
	return *record, nil
}

// PaymentCount returns how many payments are booked in the ledger.
func (l *FeeRoundingLedger) PaymentCount() int {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return len(l.records)
}

// halfUp divides numerator by denominator using fixed half-up rounding on
// whole minor units. Both arguments are expected to be non-negative.
func halfUp(numerator, denominator int64) int64 {
	return (numerator + denominator/2) / denominator
}
