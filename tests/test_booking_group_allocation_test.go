package task

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-booking-09"
)

func TestNewGroupBookingRejectsInvalidCapacity(t *testing.T) {
	if _, err := impl.NewGroupBooking("G-1", "L-1", 0, 10000, 1000); !errors.Is(err, impl.ErrInvalidBooking) {
		t.Fatalf("want ErrInvalidBooking for zero capacity, got %v", err)
	}
}

func TestAddMemberAssignsSequentialSeats(t *testing.T) {
	a, err := impl.NewGroupBooking("G-1", "L-1", 6, 10000, 1000)
	if err != nil {
		t.Fatalf("new group: %v", err)
	}
	for i, member := range []string{"m-1", "m-2", "m-3"} {
		seat, err := a.AddMember(member)
		if err != nil {
			t.Fatalf("add %s: %v", member, err)
		}
		if seat.Seq != i+1 || seat.MemberID != member || seat.Status != impl.SeatActive {
			t.Fatalf("seat for %s = %+v", member, seat)
		}
	}
	seats := a.Seats()
	if len(seats) != 3 {
		t.Fatalf("want 3 seats, got %d", len(seats))
	}
	for i, seat := range seats {
		if seat.Seq != i+1 {
			t.Fatalf("seat order at %d = %+v", i, seat)
		}
	}
}

func TestAddMemberRejectsWhenCapacityExhausted(t *testing.T) {
	a, err := impl.NewGroupBooking("G-2", "L-2", 2, 10000, 0)
	if err != nil {
		t.Fatalf("new group: %v", err)
	}
	if _, err := a.AddMember("m-1"); err != nil {
		t.Fatalf("add m-1: %v", err)
	}
	if _, err := a.AddMember("m-2"); err != nil {
		t.Fatalf("add m-2: %v", err)
	}
	if _, err := a.AddMember("m-3"); !errors.Is(err, impl.ErrGroupFull) {
		t.Fatalf("want ErrGroupFull, got %v", err)
	}
	if got := a.UsedCapacity(); got != 2 {
		t.Fatalf("want used capacity 2, got %d", got)
	}
}

func TestAddMemberRejectsDuplicateMemberID(t *testing.T) {
	a, err := impl.NewGroupBooking("G-3", "L-3", 4, 10000, 0)
	if err != nil {
		t.Fatalf("new group: %v", err)
	}
	if _, err := a.AddMember("m-1"); err != nil {
		t.Fatalf("first add: %v", err)
	}
	if _, err := a.AddMember("m-1"); !errors.Is(err, impl.ErrDuplicateMember) {
		t.Fatalf("want ErrDuplicateMember, got %v", err)
	}
	if got := a.UsedCapacity(); got != 1 {
		t.Fatalf("want used capacity 1, got %d", got)
	}
}

func TestCancelMemberReleasesOnlyOwnSeat(t *testing.T) {
	a, err := impl.NewGroupBooking("G-4", "L-4", 6, 10000, 1000)
	if err != nil {
		t.Fatalf("new group: %v", err)
	}
	for _, member := range []string{"m-1", "m-2", "m-3"} {
		if _, err := a.AddMember(member); err != nil {
			t.Fatalf("add %s: %v", member, err)
		}
	}
	res, err := a.CancelMember("m-2")
	if err != nil {
		t.Fatalf("cancel m-2: %v", err)
	}
	if res.ReleasedSeq != 2 || res.Remaining != 2 {
		t.Fatalf("cancel result = %+v", res)
	}
	if got := a.UsedCapacity(); got != 2 {
		t.Fatalf("want used capacity 2, got %d", got)
	}
	if a.Group.Capacity != 6 {
		t.Fatalf("group capacity must stay 6, got %d", a.Group.Capacity)
	}
	seat2, err := a.Seat(2)
	if err != nil {
		t.Fatalf("seat 2: %v", err)
	}
	if seat2.Status != impl.SeatCancelled {
		t.Fatalf("seat 2 status = %s", seat2.Status)
	}
	seat1, err := a.Seat(1)
	if err != nil {
		t.Fatalf("seat 1: %v", err)
	}
	if seat1.Status != impl.SeatActive || seat1.MemberID != "m-1" {
		t.Fatalf("seat 1 = %+v", seat1)
	}
	seat3, err := a.Seat(3)
	if err != nil {
		t.Fatalf("seat 3: %v", err)
	}
	if seat3.Status != impl.SeatActive || seat3.MemberID != "m-3" {
		t.Fatalf("seat 3 = %+v", seat3)
	}
}

