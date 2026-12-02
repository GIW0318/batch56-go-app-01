package task

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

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
	ErrInvalidTTL      = errors.New("hold ttl must be positive")
)

// knownReasons is the closed set of reason codes accepted by the book.
var knownReasons = map[ReasonCode]struct{}{
	ReasonPaymentOverdue: {},
	ReasonRepeatedNoShow: {},
	ReasonPolicyBreach:   {},
}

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

	capacity     int
	restrictions map[string]*Restriction
	denials      map[string][]Denial
	appeals      map[string]*Appeal
	holds        map[string]*AppealHold
	bookings     []*Booking

	appealSeq  int
	holdSeq    int
	bookingSeq int
}

// NewRestrictionBook returns an empty restriction book with the given capacity.
func NewRestrictionBook(capacity int) *RestrictionAppeal {
	return &RestrictionAppeal{
		capacity:     capacity,
		restrictions: make(map[string]*Restriction),
		denials:      make(map[string][]Denial),
		appeals:      make(map[string]*Appeal),
		holds:        make(map[string]*AppealHold),
	}
}

// validReason reports whether reason belongs to the predefined reason set.
func validReason(reason ReasonCode) bool {
	_, ok := knownReasons[reason]
	return ok
}

// occupied must be called with mu held. It counts confirmed bookings plus
// in-flight (held) reservations against the shared capacity.
func (r *RestrictionAppeal) occupied() int {
	used := len(r.bookings)
	for _, hold := range r.holds {
		if hold.Status == HoldHeld {
			used++
		}
	}
	return used
}

// SubmitBooking accepts or refuses a reservation request from a customer.
func (r *RestrictionAppeal) SubmitBooking(customerID, slot string, now time.Time) (BookingResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	// A restricted customer never reaches capacity accounting: the request is
	// recorded as a denial and no booking, hold or capacity state is touched.
	if restriction, ok := r.restrictions[customerID]; ok && restriction.Active {
		denial := Denial{
			CustomerID: customerID,
			Slot:       slot,
			Reason:     restriction.Reason,
			At:         now,
		}
		r.denials[customerID] = append(r.denials[customerID], denial)
		return BookingResult{Denial: &denial}, nil
	}

	if r.occupied() >= r.capacity {
		return BookingResult{}, ErrCapacityFull
	}

	r.bookingSeq++
	booking := &Booking{
		ID:         fmt.Sprintf("booking-%06d", r.bookingSeq),
		CustomerID: customerID,
		Slot:       slot,
	}
	r.bookings = append(r.bookings, booking)
	return BookingResult{Booking: booking}, nil
}

