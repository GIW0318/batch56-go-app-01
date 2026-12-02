package task

import (
	"errors"
	"math"
	"sort"
	"sync"
	"time"
)

// Dispute status values.
const (
	DisputeOpen     = "open"
	DisputeResolved = "resolved"
)

const dateLayout = "2006-01-02"

// Errors returned by LateFeeCap.
var (
	ErrUnknownBill        = errors.New("unknown bill")
	ErrUnknownDispute     = errors.New("unknown dispute")
	ErrDisputeResolved    = errors.New("dispute already resolved")
	ErrDisputeAlreadyOpen = errors.New("dispute already opened")
	ErrInvalidAmount      = errors.New("invalid amount")
	ErrInvalidCapRatio    = errors.New("invalid cap ratio: must be greater than zero and at most one")
)

// DisputeWindow is one dispute interval opened on a bill. End stays zero while
// the dispute is still open.
type DisputeWindow struct {
	ID     string
	Start  time.Time
	End    time.Time
	Status string
}

// DisputeRange is a merged interval produced by DisputeUnion. A zero End means
// the merged interval is still open.
type DisputeRange struct {
	Start time.Time
	End   time.Time
}

// dayCharge is the per-natural-day ledger row. charged is the amount actually
// booked for the day (zero when the day was paused or the cap bound) and
// waived is the portion already exempted against that same day.
type dayCharge struct {
	day     time.Time
	charged int64
	waived  int64
}

// billBook is the complete recomputable ledger of one bill: gross accrued
// late fees, collected payments, granted waivers, the per-day charge ledger
// and the dispute windows.
type billBook struct {
	billID       string
	principal    int64
	dailyRate    int64
	capRatio     float64
	cap          int64
	ratioValid   bool
	accrued      int64
	paid         int64
	waived       int64
	periodClosed bool
	closedAt     time.Time

	days         map[string]*dayCharge
	disputes     map[string]DisputeWindow
	disputeOrder []string
}

// LateFeeCap tracks daily late-fee accrual, its ratio cap and the dispute
// intervals of one bill. All methods are safe for concurrent use: every
// read-modify-write sequence runs under the same mutex.
type LateFeeCap struct {
	mu   sync.Mutex
	book billBook
}

// NewLateFeeBook creates a late-fee book for one bill. The cap equals
// round(principal * capRatio) in cents (四舍五入到分); capRatio must be in
// (0, 1]. An invalid ratio leaves the book unusable for money operations,
// which return ErrInvalidCapRatio.
func NewLateFeeBook(billID string, principal, dailyRate int64, capRatio float64) *LateFeeCap {
	ratioValid := capRatio > 0 && capRatio <= 1
	capAmount := int64(0)
	if ratioValid {
		capAmount = int64(math.Round(float64(principal) * capRatio))
		if capAmount < 0 {
			capAmount = 0
		}
	}
	return &LateFeeCap{
		book: billBook{
			billID:     billID,
			principal:  principal,
			dailyRate:  dailyRate,
			capRatio:   capRatio,
			cap:        capAmount,
			ratioValid: ratioValid,
			days:       make(map[string]*dayCharge),
			disputes:   make(map[string]DisputeWindow),
		},
	}
}

