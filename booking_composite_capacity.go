package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
	limits   map[string]map[string]int
	services map[string]map[string]ServiceSpec
	bookings map[string]*CompositeBooking
	order    []string
	seq      int
}

// NewCapacityBook creates an empty capacity book.
func NewCapacityBook() *CapacityBook {
	return &CapacityBook{
		limits:   make(map[string]map[string]int),
		services: make(map[string]map[string]ServiceSpec),
		bookings: make(map[string]*CompositeBooking),
	}
}

// DeclareDimensions declares the capacity dimensions of one resource.
func (b *CapacityBook) DeclareDimensions(resourceID string, limits []DimUsage) error {
	return errNotImplemented
}

// DefineService registers a service definition under one resource.
func (b *CapacityBook) DefineService(resourceID string, spec ServiceSpec) error {
	return errNotImplemented
}

// SetExclusive marks a service as exclusive on its resource.
func (b *CapacityBook) SetExclusive(resourceID, serviceID string) error {
	return errNotImplemented
}

// CheckComposite checks whether a composite fits without reserving it.
func (b *CapacityBook) CheckComposite(resourceID string, serviceIDs []string) (CapacityVector, error) {
	return CapacityVector{}, errNotImplemented
}

// ReserveComposite reserves a composite in one atomic step.
func (b *CapacityBook) ReserveComposite(resourceID string, serviceIDs []string) (string, error) {
	return "", errNotImplemented
}

// ConfirmComposite moves a reserved composite to confirmed.
func (b *CapacityBook) ConfirmComposite(bookingID string) error {
	return errNotImplemented
}

// FulfillComposite marks a confirmed composite as fulfilled.
func (b *CapacityBook) FulfillComposite(bookingID string) error {
	return errNotImplemented
}

// ReleaseComposite cancels a composite and returns its reserved amounts.
func (b *CapacityBook) ReleaseComposite(bookingID string) error {
	return errNotImplemented
}

// LowerCapacity rewrites the per-dimension limits of one resource.
func (b *CapacityBook) LowerCapacity(resourceID string, limits []DimUsage) error {
	return errNotImplemented
}

// RecomputeAvailable returns the remaining amount of every dimension.
func (b *CapacityBook) RecomputeAvailable(resourceID string) (CapacityVector, error) {
	return CapacityVector{}, errNotImplemented
}

// Booking returns one booking by identifier.
func (b *CapacityBook) Booking(bookingID string) (CompositeBooking, bool) {
	return CompositeBooking{}, false
}

// BookingsFor returns the booking identifiers of one resource in creation order.
func (b *CapacityBook) BookingsFor(resourceID string) []string {
	return nil
}
