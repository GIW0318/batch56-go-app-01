package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-booking-06"
)

func TestDeclareDimensionsValidationAndReDeclare(t *testing.T) {
	b := impl.NewCapacityBook()
	if err := b.DeclareDimensions(bookingHall, []impl.DimUsage{{Name: "power", Amount: 0}}); !errors.Is(err, impl.ErrInvalidDimensions) {
		t.Fatalf("zero limit: want ErrInvalidDimensions, got %v", err)
	}
	if err := b.DeclareDimensions(bookingHall, []impl.DimUsage{{Name: "", Amount: 2}}); !errors.Is(err, impl.ErrInvalidDimensions) {
		t.Fatalf("empty name: want ErrInvalidDimensions, got %v", err)
	}
	if err := b.DeclareDimensions(bookingHall, []impl.DimUsage{{Name: "power", Amount: 10}}); err != nil {
		t.Fatalf("first declare: %v", err)
	}
	if err := b.DeclareDimensions(bookingHall, []impl.DimUsage{{Name: "power", Amount: 10}}); !errors.Is(err, impl.ErrResourceExists) {
		t.Fatalf("re-declare: want ErrResourceExists, got %v", err)
	}
}

func TestReleaseUsesReservationSnapshot(t *testing.T) {
	b := newHallBook(t)
	defineService(t, b, impl.ServiceSpec{ID: "stage", Dims: []impl.DimUsage{
		{Name: "power", Amount: 4},
		{Name: "weight", Amount: 40},
	}})
	id, err := b.ReserveComposite(bookingHall, []string{"stage"})
	if err != nil {
		t.Fatalf("ReserveComposite: %v", err)
	}

	// RecomputeAvailable and ReleaseComposite read only the per-dimension
	// snapshot stored on the booking, never the current service definition.
	booking, ok := b.Booking(id)
	if !ok {
		t.Fatalf("booking missing")
	}
	snapshot := append([]impl.DimUsage(nil), booking.Consumed...)
	if err := b.ReleaseComposite(id); err != nil {
		t.Fatalf("ReleaseComposite: %v", err)
	}
	released, _ := b.Booking(id)
	if len(released.Consumed) != len(snapshot) {
		t.Fatalf("snapshot mutated by release: %v", released.Consumed)
	}
	vec := availableNow(t, b)
	if vec.Values["power"] != 10 || vec.Values["weight"] != 100 {
		t.Fatalf("full snapshot not restored: %v", vec.Values)
	}
}

func TestReleaseOnlyAffectsOwnBooking(t *testing.T) {
	b := newHallBook(t)
	defineService(t, b, impl.ServiceSpec{ID: "lighting", Dims: []impl.DimUsage{{Name: "power", Amount: 3}}})
	defineService(t, b, impl.ServiceSpec{ID: "stage", Dims: []impl.DimUsage{
		{Name: "power", Amount: 2},
		{Name: "weight", Amount: 30},
	}})
	first := reserveAndConfirm(t, b, "lighting")
	if _, err := b.ReserveComposite(bookingHall, []string{"stage"}); err != nil {
		t.Fatalf("ReserveComposite(stage): %v", err)
	}
	if err := b.ReleaseComposite(first); err != nil {
		t.Fatalf("ReleaseComposite: %v", err)
	}
	vec := availableNow(t, b)
	if vec.Values["power"] != 8 || vec.Values["weight"] != 70 {
		t.Fatalf("release leaked into the other booking: %v", vec.Values)
	}
}

func TestExclusivePendingBlocksNewOrdinary(t *testing.T) {
	b := newHallBook(t)
	defineService(t, b, impl.ServiceSpec{ID: "catering", Dims: []impl.DimUsage{{Name: "power", Amount: 2}}})
	defineService(t, b, impl.ServiceSpec{ID: "broadcast", Dims: []impl.DimUsage{{Name: "power", Amount: 5}}})
	ordinary := reserveAndConfirm(t, b, "catering")
	if err := b.SetExclusive(bookingHall, "broadcast"); err != nil {
		t.Fatalf("SetExclusive: %v", err)
	}
	// Existing ordinary composite is not evicted.
	booking, ok := b.Booking(ordinary)
	if !ok || booking.State != impl.BookingConfirmed {
		t.Fatalf("ordinary booking disturbed by exclusive registration")
	}
	// Neither new ordinary work nor the exclusive entry itself can start.
	defineService(t, b, impl.ServiceSpec{ID: "lighting", Dims: []impl.DimUsage{{Name: "power", Amount: 1}}})
	if _, err := b.ReserveComposite(bookingHall, []string{"lighting"}); !errors.Is(err, impl.ErrExclusiveConflict) {
		t.Fatalf("new ordinary while exclusive pending: want ErrExclusiveConflict, got %v", err)
	}
	if _, err := b.ReserveComposite(bookingHall, []string{"broadcast"}); !errors.Is(err, impl.ErrExclusiveConflict) {
		t.Fatalf("exclusive while ordinary active: want ErrExclusiveConflict, got %v", err)
	}
	if err := b.ReleaseComposite(ordinary); err != nil {
		t.Fatalf("ReleaseComposite: %v", err)
	}
	if _, err := b.ReserveComposite(bookingHall, []string{"broadcast"}); err != nil {
		t.Fatalf("exclusive should start after ordinary ends: %v", err)
	}
}

