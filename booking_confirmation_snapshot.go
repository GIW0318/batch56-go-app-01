// Package task holds the booking confirmation snapshot store.
package task

import (
	"errors"
	"sync"
)

// Sentinel errors returned by the snapshot store.
var (
	ErrInvalidArgument     = errors.New("booking: invalid argument")
	ErrPriceVersionUnknown = errors.New("booking: price version unknown")
	ErrPriceVersionRetired = errors.New("booking: price version retired")
	ErrBookingUnknown      = errors.New("booking: booking unknown")
	ErrBookingState        = errors.New("booking: booking state does not allow operation")
	ErrSnapshotReadOnly    = errors.New("booking: snapshot is read-only")
	ErrManualReviewPending = errors.New("booking: manual review pending")
)

// BookingStatus is the lifecycle state of a booking.
type BookingStatus string

// Booking lifecycle states.
const (
	StatusDraft        BookingStatus = "draft"
	StatusConfirmed    BookingStatus = "confirmed"
	StatusRescheduling BookingStatus = "rescheduling"
	StatusRescheduled  BookingStatus = "rescheduled"
	StatusCompleted    BookingStatus = "completed"
)

// Audit reasons recorded with every frozen snapshot.
const (
	ReasonConfirmed           = "confirmed"
	ReasonRescheduled         = "rescheduled"
	ReasonPriceVersionRetired = "price-version-retired"
)

// PriceVersion is a registered price list version.
type PriceVersion struct {
	ID                string
	NightlyPrice      int
	CancelWindowHours int
	ServiceMinutes    int
}

// ConfirmationSnapshot is the immutable confirmation record of a booking.
type ConfirmationSnapshot struct {
	BookingID         string
	Version           int
	PriceVersionID    string
	NightlyPrice      int
	CancelWindowHours int
	ServiceMinutes    int
	ConfirmedAt       int64
}

// AuditEntry records one frozen snapshot version.
type AuditEntry struct {
	Version        int
	PriceVersionID string
	NightlyPrice   int
	Reason         string
}

// RescheduleOutcome reports the result of a reschedule attempt.
type RescheduleOutcome struct {
	Status       BookingStatus
	Snapshot     ConfirmationSnapshot
	ManualReview bool
	Reason       string
}

// SnapshotStore keeps price versions and frozen confirmation snapshots.
type SnapshotStore struct {
	mu       sync.Mutex
	prices   map[string]PriceVersion
	retired  map[string]bool
	bookings map[string]*bookingRecord
}

type bookingRecord struct {
	status       BookingStatus
	current      ConfirmationSnapshot
	history      []AuditEntry
	reviewOpen   bool
	reviewReason string
}

// NewSnapshotStore returns an empty snapshot store.
func NewSnapshotStore() *SnapshotStore {
	return &SnapshotStore{
		prices:   make(map[string]PriceVersion),
		retired:  make(map[string]bool),
		bookings: make(map[string]*bookingRecord),
	}
}

