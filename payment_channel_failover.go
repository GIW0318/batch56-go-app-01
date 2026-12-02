package task

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

var (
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

	ErrPaymentNotFound    = errors.New("payment not found")
	ErrPaymentTerminal    = errors.New("payment is in terminal failed state")
	ErrChannelAlreadyUsed = errors.New("channel has already been used by this payment")
	ErrInvalidSuccessAt   = errors.New("success timestamp must be positive")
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
	PaymentFailed    = "failed"

	DuplicateReasonDualSuccess      = "dual_success"
	DuplicateReasonLateAfterClosure = "late_success_after_closure"

	maxChannelHealth = 100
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

// DuplicateRecord 是一笔重复支付的单独记账。
type DuplicateRecord struct {
	AttemptID string
	PaymentID string
	ChannelID string
	SuccessAt int64
	WinnerID  string
	Reason    string
}

// attemptNode 是尝试链上只增不删的一个节点；对外只暴露 Attempt 快照。
type attemptNode struct {
	attempt    Attempt
	outcome    string
	boundClass string
}

// successClaim 是一次成功信号（含关闭后迟到的成功通知）。
type successClaim struct {
	attemptID string
	channelID string
	successAt int64
	late      bool
}

// paymentRecord 聚合单笔支付的尝试链、切换位、裁决与重复账。
type paymentRecord struct {
	id           string
	chain        []*attemptNode
	failoverUsed bool
	terminalFail bool
	sequence     int

	claims     []successClaim
	claimByAtt map[string]successClaim

	duplicates []DuplicateRecord
	bookedDup  map[string]bool

	winner *Winner
}

// ChannelFailoverLedger 维护支付尝试链、渠道拒绝分类与唯一一次切换。
// 所有状态都在同一把 mu 下读写：切换判定、旧尝试关闭、新尝试创建与
// 成功归属/重复记账在同一临界区语义内完成。
type ChannelFailoverLedger struct {
	mu       sync.Mutex
	channels map[string]Channel
	payments map[string]*paymentRecord
	attempts map[string]*attemptNode
	idSeq    int
}

// NewChannelFailoverLedger 用渠道清单建立选路台账。
// 渠道标识重复、健康分越界（[0,100]）或费率为负时建台账失败。
func NewChannelFailoverLedger(channels []Channel) (*ChannelFailoverLedger, error) {
	ledger := &ChannelFailoverLedger{
		channels: map[string]Channel{},
		payments: map[string]*paymentRecord{},
		attempts: map[string]*attemptNode{},
	}
	seen := make(map[string]struct{}, len(channels))
	for _, channel := range channels {
		if channel.ChannelID == "" {
			return nil, fmt.Errorf("%w: empty channel id", ErrInvalidChannel)
		}
		if _, duplicated := seen[channel.ChannelID]; duplicated {
			return nil, fmt.Errorf("%w: %s", ErrDuplicateChannel, channel.ChannelID)
		}
		seen[channel.ChannelID] = struct{}{}
		if channel.Health < 0 || channel.Health > maxChannelHealth {
			return nil, fmt.Errorf("%w: channel %s health %d out of range [0,%d]",
				ErrInvalidChannel, channel.ChannelID, channel.Health, maxChannelHealth)
		}
		if channel.FeeBps < 0 {
			return nil, fmt.Errorf("%w: channel %s fee %d bps is negative",
				ErrInvalidChannel, channel.ChannelID, channel.FeeBps)
		}
		ledger.channels[channel.ChannelID] = channel
	}
	return ledger, nil
}

// RankChannels 按健康分降序、费率升序与渠道标识字典序返回可选渠道。
// 排序基于当前健康分实时计算，不依赖渠道登记顺序。
func (l *ChannelFailoverLedger) RankChannels(paymentID string) []Channel {
	l.mu.Lock()
	defer l.mu.Unlock()
	ranked := l.rankedChannelsLocked()
	result := make([]Channel, len(ranked))
	copy(result, ranked)
	return result
}

// BeginAttempt 为支付单创建并发送一次尝试。
// 空支付单号、未知渠道、支付单已终态、存在在途尝试或渠道已在本单使用时拒绝。
func (l *ChannelFailoverLedger) BeginAttempt(paymentID, channelID string) (Attempt, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if paymentID == "" {
		return Attempt{}, ErrInvalidPayment
	}
	if channelID == "" {
		return Attempt{}, fmt.Errorf("%w: empty channel id", ErrUnknownChannel)
	}
	if _, ok := l.channels[channelID]; !ok {
		return Attempt{}, fmt.Errorf("%w: %s", ErrUnknownChannel, channelID)
	}

	payment, ok := l.payments[paymentID]
	if !ok {
		payment = newPaymentRecord(paymentID)
		l.payments[paymentID] = payment
	}
	if payment.terminalFail {
		return Attempt{}, fmt.Errorf("%w: payment %s", ErrPaymentTerminal, paymentID)
	}
	if paymentHasInFlightLocked(payment) {
		return Attempt{}, fmt.Errorf("%w: payment %s", ErrAttemptOpen, paymentID)
	}
	if payment.winner != nil {
		return Attempt{}, fmt.Errorf("%w: payment %s already attributed", ErrPaymentTerminal, paymentID)
	}

	node, err := l.createAttemptLocked(payment, channelID)
	if err != nil {
		return Attempt{}, err
	}
	return node.attempt, nil
}

// ClassifyRejection 把渠道拒绝信号分为明确失败、结果未知与查询确认未受理；
// 可重试失败单独归类，供切换门禁使用。查询确认优先于超时信号。
func (l *ChannelFailoverLedger) ClassifyRejection(r Rejection) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if r.ChannelID == "" {
		return "", fmt.Errorf("%w: empty channel id", ErrUnknownChannel)
	}
	if _, ok := l.channels[r.ChannelID]; !ok {
		return "", fmt.Errorf("%w: %s", ErrUnknownChannel, r.ChannelID)
	}
	if strings.TrimSpace(r.Code) == "" {
		return "", fmt.Errorf("%w: empty rejection code for channel %s", ErrInvalidRejection, r.ChannelID)
	}

	// 主动查询已确认未受理：证据强于超时，优先归类为 not_accepted。
	if r.QueryConfirmed {
		return ClassNotAccepted, nil
	}

	switch normalizeCode(r.Code) {
	case "declined", "rejected", "explicit", "card_declined", "issuer_declined",
		"do_not_honor", "insufficient_funds", "invalid_card", "expired_card",
		"lost_card", "stolen_card", "fraud", "pickup_card":
		return ClassExplicit, nil
	case "network_busy", "busy", "network_error", "connection_reset", "connection_refused",
		"try_again", "retryable", "temporarily_unavailable", "service_unavailable",
		"rate_limited", "too_many_requests", "internal_error", "502", "503", "504":
		return ClassRetryable, nil
	case "timeout", "timed_out", "read_timeout", "gateway_timeout", "upstream_timeout",
		"deadline_exceeded":
		return ClassUnknown, nil
	default:
		// 无法确认结果的信号一律按结果未知处理，不得当作明确失败放行切换。
		return ClassUnknown, nil
	}
}

