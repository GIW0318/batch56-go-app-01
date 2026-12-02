package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-billing-10"
)

func newVerifyLedger(t *testing.T, waitWindow int64) *impl.MeterLedger {
	t.Helper()
	l, err := impl.NewMeterLedger(waitWindow)
	if err != nil {
		t.Fatalf("new verify ledger: %v", err)
	}
	return l
}

func verifyRecord(t *testing.T, l *impl.MeterLedger, ev impl.MeterEvent) impl.RecordResult {
	t.Helper()
	res, err := l.RecordEvent(ev)
	if err != nil {
		t.Fatalf("record %s/%d gen%d: %v", ev.MeterID, ev.Seq, ev.Generation, err)
	}
	return res
}

func verifyNoGap(t *testing.T, l *impl.MeterLedger, meterID string) {
	t.Helper()
	_, open, err := l.DetectGap(meterID)
	if err != nil {
		t.Fatalf("detect gap %s: %v", meterID, err)
	}
	if open {
		t.Fatalf("gap for %s is still open", meterID)
	}
}

func mustGap(t *testing.T, l *impl.MeterLedger, meterID string) impl.Gap {
	t.Helper()
	gap, open, err := l.DetectGap(meterID)
	if err != nil {
		t.Fatalf("detect gap %s: %v", meterID, err)
	}
	if !open {
		t.Fatalf("gap for %s is not open", meterID)
	}
	return gap
}

func verifyTotal(t *testing.T, l *impl.MeterLedger, meterID string, want int64) {
	t.Helper()
	got, err := l.TotalQuantity(meterID)
	if err != nil {
		t.Fatalf("total %s: %v", meterID, err)
	}
	if got != want {
		t.Fatalf("total %s = %d, want %d", meterID, got, want)
	}
}

// 水位为零时，估算单价取缺口后最近一条事件的单条用量。
func TestExtraZeroWatermarkEstimateAndReconcile(t *testing.T) {
	l := newVerifyLedger(t, 10)
	const meter = "mz"
	verifyRecord(t, l, impl.MeterEvent{MeterID: meter, Seq: 3, Quantity: 30, Generation: 1, At: 10})

	gap, open, err := l.DetectGap(meter)
	if err != nil || !open || gap != (impl.Gap{From: 1, To: 2}) {
		t.Fatalf("gap = %+v open=%v err=%v, want {1,2}", gap, open, err)
	}

	if _, err := l.EstimateGap(meter, 19); !errors.Is(err, impl.ErrGapWindowNotElapsed) {
		t.Fatalf("estimate at 9s into window: got %v", err)
	}
	est, err := l.EstimateGap(meter, 20)
	if err != nil {
		t.Fatalf("estimate at window edge: %v", err)
	}
	if est.From != 1 || est.To != 2 || est.Quantity != 60 {
		t.Fatalf("estimate = %+v, want {mz 1 2 60}", est)
	}

	line, err := l.SettleEstimated(meter, 20)
	if err != nil {
		t.Fatalf("settle: %v", err)
	}
	if line.Kind != impl.LineEstimated || line.Seq != 1 || line.To != 2 || line.Quantity != 60 {
		t.Fatalf("settle line = %+v", line)
	}
	if wm, _ := l.WatermarkOf(meter); wm != 3 {
		t.Fatalf("watermark = %d, want 3", wm)
	}
	lines, _ := l.Lines(meter)
	if len(lines) != 2 || lines[0].Kind != impl.LineEstimated || lines[1].Kind != impl.LineNormal ||
		lines[1].Seq != 3 || lines[1].Quantity != 30 {
		t.Fatalf("lines after settle = %+v", lines)
	}
	verifyTotal(t, l, meter, 90)

	diff1, appended, err := l.ReconcileLate(impl.MeterEvent{MeterID: meter, Seq: 1, Quantity: 50, Generation: 1, At: 30})
	if err != nil || !appended {
		t.Fatalf("reconcile seq1: diff=%+v appended=%v err=%v", diff1, appended, err)
	}
	if diff1.Estimated != 30 || diff1.Actual != 50 || diff1.Difference != 20 {
		t.Fatalf("diff1 = %+v, want estimated 30 actual 50 difference 20", diff1)
	}
	diff2, appended, err := l.ReconcileLate(impl.MeterEvent{MeterID: meter, Seq: 2, Quantity: 30, Generation: 1, At: 31})
	if err != nil || !appended || diff2.Difference != 0 {
		t.Fatalf("reconcile seq2: diff=%+v appended=%v err=%v", diff2, appended, err)
	}
	verifyTotal(t, l, meter, 110)

	// 重放同一补齐：幂等，不追加第二条差异行。
	replay, appended, err := l.ReconcileLate(impl.MeterEvent{MeterID: meter, Seq: 1, Quantity: 999, Generation: 1, At: 32})
	if err != nil || appended || replay.Difference != 20 || replay.Actual != 50 {
		t.Fatalf("replay reconcile = %+v appended=%v err=%v", replay, appended, err)
	}
	if res := verifyRecord(t, l, impl.MeterEvent{MeterID: meter, Seq: 2, Quantity: 30, Generation: 1, At: 33}); !res.Duplicate || res.Accepted {
		t.Fatalf("replayed fill via RecordEvent = %+v, want duplicate", res)
	}
	lines, _ = l.Lines(meter)
	if len(lines) != 4 {
		t.Fatalf("lines = %d, want 4 (no duplicate diff)", len(lines))
	}
	verifyTotal(t, l, meter, 110)
}

