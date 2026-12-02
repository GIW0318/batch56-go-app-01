package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-booking-05"
)

func TestCreatePendingReturnsDeadline(t *testing.T) {
	board := impl.NewDeadlineBoard(30)
	deadline, err := board.CreatePending("r1", 1000, nil)
	if err != nil {
		t.Fatalf("creating a pending reservation failed: %v", err)
	}
	if deadline != 2800 {
		t.Fatalf("deadline = %d, want 2800", deadline)
	}
	if state := board.Status("r1"); state != "pending" {
		t.Fatalf("state = %q, want pending", state)
	}
}

func TestCreatePendingAssignsSequentialNumbers(t *testing.T) {
	board := impl.NewDeadlineBoard(10)
	if _, err := board.CreatePending("r1", 0, nil); err != nil {
		t.Fatalf("first reservation failed: %v", err)
	}
	if _, err := board.CreatePending("r2", 0, nil); err != nil {
		t.Fatalf("second reservation failed: %v", err)
	}
	first, ok := board.SeqOf("r1")
	if !ok || first != 1 {
		t.Fatalf("seq of r1 = %d, %v; want 1, true", first, ok)
	}
	second, ok := board.SeqOf("r2")
	if !ok || second != 2 {
		t.Fatalf("seq of r2 = %d, %v; want 2, true", second, ok)
	}
}

func TestConfirmBeforeDeadline(t *testing.T) {
	board := impl.NewDeadlineBoard(30)
	if _, err := board.CreatePending("r1", 1000, nil); err != nil {
		t.Fatalf("creating reservation failed: %v", err)
	}
	if err := board.Confirm("r1", 2000); err != nil {
		t.Fatalf("confirming before the deadline failed: %v", err)
	}
	if state := board.Status("r1"); state != "confirmed" {
		t.Fatalf("state = %q, want confirmed", state)
	}
}

func TestConfirmAfterDeadlineRejected(t *testing.T) {
	board := impl.NewDeadlineBoard(30)
	if _, err := board.CreatePending("r1", 1000, nil); err != nil {
		t.Fatalf("creating reservation failed: %v", err)
	}
	err := board.Confirm("r1", 2801)
	if !errors.Is(err, impl.ErrDeadlinePassed) {
		t.Fatalf("confirm after deadline error = %v, want ErrDeadlinePassed", err)
	}
	if state := board.Status("r1"); state != "pending" {
		t.Fatalf("state = %q, want pending", state)
	}
}

func TestSweepReleasesOnlyExpired(t *testing.T) {
	board := impl.NewDeadlineBoard(30)
	if _, err := board.CreatePending("r1", 1000, nil); err != nil {
		t.Fatalf("creating r1 failed: %v", err)
	}
	if _, err := board.CreatePending("r2", 2500, nil); err != nil {
		t.Fatalf("creating r2 failed: %v", err)
	}
	released := board.SweepExpired(3000)
	if len(released) != 1 || released[0] != "r1" {
		t.Fatalf("released = %v, want [r1]", released)
	}
	if state := board.Status("r1"); state != "released" {
		t.Fatalf("state of r1 = %q, want released", state)
	}
	if state := board.Status("r2"); state != "pending" {
		t.Fatalf("state of r2 = %q, want pending", state)
	}
	if pending := board.PendingCount(); pending != 1 {
		t.Fatalf("pending count = %d, want 1", pending)
	}
}

func TestSweepIsIdempotent(t *testing.T) {
	board := impl.NewDeadlineBoard(30)
	if _, err := board.CreatePending("r1", 1000, nil); err != nil {
		t.Fatalf("creating reservation failed: %v", err)
	}
	first := board.SweepExpired(3000)
	if len(first) != 1 {
		t.Fatalf("first sweep released %d reservations, want 1", len(first))
	}
	second := board.SweepExpired(3000)
	if len(second) != 0 {
		t.Fatalf("second sweep released %v, want none", second)
	}
	if refunds := board.RefundCount(); refunds != 0 {
		t.Fatalf("refund count = %d, want 0 (a sweep releases but does not refund)", refunds)
	}
}

func TestConfirmAfterSweepFails(t *testing.T) {
	board := impl.NewDeadlineBoard(30)
	if _, err := board.CreatePending("r1", 1000, nil); err != nil {
		t.Fatalf("creating reservation failed: %v", err)
	}
	if len(board.SweepExpired(3000)) != 1 {
		t.Fatalf("sweep must release the expired reservation")
	}
	err := board.Confirm("r1", 3001)
	if !errors.Is(err, impl.ErrAlreadyDecided) {
		t.Fatalf("confirm after release error = %v, want ErrAlreadyDecided", err)
	}
	if state := board.Status("r1"); state != "released" {
		t.Fatalf("state = %q, want released", state)
	}
}

func TestExtendByClosurePushesDeadline(t *testing.T) {
	board := impl.NewDeadlineBoard(30)
	if _, err := board.CreatePending("r1", 1000, nil); err != nil {
		t.Fatalf("creating reservation failed: %v", err)
	}
	extended, err := board.ExtendByClosure("r1", impl.ClosureSpan{Start: 2000, End: 2600})
	if err != nil {
		t.Fatalf("extending by a closure span failed: %v", err)
	}
	if extended != 3400 {
		t.Fatalf("extended deadline = %d, want 3400", extended)
	}
	stored, ok := board.DeadlineOf("r1")
	if !ok || stored != 3400 {
		t.Fatalf("stored deadline = %d, %v; want 3400, true", stored, ok)
	}
}

