package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidBooking       = errors.New("invalid booking window")
	ErrBookingNotFound      = errors.New("booking window not found")
	ErrBookingExists        = errors.New("booking window already exists")
	ErrInvalidUnits         = errors.New("invalid cancellation units")
	ErrCancellationNotFound = errors.New("cancellation not found")
	ErrReleasePending       = errors.New("capacity release is not finished")
	ErrPenaltyPending       = errors.New("penalty is not computed")
	ErrAlreadySettled       = errors.New("penalty already settled")
	ErrBillingUnavailable   = errors.New("billing channel unavailable")
	ErrBadSnapshot          = errors.New("malformed cancellation snapshot")
)

// Window tiers ordered from the widest window to the narrowest one.
const (
	TierFree     = "free"
	TierStandard = "standard"
	TierNarrow   = "narrow"
	TierLate     = "late"
)

// Cancellation states.
const (
	StatusAccepted     = "accepted"
	StatusReleased     = "released"
	StatusPendingRetry = "pending_retry"
	StatusSettled      = "settled"
)

// Window boundaries in seconds between acceptance and resource start.
const (
	FreeWindowLeadSeconds     int64 = 72 * 3600
	StandardWindowLeadSeconds int64 = 24 * 3600
	NarrowWindowLeadSeconds   int64 = 2 * 3600
)

// BookingWindow is one confirmed resource window with its snapshot price.
type BookingWindow struct {
	ID           string
	StartAt      int64
	PricePerUnit int64
	Units        int
	Remaining    int
	CurrentPrice int64
}

// Cancellation is one cancellation request against a confirmed window.
type Cancellation struct {
	ID         string
	BookingID  string
	Units      int
	AcceptedAt int64
	Tier       string
	Released   bool
	Penalty    int64
	Status     string
}

// CancelPenaltyWindow owns confirmed windows and cancellation settlements.
type CancelPenaltyWindow struct {
	mu               sync.Mutex
	windows          map[string]*windowRecord
	cancellations    map[string]*cancelRecord
	history          []*cancelRecord
	nextCancellation int
	billingAvailable bool
}

type windowRecord struct {
	BookingWindow
	reserved int
}

type cancelRecord struct {
	Cancellation
	SnapshotPrice int64
	ReleasedUnits int
	Computed      bool
}

// NewWindowBook builds an empty window book.
func NewWindowBook() *CancelPenaltyWindow {
	return &CancelPenaltyWindow{
		windows:          make(map[string]*windowRecord),
		cancellations:    make(map[string]*cancelRecord),
		billingAvailable: true,
	}
}

