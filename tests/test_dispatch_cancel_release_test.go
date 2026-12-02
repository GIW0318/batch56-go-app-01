package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-dispatch-06"
)

func newDispatchBook(t *testing.T) *impl.CancelRelease {
	t.Helper()
	b := impl.NewCancelBook(impl.CancelConfig{PerKMMinor: 120, PerWaitMinuteMinor: 50})
	if err := b.RegisterArea("east", 3); err != nil {
		t.Fatalf("RegisterArea(east): %v", err)
	}
	return b
}

func registerDispatchOrder(t *testing.T, b *impl.CancelRelease, id, area, driver string) {
	t.Helper()
	if err := b.RegisterOrder(impl.Order{ID: id, AreaID: area, DriverID: driver}); err != nil {
		t.Fatalf("RegisterOrder(%s): %v", id, err)
	}
}

func TestRegisterAreaRejectsDuplicate(t *testing.T) {
	b := impl.NewCancelBook(impl.CancelConfig{PerKMMinor: 120, PerWaitMinuteMinor: 50})
	if err := b.RegisterArea("east", 2); err != nil {
		t.Fatalf("RegisterArea(first): %v", err)
	}
	if err := b.RegisterArea("east", 5); !errors.Is(err, impl.ErrAreaExists) {
		t.Fatalf("want ErrAreaExists, got %v", err)
	}
}

func TestRegisterOrderRejectsWhenAreaFull(t *testing.T) {
	b := impl.NewCancelBook(impl.CancelConfig{PerKMMinor: 120, PerWaitMinuteMinor: 50})
	if err := b.RegisterArea("tiny", 1); err != nil {
		t.Fatalf("RegisterArea(tiny): %v", err)
	}
	registerDispatchOrder(t, b, "order-1", "tiny", "driver-1")
	if err := b.RegisterOrder(impl.Order{ID: "order-2", AreaID: "tiny", DriverID: "driver-2"}); !errors.Is(err, impl.ErrAreaFull) {
		t.Fatalf("want ErrAreaFull, got %v", err)
	}
}

func TestCancelBeforeAcceptCreatesNoCompensation(t *testing.T) {
	b := newDispatchBook(t)
	registerDispatchOrder(t, b, "order-1", "east", "driver-1")
	cancel, err := b.CancelBeforeAccept("order-1", "req-1")
	if err != nil {
		t.Fatalf("CancelBeforeAccept: %v", err)
	}
	if cancel.Stage != impl.CancelStageBeforeAccept {
		t.Fatalf("stage = %q, want %q", cancel.Stage, impl.CancelStageBeforeAccept)
	}
	if _, ok := b.Compensation("order-1"); ok {
		t.Fatalf("before-accept cancellation must not create compensation")
	}
}

func TestCancelBeforeAcceptReleasesCapacity(t *testing.T) {
	b := newDispatchBook(t)
	registerDispatchOrder(t, b, "order-1", "east", "driver-1")
	registerDispatchOrder(t, b, "order-2", "east", "driver-2")
	if got := b.CapacityInArea("east"); got != 1 {
		t.Fatalf("free capacity before cancel = %d, want 1", got)
	}
	if _, err := b.CancelBeforeAccept("order-1", "req-1"); err != nil {
		t.Fatalf("CancelBeforeAccept: %v", err)
	}
	if got := b.CapacityInArea("east"); got != 2 {
		t.Fatalf("free capacity after cancel = %d, want 2", got)
	}
}

func TestCancelAfterAcceptComputesMileageAndWait(t *testing.T) {
	b := newDispatchBook(t)
	registerDispatchOrder(t, b, "order-1", "east", "driver-1")
	if err := b.SetTripRecord("order-1", 3.5); err != nil {
		t.Fatalf("SetTripRecord: %v", err)
	}
	cancel, err := b.CancelAfterAccept("order-1", "req-1", 3.5, 7)
	if err != nil {
		t.Fatalf("CancelAfterAccept: %v", err)
	}
	if cancel.Stage != impl.CancelStageAfterAccept {
		t.Fatalf("stage = %q, want %q", cancel.Stage, impl.CancelStageAfterAccept)
	}
	comp, ok := b.Compensation("order-1")
	if !ok {
		t.Fatalf("Compensation(order-1) not found")
	}
	if comp.MileageMinor != 420 {
		t.Fatalf("mileage minor = %d, want 420", comp.MileageMinor)
	}
	if comp.WaitMinor != 350 {
		t.Fatalf("wait minor = %d, want 350", comp.WaitMinor)
	}
	if comp.TotalMinor != 770 {
		t.Fatalf("total minor = %d, want 770", comp.TotalMinor)
	}
}

