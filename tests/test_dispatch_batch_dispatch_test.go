package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-dispatch-05"
)

func TestNewBatchStartsRunning(t *testing.T) {
	batch := impl.NewBatch("b1", 1000, 600)
	if state := batch.BatchState(); state != "running" {
		t.Fatalf("batch state = %q, want running", state)
	}
}

func TestAddLineRejectsDuplicateKey(t *testing.T) {
	batch := impl.NewBatch("b1", 0, 600)
	if err := batch.AddLine("a", "d1"); err != nil {
		t.Fatalf("adding a line failed: %v", err)
	}
	err := batch.AddLine("a", "d2")
	if !errors.Is(err, impl.ErrInvalidLine) {
		t.Fatalf("duplicate line error = %v, want ErrInvalidLine", err)
	}
}

func TestReserveThenDispatch(t *testing.T) {
	batch := impl.NewBatch("b1", 0, 600)
	if err := batch.AddLine("a", "d1"); err != nil {
		t.Fatalf("adding a line failed: %v", err)
	}
	if err := batch.ReservePerLine("a", 1); err != nil {
		t.Fatalf("reserving the line failed: %v", err)
	}
	if state := batch.LineState("a"); state != "reserved" {
		t.Fatalf("line state = %q, want reserved", state)
	}
	if count := batch.ReservedCount("d1"); count != 1 {
		t.Fatalf("reserved count for d1 = %d, want 1", count)
	}
	if err := batch.DispatchLine("a"); err != nil {
		t.Fatalf("dispatching the line failed: %v", err)
	}
	if state := batch.LineState("a"); state != "dispatched" {
		t.Fatalf("line state = %q, want dispatched", state)
	}
}

func TestReserveWithoutCapacityFailsLine(t *testing.T) {
	batch := impl.NewBatch("b1", 0, 600)
	if err := batch.AddLine("a", "d1"); err != nil {
		t.Fatalf("adding a line failed: %v", err)
	}
	err := batch.ReservePerLine("a", 0)
	if !errors.Is(err, impl.ErrNoCapacity) {
		t.Fatalf("reserve error = %v, want ErrNoCapacity", err)
	}
	if state := batch.LineState("a"); state != "failed" {
		t.Fatalf("line state = %q, want failed", state)
	}
	if count := batch.ReservedCount("d1"); count != 0 {
		t.Fatalf("reserved count = %d, want 0", count)
	}
}

func TestSingleLineFailureKeepsOthers(t *testing.T) {
	batch := impl.NewBatch("b1", 0, 600)
	for _, line := range []struct {
		key    string
		driver string
	}{{"a", "d1"}, {"b", "d2"}, {"c", "d1"}} {
		if err := batch.AddLine(line.key, line.driver); err != nil {
			t.Fatalf("adding line %s failed: %v", line.key, err)
		}
	}
	if err := batch.ReservePerLine("a", 1); err != nil {
		t.Fatalf("reserving a failed: %v", err)
	}
	if err := batch.DispatchLine("a"); err != nil {
		t.Fatalf("dispatching a failed: %v", err)
	}
	if err := batch.ReservePerLine("b", 0); !errors.Is(err, impl.ErrNoCapacity) {
		t.Fatalf("reserving b error = %v, want ErrNoCapacity", err)
	}
	if err := batch.ReservePerLine("c", 1); err != nil {
		t.Fatalf("reserving c failed: %v", err)
	}
	if err := batch.DispatchLine("c"); err != nil {
		t.Fatalf("dispatching c failed: %v", err)
	}
	success, failed := batch.CloseBatch()
	if len(success) != 2 || success[0] != "a" || success[1] != "c" {
		t.Fatalf("success list = %v, want [a c]", success)
	}
	if len(failed) != 1 || failed[0] != "b" {
		t.Fatalf("failed list = %v, want [b]", failed)
	}
	if state := batch.LineState("a"); state != "dispatched" {
		t.Fatalf("line a state = %q, want dispatched", state)
	}
	if state := batch.BatchState(); state != "partial" {
		t.Fatalf("batch state = %q, want partial", state)
	}
}

func TestDispatchRequiresReservation(t *testing.T) {
	batch := impl.NewBatch("b1", 0, 600)
	if err := batch.AddLine("a", "d1"); err != nil {
		t.Fatalf("adding a line failed: %v", err)
	}
	err := batch.DispatchLine("a")
	if !errors.Is(err, impl.ErrLineState) {
		t.Fatalf("dispatch error = %v, want ErrLineState", err)
	}
	if state := batch.LineState("a"); state != "pending" {
		t.Fatalf("line state = %q, want pending", state)
	}
}

