package task

import "errors"

var (
	// errNotImplemented 标记尚未补齐的入口。
	errNotImplemented = errors.New("not implemented")

	// ErrUnknownUsage 表示用量标识不存在。
	ErrUnknownUsage = errors.New("unknown usage")
	// ErrRateMissing 表示所需日期的汇率快照缺失。
	ErrRateMissing = errors.New("exchange rate missing")
	// ErrPeriodLocked 表示账期汇率已经锁定。
	ErrPeriodLocked = errors.New("period rate already locked")
	// ErrStageMismatch 表示当前阶段或币对不允许该操作。
	ErrStageMismatch = errors.New("usage stage does not allow this operation")
)

// Rate 是一条带来源与版本的汇率快照。
type Rate struct {
	Date    string
	From    string
	To      string
	Value   float64
	Source  string
	Version int
}

// FxSnapshot 维护多币种账单的三段汇率与用量折算。
type FxSnapshot struct {
	bookCurrency string
	billCurrency string
	rates        map[string]Rate
	locks        map[string]Rate
	usages       map[string]*usageLine
	order        []string
}

type usageLine struct {
	id        string
	period    string
	date      string
	from      string
	amount    float64
	booked    float64
	billed    float64
	state     string
	usageRate Rate
	lockRate  Rate
}

// NewFxLedger 创建以 bookCurrency 记账、以 billCurrency 出账的汇率账。
func NewFxLedger(bookCurrency, billCurrency string) *FxSnapshot {
	return &FxSnapshot{}
}

// PutRate 录入一条带来源与版本的汇率快照。
func (l *FxSnapshot) PutRate(rate Rate) error {
	return errNotImplemented
}

// RecordUsage 记录一条用量。
func (l *FxSnapshot) RecordUsage(id, period, date, from string, amount float64) error {
	return errNotImplemented
}

// ConvertAtUsageDate 按发生日汇率把用量折成记账币种。
func (l *FxSnapshot) ConvertAtUsageDate(id string) (float64, error) {
	return 0, errNotImplemented
}

// LockPeriodRate 锁定一个账期的账单币种汇率。
func (l *FxSnapshot) LockPeriodRate(period string, rate Rate) error {
	return errNotImplemented
}

// ConvertToBillCurrency 按账期锁定汇率把记账金额折成账单币种。
func (l *FxSnapshot) ConvertToBillCurrency(id string) (float64, error) {
	return 0, errNotImplemented
}

// ReverseRefund 按原交易汇率回冲一笔退款。
func (l *FxSnapshot) ReverseRefund(id string, amount float64) (float64, error) {
	return 0, errNotImplemented
}

// MarkPendingRate 把用量放回待定价状态。
func (l *FxSnapshot) MarkPendingRate(id string) error {
	return errNotImplemented
}

// ResolvePending 在补价后重新折算待定价用量。
func (l *FxSnapshot) ResolvePending(id string) (float64, error) {
	return 0, errNotImplemented
}

// UsageState 返回用量当前状态。
func (l *FxSnapshot) UsageState(id string) string {
	return ""
}

// RateOrigin 返回指定段汇率的来源与版本，段号从 1 开始。
func (l *FxSnapshot) RateOrigin(id string, stage int) (string, int, bool) {
	return "", 0, false
}

// PendingCount 返回待定价用量条数。
func (l *FxSnapshot) PendingCount() int {
	return 0
}

// BillTotal 返回指定账期已折账单币种的合计。
func (l *FxSnapshot) BillTotal(period string) float64 {
	return 0
}
