package task

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	impl "gsb/batch56-go-app-billing-07"
)

// TestScenarioConcurrentConfirmOnlyOneSucceeds 并发确认同一份已发送差异账单：
// 互斥临界区内完成状态检查与流转，128 个确认请求只能有一个成功。
func TestScenarioConcurrentConfirmOnlyOneSucceeds(t *testing.T) {
	b := impl.NewDeltaBillBook()
	mustRecord(t, b, "conc-confirm", []impl.BillLine{
		{LineKey: "A", Description: "service fee", Amount: 100},
	})
	mustRecord(t, b, "conc-confirm", []impl.BillLine{
		{LineKey: "A", Description: "service fee", Amount: 120},
	})
	delta := mustDraft(t, b, "conc-confirm")
	attachAllReasons(t, b, delta, "recalculation")
	mustSend(t, b, delta.DeltaID)

	const goroutines = 128
	var wg sync.WaitGroup
	var successes, stateRejects, otherErrors int64
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := b.ConfirmDelta(delta.DeltaID)
			switch {
			case err == nil:
				atomic.AddInt64(&successes, 1)
			case errors.Is(err, impl.ErrDeltaState):
				atomic.AddInt64(&stateRejects, 1)
			default:
				atomic.AddInt64(&otherErrors, 1)
			}
		}()
	}
	wg.Wait()

	if successes != 1 {
		t.Fatalf("confirm successes = %d, want exactly 1 (stateRejects=%d other=%d)", successes, stateRejects, otherErrors)
	}
	if otherErrors != 0 {
		t.Fatalf("unexpected confirm errors: %d", otherErrors)
	}
	stored, ok := b.Delta(delta.DeltaID)
	if !ok || stored.State != impl.DeltaStateConfirmed {
		t.Fatalf("final delta = %+v ok=%v, want confirmed", stored, ok)
	}
	base, ok := b.BillAt("conc-confirm", 1)
	if !ok || base.State != impl.BillStateAdjusted || base.Total != 100 || base.Lines[0].Amount != 100 {
		t.Fatalf("base version = %+v ok=%v, want adjusted with amount 100 untouched", base, ok)
	}
}

// TestScenarioConcurrentDraftHonorsHardLimit 并发起草时重出次数是硬上限：
// 限额 5、32 个并发起草请求，恰好 5 份草稿成功，其余全部 ErrRedrawLimit。
func TestScenarioConcurrentDraftHonorsHardLimit(t *testing.T) {
	b := impl.NewDeltaBillBook()
	mustRecord(t, b, "conc-draft", []impl.BillLine{
		{LineKey: "A", Description: "fee", Amount: 100},
	})
	mustRecord(t, b, "conc-draft", []impl.BillLine{
		{LineKey: "A", Description: "fee", Amount: 130},
	})
	if err := b.SetRedrawLimit("conc-draft", 5); err != nil {
		t.Fatalf("SetRedrawLimit: %v", err)
	}

	const goroutines = 32
	var wg sync.WaitGroup
	var successes, limitRejects, otherErrors int64
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := b.DraftDelta("conc-draft")
			switch {
			case err == nil:
				atomic.AddInt64(&successes, 1)
			case errors.Is(err, impl.ErrRedrawLimit):
				atomic.AddInt64(&limitRejects, 1)
			default:
				atomic.AddInt64(&otherErrors, 1)
			}
		}()
	}
	wg.Wait()

	if successes != 5 {
		t.Fatalf("draft successes = %d, want 5 (limitRejects=%d other=%d)", successes, limitRejects, otherErrors)
	}
	if limitRejects != goroutines-5 || otherErrors != 0 {
		t.Fatalf("limitRejects=%d want %d, otherErrors=%d", limitRejects, goroutines-5, otherErrors)
	}
	if got := b.RemainingRedraws("conc-draft"); got != 0 {
		t.Fatalf("remaining = %d want 0", got)
	}
	if deltas := b.Deltas("conc-draft"); len(deltas) != 5 {
		t.Fatalf("deltas = %d want 5", len(deltas))
	}
}

