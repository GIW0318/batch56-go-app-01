package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-payment-07"
)

func newScheduler(t *testing.T, graceMillis int64, maxSupplements int) *impl.TimeoutCloseScheduler {
	t.Helper()
	scheduler, err := impl.NewTimeoutCloseScheduler(graceMillis, maxSupplements)
	if err != nil {
		t.Fatalf("NewTimeoutCloseScheduler(%d, %d) failed: %v", graceMillis, maxSupplements, err)
	}
	return scheduler
}

func mustOpen(t *testing.T, scheduler *impl.TimeoutCloseScheduler, orderID string, amount int64) impl.PaymentOrder {
	t.Helper()
	order, err := scheduler.OpenOrder(orderID, "BIZ-"+orderID, amount)
	if err != nil {
		t.Fatalf("OpenOrder(%q) failed: %v", orderID, err)
	}
	return order
}

func mustSchedule(t *testing.T, scheduler *impl.TimeoutCloseScheduler, orderID string, deadline int64) impl.CloseTask {
	t.Helper()
	task, err := scheduler.ScheduleDeadline(orderID, deadline)
	if err != nil {
		t.Fatalf("ScheduleDeadline(%q, %d) failed: %v", orderID, deadline, err)
	}
	return task
}

func mustQuery(t *testing.T, scheduler *impl.TimeoutCloseScheduler, orderID, verdict string) impl.PaymentOrder {
	t.Helper()
	order, err := scheduler.QueryChannel(orderID, verdict)
	if err != nil {
		t.Fatalf("QueryChannel(%q, %q) failed: %v", orderID, verdict, err)
	}
	return order
}

func mustOrder(t *testing.T, scheduler *impl.TimeoutCloseScheduler, orderID string) impl.PaymentOrder {
	t.Helper()
	order, err := scheduler.GetOrder(orderID)
	if err != nil {
		t.Fatalf("GetOrder(%q) failed: %v", orderID, err)
	}
	return order
}

func expiredOrder(t *testing.T, scheduler *impl.TimeoutCloseScheduler, orderID string, deadline int64) impl.PaymentOrder {
	t.Helper()
	mustOpen(t, scheduler, orderID, 5000)
	mustSchedule(t, scheduler, orderID, deadline)
	swept := scheduler.SweepExpired(deadline)
	if len(swept) != 1 || swept[0] != orderID {
		t.Fatalf("SweepExpired(%d) = %v, want [%s]", deadline, swept, orderID)
	}
	return mustOrder(t, scheduler, orderID)
}

func TestNewSchedulerRejectsInvalidConfiguration(t *testing.T) {
	if _, err := impl.NewTimeoutCloseScheduler(0, 3); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero grace error = %v, want ErrInvalidConfig", err)
	}
	if _, err := impl.NewTimeoutCloseScheduler(600, -1); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("negative supplement limit error = %v, want ErrInvalidConfig", err)
	}
}

func TestOpenOrderRejectsInvalidInput(t *testing.T) {
	scheduler := newScheduler(t, 500, 2)
	if _, err := scheduler.OpenOrder("", "BIZ-1", 100); !errors.Is(err, impl.ErrInvalidOrder) {
		t.Fatalf("empty order id error = %v, want ErrInvalidOrder", err)
	}
	if _, err := scheduler.OpenOrder("o-1", "", 100); !errors.Is(err, impl.ErrInvalidOrder) {
		t.Fatalf("empty business order error = %v, want ErrInvalidOrder", err)
	}
	if _, err := scheduler.OpenOrder("o-1", "BIZ-1", 0); !errors.Is(err, impl.ErrInvalidOrder) {
		t.Fatalf("zero amount error = %v, want ErrInvalidOrder", err)
	}
	mustOpen(t, scheduler, "o-1", 100)
	if _, err := scheduler.OpenOrder("o-1", "BIZ-1", 100); !errors.Is(err, impl.ErrOrderExists) {
		t.Fatalf("duplicate order error = %v, want ErrOrderExists", err)
	}
}