// 多段空洞：先结算头部空洞并抽干连续事件后，下一段空洞才开始计时。
func TestExtraChainedGapsSettleInSequenceOrder(t *testing.T) {
	l := newVerifyLedger(t, 100)
	const meter = "mc"
	verifyRecord(t, l, impl.MeterEvent{MeterID: meter, Seq: 1, Quantity: 10, Generation: 1, At: 0})
	verifyRecord(t, l, impl.MeterEvent{MeterID: meter, Seq: 4, Quantity: 40, Generation: 1, At: 10})
	verifyRecord(t, l, impl.MeterEvent{MeterID: meter, Seq: 6, Quantity: 60, Generation: 1, At: 20})

	if gap := mustGap(t, l, meter); gap != (impl.Gap{From: 2, To: 3}) {
		t.Fatalf("head gap = %+v, want {2,3}", gap)
	}
	if _, err := l.SettleEstimated(meter, 109); !errors.Is(err, impl.ErrGapWindowNotElapsed) {
		t.Fatalf("first gap at 99s: got %v", err)
	}
	line, err := l.SettleEstimated(meter, 110)
	if err != nil {
		t.Fatalf("settle first gap: %v", err)
	}
	if line.Seq != 2 || line.To != 3 || line.Quantity != 20 {
		t.Fatalf("first estimate line = %+v", line)
	}
	if wm, _ := l.WatermarkOf(meter); wm != 4 {
		t.Fatalf("watermark = %d, want 4", wm)
	}
	if gap := mustGap(t, l, meter); gap != (impl.Gap{From: 5, To: 5}) {
		t.Fatalf("chained gap = %+v, want {5,5}", gap)
	}

	if _, err := l.SettleEstimated(meter, 209); !errors.Is(err, impl.ErrGapWindowNotElapsed) {
		t.Fatalf("chained gap at 99s: got %v", err)
	}
	if _, err := l.SettleEstimated(meter, 210); err != nil {
		t.Fatalf("settle chained gap: %v", err)
	}
	if wm, _ := l.WatermarkOf(meter); wm != 6 {
		t.Fatalf("watermark = %d, want 6", wm)
	}
	lines, _ := l.Lines(meter)
	wantKinds := []impl.LineKind{impl.LineNormal, impl.LineEstimated, impl.LineNormal, impl.LineEstimated, impl.LineNormal}
	wantSeq := []int64{1, 2, 4, 5, 6}
	wantQty := []int64{10, 20, 40, 40, 60}
	if len(lines) != 5 {
		t.Fatalf("lines = %d, want 5: %+v", len(lines), lines)
	}
	for i, ln := range lines {
		if ln.Kind != wantKinds[i] || ln.Seq != wantSeq[i] || ln.Quantity != wantQty[i] {
			t.Fatalf("line %d = %+v, want kind=%s seq=%d qty=%d", i, ln, wantKinds[i], wantSeq[i], wantQty[i])
		}
	}
	verifyTotal(t, l, meter, 170)

	if _, err := l.SettleEstimated(meter, 999); !errors.Is(err, impl.ErrNoGap) {
		t.Fatalf("repeat settle = %v, want ErrNoGap", err)
	}
	if _, err := l.EstimateGap(meter, 999); !errors.Is(err, impl.ErrNoGap) {
		t.Fatalf("repeat estimate = %v, want ErrNoGap", err)
	}
	verifyNoGap(t, l, meter)
}

