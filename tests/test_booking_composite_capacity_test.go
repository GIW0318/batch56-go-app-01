package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-booking-06"
)

const bookingHall = "hall"

func newHallBook(t *testing.T) *impl.CapacityBook {
	t.Helper()
	b := impl.NewCapacityBook()
	if err := b.DeclareDimensions(bookingHall, []impl.DimUsage{
		{Name: "power", Amount: 10},
		{Name: "weight", Amount: 100},
	}); err != nil {
		t.Fatalf("DeclareDimensions(hall): %v", err)
	}
	return b
}

func defineService(t *testing.T, b *impl.CapacityBook, spec impl.ServiceSpec) {
	t.Helper()
	if err := b.DefineService(bookingHall, spec); err != nil {
		t.Fatalf("DefineService(%s): %v", spec.ID, err)
	}
}

func reserveAndConfirm(t *testing.T, b *impl.CapacityBook, services ...string) string {
	t.Helper()
	id, err := b.ReserveComposite(bookingHall, services)
	if err != nil {
		t.Fatalf("ReserveComposite(%v): %v", services, err)
	}
	if id == "" {
		t.Fatalf("ReserveComposite(%v) returned an empty identifier", services)
	}
	if err := b.ConfirmComposite(id); err != nil {
		t.Fatalf("ConfirmComposite(%s): %v", id, err)
	}
	return id
}

func availableNow(t *testing.T, b *impl.CapacityBook) impl.CapacityVector {
	t.Helper()
	vec, err := b.RecomputeAvailable(bookingHall)
	if err != nil {
		t.Fatalf("RecomputeAvailable(hall): %v", err)
	}
	if vec.Values == nil {
		t.Fatalf("RecomputeAvailable(hall) returned a nil vector")
	}
	return vec
}

func TestDeclareDimensionsRejectsDuplicateDimension(t *testing.T) {
	b := impl.NewCapacityBook()
	err := b.DeclareDimensions(bookingHall, []impl.DimUsage{
		{Name: "power", Amount: 10},
		{Name: "power", Amount: 4},
	})
	if !errors.Is(err, impl.ErrDuplicateDimension) {
		t.Fatalf("want ErrDuplicateDimension, got %v", err)
	}
}

func TestDeclareDimensionsRejectsEmptyLimits(t *testing.T) {
	b := impl.NewCapacityBook()
	if err := b.DeclareDimensions(bookingHall, nil); !errors.Is(err, impl.ErrInvalidDimensions) {
		t.Fatalf("want ErrInvalidDimensions, got %v", err)
	}
}

func TestDefineServiceRejectsDuplicateService(t *testing.T) {
	b := newHallBook(t)
	spec := impl.ServiceSpec{ID: "lighting", Dims: []impl.DimUsage{{Name: "power", Amount: 2}}}
	defineService(t, b, spec)
	if err := b.DefineService(bookingHall, spec); !errors.Is(err, impl.ErrServiceExists) {
		t.Fatalf("want ErrServiceExists, got %v", err)
	}
}

func TestDefineServiceRejectsUndeclaredDimension(t *testing.T) {
	b := newHallBook(t)
	err := b.DefineService(bookingHall, impl.ServiceSpec{
		ID:   "rigging",
		Dims: []impl.DimUsage{{Name: "memory", Amount: 1}},
	})
	if !errors.Is(err, impl.ErrUndefinedDimension) {
		t.Fatalf("want ErrUndefinedDimension, got %v", err)
	}
}

func TestCheckCompositeSumsEveryDimension(t *testing.T) {
	b := newHallBook(t)
	defineService(t, b, impl.ServiceSpec{ID: "lighting", Dims: []impl.DimUsage{{Name: "power", Amount: 3}}})
	defineService(t, b, impl.ServiceSpec{ID: "stage", Dims: []impl.DimUsage{
		{Name: "power", Amount: 2},
		{Name: "weight", Amount: 40},
	}})
	vec, err := b.CheckComposite(bookingHall, []string{"lighting", "stage"})
	if err != nil {
		t.Fatalf("CheckComposite(lighting, stage): %v", err)
	}
	if got := vec.Values["power"]; got != 5 {
		t.Fatalf("remaining power = %d, want 5", got)
	}
	if got := vec.Values["weight"]; got != 60 {
		t.Fatalf("remaining weight = %d, want 60", got)
	}
}