// AddWindow records one confirmed window with its snapshot price and units.
func (w *CancelPenaltyWindow) AddWindow(id string, startAt int64, pricePerUnit int64, units int) error {
	if id == "" || pricePerUnit <= 0 || units <= 0 {
		return ErrInvalidBooking
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	if _, exists := w.windows[id]; exists {
		return ErrBookingExists
	}
	w.windows[id] = &windowRecord{
		BookingWindow: BookingWindow{
			ID:           id,
			StartAt:      startAt,
			PricePerUnit: pricePerUnit,
			Units:        units,
			Remaining:    units,
			CurrentPrice: pricePerUnit,
		},
	}
	return nil
}

// Window returns a copy of one confirmed window.
func (w *CancelPenaltyWindow) Window(id string) (BookingWindow, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	window, exists := w.windows[id]
	if !exists {
		return BookingWindow{}, ErrBookingNotFound
	}
	return window.BookingWindow, nil
}

// UpdatePrice changes the current price without touching the snapshot price.
func (w *CancelPenaltyWindow) UpdatePrice(id string, pricePerUnit int64) error {
	if pricePerUnit <= 0 {
		return ErrInvalidBooking
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	window, exists := w.windows[id]
	if !exists {
		return ErrBookingNotFound
	}
	window.CurrentPrice = pricePerUnit
	return nil
}

// ClassifyWindow returns the tier for an acceptance instant.
func (w *CancelPenaltyWindow) ClassifyWindow(bookingID string, acceptedAt int64) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	window, exists := w.windows[bookingID]
	if !exists {
		return "", ErrBookingNotFound
	}
	return classify(window.StartAt, acceptedAt), nil
}

// SubmitCancellation accepts a cancellation request and fixes its tier.
func (w *CancelPenaltyWindow) SubmitCancellation(bookingID string, units int, acceptedAt int64) (Cancellation, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	window, exists := w.windows[bookingID]
	if !exists {
		return Cancellation{}, ErrBookingNotFound
	}
	if units <= 0 || units > window.Remaining-window.reserved {
		return Cancellation{}, ErrInvalidUnits
	}

	w.nextCancellation++
	id := fmt.Sprintf("cancel-%d", w.nextCancellation)
	for {
		if _, collision := w.cancellations[id]; !collision {
			break
		}
		w.nextCancellation++
		id = fmt.Sprintf("cancel-%d", w.nextCancellation)
	}

	record := &cancelRecord{
		Cancellation: Cancellation{
			ID:         id,
			BookingID:  bookingID,
			Units:      units,
			AcceptedAt: acceptedAt,
			Tier:       classify(window.StartAt, acceptedAt),
			Status:     StatusAccepted,
		},
		SnapshotPrice: window.PricePerUnit,
	}
	window.reserved += units
	w.cancellations[id] = record
	w.history = append(w.history, record)
	return record.Cancellation, nil
}

// ReleaseUnits releases capacity units back to the window remainder.
func (w *CancelPenaltyWindow) ReleaseUnits(cancelID string) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	record, exists := w.cancellations[cancelID]
	if !exists {
		return 0, ErrCancellationNotFound
	}
	if record.Released {
		return record.ReleasedUnits, nil
	}

	window, exists := w.windows[record.BookingID]
	if !exists {
		return 0, ErrBookingNotFound
	}
	if record.Units > window.Remaining {
		return 0, ErrInvalidUnits
	}

	window.Remaining -= record.Units
	window.reserved -= record.Units
	if window.reserved < 0 {
		window.reserved = 0
	}
	record.Released = true
	record.ReleasedUnits = record.Units
	record.Status = StatusReleased
	return record.ReleasedUnits, nil
}

// ComputePenalty computes the penalty from the released units and snapshot price.
func (w *CancelPenaltyWindow) ComputePenalty(cancelID string) (int64, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	record, exists := w.cancellations[cancelID]
	if !exists {
		return 0, ErrCancellationNotFound
	}
	if !record.Released {
		return 0, ErrReleasePending
	}
	if record.Computed {
		return record.Penalty, nil
	}

	record.Penalty = penaltyFor(record.Tier, record.ReleasedUnits, record.SnapshotPrice)
	record.Computed = true
	return record.Penalty, nil
}

// SettlePenalty settles one computed penalty through the billing channel.
func (w *CancelPenaltyWindow) SettlePenalty(cancelID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	record, exists := w.cancellations[cancelID]
	if !exists {
		return ErrCancellationNotFound
	}
	if record.Status == StatusSettled {
		return ErrAlreadySettled
	}
	if !record.Released {
		return ErrReleasePending
	}
	if !record.Computed {
		return ErrPenaltyPending
	}
	if !w.billingAvailable {
		record.Status = StatusPendingRetry
		return ErrBillingUnavailable
	}

	record.Status = StatusSettled
	return nil
}

// SetBillingAvailable toggles the billing channel maintenance switch.
func (w *CancelPenaltyWindow) SetBillingAvailable(available bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.billingAvailable = available
}

// RetryPending settles every cancellation waiting for billing retry.
func (w *CancelPenaltyWindow) RetryPending() (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	settled := 0
	for _, record := range w.history {
		if record.Status != StatusPendingRetry {
			continue
		}
		if !w.billingAvailable {
			return settled, ErrBillingUnavailable
		}
		record.Status = StatusSettled
		settled++
	}
	return settled, nil
}