// 返回的账目行是副本，调用方修改不影响账本。
func TestExtraLinesReturnCopy(t *testing.T) {
	l := newVerifyLedger(t, 10)
	const meter = "cp"
	verifyRecord(t, l, impl.MeterEvent{MeterID: meter, Seq: 1, Quantity: 10, Generation: 1, At: 1})
	verifyRecord(t, l, impl.MeterEvent{MeterID: meter, Seq: 2, Quantity: 20, Generation: 1, At: 2})

	lines, err := l.Lines(meter)
	if err != nil {
		t.Fatalf("lines: %v", err)
	}
	lines[0].Quantity = 999
	lines[0].Kind = impl.LineDifference
	lines[1].Quantity = 0
	lines = append(lines, impl.LedgerLine{MeterID: meter, Seq: 99, Quantity: 1})

	fresh, err := l.Lines(meter)
	if err != nil {
		t.Fatalf("lines again: %v", err)
	}
	if len(fresh) != 2 || fresh[0].Quantity != 10 || fresh[0].Kind != impl.LineNormal || fresh[1].Quantity != 20 {
		t.Fatalf("ledger polluted by returned copy: %+v", fresh)
	}
	verifyTotal(t, l, meter, 30)
}

// 所有查询/操作对未建档计量点报未知计量点；补齐事件本身也要校验。
func TestExtraUnknownMeterAndInvalidReconcile(t *testing.T) {
	l := newVerifyLedger(t, 10)
	checks := []func() error{
		func() error { _, err := l.WatermarkOf("ghost"); return err },
		func() error { _, err := l.GenerationOf("ghost"); return err },
		func() error { _, err := l.Lines("ghost"); return err },
		func() error { _, err := l.TotalQuantity("ghost"); return err },
		func() error { _, _, err := l.DetectGap("ghost"); return err },
		func() error { _, err := l.EstimateGap("ghost", 1); return err },
		func() error { _, err := l.SettleEstimated("ghost", 1); return err },
		func() error { _, err := l.ResetMeter("ghost"); return err },
		func() error {
			_, _, err := l.ReconcileLate(impl.MeterEvent{MeterID: "ghost", Seq: 1, Quantity: 1, Generation: 1})
			return err
		},
	}
	for i, check := range checks {
		if err := check(); !errors.Is(err, impl.ErrUnknownMeter) {
			t.Fatalf("check %d: got %v, want ErrUnknownMeter", i, err)
		}
	}
	_, _, err := l.ReconcileLate(impl.MeterEvent{MeterID: "", Seq: 1, Quantity: 1, Generation: 1})
	if !errors.Is(err, impl.ErrInvalidEvent) {
		t.Fatalf("invalid reconcile event: got %v, want ErrInvalidEvent", err)
	}
}

