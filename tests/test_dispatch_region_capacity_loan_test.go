package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-dispatch-03"
)

func mustDispatchBook(t *testing.T) *impl.RegionCapacityLoan {
	t.Helper()
	book := impl.NewRegionBook()
	if book == nil {
		t.Fatalf("NewRegionBook returned nil")
	}
	if err := book.AddRegion("north", 2); err != nil {
		t.Fatalf("AddRegion(north) failed: %v", err)
	}
	if err := book.AddRegion("south", 3); err != nil {
		t.Fatalf("AddRegion(south) failed: %v", err)
	}
	return book
}

func mustCapLoan(t *testing.T, book *impl.RegionCapacityLoan, from, to string, cap int) {
	t.Helper()
	if err := book.CapLoan(from, to, cap); err != nil {
		t.Fatalf("CapLoan(%q,%q,%d) failed: %v", from, to, cap, err)
	}
}

func mustRequestLoan(t *testing.T, book *impl.RegionCapacityLoan, from, to, key string, units int, dueAt int64) impl.SupportLoan {
	t.Helper()
	loan, err := book.RequestLoan(from, to, key, units, dueAt)
	if err != nil {
		t.Fatalf("RequestLoan(%q,%q,%q,%d) failed: %v", from, to, key, units, err)
	}
	return loan
}

func mustDispatch(t *testing.T, book *impl.RegionCapacityLoan, order, from, to, key string) impl.DispatchResult {
	t.Helper()
	result, err := book.DispatchCrossRegion(order, from, to, key)
	if err != nil {
		t.Fatalf("DispatchCrossRegion(%q,%q,%q,%q) failed: %v", order, from, to, key, err)
	}
	return result
}

func TestAddRegionValidation(t *testing.T) {
	book := impl.NewRegionBook()
	if err := book.AddRegion("", 2); !errors.Is(err, impl.ErrInvalidRegion) {
		t.Fatalf("blank region error = %v, want ErrInvalidRegion", err)
	}
	if err := book.AddRegion("north", 0); !errors.Is(err, impl.ErrInvalidRegion) {
		t.Fatalf("zero limit error = %v, want ErrInvalidRegion", err)
	}
	if err := book.AddRegion("north", -1); !errors.Is(err, impl.ErrInvalidRegion) {
		t.Fatalf("negative limit error = %v, want ErrInvalidRegion", err)
	}
	if err := book.AddRegion("north", 2); err != nil {
		t.Fatalf("AddRegion(north) failed: %v", err)
	}
	if err := book.AddRegion("north", 3); !errors.Is(err, impl.ErrRegionExists) {
		t.Fatalf("duplicate region error = %v, want ErrRegionExists", err)
	}
}

func TestNewBookUsageStartsEmpty(t *testing.T) {
	book := mustDispatchBook(t)
	usage, err := book.RegionUsage("north")
	if err != nil {
		t.Fatalf("RegionUsage(north) failed: %v", err)
	}
	want := impl.RegionUsage{RegionID: "north", Limit: 2, InFlight: 0, Reserved: 0, Overflow: 0}
	if usage != want {
		t.Fatalf("usage = %+v, want %+v", usage, want)
	}
	if got := book.OrdersIn("north"); len(got) != 0 {
		t.Fatalf("orders = %v, want none", got)
	}
	if got := book.LoansFor("north", "south"); len(got) != 0 {
		t.Fatalf("loans = %v, want none", got)
	}
	if _, err := book.RegionUsage("west"); !errors.Is(err, impl.ErrRegionNotFound) {
		t.Fatalf("unknown region usage error = %v, want ErrRegionNotFound", err)
	}
}