func TestCheckCompositeRejectsWhenAnyDimensionExceeds(t *testing.T) {
	b := newHallBook(t)
	defineService(t, b, impl.ServiceSpec{ID: "lighting", Dims: []impl.DimUsage{
		{Name: "power", Amount: 6},
		{Name: "weight", Amount: 50},
	}})
	defineService(t, b, impl.ServiceSpec{ID: "kitchen", Dims: []impl.DimUsage{
		{Name: "power", Amount: 6},
		{Name: "weight", Amount: 10},
	}})
	if _, err := b.CheckComposite(bookingHall, []string{"kitchen"}); err != nil {
		t.Fatalf("single composite should fit: %v", err)
	}
	reserveAndConfirm(t, b, "lighting")
	if _, err := b.CheckComposite(bookingHall, []string{"kitchen"}); !errors.Is(err, impl.ErrCapacityExceeded) {
		t.Fatalf("want ErrCapacityExceeded, got %v", err)
	}
}

func TestReserveRejectsWithoutPartialOccupancy(t *testing.T) {
	b := newHallBook(t)
	defineService(t, b, impl.ServiceSpec{ID: "lighting", Dims: []impl.DimUsage{{Name: "power", Amount: 6}}})
	defineService(t, b, impl.ServiceSpec{ID: "kitchen", Dims: []impl.DimUsage{{Name: "power", Amount: 6}}})
	reserveAndConfirm(t, b, "lighting")
	if _, err := b.ReserveComposite(bookingHall, []string{"kitchen"}); !errors.Is(err, impl.ErrCapacityExceeded) {
		t.Fatalf("want ErrCapacityExceeded, got %v", err)
	}
	if got := len(b.BookingsFor(bookingHall)); got != 1 {
		t.Fatalf("booking count = %d, want 1", got)
	}
	if got := availableNow(t, b).Values["power"]; got != 4 {
		t.Fatalf("remaining power = %d, want 4", got)
	}
}

func TestConfirmCompositeAdvancesState(t *testing.T) {
	b := newHallBook(t)
	defineService(t, b, impl.ServiceSpec{ID: "lighting", Dims: []impl.DimUsage{{Name: "power", Amount: 3}}})
	id, err := b.ReserveComposite(bookingHall, []string{"lighting"})
	if err != nil {
		t.Fatalf("ReserveComposite(lighting): %v", err)
	}
	booking, ok := b.Booking(id)
	if !ok {
		t.Fatalf("Booking(%s) not found", id)
	}
	if booking.State != impl.BookingReserved {
		t.Fatalf("state = %q, want %q", booking.State, impl.BookingReserved)
	}
	if err := b.ConfirmComposite(id); err != nil {
		t.Fatalf("ConfirmComposite(%s): %v", id, err)
	}
	booking, ok = b.Booking(id)
	if !ok {
		t.Fatalf("Booking(%s) not found after confirm", id)
	}
	if booking.State != impl.BookingConfirmed {
		t.Fatalf("state = %q, want %q", booking.State, impl.BookingConfirmed)
	}
}

func TestConfirmRejectsReleasedBooking(t *testing.T) {
	b := newHallBook(t)
	defineService(t, b, impl.ServiceSpec{ID: "lighting", Dims: []impl.DimUsage{{Name: "power", Amount: 3}}})
	id, err := b.ReserveComposite(bookingHall, []string{"lighting"})
	if err != nil {
		t.Fatalf("ReserveComposite(lighting): %v", err)
	}
	if err := b.ReleaseComposite(id); err != nil {
		t.Fatalf("ReleaseComposite(%s): %v", id, err)
	}
	if err := b.ConfirmComposite(id); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("want ErrInvalidState, got %v", err)
	}
}

func TestReleaseRestoresEveryDimension(t *testing.T) {
	b := newHallBook(t)
	defineService(t, b, impl.ServiceSpec{ID: "stage", Dims: []impl.DimUsage{
		{Name: "power", Amount: 6},
		{Name: "weight", Amount: 50},
	}})
	id := reserveAndConfirm(t, b, "stage")
	if got := availableNow(t, b).Values["power"]; got != 4 {
		t.Fatalf("remaining power before release = %d, want 4", got)
	}
	if got := availableNow(t, b).Values["weight"]; got != 50 {
		t.Fatalf("remaining weight before release = %d, want 50", got)
	}
	if err := b.ReleaseComposite(id); err != nil {
		t.Fatalf("ReleaseComposite(%s): %v", id, err)
	}
	vec := availableNow(t, b)
	if vec.Values["power"] != 10 || vec.Values["weight"] != 100 {
		t.Fatalf("remaining after release = %v, want power 10 weight 100", vec.Values)
	}
	booking, ok := b.Booking(id)
	if !ok {
		t.Fatalf("Booking(%s) not found after release", id)
	}
	if booking.State != impl.BookingCancelled {
		t.Fatalf("state = %q, want %q", booking.State, impl.BookingCancelled)
	}
}