// 重置后旧代际迟到只归档；新代际从序号一计费，两代账目互不串账。
func TestExtraResetIsolatesOldGeneration(t *testing.T) {
	l := newVerifyLedger(t, 50)
	const meter = "mr"
	verifyRecord(t, l, impl.MeterEvent{MeterID: meter, Seq: 1, Quantity: 10, Generation: 1, At: 100})
	verifyRecord(t, l, impl.MeterEvent{MeterID: meter, Seq: 3, Quantity: 30, Generation: 1, At: 110})
	estLine, err := l.SettleEstimated(meter, 160)
	if err != nil {
		t.Fatalf("settle gen1 gap: %v", err)
	}
	if estLine.Seq != 2 || estLine.To != 2 || estLine.Quantity != 10 {
		t.Fatalf("gen1 estimate = %+v", estLine)
	}
	if wm, _ := l.WatermarkOf(meter); wm != 3 {
		t.Fatalf("gen1 watermark = %d, want 3", wm)
	}
	verifyTotal(t, l, meter, 50)
	if lines, _ := l.Lines(meter); len(lines) != 3 {
		t.Fatalf("gen1 lines = %d, want 3", len(lines))
	}

	gen, err := l.ResetMeter(meter)
	if err != nil || gen != 2 {
		t.Fatalf("reset = %d, %v; want 2", gen, err)
	}
	if wm, _ := l.WatermarkOf(meter); wm != 0 {
		t.Fatalf("watermark after reset = %d, want 0", wm)
	}
	if cur, _ := l.GenerationOf(meter); cur != 2 {
		t.Fatalf("generation = %d, want 2", cur)
	}

	// 重置后，旧代际已估算序号的真实补齐即使走上报路径也只归档。
	oldFill := impl.MeterEvent{MeterID: meter, Seq: 2, Quantity: 20, Generation: 1, At: 200}
	res := verifyRecord(t, l, oldFill)
	if !res.Archived || res.Accepted || res.Duplicate {
		t.Fatalf("old-gen fill result = %+v, want archived only", res)
	}
	res = verifyRecord(t, l, impl.MeterEvent{MeterID: meter, Seq: 2, Quantity: 20, Generation: 1, At: 201})
	if !res.Duplicate || !res.Archived || res.Accepted {
		t.Fatalf("repeated old-gen fill = %+v, want duplicate archived", res)
	}
	verifyTotal(t, l, meter, 50)
	if lines, _ := l.Lines(meter); len(lines) != 3 {
		t.Fatalf("lines after old-gen archive = %d, want 3", len(lines))
	}

	res = verifyRecord(t, l, impl.MeterEvent{MeterID: meter, Seq: 1, Quantity: 5, Generation: 2, At: 300})
	if !res.Accepted {
		t.Fatalf("gen2 seq1 not accepted: %+v", res)
	}
	if wm, _ := l.WatermarkOf(meter); wm != 1 {
		t.Fatalf("gen2 watermark = %d, want 1", wm)
	}
	lines, _ := l.Lines(meter)
	if len(lines) != 4 {
		t.Fatalf("lines after gen2 event = %d, want 4", len(lines))
	}
	last := lines[len(lines)-1]
	if last.Generation != 2 || last.Kind != impl.LineNormal || last.Seq != 1 || last.Quantity != 5 {
		t.Fatalf("new gen line = %+v", last)
	}
	verifyTotal(t, l, meter, 55)

	// 旧代际序号一迟到，与新代际序号一撞号也不能重复计费。
	res = verifyRecord(t, l, impl.MeterEvent{MeterID: meter, Seq: 1, Quantity: 99, Generation: 1, At: 310})
	if !res.Archived || res.Accepted {
		t.Fatalf("old-gen seq1 late = %+v, want archived", res)
	}
	lines, _ = l.Lines(meter)
	if len(lines) != 4 {
		t.Fatalf("lines after old-gen seq1 = %d, want 4", len(lines))
	}
	verifyTotal(t, l, meter, 55)

	// 显式补齐旧代际估算序号同样只归档、不追加差异。
	diff, appended, err := l.ReconcileLate(impl.MeterEvent{MeterID: meter, Seq: 2, Quantity: 25, Generation: 1, At: 320})
	if err != nil || appended || diff != (impl.DiffLine{}) {
		t.Fatalf("old-gen reconcile = %+v appended=%v err=%v", diff, appended, err)
	}
	// 新代际已正常入账的序号不是估算序号。
	if _, _, err := l.ReconcileLate(impl.MeterEvent{MeterID: meter, Seq: 1, Quantity: 7, Generation: 2, At: 330}); !errors.Is(err, impl.ErrNotEstimated) {
		t.Fatalf("gen2 normal seq reconcile = %v, want ErrNotEstimated", err)
	}
	lines, _ = l.Lines(meter)
	if len(lines) != 4 {
		t.Fatalf("final lines = %d, want 4", len(lines))
	}
	verifyTotal(t, l, meter, 55)
}

