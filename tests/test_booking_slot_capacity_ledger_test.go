package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-booking-01"
)

func mustOpenSlot(t *testing.T, l *impl.SlotCapacityLedger, slotID string, capacity int64) impl.ResourceSlot {
	t.Helper()
	slot, err := l.OpenSlot(slotID, capacity)
	if err != nil {
		t.Fatalf("OpenSlot(%q, %d) failed: %v", slotID, capacity, err)
	}
	return slot
}

func mustSubmit(t *testing.T, l *impl.SlotCapacityLedger, slotID, requestID, fingerprint string, units int64) impl.CapacityRequest {
	t.Helper()
	request, err := l.SubmitRequest(slotID, requestID, fingerprint, units)
	if err != nil {
		t.Fatalf("SubmitRequest(%q, %q, %q, %d) failed: %v", slotID, requestID, fingerprint, units, err)
	}
	return request
}

func mustDecide(t *testing.T, l *impl.SlotCapacityLedger, slotID string) impl.DecideResult {
	t.Helper()
	result, err := l.DecideNext(slotID)
	if err != nil {
		t.Fatalf("DecideNext(%q) failed: %v", slotID, err)
	}
	return result
}

func TestOpenSlotRejectsNonPositiveCapacity(t *testing.T) {
	l := impl.NewSlotLedger()
	if _, err := l.OpenSlot("room-a", 0); !errors.Is(err, impl.ErrInvalidCapacity) {
		t.Fatalf("OpenSlot with zero capacity error = %v, want ErrInvalidCapacity", err)
	}
	if _, err := l.OpenSlot("room-a", -3); !errors.Is(err, impl.ErrInvalidCapacity) {
		t.Fatalf("OpenSlot with negative capacity error = %v, want ErrInvalidCapacity", err)
	}
}

func TestOpenSlotRejectsDuplicateSlotID(t *testing.T) {
	l := impl.NewSlotLedger()
	mustOpenSlot(t, l, "room-a", 10)
	if _, err := l.OpenSlot("room-a", 12); !errors.Is(err, impl.ErrSlotExists) {
		t.Fatalf("duplicate OpenSlot error = %v, want ErrSlotExists", err)
	}
}

func TestSubmitRequestRejectsUnknownSlot(t *testing.T) {
	l := impl.NewSlotLedger()
	if _, err := l.SubmitRequest("missing", "req-1", "fp-1", 2); !errors.Is(err, impl.ErrSlotNotFound) {
		t.Fatalf("SubmitRequest on missing slot error = %v, want ErrSlotNotFound", err)
	}
}

func TestSubmitRequestIsGrantedAsOneWholeBlock(t *testing.T) {
	l := impl.NewSlotLedger()
	mustOpenSlot(t, l, "room-a", 10)
	request := mustSubmit(t, l, "room-a", "req-1", "fp-1", 6)
	if request.State != impl.RequestWaitlisted || request.Position != 1 {
		t.Fatalf("queued request = %+v, want waitlisted at position 1", request)
	}
	result := mustDecide(t, l, "room-a")
	if !result.Granted || result.Request.RequestID != "req-1" {
		t.Fatalf("decision = %+v, want req-1 granted", result)
	}
	if result.Request.State != impl.RequestGranted || result.Request.Units != 6 {
		t.Fatalf("granted request = %+v, want 6 units in granted state", result.Request)
	}
	slot, err := l.SlotStatus("room-a")
	if err != nil {
		t.Fatalf("SlotStatus failed: %v", err)
	}
	if slot.Used != 6 || slot.Capacity != 10 {
		t.Fatalf("slot after grant = %+v, want used 6 of 10", slot)
	}
}

func TestSubmitRequestRejectsUnitsOverSlotCapacity(t *testing.T) {
	l := impl.NewSlotLedger()
	mustOpenSlot(t, l, "room-a", 10)
	if _, err := l.SubmitRequest("room-a", "req-1", "fp-1", 11); !errors.Is(err, impl.ErrSlotCapacityExceed) {
		t.Fatalf("oversized request error = %v, want ErrSlotCapacityExceed", err)
	}
}

