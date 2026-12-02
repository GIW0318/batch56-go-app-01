package extracheck_test

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-dispatch-05"
)

func wantErrIs(t *testing.T, err error, target error, label string) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("%s: error = %v, want %v", label, err, target)
	}
}

func wantNoErr(t *testing.T, err error, label string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: unexpected error: %v", label, err)
	}
}

func wantStrings(t *testing.T, got, want []string, label string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s: got %v, want %v", label, got, want)
	}
}

func TestSpecDeadlineBoundaryAndImmutable(t *testing.T) {
	batch := impl.NewBatch("b", 1000, 600) // deadline = 1600
	wantNoErr(t, batch.AddLine("a", "d1"), "add")
	wantNoErr(t, batch.ReservePerLine("a", 1), "reserve")

	if manual := batch.DeadlineSweep(1599); len(manual) != 0 {
		t.Fatalf("sweep at deadline-1 = %v, want empty", manual)
	}
	if state := batch.LineState("a"); state != "reserved" {
		t.Fatalf("line state before deadline = %q, want reserved", state)
	}
	if state := batch.BatchState(); state != "running" {
		t.Fatalf("batch state before deadline = %q, want running", state)
	}

	// 重试与收口都不得延长截止时刻：1600 整即到达截止。
	_ = batch.RetryFailed(map[string]int{})
	_, _ = batch.CloseBatch()
	if manual := batch.DeadlineSweep(1600); !reflect.DeepEqual(manual, []string{"a"}) {
		t.Fatalf("sweep at exact deadline = %v, want [a]", manual)
	}
	if state := batch.BatchState(); state != "manual" {
		t.Fatalf("batch state at deadline = %q, want manual", state)
	}
}

func TestSpecAddLineValidation(t *testing.T) {
	batch := impl.NewBatch("b", 0, 600)
	wantErrIs(t, batch.AddLine("", "d1"), impl.ErrInvalidLine, "empty key")
	wantErrIs(t, batch.AddLine("k", ""), impl.ErrInvalidLine, "empty driver")
	wantNoErr(t, batch.AddLine("k", "d1"), "first add")
	wantErrIs(t, batch.AddLine("k", "d2"), impl.ErrInvalidLine, "duplicate key")
	if state := batch.LineState("k"); state != "pending" {
		t.Fatalf("new line state = %q, want pending", state)
	}
}

func TestSpecUnknownLines(t *testing.T) {
	batch := impl.NewBatch("b", 0, 600)
	wantErrIs(t, batch.ReservePerLine("missing", 1), impl.ErrUnknownLine, "reserve unknown")
	wantErrIs(t, batch.DispatchLine("missing"), impl.ErrUnknownLine, "dispatch unknown")
	wantErrIs(t, batch.RollbackLine("missing"), impl.ErrUnknownLine, "rollback unknown")
	wantErrIs(t, batch.AssignManual("missing", "d1"), impl.ErrUnknownLine, "assign unknown")
	if state := batch.LineState("missing"); state != "" {
		t.Fatalf("unknown line state = %q, want empty", state)
	}
	if count := batch.RetryCount("missing"); count != 0 {
		t.Fatalf("unknown retry count = %d, want 0", count)
	}
}

func TestSpecReserveCapacityRules(t *testing.T) {
	batch := impl.NewBatch("b", 0, 600)
	wantNoErr(t, batch.AddLine("ok", "d1"), "add ok")
	wantNoErr(t, batch.AddLine("zero", "d2"), "add zero")
	wantNoErr(t, batch.AddLine("neg", "d3"), "add neg")

	wantNoErr(t, batch.ReservePerLine("ok", 1), "reserve positive")
	if count := batch.ReservedCount("d1"); count != 1 {
		t.Fatalf("d1 count = %d, want 1", count)
	}

	wantErrIs(t, batch.ReservePerLine("zero", 0), impl.ErrNoCapacity, "zero capacity")
	if state := batch.LineState("zero"); state != "failed" {
		t.Fatalf("zero line state = %q, want failed", state)
	}
	if count := batch.ReservedCount("d2"); count != 0 {
		t.Fatalf("d2 count = %d, want 0", count)
	}

	wantErrIs(t, batch.ReservePerLine("neg", -3), impl.ErrNoCapacity, "negative capacity")
	if state := batch.LineState("neg"); state != "failed" {
		t.Fatalf("neg line state = %q, want failed", state)
	}
	if count := batch.ReservedCount("d3"); count != 0 {
		t.Fatalf("d3 count = %d, want 0", count)
	}

	// 容量失败不影响其他行。
	if state := batch.LineState("ok"); state != "reserved" {
		t.Fatalf("ok line state = %q, want reserved", state)
	}
}

