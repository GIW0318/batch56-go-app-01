package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-billing-10"
)

func newLedger(t *testing.T, waitWindow int64) *impl.MeterLedger {
	t.Helper()
	l, err := impl.NewMeterLedger(waitWindow)
	if err != nil {
		t.Fatalf("new meter ledger: %v", err)
	}
	return l
}

func recordEvent(t *testing.T, l *impl.MeterLedger, meterID string, seq, quantity int64, generation int, at int64) impl.RecordResult {
	t.Helper()
	res, err := l.RecordEvent(impl.MeterEvent{
		MeterID:    meterID,
		Seq:        seq,
		Quantity:   quantity,
		Generation: generation,
		At:         at,
	})
	if err != nil {
		t.Fatalf("record event %s/%d: %v", meterID, seq, err)
	}
	return res
}

func TestNewMeterLedgerRejectsNonPositiveWindow(t *testing.T) {
	if _, err := impl.NewMeterLedger(0); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("zero window: got %v", err)
	}
	if _, err := impl.NewMeterLedger(-5); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("negative window: got %v", err)
	}
	if _, err := impl.NewMeterLedger(100); err != nil {
		t.Fatalf("valid window rejected: %v", err)
	}
}

func TestRecordEventRejectsInvalid(t *testing.T) {
	l := newLedger(t, 100)
	cases := []impl.MeterEvent{
		{MeterID: "", Seq: 1, Quantity: 1, Generation: 1, At: 10},
		{MeterID: "m1", Seq: 0, Quantity: 1, Generation: 1, At: 10},
		{MeterID: "m1", Seq: 1, Quantity: -1, Generation: 1, At: 10},
		{MeterID: "m1", Seq: 1, Quantity: 1, Generation: 0, At: 10},
	}
	for i, ev := range cases {
		if _, err := l.RecordEvent(ev); !errors.Is(err, impl.ErrInvalidEvent) {
			t.Fatalf("case %d: got %v, want invalid event", i, err)
		}
	}
}

func TestSequentialEventsBillAndAdvance(t *testing.T) {
	l := newLedger(t, 100)
	res := recordEvent(t, l, "m1", 1, 10, 1, 100)
	if !res.Accepted {
		t.Fatalf("first event not accepted: %+v", res)
	}
	recordEvent(t, l, "m1", 2, 20, 1, 110)
	watermark, err := l.WatermarkOf("m1")
	if err != nil {
		t.Fatalf("watermark: %v", err)
	}
	if watermark != 2 {
		t.Fatalf("watermark = %d, want 2", watermark)
	}
	lines, err := l.Lines("m1")
	if err != nil {
		t.Fatalf("lines: %v", err)
	}
	if len(lines) != 2 {
		t.Fatalf("lines = %d, want 2", len(lines))
	}
	if lines[0].Kind != impl.LineNormal || lines[0].Seq != 1 || lines[0].Quantity != 10 {
		t.Fatalf("line 0 = %+v", lines[0])
	}
	if lines[1].Kind != impl.LineNormal || lines[1].Seq != 2 || lines[1].Quantity != 20 {
		t.Fatalf("line 1 = %+v", lines[1])
	}
	total, err := l.TotalQuantity("m1")
	if err != nil {
		t.Fatalf("total: %v", err)
	}
	if total != 30 {
		t.Fatalf("total = %d, want 30", total)
	}
}

func TestDuplicateSequenceNotBilledTwice(t *testing.T) {
	l := newLedger(t, 100)
	recordEvent(t, l, "m1", 1, 10, 1, 100)
	res, _ := l.RecordEvent(impl.MeterEvent{MeterID: "m1", Seq: 1, Quantity: 10, Generation: 1, At: 120})
	if !res.Duplicate || res.Accepted {
		t.Fatalf("duplicate result = %+v", res)
	}
	lines, err := l.Lines("m1")
	if err != nil {
		t.Fatalf("lines: %v", err)
	}
	if len(lines) != 1 {
		t.Fatalf("lines = %d, want 1", len(lines))
	}
	total, err := l.TotalQuantity("m1")
	if err != nil {
		t.Fatalf("total: %v", err)
	}
	if total != 10 {
		t.Fatalf("total = %d, want 10", total)
	}
}