// BlockParallel 报告支付单是否仍有未关闭（open/unknown）的尝试。
func (l *ChannelFailoverLedger) BlockParallel(paymentID string) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	payment, err := l.paymentLocked(paymentID)
	if err != nil {
		return false, err
	}
	return paymentHasInFlightLocked(payment), nil
}

// FailoverOnce 执行同一支付单唯一一次切换：校验分类门禁与切换位后，
// 在同一把锁内关闭旧尝试、按实时选路创建下一渠道新尝试。
// 结果未知/可重试失败拒绝切换且原尝试保持开放；并发切换只有一次成功。
func (l *ChannelFailoverLedger) FailoverOnce(paymentID, fromAttemptID, class string) (Attempt, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if paymentID == "" {
		return Attempt{}, ErrInvalidPayment
	}
	if fromAttemptID == "" {
		return Attempt{}, fmt.Errorf("%w: empty attempt id", ErrAttemptUnknown)
	}
	payment, ok := l.payments[paymentID]
	if !ok {
		return Attempt{}, fmt.Errorf("%w: %s", ErrPaymentNotFound, paymentID)
	}

	// 同一支付单最多切换一次；并发切换在锁内串行后只有第一个能越过此位。
	if payment.failoverUsed {
		return Attempt{}, fmt.Errorf("%w: payment %s", ErrFailoverExhausted, paymentID)
	}

	// 切换门禁：只有明确失败或查询确认未受理允许切换。
	switch class {
	case ClassExplicit, ClassNotAccepted:
	case ClassUnknown, ClassRetryable:
		return Attempt{}, fmt.Errorf("%w: class=%s", ErrSwitchNotAllowed, class)
	default:
		return Attempt{}, fmt.Errorf("%w: %q", ErrInvalidClass, class)
	}

	from, ok := l.attempts[fromAttemptID]
	if !ok || from.attempt.PaymentID != paymentID {
		return Attempt{}, fmt.Errorf("%w: %s", ErrAttemptUnknown, fromAttemptID)
	}
	if !attemptInFlight(from) {
		return Attempt{}, fmt.Errorf("%w: attempt %s state=%s",
			ErrAttemptNotOpen, fromAttemptID, from.attempt.State)
	}

	// 按当前健康/费率/标识实时选路，排除本单已用过的渠道；
	// 选中的渠道随即钉在新尝试上，之后健康分变化不回退本次选择。
	usedChannels := make(map[string]bool, len(payment.chain))
	for _, node := range payment.chain {
		usedChannels[node.attempt.ChannelID] = true
	}
	nextChannelID := ""
	for _, channel := range l.rankedChannelsLocked() {
		if !usedChannels[channel.ChannelID] {
			nextChannelID = channel.ChannelID
			break
		}
	}
	if nextChannelID == "" {
		return Attempt{}, fmt.Errorf("%w: payment %s", ErrNoBackupChannel, paymentID)
	}

	// 同一次临界区提交：先关闭旧尝试并把分类落回链条，再创建新尝试。
	// 锁保证中间状态对外不可见，任意时刻至多一条在途尝试。
	from.attempt.State = AttemptClosed
	from.boundClass = class
	payment.failoverUsed = true

	next, err := l.createAttemptLocked(payment, nextChannelID)
	if err != nil {
		return Attempt{}, err
	}
	return next.attempt, nil
}