func TestDecideGrantsOneOfTwoEqualRequests(t *testing.T) {
	l := impl.NewSlotLedger()
	mustOpenSlot(t, l, "room-a", 10)
	mustSubmit(t, l, "room-a", "req-1", "fp-1", 6)
	mustSubmit(t, l, "room-a", "req-2", "fp-2", 6)
	first := mustDecide(t, l, "room-a")
	if !first.Granted || first.Request.RequestID != "req-1" {
		t.Fatalf("first decision = %+v, want req-1 granted", first)
	}
	second := mustDecide(t, l, "room-a")
	if second.Granted {
		t.Fatalf("second decision = %+v, want no grant", second)
	}
	queue := l.PeekWaitlist("room-a")
	if len(queue) != 1 || queue[0].RequestID != "req-2" || queue[0].Position != 1 {
		t.Fatalf("waitlist = %+v, want req-2 at position 1", queue)
	}
}

func TestDuplicateFingerprintReusesOriginalRequest(t *testing.T) {
	l := impl.NewSlotLedger()
	mustOpenSlot(t, l, "room-a", 10)
	first := mustSubmit(t, l, "room-a", "req-1", "fp-1", 4)
	second := mustSubmit(t, l, "room-a", "req-2", "fp-1", 4)
	if second.RequestID != first.RequestID || second.Seq != first.Seq {
		t.Fatalf("replayed fingerprint = %+v, want original request %+v", second, first)
	}
	if got := len(l.PeekWaitlist("room-a")); got != 1 {
		t.Fatalf("waitlist length = %d, want 1 after fingerprint replay", got)
	}
	if _, err := l.SubmitRequest("room-a", "req-3", "fp-1", 5); !errors.Is(err, impl.ErrDuplicateRequest) {
		t.Fatalf("fingerprint with changed payload error = %v, want ErrDuplicateRequest", err)
	}
}

func TestConfirmGrantMovesToConfirmedOnce(t *testing.T) {
	l := impl.NewSlotLedger()
	mustOpenSlot(t, l, "room-a", 10)
	mustSubmit(t, l, "room-a", "req-1", "fp-1", 6)
	mustDecide(t, l, "room-a")
	confirmed, err := l.ConfirmGrant("room-a", "req-1")
	if err != nil {
		t.Fatalf("ConfirmGrant failed: %v", err)
	}
	if confirmed.State != impl.RequestConfirmed {
		t.Fatalf("confirmed request = %+v, want confirmed state", confirmed)
	}
	if _, err := l.ConfirmGrant("room-a", "req-1"); !errors.Is(err, impl.ErrRequestState) {
		t.Fatalf("duplicate ConfirmGrant error = %v, want ErrRequestState", err)
	}
}

func TestReleaseCapacityReturnsAllUnits(t *testing.T) {
	l := impl.NewSlotLedger()
	mustOpenSlot(t, l, "room-a", 10)
	mustSubmit(t, l, "room-a", "req-1", "fp-1", 6)
	mustDecide(t, l, "room-a")
	release, err := l.ReleaseCapacity("room-a", "req-1")
	if err != nil {
		t.Fatalf("ReleaseCapacity failed: %v", err)
	}
	if release.Released != 6 || release.Used != 0 {
		t.Fatalf("release result = %+v, want 6 units returned and zero used", release)
	}
	request, ok := l.RequestOf("room-a", "req-1")
	if !ok || request.State != impl.RequestCancelled {
		t.Fatalf("released request = %+v ok=%v, want cancelled", request, ok)
	}
	if _, err := l.ReleaseCapacity("room-a", "req-404"); !errors.Is(err, impl.ErrRequestNotFound) {
		t.Fatalf("release unknown request error = %v, want ErrRequestNotFound", err)
	}
}

func TestReleaseWakesOnlyWaitlistHead(t *testing.T) {
	l := impl.NewSlotLedger()
	mustOpenSlot(t, l, "room-a", 10)
	mustSubmit(t, l, "room-a", "req-1", "fp-1", 10)
	mustSubmit(t, l, "room-a", "req-2", "fp-2", 5)
	mustSubmit(t, l, "room-a", "req-3", "fp-3", 2)
	mustDecide(t, l, "room-a")
	if _, err := l.ReleaseCapacity("room-a", "req-1"); err != nil {
		t.Fatalf("ReleaseCapacity failed: %v", err)
	}
	result := mustDecide(t, l, "room-a")
	if !result.Granted || result.Request.RequestID != "req-2" {
		t.Fatalf("after release decision = %+v, want req-2 granted", result)
	}
	queue := l.PeekWaitlist("room-a")
	if len(queue) != 1 || queue[0].RequestID != "req-3" {
		t.Fatalf("waitlist after release = %+v, want only req-3", queue)
	}
}

