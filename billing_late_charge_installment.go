package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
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
	mu sync.Mutex

	cfg LateChargeConfig

	bills     map[string]Bill
	billOrder []string

	charges     map[string]*LateCharge
	chargeOrder []string

	fingerprints map[string]string

	receivables []Receivable
	creditNotes map[string]CreditNote

	closedAccounts map[string]bool

	nextChargeID uint64
	nextCreditID uint64
}

// NewLateChargeBook 创建一个补扣账。
func NewLateChargeBook(cfg LateChargeConfig) *LateChargeBook {
	b := &LateChargeBook{cfg: cfg}
	b.initLocked()
	return b
}

func (b *LateChargeBook) initLocked() {
	if b.bills == nil {
		b.bills = make(map[string]Bill)
	}
	if b.charges == nil {
		b.charges = make(map[string]*LateCharge)
	}
	if b.fingerprints == nil {
		b.fingerprints = make(map[string]string)
	}
	if b.creditNotes == nil {
		b.creditNotes = make(map[string]CreditNote)
	}
	if b.closedAccounts == nil {
		b.closedAccounts = make(map[string]bool)
	}
}

// RegisterBill 登记已出账账单。
func (b *LateChargeBook) RegisterBill(bill Bill) error {
	if strings.TrimSpace(bill.ID) == "" ||
		strings.TrimSpace(bill.AccountID) == "" ||
		strings.TrimSpace(bill.Period) == "" ||
		bill.AmountCents < 0 {
		return ErrInvalidBill
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	if _, ok := b.bills[bill.ID]; ok {
		return ErrBillExists
	}
	if bill.Status == "" {
		bill.Status = BillClosed
	}
	b.bills[bill.ID] = bill
	b.billOrder = append(b.billOrder, bill.ID)
	return nil
}

// BillOf 查询账单。
func (b *LateChargeBook) BillOf(billID string) (Bill, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	bill, ok := b.bills[billID]
	return bill, ok
}

// SubmitLateUsage 提交一笔迟到用量并生成补扣单。
func (b *LateChargeBook) SubmitLateUsage(usage LateUsage) (LateCharge, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	bill, ok := b.bills[usage.BillID]
	if !ok {
		return LateCharge{}, fmt.Errorf("%w: %w: %s", ErrInvalidUsage, ErrBillNotFound, usage.BillID)
	}
	if b.closedAccounts[bill.AccountID] {
		return LateCharge{}, ErrAccountClosed
	}
	if !validUsage(usage, bill) {
		return LateCharge{}, ErrInvalidUsage
	}

	fingerprint := b.FingerprintUsage(usage)
	if chargeID, ok := b.fingerprints[fingerprint]; ok {
		charge := b.charges[chargeID]
		duplicate := cloneCharge(charge)
		duplicate.Duplicate = true
		return duplicate, nil
	}

	capCents, err := b.capForBill(bill)
	if err != nil {
		return LateCharge{}, err
	}

	totalCents := usage.Quantity * usage.UnitPriceCents
	amountCents := totalCents - usage.ChargedCents
	if amountCents <= 0 {
		return LateCharge{}, nil
	}

	chargeID := b.newChargeIDLocked()
	charge := &LateCharge{
		ID:           chargeID,
		BillID:       bill.ID,
		AccountID:    bill.AccountID,
		Fingerprint:  fingerprint,
		AmountCents:  amountCents,
		Status:       ChargePending,
		Installments: splitInstallments(bill.Period, amountCents, capCents),
		CreatedAt:    time.Now().UTC(),
	}

	b.charges[chargeID] = charge
	b.chargeOrder = append(b.chargeOrder, chargeID)
	b.fingerprints[fingerprint] = chargeID

	return cloneCharge(charge), nil
}

func validUsage(usage LateUsage, bill Bill) bool {
	if usage.BillID == "" || usage.MeterKey == "" || usage.MeterVersion == "" {
		return false
	}
	if usage.AccountID != "" && usage.AccountID != bill.AccountID {
		return false
	}
	if usage.PeriodStart.IsZero() || usage.PeriodEnd.IsZero() || !usage.PeriodStart.Before(usage.PeriodEnd) {
		return false
	}
	if usage.Quantity <= 0 || usage.UnitPriceCents <= 0 || usage.ChargedCents < 0 {
		return false
	}
	if usage.Quantity > math.MaxInt64/usage.UnitPriceCents {
		return false
	}
	return true
}

// FingerprintUsage 计算计量指纹。
func (b *LateChargeBook) FingerprintUsage(usage LateUsage) string {
	canonical := fmt.Sprintf("%q|%q|%d|%d",
		usage.MeterKey,
		usage.MeterVersion,
		usage.PeriodStart.UTC().UnixNano(),
		usage.PeriodEnd.UTC().UnixNano(),
	)
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])
}