// RecordOutcome 登记某次尝试的结果。
// success 要求成功时刻为正且同一尝试只记一次；unknown 保留在途；failed 关闭尝试。
// 已关闭/已失败尝试上的迟到成功通知不就地改写链条，而是登记为成功主张，
// 进入双成功裁决与重复支付记账流程。
func (l *ChannelFailoverLedger) RecordOutcome(attemptID, outcome string, at int64) (Attempt, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	node, ok := l.attempts[attemptID]
	if !ok {
		return Attempt{}, fmt.Errorf("%w: %s", ErrAttemptUnknown, attemptID)
	}
	switch outcome {
	case OutcomeSuccess, OutcomeFailed, OutcomeUnknown:
	default:
		return Attempt{}, fmt.Errorf("%w: outcome=%q", ErrInvalidOutcome, outcome)
	}
	if outcome == OutcomeSuccess && at <= 0 {
		return Attempt{}, fmt.Errorf("%w: attempt %s at=%d", ErrInvalidSuccessAt, attemptID, at)
	}

	payment := l.payments[node.attempt.PaymentID]

	switch node.attempt.State {
	case AttemptSucceeded:
		// 同一尝试的成功只记录一次，后续通知不得改写。
		return Attempt{}, fmt.Errorf("%w: attempt %s", ErrAttemptSettled, attemptID)
	case AttemptClosed, AttemptFailed:
		// 链条节点的关闭/失败状态不可被后来的通知就地覆盖。
		if outcome == OutcomeSuccess && payment != nil && !payment.terminalFail {
			l.registerLateSuccessLocked(payment, node, at)
		}
		return node.attempt, nil
	default: // open 或 unknown：允许结果推进
		switch outcome {
		case OutcomeSuccess:
			node.attempt.State = AttemptSucceeded
			node.attempt.SuccessAt = at
			node.outcome = OutcomeSuccess
			l.addSuccessClaimLocked(payment, node, at, false)
		case OutcomeFailed:
			node.attempt.State = AttemptFailed
			node.outcome = OutcomeFailed
			l.markTerminalIfExhaustedLocked(payment)
		case OutcomeUnknown:
			node.attempt.State = AttemptUnknown
			node.outcome = OutcomeUnknown
		}
		return node.attempt, nil
	}
}

