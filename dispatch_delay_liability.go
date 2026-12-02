package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Review status values.
const (
	ReviewPending  = "pending"
	ReviewResolved = "resolved"
)

// Errors returned by DelayLiability.
var (
	ErrUnknownOrder   = errors.New("unknown order")
	ErrIncompleteCase = errors.New("promise or arrival missing")
	ErrAlreadyClosed  = errors.New("order already closed")
	ErrInvalidWindow  = errors.New("invalid force window")
	ErrWindowExists   = errors.New("force window already registered")
	ErrWindowNotFound = errors.New("force window not found")
	ErrNotClosed      = errors.New("order not closed yet")
	ErrReviewNotFound = errors.New("review not found")
)

// ForceWindow is one uncontrollable-event window registered against an order.
type ForceWindow struct {
	ID        string
	Start     time.Time
	End       time.Time
	Confirmed bool
}

// Window is a merged interval produced by UnionWindows.
type Window struct {
	Start time.Time
	End   time.Time
}

// Verdict is the liability conclusion produced when an order is closed.
type Verdict struct {
	OrderID   string
	Original  time.Duration
	Deducted  time.Duration
	Effective time.Duration
	Carrier   bool
}

// Review is a review ticket opened by the driver after the verdict.
type Review struct {
	ID      string
	OrderID string
	Reason  string
	Status  string
}

// DelayLiability tracks promise, arrival and force windows of one order.
type DelayLiability struct {
	mu sync.Mutex
}

// NewDelayCase creates a delay case for one order.
func NewDelayCase(orderID string, tolerance time.Duration) *DelayLiability {
	return &DelayLiability{}
}

// RecordPromise records the promised arrival time of an order.
func (d *DelayLiability) RecordPromise(orderID string, at time.Time) error {
	return errNotImplemented
}

// RecordArrival records the actual arrival time of an order.
func (d *DelayLiability) RecordArrival(orderID string, at time.Time) error {
	return errNotImplemented
}

// RegisterForceWindow registers an uncontrollable-event window for an order.
func (d *DelayLiability) RegisterForceWindow(orderID, windowID string, start, end time.Time) error {
	return errNotImplemented
}

// ConfirmForce marks a registered force window as confirmed by the dispatch desk.
func (d *DelayLiability) ConfirmForce(orderID, windowID string) error {
	return errNotImplemented
}

// CloseAndJudge closes an order and produces its liability verdict once.
func (d *DelayLiability) CloseAndJudge(orderID string) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

// OpenReview opens a review ticket without changing the existing verdict.
func (d *DelayLiability) OpenReview(orderID, reviewID, reason string) error {
	return errNotImplemented
}

// ResolveReview resolves a review ticket and returns the new verdict version.
func (d *DelayLiability) ResolveReview(orderID, reviewID string, carrier bool) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

// UnionWindows returns the merged confirmed force windows of an order.
func (d *DelayLiability) UnionWindows(orderID string) ([]Window, error) {
	return nil, errNotImplemented
}

// LiabilityOf returns the current verdict of an order.
func (d *DelayLiability) LiabilityOf(orderID string) (Verdict, bool) {
	return Verdict{}, false
}

// VerdictHistory returns every verdict version of an order in order of creation.
func (d *DelayLiability) VerdictHistory(orderID string) []Verdict {
	return nil
}

// ReviewOf returns a review ticket by ID.
func (d *DelayLiability) ReviewOf(orderID, reviewID string) (Review, bool) {
	return Review{}, false
}

// ForceWindowOf returns a force window by ID.
func (d *DelayLiability) ForceWindowOf(orderID, windowID string) (ForceWindow, bool) {
	return ForceWindow{}, false
}

// DelayOf returns the difference between arrival and promise.
func (d *DelayLiability) DelayOf(orderID string) (time.Duration, error) {
	return 0, errNotImplemented
}