// TestScenarioRejectRedraftRetainsFirstAmount 驳回后在剩余次数内重新起草：
// 仍以最新版本的上一版为基准，同行键金额按首次保留，重出只更新原因码；
// 每份差异的原因码与基准版本都可追溯，原账单金额全程不变。
func TestScenarioRejectRedraftRetainsFirstAmount(t *testing.T) {
	b := impl.NewDeltaBillBook()
	mustRecord(t, b, "redraw", []impl.BillLine{
		{LineKey: "A", Description: "service fee", Amount: 100},
		{LineKey: "B", Description: "storage fee", Amount: 200},
	})
	mustRecord(t, b, "redraw", []impl.BillLine{
		{LineKey: "A", Description: "service fee", Amount: 150},
		{LineKey: "B", Description: "storage fee", Amount: 200},
	})

	first := mustDraft(t, b, "redraw")
	if first.BaseVersion != 1 || len(first.Lines) != 1 {
		t.Fatalf("first draft = %+v want base 1 with one line", first)
	}
	if first.Lines[0].LineKey != "A" || first.Lines[0].Kind != impl.DeltaKindChanged ||
		first.Lines[0].OldAmount != 100 || first.Lines[0].NewAmount != 150 {
		t.Fatalf("first line = %+v want A changed 100->150", first.Lines[0])
	}
	attachAllReasons(t, b, first, "rate-change-v1")
	mustSend(t, b, first.DeltaID)
	rejected, err := b.RejectDelta(first.DeltaID)
	if err != nil || rejected.State != impl.DeltaStateRejected {
		t.Fatalf("RejectDelta = %+v err=%v", rejected, err)
	}
	base, _ := b.BillAt("redraw", 1)
	if base.State != impl.BillStateSent || base.Total != 300 {
		t.Fatalf("rejection must not touch original version: %+v", base)
	}
	if got := b.RemainingRedraws("redraw"); got != impl.DefaultRedrawLimit-1 {
		t.Fatalf("remaining after first draft = %d want %d", got, impl.DefaultRedrawLimit-1)
	}

	second := mustDraft(t, b, "redraw")
	if second.DeltaID == first.DeltaID {
		t.Fatalf("redraft reused delta id %q", second.DeltaID)
	}
	if second.BaseVersion != 1 {
		t.Fatalf("redraft base = %d want 1", second.BaseVersion)
	}
	if len(second.Lines) != 1 || second.Lines[0].OldAmount != 100 || second.Lines[0].NewAmount != 150 {
		t.Fatalf("repeat line = %+v want first amount 100->150 retained", second.Lines)
	}
	if second.Lines[0].ReasonCode != "" {
		t.Fatalf("fresh redraft reason = %q want empty", second.Lines[0].ReasonCode)
	}
	if err := b.AttachReason(second.DeltaID, "A", "rate-change-v2-refined"); err != nil {
		t.Fatalf("AttachReason on redraft: %v", err)
	}
	mustSend(t, b, second.DeltaID)
	confirmed, err := b.ConfirmDelta(second.DeltaID)
	if err != nil || confirmed.State != impl.DeltaStateConfirmed {
		t.Fatalf("confirm redraft = %+v err=%v", confirmed, err)
	}
	if _, err := b.ConfirmDelta(first.DeltaID); !errors.Is(err, impl.ErrDeltaState) {
		t.Fatalf("confirm rejected first delta err = %v want ErrDeltaState", err)
	}

	records := b.Deltas("redraw")
	if len(records) != 2 {
		t.Fatalf("Deltas = %d want 2", len(records))
	}
	if records[0].State != impl.DeltaStateRejected || records[0].BaseVersion != 1 ||
		records[0].Lines[0].ReasonCode != "rate-change-v1" {
		t.Fatalf("first record trace = %+v", records[0])
	}
	if records[1].State != impl.DeltaStateConfirmed || records[1].BaseVersion != 1 ||
		records[1].Lines[0].ReasonCode != "rate-change-v2-refined" {
		t.Fatalf("second record trace = %+v", records[1])
	}
	for version, wantTotal := range map[int]int64{1: 300, 2: 350} {
		stored, ok := b.BillAt("redraw", version)
		if !ok || stored.Total != wantTotal {
			t.Fatalf("version %d = %+v ok=%v want total %d", version, stored, ok, wantTotal)
		}
	}

	if err := b.SetRedrawLimit("redraw", 2); err != nil {
		t.Fatalf("SetRedrawLimit(2): %v", err)
	}
	if _, err := b.DraftDelta("redraw"); !errors.Is(err, impl.ErrRedrawLimit) {
		t.Fatalf("draft at zero remaining err = %v want ErrRedrawLimit", err)
	}
}

