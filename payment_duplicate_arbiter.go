package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidOrder        = errors.New("invalid business order id")
	ErrInvalidCapture      = errors.New("invalid payment capture")
	ErrInvalidAmount       = errors.New("invalid payment amount")
	ErrInvalidTime         = errors.New("invalid payment timestamp")
	ErrInvalidChannel      = errors.New("invalid payment channel")
	ErrInvalidPriority     = errors.New("invalid channel priority")
	ErrUnknownChannel      = errors.New("payment channel has no priority")
	ErrDuplicateCapture    = errors.New("capture id already registered")
	ErrCaptureNotFound     = errors.New("capture not found")
	ErrNoDuplicate         = errors.New("order has no duplicate payment")
	ErrArbitrationRequired = errors.New("order must be arbitrated before settlement")
	ErrDuplicateSettle     = errors.New("duplicate capture cannot be settled")
	ErrCaseNotFound        = errors.New("refund case not found")
	ErrCaseExists          = errors.New("order already has an open refund case")
	ErrInvalidOperator     = errors.New("invalid operator")
	ErrNotConfirmed        = errors.New("refund case is not confirmed")
	ErrCaseState           = errors.New("refund case state does not allow the operation")
	ErrAlreadyRefunded     = errors.New("refund case already refunded")
)

// Capture states.
const (
	CaptureSuccess   = "success"
	CapturePrimary   = "primary"
	CaptureDuplicate = "duplicate"
	CaptureSettled   = "settled"
)

// Refund case states.
const (
	CasePending      = "pending_confirmation"
	CaseConfirmed    = "confirmed"
	CaseRefunded     = "refunded"
	CaseClosed       = "closed"
	CaseRearbitrate  = "rearbitrating"
	CaseManualReview = "manual_review"
)

// Capture is one successful payment attempt on a business order.
type Capture struct {
	OrderID   string
	CaptureID string
	Channel   string
	Amount    int64
	SuccessAt int64
	State     string
}

// DuplicateVerdict reports whether one order carries duplicate payments.
type DuplicateVerdict struct {
	OrderID   string
	Duplicate bool
	Primary   Capture
	Others    []Capture
}

// PrimaryElection reports the elected primary capture of one order.
type PrimaryElection struct {
	OrderID    string
	Primary    Capture
	Candidates []Capture
	Reason     string
}

// RefundCase is one pending refund against a duplicate capture.
type RefundCase struct {
	CaseID             string
	OrderID            string
	PrimaryCaptureID   string
	DuplicateCaptureID string
	Amount             int64
	State              string
	ConfirmedBy        string
	Refunded           bool
	Note               string
}

// DuplicatePaymentArbiter owns captures, duplicate verdicts and refund cases.
type DuplicatePaymentArbiter struct {
}

// NewDuplicatePaymentArbiter builds an empty arbiter with a success window.
func NewDuplicatePaymentArbiter(successWindow int64) *DuplicatePaymentArbiter {
	return &DuplicatePaymentArbiter{}
}

// SetChannelPriority assigns a priority number to one payment channel.
func (a *DuplicatePaymentArbiter) SetChannelPriority(channel string, priority int) error {
	return errNotImplemented
}

// RegisterCapture records one successful payment attempt.
func (a *DuplicatePaymentArbiter) RegisterCapture(orderID, captureID, channel string, amount int64, successAt int64) (Capture, error) {
	return Capture{}, errNotImplemented
}

// DetectDuplicate reports duplicate captures of one business order.
func (a *DuplicatePaymentArbiter) DetectDuplicate(orderID string) (DuplicateVerdict, error) {
	return DuplicateVerdict{}, errNotImplemented
}

// ElectPrimary elects the unique primary capture of one business order.
func (a *DuplicatePaymentArbiter) ElectPrimary(orderID string) (PrimaryElection, error) {
	return PrimaryElection{}, errNotImplemented
}

// SettleCapture posts one capture after duplicate arbitration.
func (a *DuplicatePaymentArbiter) SettleCapture(orderID, captureID string) (Capture, error) {
	return Capture{}, errNotImplemented
}

// OpenRefundCase opens a pending refund case for a duplicate capture.
func (a *DuplicatePaymentArbiter) OpenRefundCase(orderID, operator string) (RefundCase, error) {
	return RefundCase{}, errNotImplemented
}

// ConfirmRefund records operator confirmation for one refund case.
func (a *DuplicatePaymentArbiter) ConfirmRefund(caseID, operator string) (RefundCase, error) {
	return RefundCase{}, errNotImplemented
}

// ExecuteRefund performs a confirmed refund exactly once.
func (a *DuplicatePaymentArbiter) ExecuteRefund(caseID string) (RefundCase, error) {
	return RefundCase{}, errNotImplemented
}

// RejectDuplicate closes a refund case that does not hold.
func (a *DuplicatePaymentArbiter) RejectDuplicate(caseID, operator, reason string) (RefundCase, error) {
	return RefundCase{}, errNotImplemented
}

// EscalateManual moves one refund case to manual review.
func (a *DuplicatePaymentArbiter) EscalateManual(caseID, note string) (RefundCase, error) {
	return RefundCase{}, errNotImplemented
}

// MarkPrimaryRefunded records a refund on the primary capture and reopens
// arbitration for the duplicate case.
func (a *DuplicatePaymentArbiter) MarkPrimaryRefunded(orderID string) (RefundCase, error) {
	return RefundCase{}, errNotImplemented
}

// ListByOrder returns all captures of one order in registration order.
func (a *DuplicatePaymentArbiter) ListByOrder(orderID string) []Capture {
	return nil
}

// GetCase returns one refund case.
func (a *DuplicatePaymentArbiter) GetCase(caseID string) (RefundCase, error) {
	return RefundCase{}, errNotImplemented
}

// CasesByOrder returns all refund cases of one order.
func (a *DuplicatePaymentArbiter) CasesByOrder(orderID string) []RefundCase {
	return nil
}