// ResolveWinner 只按成功时刻最早者归属支付。
// 首次裁决锁定归属；此后即使收到更早/更晚的迟到成功，也不改写已归属尝试与
// 退款对象，只把另一笔登记为重复支付。两个渠道都成功时，晚到的一笔单独记账。
func (l *ChannelFailoverLedger) ResolveWinner(paymentID string) (Winner, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	payment, err := l.paymentLocked(paymentID)
	if err != nil {
		return Winner{}, err
	}
	if len(payment.claims) == 0 {
		return Winner{}, fmt.Errorf("%w: payment %s", ErrNoSuccessfulAttempt, paymentID)
	}

	candidates := append([]successClaim(nil), payment.claims...)
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].successAt != candidates[j].successAt {
			return candidates[i].successAt < candidates[j].successAt
		}
		return l.sequenceOfAttemptLocked(candidates[i].attemptID) <
			l.sequenceOfAttemptLocked(candidates[j].attemptID)
	})

	if payment.winner == nil {
		winnerClaim := candidates[0]
		payment.winner = &Winner{
			PaymentID: payment.id,
			AttemptID: winnerClaim.attemptID,
			ChannelID: winnerClaim.channelID,
		}
		for _, duplicate := range candidates[1:] {
			node := l.attempts[duplicate.attemptID]
			l.bookDuplicateLocked(payment, node, duplicate.successAt,
				payment.winner.AttemptID, DuplicateReasonDualSuccess)
		}
	} else {
		// 归属已锁定：为裁决后才出现的新成功主张补记重复账，绝不改归属。
		for _, claim := range candidates {
			if claim.attemptID == payment.winner.AttemptID || payment.bookedDup[claim.attemptID] {
				continue
			}
			node := l.attempts[claim.attemptID]
			reason := DuplicateReasonDualSuccess
			if claim.late {
				reason = DuplicateReasonLateAfterClosure
			}
			l.bookDuplicateLocked(payment, node, claim.successAt, payment.winner.AttemptID, reason)
		}
	}

	winner := *payment.winner
	if len(payment.duplicates) > 0 {
		winner.DuplicateAttemptID = payment.duplicates[len(payment.duplicates)-1].AttemptID
	}
	return winner, nil
}

// AuditAttempts 按尝试序号返回完整且只增不删的尝试链快照。
func (l *ChannelFailoverLedger) AuditAttempts(paymentID string) []Attempt {
	l.mu.Lock()
	defer l.mu.Unlock()

	payment, ok := l.payments[paymentID]
	if !ok {
		return []Attempt{}
	}
	chain := make([]Attempt, 0, len(payment.chain))
	for _, node := range payment.chain {
		chain = append(chain, node.attempt)
	}
	return chain
}

// PaymentState 区分在途、已成功与重复支付；主备均明确拒绝时为失败终态。
// 未知支付单查询报错。
func (l *ChannelFailoverLedger) PaymentState(paymentID string) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	payment, err := l.paymentLocked(paymentID)
	if err != nil {
		return "", err
	}
	if payment.terminalFail {
		return PaymentFailed, nil
	}
	if paymentHasInFlightLocked(payment) {
		return PaymentPending, nil
	}
	if len(payment.duplicates) > 0 || len(payment.claims) >= 2 {
		return PaymentDuplicate, nil
	}
	if payment.winner != nil || len(payment.claims) == 1 {
		return PaymentSucceeded, nil
	}
	return PaymentPending, nil
}

// Attempt 返回指定尝试的当前快照。
func (l *ChannelFailoverLedger) Attempt(attemptID string) (Attempt, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	node, ok := l.attempts[attemptID]
	if !ok {
		return Attempt{}, fmt.Errorf("%w: %s", ErrAttemptUnknown, attemptID)
	}
	return node.attempt, nil
}

// ChannelHealth 返回渠道当前健康分；渠道登记后健康分变化时反映最新值。
func (l *ChannelFailoverLedger) ChannelHealth(channelID string) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	channel, ok := l.channels[channelID]
	if !ok {
		return 0, fmt.Errorf("%w: %s", ErrUnknownChannel, channelID)
	}
	return channel.Health, nil
}

func newPaymentRecord(paymentID string) *paymentRecord {
	return &paymentRecord{
		id:         paymentID,
		claimByAtt: map[string]successClaim{},
		bookedDup:  map[string]bool{},
	}
}

func (l *ChannelFailoverLedger) paymentLocked(paymentID string) (*paymentRecord, error) {
	if paymentID == "" {
		return nil, ErrInvalidPayment
	}
	payment, ok := l.payments[paymentID]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrPaymentNotFound, paymentID)
	}
	return payment, nil
}