func TestScheduleDeadlineComputesGraceWindow(t *testing.T) {
	scheduler := newScheduler(t, 500, 2)
	mustOpen(t, scheduler, "o-1", 5000)
	task := mustSchedule(t, scheduler, "o-1", 1000)
	if task.OrderID != "o-1" || task.Deadline != 1000 || task.GraceUntil != 1500 {
		t.Fatalf("close task = %+v, want deadline 1000 and grace 1500", task)
	}
	if task.Version != mustOrder(t, scheduler, "o-1").Version {
		t.Fatalf("task version = %d, want the current order version", task.Version)
	}
	order := mustOrder(t, scheduler, "o-1")
	if order.Status != impl.OrderPending || order.GraceUntil != 1500 {
		t.Fatalf("order = %+v, want pending with grace until 1500", order)
	}
	if _, err := scheduler.ScheduleDeadline("o-1", 0); !errors.Is(err, impl.ErrInvalidDeadline) {
		t.Fatalf("zero deadline error = %v, want ErrInvalidDeadline", err)
	}
}

func TestSweepExpiredOnlyReturnsDueOrders(t *testing.T) {
	scheduler := newScheduler(t, 500, 2)
	mustOpen(t, scheduler, "o-1", 5000)
	mustOpen(t, scheduler, "o-2", 7000)
	mustSchedule(t, scheduler, "o-1", 1000)
	mustSchedule(t, scheduler, "o-2", 2000)
	swept := scheduler.SweepExpired(1500)
	if len(swept) != 1 || swept[0] != "o-1" {
		t.Fatalf("SweepExpired(1500) = %v, want [o-1]", swept)
	}
	if got := mustOrder(t, scheduler, "o-1").Status; got != impl.OrderQuerying {
		t.Fatalf("due order status = %q, want %q", got, impl.OrderQuerying)
	}
	if got := mustOrder(t, scheduler, "o-2").Status; got != impl.OrderPending {
		t.Fatalf("future order status = %q, want %q", got, impl.OrderPending)
	}
}

func TestQueryAcceptedTurnsPaidAndBlocksClose(t *testing.T) {
	scheduler := newScheduler(t, 500, 2)
	order := expiredOrder(t, scheduler, "o-1", 1000)
	paid := mustQuery(t, scheduler, "o-1", impl.VerdictAccepted)
	if paid.Status != impl.OrderPaid {
		t.Fatalf("status after accepted query = %q, want %q", paid.Status, impl.OrderPaid)
	}
	if paid.Version <= order.Version {
		t.Fatalf("version after accepted query = %d, want above %d", paid.Version, order.Version)
	}
	if _, err := scheduler.CloseIfUnpaid("o-1", paid.Version); !errors.Is(err, impl.ErrOrderPaid) {
		t.Fatalf("close after payment error = %v, want ErrOrderPaid", err)
	}
}

func TestQueryNotAcceptedAllowsClose(t *testing.T) {
	scheduler := newScheduler(t, 500, 2)
	expiredOrder(t, scheduler, "o-1", 1000)
	afterQuery := mustQuery(t, scheduler, "o-1", impl.VerdictNotAccepted)
	if afterQuery.Conclusion != impl.VerdictNotAccepted {
		t.Fatalf("conclusion = %q, want %q", afterQuery.Conclusion, impl.VerdictNotAccepted)
	}
	closed, err := scheduler.CloseIfUnpaid("o-1", afterQuery.Version)
	if err != nil {
		t.Fatalf("CloseIfUnpaid failed: %v", err)
	}
	if closed.Status != impl.OrderClosed {
		t.Fatalf("status = %q, want %q", closed.Status, impl.OrderClosed)
	}
	explanation, err := scheduler.ExplainClose("o-1")
	if err != nil {
		t.Fatalf("ExplainClose failed: %v", err)
	}
	if explanation.Reason != impl.ReasonNotAccepted || !explanation.Terminal {
		t.Fatalf("explanation = %+v, want not-accepted with terminal flag", explanation)
	}
}

func TestQueryTimeoutEntersGraceOnce(t *testing.T) {
	scheduler := newScheduler(t, 500, 2)
	expiredOrder(t, scheduler, "o-1", 1000)
	timeout := mustQuery(t, scheduler, "o-1", impl.VerdictTimeout)
	if timeout.Status != impl.OrderGraceTimeout || timeout.GraceUsed {
		t.Fatalf("order after timeout = %+v, want grace-timeout without used grace", timeout)
	}
	grace, err := scheduler.EnterGrace("o-1")
	if err != nil {
		t.Fatalf("EnterGrace failed: %v", err)
	}
	if grace.Status != impl.OrderGrace || !grace.GraceUsed {
		t.Fatalf("order in grace = %+v, want grace with used flag", grace)
	}
	if _, err := scheduler.EnterGrace("o-1"); !errors.Is(err, impl.ErrGraceExhausted) {
		t.Fatalf("second EnterGrace error = %v, want ErrGraceExhausted", err)
	}
}

