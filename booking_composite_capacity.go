package task

import (
	"errors"
	"fmt"
	"sync"
)

var (
	ErrUnknownResource    = errors.New("capacity book: unknown resource")
	ErrResourceExists     = errors.New("capacity book: resource already declared")
	ErrInvalidDimensions  = errors.New("capacity book: invalid dimension set")
	ErrDuplicateDimension = errors.New("capacity book: duplicate dimension")
	ErrServiceExists      = errors.New("capacity book: service already defined")
	ErrUndefinedDimension = errors.New("capacity book: service uses an undefined dimension")
	ErrCapacityExceeded   = errors.New("capacity book: dimension capacity exceeded")
	ErrExclusiveConflict  = errors.New("capacity book: exclusive service conflict")
	ErrBookingNotFound    = errors.New("capacity book: booking not found")
	ErrInvalidState       = errors.New("capacity book: invalid booking state")
)

// Booking states.
const (
	BookingReserved  = "reserved"
	BookingConfirmed = "confirmed"
	BookingFulfilled = "fulfilled"
	BookingCancelled = "cancelled"
)

// DimUsage is one dimension and the amount consumed or allowed on it.
type DimUsage struct {
	Name   string
	Amount int
}

// CapacityVector holds the per-dimension amount of one resource.
type CapacityVector struct {
	Values map[string]int
}

// ServiceSpec describes what one service consumes on every capacity dimension.
type ServiceSpec struct {
	ID        string
	Dims      []DimUsage
	Exclusive bool
}

// CompositeBooking is one all-or-nothing reservation of several services on a resource.
type CompositeBooking struct {
	ID         string
	ResourceID string
	ServiceIDs []string
	Consumed   []DimUsage
	Exclusive  bool
	State      string
}

// CapacityBook keeps declared dimensions, service definitions and composite bookings.
type CapacityBook struct {
	mu       sync.RWMutex
	limits   map[string]map[string]int
	services map[string]map[string]ServiceSpec
	// exclusivePending records resources where an exclusive service has been
	// registered while ordinary composites were still active. The flag blocks
	// new ordinary entries but never evicts the composites already on site.
	exclusivePending map[string]bool
	bookings         map[string]*CompositeBooking
	order            []string
	seq              int
}

// NewCapacityBook creates an empty capacity book.
func NewCapacityBook() *CapacityBook {
	return &CapacityBook{
		limits:           make(map[string]map[string]int),
		services:         make(map[string]map[string]ServiceSpec),
		exclusivePending: make(map[string]bool),
		bookings:         make(map[string]*CompositeBooking),
	}
}

