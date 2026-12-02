package task

import (
	"errors"
	"fmt"
	"strings"
	"sync"
)

var (
	ErrInvalidConfig          = errors.New("invalid reconciler config")
	ErrInvalidRefund          = errors.New("invalid refund id")
	ErrInvalidAmount          = errors.New("invalid refund amount")
	ErrRefundExists           = errors.New("refund already exists")
	ErrRefundNotFound         = errors.New("refund not found")
	ErrAttemptNotFound        = errors.New("refund attempt not found")
	ErrAttemptState           = errors.New("refund attempt state does not allow the operation")
	ErrAttemptSettled         = errors.New("refund attempt already settled")
	ErrUnknownChannelCode     = errors.New("unknown channel failure code")
	ErrInvalidTerminal        = errors.New("invalid channel terminal state")
	ErrUnknownResultMustQuery = errors.New("unknown result must be queried before any retry")
	ErrAttemptsExhausted      = errors.New("refund attempts exhausted")
	ErrRefundSettled          = errors.New("refund already settled")
	ErrManualRequired         = errors.New("refund is waiting for manual takeover")
	ErrTerminalUnknown        = errors.New("channel terminal state not recorded")
	ErrInvalidReason          = errors.New("invalid manual reason")
	ErrAmountExceeded         = errors.New("cumulative refund amount exceeds the original refund amount")
)

// Failure classes returned by ClassifyFailure.
const (
	ClassRetryable = "retryable"
	ClassPermanent = "permanent"
	ClassUnknown   = "unknown"
)

// Refund states.
const (
	RefundExecuting = "executing"
	RefundSucceeded = "succeeded"
	RefundFailed    = "failed"
	RefundManual    = "manual"
)

// Attempt states.
const (
	AttemptInitiated        = "initiated"
	AttemptUnknownResult    = "unknown_result"
	AttemptFailedRetryable  = "failed_retryable"
	AttemptFailedPermanent  = "failed_permanent"
	AttemptConfirmedSuccess = "confirmed_success"
	AttemptConfirmedFailed  = "confirmed_failed"
)

// Channel terminal states.
const (
	TerminalSuccess = "success"
	TerminalFailed  = "failed"
)

// channelCodeClasses is the fixed channel-code classification table.
// Timeout and connection resets are result-unknown: the local call missing
// an answer does not prove the channel side failed.
var channelCodeClasses = map[string]string{
	"rate_limited":     ClassRetryable,
	"channel_busy":     ClassRetryable,
	"network_error":    ClassRetryable,
	"account_closed":   ClassPermanent,
	"invalid_request":  ClassPermanent,
	"timeout":          ClassUnknown,
	"connection_reset": ClassUnknown,
}

// RefundOrder is one refund request moving through the retry ladder.
type RefundOrder struct {
	RefundID        string
	OrderID         string
	Channel         string
	Amount          int64
	State           string
	ManualReason    string
	ChannelTerminal string
	AttemptCount    int
}

// RefundAttempt is one execution attempt of one refund order.
type RefundAttempt struct {
	AttemptID      string
	RefundID       string
	Seq            int
	State          string
	ChannelCode    string
	Classification string
	CreatedAt      int64
	SettledAt      int64
	NextRetryAt    int64
}

// AttemptCap reports how many attempts a refund has used.
type AttemptCap struct {
	RefundID  string
	Used      int
	Max       int
	Exhausted bool
}

// RetryPlan is the next attempt scheduled for one retryable failure.
type RetryPlan struct {
	RefundID    string
	AttemptID   string
	Seq         int
	ScheduledAt int64
	Delay       int64
}

// Discrepancy records one place where the channel terminal state overrode a local record.
type Discrepancy struct {
	AttemptID    string
	LocalState   string
	ChannelState string
	Reason       string
}

// ReconcileResult is the channel terminal state of one refund and the recorded divergences.
type ReconcileResult struct {
	RefundID      string
	Terminal      string
	Discrepancies []Discrepancy
}