// 负差异也要按行求和，账单金额可以向下调整。
func TestExtraReconcileNegativeDifference(t *testing.T) {
	l := newVerifyLedger(t, 50)
	const meter = "mn"
	verifyRecord(t, l, impl.MeterEvent{MeterID: meter, Seq: 1, Quantity: 10, Generation: 1, At: 100})
	verifyRecord(t, l, impl.MeterEvent{MeterID: meter, Seq: 3, Quantity: 30, Generation: 1, At: 110})
	if _, err := l.SettleEstimated(meter, 160); err != nil {
		t.Fatalf("settle: %v", err)
	}
	diff, appended, err := l.ReconcileLate(impl.MeterEvent{MeterID: meter, Seq: 2, Quantity: 4, Generation: 1, At: 200})
	if err != nil || !appended {
		t.Fatalf("reconcile: %+v %v %v", diff, appended, err)
	}
	if diff.Difference != -6 {
		t.Fatalf("difference = %d, want -6", diff.Difference)
	}
	verifyTotal(t, l, meter, 44)
	lines, _ := l.Lines(meter)
	last := lines[len(lines)-1]
	if last.Kind != impl.LineDifference || last.Quantity != -6 {
		t.Fatalf("difference line = %+v", last)
	}
}

// 任意乱序到达，只要序号集合完整，账目最终按序号顺序入账且总额不变。
func TestExtraShuffledArrivalBooksInSeqOrder(t *testing.T) {
	permutations := [][]int64{
		{3, 1, 2},
		{6, 4, 5, 1, 3, 2},
		{10, 9, 8, 7, 6, 5, 4, 3, 2, 1},
		{1, 3, 2, 5, 4, 7, 6, 9, 8, 10},
		{7, 2, 9, 1, 5, 10, 3, 8, 4, 6, 11, 12},
	}
	for caseIndex, perm := range permutations {
		l := newVerifyLedger(t, 1000)
		const meter = "sh"
		for _, seq := range perm {
			verifyRecord(t, l, impl.MeterEvent{MeterID: meter, Seq: seq, Quantity: seq * 10, Generation: 1, At: seq})
		}
		wantCount := int64(len(perm))
		if wm, _ := l.WatermarkOf(meter); wm != wantCount {
			t.Fatalf("case %d: watermark = %d, want %d", caseIndex, wm, wantCount)
		}
		lines, err := l.Lines(meter)
		if err != nil {
			t.Fatalf("case %d lines: %v", caseIndex, err)
		}
		if len(lines) != len(perm) {
			t.Fatalf("case %d: lines = %d, want %d", caseIndex, len(lines), len(perm))
		}
		var total, wantTotal int64
		for i, ln := range lines {
			wantSeq := int64(i + 1)
			if ln.Kind != impl.LineNormal || ln.Seq != wantSeq || ln.Quantity != wantSeq*10 {
				t.Fatalf("case %d line %d = %+v", caseIndex, i, ln)
			}
			total += ln.Quantity
			wantTotal += wantSeq * 10
		}
		if total != wantTotal {
			t.Fatalf("case %d total = %d, want %d", caseIndex, total, wantTotal)
		}
		verifyNoGap(t, l, meter)
	}
}

// 并发上报互不相同的序号（外加序号一的重复风暴），并伴生读方：
// 最终水位、行数、总额必须与唯一事件集合一致，且 race 干净。
func TestExtraConcurrentUniqueSequencesWithReaders(t *testing.T) {
	l := newVerifyLedger(t, 1000)
	const meter = "cc"
	const count int64 = 64

	start := make(chan struct{})
	var writers sync.WaitGroup
	for seq := int64(1); seq <= count; seq++ {
		writers.Add(1)
		go func(seq int64) {
			defer writers.Done()
			<-start
			if _, err := l.RecordEvent(impl.MeterEvent{MeterID: meter, Seq: seq, Quantity: seq, Generation: 1, At: 1}); err != nil {
				t.Errorf("writer seq %d: %v", seq, err)
			}
		}(seq)
	}
	for i := 0; i < 16; i++ {
		writers.Add(1)
		go func() {
			defer writers.Done()
			<-start
			_, _ = l.RecordEvent(impl.MeterEvent{MeterID: meter, Seq: 1, Quantity: 1, Generation: 1, At: 1})
		}()
	}

	stop := make(chan struct{})
	var readers sync.WaitGroup
	for reader := 0; reader < 4; reader++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				_, _ = l.Lines(meter)
				_, _ = l.TotalQuantity(meter)
				_, _ = l.WatermarkOf(meter)
				_, _, _ = l.DetectGap(meter)
			}
		}()
	}

	close(start)
	writers.Wait()
	close(stop)
	readers.Wait()

	if wm, _ := l.WatermarkOf(meter); wm != count {
		t.Fatalf("watermark = %d, want %d", wm, count)
	}
	lines, err := l.Lines(meter)
	if err != nil {
		t.Fatalf("lines: %v", err)
	}
	if len(lines) != int(count) {
		t.Fatalf("lines = %d, want %d", len(lines), count)
	}
	var total, wantTotal int64
	for i, ln := range lines {
		wantSeq := int64(i + 1)
		if ln.Seq != wantSeq || ln.Kind != impl.LineNormal {
			t.Fatalf("line %d = %+v, want seq %d normal", i, ln, wantSeq)
		}
		total += ln.Quantity
		wantTotal += wantSeq
	}
	if total != wantTotal || wantTotal == 0 {
		t.Fatalf("total = %d, want %d", total, wantTotal)
	}
}