// CapForPeriod 返回账单本期的补扣上限。
func (b *LateChargeBook) CapForPeriod(billID string) (int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	if err := validateCapRatio(b.cfg.CapRatio); err != nil {
		return 0, err
	}
	bill, ok := b.bills[billID]
	if !ok {
		return 0, ErrBillNotFound
	}
	return b.capForBill(bill)
}

func (b *LateChargeBook) capForBill(bill Bill) (int64, error) {
	if err := validateCapRatio(b.cfg.CapRatio); err != nil {
		return 0, err
	}

	ratio := b.cfg.CapRatio
	raw := float64(bill.AmountCents) * ratio
	if raw < 0 || math.IsNaN(raw) || math.IsInf(raw, 0) {
		return 0, ErrInvalidConfig
	}
	capCents := int64(raw)
	if capCents > bill.AmountCents {
		capCents = bill.AmountCents
	}
	if capCents == 0 && bill.AmountCents > 0 {
		capCents = 1
	}
	return capCents, nil
}

func validateCapRatio(ratio float64) error {
	if math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio <= 0 || ratio > 1 {
		return ErrInvalidConfig
	}
	return nil
}

func splitInstallments(firstPeriod string, totalCents, capCents int64) []Installment {
	if totalCents <= 0 {
		return nil
	}
	periodCap := capCents
	if periodCap <= 0 || periodCap > totalCents {
		periodCap = totalCents
	}

	installments := make([]Installment, 0, 1)
	remaining := totalCents
	period := firstPeriod
	for remaining > periodCap {
		installments = append(installments, Installment{
			Period:      period,
			AmountCents: periodCap,
			Status:      InstallmentPending,
		})
		remaining -= periodCap
		period = advancePeriod(period, 1)
	}
	installments = append(installments, Installment{
		Period:      period,
		AmountCents: remaining,
		Status:      InstallmentPending,
	})
	return installments
}

func advancePeriod(period string, months int) string {
	if months <= 0 {
		return period
	}
	layouts := []string{"2006-01", "200601", "2006-01-02", "2006/01"}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, period); err == nil {
			advanced := parsed.AddDate(0, months, 0)
			switch layout {
			case "2006-01":
				return advanced.Format("2006-01")
			case "200601":
				return advanced.Format("200601")
			case "2006-01-02":
				return advanced.Format("2006-01-02")
			case "2006/01":
				return advanced.Format("2006/01")
			}
		}
	}
	return fmt.Sprintf("%s-%d", period, months+1)
}

// SplitInstallments 返回补扣的分期明细。
func (b *LateChargeBook) SplitInstallments(chargeID string) ([]Installment, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	charge, ok := b.charges[chargeID]
	if !ok {
		return nil, ErrChargeNotFound
	}
	return cloneInstallments(charge.Installments), nil
}

// ConfirmCharge 确认补扣并生成应收。
func (b *LateChargeBook) ConfirmCharge(chargeID string, at time.Time) (LateCharge, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	charge, ok := b.charges[chargeID]
	if !ok {
		return LateCharge{}, ErrChargeNotFound
	}
	if charge.Status != ChargePending {
		return LateCharge{}, ErrChargeState
	}

	bill, ok := b.bills[charge.BillID]
	if !ok {
		return LateCharge{}, ErrBillNotFound
	}
	if b.closedAccounts[charge.AccountID] {
		return LateCharge{}, ErrAccountClosed
	}
	if bill.Paid {
		return LateCharge{}, ErrChargeState
	}

	for i := range charge.Installments {
		installment := &charge.Installments[i]
		if installment.Status == InstallmentPosted {
			continue
		}
		installment.Status = InstallmentPosted
		b.receivables = append(b.receivables, Receivable{
			ChargeID:    charge.ID,
			AccountID:   charge.AccountID,
			Period:      installment.Period,
			AmountCents: installment.AmountCents,
		})
		break
	}
	charge.Status = ChargeConfirmed
	return cloneCharge(charge), nil
}

// IssueCreditNote 为已付款客户开红字调整。
func (b *LateChargeBook) IssueCreditNote(chargeID string, at time.Time) (CreditNote, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	charge, ok := b.charges[chargeID]
	if !ok {
		return CreditNote{}, ErrChargeNotFound
	}
	if charge.Status != ChargePending {
		return CreditNote{}, ErrChargeState
	}
	if b.closedAccounts[charge.AccountID] {
		return CreditNote{}, ErrAccountClosed
	}

	bill, ok := b.bills[charge.BillID]
	if !ok {
		return CreditNote{}, ErrBillNotFound
	}
	if !bill.Paid {
		return CreditNote{}, ErrChargeState
	}

	return b.issueCreditNoteLocked(charge), nil
}