func TestLowerCapacityBlocksOnAnyDimension(t *testing.T) {
	b := newHallBook(t)
	defineService(t, b, impl.ServiceSpec{ID: "rig", Dims: []impl.DimUsage{
		{Name: "power", Amount: 6},
		{Name: "weight", Amount: 90},
	}})
	if err := b.LowerCapacity(bookingHall, []impl.DimUsage{
		{Name: "power", Amount: 10},
		{Name: "weight", Amount: 80},
	}); err != nil {
		t.Fatalf("LowerCapacity: %v", err)
	}
	if _, err := b.ReserveComposite(bookingHall, []string{"rig"}); !errors.Is(err, impl.ErrCapacityExceeded) {
		t.Fatalf("want ErrCapacityExceeded on weight, got %v", err)
	}
	if err := b.LowerCapacity("unknown", []impl.DimUsage{{Name: "power", Amount: 1}}); !errors.Is(err, impl.ErrUnknownResource) {
		t.Fatalf("unknown resource lowering: want ErrUnknownResource, got %v", err)
	}
}

func TestStateTransitionsOnlyMoveForward(t *testing.T) {
	b := newHallBook(t)
	defineService(t, b, impl.ServiceSpec{ID: "lighting", Dims: []impl.DimUsage{{Name: "power", Amount: 3}}})
	id, err := b.ReserveComposite(bookingHall, []string{"lighting"})
	if err != nil {
		t.Fatalf("ReserveComposite: %v", err)
	}
	if err := b.FulfillComposite(id); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("skip confirm: want ErrInvalidState, got %v", err)
	}
	if err := b.ConfirmComposite(id); err != nil {
		t.Fatalf("ConfirmComposite: %v", err)
	}
	if err := b.ConfirmComposite(id); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("double confirm: want ErrInvalidState, got %v", err)
	}
	if err := b.FulfillComposite(id); err != nil {
		t.Fatalf("FulfillComposite: %v", err)
	}
	if err := b.ReleaseComposite(id); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("release fulfilled: want ErrInvalidState, got %v", err)
	}
	if err := b.ConfirmComposite("missing"); !errors.Is(err, impl.ErrBookingNotFound) {
		t.Fatalf("confirm missing: want ErrBookingNotFound, got %v", err)
	}
	if err := b.ReleaseComposite("missing"); !errors.Is(err, impl.ErrBookingNotFound) {
		t.Fatalf("release missing: want ErrBookingNotFound, got %v", err)
	}
}

func TestCancelledAndFulfilledAreNotCounted(t *testing.T) {
	b := newHallBook(t)
	defineService(t, b, impl.ServiceSpec{ID: "lighting", Dims: []impl.DimUsage{{Name: "power", Amount: 3}}})
	cancelled, err := b.ReserveComposite(bookingHall, []string{"lighting"})
	if err != nil {
		t.Fatalf("ReserveComposite: %v", err)
	}
	if err := b.ReleaseComposite(cancelled); err != nil {
		t.Fatalf("ReleaseComposite: %v", err)
	}
	fulfilled := reserveAndConfirm(t, b, "lighting")
	if err := b.FulfillComposite(fulfilled); err != nil {
		t.Fatalf("FulfillComposite: %v", err)
	}
	vec := availableNow(t, b)
	if vec.Values["power"] != 10 || vec.Values["weight"] != 100 {
		t.Fatalf("inactive bookings still counted: %v", vec.Values)
	}
}

func TestConcurrentContentionHasSingleWinnerAcrossDimensions(t *testing.T) {
	b := newHallBook(t)
	defineService(t, b, impl.ServiceSpec{ID: "rig", Dims: []impl.DimUsage{
		{Name: "power", Amount: 4},
		{Name: "weight", Amount: 60},
	}})
	const contenders = 16
	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	capacityErrors := 0
	for i := 0; i < contenders; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := b.ReserveComposite(bookingHall, []string{"rig"})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				wins++
			case errors.Is(err, impl.ErrCapacityExceeded):
				capacityErrors++
			}
		}()
	}
	close(start)
	wg.Wait()
	if wins != 1 {
		t.Fatalf("wins = %d, want 1", wins)
	}
	if capacityErrors != contenders-1 {
		t.Fatalf("capacity rejections = %d, want %d", capacityErrors, contenders-1)
	}
	if got := len(b.BookingsFor(bookingHall)); got != 1 {
		t.Fatalf("partial occupancy left: %d bookings", got)
	}
	vec := availableNow(t, b)
	if vec.Values["power"] != 6 || vec.Values["weight"] != 40 {
		t.Fatalf("remaining after contention = %v", vec.Values)
	}
}