// 并发结算同一空洞：只有一个赢家真正出估算行，其余一律无空洞。
func TestExtraConcurrentSettleSingleWinner(t *testing.T) {
	l := newVerifyLedger(t, 10)
	const meter = "cs"
	verifyRecord(t, l, impl.MeterEvent{MeterID: meter, Seq: 1, Quantity: 100, Generation: 1, At: 0})
	verifyRecord(t, l, impl.MeterEvent{MeterID: meter, Seq: 4, Quantity: 40, Generation: 1, At: 1})

	const workers = 32
	start := make(chan struct{})
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			_, errs[idx] = l.SettleEstimated(meter, 1000)
		}(i)
	}
	close(start)
	wg.Wait()

	nilCount, noGapCount := 0, 0
	for i, err := range errs {
		switch {
		case err == nil:
			nilCount++
		case errors.Is(err, impl.ErrNoGap):
			noGapCount++
		default:
			t.Fatalf("settle worker %d unexpected error: %v", i, err)
		}
	}
	if nilCount != 1 || noGapCount != workers-1 {
		t.Fatalf("settle outcomes: nil=%d noGap=%d, want 1 and %d", nilCount, noGapCount, workers-1)
	}
	lines, _ := l.Lines(meter)
	estimatedCount := 0
	var total int64
	for _, ln := range lines {
		total += ln.Quantity
		if ln.Kind == impl.LineEstimated {
			estimatedCount++
		}
	}
	if estimatedCount != 1 || len(lines) != 3 || total != 340 {
		t.Fatalf("after concurrent settle: lines=%d estimated=%d total=%d, want 3/1/340", len(lines), estimatedCount, total)
	}
}

// 并发补齐同一估算序号（显式 ReconcileLate 与 RecordEvent 混合）：
// 只允许一条差异行，总额只加一次差异。
func TestExtraConcurrentReconcileSingleDifference(t *testing.T) {
	l := newVerifyLedger(t, 50)
	const meter = "cr"
	verifyRecord(t, l, impl.MeterEvent{MeterID: meter, Seq: 1, Quantity: 10, Generation: 1, At: 100})
	verifyRecord(t, l, impl.MeterEvent{MeterID: meter, Seq: 4, Quantity: 40, Generation: 1, At: 110})
	if _, err := l.SettleEstimated(meter, 160); err != nil {
		t.Fatalf("setup settle: %v", err)
	}

	const workers = 32
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			ev := impl.MeterEvent{MeterID: meter, Seq: 2, Quantity: 25, Generation: 1, At: 200}
			if idx%2 == 0 {
				if _, _, err := l.ReconcileLate(ev); err != nil {
					t.Errorf("reconcile worker %d: %v", idx, err)
				}
			} else {
				if _, err := l.RecordEvent(ev); err != nil {
					t.Errorf("record worker %d: %v", idx, err)
				}
			}
		}(i)
	}
	close(start)
	wg.Wait()

	lines, err := l.Lines(meter)
	if err != nil {
		t.Fatalf("lines: %v", err)
	}
	differenceCount := 0
	var total int64
	for _, ln := range lines {
		total += ln.Quantity
		if ln.Kind == impl.LineDifference {
			differenceCount++
			if ln.Seq != 2 || ln.Quantity != 15 {
				t.Fatalf("difference line = %+v, want seq2 qty15", ln)
			}
		}
	}
	if differenceCount != 1 {
		t.Fatalf("difference lines = %d, want 1", differenceCount)
	}
	if total != 85 {
		t.Fatalf("total = %d, want 85 (70 + 15)", total)
	}
}

