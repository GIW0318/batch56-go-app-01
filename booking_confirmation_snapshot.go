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

var errNotImplemented = errors.New("booking: not implemented")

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
	return &SnapshotStore{}
}

// CreateBooking registers a draft booking.
func (s *SnapshotStore) CreateBooking(bookingID string) error {
	return errNotImplemented
}

// RegisterPriceVersion registers a price list version.
func (s *SnapshotStore) RegisterPriceVersion(v PriceVersion) error {
	return errNotImplemented
}

// RetirePriceVersion retires a price list version.
func (s *SnapshotStore) RetirePriceVersion(id string) error {
	return errNotImplemented
}

// GuardPriceVersion reports whether a price version may be used for a new confirmation.
func (s *SnapshotStore) GuardPriceVersion(id string) error {
	return errNotImplemented
}

// ConfirmBooking confirms a booking and freezes its terms.
func (s *SnapshotStore) ConfirmBooking(bookingID, priceVersionID string, at int64) (ConfirmationSnapshot, error) {
	return ConfirmationSnapshot{}, errNotImplemented
}

// ReconfirmBooking returns the already frozen snapshot of a booking.
func (s *SnapshotStore) ReconfirmBooking(bookingID string) (ConfirmationSnapshot, error) {
	return ConfirmationSnapshot{}, errNotImplemented
}

// FreezeSnapshot returns the frozen snapshot of a booking.
func (s *SnapshotStore) FreezeSnapshot(bookingID string) (ConfirmationSnapshot, error) {
	return ConfirmationSnapshot{}, errNotImplemented
}

// AmendSnapshot requests an amendment of a frozen snapshot.
func (s *SnapshotStore) AmendSnapshot(bookingID string, nightlyPrice int) (ConfirmationSnapshot, error) {
	return ConfirmationSnapshot{}, errNotImplemented
}

// QuoteChange returns the price difference against the frozen snapshot.
func (s *SnapshotStore) QuoteChange(bookingID, newPriceVersionID string) (int, error) {
	return 0, errNotImplemented
}

// RescheduleBooking reschedules a confirmed booking.
func (s *SnapshotStore) RescheduleBooking(bookingID, newPriceVersionID string, at int64) (RescheduleOutcome, error) {
	return RescheduleOutcome{}, errNotImplemented
}

// FulfillBooking completes a booking under its frozen snapshot.
func (s *SnapshotStore) FulfillBooking(bookingID string) (ConfirmationSnapshot, error) {
	return ConfirmationSnapshot{}, errNotImplemented
}

// CancelDeadline returns the cancellation deadline in seconds since the epoch.
func (s *SnapshotStore) CancelDeadline(bookingID string) (int64, error) {
	return 0, errNotImplemented
}

// AuditSnapshot returns the frozen snapshot history of a booking.
func (s *SnapshotStore) AuditSnapshot(bookingID string) ([]AuditEntry, error) {
	return nil, errNotImplemented
}

// StatusOf returns the current status of a booking.
func (s *SnapshotStore) StatusOf(bookingID string) (BookingStatus, error) {
	return "", errNotImplemented
}