// DeclareDimensions declares the capacity dimensions of one resource.
func (b *CapacityBook) DeclareDimensions(resourceID string, limits []DimUsage) error {
	if len(limits) == 0 {
		return ErrInvalidDimensions
	}
	seen := make(map[string]struct{}, len(limits))
	declared := make(map[string]int, len(limits))
	for _, dim := range limits {
		if dim.Name == "" || dim.Amount <= 0 {
			return ErrInvalidDimensions
		}
		if _, ok := seen[dim.Name]; ok {
			return ErrDuplicateDimension
		}
		seen[dim.Name] = struct{}{}
		declared[dim.Name] = dim.Amount
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.limits[resourceID]; ok {
		return ErrResourceExists
	}
	b.limits[resourceID] = declared
	b.services[resourceID] = make(map[string]ServiceSpec)
	return nil
}

// DefineService registers a service definition under one resource.
func (b *CapacityBook) DefineService(resourceID string, spec ServiceSpec) error {
	if spec.ID == "" {
		return ErrInvalidDimensions
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	resourceLimits, ok := b.limits[resourceID]
	if !ok {
		return ErrUnknownResource
	}
	if _, exists := b.services[resourceID][spec.ID]; exists {
		return ErrServiceExists
	}

	dims := make(map[string]int, len(spec.Dims))
	seen := make(map[string]struct{}, len(spec.Dims))
	for _, dim := range spec.Dims {
		if dim.Name == "" {
			return ErrInvalidDimensions
		}
		if _, declared := resourceLimits[dim.Name]; !declared {
			return ErrUndefinedDimension
		}
		if dim.Amount < 0 {
			return ErrInvalidDimensions
		}
		if _, repeated := seen[dim.Name]; repeated {
			return ErrDuplicateDimension
		}
		seen[dim.Name] = struct{}{}
		dims[dim.Name] = dim.Amount
	}

	stored := ServiceSpec{
		ID:        spec.ID,
		Exclusive: spec.Exclusive,
		Dims:      make([]DimUsage, 0, len(dims)),
	}
	for name, amount := range dims {
		stored.Dims = append(stored.Dims, DimUsage{Name: name, Amount: amount})
	}
	b.services[resourceID][spec.ID] = stored
	return nil
}

// SetExclusive marks a service as exclusive on its resource. It never removes
// ordinary composites that are already active; only new entries are blocked.
func (b *CapacityBook) SetExclusive(resourceID, serviceID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	resourceServices, ok := b.services[resourceID]
	if !ok {
		return ErrUnknownResource
	}
	spec, ok := resourceServices[serviceID]
	if !ok {
		return ErrUnknownResource
	}
	spec.Exclusive = true
	resourceServices[serviceID] = spec
	b.exclusivePending[resourceID] = true
	return nil
}

type evaluation struct {
	consumed  []DimUsage
	exclusive bool
	remaining CapacityVector
}

// evaluateLocked performs the all-or-nothing composite check. The caller must hold b.mu.
func (b *CapacityBook) evaluateLocked(resourceID string, serviceIDs []string) (evaluation, error) {
	result := evaluation{remaining: CapacityVector{Values: map[string]int{}}}

	if len(serviceIDs) == 0 {
		return result, ErrInvalidDimensions
	}
	resourceLimits, ok := b.limits[resourceID]
	if !ok {
		return result, ErrUnknownResource
	}
	resourceServices, ok := b.services[resourceID]
	if !ok {
		return result, ErrUnknownResource
	}

	total := make(map[string]int, len(resourceLimits))
	exclusiveCount := 0
	for _, serviceID := range serviceIDs {
		spec, exists := resourceServices[serviceID]
		if !exists {
			return result, ErrUnknownResource
		}
		if spec.Exclusive {
			result.exclusive = true
			exclusiveCount++
		}
		for _, dim := range spec.Dims {
			total[dim.Name] += dim.Amount
		}
	}

	// An exclusive service can only occupy the hall on its own.
	if result.exclusive && (len(serviceIDs) > 1 || exclusiveCount > 1) {
		return result, ErrExclusiveConflict
	}

	activeCount := 0
	activeExclusive := false
	activeUsed := make(map[string]int, len(resourceLimits))
	for _, booking := range b.bookings {
		if booking.ResourceID != resourceID || !isActive(booking.State) {
			continue
		}
		activeCount++
		if booking.Exclusive {
			activeExclusive = true
		}
		for _, dim := range booking.Consumed {
			activeUsed[dim.Name] += dim.Amount
		}
	}
	if activeCount > 0 {
		switch {
		case result.exclusive || activeExclusive:
			return result, ErrExclusiveConflict
		case b.exclusivePending[resourceID]:
			// An exclusive service is waiting for the hall; new ordinary
			// composites are held back until the active ones finish.
			return result, ErrExclusiveConflict
		}
	}

	for name, limit := range resourceLimits {
		if activeUsed[name]+total[name] > limit {
			return result, ErrCapacityExceeded
		}
	}

	result.consumed = make([]DimUsage, 0, len(total))
	for name, amount := range total {
		result.consumed = append(result.consumed, DimUsage{Name: name, Amount: amount})
	}
	for name, limit := range resourceLimits {
		result.remaining.Values[name] = limit - activeUsed[name] - total[name]
	}
	return result, nil
}

func isActive(state string) bool {
	return state == BookingReserved || state == BookingConfirmed
}

// CheckComposite checks whether a composite fits without reserving it.
func (b *CapacityBook) CheckComposite(resourceID string, serviceIDs []string) (CapacityVector, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	result, err := b.evaluateLocked(resourceID, serviceIDs)
	if err != nil {
		return CapacityVector{}, err
	}
	return result.remaining, nil
}

// ReserveComposite reserves a composite in one atomic step.
func (b *CapacityBook) ReserveComposite(resourceID string, serviceIDs []string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	result, err := b.evaluateLocked(resourceID, serviceIDs)
	if err != nil {
		return "", err
	}

	b.seq++
	bookingID := fmt.Sprintf("booking-%d", b.seq)
	b.bookings[bookingID] = &CompositeBooking{
		ID:         bookingID,
		ResourceID: resourceID,
		ServiceIDs: append([]string(nil), serviceIDs...),
		Consumed:   append([]DimUsage(nil), result.consumed...),
		Exclusive:  result.exclusive,
		State:      BookingReserved,
	}
	b.order = append(b.order, bookingID)
	return bookingID, nil
}

// ConfirmComposite moves a reserved composite to confirmed.
func (b *CapacityBook) ConfirmComposite(bookingID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	booking, ok := b.bookings[bookingID]
	if !ok {
		return ErrBookingNotFound
	}
	if booking.State != BookingReserved {
		return ErrInvalidState
	}
	booking.State = BookingConfirmed
	return nil
}

// FulfillComposite marks a confirmed composite as fulfilled.
func (b *CapacityBook) FulfillComposite(bookingID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	booking, ok := b.bookings[bookingID]
	if !ok {
		return ErrBookingNotFound
	}
	if booking.State != BookingConfirmed {
		return ErrInvalidState
	}
	booking.State = BookingFulfilled
	return nil
}

// ReleaseComposite cancels a composite and returns its reserved amounts.
// Releasing relies on the per-dimension snapshot stored at reservation time,
// so later service-definition changes never alter what this booking gives back.
func (b *CapacityBook) ReleaseComposite(bookingID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	booking, ok := b.bookings[bookingID]
	if !ok {
		return ErrBookingNotFound
	}
	if !isActive(booking.State) {
		return ErrInvalidState
	}
	booking.State = BookingCancelled
	return nil
}

// LowerCapacity rewrites the per-dimension limits of one resource without
// touching existing composites.
func (b *CapacityBook) LowerCapacity(resourceID string, limits []DimUsage) error {
	if len(limits) == 0 {
		return ErrInvalidDimensions
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	resourceLimits, ok := b.limits[resourceID]
	if !ok {
		return ErrUnknownResource
	}
	updated := make(map[string]int, len(resourceLimits))
	for name, amount := range resourceLimits {
		updated[name] = amount
	}
	seen := make(map[string]struct{}, len(limits))
	for _, dim := range limits {
		if dim.Name == "" {
			return ErrInvalidDimensions
		}
		if _, declared := resourceLimits[dim.Name]; !declared {
			return ErrUndefinedDimension
		}
		if dim.Amount <= 0 {
			return ErrInvalidDimensions
		}
		if _, repeated := seen[dim.Name]; repeated {
			return ErrDuplicateDimension
		}
		seen[dim.Name] = struct{}{}
		updated[dim.Name] = dim.Amount
	}
	b.limits[resourceID] = updated
	return nil
}

// RecomputeAvailable returns the remaining amount of every dimension, counting
// only reserved and confirmed composites against the current limits.
func (b *CapacityBook) RecomputeAvailable(resourceID string) (CapacityVector, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	resourceLimits, ok := b.limits[resourceID]
	if !ok {
		return CapacityVector{}, ErrUnknownResource
	}
	used := make(map[string]int, len(resourceLimits))
	for _, booking := range b.bookings {
		if booking.ResourceID != resourceID || !isActive(booking.State) {
			continue
		}
		for _, dim := range booking.Consumed {
			used[dim.Name] += dim.Amount
		}
	}

	vector := CapacityVector{Values: make(map[string]int, len(resourceLimits))}
	for name, limit := range resourceLimits {
		vector.Values[name] = limit - used[name]
	}
	return vector, nil
}

// Booking returns one booking by identifier.
func (b *CapacityBook) Booking(bookingID string) (CompositeBooking, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	booking, ok := b.bookings[bookingID]
	if !ok {
		return CompositeBooking{}, false
	}
	return *booking, true
}

// BookingsFor returns the booking identifiers of one resource in creation order.
func (b *CapacityBook) BookingsFor(resourceID string) []string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	ids := make([]string, 0)
	for _, bookingID := range b.order {
		if booking, ok := b.bookings[bookingID]; ok && booking.ResourceID == resourceID {
			ids = append(ids, bookingID)
		}
	}
	return ids
}