func (b *LateChargeBook) issueCreditNoteLocked(charge *LateCharge) CreditNote {
	note := CreditNote{
		ID:          b.newCreditIDLocked(),
		ChargeID:    charge.ID,
		AccountID:   charge.AccountID,
		AmountCents: charge.AmountCents,
		Status:      ChargeCredited,
	}
	b.creditNotes[charge.ID] = note
	charge.Status = ChargeCredited
	return note
}

// ExpirePending 作废超过滞留时长的待确认补扣。
func (b *LateChargeBook) ExpirePending(now time.Time) ([]string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	if b.cfg.PendingTTL < 0 {
		return nil, ErrInvalidConfig
	}

	var expired []string
	for _, chargeID := range b.chargeOrder {
		charge := b.charges[chargeID]
		if charge == nil || charge.Status != ChargePending {
			continue
		}
		if now.Sub(charge.CreatedAt) > b.cfg.PendingTTL {
			charge.Status = ChargeExpired
			expired = append(expired, charge.ID)
		}
	}
	return expired, nil
}

// ChargeOf 查询补扣单。
func (b *LateChargeBook) ChargeOf(chargeID string) (LateCharge, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	charge, ok := b.charges[chargeID]
	if !ok {
		return LateCharge{}, false
	}
	return cloneCharge(charge), true
}

// ChargesForBill 返回账单下的补扣单。
func (b *LateChargeBook) ChargesForBill(billID string) []LateCharge {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	var charges []LateCharge
	for _, chargeID := range b.chargeOrder {
		charge := b.charges[chargeID]
		if charge != nil && charge.BillID == billID {
			charges = append(charges, cloneCharge(charge))
		}
	}
	return charges
}

// Receivables 返回客户名下的应收条目。
func (b *LateChargeBook) Receivables(accountID string) []Receivable {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	var receivables []Receivable
	for _, receivable := range b.receivables {
		if receivable.AccountID == accountID {
			receivables = append(receivables, receivable)
		}
	}
	return receivables
}

// CloseAccount 在客户销户时结清未入账分期。
func (b *LateChargeBook) CloseAccount(accountID string, at time.Time) (Settlement, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	if b.closedAccounts[accountID] {
		return Settlement{}, ErrAccountClosed
	}

	settlement := Settlement{AccountID: accountID}
	for _, chargeID := range b.chargeOrder {
		charge := b.charges[chargeID]
		if charge == nil || charge.AccountID != accountID {
			continue
		}
		if charge.Status == ChargeExpired || charge.Status == ChargeCredited {
			continue
		}

		if bill, ok := b.bills[charge.BillID]; ok && bill.Paid {
			if charge.Status == ChargePending {
				b.issueCreditNoteLocked(charge)
				settlement.TotalCents += charge.AmountCents
				settlement.SettledCharges = append(settlement.SettledCharges, charge.ID)
			}
			continue
		}

		settledThisCharge := false
		for i := range charge.Installments {
			installment := &charge.Installments[i]
			if installment.Status == InstallmentPosted {
				continue
			}
			installment.Status = InstallmentPosted
			b.receivables = append(b.receivables, Receivable{
				ChargeID:    charge.ID,
				AccountID:   charge.AccountID,
				Period:      installment.Period,
				AmountCents: installment.AmountCents,
			})
			settlement.TotalCents += installment.AmountCents
			settledThisCharge = true
		}
		if settledThisCharge {
			charge.Status = ChargeConfirmed
			settlement.SettledCharges = append(settlement.SettledCharges, charge.ID)
		}
	}

	b.closedAccounts[accountID] = true
	return settlement, nil
}

type lateChargeSnapshot struct {
	Bills          []Bill            `json:"bills"`
	BillOrder      []string          `json:"bill_order"`
	Charges        []LateCharge      `json:"charges"`
	ChargeOrder    []string          `json:"charge_order"`
	Fingerprints   map[string]string `json:"fingerprints"`
	Receivables    []Receivable      `json:"receivables"`
	CreditNotes    []CreditNote      `json:"credit_notes"`
	ClosedAccounts []string          `json:"closed_accounts"`
	NextChargeID   uint64            `json:"next_charge_id"`
	NextCreditID   uint64            `json:"next_credit_id"`
}