// normalizeDay returns the calendar date of t as UTC midnight. Only the date
// part of the caller-supplied time is used, interpreted in the time's own
// location, so the same natural day passed in another zone normalizes to the
// same key.
func normalizeDay(t time.Time) time.Time {
	year, month, day := t.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// disputeCovers reports whether the half-open interval [Start, End) contains
// day. The acceptance day is included and the ruling day is excluded; a zero
// End marks an open interval extending to +infinity.
func disputeCovers(window DisputeWindow, day time.Time) bool {
	start := normalizeDay(window.Start)
	if day.Before(start) {
		return false
	}
	if window.End.IsZero() {
		return true
	}
	return day.Before(normalizeDay(window.End))
}

// AccrueDaily books one natural day of late fee and returns the cumulative
// gross accrued amount. Each calendar date is booked at most once: repeated
// calls for the same date return the current total without adding money. A
// date covered by any dispute interval is paused (books zero); the daily
// charge is clamped to the remaining cap so the cumulative total never
// exceeds CapAtRatio.
func (b *LateFeeCap) AccrueDaily(billID string, day time.Time) (int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if billID != b.book.billID {
		return 0, ErrUnknownBill
	}
	if !b.book.ratioValid {
		return 0, ErrInvalidCapRatio
	}

	normalized := normalizeDay(day)
	key := normalized.Format(dateLayout)
	if _, ok := b.book.days[key]; ok {
		return b.book.accrued, nil
	}

	charged := int64(0)
	paused := false
	for _, disputeID := range b.book.disputeOrder {
		if disputeCovers(b.book.disputes[disputeID], normalized) {
			paused = true
			break
		}
	}
	if !paused {
		charged = b.book.dailyRate
		if charged < 0 {
			charged = 0
		}
		if remaining := b.book.cap - b.book.accrued; charged > remaining {
			charged = remaining
		}
		if charged < 0 {
			charged = 0
		}
		b.book.accrued += charged
	}

	b.book.days[key] = &dayCharge{day: normalized, charged: charged}
	return b.book.accrued, nil
}

// CapAtRatio returns the absolute late-fee cap of the bill: the tax-inclusive
// bill amount (principal) multiplied by capRatio and rounded to whole cents.
func (b *LateFeeCap) CapAtRatio(billID string) (int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if billID != b.book.billID {
		return 0, ErrUnknownBill
	}
	if !b.book.ratioValid {
		return 0, ErrInvalidCapRatio
	}
	return b.book.cap, nil
}

// OpenDispute opens a dispute interval whose acceptance day is at's date.
// The interval stays open until ResolveDispute.
func (b *LateFeeCap) OpenDispute(billID, disputeID string, at time.Time) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if billID != b.book.billID {
		return ErrUnknownBill
	}
	if _, exists := b.book.disputes[disputeID]; exists {
		return ErrDisputeAlreadyOpen
	}

	b.book.disputes[disputeID] = DisputeWindow{
		ID:     disputeID,
		Start:  normalizeDay(at),
		End:    time.Time{},
		Status: DisputeOpen,
	}
	b.book.disputeOrder = append(b.book.disputeOrder, disputeID)
	return nil
}

// PauseAccrual answers only whether the given day is paused by the named
// dispute's interval. It neither mutates amounts nor advances dispute state.
// An unknown dispute returns ErrUnknownDispute.
func (b *LateFeeCap) PauseAccrual(billID, disputeID string, day time.Time) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if billID != b.book.billID {
		return false, ErrUnknownBill
	}
	window, ok := b.book.disputes[disputeID]
	if !ok {
		return false, ErrUnknownDispute
	}
	return disputeCovers(window, normalizeDay(day)), nil
}

// ResolveDispute closes a dispute interval at the ruling day. The ruling day
// is excluded from the interval, so accrual resumes from that date without
// back-filling disputed days. Resolving an unknown dispute returns
// ErrUnknownDispute; resolving an already resolved dispute returns
// ErrDisputeResolved.
func (b *LateFeeCap) ResolveDispute(billID, disputeID string, at time.Time) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if billID != b.book.billID {
		return ErrUnknownBill
	}
	window, ok := b.book.disputes[disputeID]
	if !ok {
		return ErrUnknownDispute
	}
	if window.Status == DisputeResolved || !window.End.IsZero() {
		return ErrDisputeResolved
	}

	window.End = normalizeDay(at)
	window.Status = DisputeResolved
	b.book.disputes[disputeID] = window
	return nil
}

// unionLocked merges all dispute intervals into the sorted union. Overlapping
// and touch (end == next start) half-open intervals become one segment; an
// unresolved dispute yields a segment with a zero End. Same-day
// open-and-resolve windows are empty and contribute no segment. The caller
// must hold b.mu.
func (b *LateFeeCap) unionLocked() []DisputeRange {
	type rawInterval struct {
		start time.Time
		end   time.Time
		open  bool
	}

	intervals := make([]rawInterval, 0, len(b.book.disputeOrder))
	for _, disputeID := range b.book.disputeOrder {
		window := b.book.disputes[disputeID]
		start := normalizeDay(window.Start)
		if window.End.IsZero() || window.Status == DisputeOpen {
			intervals = append(intervals, rawInterval{start: start, open: true})
			continue
		}
		end := normalizeDay(window.End)
		if !end.After(start) {
			continue
		}
		intervals = append(intervals, rawInterval{start: start, end: end})
	}

	sort.SliceStable(intervals, func(i, j int) bool {
		return intervals[i].start.Before(intervals[j].start)
	})

	merged := make([]rawInterval, 0, len(intervals))
	for _, interval := range intervals {
		if len(merged) == 0 {
			merged = append(merged, interval)
			continue
		}
		last := &merged[len(merged)-1]
		if last.open {
			continue
		}
		if interval.open {
			if !interval.start.After(last.end) {
				last.open = true
				last.end = time.Time{}
			} else {
				merged = append(merged, interval)
			}
			continue
		}
		if !interval.start.After(last.end) {
			if interval.end.After(last.end) {
				last.end = interval.end
			}
		} else {
			merged = append(merged, interval)
		}
	}

	ranges := make([]DisputeRange, 0, len(merged))
	for _, interval := range merged {
		rng := DisputeRange{Start: interval.start}
		if !interval.open {
			rng.End = interval.end
		}
		ranges = append(ranges, rng)
	}
	return ranges
}

