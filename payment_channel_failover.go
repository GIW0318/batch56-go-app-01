package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidChannel      = errors.New("channel is invalid")
	ErrDuplicateChannel    = errors.New("duplicate channel id")
	ErrUnknownChannel      = errors.New("channel not found")
	ErrInvalidPayment      = errors.New("payment id is required")
	ErrAttemptOpen         = errors.New("an attempt is already open")
	ErrInvalidOutcome      = errors.New("outcome is invalid")
	ErrAttemptUnknown      = errors.New("attempt not found")
	ErrAttemptNotOpen      = errors.New("attempt is not open")
	ErrAttemptSettled      = errors.New("attempt already settled")
	ErrSwitchNotAllowed    = errors.New("switch is not allowed for this rejection")
	ErrFailoverExhausted   = errors.New("failover already used for this payment")
	ErrNoBackupChannel     = errors.New("no backup channel available")
	ErrNoSuccessfulAttempt = errors.New("payment has no successful attempt")
	ErrInvalidRejection    = errors.New("rejection is invalid")
	ErrInvalidClass        = errors.New("rejection class is invalid")
)

const (
	AttemptOpen      = "open"
	AttemptSucceeded = "succeeded"
	AttemptFailed    = "failed"
	AttemptUnknown   = "unknown"
	AttemptClosed    = "closed"

	ClassExplicit    = "explicit_failure"
	ClassUnknown     = "unknown"
	ClassNotAccepted = "not_accepted"
	ClassRetryable   = "retryable"

	OutcomeSuccess = "success"
	OutcomeFailed  = "failed"
	OutcomeUnknown = "unknown"

	PaymentPending   = "pending"
	PaymentSucceeded = "succeeded"
	PaymentDuplicate = "duplicate"
)

// Channel 是参与支付选路的渠道及其健康分与费率。
type Channel struct {
	ChannelID string
	Health    int
	FeeBps    int
}

// Attempt 是一次支付尝试。
type Attempt struct {
	AttemptID string
	PaymentID string
	ChannelID string
	Sequence  int
	State     string
	SuccessAt int64
}

// Rejection 是渠道对一次尝试的拒绝信号。
type Rejection struct {
	ChannelID      string
	Code           string
	QueryConfirmed bool
}

// Winner 是支付归属裁决结果。
type Winner struct {
	PaymentID          string
	AttemptID          string
	ChannelID          string
	DuplicateAttemptID string
}

// ChannelFailoverLedger 维护支付尝试链、渠道拒绝分类与唯一一次切换。
type ChannelFailoverLedger struct {
	mu sync.Mutex
}

// NewChannelFailoverLedger 用渠道清单建立选路台账。
func NewChannelFailoverLedger(channels []Channel) (*ChannelFailoverLedger, error) {
	return &ChannelFailoverLedger{}, nil
}

// RankChannels 按健康分降序、费率升序与渠道标识给出可选渠道。
func (l *ChannelFailoverLedger) RankChannels(paymentID string) []Channel {
	return nil
}

// BeginAttempt 为支付单创建并发送一次尝试。
func (l *ChannelFailoverLedger) BeginAttempt(paymentID, channelID string) (Attempt, error) {
	return Attempt{}, errNotImplemented
}

// ClassifyRejection 区分明确失败、结果未知与查询确认未受理。
func (l *ChannelFailoverLedger) ClassifyRejection(r Rejection) (string, error) {
	return "", errNotImplemented
}

// BlockParallel 报告支付单是否还有未关闭的尝试。
func (l *ChannelFailoverLedger) BlockParallel(paymentID string) (bool, error) {
	return false, errNotImplemented
}

// FailoverOnce 执行唯一一次切换，关闭旧尝试并开启新尝试。
func (l *ChannelFailoverLedger) FailoverOnce(paymentID, fromAttemptID, class string) (Attempt, error) {
	return Attempt{}, errNotImplemented
}

// RecordOutcome 登记某次尝试的结果与成功时刻。
func (l *ChannelFailoverLedger) RecordOutcome(attemptID, outcome string, at int64) (Attempt, error) {
	return Attempt{}, errNotImplemented
}

// ResolveWinner 按成功时刻最早者裁决支付归属。
func (l *ChannelFailoverLedger) ResolveWinner(paymentID string) (Winner, error) {
	return Winner{}, errNotImplemented
}

// AuditAttempts 返回支付单的尝试链。
func (l *ChannelFailoverLedger) AuditAttempts(paymentID string) []Attempt {
	return nil
}

// PaymentState 返回支付单当前状态。
func (l *ChannelFailoverLedger) PaymentState(paymentID string) (string, error) {
	return "", errNotImplemented
}

// Attempt 返回指定尝试的当前信息。
func (l *ChannelFailoverLedger) Attempt(attemptID string) (Attempt, error) {
	return Attempt{}, errNotImplemented
}

// ChannelHealth 返回渠道当前健康分。
func (l *ChannelFailoverLedger) ChannelHealth(channelID string) (int, error) {
	return 0, errNotImplemented
}