func TestSpecDuplicateReserveIdempotent(t *testing.T) {
	batch := impl.NewBatch("b", 0, 600)
	wantNoErr(t, batch.AddLine("a", "d1"), "add")
	wantNoErr(t, batch.ReservePerLine("a", 2), "first reserve")
	wantNoErr(t, batch.ReservePerLine("a", 0), "duplicate reserve with zero snapshot")
	wantNoErr(t, batch.ReservePerLine("a", 9), "duplicate reserve again")
	if count := batch.ReservedCount("d1"); count != 1 {
		t.Fatalf("d1 count after duplicate reserves = %d, want 1", count)
	}
	if state := batch.LineState("a"); state != "reserved" {
		t.Fatalf("line state = %q, want reserved", state)
	}
}

func TestSpecDispatchStateGuards(t *testing.T) {
	batch := impl.NewBatch("b", 0, 600)
	wantNoErr(t, batch.AddLine("a", "d1"), "add")
	wantErrIs(t, batch.DispatchLine("a"), impl.ErrLineState, "dispatch pending")
	wantNoErr(t, batch.ReservePerLine("a", 1), "reserve")
	wantNoErr(t, batch.DispatchLine("a"), "dispatch reserved")
	wantErrIs(t, batch.DispatchLine("a"), impl.ErrLineState, "dispatch again")
	if count := batch.ReservedCount("d1"); count != 1 {
		t.Fatalf("d1 count after dispatch = %d, want 1", count)
	}
}

func TestSpecRollbackStateGuards(t *testing.T) {
	batch := impl.NewBatch("b", 0, 600)
	wantNoErr(t, batch.AddLine("a", "d1"), "add")
	wantErrIs(t, batch.RollbackLine("a"), impl.ErrLineState, "rollback pending")
	wantNoErr(t, batch.ReservePerLine("a", 1), "reserve")
	wantNoErr(t, batch.RollbackLine("a"), "rollback reserved")
	if state := batch.LineState("a"); state != "failed" {
		t.Fatalf("after rollback state = %q, want failed", state)
	}
	if count := batch.ReservedCount("d1"); count != 0 {
		t.Fatalf("d1 count after rollback = %d, want 0", count)
	}
	wantErrIs(t, batch.RollbackLine("a"), impl.ErrLineState, "rollback failed again")
}

