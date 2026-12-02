package task

import (
	"errors"
	"sort"
	"sync"
	"time"
)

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
	ErrReviewExists   = errors.New("review already opened")
	ErrReviewResolved = errors.New("review already resolved")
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
	mu        sync.Mutex
	orderID   string
	tolerance time.Duration

	promise *time.Time
	arrival *time.Time

	windows map[string]ForceWindow

	closed   bool
	verdicts []Verdict
	reviews  map[string]Review
}

// NewDelayCase creates a delay case for one order.
func NewDelayCase(orderID string, tolerance time.Duration) *DelayLiability {
	if tolerance < 0 {
		tolerance = 0
	}
	return &DelayLiability{
		orderID:   orderID,
		tolerance: tolerance,
		windows:   make(map[string]ForceWindow),
		reviews:   make(map[string]Review),
	}
}

func (d *DelayLiability) checkOrder(orderID string) error {
	if orderID != d.orderID {
		return ErrUnknownOrder
	}
	return nil
}

// RecordPromise records the promised arrival time of an order.
func (d *DelayLiability) RecordPromise(orderID string, at time.Time) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOrder(orderID); err != nil {
		return err
	}
	d.promise = &at
	return nil
}

// RecordArrival records the actual arrival time of an order.
func (d *DelayLiability) RecordArrival(orderID string, at time.Time) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOrder(orderID); err != nil {
		return err
	}
	// Late records after close only update the actual time; the verdict
	// judged at close time is never reopened.
	d.arrival = &at
	return nil
}

// RegisterForceWindow registers an uncontrollable-event window for an order.
func (d *DelayLiability) RegisterForceWindow(orderID, windowID string, start, end time.Time) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOrder(orderID); err != nil {
		return err
	}
	if !start.Before(end) {
		return ErrInvalidWindow
	}
	if _, exists := d.windows[windowID]; exists {
		return ErrWindowExists
	}
	d.windows[windowID] = ForceWindow{ID: windowID, Start: start, End: end}
	return nil
}

// ConfirmForce marks a registered force window as confirmed by the dispatch desk.
func (d *DelayLiability) ConfirmForce(orderID, windowID string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOrder(orderID); err != nil {
		return err
	}
	window, ok := d.windows[windowID]
	if !ok {
		return ErrWindowNotFound
	}
	if window.Confirmed {
		return nil
	}
	window.Confirmed = true
	d.windows[windowID] = window
	return nil
}

// unionConfirmedLocked merges the confirmed windows into disjoint intervals
// sorted by start. Overlapping or touching intervals are merged. Caller must
// hold d.mu.
func (d *DelayLiability) unionConfirmedLocked() []Window {
	confirmed := make([]Window, 0, len(d.windows))
	for _, window := range d.windows {
		if window.Confirmed {
			confirmed = append(confirmed, Window{Start: window.Start, End: window.End})
		}
	}
	sort.Slice(confirmed, func(i, j int) bool {
		if confirmed[i].Start.Equal(confirmed[j].Start) {
			return confirmed[i].End.Before(confirmed[j].End)
		}
		return confirmed[i].Start.Before(confirmed[j].Start)
	})
	merged := make([]Window, 0, len(confirmed))
	for _, window := range confirmed {
		last := len(merged) - 1
		if last >= 0 && !window.Start.After(merged[last].End) {
			if window.End.After(merged[last].End) {
				merged[last].End = window.End
			}
			continue
		}
		merged = append(merged, window)
	}
	return merged
}

// overlap returns the length of [aStart, aEnd) intersected with [bStart, bEnd).
func overlap(aStart, aEnd, bStart, bEnd time.Time) time.Duration {
	start := aStart
	if bStart.After(start) {
		start = bStart
	}
	end := aEnd
	if bEnd.Before(end) {
		end = bEnd
	}
	if !start.Before(end) {
		return 0
	}
	return end.Sub(start)
}