// History returns cancellations in acceptance order.
func (w *CancelPenaltyWindow) History() []Cancellation {
	w.mu.Lock()
	defer w.mu.Unlock()

	history := make([]Cancellation, len(w.history))
	for i, record := range w.history {
		history[i] = record.Cancellation
	}
	return history
}

// Snapshot exports the whole window book.
func (w *CancelPenaltyWindow) Snapshot() ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	data := snapshotData{
		NextCancellation: w.nextCancellation,
		BillingAvailable: w.billingAvailable,
		Windows:          make([]windowSnapshot, 0, len(w.windows)),
		Cancellations:    make([]cancelSnapshot, 0, len(w.history)),
	}

	windowIDs := make([]string, 0, len(w.windows))
	for id := range w.windows {
		windowIDs = append(windowIDs, id)
	}
	sort.Strings(windowIDs)
	for _, id := range windowIDs {
		window := w.windows[id]
		data.Windows = append(data.Windows, windowSnapshot{
			ID:           window.ID,
			StartAt:      window.StartAt,
			PricePerUnit: window.PricePerUnit,
			Units:        window.Units,
			Remaining:    window.Remaining,
			CurrentPrice: window.CurrentPrice,
		})
	}

	for _, record := range w.history {
		data.Cancellations = append(data.Cancellations, cancelSnapshot{
			ID:            record.ID,
			BookingID:     record.BookingID,
			Units:         record.Units,
			AcceptedAt:    record.AcceptedAt,
			Tier:          record.Tier,
			Released:      record.Released,
			ReleasedUnits: record.ReleasedUnits,
			Penalty:       record.Penalty,
			Status:        record.Status,
			SnapshotPrice: record.SnapshotPrice,
			Computed:      record.Computed,
		})
	}

	encoded, err := json.Marshal(data)
	if err != nil {
		return nil, ErrBadSnapshot
	}
	return encoded, nil
}