// TestScenarioThreeVersionsTraceChain 三个版本串联：每份差异引用各自基准版本，
// 确认只标记所引用版本；公开 CompareVersions 始终返回未经锚定的真实版本差异。
func TestScenarioThreeVersionsTraceChain(t *testing.T) {
	b := impl.NewDeltaBillBook()
	mustRecord(t, b, "chain", []impl.BillLine{{LineKey: "A", Description: "fee", Amount: 100}})
	mustRecord(t, b, "chain", []impl.BillLine{{LineKey: "A", Description: "fee", Amount: 150}})

	first := mustDraft(t, b, "chain")
	if first.BaseVersion != 1 || first.Lines[0].OldAmount != 100 || first.Lines[0].NewAmount != 150 {
		t.Fatalf("first chain draft = %+v", first)
	}
	attachAllReasons(t, b, first, "step-one")
	mustSend(t, b, first.DeltaID)
	if _, err := b.ConfirmDelta(first.DeltaID); err != nil {
		t.Fatalf("confirm first: %v", err)
	}

	// 后续重出前登记第三版：新草稿仍只取最新两版（v2 -> v3）为比较对。
	mustRecord(t, b, "chain", []impl.BillLine{{LineKey: "A", Description: "fee", Amount: 220}})
	second := mustDraft(t, b, "chain")
	if second.BaseVersion != 2 {
		t.Fatalf("second draft base = %d want 2", second.BaseVersion)
	}
	if second.Lines[0].OldAmount != 100 || second.Lines[0].NewAmount != 150 {
		t.Fatalf("repeated key amounts = %d->%d want first-amount retention 100->150",
			second.Lines[0].OldAmount, second.Lines[0].NewAmount)
	}
	attachAllReasons(t, b, second, "step-two-reason-only")
	mustSend(t, b, second.DeltaID)
	if _, err := b.ConfirmDelta(second.DeltaID); err != nil {
		t.Fatalf("confirm second: %v", err)
	}

	for version, want := range map[int]struct {
		total int64
		state string
	}{
		1: {100, impl.BillStateAdjusted},
		2: {150, impl.BillStateAdjusted},
		3: {220, impl.BillStateSent},
	} {
		stored, ok := b.BillAt("chain", version)
		if !ok || stored.Total != want.total || stored.State != want.state {
			t.Fatalf("version %d = %+v ok=%v want total=%d state=%q", version, stored, ok, want.total, want.state)
		}
	}
	raw, err := b.CompareVersions("chain", 1, 3)
	if err != nil || len(raw) != 1 || raw[0].OldAmount != 100 || raw[0].NewAmount != 220 {
		t.Fatalf("raw compare 1->3 = %+v err=%v want 100->220", raw, err)
	}
	records := b.Deltas("chain")
	if len(records) != 2 || records[0].BaseVersion != 1 || records[1].BaseVersion != 2 {
		t.Fatalf("chain records = %+v", records)
	}
	if records[0].Lines[0].ReasonCode != "step-one" || records[1].Lines[0].ReasonCode != "step-two-reason-only" {
		t.Fatalf("reasons not preserved: %+v %+v", records[0].Lines, records[1].Lines)
	}
}

// TestScenarioReturnedRecordsAreCopies 调用方改动返回的切片不得污染台账内部快照。
func TestScenarioReturnedRecordsAreCopies(t *testing.T) {
	b := impl.NewDeltaBillBook()
	mustRecord(t, b, "copy", []impl.BillLine{{LineKey: "A", Description: "fee", Amount: 10}})
	mustRecord(t, b, "copy", []impl.BillLine{{LineKey: "A", Description: "fee", Amount: 20}})
	delta := mustDraft(t, b, "copy")
	attachAllReasons(t, b, delta, "reason")

	version, _ := b.BillAt("copy", 1)
	version.Lines[0].Amount = 9999
	version.Lines[0].Description = "mutated"
	delta.Lines[0].ReasonCode = "mutated"

	storedVersion, _ := b.BillAt("copy", 1)
	if storedVersion.Lines[0].Amount != 10 || storedVersion.Lines[0].Description != "fee" {
		t.Fatalf("stored version aliased caller mutation: %+v", storedVersion.Lines[0])
	}
	storedDelta, ok := b.Delta(delta.DeltaID)
	if !ok || storedDelta.Lines[0].ReasonCode != "reason" {
		t.Fatalf("stored delta aliased caller mutation: %+v ok=%v", storedDelta, ok)
	}
}