func TestClosureAtCreationIsDeducted(t *testing.T) {
	board := impl.NewDeadlineBoard(30)
	deadline, err := board.CreatePending("r1", 1000, []impl.ClosureSpan{{Start: 1500, End: 1900}})
	if err != nil {
		t.Fatalf("creating reservation with closure failed: %v", err)
	}
	if deadline != 3200 {
		t.Fatalf("deadline = %d, want 3200", deadline)
	}
}

func TestConfirmWinsFence(t *testing.T) {
	board := impl.NewDeadlineBoard(30)
	if _, err := board.CreatePending("r1", 1000, nil); err != nil {
		t.Fatalf("creating reservation failed: %v", err)
	}
	before := board.FenceVersion()
	if err := board.Confirm("r1", 2000); err != nil {
		t.Fatalf("confirming failed: %v", err)
	}
	if after := board.FenceVersion(); after != before+1 {
		t.Fatalf("fence version = %d, want %d", after, before+1)
	}
	released := board.SweepExpired(5000)
	if len(released) != 0 {
		t.Fatalf("sweep released %v after confirmation, want none", released)
	}
	if state := board.Status("r1"); state != "confirmed" {
		t.Fatalf("state = %q, want confirmed", state)
	}
}

func TestSweepAdvancesFence(t *testing.T) {
	board := impl.NewDeadlineBoard(30)
	if _, err := board.CreatePending("r1", 1000, nil); err != nil {
		t.Fatalf("creating reservation failed: %v", err)
	}
	before := board.FenceVersion()
	if len(board.SweepExpired(3000)) != 1 {
		t.Fatalf("sweep must release the expired reservation")
	}
	if after := board.FenceVersion(); after != before+1 {
		t.Fatalf("fence version = %d, want %d", after, before+1)
	}
}

func TestSweepWithoutReleasesKeepsFence(t *testing.T) {
	board := impl.NewDeadlineBoard(30)
	if _, err := board.CreatePending("r1", 1000, nil); err != nil {
		t.Fatalf("creating reservation failed: %v", err)
	}
	if len(board.SweepExpired(3000)) != 1 {
		t.Fatalf("first sweep must release the expired reservation")
	}
	before := board.FenceVersion()
	if released := board.SweepExpired(4000); len(released) != 0 {
		t.Fatalf("second sweep released %v, want none", released)
	}
	if after := board.FenceVersion(); after != before {
		t.Fatalf("fence version moved to %d without a state change, want %d", after, before)
	}
}

func TestRefundOnceIdempotent(t *testing.T) {
	board := impl.NewDeadlineBoard(30)
	if _, err := board.CreatePending("r1", 1000, nil); err != nil {
		t.Fatalf("creating reservation failed: %v", err)
	}
	if len(board.SweepExpired(3000)) != 1 {
		t.Fatalf("sweep must release the expired reservation")
	}
	created, err := board.RefundOnce("r1")
	if err != nil {
		t.Fatalf("first refund failed: %v", err)
	}
	if !created {
		t.Fatalf("first refund must report a new refund")
	}
	again, err := board.RefundOnce("r1")
	if err != nil {
		t.Fatalf("second refund returned an error: %v", err)
	}
	if again {
		t.Fatalf("second refund must not create another refund")
	}
	if count := board.RefundCount(); count != 1 {
		t.Fatalf("refund count = %d, want 1", count)
	}
}

func TestRejectLateConfirmCreatesSingleRefund(t *testing.T) {
	board := impl.NewDeadlineBoard(30)
	if _, err := board.CreatePending("r1", 1000, nil); err != nil {
		t.Fatalf("creating reservation failed: %v", err)
	}
	if len(board.SweepExpired(3000)) != 1 {
		t.Fatalf("sweep must release the expired reservation")
	}
	if err := board.RejectLateConfirm("r1", 3100); err != nil {
		t.Fatalf("rejecting a late confirm failed: %v", err)
	}
	if state := board.Status("r1"); state != "rejected" {
		t.Fatalf("state = %q, want rejected", state)
	}
	if count := board.RefundCount(); count != 1 {
		t.Fatalf("refund count = %d, want 1", count)
	}
	if err := board.RejectLateConfirm("r1", 3200); !errors.Is(err, impl.ErrNotReleased) {
		t.Fatalf("second late confirm error = %v, want ErrNotReleased", err)
	}
	if count := board.RefundCount(); count != 1 {
		t.Fatalf("refund count after second rejection = %d, want 1", count)
	}
}

func TestRejectOnPendingReservation(t *testing.T) {
	board := impl.NewDeadlineBoard(30)
	if _, err := board.CreatePending("r1", 1000, nil); err != nil {
		t.Fatalf("creating reservation failed: %v", err)
	}
	err := board.RejectLateConfirm("r1", 2900)
	if !errors.Is(err, impl.ErrNotReleased) {
		t.Fatalf("late confirm on a pending reservation error = %v, want ErrNotReleased", err)
	}
	if state := board.Status("r1"); state != "pending" {
		t.Fatalf("state = %q, want pending", state)
	}
	if count := board.RefundCount(); count != 0 {
		t.Fatalf("refund count = %d, want 0", count)
	}
}