func TestCloseRequiresQueryConclusion(t *testing.T) {
	scheduler := newScheduler(t, 500, 2)
	order := expiredOrder(t, scheduler, "o-1", 1000)
	if _, err := scheduler.CloseIfUnpaid("o-1", order.Version); !errors.Is(err, impl.ErrQueryRequired) {
		t.Fatalf("close without conclusion error = %v, want ErrQueryRequired", err)
	}
	if got := mustOrder(t, scheduler, "o-1").Status; got != impl.OrderQuerying {
		t.Fatalf("status after rejected close = %q, want %q", got, impl.OrderQuerying)
	}
}

func TestCloseAfterGraceExpired(t *testing.T) {
	scheduler := newScheduler(t, 500, 2)
	expiredOrder(t, scheduler, "o-1", 1000)
	mustQuery(t, scheduler, "o-1", impl.VerdictTimeout)
	if _, err := scheduler.EnterGrace("o-1"); err != nil {
		t.Fatalf("EnterGrace failed: %v", err)
	}
	swept := scheduler.SweepExpired(1500)
	if len(swept) != 1 || swept[0] != "o-1" {
		t.Fatalf("SweepExpired(1500) = %v, want [o-1]", swept)
	}
	exhausted := mustOrder(t, scheduler, "o-1")
	if exhausted.Status != impl.OrderGraceExpired {
		t.Fatalf("status = %q, want %q", exhausted.Status, impl.OrderGraceExpired)
	}
	closed, err := scheduler.CloseIfUnpaid("o-1", exhausted.Version)
	if err != nil {
		t.Fatalf("CloseIfUnpaid after grace exhaustion failed: %v", err)
	}
	explanation, err := scheduler.ExplainClose("o-1")
	if err != nil {
		t.Fatalf("ExplainClose failed: %v", err)
	}
	if closed.Status != impl.OrderClosed || explanation.Reason != impl.ReasonGraceExhausted {
		t.Fatalf("closed = %+v, explanation = %+v, want closed with grace-exhausted", closed, explanation)
	}
}

func TestCloseVersionConflict(t *testing.T) {
	scheduler := newScheduler(t, 500, 2)
	expiredOrder(t, scheduler, "o-1", 1000)
	afterQuery := mustQuery(t, scheduler, "o-1", impl.VerdictNotAccepted)
	stale := afterQuery.Version - 1
	if _, err := scheduler.CloseIfUnpaid("o-1", stale); !errors.Is(err, impl.ErrVersionConflict) {
		t.Fatalf("stale close error = %v, want ErrVersionConflict", err)
	}
	if got := mustOrder(t, scheduler, "o-1").Status; got != impl.OrderQuerying {
		t.Fatalf("status after conflict = %q, want %q", got, impl.OrderQuerying)
	}
}

func TestCancelCloseReturnsToPending(t *testing.T) {
	scheduler := newScheduler(t, 500, 2)
	expiredOrder(t, scheduler, "o-1", 1000)
	mustQuery(t, scheduler, "o-1", impl.VerdictNotAccepted)
	cancelled, err := scheduler.CancelClose("o-1")
	if err != nil {
		t.Fatalf("CancelClose failed: %v", err)
	}
	if cancelled.Status != impl.OrderPending || cancelled.Conclusion != "" {
		t.Fatalf("cancelled order = %+v, want pending with no conclusion", cancelled)
	}
	if _, err := scheduler.CancelClose("o-1"); !errors.Is(err, impl.ErrNoClosePending) {
		t.Fatalf("second cancel error = %v, want ErrNoClosePending", err)
	}
}

func TestConfirmLateSuccessCreatesRefund(t *testing.T) {
	scheduler := newScheduler(t, 500, 2)
	expiredOrder(t, scheduler, "o-1", 1000)
	afterQuery := mustQuery(t, scheduler, "o-1", impl.VerdictNotAccepted)
	if _, err := scheduler.CloseIfUnpaid("o-1", afterQuery.Version); err != nil {
		t.Fatalf("CloseIfUnpaid failed: %v", err)
	}
	entry, err := scheduler.ConfirmLateSuccess("o-1", "notify-1")
	if err != nil {
		t.Fatalf("ConfirmLateSuccess failed: %v", err)
	}
	if entry.Status != "pending-refund" || entry.Amount != 5000 || entry.NotifyID != "notify-1" {
		t.Fatalf("refund entry = %+v, want pending-refund of 5000 for notify-1", entry)
	}
	if _, err := scheduler.ConfirmLateSuccess("o-1", "notify-1"); err != nil {
		t.Fatalf("replayed ConfirmLateSuccess failed: %v", err)
	}
	refunds := scheduler.Refunds("o-1")
	if len(refunds) != 1 {
		t.Fatalf("refunds = %+v, want a single entry for a repeated notification", refunds)
	}
	if got := mustOrder(t, scheduler, "o-1").Status; got != impl.OrderClosed {
		t.Fatalf("order status after late success = %q, want %q", got, impl.OrderClosed)
	}
}