func TestRollbackReleasesReservation(t *testing.T) {
	batch := impl.NewBatch("b1", 0, 600)
	if err := batch.AddLine("a", "d1"); err != nil {
		t.Fatalf("adding a line failed: %v", err)
	}
	if err := batch.ReservePerLine("a", 2); err != nil {
		t.Fatalf("reserving the line failed: %v", err)
	}
	if err := batch.RollbackLine("a"); err != nil {
		t.Fatalf("rolling back the line failed: %v", err)
	}
	if state := batch.LineState("a"); state != "failed" {
		t.Fatalf("line state = %q, want failed", state)
	}
	if count := batch.ReservedCount("d1"); count != 0 {
		t.Fatalf("reserved count = %d, want 0", count)
	}
}

func TestRollbackDispatchedLineRejected(t *testing.T) {
	batch := impl.NewBatch("b1", 0, 600)
	if err := batch.AddLine("a", "d1"); err != nil {
		t.Fatalf("adding a line failed: %v", err)
	}
	if err := batch.ReservePerLine("a", 1); err != nil {
		t.Fatalf("reserving the line failed: %v", err)
	}
	if err := batch.DispatchLine("a"); err != nil {
		t.Fatalf("dispatching the line failed: %v", err)
	}
	err := batch.RollbackLine("a")
	if !errors.Is(err, impl.ErrLineState) {
		t.Fatalf("rollback error = %v, want ErrLineState", err)
	}
	if state := batch.LineState("a"); state != "dispatched" {
		t.Fatalf("line state = %q, want dispatched", state)
	}
	if count := batch.ReservedCount("d1"); count != 1 {
		t.Fatalf("reserved count = %d, want 1", count)
	}
}

func TestRetryOnlyFailedLines(t *testing.T) {
	batch := impl.NewBatch("b1", 0, 600)
	if err := batch.AddLine("a", "d1"); err != nil {
		t.Fatalf("adding a failed: %v", err)
	}
	if err := batch.AddLine("b", "d2"); err != nil {
		t.Fatalf("adding b failed: %v", err)
	}
	if err := batch.ReservePerLine("a", 1); err != nil {
		t.Fatalf("reserving a failed: %v", err)
	}
	if err := batch.DispatchLine("a"); err != nil {
		t.Fatalf("dispatching a failed: %v", err)
	}
	if err := batch.ReservePerLine("b", 0); !errors.Is(err, impl.ErrNoCapacity) {
		t.Fatalf("reserving b error = %v, want ErrNoCapacity", err)
	}
	retried := batch.RetryFailed(map[string]int{"d2": 1})
	if len(retried) != 1 || retried[0] != "b" {
		t.Fatalf("retried = %v, want [b]", retried)
	}
	if state := batch.LineState("b"); state != "dispatched" {
		t.Fatalf("line b state = %q, want dispatched", state)
	}
	if state := batch.LineState("a"); state != "dispatched" {
		t.Fatalf("line a state = %q, want dispatched", state)
	}
	if count := batch.RetryCount("a"); count != 0 {
		t.Fatalf("retry count of a = %d, want 0", count)
	}
	if count := batch.RetryCount("b"); count != 1 {
		t.Fatalf("retry count of b = %d, want 1", count)
	}
	if state := batch.BatchState(); state != "retrying" {
		t.Fatalf("batch state = %q, want retrying", state)
	}
}

func TestRetryWithNoFailedLinesReturnsEmpty(t *testing.T) {
	batch := impl.NewBatch("b1", 0, 600)
	if err := batch.AddLine("a", "d1"); err != nil {
		t.Fatalf("adding a line failed: %v", err)
	}
	if err := batch.ReservePerLine("a", 1); err != nil {
		t.Fatalf("reserving the line failed: %v", err)
	}
	if err := batch.DispatchLine("a"); err != nil {
		t.Fatalf("dispatching the line failed: %v", err)
	}
	retried := batch.RetryFailed(map[string]int{})
	if len(retried) != 0 {
		t.Fatalf("retried = %v, want none", retried)
	}
	if state := batch.BatchState(); state != "running" {
		t.Fatalf("batch state = %q, want running", state)
	}
}

func TestCloseBatchReturnsLists(t *testing.T) {
	batch := impl.NewBatch("b1", 0, 600)
	for _, key := range []string{"a", "b"} {
		if err := batch.AddLine(key, "d1"); err != nil {
			t.Fatalf("adding %s failed: %v", key, err)
		}
	}
	if err := batch.ReservePerLine("a", 1); err != nil {
		t.Fatalf("reserving a failed: %v", err)
	}
	if err := batch.DispatchLine("a"); err != nil {
		t.Fatalf("dispatching a failed: %v", err)
	}
	if err := batch.ReservePerLine("b", 0); !errors.Is(err, impl.ErrNoCapacity) {
		t.Fatalf("reserving b error = %v, want ErrNoCapacity", err)
	}
	success, failed := batch.CloseBatch()
	if len(success) != 1 || success[0] != "a" {
		t.Fatalf("success list = %v, want [a]", success)
	}
	if len(failed) != 1 || failed[0] != "b" {
		t.Fatalf("failed list = %v, want [b]", failed)
	}
	if stored := batch.SuccessList(); len(stored) != 1 || stored[0] != "a" {
		t.Fatalf("stored success list = %v, want [a]", stored)
	}
	if stored := batch.FailedList(); len(stored) != 1 || stored[0] != "b" {
		t.Fatalf("stored failed list = %v, want [b]", stored)
	}
}