func TestRecomputeAvailableTracksActiveBookings(t *testing.T) {
	b := newHallBook(t)
	defineService(t, b, impl.ServiceSpec{ID: "lighting", Dims: []impl.DimUsage{{Name: "power", Amount: 3}}})
	defineService(t, b, impl.ServiceSpec{ID: "stage", Dims: []impl.DimUsage{
		{Name: "power", Amount: 2},
		{Name: "weight", Amount: 30},
	}})
	if _, err := b.ReserveComposite(bookingHall, []string{"lighting"}); err != nil {
		t.Fatalf("ReserveComposite(lighting): %v", err)
	}
	if _, err := b.ReserveComposite(bookingHall, []string{"stage"}); err != nil {
		t.Fatalf("ReserveComposite(stage): %v", err)
	}
	vec := availableNow(t, b)
	if vec.Values["power"] != 5 || vec.Values["weight"] != 70 {
		t.Fatalf("available = %v, want power 5 weight 70", vec.Values)
	}
}

func TestExclusiveBlocksNewOrdinaryComposite(t *testing.T) {
	b := newHallBook(t)
	defineService(t, b, impl.ServiceSpec{ID: "catering", Dims: []impl.DimUsage{{Name: "power", Amount: 2}}})
	defineService(t, b, impl.ServiceSpec{ID: "broadcast", Dims: []impl.DimUsage{{Name: "power", Amount: 5}}})
	if err := b.SetExclusive(bookingHall, "broadcast"); err != nil {
		t.Fatalf("SetExclusive(broadcast): %v", err)
	}
	reserveAndConfirm(t, b, "broadcast")
	if _, err := b.ReserveComposite(bookingHall, []string{"catering"}); !errors.Is(err, impl.ErrExclusiveConflict) {
		t.Fatalf("want ErrExclusiveConflict, got %v", err)
	}
}

func TestExclusiveCompositeRejectsMixedServices(t *testing.T) {
	b := newHallBook(t)
	defineService(t, b, impl.ServiceSpec{ID: "catering", Dims: []impl.DimUsage{{Name: "power", Amount: 2}}})
	defineService(t, b, impl.ServiceSpec{ID: "broadcast", Dims: []impl.DimUsage{{Name: "power", Amount: 5}}})
	if err := b.SetExclusive(bookingHall, "broadcast"); err != nil {
		t.Fatalf("SetExclusive(broadcast): %v", err)
	}
	if _, err := b.ReserveComposite(bookingHall, []string{"broadcast", "catering"}); !errors.Is(err, impl.ErrExclusiveConflict) {
		t.Fatalf("want ErrExclusiveConflict, got %v", err)
	}
	if got := len(b.BookingsFor(bookingHall)); got != 0 {
		t.Fatalf("booking count = %d, want 0", got)
	}
}

func TestLowerCapacityRejectsFurtherReservations(t *testing.T) {
	b := newHallBook(t)
	defineService(t, b, impl.ServiceSpec{ID: "rigging", Dims: []impl.DimUsage{{Name: "power", Amount: 6}}})
	if err := b.LowerCapacity(bookingHall, []impl.DimUsage{
		{Name: "power", Amount: 5},
		{Name: "weight", Amount: 100},
	}); err != nil {
		t.Fatalf("LowerCapacity(hall): %v", err)
	}
	if _, err := b.ReserveComposite(bookingHall, []string{"rigging"}); !errors.Is(err, impl.ErrCapacityExceeded) {
		t.Fatalf("want ErrCapacityExceeded, got %v", err)
	}
}

func TestConcurrentReserveSingleWinner(t *testing.T) {
	b := newHallBook(t)
	defineService(t, b, impl.ServiceSpec{ID: "rigging", Dims: []impl.DimUsage{{Name: "power", Amount: 7}}})
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := b.ReserveComposite(bookingHall, []string{"rigging"}); err == nil {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("successful reservations = %d, want 1", wins)
	}
	if got := len(b.BookingsFor(bookingHall)); got != 1 {
		t.Fatalf("booking count = %d, want 1", got)
	}
}