func TestCancelAfterAcceptRejectsMileageAboveRecord(t *testing.T) {
	b := newDispatchBook(t)
	registerDispatchOrder(t, b, "order-1", "east", "driver-1")
	if err := b.SetTripRecord("order-1", 3.5); err != nil {
		t.Fatalf("SetTripRecord: %v", err)
	}
	if _, err := b.CancelAfterAccept("order-1", "req-1", 5.0, 0); !errors.Is(err, impl.ErrMileageExceedsTrip) {
		t.Fatalf("want ErrMileageExceedsTrip, got %v", err)
	}
	if _, ok := b.Compensation("order-1"); ok {
		t.Fatalf("rejected cancellation must not create compensation")
	}
	if got := b.CapacityInArea("east"); got != 2 {
		t.Fatalf("free capacity = %d, want 2 after rejected cancellation", got)
	}
}

func TestDuplicateCancelIsIdempotent(t *testing.T) {
	b := newDispatchBook(t)
	registerDispatchOrder(t, b, "order-1", "east", "driver-1")
	if err := b.SetTripRecord("order-1", 2.0); err != nil {
		t.Fatalf("SetTripRecord: %v", err)
	}
	first, err := b.CancelAfterAccept("order-1", "req-1", 2.0, 3)
	if err != nil {
		t.Fatalf("first CancelAfterAccept: %v", err)
	}
	second, err := b.CancelAfterAccept("order-1", "req-1", 2.0, 3)
	if err != nil {
		t.Fatalf("second CancelAfterAccept: %v", err)
	}
	if first.CompensationID == "" || second.CompensationID != first.CompensationID {
		t.Fatalf("compensation ids first=%q second=%q, want the same non-empty id", first.CompensationID, second.CompensationID)
	}
	if got := b.CapacityInArea("east"); got != 3 {
		t.Fatalf("free capacity after duplicate cancel = %d, want 3", got)
	}
}

func TestCancelKeyStableAndScoped(t *testing.T) {
	b := newDispatchBook(t)
	key := b.CancelKey("order-1", "req-1")
	if key == "" {
		t.Fatalf("CancelKey returned an empty key")
	}
	if again := b.CancelKey("order-1", "req-1"); again != key {
		t.Fatalf("CancelKey is not stable: %q vs %q", key, again)
	}
	if other := b.CancelKey("order-2", "req-1"); other == key {
		t.Fatalf("CancelKey for a different order must differ: %q", other)
	}
}

func TestReleaseCapacityIsIdempotent(t *testing.T) {
	b := newDispatchBook(t)
	registerDispatchOrder(t, b, "order-1", "east", "driver-1")
	if _, err := b.CancelBeforeAccept("order-1", "req-1"); err != nil {
		t.Fatalf("CancelBeforeAccept: %v", err)
	}
	if err := b.ReleaseCapacity("order-1"); err != nil {
		t.Fatalf("ReleaseCapacity(first): %v", err)
	}
	if err := b.ReleaseCapacity("order-1"); err != nil {
		t.Fatalf("ReleaseCapacity(second): %v", err)
	}
	if got := b.CapacityInArea("east"); got != 3 {
		t.Fatalf("free capacity = %d, want 3", got)
	}
}

func TestMergeForSettlementCombinesPending(t *testing.T) {
	b := newDispatchBook(t)
	registerDispatchOrder(t, b, "order-1", "east", "driver-1")
	registerDispatchOrder(t, b, "order-2", "east", "driver-2")
	if err := b.SetTripRecord("order-1", 2.0); err != nil {
		t.Fatalf("SetTripRecord(order-1): %v", err)
	}
	if err := b.SetTripRecord("order-2", 2.0); err != nil {
		t.Fatalf("SetTripRecord(order-2): %v", err)
	}
	if _, err := b.CancelAfterAccept("order-1", "req-1", 2.0, 3); err != nil {
		t.Fatalf("CancelAfterAccept(order-1): %v", err)
	}
	if _, err := b.CancelAfterAccept("order-2", "req-2", 2.0, 3); err != nil {
		t.Fatalf("CancelAfterAccept(order-2): %v", err)
	}
	settlement, err := b.MergeForSettlement("2026-11")
	if err != nil {
		t.Fatalf("MergeForSettlement: %v", err)
	}
	if len(settlement.CompensationIDs) != 2 {
		t.Fatalf("settled compensations = %d, want 2", len(settlement.CompensationIDs))
	}
	if settlement.TotalMinor != 780 {
		t.Fatalf("settlement total = %d, want 780", settlement.TotalMinor)
	}
}