func TestSpecRetryCapacityAndOrder(t *testing.T) {
	batch := impl.NewBatch("b", 0, 600)
	keys := []string{"ok", "b1", "b2", "b3"}
	drivers := map[string]string{"ok": "d0", "b1": "d1", "b2": "d2", "b3": "d3"}
	for _, key := range keys {
		wantNoErr(t, batch.AddLine(key, drivers[key]), "add "+key)
	}
	wantNoErr(t, batch.ReservePerLine("ok", 1), "reserve ok")
	wantNoErr(t, batch.DispatchLine("ok"), "dispatch ok")
	wantErrIs(t, batch.ReservePerLine("b1", 0), impl.ErrNoCapacity, "fail b1")
	wantErrIs(t, batch.ReservePerLine("b2", 0), impl.ErrNoCapacity, "fail b2")
	wantErrIs(t, batch.ReservePerLine("b3", 0), impl.ErrNoCapacity, "fail b3")

	// d1 有容量、d2 容量为 0、d3 缺省；只有 b1 应重派成功，且不阻塞后续判断。
	retried := batch.RetryFailed(map[string]int{"d1": 1, "d2": 0})
	wantStrings(t, retried, []string{"b1"}, "first retry round")

	if batch.BatchState() != "retrying" {
		t.Fatalf("batch state = %q, want retrying", batch.BatchState())
	}
	if batch.LineState("b1") != "dispatched" || batch.RetryCount("b1") != 1 {
		t.Fatalf("b1 state=%s retries=%d", batch.LineState("b1"), batch.RetryCount("b1"))
	}
	if batch.LineState("b2") != "failed" || batch.RetryCount("b2") != 0 {
		t.Fatalf("b2 must stay failed with zero retries")
	}
	if batch.LineState("b3") != "failed" || batch.RetryCount("b3") != 0 {
		t.Fatalf("b3 must stay failed with zero retries")
	}
	if batch.RetryCount("ok") != 0 {
		t.Fatalf("success line retry count = %d, want 0", batch.RetryCount("ok"))
	}
	if count := batch.ReservedCount("d1"); count != 1 {
		t.Fatalf("d1 count after retry success = %d, want 1", count)
	}
	if count := batch.ReservedCount("d2"); count != 0 {
		t.Fatalf("d2 count = %d, want 0", count)
	}

	// 第二轮容量齐备：b2、b3 按加入顺序重派；b1 已是成功行不再进入。
	retried = batch.RetryFailed(map[string]int{"d2": 2, "d3": 1})
	wantStrings(t, retried, []string{"b2", "b3"}, "second retry round")
	if batch.RetryCount("b2") != 1 || batch.RetryCount("b3") != 1 {
		t.Fatalf("retry counts b2=%d b3=%d", batch.RetryCount("b2"), batch.RetryCount("b3"))
	}

	// 第三轮没有失败行：幂等空返回，计数不再增加，成功行不被第二次派出。
	retried = batch.RetryFailed(map[string]int{"d1": 9, "d2": 9, "d3": 9})
	if len(retried) != 0 {
		t.Fatalf("third retry = %v, want empty", retried)
	}
	for _, key := range []string{"b1", "b2", "b3"} {
		if batch.RetryCount(key) != 1 {
			t.Fatalf("%s retry count = %d, want 1", key, batch.RetryCount(key))
		}
		if batch.LineState(key) != "dispatched" {
			t.Fatalf("%s state = %q, want dispatched", key, batch.LineState(key))
		}
	}
	wantErrIs(t, batch.DispatchLine("b1"), impl.ErrLineState, "re-dispatch retried line")
}

func TestSpecCloseListsOrderRepeatAndCopies(t *testing.T) {
	batch := impl.NewBatch("b", 0, 600)
	for _, key := range []string{"a", "b", "c", "d"} {
		wantNoErr(t, batch.AddLine(key, "d"+key), "add "+key)
	}
	wantNoErr(t, batch.ReservePerLine("a", 1), "reserve a")
	wantNoErr(t, batch.DispatchLine("a"), "dispatch a")
	wantErrIs(t, batch.ReservePerLine("b", 0), impl.ErrNoCapacity, "fail b")
	wantNoErr(t, batch.ReservePerLine("c", 1), "reserve c")
	wantNoErr(t, batch.RollbackLine("c"), "rollback c")
	wantNoErr(t, batch.ReservePerLine("d", 1), "reserve d left reserved")

	success, failed := batch.CloseBatch()
	wantStrings(t, success, []string{"a"}, "success")
	wantStrings(t, failed, []string{"b", "c"}, "failed order")
	if batch.BatchState() != "partial" {
		t.Fatalf("batch state = %q, want partial", batch.BatchState())
	}

	success2, failed2 := batch.CloseBatch()
	wantStrings(t, success2, success, "repeat success")
	wantStrings(t, failed2, failed, "repeat failed")
	wantStrings(t, batch.SuccessList(), []string{"a"}, "stored success")
	wantStrings(t, batch.FailedList(), []string{"b", "c"}, "stored failed")

	// 改写返回副本不得影响内部清单。
	success[0] = "MUTATED"
	failed[0] = "MUTATED"
	wantStrings(t, batch.SuccessList(), []string{"a"}, "success copy isolation")
	wantStrings(t, batch.FailedList(), []string{"b", "c"}, "failed copy isolation")
}

func TestSpecCloseAllSuccessClosed(t *testing.T) {
	batch := impl.NewBatch("b", 0, 600)
	for _, key := range []string{"a", "b"} {
		wantNoErr(t, batch.AddLine(key, "d1"), "add")
		wantNoErr(t, batch.ReservePerLine(key, 1), "reserve")
		wantNoErr(t, batch.DispatchLine(key), "dispatch")
	}
	success, failed := batch.CloseBatch()
	wantStrings(t, success, []string{"a", "b"}, "success")
	if len(failed) != 0 {
		t.Fatalf("failed = %v, want empty", failed)
	}
	if batch.BatchState() != "closed" {
		t.Fatalf("batch state = %q, want closed", batch.BatchState())
	}
}

