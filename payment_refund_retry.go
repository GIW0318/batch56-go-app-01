package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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

// RefundRetryReconciler classifies refund failures and drives the retry ladder.
type RefundRetryReconciler struct {
}

// NewRefundRetryReconciler builds a reconciler with a fixed attempt cap and backoff ladder.
func NewRefundRetryReconciler(maxAttempts int, backoff []int64) (*RefundRetryReconciler, error) {
	return &RefundRetryReconciler{}, errNotImplemented
}

// SubmitRefund creates one refund order together with its first attempt.
func (r *RefundRetryReconciler) SubmitRefund(refundID, orderID, channel string, amount int64, at int64) (RefundOrder, error) {
	return RefundOrder{}, errNotImplemented
}

// ReportOutcome records one channel outcome report for one attempt.
func (r *RefundRetryReconciler) ReportOutcome(refundID, attemptID string, success bool, code string, at int64) (RefundAttempt, error) {
	return RefundAttempt{}, errNotImplemented
}

// ClassifyFailure maps one channel return code onto retryable, permanent or unknown.
func (r *RefundRetryReconciler) ClassifyFailure(code string) (string, error) {
	return "", errNotImplemented
}

// QueryChannelResult records the channel terminal state of one attempt.
func (r *RefundRetryReconciler) QueryChannelResult(refundID, attemptID, terminal string, at int64) (RefundOrder, error) {
	return RefundOrder{}, errNotImplemented
}

// ScheduleRetry creates the next attempt for one retryable failure.
func (r *RefundRetryReconciler) ScheduleRetry(refundID, attemptID string, at int64) (RetryPlan, error) {
	return RetryPlan{}, errNotImplemented
}

// CapAttempts reports the attempt usage of one refund order.
func (r *RefundRetryReconciler) CapAttempts(refundID string) (AttemptCap, error) {
	return AttemptCap{}, errNotImplemented
}

// ManualTakeover moves one refund order to manual handling.
func (r *RefundRetryReconciler) ManualTakeover(refundID, reason string) (RefundOrder, error) {
	return RefundOrder{}, errNotImplemented
}

// ReconcileTerminal converges one refund order on the recorded channel terminal state.
func (r *RefundRetryReconciler) ReconcileTerminal(refundID string) (ReconcileResult, error) {
	return ReconcileResult{}, errNotImplemented
}

// ListExhausted returns every refund order that used all attempts and did not settle.
func (r *RefundRetryReconciler) ListExhausted() []RefundOrder {
	return nil
}

// GetRefund returns one refund order copy.
func (r *RefundRetryReconciler) GetRefund(refundID string) (RefundOrder, bool) {
	return RefundOrder{}, false
}

// AttemptsOf returns every attempt of one refund order in creation order.
func (r *RefundRetryReconciler) AttemptsOf(refundID string) []RefundAttempt {
	return nil
}