// CreateBooking registers a draft booking.
func (s *SnapshotStore) CreateBooking(bookingID string) error {
	if bookingID == "" {
		return ErrInvalidArgument
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.bookings[bookingID]; ok {
		return ErrInvalidArgument
	}
	s.bookings[bookingID] = &bookingRecord{status: StatusDraft}
	return nil
}

// RegisterPriceVersion registers a price list version.
func (s *SnapshotStore) RegisterPriceVersion(v PriceVersion) error {
	if v.ID == "" || v.NightlyPrice <= 0 || v.CancelWindowHours < 0 || v.ServiceMinutes <= 0 {
		return ErrInvalidArgument
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.prices[v.ID]; ok {
		return ErrInvalidArgument
	}
	s.prices[v.ID] = v
	return nil
}

// RetirePriceVersion retires a price list version.
func (s *SnapshotStore) RetirePriceVersion(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.prices[id]; !ok {
		return ErrPriceVersionUnknown
	}
	s.retired[id] = true
	return nil
}

// GuardPriceVersion reports whether a price version may be used for a new confirmation.
func (s *SnapshotStore) GuardPriceVersion(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.guardPriceVersionLocked(id)
}

func (s *SnapshotStore) guardPriceVersionLocked(id string) error {
	if _, ok := s.prices[id]; !ok {
		return ErrPriceVersionUnknown
	}
	if s.retired[id] {
		return ErrPriceVersionRetired
	}
	return nil
}

// ConfirmBooking confirms a booking and freezes its terms.
func (s *SnapshotStore) ConfirmBooking(bookingID, priceVersionID string, at int64) (ConfirmationSnapshot, error) {
	if bookingID == "" || priceVersionID == "" {
		return ConfirmationSnapshot{}, ErrInvalidArgument
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.bookings[bookingID]
	if ok && len(record.history) > 0 {
		return record.current, nil
	}

	// All validation happens before any state change: a rejected
	// confirmation leaves no booking record or partial snapshot.
	price, err := s.activePriceLocked(priceVersionID)
	if err != nil {
		return ConfirmationSnapshot{}, err
	}

	if !ok {
		record = &bookingRecord{}
		s.bookings[bookingID] = record
	}
	snapshot := ConfirmationSnapshot{
		BookingID:         bookingID,
		Version:           1,
		PriceVersionID:    price.ID,
		NightlyPrice:      price.NightlyPrice,
		CancelWindowHours: price.CancelWindowHours,
		ServiceMinutes:    price.ServiceMinutes,
		ConfirmedAt:       at,
	}
	record.current = snapshot
	record.history = []AuditEntry{{
		Version:        snapshot.Version,
		PriceVersionID: snapshot.PriceVersionID,
		NightlyPrice:   snapshot.NightlyPrice,
		Reason:         ReasonConfirmed,
	}}
	record.status = StatusConfirmed
	return snapshot, nil
}

// ReconfirmBooking returns the already frozen snapshot of a booking.
func (s *SnapshotStore) ReconfirmBooking(bookingID string) (ConfirmationSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, err := s.confirmedRecordLocked(bookingID)
	if err != nil {
		return ConfirmationSnapshot{}, err
	}
	return record.current, nil
}

// FreezeSnapshot returns the frozen snapshot of a booking.
func (s *SnapshotStore) FreezeSnapshot(bookingID string) (ConfirmationSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, err := s.confirmedRecordLocked(bookingID)
	if err != nil {
		return ConfirmationSnapshot{}, err
	}
	return record.current, nil
}

// AmendSnapshot requests an amendment of a frozen snapshot.
// Frozen snapshots are immutable: every amendment request is rejected.
func (s *SnapshotStore) AmendSnapshot(bookingID string, nightlyPrice int) (ConfirmationSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.bookings[bookingID]
	if !ok || len(record.history) == 0 {
		return ConfirmationSnapshot{}, ErrBookingUnknown
	}
	return ConfirmationSnapshot{}, ErrSnapshotReadOnly
}

// QuoteChange returns the price difference against the frozen snapshot.
func (s *SnapshotStore) QuoteChange(bookingID, newPriceVersionID string) (int, error) {
	if bookingID == "" || newPriceVersionID == "" {
		return 0, ErrInvalidArgument
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.bookings[bookingID]
	if !ok {
		return 0, ErrBookingUnknown
	}
	if len(record.history) == 0 {
		return 0, ErrBookingState
	}
	newPrice, ok := s.prices[newPriceVersionID]
	if !ok {
		return 0, ErrPriceVersionUnknown
	}
	return newPrice.NightlyPrice - record.current.NightlyPrice, nil
}

// RescheduleBooking reschedules a confirmed booking.
func (s *SnapshotStore) RescheduleBooking(bookingID, newPriceVersionID string, at int64) (RescheduleOutcome, error) {
	if bookingID == "" || newPriceVersionID == "" {
		return RescheduleOutcome{}, ErrInvalidArgument
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.bookings[bookingID]
	if !ok {
		return RescheduleOutcome{}, ErrBookingUnknown
	}
	if record.status == StatusDraft || record.status == StatusCompleted {
		return RescheduleOutcome{}, ErrBookingState
	}
	if record.reviewOpen {
		return RescheduleOutcome{}, ErrManualReviewPending
	}

	// A retired original price version cannot be silently swapped for another
	// price list: the booking parks in manual review and keeps its old terms.
	if s.retired[record.current.PriceVersionID] {
		record.status = StatusRescheduling
		record.reviewOpen = true
		record.reviewReason = ReasonPriceVersionRetired
		return RescheduleOutcome{
			Status:       StatusRescheduling,
			Snapshot:     record.current,
			ManualReview: true,
			Reason:       ReasonPriceVersionRetired,
		}, nil
	}

	newPrice, err := s.activePriceLocked(newPriceVersionID)
	if err != nil {
		return RescheduleOutcome{}, err
	}

	snapshot := ConfirmationSnapshot{
		BookingID:         bookingID,
		Version:           record.current.Version + 1,
		PriceVersionID:    newPrice.ID,
		NightlyPrice:      newPrice.NightlyPrice,
		CancelWindowHours: newPrice.CancelWindowHours,
		ServiceMinutes:    newPrice.ServiceMinutes,
		ConfirmedAt:       at,
	}
	record.current = snapshot
	record.history = append(record.history, AuditEntry{
		Version:        snapshot.Version,
		PriceVersionID: snapshot.PriceVersionID,
		NightlyPrice:   snapshot.NightlyPrice,
		Reason:         ReasonRescheduled,
	})
	record.status = StatusRescheduled
	return RescheduleOutcome{
		Status:       StatusRescheduled,
		Snapshot:     snapshot,
		ManualReview: false,
	}, nil
}

// FulfillBooking completes a booking under its frozen snapshot.
func (s *SnapshotStore) FulfillBooking(bookingID string) (ConfirmationSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.bookings[bookingID]
	if !ok {
		return ConfirmationSnapshot{}, ErrBookingUnknown
	}
	// A booking parked in manual review still carries its original frozen
	// snapshot, so fulfillment proceeds under those original terms.
	if record.status != StatusConfirmed &&
		record.status != StatusRescheduled &&
		!(record.status == StatusRescheduling && record.reviewOpen) {
		return ConfirmationSnapshot{}, ErrBookingState
	}
	record.status = StatusCompleted
	record.reviewOpen = false
	record.reviewReason = ""
	return record.current, nil
}

// CancelDeadline returns the cancellation deadline in seconds since the epoch.
// It is derived from the frozen snapshot alone and never follows later price changes.
func (s *SnapshotStore) CancelDeadline(bookingID string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, err := s.confirmedRecordLocked(bookingID)
	if err != nil {
		return 0, err
	}
	return record.current.ConfirmedAt + int64(record.current.CancelWindowHours)*3600, nil
}

// AuditSnapshot returns the frozen snapshot history of a booking in version order.
func (s *SnapshotStore) AuditSnapshot(bookingID string) ([]AuditEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.bookings[bookingID]
	if !ok {
		return nil, ErrBookingUnknown
	}
	audit := make([]AuditEntry, len(record.history))
	copy(audit, record.history)
	return audit, nil
}

// StatusOf returns the current status of a booking.
func (s *SnapshotStore) StatusOf(bookingID string) (BookingStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.bookings[bookingID]
	if !ok {
		return "", ErrBookingUnknown
	}
	return record.status, nil
}

func (s *SnapshotStore) activePriceLocked(id string) (PriceVersion, error) {
	price, ok := s.prices[id]
	if !ok {
		return PriceVersion{}, ErrPriceVersionUnknown
	}
	if s.retired[id] {
		return PriceVersion{}, ErrPriceVersionRetired
	}
	return price, nil
}

func (s *SnapshotStore) confirmedRecordLocked(bookingID string) (*bookingRecord, error) {
	record, ok := s.bookings[bookingID]
	if !ok || len(record.history) == 0 {
		return nil, ErrBookingUnknown
	}
	return record, nil
}