func TestSpecSweepReleasesAndIdempotent(t *testing.T) {
	batch := impl.NewBatch("b", 1000, 600)          // deadline 1600
	wantNoErr(t, batch.AddLine("a", "d1"), "add a") // reserved 后释放
	wantNoErr(t, batch.AddLine("b", "d2"), "add b") // 始终 pending
	wantNoErr(t, batch.AddLine("c", "d3"), "add c") // 容量失败 failed
	wantNoErr(t, batch.ReservePerLine("a", 1), "reserve a")
	wantErrIs(t, batch.ReservePerLine("c", 0), impl.ErrNoCapacity, "fail c")
	if count := batch.ReservedCount("d1"); count != 1 {
		t.Fatalf("d1 before sweep = %d, want 1", count)
	}

	manual := batch.DeadlineSweep(1601)
	wantStrings(t, manual, []string{"a", "b", "c"}, "first sweep")
	for _, key := range []string{"a", "b", "c"} {
		if batch.LineState(key) != "manual" {
			t.Fatalf("%s state = %q, want manual", key, batch.LineState(key))
		}
	}
	if count := batch.ReservedCount("d1"); count != 0 {
		t.Fatalf("d1 after sweep = %d, want 0", count)
	}
	if count := batch.ReservedCount("d2"); count != 0 {
		t.Fatalf("d2 after sweep = %d, want 0", count)
	}
	if batch.BatchState() != "manual" {
		t.Fatalf("batch state = %q, want manual", batch.BatchState())
	}
	wantStrings(t, batch.ManualList(), []string{"a", "b", "c"}, "manual list")

	again := batch.DeadlineSweep(2000)
	if len(again) != 0 {
		t.Fatalf("second sweep = %v, want empty", again)
	}
	wantStrings(t, batch.ManualList(), []string{"a", "b", "c"}, "manual list unchanged")
	if batch.BatchState() != "manual" {
		t.Fatalf("batch state after repeat sweep = %q, want manual", batch.BatchState())
	}
}

func TestSpecAssignManualRules(t *testing.T) {
	batch := impl.NewBatch("b", 0, 100)
	wantNoErr(t, batch.AddLine("m", "d1"), "add m")
	wantNoErr(t, batch.AddLine("ok", "d2"), "add ok")
	wantNoErr(t, batch.ReservePerLine("ok", 1), "reserve ok")
	wantNoErr(t, batch.DispatchLine("ok"), "dispatch ok")
	wantStrings(t, batch.DeadlineSweep(100), []string{"m"}, "sweep")

	wantNoErr(t, batch.AssignManual("m", "d9"), "assign manual to new driver")
	if batch.BatchState() != "manual" {
		t.Fatalf("batch state after AssignManual = %q, want manual", batch.BatchState())
	}
	if batch.LineState("m") != "manual" {
		t.Fatalf("manual line state after assign = %q, want manual", batch.LineState("m"))
	}

	wantErrIs(t, batch.AssignManual("m", ""), impl.ErrInvalidLine, "empty driver")
	wantErrIs(t, batch.AssignManual("ghost", "d1"), impl.ErrUnknownLine, "unknown line")
	wantErrIs(t, batch.AssignManual("ok", "d3"), impl.ErrLineState, "assign dispatched line")
	// 失败/预占行在转人工前不可指派。
	wantNoErr(t, batch.AddLine("f", "d4"), "add f")
	wantErrIs(t, batch.ReservePerLine("f", 0), impl.ErrNoCapacity, "fail f")
	wantErrIs(t, batch.AssignManual("f", "d4"), impl.ErrLineState, "assign failed line")
}