func TestPeekWaitlistKeepsArrivalOrder(t *testing.T) {
	l := impl.NewSlotLedger()
	mustOpenSlot(t, l, "room-a", 10)
	mustSubmit(t, l, "room-a", "req-1", "fp-1", 1)
	mustSubmit(t, l, "room-a", "req-2", "fp-2", 1)
	mustSubmit(t, l, "room-a", "req-3", "fp-3", 1)
	queue := l.PeekWaitlist("room-a")
	if len(queue) != 3 {
		t.Fatalf("waitlist length = %d, want 3", len(queue))
	}
	for i, want := range []string{"req-1", "req-2", "req-3"} {
		if queue[i].RequestID != want || queue[i].Position != i+1 {
			t.Fatalf("waitlist[%d] = %+v, want %s at position %d", i, queue[i], want, i+1)
		}
	}
}

func TestWaitlistPositionIsOneBased(t *testing.T) {
	l := impl.NewSlotLedger()
	mustOpenSlot(t, l, "room-a", 10)
	mustSubmit(t, l, "room-a", "req-1", "fp-1", 1)
	mustSubmit(t, l, "room-a", "req-2", "fp-2", 1)
	position, err := l.WaitlistPosition("room-a", "req-2")
	if err != nil {
		t.Fatalf("WaitlistPosition failed: %v", err)
	}
	if position != 2 {
		t.Fatalf("position = %d, want 2", position)
	}
	mustDecide(t, l, "room-a")
	position, err = l.WaitlistPosition("room-a", "req-2")
	if err != nil {
		t.Fatalf("WaitlistPosition after head grant failed: %v", err)
	}
	if position != 1 {
		t.Fatalf("position after head grant = %d, want 1", position)
	}
	if _, err := l.WaitlistPosition("room-a", "req-404"); !errors.Is(err, impl.ErrRequestNotFound) {
		t.Fatalf("position of unknown request error = %v, want ErrRequestNotFound", err)
	}
}

func TestExpireGrantReturnsCapacity(t *testing.T) {
	l := impl.NewSlotLedger()
	mustOpenSlot(t, l, "room-a", 10)
	mustSubmit(t, l, "room-a", "req-1", "fp-1", 6)
	mustDecide(t, l, "room-a")
	expired, err := l.ExpireGrant("room-a", "req-1")
	if err != nil {
		t.Fatalf("ExpireGrant failed: %v", err)
	}
	if expired.State != impl.RequestExpired {
		t.Fatalf("expired request = %+v, want expired state", expired)
	}
	slot, err := l.SlotStatus("room-a")
	if err != nil {
		t.Fatalf("SlotStatus failed: %v", err)
	}
	if slot.Used != 0 {
		t.Fatalf("slot used after expiry = %d, want 0", slot.Used)
	}
	if _, err := l.ExpireGrant("room-a", "req-1"); !errors.Is(err, impl.ErrRequestState) {
		t.Fatalf("second expiry error = %v, want ErrRequestState", err)
	}
}

func TestExpireGrantRejectsConfirmedRequest(t *testing.T) {
	l := impl.NewSlotLedger()
	mustOpenSlot(t, l, "room-a", 10)
	mustSubmit(t, l, "room-a", "req-1", "fp-1", 6)
	mustDecide(t, l, "room-a")
	if _, err := l.ConfirmGrant("room-a", "req-1"); err != nil {
		t.Fatalf("ConfirmGrant failed: %v", err)
	}
	if _, err := l.ExpireGrant("room-a", "req-1"); !errors.Is(err, impl.ErrRequestState) {
		t.Fatalf("expiry of confirmed request error = %v, want ErrRequestState", err)
	}
}

func TestConcurrentSubmitsRegisterEachRequestOnce(t *testing.T) {
	l := impl.NewSlotLedger()
	mustOpenSlot(t, l, "room-a", 8)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			requestID := "req-" + string(rune('a'+i))
			fingerprint := "fp-" + string(rune('a'+i))
			if _, err := l.SubmitRequest("room-a", requestID, fingerprint, 1); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent SubmitRequest failed: %v", err)
	}
	queue := l.PeekWaitlist("room-a")
	if len(queue) != 8 {
		t.Fatalf("waitlist length = %d, want 8", len(queue))
	}
	seen := make(map[string]bool, len(queue))
	for _, request := range queue {
		if seen[request.RequestID] {
			t.Fatalf("duplicate request id %q in waitlist", request.RequestID)
		}
		seen[request.RequestID] = true
	}
}