func TestReserveCapacityHoldsUnit(t *testing.T) {
	book := mustDispatchBook(t)
	reservation, err := book.ReserveCapacity("north", "res-1")
	if err != nil {
		t.Fatalf("ReserveCapacity failed: %v", err)
	}
	if reservation.ID != "res-1" || reservation.RegionID != "north" || reservation.State != impl.ReservationStateHeld {
		t.Fatalf("reservation = %+v, want held res-1 in north", reservation)
	}
	usage, err := book.RegionUsage("north")
	if err != nil {
		t.Fatalf("RegionUsage failed: %v", err)
	}
	if usage.Reserved != 1 || usage.InFlight != 0 {
		t.Fatalf("usage = %+v, want one reserved unit", usage)
	}
	if _, err := book.ReserveCapacity("north", "res-1"); !errors.Is(err, impl.ErrReservationExists) {
		t.Fatalf("duplicate reservation error = %v, want ErrReservationExists", err)
	}
	if _, err := book.ReserveCapacity("west", "res-2"); !errors.Is(err, impl.ErrRegionNotFound) {
		t.Fatalf("unknown region reservation error = %v, want ErrRegionNotFound", err)
	}
	if _, err := book.ReserveCapacity("north", ""); !errors.Is(err, impl.ErrInvalidReservation) {
		t.Fatalf("blank reservation error = %v, want ErrInvalidReservation", err)
	}
}

func TestReserveCapacityStopsAtLimit(t *testing.T) {
	book := mustDispatchBook(t)
	if _, err := book.ReserveCapacity("north", "res-1"); err != nil {
		t.Fatalf("ReserveCapacity(res-1) failed: %v", err)
	}
	if _, err := book.ReserveCapacity("north", "res-2"); err != nil {
		t.Fatalf("ReserveCapacity(res-2) failed: %v", err)
	}
	if _, err := book.ReserveCapacity("north", "res-3"); !errors.Is(err, impl.ErrCapacityExceeded) {
		t.Fatalf("over-limit reservation error = %v, want ErrCapacityExceeded", err)
	}
	usage, err := book.RegionUsage("north")
	if err != nil {
		t.Fatalf("RegionUsage failed: %v", err)
	}
	if usage.Reserved != 2 {
		t.Fatalf("reserved = %d, want 2", usage.Reserved)
	}
}

func TestReleaseReservationErrors(t *testing.T) {
	book := mustDispatchBook(t)
	if _, err := book.ReserveCapacity("north", "res-1"); err != nil {
		t.Fatalf("ReserveCapacity failed: %v", err)
	}
	if err := book.ReleaseReservation("res-1"); err != nil {
		t.Fatalf("ReleaseReservation failed: %v", err)
	}
	usage, err := book.RegionUsage("north")
	if err != nil {
		t.Fatalf("RegionUsage failed: %v", err)
	}
	if usage.Reserved != 0 {
		t.Fatalf("reserved after release = %d, want 0", usage.Reserved)
	}
	if err := book.ReleaseReservation("res-1"); !errors.Is(err, impl.ErrReservationNotFound) {
		t.Fatalf("second release error = %v, want ErrReservationNotFound", err)
	}
	if err := book.ReleaseReservation("res-404"); !errors.Is(err, impl.ErrReservationNotFound) {
		t.Fatalf("unknown release error = %v, want ErrReservationNotFound", err)
	}
}

func TestCapLoanValidation(t *testing.T) {
	book := mustDispatchBook(t)
	if err := book.CapLoan("west", "north", 2); !errors.Is(err, impl.ErrRegionNotFound) {
		t.Fatalf("unknown source error = %v, want ErrRegionNotFound", err)
	}
	if err := book.CapLoan("north", "west", 2); !errors.Is(err, impl.ErrRegionNotFound) {
		t.Fatalf("unknown target error = %v, want ErrRegionNotFound", err)
	}
	if err := book.CapLoan("north", "north", 2); !errors.Is(err, impl.ErrInvalidLoan) {
		t.Fatalf("same region loan error = %v, want ErrInvalidLoan", err)
	}
	if err := book.CapLoan("north", "south", -1); !errors.Is(err, impl.ErrInvalidLoan) {
		t.Fatalf("negative cap error = %v, want ErrInvalidLoan", err)
	}
	if err := book.CapLoan("north", "south", 2); err != nil {
		t.Fatalf("CapLoan failed: %v", err)
	}
}

