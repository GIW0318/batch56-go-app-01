package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// ReasonCode identifies why a customer was placed on the restriction list.
type ReasonCode string

// Reason codes understood by the restriction book.
const (
	ReasonPaymentOverdue ReasonCode = "payment_overdue"
	ReasonRepeatedNoShow ReasonCode = "repeated_no_show"
	ReasonPolicyBreach   ReasonCode = "policy_breach"
)

// Appeal hold states.
const (
	HoldHeld      = "held"
	HoldConverted = "converted"
	HoldReleased  = "released"
)

// Appeal states.
const (
	AppealOpen     = "open"
	AppealApproved = "approved"
	AppealRejected = "rejected"
)

// Errors returned by RestrictionAppeal.
var (
	ErrUnknownReason   = errors.New("unknown restriction reason")
	ErrCapacityFull    = errors.New("capacity full")
	ErrAppealNotFound  = errors.New("appeal not found")
	ErrAppealResolved  = errors.New("appeal already resolved")
	ErrHoldNotFound    = errors.New("appeal hold not found")
	ErrHoldConverted   = errors.New("appeal hold already converted")
	ErrUnknownCustomer = errors.New("unknown customer")
)

// Restriction is the restriction-list record for one customer.
type Restriction struct {
	CustomerID string
	Reason     ReasonCode
	Active     bool
}

// Appeal is one appeal opened by a restricted customer.
type Appeal struct {
	ID         string
	CustomerID string
	Reason     ReasonCode
	Status     string
}

// AppealHold is a temporary capacity reservation tied to an open appeal.
type AppealHold struct {
	ID         string
	AppealID   string
	CustomerID string
	Slot       string
	ExpiresAt  time.Time
	Status     string
}

// Booking is a confirmed reservation.
type Booking struct {
	ID         string
	CustomerID string
	Slot       string
}

// Denial is the record produced when a restricted request is refused.
type Denial struct {
	CustomerID string
	Slot       string
	Reason     ReasonCode
	At         time.Time
}

// BookingResult carries either a confirmed booking or a denial record.
type BookingResult struct {
	Booking *Booking
	Denial  *Denial
}

// RestrictionAppeal tracks restrictions, appeals and the capacity held by them.
type RestrictionAppeal struct {
	mu sync.Mutex
}

// NewRestrictionBook returns an empty restriction book with the given capacity.
func NewRestrictionBook(capacity int) *RestrictionAppeal {
	return &RestrictionAppeal{}
}

// SubmitBooking accepts or refuses a reservation request from a customer.
func (r *RestrictionAppeal) SubmitBooking(customerID, slot string, now time.Time) (BookingResult, error) {
	return BookingResult{}, errNotImplemented
}

// ApplyRestriction puts a customer on the restriction list.
func (r *RestrictionAppeal) ApplyRestriction(customerID string, reason ReasonCode) error {
	return errNotImplemented
}

// LiftRestriction removes an active restriction from a customer.
func (r *RestrictionAppeal) LiftRestriction(customerID string) error {
	return errNotImplemented
}

// OpenAppeal opens an appeal for a restricted customer and returns its ID.
func (r *RestrictionAppeal) OpenAppeal(customerID string, reason ReasonCode) (string, error) {
	return "", errNotImplemented
}

// HoldSlot reserves capacity for the slot of an open appeal until an absolute time.
func (r *RestrictionAppeal) HoldSlot(appealID, slot string, now time.Time, ttl time.Duration) (AppealHold, error) {
	return AppealHold{}, errNotImplemented
}

// ResolveAppeal approves or rejects an appeal.
func (r *RestrictionAppeal) ResolveAppeal(appealID string, approve bool, now time.Time) error {
	return errNotImplemented
}

// ReleaseHold returns the capacity occupied by an appeal hold.
func (r *RestrictionAppeal) ReleaseHold(holdID string, now time.Time) error {
	return errNotImplemented
}

// DenialCount reports how many requests of a customer were refused.
func (r *RestrictionAppeal) DenialCount(customerID string) int {
	return 0
}

// RestrictionOf returns the restriction record of a customer.
func (r *RestrictionAppeal) RestrictionOf(customerID string) (Restriction, bool) {
	return Restriction{}, false
}

// AppealOf returns an appeal by ID.
func (r *RestrictionAppeal) AppealOf(appealID string) (Appeal, bool) {
	return Appeal{}, false
}

// HoldOf returns an appeal hold by ID.
func (r *RestrictionAppeal) HoldOf(holdID string) (AppealHold, bool) {
	return AppealHold{}, false
}

// CapacityUsed reports how much capacity is currently occupied.
func (r *RestrictionAppeal) CapacityUsed() int {
	return 0
}

// Bookings returns all confirmed bookings ordered by booking ID.
func (r *RestrictionAppeal) Bookings() []Booking {
	return nil
}

// ExpireHolds releases every hold whose absolute expiry has been reached.
func (r *RestrictionAppeal) ExpireHolds(now time.Time) int {
	return 0
}