// refundState is the mutable internal state of one refund order.
type refundState struct {
	order          RefundOrder
	attempts       []*RefundAttempt
	discrepancies  []Discrepancy
	exhausted      bool
	settledAmount  int64
	restoredAmount int64
}

// RefundRetryReconciler classifies refund failures and drives the retry ladder.
type RefundRetryReconciler struct {
	maxAttempts int
	backoff     []int64

	mu       sync.Mutex
	refunds  map[string]*refundState
	orderSeq []string
}

// NewRefundRetryReconciler builds a reconciler with a fixed attempt cap and backoff ladder.
// The ladder must be non-empty, strictly positive and non-decreasing (a shrinking
// ladder is rejected). A ladder shorter than maxAttempts-1 keeps using its last
// tier for the remaining retries.
func NewRefundRetryReconciler(maxAttempts int, backoff []int64) (*RefundRetryReconciler, error) {
	if maxAttempts < 1 {
		return nil, ErrInvalidConfig
	}
	if len(backoff) == 0 {
		return nil, ErrInvalidConfig
	}
	ladder := make([]int64, len(backoff))
	for i, delay := range backoff {
		if delay <= 0 {
			return nil, ErrInvalidConfig
		}
		if i > 0 && delay < backoff[i-1] {
			return nil, ErrInvalidConfig
		}
		ladder[i] = delay
	}
	return &RefundRetryReconciler{
		maxAttempts: maxAttempts,
		backoff:     ladder,
		refunds:     make(map[string]*refundState),
	}, nil
}

func classifyChannelCode(code string) (string, error) {
	class, ok := channelCodeClasses[code]
	if !ok {
		return "", ErrUnknownChannelCode
	}
	return class, nil
}

func newAttemptID(refundID string, seq int) string {
	return fmt.Sprintf("att-%s-%d", refundID, seq)
}

func (r *RefundRetryReconciler) ensureInitializedLocked() {
	if r.refunds == nil {
		r.refunds = make(map[string]*refundState)
	}
}

func (r *RefundRetryReconciler) refundStateLocked(refundID string) (*refundState, error) {
	st, ok := r.refunds[refundID]
	if !ok {
		return nil, ErrRefundNotFound
	}
	return st, nil
}

func findAttempt(st *refundState, attemptID string) *RefundAttempt {
	for _, attempt := range st.attempts {
		if attempt.AttemptID == attemptID {
			return attempt
		}
	}
	return nil
}

// ClassifyFailure maps one channel return code onto retryable, permanent or unknown.
func (r *RefundRetryReconciler) ClassifyFailure(code string) (string, error) {
	return classifyChannelCode(code)
}

// SubmitRefund creates one refund order together with its first attempt.
func (r *RefundRetryReconciler) SubmitRefund(refundID, orderID, channel string, amount int64, at int64) (RefundOrder, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureInitializedLocked()

	if refundID == "" {
		return RefundOrder{}, ErrInvalidRefund
	}
	if amount <= 0 {
		return RefundOrder{}, ErrInvalidAmount
	}
	if _, exists := r.refunds[refundID]; exists {
		return RefundOrder{}, ErrRefundExists
	}

	st := &refundState{
		order: RefundOrder{
			RefundID:     refundID,
			OrderID:      orderID,
			Channel:      channel,
			Amount:       amount,
			State:        RefundExecuting,
			AttemptCount: 1,
		},
		attempts: []*RefundAttempt{{
			AttemptID: newAttemptID(refundID, 1),
			RefundID:  refundID,
			Seq:       1,
			State:     AttemptInitiated,
			CreatedAt: at,
		}},
	}
	r.refunds[refundID] = st
	r.orderSeq = append(r.orderSeq, refundID)
	return st.order, nil
}