func TestCloseBatchAllSuccessIsClosed(t *testing.T) {
	batch := impl.NewBatch("b1", 0, 600)
	for _, key := range []string{"a", "b"} {
		if err := batch.AddLine(key, "d1"); err != nil {
			t.Fatalf("adding %s failed: %v", key, err)
		}
		if err := batch.ReservePerLine(key, 1); err != nil {
			t.Fatalf("reserving %s failed: %v", key, err)
		}
		if err := batch.DispatchLine(key); err != nil {
			t.Fatalf("dispatching %s failed: %v", key, err)
		}
	}
	success, failed := batch.CloseBatch()
	if len(success) != 2 {
		t.Fatalf("success list = %v, want two lines", success)
	}
	if len(failed) != 0 {
		t.Fatalf("failed list = %v, want none", failed)
	}
	if state := batch.BatchState(); state != "closed" {
		t.Fatalf("batch state = %q, want closed", state)
	}
}

func TestDeadlineSweepReleasesAndEscalates(t *testing.T) {
	batch := impl.NewBatch("b1", 1000, 600)
	if err := batch.AddLine("a", "d1"); err != nil {
		t.Fatalf("adding a failed: %v", err)
	}
	if err := batch.AddLine("b", "d2"); err != nil {
		t.Fatalf("adding b failed: %v", err)
	}
	if err := batch.ReservePerLine("a", 1); err != nil {
		t.Fatalf("reserving a failed: %v", err)
	}
	manual := batch.DeadlineSweep(1700)
	if len(manual) != 2 || manual[0] != "a" || manual[1] != "b" {
		t.Fatalf("manual list = %v, want [a b]", manual)
	}
	if state := batch.LineState("a"); state != "manual" {
		t.Fatalf("line a state = %q, want manual", state)
	}
	if state := batch.LineState("b"); state != "manual" {
		t.Fatalf("line b state = %q, want manual", state)
	}
	if count := batch.ReservedCount("d1"); count != 0 {
		t.Fatalf("reserved count = %d, want 0", count)
	}
	if state := batch.BatchState(); state != "manual" {
		t.Fatalf("batch state = %q, want manual", state)
	}
}

func TestDeadlineSweepBeforeDeadlineNoop(t *testing.T) {
	batch := impl.NewBatch("b1", 1000, 600)
	if err := batch.AddLine("a", "d1"); err != nil {
		t.Fatalf("adding a failed: %v", err)
	}
	if err := batch.ReservePerLine("a", 1); err != nil {
		t.Fatalf("reserving a failed: %v", err)
	}
	manual := batch.DeadlineSweep(1500)
	if len(manual) != 0 {
		t.Fatalf("manual list = %v, want none before the deadline", manual)
	}
	if state := batch.LineState("a"); state != "reserved" {
		t.Fatalf("line state = %q, want reserved", state)
	}
	if state := batch.BatchState(); state != "running" {
		t.Fatalf("batch state = %q, want running", state)
	}
}

func TestReservedCountPerDriver(t *testing.T) {
	batch := impl.NewBatch("b1", 0, 600)
	if err := batch.AddLine("a", "d1"); err != nil {
		t.Fatalf("adding a failed: %v", err)
	}
	if err := batch.AddLine("b", "d2"); err != nil {
		t.Fatalf("adding b failed: %v", err)
	}
	if err := batch.AddLine("c", "d1"); err != nil {
		t.Fatalf("adding c failed: %v", err)
	}
	for _, line := range []struct {
		key string
		cap int
	}{{"a", 2}, {"b", 1}, {"c", 2}} {
		if err := batch.ReservePerLine(line.key, line.cap); err != nil {
			t.Fatalf("reserving %s failed: %v", line.key, err)
		}
	}
	if count := batch.ReservedCount("d1"); count != 2 {
		t.Fatalf("reserved count for d1 = %d, want 2", count)
	}
	if count := batch.ReservedCount("d2"); count != 1 {
		t.Fatalf("reserved count for d2 = %d, want 1", count)
	}
	if err := batch.RollbackLine("a"); err != nil {
		t.Fatalf("rolling back a failed: %v", err)
	}
	if count := batch.ReservedCount("d1"); count != 1 {
		t.Fatalf("reserved count for d1 after rollback = %d, want 1", count)
	}
}