func TestConfirmLateSuccessRequiresClosedOrder(t *testing.T) {
	scheduler := newScheduler(t, 500, 2)
	expiredOrder(t, scheduler, "o-1", 1000)
	if _, err := scheduler.ConfirmLateSuccess("o-1", "notify-1"); !errors.Is(err, impl.ErrOrderNotClosed) {
		t.Fatalf("late success on open order error = %v, want ErrOrderNotClosed", err)
	}
}

func TestSupplementReusesBusinessOrderAndIsIdempotent(t *testing.T) {
	scheduler := newScheduler(t, 500, 2)
	expiredOrder(t, scheduler, "o-1", 1000)
	first, err := scheduler.ReopenForSupplement("o-1", "req-1")
	if err != nil {
		t.Fatalf("first supplement failed: %v", err)
	}
	if first.AttemptNo != 2 || first.BusinessOrder != "BIZ-o-1" {
		t.Fatalf("first supplement = %+v, want attempt 2 on BIZ-o-1", first)
	}
	repeat, err := scheduler.ReopenForSupplement("o-1", "req-1")
	if err != nil {
		t.Fatalf("replayed supplement failed: %v", err)
	}
	if repeat.AttemptID != first.AttemptID {
		t.Fatalf("replayed supplement attempt = %q, want %q", repeat.AttemptID, first.AttemptID)
	}
	second, err := scheduler.ReopenForSupplement("o-1", "req-2")
	if err != nil {
		t.Fatalf("second supplement failed: %v", err)
	}
	if second.AttemptNo != 3 {
		t.Fatalf("second supplement attempt number = %d, want 3", second.AttemptNo)
	}
	if _, err := scheduler.ReopenForSupplement("o-1", "req-3"); !errors.Is(err, impl.ErrSupplementLimit) {
		t.Fatalf("supplement beyond limit error = %v, want ErrSupplementLimit", err)
	}
	afterQuery := mustQuery(t, scheduler, "o-1", impl.VerdictNotAccepted)
	if _, err := scheduler.CloseIfUnpaid("o-1", afterQuery.Version); err != nil {
		t.Fatalf("CloseIfUnpaid failed: %v", err)
	}
	if _, err := scheduler.ReopenForSupplement("o-1", "req-4"); !errors.Is(err, impl.ErrOrderClosed) {
		t.Fatalf("supplement after close error = %v, want ErrOrderClosed", err)
	}
}

func TestRaceCloseAndSuccessHasSingleTerminal(t *testing.T) {
	scheduler := newScheduler(t, 500, 2)
	expiredOrder(t, scheduler, "o-1", 1000)
	afterQuery := mustQuery(t, scheduler, "o-1", impl.VerdictNotAccepted)
	version := afterQuery.Version
	var wg sync.WaitGroup
	results := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, err := scheduler.CloseIfUnpaid("o-1", version)
		results <- err
	}()
	go func() {
		defer wg.Done()
		_, err := scheduler.ConfirmSuccess("o-1", version)
		results <- err
	}()
	wg.Wait()
	close(results)
	winners := 0
	for err := range results {
		if err == nil {
			winners++
			continue
		}
		if !errors.Is(err, impl.ErrOrderClosed) && !errors.Is(err, impl.ErrOrderPaid) && !errors.Is(err, impl.ErrVersionConflict) {
			t.Fatalf("loser error = %v, want a terminal or conflict error", err)
		}
	}
	if winners != 1 {
		t.Fatalf("successful terminal writes = %d, want exactly 1", winners)
	}
	final := mustOrder(t, scheduler, "o-1")
	if final.Status != impl.OrderClosed && final.Status != impl.OrderPaid {
		t.Fatalf("final status = %q, want a terminal state", final.Status)
	}
}