// ReportOutcome records one channel outcome report for one attempt.
// Repeated reports for the same attempt only update that attempt and never
// create a new one; reports are attributed by attempt id and never overwrite
// another attempt.
func (r *RefundRetryReconciler) ReportOutcome(refundID, attemptID string, success bool, code string, at int64) (RefundAttempt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	st, err := r.refundStateLocked(refundID)
	if err != nil {
		return RefundAttempt{}, err
	}
	attempt := findAttempt(st, attemptID)
	if attempt == nil {
		return RefundAttempt{}, ErrAttemptNotFound
	}

	// A channel-confirmed attempt is settled: a same-conclusion replay is
	// idempotent; a different conclusion is rejected.
	if attempt.State == AttemptConfirmedSuccess || attempt.State == AttemptConfirmedFailed {
		if sameSettledConclusion(attempt, success) {
			return *attempt, nil
		}
		return RefundAttempt{}, ErrAttemptSettled
	}

	if success {
		if err := confirmSuccessLocked(st, attempt, at); err != nil {
			return RefundAttempt{}, err
		}
		return *attempt, nil
	}

	class, err := classifyChannelCode(code)
	if err != nil {
		return RefundAttempt{}, err
	}
	attempt.ChannelCode = code
	attempt.Classification = class
	switch class {
	case ClassUnknown:
		// Timeout / connection reset: the outcome is unknown, the order keeps
		// executing and must query the channel terminal before any retry.
		attempt.State = AttemptUnknownResult
	case ClassRetryable:
		attempt.State = AttemptFailedRetryable
	case ClassPermanent:
		// A permanent channel failure goes straight to manual handling and does
		// not consume another retry slot.
		attempt.State = AttemptFailedPermanent
		if st.order.State == RefundExecuting {
			st.order.State = RefundManual
			st.order.ManualReason = fmt.Sprintf("channel code %q classified as permanent failure; refund handed to manual handling", code)
		}
	}
	return *attempt, nil
}

func sameSettledConclusion(attempt *RefundAttempt, success bool) bool {
	if attempt.State == AttemptConfirmedSuccess {
		return success
	}
	return !success
}

// confirmSuccessLocked converges one attempt and its order on channel success.
// It records a discrepancy when the local provisional state diverged from the
// channel terminal. The cumulative confirmed amount may never exceed the
// original refund amount.
func confirmSuccessLocked(st *refundState, attempt *RefundAttempt, at int64) error {
	if attempt.State == AttemptConfirmedSuccess {
		return nil
	}
	if st.order.State == RefundSucceeded || st.settledAmount > 0 {
		return ErrRefundSettled
	}
	amount := st.order.Amount
	if st.settledAmount+amount > st.order.Amount {
		return ErrAmountExceeded
	}

	localState := attempt.State
	attempt.State = AttemptConfirmedSuccess
	attempt.SettledAt = at
	st.order.State = RefundSucceeded
	st.order.ChannelTerminal = TerminalSuccess
	st.order.ManualReason = ""
	st.settledAmount += amount
	if localState != AttemptConfirmedSuccess {
		st.discrepancies = append(st.discrepancies, Discrepancy{
			AttemptID:    attempt.AttemptID,
			LocalState:   localState,
			ChannelState: TerminalSuccess,
			Reason:       fmt.Sprintf("channel terminal %s overrides local attempt state %s", TerminalSuccess, localState),
		})
	}
	return nil
}

// confirmChannelFailedLocked converges one attempt and its order on channel
// confirmed failure. The refundable balance is restored only here, after the
// channel terminal confirms the failure; a local failure report never restores it.
func confirmChannelFailedLocked(st *refundState, attempt *RefundAttempt, at int64) error {
	if attempt.State == AttemptConfirmedFailed {
		return nil
	}
	if attempt.State == AttemptConfirmedSuccess {
		return ErrAttemptSettled
	}

	localState := attempt.State
	attempt.State = AttemptConfirmedFailed
	attempt.SettledAt = at
	st.order.State = RefundFailed
	st.order.ChannelTerminal = TerminalFailed
	st.order.ManualReason = ""
	st.restoredAmount += st.order.Amount
	st.discrepancies = append(st.discrepancies, Discrepancy{
		AttemptID:    attempt.AttemptID,
		LocalState:   localState,
		ChannelState: TerminalFailed,
		Reason:       fmt.Sprintf("channel terminal %s overrides local attempt state %s", TerminalFailed, localState),
	})
	return nil
}