func TestCancelMemberRecomputesGroupFee(t *testing.T) {
	a, err := impl.NewGroupBooking("G-5", "L-5", 6, 10000, 1000)
	if err != nil {
		t.Fatalf("new group: %v", err)
	}
	for _, member := range []string{"m-1", "m-2", "m-3"} {
		if _, err := a.AddMember(member); err != nil {
			t.Fatalf("add %s: %v", member, err)
		}
	}
	res, err := a.CancelMember("m-2")
	if err != nil {
		t.Fatalf("cancel m-2: %v", err)
	}
	if res.GroupFeeCents != 18000 {
		t.Fatalf("want recomputed fee 18000, got %d", res.GroupFeeCents)
	}
	fee, err := a.RecomputeGroupFee()
	if err != nil {
		t.Fatalf("recompute fee: %v", err)
	}
	if fee != 18000 {
		t.Fatalf("want group fee 18000, got %d", fee)
	}
}

func TestCancelMemberKeepsGroupCapacityForRefill(t *testing.T) {
	a, err := impl.NewGroupBooking("G-6", "L-6", 4, 10000, 0)
	if err != nil {
		t.Fatalf("new group: %v", err)
	}
	if _, err := a.AddMember("m-1"); err != nil {
		t.Fatalf("add m-1: %v", err)
	}
	if _, err := a.AddMember("m-2"); err != nil {
		t.Fatalf("add m-2: %v", err)
	}
	if _, err := a.CancelMember("m-1"); err != nil {
		t.Fatalf("cancel m-1: %v", err)
	}
	seat, err := a.AddMember("m-3")
	if err != nil {
		t.Fatalf("refill seat: %v", err)
	}
	if seat.Seq != 3 || seat.MemberID != "m-3" {
		t.Fatalf("refill seat = %+v", seat)
	}
	if got := a.UsedCapacity(); got != 2 {
		t.Fatalf("want used capacity 2, got %d", got)
	}
}

func TestCancelGroupReleasesEveryActiveSeatInSeqOrder(t *testing.T) {
	a, err := impl.NewGroupBooking("G-7", "L-7", 6, 10000, 0)
	if err != nil {
		t.Fatalf("new group: %v", err)
	}
	for _, member := range []string{"m-1", "m-2", "m-3"} {
		if _, err := a.AddMember(member); err != nil {
			t.Fatalf("add %s: %v", member, err)
		}
	}
	var released []int
	res, err := a.CancelGroup(func(seq int) error {
		released = append(released, seq)
		return nil
	})
	if err != nil {
		t.Fatalf("cancel group: %v", err)
	}
	if !reflect.DeepEqual(res.ReleasedSeqs, []int{1, 2, 3}) {
		t.Fatalf("released seqs = %v", res.ReleasedSeqs)
	}
	if !reflect.DeepEqual(released, []int{1, 2, 3}) {
		t.Fatalf("release callback order = %v", released)
	}
	if res.State != impl.GroupClosed {
		t.Fatalf("want group closed, got %s", res.State)
	}
	if got := a.UsedCapacity(); got != 0 {
		t.Fatalf("want used capacity 0, got %d", got)
	}
}

func TestRemoveMemberInDraftUpdatesSeats(t *testing.T) {
	a, err := impl.NewGroupBooking("G-8", "L-8", 4, 10000, 0)
	if err != nil {
		t.Fatalf("new group: %v", err)
	}
	for _, member := range []string{"m-1", "m-2", "m-3"} {
		if _, err := a.AddMember(member); err != nil {
			t.Fatalf("add %s: %v", member, err)
		}
	}
	remaining, err := a.RemoveMember("m-2")
	if err != nil {
		t.Fatalf("remove m-2: %v", err)
	}
	if remaining != 2 {
		t.Fatalf("remaining seats = %d, want 2", remaining)
	}
	if got := a.UsedCapacity(); got != 2 {
		t.Fatalf("want used capacity 2, got %d", got)
	}
	if _, err := a.RemoveMember("m-9"); !errors.Is(err, impl.ErrMemberUnknown) {
		t.Fatalf("want ErrMemberUnknown, got %v", err)
	}
}