// ApplyRestriction puts a customer on the restriction list.
func (r *RestrictionAppeal) ApplyRestriction(customerID string, reason ReasonCode) error {
	if !validReason(reason) {
		return ErrUnknownReason
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if restriction, ok := r.restrictions[customerID]; ok {
		restriction.Reason = reason
		restriction.Active = true
		return nil
	}
	r.restrictions[customerID] = &Restriction{
		CustomerID: customerID,
		Reason:     reason,
		Active:     true,
	}
	return nil
}

// LiftRestriction removes an active restriction from a customer.
func (r *RestrictionAppeal) LiftRestriction(customerID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	restriction, ok := r.restrictions[customerID]
	if !ok {
		return ErrUnknownCustomer
	}
	restriction.Active = false
	return nil
}

// OpenAppeal opens an appeal for a restricted customer and returns its ID.
func (r *RestrictionAppeal) OpenAppeal(customerID string, reason ReasonCode) (string, error) {
	if !validReason(reason) {
		return "", ErrUnknownReason
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	restriction, ok := r.restrictions[customerID]
	if !ok || !restriction.Active {
		return "", ErrUnknownCustomer
	}

	r.appealSeq++
	appealID := fmt.Sprintf("appeal-%06d", r.appealSeq)
	r.appeals[appealID] = &Appeal{
		ID:         appealID,
		CustomerID: customerID,
		Reason:     reason,
		Status:     AppealOpen,
	}
	return appealID, nil
}

// HoldSlot reserves capacity for the slot of an open appeal until an absolute time.
func (r *RestrictionAppeal) HoldSlot(appealID, slot string, now time.Time, ttl time.Duration) (AppealHold, error) {
	if ttl <= 0 {
		return AppealHold{}, ErrInvalidTTL
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	appeal, ok := r.appeals[appealID]
	if !ok {
		return AppealHold{}, ErrAppealNotFound
	}
	if appeal.Status != AppealOpen {
		return AppealHold{}, ErrAppealResolved
	}

	// Holds count toward shared capacity while they are in flight.
	if r.occupied() >= r.capacity {
		return AppealHold{}, ErrCapacityFull
	}

	r.holdSeq++
	hold := &AppealHold{
		ID:         fmt.Sprintf("hold-%06d", r.holdSeq),
		AppealID:   appealID,
		CustomerID: appeal.CustomerID,
		Slot:       slot,
		ExpiresAt:  now.Add(ttl),
		Status:     HoldHeld,
	}
	r.holds[hold.ID] = hold
	return *hold, nil
}

// ResolveAppeal approves or rejects an appeal.
func (r *RestrictionAppeal) ResolveAppeal(appealID string, approve bool, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	appeal, ok := r.appeals[appealID]
	if !ok {
		return ErrAppealNotFound
	}
	if appeal.Status != AppealOpen {
		return ErrAppealResolved
	}

	if approve {
		appeal.Status = AppealApproved
		// Every still-held slot becomes a confirmed booking; the capacity it
		// already occupies is simply reclassified, never double counted.
		for _, hold := range r.holds {
			if hold.AppealID != appealID || hold.Status != HoldHeld {
				continue
			}
			hold.Status = HoldConverted
			r.bookingSeq++
			r.bookings = append(r.bookings, &Booking{
				ID:         fmt.Sprintf("booking-%06d", r.bookingSeq),
				CustomerID: hold.CustomerID,
				Slot:       hold.Slot,
			})
		}
		return nil
	}

	appeal.Status = AppealRejected
	// Rejecting closes the appeal, returns held capacity and books one denial
	// for this decision. Holds already expired or released are simply skipped.
	for _, hold := range r.holds {
		if hold.AppealID == appealID && hold.Status == HoldHeld {
			hold.Status = HoldReleased
		}
	}
	r.denials[appeal.CustomerID] = append(r.denials[appeal.CustomerID], Denial{
		CustomerID: appeal.CustomerID,
		Reason:     appeal.Reason,
		At:         now,
	})
	return nil
}

// ReleaseHold returns the capacity occupied by an appeal hold.
func (r *RestrictionAppeal) ReleaseHold(holdID string, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	hold, ok := r.holds[holdID]
	if !ok {
		return ErrHoldNotFound
	}
	switch hold.Status {
	case HoldHeld:
		hold.Status = HoldReleased
		return nil
	case HoldConverted:
		return ErrHoldConverted
	default:
		// Already released: idempotent success, capacity is not returned twice.
		return nil
	}
}

// DenialCount reports how many requests of a customer were refused.
func (r *RestrictionAppeal) DenialCount(customerID string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.denials[customerID])
}

// RestrictionOf returns the restriction record of a customer.
func (r *RestrictionAppeal) RestrictionOf(customerID string) (Restriction, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	restriction, ok := r.restrictions[customerID]
	if !ok {
		return Restriction{}, false
	}
	return *restriction, true
}

// AppealOf returns an appeal by ID.
func (r *RestrictionAppeal) AppealOf(appealID string) (Appeal, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	appeal, ok := r.appeals[appealID]
	if !ok {
		return Appeal{}, false
	}
	return *appeal, true
}

// HoldOf returns an appeal hold by ID.
func (r *RestrictionAppeal) HoldOf(holdID string) (AppealHold, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	hold, ok := r.holds[holdID]
	if !ok {
		return AppealHold{}, false
	}
	return *hold, true
}

// CapacityUsed reports how much capacity is currently occupied.
func (r *RestrictionAppeal) CapacityUsed() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.occupied()
}

// Bookings returns all confirmed bookings ordered by booking ID.
func (r *RestrictionAppeal) Bookings() []Booking {
	r.mu.Lock()
	defer r.mu.Unlock()
	bookings := make([]Booking, 0, len(r.bookings))
	for _, booking := range r.bookings {
		bookings = append(bookings, *booking)
	}
	return bookings
}

// Denials returns the denial ledger of a customer in occurrence order.
func (r *RestrictionAppeal) Denials(customerID string) []Denial {
	r.mu.Lock()
	defer r.mu.Unlock()
	records := r.denials[customerID]
	out := make([]Denial, len(records))
	copy(out, records)
	return out
}

// ExpireHolds releases every hold whose absolute expiry has been reached.
func (r *RestrictionAppeal) ExpireHolds(now time.Time) int {
	r.mu.Lock()
	defer r.mu.Unlock()

	released := 0
	for _, hold := range r.holds {
		if hold.Status == HoldHeld && !now.Before(hold.ExpiresAt) {
			hold.Status = HoldReleased
			released++
		}
	}
	return released
}