// QueryChannelResult records the channel terminal state of one attempt.
// An empty terminal means the channel query itself reached no conclusion:
// the attempt stays unknown-pending, and once the attempt cap is reached the
// refund moves to manual without creating another attempt.
func (r *RefundRetryReconciler) QueryChannelResult(refundID, attemptID, terminal string, at int64) (RefundOrder, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	st, err := r.refundStateLocked(refundID)
	if err != nil {
		return RefundOrder{}, err
	}
	attempt := findAttempt(st, attemptID)
	if attempt == nil {
		return RefundOrder{}, ErrAttemptNotFound
	}

	if terminal == "" {
		if len(st.attempts) >= r.maxAttempts {
			st.exhausted = true
			if st.order.State == RefundExecuting {
				st.order.State = RefundManual
				st.order.ManualReason = fmt.Sprintf("channel query returned no terminal result at attempt cap %d/%d; attempt %s left unknown pending verification", len(st.attempts), r.maxAttempts, attempt.AttemptID)
			}
		}
		return st.order, nil
	}

	switch terminal {
	case TerminalSuccess:
		if err := confirmSuccessLocked(st, attempt, at); err != nil {
			return RefundOrder{}, err
		}
	case TerminalFailed:
		if err := confirmChannelFailedLocked(st, attempt, at); err != nil {
			return RefundOrder{}, err
		}
	default:
		return RefundOrder{}, ErrInvalidTerminal
	}
	return st.order, nil
}

// ScheduleRetry creates the next attempt for one retryable failure using the
// fixed backoff ladder. The delay tier is selected by the number of attempts
// already generated, so manual intervention never shifts the ladder.
func (r *RefundRetryReconciler) ScheduleRetry(refundID, attemptID string, at int64) (RetryPlan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	st, err := r.refundStateLocked(refundID)
	if err != nil {
		return RetryPlan{}, err
	}
	attempt := findAttempt(st, attemptID)
	if attempt == nil {
		return RetryPlan{}, ErrAttemptNotFound
	}

	switch st.order.State {
	case RefundSucceeded, RefundFailed:
		return RetryPlan{}, ErrRefundSettled
	case RefundManual:
		return RetryPlan{}, ErrManualRequired
	}

	switch attempt.State {
	case AttemptUnknownResult:
		return RetryPlan{}, ErrUnknownResultMustQuery
	case AttemptFailedPermanent:
		return RetryPlan{}, ErrManualRequired
	case AttemptConfirmedSuccess, AttemptConfirmedFailed:
		return RetryPlan{}, ErrRefundSettled
	case AttemptFailedRetryable:
		// Only a retryable failure may schedule the next attempt.
	default:
		return RetryPlan{}, ErrAttemptState
	}

	if len(st.attempts) >= r.maxAttempts {
		st.exhausted = true
		st.order.State = RefundManual
		st.order.ManualReason = fmt.Sprintf("attempt cap reached: %d/%d attempts used; no new attempt may be created", len(st.attempts), r.maxAttempts)
		return RetryPlan{}, ErrAttemptsExhausted
	}

	// The n-th retry (with n attempts already generated) takes ladder tier n,
	// i.e. backoff[n-1]; a ladder shorter than the remaining retries repeats
	// its final tier.
	tier := len(st.attempts) - 1
	if tier >= len(r.backoff) {
		tier = len(r.backoff) - 1
	}
	delay := r.backoff[tier]
	scheduledAt := at + delay
	seq := len(st.attempts) + 1

	next := &RefundAttempt{
		AttemptID:   newAttemptID(refundID, seq),
		RefundID:    refundID,
		Seq:         seq,
		State:       AttemptInitiated,
		CreatedAt:   at,
		NextRetryAt: scheduledAt,
	}
	st.attempts = append(st.attempts, next)
	st.order.AttemptCount = len(st.attempts)
	attempt.NextRetryAt = scheduledAt

	return RetryPlan{
		RefundID:    refundID,
		AttemptID:   next.AttemptID,
		Seq:         seq,
		ScheduledAt: scheduledAt,
		Delay:       delay,
	}, nil
}