func TestReplaceMemberKeepsSeatSeqAndGroupIdentity(t *testing.T) {
	a, err := impl.NewGroupBooking("G-9", "L-9", 4, 10000, 0)
	if err != nil {
		t.Fatalf("new group: %v", err)
	}
	if _, err := a.AddMember("m-1"); err != nil {
		t.Fatalf("add m-1: %v", err)
	}
	seat, err := a.ReplaceMember(1, "holder-x")
	if err != nil {
		t.Fatalf("replace seat 1: %v", err)
	}
	if seat.Seq != 1 || seat.Holder != "holder-x" || seat.Status != impl.SeatActive {
		t.Fatalf("replaced seat = %+v", seat)
	}
	if a.Group.GroupID != "G-9" {
		t.Fatalf("group identity changed to %s", a.Group.GroupID)
	}
	if got := a.UsedCapacity(); got != 1 {
		t.Fatalf("want used capacity 1, got %d", got)
	}
}

func TestReplaceMemberRejectsUnknownSeat(t *testing.T) {
	a, err := impl.NewGroupBooking("G-10", "L-10", 4, 10000, 0)
	if err != nil {
		t.Fatalf("new group: %v", err)
	}
	if _, err := a.AddMember("m-1"); err != nil {
		t.Fatalf("add m-1: %v", err)
	}
	if _, err := a.ReplaceMember(9, "holder-x"); !errors.Is(err, impl.ErrSeatUnknown) {
		t.Fatalf("want ErrSeatUnknown, got %v", err)
	}
}

func TestReplaceMemberRejectedAfterWindowClosed(t *testing.T) {
	a, err := impl.NewGroupBooking("G-11", "L-11", 4, 10000, 0)
	if err != nil {
		t.Fatalf("new group: %v", err)
	}
	if _, err := a.AddMember("m-1"); err != nil {
		t.Fatalf("add m-1: %v", err)
	}
	if err := a.CloseReplacementWindow(); err != nil {
		t.Fatalf("close replacement window: %v", err)
	}
	if _, err := a.ReplaceMember(1, "holder-x"); !errors.Is(err, impl.ErrReplacementClosed) {
		t.Fatalf("want ErrReplacementClosed, got %v", err)
	}
}

func TestRecomputeGroupFeeUsesActiveSeatsAndDiscount(t *testing.T) {
	a, err := impl.NewGroupBooking("G-12", "L-12", 6, 5000, 500)
	if err != nil {
		t.Fatalf("new group: %v", err)
	}
	for _, member := range []string{"m-1", "m-2", "m-3", "m-4"} {
		if _, err := a.AddMember(member); err != nil {
			t.Fatalf("add %s: %v", member, err)
		}
	}
	fee, err := a.RecomputeGroupFee()
	if err != nil {
		t.Fatalf("recompute fee: %v", err)
	}
	if fee != 19000 {
		t.Fatalf("want fee 19000, got %d", fee)
	}
}

func TestSettleRemainingCountsActiveSeats(t *testing.T) {
	a, err := impl.NewGroupBooking("G-13", "L-13", 6, 8000, 0)
	if err != nil {
		t.Fatalf("new group: %v", err)
	}
	for _, member := range []string{"m-1", "m-2", "m-3", "m-4", "m-5"} {
		if _, err := a.AddMember(member); err != nil {
			t.Fatalf("add %s: %v", member, err)
		}
	}
	for _, member := range []string{"m-2", "m-4"} {
		if _, err := a.CancelMember(member); err != nil {
			t.Fatalf("cancel %s: %v", member, err)
		}
	}
	settlement, err := a.SettleRemaining()
	if err != nil {
		t.Fatalf("settle remaining: %v", err)
	}
	if settlement.ActiveSeats != 3 || settlement.AmountCents != 24000 {
		t.Fatalf("settlement = %+v", settlement)
	}
}

func TestConcurrentAddMembersNeverExceedCapacity(t *testing.T) {
	a, err := impl.NewGroupBooking("G-14", "L-14", 5, 1000, 0)
	if err != nil {
		t.Fatalf("new group: %v", err)
	}
	var mu sync.Mutex
	ok, full := 0, 0
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				_, err := a.AddMember(fmt.Sprintf("m-%d-%d", w, i))
				mu.Lock()
				switch {
				case err == nil:
					ok++
				case errors.Is(err, impl.ErrGroupFull):
					full++
				}
				mu.Unlock()
			}
		}(w)
	}
	wg.Wait()
	if ok != 5 || full != 75 {
		t.Fatalf("want 5 successes and 75 full errors, got %d and %d", ok, full)
	}
	if got := a.UsedCapacity(); got != 5 {
		t.Fatalf("want used capacity 5, got %d", got)
	}
}
