package task

import (
	"errors"
	"sync"
)

var (
	// ErrUnknownUsage 表示用量标识不存在。
	ErrUnknownUsage = errors.New("unknown usage")
	// ErrRateMissing 表示所需日期的汇率快照缺失。
	ErrRateMissing = errors.New("exchange rate missing")
	// ErrPeriodLocked 表示账期汇率已经锁定。
	ErrPeriodLocked = errors.New("period rate already locked")
	// ErrStageMismatch 表示当前阶段或币对不允许该操作。
	ErrStageMismatch = errors.New("usage stage does not allow this operation")
)

// 用量状态取值。
const (
	stateRecorded  = "recorded"
	statePending   = "pending"
	stateConverted = "converted"
	stateLocked    = "locked"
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
// 三段汇率分别记账：发生日折算汇率、账期锁定汇率、退款回冲
// 复用发生日汇率，任何重算都整段一致，不允许跨段混用。
type FxSnapshot struct {
	mu           sync.Mutex
	bookCurrency string
	billCurrency string
	rates        map[string]Rate
	locks        map[string]Rate
	usages       map[string]*usageLine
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

// rateKey 以日期、来源币种与目标币种定位一条汇率快照。
func rateKey(date, from, to string) string {
	return date + "|" + from + "|" + to
}

// NewFxLedger 创建以 bookCurrency 记账、以 billCurrency 出账的汇率账。
func NewFxLedger(bookCurrency, billCurrency string) *FxSnapshot {
	return &FxSnapshot{
		bookCurrency: bookCurrency,
		billCurrency: billCurrency,
		rates:        make(map[string]Rate),
		locks:        make(map[string]Rate),
		usages:       make(map[string]*usageLine),
	}
}

// PutRate 录入一条带来源与版本的汇率快照。
// 同一键上低版本覆盖高版本被拒绝；账期锁定汇率存放在独立的
// 只读台账中，这里的后续更新无法覆盖已锁定的汇率。
func (l *FxSnapshot) PutRate(rate Rate) error {
	if rate.Date == "" || rate.From == "" || rate.To == "" || rate.Value <= 0 {
		return ErrStageMismatch
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	key := rateKey(rate.Date, rate.From, rate.To)
	if existing, ok := l.rates[key]; ok && rate.Version < existing.Version {
		return ErrStageMismatch
	}
	l.rates[key] = rate
	return nil
}

// RecordUsage 记录一条用量。
func (l *FxSnapshot) RecordUsage(id, period, date, from string, amount float64) error {
	if id == "" || period == "" || date == "" || from == "" || amount <= 0 {
		return ErrStageMismatch
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.usages[id]; ok {
		return ErrStageMismatch
	}
	l.usages[id] = &usageLine{
		id:     id,
		period: period,
		date:   date,
		from:   from,
		amount: amount,
		state:  stateRecorded,
	}
	return nil
}

// usageDateRate 取发生日当天的汇率快照，不借用相邻日期的汇率。
func (l *FxSnapshot) usageDateRate(u *usageLine) (Rate, bool) {
	if u.from == l.bookCurrency {
		return Rate{
			Date:    u.date,
			From:    u.from,
			To:      l.bookCurrency,
			Value:   1,
			Source:  "identity",
			Version: 0,
		}, true
	}
	rate, ok := l.rates[rateKey(u.date, u.from, l.bookCurrency)]
	return rate, ok
}

// convertAtUsageDateLocked 在临界区内完成发生日折算，调用方须持锁。
func (l *FxSnapshot) convertAtUsageDateLocked(u *usageLine) (float64, error) {
	rate, ok := l.usageDateRate(u)
	if !ok {
		u.state = statePending
		return 0, ErrRateMissing
	}
	u.booked = u.amount * rate.Value
	u.usageRate = rate
	u.state = stateConverted
	return u.booked, nil
}

// ConvertAtUsageDate 按发生日汇率把用量折成记账币种。
// 重复折算幂等，直接返回首次折算的记账金额与来源版本。
func (l *FxSnapshot) ConvertAtUsageDate(id string) (float64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	u, ok := l.usages[id]
	if !ok {
		return 0, ErrUnknownUsage
	}
	if u.state == stateConverted || u.state == stateLocked {
		return u.booked, nil
	}
	return l.convertAtUsageDateLocked(u)
}

// LockPeriodRate 锁定一个账期的账单币种汇率。
// 只接受记账币种到账单币种的币对；同一账期重复锁定相同汇率幂等，
// 锁定不同汇率返回 ErrPeriodLocked，锁定后汇率只读。
func (l *FxSnapshot) LockPeriodRate(period string, rate Rate) error {
	if rate.From != l.bookCurrency || rate.To != l.billCurrency {
		return ErrStageMismatch
	}
	if rate.Value <= 0 {
		return ErrStageMismatch
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if locked, ok := l.locks[period]; ok {
		if locked == rate {
			return nil
		}
		return ErrPeriodLocked
	}
	l.locks[period] = rate
	return nil
}

// ConvertToBillCurrency 按账期锁定汇率把记账金额折成账单币种。
// 只作用于账单币种金额，不改变记账币种台账；重复折算幂等。
func (l *FxSnapshot) ConvertToBillCurrency(id string) (float64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	u, ok := l.usages[id]
	if !ok {
		return 0, ErrUnknownUsage
	}
	if u.state == stateLocked {
		return u.billed, nil
	}
	if u.state != stateConverted {
		return 0, ErrStageMismatch
	}
	lock, ok := l.locks[u.period]
	if !ok {
		return 0, ErrRateMissing
	}
	u.billed = u.booked * lock.Value
	u.lockRate = lock
	u.state = stateLocked
	return u.billed, nil
}

// ReverseRefund 按原交易汇率回冲一笔退款。
// 始终使用发生日折算时记住的汇率来源与版本，后续新增或更新的
// 汇率以及账期锁定汇率都不参与退款计算。
func (l *FxSnapshot) ReverseRefund(id string, amount float64) (float64, error) {
	if amount <= 0 {
		return 0, ErrStageMismatch
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	u, ok := l.usages[id]
	if !ok {
		return 0, ErrUnknownUsage
	}
	if u.state != stateConverted && u.state != stateLocked {
		return 0, ErrStageMismatch
	}
	return amount * u.usageRate.Value, nil
}

// MarkPendingRate 把用量放回待定价状态。
func (l *FxSnapshot) MarkPendingRate(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	u, ok := l.usages[id]
	if !ok {
		return ErrUnknownUsage
	}
	if u.state == stateLocked {
		return ErrStageMismatch
	}
	u.state = statePending
	u.booked = 0
	u.usageRate = Rate{}
	return nil
}

// ResolvePending 在补价后重新折算待定价用量。
// 仍以原发生日为准取汇率，不采用补价当天的汇率。
func (l *FxSnapshot) ResolvePending(id string) (float64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	u, ok := l.usages[id]
	if !ok {
		return 0, ErrUnknownUsage
	}
	if u.state != statePending {
		return 0, ErrStageMismatch
	}
	return l.convertAtUsageDateLocked(u)
}

// UsageState 返回用量当前状态。
func (l *FxSnapshot) UsageState(id string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	u, ok := l.usages[id]
	if !ok {
		return ""
	}
	return u.state
}

// RateOrigin 返回指定段汇率的来源与版本，段号从 1 开始。
// 第一段为发生日折算汇率，第二段为账期锁定汇率，未发生的段返回 false。
func (l *FxSnapshot) RateOrigin(id string, stage int) (string, int, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	u, ok := l.usages[id]
	if !ok {
		return "", 0, false
	}
	switch stage {
	case 1:
		if u.state == stateConverted || u.state == stateLocked {
			return u.usageRate.Source, u.usageRate.Version, true
		}
	case 2:
		if u.state == stateLocked {
			return u.lockRate.Source, u.lockRate.Version, true
		}
	}
	return "", 0, false
}

// PendingCount 返回待定价用量条数。
func (l *FxSnapshot) PendingCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	count := 0
	for _, u := range l.usages {
		if u.state == statePending {
			count++
		}
	}
	return count
}

// BillTotal 返回指定账期已折账单币种的合计。
func (l *FxSnapshot) BillTotal(period string) float64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	total := 0.0
	for _, u := range l.usages {
		if u.period == period && u.state == stateLocked {
			total += u.billed
		}
	}
	return total
}
