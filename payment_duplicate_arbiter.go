package task

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

var (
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
	mu            sync.Mutex
	successWindow int64
	priorities    map[string]int
	captures      map[string][]Capture
	captureOwners map[string]string
	cases         map[string]RefundCase
	caseSeq       int
}

// NewDuplicatePaymentArbiter builds an empty arbiter with a success window.
func NewDuplicatePaymentArbiter(successWindow int64) *DuplicatePaymentArbiter {
	return &DuplicatePaymentArbiter{
		successWindow: successWindow,
		priorities:    map[string]int{},
		captures:      map[string][]Capture{},
		captureOwners: map[string]string{},
		cases:         map[string]RefundCase{},
	}
}

// SetChannelPriority assigns a priority number to one payment channel.
func (a *DuplicatePaymentArbiter) SetChannelPriority(channel string, priority int) error {
	if strings.TrimSpace(channel) == "" {
		return ErrInvalidChannel
	}
	if priority <= 0 {
		return ErrInvalidPriority
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.priorities[channel] = priority
	return nil
}

// RegisterCapture records one successful payment attempt.
func (a *DuplicatePaymentArbiter) RegisterCapture(orderID, captureID, channel string, amount int64, successAt int64) (Capture, error) {
	if strings.TrimSpace(orderID) == "" {
		return Capture{}, ErrInvalidOrder
	}
	if strings.TrimSpace(captureID) == "" {
		return Capture{}, ErrInvalidCapture
	}
	if strings.TrimSpace(channel) == "" {
		return Capture{}, ErrInvalidChannel
	}
	if amount <= 0 {
		return Capture{}, ErrInvalidAmount
	}
	if successAt <= 0 {
		return Capture{}, ErrInvalidTime
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.priorities[channel]; !ok {
		return Capture{}, ErrUnknownChannel
	}
	if _, ok := a.captureOwners[captureID]; ok {
		return Capture{}, ErrDuplicateCapture
	}
	capture := Capture{
		OrderID:   orderID,
		CaptureID: captureID,
		Channel:   channel,
		Amount:    amount,
		SuccessAt: successAt,
		State:     CaptureSuccess,
	}
	a.captures[orderID] = append(a.captures[orderID], capture)
	a.captureOwners[captureID] = orderID
	return cloneCapture(capture), nil
}

// DetectDuplicate reports duplicate captures of one business order.
func (a *DuplicatePaymentArbiter) DetectDuplicate(orderID string) (DuplicateVerdict, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.detectDuplicateLocked(orderID), nil
}

// ElectPrimary elects the unique primary capture of one business order.
func (a *DuplicatePaymentArbiter) ElectPrimary(orderID string) (PrimaryElection, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	captures := copyCaptures(a.captures[orderID])
	if len(captures) < 2 {
		return PrimaryElection{}, ErrNoDuplicate
	}
	ordered := sortCaptures(captures, a.priorities)
	winner := ordered[0]
	for index := range a.captures[orderID] {
		if a.captures[orderID][index].CaptureID == winner.CaptureID {
			a.captures[orderID][index].State = CapturePrimary
		} else {
			a.captures[orderID][index].State = CaptureDuplicate
		}
	}
	election := PrimaryElection{
		OrderID:    orderID,
		Primary:    cloneCapture(winner),
		Candidates: copyCaptures(a.captures[orderID]),
		Reason: fmt.Sprintf(
			"capture %s elected by earliest success time, then channel priority, then capture id",
			winner.CaptureID,
		),
	}
	return election, nil
}

// SettleCapture posts one capture after duplicate arbitration.
func (a *DuplicatePaymentArbiter) SettleCapture(orderID, captureID string) (Capture, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for index := range a.captures[orderID] {
		capture := a.captures[orderID][index]
		if capture.CaptureID != captureID {
			continue
		}
		if capture.State == CaptureSettled {
			return cloneCapture(capture), nil
		}
		if len(a.captures[orderID]) >= 2 {
			switch capture.State {
			case CaptureDuplicate:
				return Capture{}, ErrDuplicateSettle
			case CapturePrimary:
			default:
				return Capture{}, ErrArbitrationRequired
			}
		}
		a.captures[orderID][index].State = CaptureSettled
		return cloneCapture(a.captures[orderID][index]), nil
	}
	return Capture{}, ErrCaptureNotFound
}

// OpenRefundCase opens a pending refund case for a duplicate capture.
func (a *DuplicatePaymentArbiter) OpenRefundCase(orderID, operator string) (RefundCase, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	verdict := a.detectDuplicateLocked(orderID)
	if !verdict.Duplicate {
		return RefundCase{}, ErrNoDuplicate
	}
	for _, refundCase := range a.cases {
		if refundCase.OrderID == orderID && !caseIsClosed(refundCase.State) {
			return RefundCase{}, ErrCaseExists
		}
	}
	a.caseSeq++
	refundCase := RefundCase{
		CaseID:             fmt.Sprintf("case-%d", a.caseSeq),
		OrderID:            orderID,
		PrimaryCaptureID:   verdict.Primary.CaptureID,
		DuplicateCaptureID: verdict.Others[0].CaptureID,
		Amount:             verdict.Others[0].Amount,
		State:              CasePending,
	}
	a.cases[refundCase.CaseID] = refundCase
	return cloneCase(refundCase), nil
}

// ConfirmRefund records operator confirmation for one refund case.
func (a *DuplicatePaymentArbiter) ConfirmRefund(caseID, operator string) (RefundCase, error) {
	if strings.TrimSpace(operator) == "" {
		return RefundCase{}, ErrInvalidOperator
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	refundCase, ok := a.cases[caseID]
	if !ok {
		return RefundCase{}, ErrCaseNotFound
	}
	if refundCase.State != CasePending {
		return RefundCase{}, ErrCaseState
	}
	refundCase.State = CaseConfirmed
	refundCase.ConfirmedBy = operator
	a.cases[caseID] = refundCase
	return cloneCase(refundCase), nil
}

// ExecuteRefund performs a confirmed refund exactly once.
func (a *DuplicatePaymentArbiter) ExecuteRefund(caseID string) (RefundCase, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	refundCase, ok := a.cases[caseID]
	if !ok {
		return RefundCase{}, ErrCaseNotFound
	}
	switch refundCase.State {
	case CaseRefunded:
		return RefundCase{}, ErrAlreadyRefunded
	case CaseRearbitrate:
		return RefundCase{}, ErrCaseState
	case CaseConfirmed:
	default:
		return RefundCase{}, ErrNotConfirmed
	}
	refundCase.State = CaseRefunded
	refundCase.Refunded = true
	a.cases[caseID] = refundCase
	return cloneCase(refundCase), nil
}

// RejectDuplicate closes a refund case that does not hold.
func (a *DuplicatePaymentArbiter) RejectDuplicate(caseID, operator, reason string) (RefundCase, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	refundCase, ok := a.cases[caseID]
	if !ok {
		return RefundCase{}, ErrCaseNotFound
	}
	if refundCase.State != CasePending && refundCase.State != CaseConfirmed {
		return RefundCase{}, ErrCaseState
	}
	refundCase.State = CaseClosed
	refundCase.Note = reason
	a.cases[caseID] = refundCase
	return cloneCase(refundCase), nil
}

// EscalateManual moves one refund case to manual review.
func (a *DuplicatePaymentArbiter) EscalateManual(caseID, note string) (RefundCase, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	refundCase, ok := a.cases[caseID]
	if !ok {
		return RefundCase{}, ErrCaseNotFound
	}
	if refundCase.State != CasePending && refundCase.State != CaseConfirmed {
		return RefundCase{}, ErrCaseState
	}
	refundCase.State = CaseManualReview
	refundCase.Note = note
	a.cases[caseID] = refundCase
	return cloneCase(refundCase), nil
}

// MarkPrimaryRefunded records a refund on the primary capture and reopens
// arbitration for the duplicate case.
func (a *DuplicatePaymentArbiter) MarkPrimaryRefunded(orderID string) (RefundCase, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	updated := false
	var latest RefundCase
	for caseID, refundCase := range a.cases {
		if refundCase.OrderID != orderID || caseIsClosed(refundCase.State) {
			continue
		}
		refundCase.State = CaseRearbitrate
		a.cases[caseID] = refundCase
		latest = refundCase
		updated = true
	}
	if !updated {
		return RefundCase{}, ErrCaseNotFound
	}
	return cloneCase(latest), nil
}

// ListByOrder returns all captures of one order in registration order.
func (a *DuplicatePaymentArbiter) ListByOrder(orderID string) []Capture {
	a.mu.Lock()
	defer a.mu.Unlock()
	return copyCaptures(a.captures[orderID])
}

// GetCase returns one refund case.
func (a *DuplicatePaymentArbiter) GetCase(caseID string) (RefundCase, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	refundCase, ok := a.cases[caseID]
	if !ok {
		return RefundCase{}, ErrCaseNotFound
	}
	return cloneCase(refundCase), nil
}

// CasesByOrder returns all refund cases of one order.
func (a *DuplicatePaymentArbiter) CasesByOrder(orderID string) []RefundCase {
	a.mu.Lock()
	defer a.mu.Unlock()
	cases := make([]RefundCase, 0)
	for _, refundCase := range a.cases {
		if refundCase.OrderID == orderID {
			cases = append(cases, cloneCase(refundCase))
		}
	}
	sort.Slice(cases, func(i, j int) bool {
		return cases[i].CaseID < cases[j].CaseID
	})
	return cases
}

// detectDuplicateLocked builds the duplicate verdict without changing stored state.
func (a *DuplicatePaymentArbiter) detectDuplicateLocked(orderID string) DuplicateVerdict {
	captures := copyCaptures(a.captures[orderID])
	verdict := DuplicateVerdict{OrderID: orderID, Others: []Capture{}}
	if len(captures) < 2 {
		return verdict
	}
	duplicated := make(map[string]bool)
	for i := 0; i < len(captures); i++ {
		for j := i + 1; j < len(captures); j++ {
			left, right := captures[i], captures[j]
			if left.Channel == right.Channel {
				continue
			}
			diff := left.SuccessAt - right.SuccessAt
			if diff < 0 {
				diff = -diff
			}
			if diff <= a.successWindow {
				duplicated[left.CaptureID] = true
				duplicated[right.CaptureID] = true
			}
		}
	}
	if len(duplicated) == 0 {
		return verdict
	}
	members := make([]Capture, 0, len(duplicated))
	for _, capture := range captures {
		if duplicated[capture.CaptureID] {
			members = append(members, capture)
		}
	}
	ordered := sortCaptures(members, a.priorities)
	verdict.Duplicate = true
	verdict.Primary = cloneCapture(ordered[0])
	for _, capture := range ordered[1:] {
		verdict.Others = append(verdict.Others, cloneCapture(capture))
	}
	return verdict
}

func sortCaptures(captures []Capture, priorities map[string]int) []Capture {
	ordered := copyCaptures(captures)
	sort.SliceStable(ordered, func(i, j int) bool {
		left, right := ordered[i], ordered[j]
		if left.SuccessAt != right.SuccessAt {
			return left.SuccessAt < right.SuccessAt
		}
		leftPriority, rightPriority := priorities[left.Channel], priorities[right.Channel]
		if leftPriority != rightPriority {
			return leftPriority < rightPriority
		}
		return left.CaptureID < right.CaptureID
	})
	return ordered
}

func caseIsClosed(state string) bool {
	switch state {
	case CaseClosed, CaseRefunded, CaseManualReview, CaseRearbitrate:
		return true
	default:
		return false
	}
}

func cloneCapture(capture Capture) Capture {
	return capture
}

func copyCaptures(captures []Capture) []Capture {
	if len(captures) == 0 {
		return nil
	}
	copied := make([]Capture, len(captures))
	copy(copied, captures)
	return copied
}

func cloneCase(refundCase RefundCase) RefundCase {
	return refundCase
}