func TestOutOfOrderDoesNotRegressWatermark(t *testing.T) {
	l := newLedger(t, 100)
	recordEvent(t, l, "m1", 1, 10, 1, 100)
	recordEvent(t, l, "m1", 3, 30, 1, 120)
	watermark, err := l.WatermarkOf("m1")
	if err != nil {
		t.Fatalf("watermark: %v", err)
	}
	if watermark != 1 {
		t.Fatalf("watermark after out of order = %d, want 1", watermark)
	}
	gap, open, err := l.DetectGap("m1")
	if err != nil {
		t.Fatalf("detect gap: %v", err)
	}
	if !open || gap.From != 2 || gap.To != 2 {
		t.Fatalf("gap = %+v open=%v, want {2,2}", gap, open)
	}
	if drained, err := l.AdvanceWatermark("m1"); err != nil || drained != 1 {
		t.Fatalf("advance watermark = %d, %v, want 1, nil", drained, err)
	}
	recordEvent(t, l, "m1", 2, 20, 1, 130)
	watermark, err = l.WatermarkOf("m1")
	if err != nil {
		t.Fatalf("watermark: %v", err)
	}
	if watermark != 3 {
		t.Fatalf("watermark after fill = %d, want 3", watermark)
	}
	lines, err := l.Lines("m1")
	if err != nil {
		t.Fatalf("lines: %v", err)
	}
	if len(lines) != 3 {
		t.Fatalf("lines = %d, want 3", len(lines))
	}
	total, err := l.TotalQuantity("m1")
	if err != nil {
		t.Fatalf("total: %v", err)
	}
	if total != 60 {
		t.Fatalf("total = %d, want 60", total)
	}
}

func TestDetectGapReportsMissingSpan(t *testing.T) {
	l := newLedger(t, 100)
	recordEvent(t, l, "m1", 1, 10, 1, 100)
	recordEvent(t, l, "m1", 5, 50, 1, 110)
	gap, open, err := l.DetectGap("m1")
	if err != nil {
		t.Fatalf("detect gap: %v", err)
	}
	if !open {
		t.Fatalf("gap not reported")
	}
	if gap.From != 2 || gap.To != 4 {
		t.Fatalf("gap = %+v, want {2,4}", gap)
	}
}

func TestEstimateRequiresWaitWindow(t *testing.T) {
	l := newLedger(t, 50)
	recordEvent(t, l, "m1", 1, 10, 1, 100)
	recordEvent(t, l, "m1", 4, 40, 1, 110)
	if _, err := l.EstimateGap("m1", 159); !errors.Is(err, impl.ErrGapWindowNotElapsed) {
		t.Fatalf("estimate before window: got %v", err)
	}
	est, err := l.EstimateGap("m1", 160)
	if err != nil {
		t.Fatalf("estimate at window: %v", err)
	}
	if est.From != 2 || est.To != 3 || est.Quantity != 20 {
		t.Fatalf("estimate = %+v, want {2,3,20}", est)
	}
}

func TestSettleEstimatedBillsGapAndAdvances(t *testing.T) {
	l := newLedger(t, 50)
	recordEvent(t, l, "m1", 1, 10, 1, 100)
	recordEvent(t, l, "m1", 4, 40, 1, 110)
	line, err := l.SettleEstimated("m1", 160)
	if err != nil {
		t.Fatalf("settle: %v", err)
	}
	if line.Kind != impl.LineEstimated || line.Seq != 2 || line.To != 3 || line.Quantity != 20 {
		t.Fatalf("settled line = %+v", line)
	}
	watermark, err := l.WatermarkOf("m1")
	if err != nil {
		t.Fatalf("watermark: %v", err)
	}
	if watermark != 4 {
		t.Fatalf("watermark = %d, want 4", watermark)
	}
	lines, err := l.Lines("m1")
	if err != nil {
		t.Fatalf("lines: %v", err)
	}
	if len(lines) != 3 {
		t.Fatalf("lines = %d, want 3", len(lines))
	}
	wantKinds := []impl.LineKind{impl.LineNormal, impl.LineEstimated, impl.LineNormal}
	for i, want := range wantKinds {
		if lines[i].Kind != want {
			t.Fatalf("line %d kind = %q, want %q", i, lines[i].Kind, want)
		}
	}
	total, err := l.TotalQuantity("m1")
	if err != nil {
		t.Fatalf("total: %v", err)
	}
	if total != 70 {
		t.Fatalf("total = %d, want 70", total)
	}
}

func TestSettleWithoutGapFails(t *testing.T) {
	l := newLedger(t, 50)
	recordEvent(t, l, "m1", 1, 10, 1, 100)
	recordEvent(t, l, "m1", 2, 20, 1, 110)
	if _, err := l.SettleEstimated("m1", 1000); !errors.Is(err, impl.ErrNoGap) {
		t.Fatalf("settle without gap: got %v", err)
	}
}

func TestLateReconcileEmitsOnlyDifference(t *testing.T) {
	l := newLedger(t, 50)
	recordEvent(t, l, "m1", 1, 10, 1, 100)
	recordEvent(t, l, "m1", 4, 40, 1, 110)
	if _, err := l.SettleEstimated("m1", 160); err != nil {
		t.Fatalf("settle: %v", err)
	}
	diff, appended, err := l.ReconcileLate(impl.MeterEvent{MeterID: "m1", Seq: 2, Quantity: 25, Generation: 1, At: 200})
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if !appended {
		t.Fatalf("difference line not appended")
	}
	if diff.Estimated != 10 || diff.Actual != 25 || diff.Difference != 15 {
		t.Fatalf("diff = %+v, want estimated 10 actual 25 difference 15", diff)
	}
	lines, err := l.Lines("m1")
	if err != nil {
		t.Fatalf("lines: %v", err)
	}
	last := lines[len(lines)-1]
	if last.Kind != impl.LineDifference || last.Seq != 2 || last.Quantity != 15 {
		t.Fatalf("last line = %+v, want difference seq 2 quantity 15", last)
	}
}