// rankedChannelsLocked 返回按选路规则排序的渠道副本；调用方须持有 mu。
func (l *ChannelFailoverLedger) rankedChannelsLocked() []Channel {
	ranked := make([]Channel, 0, len(l.channels))
	for _, channel := range l.channels {
		ranked = append(ranked, channel)
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		left, right := ranked[i], ranked[j]
		if left.Health != right.Health {
			return left.Health > right.Health
		}
		if left.FeeBps != right.FeeBps {
			return left.FeeBps < right.FeeBps
		}
		return left.ChannelID < right.ChannelID
	})
	return ranked
}

// createAttemptLocked 在同一临界区内追加一个新尝试节点；调用方须持有 mu。
func (l *ChannelFailoverLedger) createAttemptLocked(payment *paymentRecord, channelID string) (*attemptNode, error) {
	channel, ok := l.channels[channelID]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnknownChannel, channelID)
	}
	for _, node := range payment.chain {
		if node.attempt.ChannelID == channelID {
			return nil, fmt.Errorf("%w: payment %s channel %s",
				ErrChannelAlreadyUsed, payment.id, channelID)
		}
	}

	l.idSeq++
	payment.sequence++
	node := &attemptNode{
		attempt: Attempt{
			AttemptID: fmt.Sprintf("att-%d", l.idSeq),
			PaymentID: payment.id,
			ChannelID: channel.ChannelID,
			Sequence:  payment.sequence,
			State:     AttemptOpen,
		},
	}
	payment.chain = append(payment.chain, node)
	l.attempts[node.attempt.AttemptID] = node
	return node, nil
}

func attemptInFlight(node *attemptNode) bool {
	return node.attempt.State == AttemptOpen || node.attempt.State == AttemptUnknown
}

func paymentHasInFlightLocked(payment *paymentRecord) bool {
	for _, node := range payment.chain {
		if attemptInFlight(node) {
			return true
		}
	}
	return false
}

// markTerminalIfExhaustedLocked 处理主备两条尝试都以拒绝收尾的失败终态。
// 唯一一次切换后链条至多两条：旧尝试以允许切换的拒绝类关闭，新尝试登记 failed。
func (l *ChannelFailoverLedger) markTerminalIfExhaustedLocked(payment *paymentRecord) {
	if !payment.failoverUsed || len(payment.chain) < 2 {
		return
	}
	last := payment.chain[len(payment.chain)-1]
	if last.attempt.State == AttemptFailed {
		payment.terminalFail = true
	}
}

func (l *ChannelFailoverLedger) addSuccessClaimLocked(payment *paymentRecord, node *attemptNode, at int64, late bool) {
	if _, exists := payment.claimByAtt[node.attempt.AttemptID]; exists {
		return
	}
	claim := successClaim{
		attemptID: node.attempt.AttemptID,
		channelID: node.attempt.ChannelID,
		successAt: at,
		late:      late,
	}
	payment.claimByAtt[claim.attemptID] = claim
	payment.claims = append(payment.claims, claim)
}

// registerLateSuccessLocked 登记关闭/失败尝试上的迟到成功；若归属已锁定，
// 立即把该笔记入重复账，不触碰已归属尝试。
func (l *ChannelFailoverLedger) registerLateSuccessLocked(payment *paymentRecord, node *attemptNode, at int64) {
	if _, exists := payment.claimByAtt[node.attempt.AttemptID]; exists {
		return
	}
	l.addSuccessClaimLocked(payment, node, at, true)
	if payment.winner != nil {
		l.bookDuplicateLocked(payment, node, at, payment.winner.AttemptID,
			DuplicateReasonLateAfterClosure)
	}
}

func (l *ChannelFailoverLedger) bookDuplicateLocked(payment *paymentRecord, node *attemptNode, at int64, winnerID, reason string) {
	if payment.bookedDup[node.attempt.AttemptID] {
		return
	}
	payment.bookedDup[node.attempt.AttemptID] = true
	payment.duplicates = append(payment.duplicates, DuplicateRecord{
		AttemptID: node.attempt.AttemptID,
		PaymentID: payment.id,
		ChannelID: node.attempt.ChannelID,
		SuccessAt: at,
		WinnerID:  winnerID,
		Reason:    reason,
	})
}

func (l *ChannelFailoverLedger) sequenceOfAttemptLocked(attemptID string) int {
	if node, ok := l.attempts[attemptID]; ok {
		return node.attempt.Sequence
	}
	return 0
}

func normalizeCode(code string) string {
	return strings.ToLower(strings.TrimSpace(code))
}