// Snapshot 导出账单、补扣、指纹与分期。
func (b *LateChargeBook) Snapshot() ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.initLocked()

	snapshot := lateChargeSnapshot{
		BillOrder:    append([]string(nil), b.billOrder...),
		ChargeOrder:  append([]string(nil), b.chargeOrder...),
		Fingerprints: make(map[string]string, len(b.fingerprints)),
		Receivables:  append([]Receivable(nil), b.receivables...),
		NextChargeID: b.nextChargeID,
		NextCreditID: b.nextCreditID,
	}
	for _, billID := range b.billOrder {
		snapshot.Bills = append(snapshot.Bills, b.bills[billID])
	}
	for _, chargeID := range b.chargeOrder {
		charge := b.charges[chargeID]
		if charge == nil {
			continue
		}
		snapshot.Charges = append(snapshot.Charges, cloneCharge(charge))
	}
	for fingerprint, chargeID := range b.fingerprints {
		snapshot.Fingerprints[fingerprint] = chargeID
	}
	for _, chargeID := range b.chargeOrder {
		if note, ok := b.creditNotes[chargeID]; ok {
			snapshot.CreditNotes = append(snapshot.CreditNotes, note)
		}
	}
	for accountID, closed := range b.closedAccounts {
		if closed {
			snapshot.ClosedAccounts = append(snapshot.ClosedAccounts, accountID)
		}
	}

	return json.Marshal(snapshot)
}

// Restore 从快照恢复。
func (b *LateChargeBook) Restore(data []byte) error {
	var snapshot lateChargeSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}

	bills := make(map[string]Bill, len(snapshot.Bills))
	for _, bill := range snapshot.Bills {
		if bill.ID == "" {
			return ErrBadSnapshot
		}
		if _, exists := bills[bill.ID]; exists {
			return ErrBadSnapshot
		}
		bills[bill.ID] = bill
	}
	if len(snapshot.BillOrder) != len(bills) {
		return ErrBadSnapshot
	}
	for _, billID := range snapshot.BillOrder {
		if _, ok := bills[billID]; !ok {
			return ErrBadSnapshot
		}
	}

	charges := make(map[string]*LateCharge, len(snapshot.Charges))
	for i := range snapshot.Charges {
		charge := snapshot.Charges[i]
		if charge.ID == "" {
			return ErrBadSnapshot
		}
		if _, exists := charges[charge.ID]; exists {
			return ErrBadSnapshot
		}
		if _, ok := bills[charge.BillID]; !ok {
			return ErrBadSnapshot
		}
		charges[charge.ID] = &charge
	}
	if len(snapshot.ChargeOrder) != len(charges) {
		return ErrBadSnapshot
	}
	for _, chargeID := range snapshot.ChargeOrder {
		if _, ok := charges[chargeID]; !ok {
			return ErrBadSnapshot
		}
	}

	fingerprints := make(map[string]string, len(snapshot.Fingerprints))
	for fingerprint, chargeID := range snapshot.Fingerprints {
		if fingerprint == "" {
			return ErrBadSnapshot
		}
		if _, ok := charges[chargeID]; !ok {
			return ErrBadSnapshot
		}
		fingerprints[fingerprint] = chargeID
	}
	if len(fingerprints) == 0 && len(charges) > 0 {
		for _, chargeID := range snapshot.ChargeOrder {
			charge := charges[chargeID]
			if charge.Fingerprint == "" {
				return ErrBadSnapshot
			}
			fingerprints[charge.Fingerprint] = chargeID
		}
	}

	creditNotes := make(map[string]CreditNote, len(snapshot.CreditNotes))
	for _, note := range snapshot.CreditNotes {
		if _, ok := charges[note.ChargeID]; !ok {
			return ErrBadSnapshot
		}
		creditNotes[note.ChargeID] = note
	}

	closedAccounts := make(map[string]bool, len(snapshot.ClosedAccounts))
	for _, accountID := range snapshot.ClosedAccounts {
		closedAccounts[accountID] = true
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.bills = bills
	b.billOrder = append([]string(nil), snapshot.BillOrder...)
	b.charges = charges
	b.chargeOrder = append([]string(nil), snapshot.ChargeOrder...)
	b.fingerprints = fingerprints
	b.receivables = append([]Receivable(nil), snapshot.Receivables...)
	b.creditNotes = creditNotes
	b.closedAccounts = closedAccounts
	b.nextChargeID = snapshot.NextChargeID
	b.nextCreditID = snapshot.NextCreditID
	return nil
}

func (b *LateChargeBook) newChargeIDLocked() string {
	b.nextChargeID++
	return fmt.Sprintf("late-charge-%d", b.nextChargeID)
}

func (b *LateChargeBook) newCreditIDLocked() string {
	b.nextCreditID++
	return fmt.Sprintf("credit-note-%d", b.nextCreditID)
}

func cloneCharge(charge *LateCharge) LateCharge {
	if charge == nil {
		return LateCharge{}
	}
	result := *charge
	result.Installments = cloneInstallments(charge.Installments)
	return result
}

func cloneInstallments(installments []Installment) []Installment {
	if installments == nil {
		return nil
	}
	result := make([]Installment, len(installments))
	copy(result, installments)
	return result
}