func TestSpecThirteenLineReconciliation(t *testing.T) {
	batch := impl.NewBatch("B05-13", 0, 3600)
	const n = 13
	for i := 1; i <= n; i++ {
		key := fmt.Sprintf("K%02d", i)
		driver := fmt.Sprintf("D%02d", i)
		wantNoErr(t, batch.AddLine(key, driver), "add "+key)
	}

	// 前十单：预占成功并派出，每个司机占用 1。
	for i := 1; i <= 10; i++ {
		key := fmt.Sprintf("K%02d", i)
		driver := fmt.Sprintf("D%02d", i)
		wantNoErr(t, batch.ReservePerLine(key, 1), "reserve "+key)
		if got := batch.ReservedCount(driver); got != 1 {
			t.Fatalf("%s occupancy after reserve = %d, want 1", driver, got)
		}
		wantNoErr(t, batch.DispatchLine(key), "dispatch "+key)
	}

	// K11 容量不足失败，不占容量。
	wantErrIs(t, batch.ReservePerLine("K11", 0), impl.ErrNoCapacity, "K11 cap fail")
	if batch.ReservedCount("D11") != 0 {
		t.Fatalf("D11 occupancy = %d, want 0", batch.ReservedCount("D11"))
	}
	// K12 预占后单点回滚，占用释放。
	wantNoErr(t, batch.ReservePerLine("K12", 1), "reserve K12")
	if batch.ReservedCount("D12") != 1 {
		t.Fatalf("D12 occupancy before rollback = %d, want 1", batch.ReservedCount("D12"))
	}
	wantNoErr(t, batch.RollbackLine("K12"), "rollback K12")
	if batch.ReservedCount("D12") != 0 {
		t.Fatalf("D12 occupancy after rollback = %d, want 0", batch.ReservedCount("D12"))
	}
	// K13 预占后未派出，占用一直挂到截止扫描。
	wantNoErr(t, batch.ReservePerLine("K13", 1), "reserve K13")
	if batch.ReservedCount("D13") != 1 {
		t.Fatalf("D13 occupancy = %d, want 1", batch.ReservedCount("D13"))
	}

	// 首轮重试：K11 容量恢复成功；K12 容量快照为 0 保持失败且不阻塞。
	retried := batch.RetryFailed(map[string]int{"D11": 1, "D12": 0})
	wantStrings(t, retried, []string{"K11"}, "retry round 1")
	if batch.RetryCount("K11") != 1 || batch.LineState("K11") != "dispatched" {
		t.Fatalf("K11 retry result wrong: state=%s count=%d", batch.LineState("K11"), batch.RetryCount("K11"))
	}
	if batch.RetryCount("K12") != 0 || batch.LineState("K12") != "failed" {
		t.Fatalf("K12 should remain failed: state=%s count=%d", batch.LineState("K12"), batch.RetryCount("K12"))
	}
	if batch.ReservedCount("D11") != 1 {
		t.Fatalf("D11 occupancy after retry = %d, want 1", batch.ReservedCount("D11"))
	}
	if batch.BatchState() != "retrying" {
		t.Fatalf("batch state = %q, want retrying", batch.BatchState())
	}

	// 收口：成功 11（K01..K11），失败 1（K12）；K13 仍 reserved 不在两份清单。
	success, failed := batch.CloseBatch()
	wantStrings(t, success, []string{
		"K01", "K02", "K03", "K04", "K05", "K06", "K07", "K08", "K09", "K10", "K11",
	}, "close success")
	wantStrings(t, failed, []string{"K12"}, "close failed")
	if batch.BatchState() != "partial" {
		t.Fatalf("batch state = %q, want partial", batch.BatchState())
	}

	// 截止扫描（恰在 deadline=3600）：K12 失败行与 K13 挂起预占行转人工，
	// K13 的占用释放；已派单的 K01..K11 不动。
	manual := batch.DeadlineSweep(3600)
	wantStrings(t, manual, []string{"K12", "K13"}, "deadline manual")
	wantStrings(t, batch.ManualList(), []string{"K12", "K13"}, "manual list")
	if batch.BatchState() != "manual" {
		t.Fatalf("batch state = %q, want manual", batch.BatchState())
	}
	if batch.ReservedCount("D13") != 0 {
		t.Fatalf("D13 occupancy after sweep = %d, want 0", batch.ReservedCount("D13"))
	}
	if batch.ReservedCount("D12") != 0 {
		t.Fatalf("D12 occupancy = %d, want 0", batch.ReservedCount("D12"))
	}
	for i := 1; i <= 11; i++ {
		driver := fmt.Sprintf("D%02d", i)
		if batch.ReservedCount(driver) != 1 {
			t.Fatalf("%s occupancy = %d, want 1 for dispatched line", driver, batch.ReservedCount(driver))
		}
	}
	if again := batch.DeadlineSweep(3601); len(again) != 0 {
		t.Fatalf("repeat sweep = %v, want empty", again)
	}

	// 收口/扫描后逐行人工指派，批次状态不重新打开。
	wantNoErr(t, batch.AssignManual("K12", "D12"), "assign K12")
	wantNoErr(t, batch.AssignManual("K13", "D19"), "assign K13 to D19")
	if batch.BatchState() != "manual" {
		t.Fatalf("batch state after manual assign = %q, want manual", batch.BatchState())
	}

	// 台账不变量：每个司机占用数 == 该司机处于 reserved/dispatched 的行数。
	expected := map[string]int{}
	driverOf := map[string]string{}
	for i := 1; i <= n; i++ {
		key := fmt.Sprintf("K%02d", i)
		driverOf[key] = fmt.Sprintf("D%02d", i)
	}
	for _, key := range []string{
		"K01", "K02", "K03", "K04", "K05", "K06", "K07", "K08", "K09", "K10", "K11",
	} {
		if st := batch.LineState(key); st != "dispatched" {
			t.Fatalf("%s state = %q, want dispatched", key, st)
		}
		expected[driverOf[key]]++
	}
	for driver, want := range expected {
		if got := batch.ReservedCount(driver); got != want {
			t.Fatalf("occupancy invariant %s: got %d, want %d", driver, got, want)
		}
	}
	if batch.ReservedCount("D12") != 0 || batch.ReservedCount("D13") != 0 {
		t.Fatalf("manual lines must hold no batch reservation after sweep")
	}
}

