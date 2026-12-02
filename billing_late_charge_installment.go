package task

import (
	"errors"
	"time"
)

// 迟到用量补扣相关的错误码。
var (
	ErrNotImplemented = errors.New("not implemented")
	ErrInvalidConfig  = errors.New("invalid late charge config")
	ErrInvalidBill    = errors.New("invalid bill")
	ErrBillExists     = errors.New("bill already registered")
	ErrBillNotFound   = errors.New("bill not found")
	ErrInvalidUsage   = errors.New("invalid late usage")
	ErrChargeNotFound = errors.New("late charge not found")
	ErrChargeState    = errors.New("invalid late charge state")
	ErrAccountClosed  = errors.New("account closed")
	ErrBadSnapshot    = errors.New("bad snapshot")
)

// 账单状态。
const (
	BillOpen   = "open"
	BillClosed = "closed"
)

// 补扣单状态。
const (
	ChargePending   = "pending"
	ChargeConfirmed = "confirmed"
	ChargeCredited  = "credited"
	ChargeExpired   = "expired"
)

// 分期状态。
const (
	InstallmentPending = "pending"
	InstallmentPosted  = "posted"
)

// LateChargeConfig 是补扣账配置。
// CapRatio 是单账期补扣相对原账单含税金额的比例上限。
type LateChargeConfig struct {
	CapRatio   float64
	PendingTTL time.Duration
}

// Bill 是已经出账的原始账单，AmountCents 为含税金额。
type Bill struct {
	ID          string
	AccountID   string
	Period      string
	AmountCents int64
	Paid        bool
	Status      string
}

// LateUsage 是关账后到达的迟到用量。
// ChargedCents 表示原账期已经计费的部分。
type LateUsage struct {
	ID             string
	BillID         string
	AccountID      string
	MeterKey       string
	MeterVersion   string
	PeriodStart    time.Time
	PeriodEnd      time.Time
	Quantity       int64
	UnitPriceCents int64
	ChargedCents   int64
}

// Installment 是补扣在某个账期的入账份额。
type Installment struct {
	Period      string
	AmountCents int64
	Status      string
}

// LateCharge 是一笔迟到用量补扣单。
type LateCharge struct {
	ID           string
	BillID       string
	AccountID    string
	Fingerprint  string
	AmountCents  int64
	Status       string
	Duplicate    bool
	Installments []Installment
	CreatedAt    time.Time
}

// CreditNote 是给已付款客户开的红字调整。
type CreditNote struct {
	ID          string
	ChargeID    string
	AccountID   string
	AmountCents int64
	Status      string
}

// Receivable 是确认补扣后生成的应收条目。
type Receivable struct {
	ChargeID    string
	AccountID   string
	Period      string
	AmountCents int64
}

// Settlement 是客户销户时的结清结果。
type Settlement struct {
	AccountID      string
	SettledCharges []string
	TotalCents     int64
}

// LateChargeBook 管理关账后的迟到用量补扣与分期。
type LateChargeBook struct {
	cfg LateChargeConfig
}

// NewLateChargeBook 创建一个补扣账。
func NewLateChargeBook(cfg LateChargeConfig) *LateChargeBook {
	return &LateChargeBook{cfg: cfg}
}

// RegisterBill 登记已出账账单。
func (b *LateChargeBook) RegisterBill(bill Bill) error {
	return ErrNotImplemented
}

// BillOf 查询账单。
func (b *LateChargeBook) BillOf(billID string) (Bill, bool) {
	return Bill{}, false
}

// SubmitLateUsage 提交一笔迟到用量并生成补扣单。
func (b *LateChargeBook) SubmitLateUsage(usage LateUsage) (LateCharge, error) {
	return LateCharge{}, ErrNotImplemented
}

// FingerprintUsage 计算计量指纹。
func (b *LateChargeBook) FingerprintUsage(usage LateUsage) string {
	return ""
}

// CapForPeriod 返回账单本期的补扣上限。
func (b *LateChargeBook) CapForPeriod(billID string) (int64, error) {
	return 0, ErrNotImplemented
}

// SplitInstallments 返回补扣的分期明细。
func (b *LateChargeBook) SplitInstallments(chargeID string) ([]Installment, error) {
	return nil, ErrNotImplemented
}

// ConfirmCharge 确认补扣并生成应收。
func (b *LateChargeBook) ConfirmCharge(chargeID string, at time.Time) (LateCharge, error) {
	return LateCharge{}, ErrNotImplemented
}

// IssueCreditNote 为已付款客户开红字调整。
func (b *LateChargeBook) IssueCreditNote(chargeID string, at time.Time) (CreditNote, error) {
	return CreditNote{}, ErrNotImplemented
}

// ExpirePending 作废超过滞留时长的待确认补扣。
func (b *LateChargeBook) ExpirePending(now time.Time) ([]string, error) {
	return nil, ErrNotImplemented
}

// ChargeOf 查询补扣单。
func (b *LateChargeBook) ChargeOf(chargeID string) (LateCharge, bool) {
	return LateCharge{}, false
}

// ChargesForBill 返回账单下的补扣单。
func (b *LateChargeBook) ChargesForBill(billID string) []LateCharge {
	return nil
}

// Receivables 返回客户名下的应收条目。
func (b *LateChargeBook) Receivables(accountID string) []Receivable {
	return nil
}

// CloseAccount 在客户销户时结清未入账分期。
func (b *LateChargeBook) CloseAccount(accountID string, at time.Time) (Settlement, error) {
	return Settlement{}, ErrNotImplemented
}

// Snapshot 导出账单、补扣、指纹与分期。
func (b *LateChargeBook) Snapshot() ([]byte, error) {
	return nil, ErrNotImplemented
}

// Restore 从快照恢复。
func (b *LateChargeBook) Restore(data []byte) error {
	return ErrNotImplemented
}