func TestRequestLoanReservesTargetCapacity(t *testing.T) {
	book := mustDispatchBook(t)
	mustCapLoan(t, book, "north", "south", 5)
	loan := mustRequestLoan(t, book, "north", "south", "loan-1", 2, 100)
	if loan.Key != "loan-1" || loan.Units != 2 || loan.Used != 0 || loan.DueAt != 100 || loan.State != impl.LoanBorrowed {
		t.Fatalf("loan = %+v, want two unused borrowed units due at 100", loan)
	}
	usage, err := book.RegionUsage("south")
	if err != nil {
		t.Fatalf("RegionUsage failed: %v", err)
	}
	if usage.Reserved != 2 {
		t.Fatalf("south reserved = %d, want 2", usage.Reserved)
	}
	if _, err := book.RequestLoan("north", "south", "loan-2", 2, 100); !errors.Is(err, impl.ErrCapacityExceeded) {
		t.Fatalf("over-capacity loan error = %v, want ErrCapacityExceeded", err)
	}
	if _, err := book.RequestLoan("north", "west", "loan-3", 1, 100); !errors.Is(err, impl.ErrRegionNotFound) {
		t.Fatalf("unknown target error = %v, want ErrRegionNotFound", err)
	}
}

func TestRequestLoanCapAndIdempotency(t *testing.T) {
	book := mustDispatchBook(t)
	mustCapLoan(t, book, "north", "south", 2)
	first := mustRequestLoan(t, book, "north", "south", "loan-1", 2, 100)
	if _, err := book.RequestLoan("north", "south", "loan-2", 1, 100); !errors.Is(err, impl.ErrLoanCapExceeded) {
		t.Fatalf("over-cap loan error = %v, want ErrLoanCapExceeded", err)
	}
	again := mustRequestLoan(t, book, "north", "south", "loan-1", 2, 100)
	if again.Key != first.Key || again.Units != first.Units || again.Used != first.Used {
		t.Fatalf("idempotent loan = %+v, want %+v", again, first)
	}
	usage, err := book.RegionUsage("south")
	if err != nil {
		t.Fatalf("RegionUsage failed: %v", err)
	}
	if usage.Reserved != 2 {
		t.Fatalf("south reserved after retry = %d, want 2", usage.Reserved)
	}
	if _, err := book.RequestLoan("north", "south", "loan-1", 1, 100); !errors.Is(err, impl.ErrLoanKeyConflict) {
		t.Fatalf("conflicting terms error = %v, want ErrLoanKeyConflict", err)
	}
	if _, err := book.RequestLoan("north", "south", "loan-3", 0, 100); !errors.Is(err, impl.ErrInvalidLoan) {
		t.Fatalf("zero units error = %v, want ErrInvalidLoan", err)
	}
	if _, err := book.RequestLoan("north", "south", "loan-3", 1, 0); !errors.Is(err, impl.ErrInvalidLoan) {
		t.Fatalf("zero due time error = %v, want ErrInvalidLoan", err)
	}
}

func TestDispatchRequiresActiveLoan(t *testing.T) {
	book := mustDispatchBook(t)
	if _, err := book.DispatchCrossRegion("o1", "north", "south", "loan-404"); !errors.Is(err, impl.ErrLoanNotFound) {
		t.Fatalf("missing loan error = %v, want ErrLoanNotFound", err)
	}
	mustCapLoan(t, book, "north", "south", 2)
	mustRequestLoan(t, book, "north", "south", "loan-1", 1, 100)
	if _, err := book.DispatchCrossRegion("o1", "south", "north", "loan-1"); !errors.Is(err, impl.ErrLoanNotFound) {
		t.Fatalf("wrong pair error = %v, want ErrLoanNotFound", err)
	}
}

func TestDispatchConsumesLoanUnits(t *testing.T) {
	book := mustDispatchBook(t)
	mustCapLoan(t, book, "north", "south", 3)
	mustRequestLoan(t, book, "north", "south", "loan-1", 2, 100)
	result := mustDispatch(t, book, "o1", "north", "south", "loan-1")
	if result.OrderID != "o1" || result.HomeRegion != "north" || result.Region != "south" || result.LoanKey != "loan-1" || result.Overflow {
		t.Fatalf("dispatch result = %+v, want o1 from north into south without overflow", result)
	}
	usage, err := book.RegionUsage("south")
	if err != nil {
		t.Fatalf("RegionUsage failed: %v", err)
	}
	if usage.InFlight != 1 || usage.Reserved != 1 {
		t.Fatalf("south usage = %+v, want one in-flight and one still reserved", usage)
	}
	if got := book.OrdersIn("south"); len(got) != 1 || got[0] != "o1" {
		t.Fatalf("south orders = %v, want [o1]", got)
	}
	if _, err := book.DispatchCrossRegion("o1", "north", "south", "loan-1"); !errors.Is(err, impl.ErrOrderExists) {
		t.Fatalf("duplicate dispatch error = %v, want ErrOrderExists", err)
	}
	loans := book.LoansFor("north", "south")
	if len(loans) != 1 || loans[0].Used != 1 {
		t.Fatalf("loans = %+v, want one loan using exactly one unit", loans)
	}
}