// 上报、结算、补齐、重置与读方混合并发：所有路径共用同一把锁，
// race 检测器必须干净；停写后每个计量点的合计必须等于账目行求和。
func TestExtraMixedOperationsConcurrentRace(t *testing.T) {
	l := newVerifyLedger(t, 5)
	const meters = 4
	start := make(chan struct{})
	var wg sync.WaitGroup

	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			<-start
			meterID := fmt.Sprintf("mx%d", worker%meters)
			for i := 0; i < 200; i++ {
				ev := impl.MeterEvent{
					MeterID:    meterID,
					Seq:        int64(1 + i%12),
					Quantity:   int64(1 + i%7),
					Generation: 1 + i%3,
					At:         int64(i),
				}
				if _, err := l.RecordEvent(ev); err != nil {
					t.Errorf("record %s/%d: %v", meterID, ev.Seq, err)
					return
				}
			}
		}(worker)
	}

	for worker := 0; worker < 4; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			<-start
			for i := 0; i < 120; i++ {
				meterID := fmt.Sprintf("mx%d", (worker+i)%meters)
				switch i % 4 {
				case 0:
					_, _, _ = l.DetectGap(meterID)
				case 1:
					_, _ = l.EstimateGap(meterID, 1_000_000)
				case 2:
					_, _ = l.SettleEstimated(meterID, 1_000_000)
				case 3:
					if _, err := l.ResetMeter(meterID); err != nil {
						if !errors.Is(err, impl.ErrUnknownMeter) {
							t.Errorf("reset %s: %v", meterID, err)
							return
						}
					}
				}
			}
		}(worker)
	}

	for worker := 0; worker < 4; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			<-start
			for i := 0; i < 120; i++ {
				meterID := fmt.Sprintf("mx%d", (worker+i)%meters)
				ev := impl.MeterEvent{
					MeterID:    meterID,
					Seq:        int64(1 + i%12),
					Quantity:   7,
					Generation: 1,
					At:         1,
				}
				_, _, _ = l.ReconcileLate(ev)
			}
		}(worker)
	}

	for reader := 0; reader < 4; reader++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for i := 0; i < 300; i++ {
				meterID := fmt.Sprintf("mx%d", i%meters)
				if _, err := l.Lines(meterID); err != nil {
					if !errors.Is(err, impl.ErrUnknownMeter) {
						t.Errorf("lines %s: %v", meterID, err)
						return
					}
					continue
				}
				if _, err := l.TotalQuantity(meterID); err != nil {
					if !errors.Is(err, impl.ErrUnknownMeter) {
						t.Errorf("total %s: %v", meterID, err)
						return
					}
					continue
				}
				if _, err := l.WatermarkOf(meterID); err != nil {
					if !errors.Is(err, impl.ErrUnknownMeter) {
						t.Errorf("watermark %s: %v", meterID, err)
						return
					}
					continue
				}
				if _, err := l.GenerationOf(meterID); err != nil {
					if !errors.Is(err, impl.ErrUnknownMeter) {
						t.Errorf("generation %s: %v", meterID, err)
						return
					}
					continue
				}
			}
		}()
	}

	close(start)
	wg.Wait()

	for meter := 0; meter < meters; meter++ {
		meterID := fmt.Sprintf("mx%d", meter)
		lines, err := l.Lines(meterID)
		if err != nil {
			t.Fatalf("final lines %s: %v", meterID, err)
		}
		var sum int64
		for _, line := range lines {
			sum += line.Quantity
		}
		total, err := l.TotalQuantity(meterID)
		if err != nil {
			t.Fatalf("final total %s: %v", meterID, err)
		}
		if total != sum {
			t.Fatalf("meter %s total=%d but sum(lines)=%d", meterID, total, sum)
		}
	}
}
