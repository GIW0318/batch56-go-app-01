package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-booking-05"
)

func TestClosurePauseAcrossDaysUsesRemainingOpenTime(t *testing.T) {
	board := impl.NewDeadlineBoard(60)
	deadline, err := board.CreatePending("r1", 0, []impl.ClosureSpan{
		{Start: 1000, End: 2 * 86400},
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := int64(2*86400 + 2600); deadline != want {
		t.Fatalf("deadline = %d, want %d", deadline, want)
	}
}

func TestOverlappingClosuresAreMergedWithoutDoubleCounting(t *testing.T) {
	board := impl.NewDeadlineBoard(30)
	deadline, err := board.CreatePending("r1", 0, []impl.ClosureSpan{
		{Start: 1500, End: 1900},
		{Start: 1800, End: 2400},
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := int64(2700); deadline != want {
		t.Fatalf("deadline = %d, want %d", deadline, want)
	}
}

func TestExtensionPausesForWholeClosure(t *testing.T) {
	board := impl.NewDeadlineBoard(30)
	if _, err := board.CreatePending("r1", 0, nil); err != nil {
		t.Fatal(err)
	}
	deadline, err := board.ExtendByClosure("r1", impl.ClosureSpan{Start: 1000, End: 172800})
	if err != nil {
		t.Fatal(err)
	}
	if want := int64(173600); deadline != want {
		t.Fatalf("deadline = %d, want %d", deadline, want)
	}
}

func TestDeadlineBoundaryRaceHasSingleWinner(t *testing.T) {
	board := impl.NewDeadlineBoard(30)
	if _, err := board.CreatePending("r1", 0, nil); err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	var confirmErr error
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		confirmErr = board.Confirm("r1", 1800)
	}()
	go func() {
		defer wg.Done()
		<-start
		board.SweepExpired(1800)
	}()
	close(start)
	wg.Wait()

	state := board.Status("r1")
	switch state {
	case "confirmed":
		if confirmErr != nil {
			t.Fatalf("confirmed winner returned %v", confirmErr)
		}
	case "released":
		if !errors.Is(confirmErr, impl.ErrAlreadyDecided) {
			t.Fatalf("released winner confirm error = %v", confirmErr)
		}
	default:
		t.Fatalf("state = %q, want confirmed or released", state)
	}
	if got := board.FenceVersion(); got != 1 {
		t.Fatalf("fence = %d, want 1", got)
	}
}

func TestConcurrentRejectAndRefundCreateOneRefund(t *testing.T) {
	const count = 100
	board := impl.NewDeadlineBoard(1)
	for i := 0; i < count; i++ {
		id := fmt.Sprintf("r%d", i)
		if _, err := board.CreatePending(id, 0, nil); err != nil {
			t.Fatal(err)
		}
	}
	if released := board.SweepExpired(60); len(released) != count {
		t.Fatalf("released %d reservations, want %d", len(released), count)
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(count * 2)
	for i := 0; i < count; i++ {
		id := fmt.Sprintf("r%d", i)
		go func() {
			defer wg.Done()
			<-start
			_ = board.RejectLateConfirm(id, 61)
		}()
		go func() {
			defer wg.Done()
			<-start
			_, _ = board.RefundOnce(id)
		}()
	}
	close(start)
	wg.Wait()

	if got := board.RefundCount(); got != count {
		t.Fatalf("refund count = %d, want %d", got, count)
	}
}

func TestRejectedIDCannotBeReused(t *testing.T) {
	board := impl.NewDeadlineBoard(1)
	if _, err := board.CreatePending("r1", 0, nil); err != nil {
		t.Fatal(err)
	}
	board.SweepExpired(60)
	if err := board.RejectLateConfirm("r1", 61); err != nil {
		t.Fatal(err)
	}
	if _, err := board.CreatePending("r1", 100, nil); !errors.Is(err, impl.ErrAlreadyDecided) {
		t.Fatalf("reuse error = %v, want ErrAlreadyDecided", err)
	}
	if _, err := board.CreatePending("r2", 100, nil); err != nil {
		t.Fatal(err)
	}
	if seq, ok := board.SeqOf("r2"); !ok || seq != 2 {
		t.Fatalf("r2 seq = %d, %v; want 2, true", seq, ok)
	}
}

func TestClockRollbackDoesNotReviveReleasedReservation(t *testing.T) {
	board := impl.NewDeadlineBoard(1)
	if _, err := board.CreatePending("r1", 1000, nil); err != nil {
		t.Fatal(err)
	}
	if released := board.SweepExpired(1060); len(released) != 1 {
		t.Fatalf("released = %v, want [r1]", released)
	}
	if err := board.Confirm("r1", 0); !errors.Is(err, impl.ErrAlreadyDecided) {
		t.Fatalf("rolled-back confirm error = %v, want ErrAlreadyDecided", err)
	}
	if err := board.RejectLateConfirm("r1", 0); err != nil {
		t.Fatalf("rolled-back late confirm failed: %v", err)
	}
	if state := board.Status("r1"); state != "rejected" {
		t.Fatalf("state = %q, want rejected", state)
	}
	if count := board.RefundCount(); count != 1 {
		t.Fatalf("refund count = %d, want 1", count)
	}
}

func TestSweepAtDeadlineIsExpired(t *testing.T) {
	board := impl.NewDeadlineBoard(30)
	if _, err := board.CreatePending("r1", 0, nil); err != nil {
		t.Fatal(err)
	}
	if released := board.SweepExpired(1799); len(released) != 0 {
		t.Fatalf("released before deadline = %v, want none", released)
	}
	if err := board.Confirm("r1", 1800); err != nil {
		t.Fatalf("confirm at deadline failed: %v", err)
	}
	if state := board.Status("r1"); state != "confirmed" {
		t.Fatalf("state = %q, want confirmed", state)
	}
}