func TestDispatchRejectsExhaustedLoan(t *testing.T) {
	book := mustDispatchBook(t)
	mustCapLoan(t, book, "north", "south", 1)
	mustRequestLoan(t, book, "north", "south", "loan-1", 1, 100)
	mustDispatch(t, book, "o1", "north", "south", "loan-1")
	if _, err := book.DispatchCrossRegion("o2", "north", "south", "loan-1"); !errors.Is(err, impl.ErrLoanExhausted) {
		t.Fatalf("exhausted loan error = %v, want ErrLoanExhausted", err)
	}
	if got := book.OrdersIn("south"); len(got) != 1 || got[0] != "o1" {
		t.Fatalf("south orders = %v, want only [o1]", got)
	}
}

func TestReturnLoanMovesOrderHome(t *testing.T) {
	book := mustDispatchBook(t)
	mustCapLoan(t, book, "north", "south", 2)
	mustRequestLoan(t, book, "north", "south", "loan-1", 2, 100)
	mustDispatch(t, book, "o1", "north", "south", "loan-1")

	results, err := book.ReturnLoan("loan-1")
	if err != nil {
		t.Fatalf("ReturnLoan failed: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("return results = %+v, want one result", results)
	}
	got := results[0]
	if got.OrderID != "o1" || got.Region != "north" || !got.Returned || got.Overflow || got.Reason != "" {
		t.Fatalf("return result = %+v, want o1 returned to north", got)
	}
	north, err := book.RegionUsage("north")
	if err != nil {
		t.Fatalf("RegionUsage(north) failed: %v", err)
	}
	if north.InFlight != 1 {
		t.Fatalf("north in-flight = %d, want 1", north.InFlight)
	}
	south, err := book.RegionUsage("south")
	if err != nil {
		t.Fatalf("RegionUsage(south) failed: %v", err)
	}
	if south.InFlight != 0 || south.Reserved != 0 {
		t.Fatalf("south usage = %+v, want neither in-flight nor reserved units", south)
	}
	loans := book.LoansFor("north", "south")
	if len(loans) != 1 || loans[0].State != impl.LoanReturned {
		t.Fatalf("loans = %+v, want one returned loan", loans)
	}
	if _, err := book.ReturnLoan("loan-1"); !errors.Is(err, impl.ErrLoanClosed) {
		t.Fatalf("second return error = %v, want ErrLoanClosed", err)
	}
}

func TestReturnLoanWhenHomeFullMarksOverflow(t *testing.T) {
	book := impl.NewRegionBook()
	if err := book.AddRegion("north", 1); err != nil {
		t.Fatalf("AddRegion(north) failed: %v", err)
	}
	if err := book.AddRegion("south", 3); err != nil {
		t.Fatalf("AddRegion(south) failed: %v", err)
	}
	if _, err := book.ReserveCapacity("north", "res-1"); err != nil {
		t.Fatalf("ReserveCapacity failed: %v", err)
	}
	mustCapLoan(t, book, "north", "south", 1)
	mustRequestLoan(t, book, "north", "south", "loan-1", 1, 100)
	mustDispatch(t, book, "o1", "north", "south", "loan-1")

	results, err := book.ReturnLoan("loan-1")
	if err != nil {
		t.Fatalf("ReturnLoan failed: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("return results = %+v, want one result", results)
	}
	got := results[0]
	if got.OrderID != "o1" || got.Region != "north" || got.Returned || !got.Overflow {
		t.Fatalf("return result = %+v, want o1 kept in north with overflow", got)
	}
	north, err := book.RegionUsage("north")
	if err != nil {
		t.Fatalf("RegionUsage(north) failed: %v", err)
	}
	if north.InFlight != 1 || north.Reserved != 1 || north.Overflow != 1 {
		t.Fatalf("north usage = %+v, want one in-flight, one reserved and one overflow", north)
	}
	loans := book.LoansFor("north", "south")
	if len(loans) != 1 || loans[0].State != impl.LoanOverflow {
		t.Fatalf("loans = %+v, want one overflow loan", loans)
	}
	record, err := book.MarkOverflow("o1", "home_full")
	if err != nil {
		t.Fatalf("MarkOverflow failed: %v", err)
	}
	if record.OrderID != "o1" || record.Region != "north" || record.Reason != "home_full" {
		t.Fatalf("overflow record = %+v, want o1 in north with reason home_full", record)
	}
	snap := book.Snapshot()
	if len(snap.Orders) != 1 || snap.Orders[0].State != impl.OrderOverflow {
		t.Fatalf("snapshot orders = %+v, want one overflow order", snap.Orders)
	}
	if _, err := book.MarkOverflow("o-404", "missing"); !errors.Is(err, impl.ErrOrderNotFound) {
		t.Fatalf("unknown order overflow error = %v, want ErrOrderNotFound", err)
	}
}

func TestAdjustCapacityKeepsInFlight(t *testing.T) {
	book := mustDispatchBook(t)
	if _, err := book.ReserveCapacity("north", "res-1"); err != nil {
		t.Fatalf("ReserveCapacity failed: %v", err)
	}
	mustCapLoan(t, book, "north", "south", 1)
	mustRequestLoan(t, book, "north", "south", "loan-1", 1, 100)
	mustDispatch(t, book, "o1", "north", "south", "loan-1")
	if _, err := book.ReturnLoan("loan-1"); err != nil {
		t.Fatalf("ReturnLoan failed: %v", err)
	}

	if err := book.AdjustCapacity("north", 1); err != nil {
		t.Fatalf("AdjustCapacity failed: %v", err)
	}
	usage, err := book.RegionUsage("north")
	if err != nil {
		t.Fatalf("RegionUsage failed: %v", err)
	}
	if usage.Limit != 1 || usage.InFlight != 1 || usage.Reserved != 1 {
		t.Fatalf("usage after adjustment = %+v, want existing in-flight and reservation untouched", usage)
	}
	if got := book.OrdersIn("north"); len(got) != 1 || got[0] != "o1" {
		t.Fatalf("north orders = %v, want [o1]", got)
	}
	if _, err := book.ReserveCapacity("north", "res-2"); !errors.Is(err, impl.ErrCapacityExceeded) {
		t.Fatalf("new reservation after lowering error = %v, want ErrCapacityExceeded", err)
	}
	if err := book.AdjustCapacity("west", 2); !errors.Is(err, impl.ErrRegionNotFound) {
		t.Fatalf("unknown adjustment error = %v, want ErrRegionNotFound", err)
	}
	if err := book.AdjustCapacity("north", 0); !errors.Is(err, impl.ErrInvalidRegion) {
		t.Fatalf("zero limit adjustment error = %v, want ErrInvalidRegion", err)
	}
}

func TestSnapshotRestoreKeepsRegionBook(t *testing.T) {
	book := mustDispatchBook(t)
	mustCapLoan(t, book, "north", "south", 2)
	mustRequestLoan(t, book, "north", "south", "loan-1", 2, 100)
	mustDispatch(t, book, "o1", "north", "south", "loan-1")

	snap := book.Snapshot()
	if len(snap.Regions) != 2 || len(snap.Loans) != 1 || len(snap.Orders) != 1 {
		t.Fatalf("snapshot = %+v, want two regions, one loan and one order", snap)
	}

	fresh := impl.NewRegionBook()
	if err := fresh.Restore(snap); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	south, err := fresh.RegionUsage("south")
	if err != nil {
		t.Fatalf("RegionUsage failed: %v", err)
	}
	if south.Limit != 3 || south.InFlight != 1 || south.Reserved != 1 {
		t.Fatalf("restored south usage = %+v, want one in-flight and one reserved", south)
	}
	loans := fresh.LoansFor("north", "south")
	if len(loans) != 1 || loans[0].Used != 1 || loans[0].State != impl.LoanBorrowed {
		t.Fatalf("restored loans = %+v, want one borrowed loan using one unit", loans)
	}
	if got := fresh.OrdersIn("south"); len(got) != 1 || got[0] != "o1" {
		t.Fatalf("restored orders = %v, want [o1]", got)
	}

	bad := snap
	bad.Regions[0].Limit = 0
	if err := fresh.Restore(bad); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad snapshot error = %v, want ErrBadSnapshot", err)
	}
}