func TestReconcileUnknownOrUnestimatedFails(t *testing.T) {
	l := newLedger(t, 50)
	recordEvent(t, l, "m1", 1, 10, 1, 100)
	recordEvent(t, l, "m1", 4, 40, 1, 110)
	if _, err := l.SettleEstimated("m1", 160); err != nil {
		t.Fatalf("settle: %v", err)
	}
	if _, _, err := l.ReconcileLate(impl.MeterEvent{MeterID: "m1", Seq: 4, Quantity: 45, Generation: 1, At: 210}); !errors.Is(err, impl.ErrNotEstimated) {
		t.Fatalf("reconcile received seq: got %v", err)
	}
	if _, _, err := l.ReconcileLate(impl.MeterEvent{MeterID: "nope", Seq: 1, Quantity: 1, Generation: 1, At: 210}); !errors.Is(err, impl.ErrUnknownMeter) {
		t.Fatalf("reconcile unknown meter: got %v", err)
	}
}

func TestResetMeterStartsNewGeneration(t *testing.T) {
	l := newLedger(t, 50)
	recordEvent(t, l, "m1", 1, 10, 1, 100)
	generation, err := l.ResetMeter("m1")
	if err != nil {
		t.Fatalf("reset: %v", err)
	}
	if generation != 2 {
		t.Fatalf("generation = %d, want 2", generation)
	}
	watermark, err := l.WatermarkOf("m1")
	if err != nil {
		t.Fatalf("watermark: %v", err)
	}
	if watermark != 0 {
		t.Fatalf("watermark after reset = %d, want 0", watermark)
	}
	current, err := l.GenerationOf("m1")
	if err != nil {
		t.Fatalf("generation query: %v", err)
	}
	if current != 2 {
		t.Fatalf("generation query = %d, want 2", current)
	}
	recordEvent(t, l, "m1", 1, 5, 2, 300)
	watermark, err = l.WatermarkOf("m1")
	if err != nil {
		t.Fatalf("watermark: %v", err)
	}
	if watermark != 1 {
		t.Fatalf("new generation watermark = %d, want 1", watermark)
	}
	lines, err := l.Lines("m1")
	if err != nil {
		t.Fatalf("lines: %v", err)
	}
	if len(lines) != 2 {
		t.Fatalf("lines = %d, want 2", len(lines))
	}
	if lines[len(lines)-1].Generation != 2 {
		t.Fatalf("new line generation = %d, want 2", lines[len(lines)-1].Generation)
	}
}

func TestEstimateGapAfterSettleNoLongerOpen(t *testing.T) {
	l := newLedger(t, 50)
	recordEvent(t, l, "m1", 1, 10, 1, 100)
	recordEvent(t, l, "m1", 4, 40, 1, 110)
	if _, err := l.SettleEstimated("m1", 160); err != nil {
		t.Fatalf("settle: %v", err)
	}
	if _, open, err := l.DetectGap("m1"); err != nil || open {
		t.Fatalf("gap still open after settle: open=%v err=%v", open, err)
	}
	if _, err := l.EstimateGap("m1", 300); !errors.Is(err, impl.ErrNoGap) {
		t.Fatalf("estimate after settle: got %v", err)
	}
}

func TestConcurrentRecordSingleAcceptance(t *testing.T) {
	l := newLedger(t, 50)
	const workers = 8
	results := make([]impl.RecordResult, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			results[idx], errs[idx] = l.RecordEvent(impl.MeterEvent{MeterID: "m1", Seq: 1, Quantity: 10, Generation: 1, At: 100})
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d: %v", i, err)
		}
	}
	accepted := 0
	duplicated := 0
	for _, res := range results {
		if res.Accepted {
			accepted++
		}
		if res.Duplicate {
			duplicated++
		}
	}
	if accepted != 1 || duplicated != workers-1 {
		t.Fatalf("accepted=%d duplicated=%d, want 1 and %d", accepted, duplicated, workers-1)
	}
	lines, err := l.Lines("m1")
	if err != nil {
		t.Fatalf("lines: %v", err)
	}
	if len(lines) != 1 {
		t.Fatalf("lines = %d, want 1", len(lines))
	}
}

func TestUnknownMeterQueriesFail(t *testing.T) {
	l := newLedger(t, 50)
	if _, err := l.WatermarkOf("nope"); !errors.Is(err, impl.ErrUnknownMeter) {
		t.Fatalf("watermark: got %v", err)
	}
	if _, err := l.GenerationOf("nope"); !errors.Is(err, impl.ErrUnknownMeter) {
		t.Fatalf("generation: got %v", err)
	}
	if _, err := l.Lines("nope"); !errors.Is(err, impl.ErrUnknownMeter) {
		t.Fatalf("lines: got %v", err)
	}
	if _, err := l.TotalQuantity("nope"); !errors.Is(err, impl.ErrUnknownMeter) {
		t.Fatalf("total: got %v", err)
	}
}