// CloseAndJudge closes an order and produces its liability verdict once.
func (d *DelayLiability) CloseAndJudge(orderID string) (Verdict, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOrder(orderID); err != nil {
		return Verdict{}, err
	}
	if d.closed {
		return Verdict{}, ErrAlreadyClosed
	}
	if d.promise == nil || d.arrival == nil {
		return Verdict{}, ErrIncompleteCase
	}

	original := d.arrival.Sub(*d.promise)
	if original < 0 {
		original = 0
	}

	var deducted time.Duration
	if original > 0 {
		for _, window := range d.unionConfirmedLocked() {
			deducted += overlap(window.Start, window.End, *d.promise, *d.arrival)
		}
		if deducted > original {
			deducted = original
		}
	}

	effective := original - deducted
	if effective < 0 {
		effective = 0
	}

	verdict := Verdict{
		OrderID:   orderID,
		Original:  original,
		Deducted:  deducted,
		Effective: effective,
		Carrier:   effective > d.tolerance,
	}
	d.closed = true
	d.verdicts = append(d.verdicts, verdict)
	return verdict, nil
}

// OpenReview opens a review ticket without changing the existing verdict.
func (d *DelayLiability) OpenReview(orderID, reviewID, reason string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOrder(orderID); err != nil {
		return err
	}
	if !d.closed {
		return ErrNotClosed
	}
	if _, exists := d.reviews[reviewID]; exists {
		return ErrReviewExists
	}
	d.reviews[reviewID] = Review{
		ID:      reviewID,
		OrderID: orderID,
		Reason:  reason,
		Status:  ReviewPending,
	}
	return nil
}

// ResolveReview resolves a review ticket and returns the new verdict version.
func (d *DelayLiability) ResolveReview(orderID, reviewID string, carrier bool) (Verdict, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOrder(orderID); err != nil {
		return Verdict{}, err
	}
	if !d.closed {
		return Verdict{}, ErrNotClosed
	}
	review, ok := d.reviews[reviewID]
	if !ok {
		return Verdict{}, ErrReviewNotFound
	}
	if review.Status != ReviewPending {
		return Verdict{}, ErrReviewResolved
	}

	current := d.verdicts[len(d.verdicts)-1]
	verdict := Verdict{
		OrderID:   orderID,
		Original:  current.Original,
		Deducted:  current.Deducted,
		Effective: current.Effective,
		Carrier:   carrier,
	}
	review.Status = ReviewResolved
	d.reviews[reviewID] = review
	d.verdicts = append(d.verdicts, verdict)
	return verdict, nil
}

// UnionWindows returns the merged confirmed force windows of an order.
func (d *DelayLiability) UnionWindows(orderID string) ([]Window, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOrder(orderID); err != nil {
		return nil, err
	}
	return d.unionConfirmedLocked(), nil
}

// LiabilityOf returns the current verdict of an order.
func (d *DelayLiability) LiabilityOf(orderID string) (Verdict, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOrder(orderID); err != nil {
		return Verdict{}, false
	}
	if len(d.verdicts) == 0 {
		return Verdict{}, false
	}
	return d.verdicts[len(d.verdicts)-1], true
}

// VerdictHistory returns every verdict version of an order in order of creation.
func (d *DelayLiability) VerdictHistory(orderID string) []Verdict {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOrder(orderID); err != nil {
		return nil
	}
	history := make([]Verdict, len(d.verdicts))
	copy(history, d.verdicts)
	return history
}

// ReviewOf returns a review ticket by ID.
func (d *DelayLiability) ReviewOf(orderID, reviewID string) (Review, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOrder(orderID); err != nil {
		return Review{}, false
	}
	review, ok := d.reviews[reviewID]
	return review, ok
}

// ForceWindowOf returns a force window by ID.
func (d *DelayLiability) ForceWindowOf(orderID, windowID string) (ForceWindow, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOrder(orderID); err != nil {
		return ForceWindow{}, false
	}
	window, ok := d.windows[windowID]
	return window, ok
}

// DelayOf returns the difference between arrival and promise.
func (d *DelayLiability) DelayOf(orderID string) (time.Duration, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.checkOrder(orderID); err != nil {
		return 0, err
	}
	if d.promise == nil || d.arrival == nil {
		return 0, ErrIncompleteCase
	}
	delay := d.arrival.Sub(*d.promise)
	if delay < 0 {
		delay = 0
	}
	return delay, nil
}