func TestMergeMarksCompensationsSettled(t *testing.T) {
	b := newDispatchBook(t)
	registerDispatchOrder(t, b, "order-1", "east", "driver-1")
	if err := b.SetTripRecord("order-1", 2.0); err != nil {
		t.Fatalf("SetTripRecord: %v", err)
	}
	if _, err := b.CancelAfterAccept("order-1", "req-1", 2.0, 3); err != nil {
		t.Fatalf("CancelAfterAccept: %v", err)
	}
	if _, err := b.MergeForSettlement("2026-11"); err != nil {
		t.Fatalf("MergeForSettlement(first): %v", err)
	}
	comp, ok := b.Compensation("order-1")
	if !ok {
		t.Fatalf("Compensation(order-1) not found")
	}
	if comp.State != impl.CompensationSettled {
		t.Fatalf("state = %q, want %q", comp.State, impl.CompensationSettled)
	}
	second, err := b.MergeForSettlement("2026-11")
	if err != nil {
		t.Fatalf("MergeForSettlement(second): %v", err)
	}
	if len(second.CompensationIDs) != 0 || second.TotalMinor != 0 {
		t.Fatalf("second settlement = %+v, want an empty batch", second)
	}
}

func TestWaiveCompensationMarksWaived(t *testing.T) {
	b := newDispatchBook(t)
	registerDispatchOrder(t, b, "order-1", "east", "driver-1")
	if err := b.SetTripRecord("order-1", 2.0); err != nil {
		t.Fatalf("SetTripRecord: %v", err)
	}
	if _, err := b.CancelAfterAccept("order-1", "req-1", 2.0, 3); err != nil {
		t.Fatalf("CancelAfterAccept: %v", err)
	}
	if err := b.WaiveCompensation("order-1", "duplicate case"); err != nil {
		t.Fatalf("WaiveCompensation: %v", err)
	}
	comp, ok := b.Compensation("order-1")
	if !ok {
		t.Fatalf("Compensation(order-1) not found")
	}
	if comp.State != impl.CompensationWaived {
		t.Fatalf("state = %q, want %q", comp.State, impl.CompensationWaived)
	}
	settlement, err := b.MergeForSettlement("2026-11")
	if err != nil {
		t.Fatalf("MergeForSettlement: %v", err)
	}
	if len(settlement.CompensationIDs) != 0 || settlement.TotalMinor != 0 {
		t.Fatalf("settlement = %+v, want waived compensation excluded", settlement)
	}
}

func TestCancelUnknownOrderReturnsError(t *testing.T) {
	b := newDispatchBook(t)
	if _, err := b.CancelBeforeAccept("missing", "req-1"); !errors.Is(err, impl.ErrOrderNotFound) {
		t.Fatalf("want ErrOrderNotFound, got %v", err)
	}
}

func TestConcurrentCancelReleasesOnce(t *testing.T) {
	b := newDispatchBook(t)
	registerDispatchOrder(t, b, "order-1", "east", "driver-1")
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := b.CancelBeforeAccept("order-1", "req-1")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent cancel failed: %v", err)
		}
	}
	if got := b.CapacityInArea("east"); got != 3 {
		t.Fatalf("free capacity after concurrent cancel = %d, want 3", got)
	}
	if _, ok := b.Cancellation("order-1"); !ok {
		t.Fatalf("Cancellation(order-1) not found")
	}
}

func TestAfterAcceptCancelReleasesCapacity(t *testing.T) {
	b := newDispatchBook(t)
	registerDispatchOrder(t, b, "order-1", "east", "driver-1")
	if err := b.SetTripRecord("order-1", 1.0); err != nil {
		t.Fatalf("SetTripRecord: %v", err)
	}
	if got := b.CapacityInArea("east"); got != 2 {
		t.Fatalf("free capacity before cancel = %d, want 2", got)
	}
	if _, err := b.CancelAfterAccept("order-1", "req-1", 1.0, 2); err != nil {
		t.Fatalf("CancelAfterAccept: %v", err)
	}
	if got := b.CapacityInArea("east"); got != 3 {
		t.Fatalf("free capacity after cancel = %d, want 3", got)
	}
}