// CapAttempts reports the attempt usage of one refund order.
func (r *RefundRetryReconciler) CapAttempts(refundID string) (AttemptCap, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	st, err := r.refundStateLocked(refundID)
	if err != nil {
		return AttemptCap{}, err
	}
	used := len(st.attempts)
	return AttemptCap{
		RefundID:  refundID,
		Used:      used,
		Max:       r.maxAttempts,
		Exhausted: used >= r.maxAttempts,
	}, nil
}

// ManualTakeover moves one refund order to manual handling and stops retries.
func (r *RefundRetryReconciler) ManualTakeover(refundID, reason string) (RefundOrder, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if strings.TrimSpace(reason) == "" {
		return RefundOrder{}, ErrInvalidReason
	}
	st, err := r.refundStateLocked(refundID)
	if err != nil {
		return RefundOrder{}, err
	}
	if st.order.State == RefundSucceeded || st.order.State == RefundFailed {
		return RefundOrder{}, ErrRefundSettled
	}
	st.order.State = RefundManual
	st.order.ManualReason = reason
	return st.order, nil
}

// ReconcileTerminal converges one refund order on the recorded channel terminal
// state and returns the terminal together with every recorded local-vs-channel
// discrepancy.
func (r *RefundRetryReconciler) ReconcileTerminal(refundID string) (ReconcileResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	st, err := r.refundStateLocked(refundID)
	if err != nil {
		return ReconcileResult{}, err
	}
	if st.order.ChannelTerminal == "" {
		return ReconcileResult{}, ErrTerminalUnknown
	}
	discrepancies := make([]Discrepancy, len(st.discrepancies))
	copy(discrepancies, st.discrepancies)
	return ReconcileResult{
		RefundID:      refundID,
		Terminal:      st.order.ChannelTerminal,
		Discrepancies: discrepancies,
	}, nil
}

// ListExhausted returns every refund order that reached the attempt cap, was
// moved to manual handling and has not since been settled by a channel terminal,
// in submission order.
func (r *RefundRetryReconciler) ListExhausted() []RefundOrder {
	r.mu.Lock()
	defer r.mu.Unlock()

	exhausted := make([]RefundOrder, 0)
	for _, refundID := range r.orderSeq {
		st := r.refunds[refundID]
		if st != nil && st.exhausted && st.order.State == RefundManual {
			exhausted = append(exhausted, st.order)
		}
	}
	return exhausted
}

// GetRefund returns one refund order copy.
func (r *RefundRetryReconciler) GetRefund(refundID string) (RefundOrder, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	st, ok := r.refunds[refundID]
	if !ok {
		return RefundOrder{}, false
	}
	return st.order, true
}

// AttemptsOf returns every attempt of one refund order in creation order, as copies.
func (r *RefundRetryReconciler) AttemptsOf(refundID string) []RefundAttempt {
	r.mu.Lock()
	defer r.mu.Unlock()

	st, ok := r.refunds[refundID]
	if !ok {
		return nil
	}
	attempts := make([]RefundAttempt, 0, len(st.attempts))
	for _, attempt := range st.attempts {
		attempts = append(attempts, *attempt)
	}
	return attempts
}