func dayInRanges(day time.Time, ranges []DisputeRange) bool {
	for _, rng := range ranges {
		if day.Before(rng.Start) {
			continue
		}
		if rng.End.IsZero() || day.Before(rng.End) {
			return true
		}
	}
	return false
}

// WaiveDisputedDays exempts the already booked late-fee cents of natural days
// that lie inside the union of all dispute intervals. Each day's booked
// amount is waived at most once via its per-day waived ledger, overlapping
// disputes never waive the same day twice, and the total waiver is capped by
// the current unpaid late-fee balance (accrued - paid - already waived). The
// gross accrued amount and the collected amount are never reduced, the
// principal is untouched, and a repeat call only waives newly covered days.
// It returns the amount waived by this call.
func (b *LateFeeCap) WaiveDisputedDays(billID string) (int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if billID != b.book.billID {
		return 0, ErrUnknownBill
	}

	ranges := b.unionLocked()
	keys := make([]string, 0, len(b.book.days))
	for key := range b.book.days {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	headroom := b.book.accrued - b.book.paid - b.book.waived
	if headroom < 0 {
		headroom = 0
	}
	waivedThisCall := int64(0)
	for _, key := range keys {
		dayFee := b.book.days[key]
		unwaived := dayFee.charged - dayFee.waived
		if unwaived <= 0 {
			continue
		}
		if !dayInRanges(dayFee.day, ranges) {
			continue
		}
		grant := unwaived
		if grant > headroom {
			grant = headroom
		}
		if grant <= 0 {
			continue
		}
		dayFee.waived += grant
		b.book.waived += grant
		waivedThisCall += grant
		headroom -= grant
	}
	return waivedThisCall, nil
}

// DisputeUnion returns the merged dispute intervals of the bill ordered by
// start. Overlapping or touching windows are merged into one segment and an
// unresolved dispute is represented by a segment with a zero End.
func (b *LateFeeCap) DisputeUnion(billID string) ([]DisputeRange, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if billID != b.book.billID {
		return nil, ErrUnknownBill
	}
	return b.unionLocked(), nil
}

// Pay records a collected late-fee amount. It changes only the collected
// ledger: the gross accrued total and the cap are unchanged. Amount must be
// strictly positive; an overpayment is booked only up to the current unpaid
// balance, so PaidOf never exceeds AccruedOf. A non-positive amount returns
// ErrInvalidAmount without touching the ledger.
func (b *LateFeeCap) Pay(billID string, amount int64) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if billID != b.book.billID {
		return ErrUnknownBill
	}
	if amount <= 0 {
		return ErrInvalidAmount
	}

	receivable := b.book.accrued - b.book.paid
	if receivable < 0 {
		receivable = 0
	}
	booked := amount
	if booked > receivable {
		booked = receivable
	}
	b.book.paid += booked
	return nil
}

// AccruedOf returns the gross late-fee amount accrued so far (never reduced
// by waivers).
func (b *LateFeeCap) AccruedOf(billID string) (int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if billID != b.book.billID {
		return 0, ErrUnknownBill
	}
	return b.book.accrued, nil
}

// PrincipalOf returns the bill's tax-inclusive principal, which waivers and
// dispute unions never modify.
func (b *LateFeeCap) PrincipalOf(billID string) (int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if billID != b.book.billID {
		return 0, ErrUnknownBill
	}
	return b.book.principal, nil
}

// PaidOf returns the late-fee amount already collected.
func (b *LateFeeCap) PaidOf(billID string) (int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if billID != b.book.billID {
		return 0, ErrUnknownBill
	}
	return b.book.paid, nil
}

// WaivedOf returns the cumulative late-fee amount granted by waivers.
func (b *LateFeeCap) WaivedOf(billID string) (int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if billID != b.book.billID {
		return 0, ErrUnknownBill
	}
	return b.book.waived, nil
}

// DisputeOf returns a dispute window by ID. The boolean is false when the
// bill or dispute is unknown.
func (b *LateFeeCap) DisputeOf(billID, disputeID string) (DisputeWindow, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if billID != b.book.billID {
		return DisputeWindow{}, false
	}
	window, ok := b.book.disputes[disputeID]
	return window, ok
}

// CloseBillingPeriod records the billing-period close moment. Closing the
// period is independent of dispute intervals: it never interrupts a pause or
// ends an open dispute early.
func (b *LateFeeCap) CloseBillingPeriod(billID string, at time.Time) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if billID != b.book.billID {
		return ErrUnknownBill
	}
	b.book.periodClosed = true
	b.book.closedAt = normalizeDay(at)
	return nil
}