func TestSpecConcurrentReserveSameKey(t *testing.T) {
	batch := impl.NewBatch("c", 0, 1000)
	wantNoErr(t, batch.AddLine("same", "D"), "add")
	const goroutines = 64
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_ = batch.ReservePerLine("same", 1)
		}()
	}
	close(start)
	wg.Wait()
	if count := batch.ReservedCount("D"); count != 1 {
		t.Fatalf("same-key concurrent reserve count = %d, want 1", count)
	}
	if state := batch.LineState("same"); state != "reserved" {
		t.Fatalf("state = %q, want reserved", state)
	}
}

func TestSpecConcurrentReserveDistinctLines(t *testing.T) {
	batch := impl.NewBatch("c", 0, 1000)
	const n = 200
	for i := 0; i < n; i++ {
		wantNoErr(t, batch.AddLine(fmt.Sprintf("L%03d", i), "D"), "add")
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_ = batch.ReservePerLine(fmt.Sprintf("L%03d", i), 1)
		}(i)
	}
	close(start)
	wg.Wait()
	if count := batch.ReservedCount("D"); count != n {
		t.Fatalf("distinct-line concurrent reserve count = %d, want %d", count, n)
	}
}

func TestSpecConcurrentReserveAndSweep(t *testing.T) {
	batch := impl.NewBatch("c", 0, 1000) // deadline 1000
	const n = 100
	for i := 0; i < n; i++ {
		wantNoErr(t, batch.AddLine(fmt.Sprintf("L%03d", i), "D"), "add")
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_ = batch.ReservePerLine(fmt.Sprintf("L%03d", i), 1)
		}(i)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		for i := 0; i < 25; i++ {
			_ = batch.DeadlineSweep(1000)
		}
	}()
	close(start)
	wg.Wait()

	// 收尾再扫一次，确保所有行落在 manual、占用台账归零。
	_ = batch.DeadlineSweep(1000)
	if count := batch.ReservedCount("D"); count != 0 {
		t.Fatalf("occupancy after concurrent reserve+sweep = %d, want 0", count)
	}
	manual := batch.ManualList()
	if len(manual) != n {
		t.Fatalf("manual list length = %d, want %d", len(manual), n)
	}
	for i := 0; i < n; i++ {
		key := fmt.Sprintf("L%03d", i)
		if state := batch.LineState(key); state != "manual" {
			t.Fatalf("%s state = %q, want manual", key, state)
		}
	}
}