// Restore replaces the window book with an exported snapshot.
func (w *CancelPenaltyWindow) Restore(data []byte) error {
	var decoded snapshotData
	if err := json.Unmarshal(data, &decoded); err != nil {
		return ErrBadSnapshot
	}

	windows := make(map[string]*windowRecord, len(decoded.Windows))
	for _, window := range decoded.Windows {
		if window.ID == "" || window.PricePerUnit <= 0 || window.Units <= 0 ||
			window.Remaining < 0 || window.Remaining > window.Units || window.CurrentPrice <= 0 {
			return ErrBadSnapshot
		}
		if _, exists := windows[window.ID]; exists {
			return ErrBadSnapshot
		}
		windows[window.ID] = &windowRecord{
			BookingWindow: BookingWindow{
				ID:           window.ID,
				StartAt:      window.StartAt,
				PricePerUnit: window.PricePerUnit,
				Units:        window.Units,
				Remaining:    window.Remaining,
				CurrentPrice: window.CurrentPrice,
			},
		}
	}

	cancellations := make(map[string]*cancelRecord, len(decoded.Cancellations))
	history := make([]*cancelRecord, 0, len(decoded.Cancellations))
	releasedByWindow := make(map[string]int, len(decoded.Windows))
	for _, cancellation := range decoded.Cancellations {
		if cancellation.ID == "" || cancellation.BookingID == "" ||
			cancellation.Units <= 0 || cancellation.ReleasedUnits < 0 ||
			cancellation.ReleasedUnits > cancellation.Units ||
			cancellation.SnapshotPrice <= 0 || cancellation.Penalty < 0 ||
			!validTier(cancellation.Tier) || !validStatus(cancellation.Status) {
			return ErrBadSnapshot
		}
		window, exists := windows[cancellation.BookingID]
		if !exists {
			return ErrBadSnapshot
		}
		if cancellation.Released {
			if cancellation.ReleasedUnits != cancellation.Units {
				return ErrBadSnapshot
			}
			releasedByWindow[cancellation.BookingID] += cancellation.Units
		} else {
			if cancellation.ReleasedUnits != 0 {
				return ErrBadSnapshot
			}
			window.reserved += cancellation.Units
		}
		if cancellation.Status == StatusSettled && (!cancellation.Released || !cancellation.Computed) {
			return ErrBadSnapshot
		}
		if cancellation.Status == StatusPendingRetry && (!cancellation.Released || !cancellation.Computed) {
			return ErrBadSnapshot
		}
		if cancellation.Status == StatusAccepted &&
			(cancellation.Released || cancellation.Computed || cancellation.Penalty != 0) {
			return ErrBadSnapshot
		}
		if !cancellation.Released && cancellation.Status != StatusAccepted {
			return ErrBadSnapshot
		}
		if !cancellation.Computed && cancellation.Penalty != 0 {
			return ErrBadSnapshot
		}
		if _, exists := cancellations[cancellation.ID]; exists {
			return ErrBadSnapshot
		}

		record := &cancelRecord{
			Cancellation: Cancellation{
				ID:         cancellation.ID,
				BookingID:  cancellation.BookingID,
				Units:      cancellation.Units,
				AcceptedAt: cancellation.AcceptedAt,
				Tier:       cancellation.Tier,
				Released:   cancellation.Released,
				Penalty:    cancellation.Penalty,
				Status:     cancellation.Status,
			},
			SnapshotPrice: cancellation.SnapshotPrice,
			ReleasedUnits: cancellation.ReleasedUnits,
			Computed:      cancellation.Computed,
		}
		cancellations[record.ID] = record
		history = append(history, record)
	}

	for id, window := range windows {
		if window.Remaining != window.Units-releasedByWindow[id] {
			return ErrBadSnapshot
		}
		if window.reserved > window.Remaining {
			return ErrBadSnapshot
		}
	}
	if decoded.NextCancellation < len(history) {
		decoded.NextCancellation = len(history)
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	w.windows = windows
	w.cancellations = cancellations
	w.history = history
	w.nextCancellation = decoded.NextCancellation
	w.billingAvailable = decoded.BillingAvailable
	return nil
}

type snapshotData struct {
	Windows          []windowSnapshot `json:"windows"`
	Cancellations    []cancelSnapshot `json:"cancellations"`
	NextCancellation int              `json:"next_cancellation"`
	BillingAvailable bool             `json:"billing_available"`
}

type windowSnapshot struct {
	ID           string `json:"id"`
	StartAt      int64  `json:"start_at"`
	PricePerUnit int64  `json:"price_per_unit"`
	Units        int    `json:"units"`
	Remaining    int    `json:"remaining"`
	CurrentPrice int64  `json:"current_price"`
}

type cancelSnapshot struct {
	ID            string `json:"id"`
	BookingID     string `json:"booking_id"`
	Units         int    `json:"units"`
	AcceptedAt    int64  `json:"accepted_at"`
	Tier          string `json:"tier"`
	Released      bool   `json:"released"`
	ReleasedUnits int    `json:"released_units"`
	Penalty       int64  `json:"penalty"`
	Status        string `json:"status"`
	SnapshotPrice int64  `json:"snapshot_price"`
	Computed      bool   `json:"computed"`
}

func classify(startAt, acceptedAt int64) string {
	lead := startAt - acceptedAt
	switch {
	case lead <= 0:
		return TierLate
	case lead >= FreeWindowLeadSeconds:
		return TierFree
	case lead >= StandardWindowLeadSeconds:
		return TierStandard
	case lead >= NarrowWindowLeadSeconds:
		return TierNarrow
	default:
		return TierLate
	}
}

func penaltyFor(tier string, units int, price int64) int64 {
	numerator, denominator := int64(0), int64(1)
	switch tier {
	case TierStandard:
		numerator, denominator = 1, 5
	case TierNarrow:
		numerator, denominator = 1, 2
	case TierLate:
		numerator, denominator = 1, 1
	default:
		return 0
	}
	return int64(units) * price * numerator / denominator
}

func validTier(tier string) bool {
	switch tier {
	case TierFree, TierStandard, TierNarrow, TierLate:
		return true
	default:
		return false
	}
}

func validStatus(status string) bool {
	switch status {
	case StatusAccepted, StatusReleased, StatusPendingRetry, StatusSettled:
		return true
	default:
		return false
	}
}
