package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-billing-07"
)

func mustRecord(t *testing.T, b *impl.DeltaBill, billID string, lines []impl.BillLine) impl.BillVersion {
	t.Helper()
	version, err := b.RecordBill(billID, lines)
	if err != nil {
		t.Fatalf("RecordBill(%q) failed: %v", billID, err)
	}
	return version
}

func mustDraft(t *testing.T, b *impl.DeltaBill, billID string) impl.DeltaBillRecord {
	t.Helper()
	delta, err := b.DraftDelta(billID)
	if err != nil {
		t.Fatalf("DraftDelta(%q) failed: %v", billID, err)
	}
	return delta
}

func attachAllReasons(t *testing.T, b *impl.DeltaBill, delta impl.DeltaBillRecord, reason string) {
	t.Helper()
	for _, line := range delta.Lines {
		if err := b.AttachReason(delta.DeltaID, line.LineKey, reason); err != nil {
			t.Fatalf("AttachReason(%q,%q) failed: %v", delta.DeltaID, line.LineKey, err)
		}
	}
}

func mustSend(t *testing.T, b *impl.DeltaBill, deltaID string) impl.DeltaBillRecord {
	t.Helper()
	sent, err := b.SendDelta(deltaID)
	if err != nil {
		t.Fatalf("SendDelta(%q) failed: %v", deltaID, err)
	}
	return sent
}

func TestRecordBillCreatesVersionOne(t *testing.T) {
	b := impl.NewDeltaBillBook()
	version := mustRecord(t, b, "bill-1", []impl.BillLine{
		{LineKey: "A", Description: "service fee", Amount: 100},
		{LineKey: "B", Description: "storage fee", Amount: 200},
	})
	if version.BillID != "bill-1" || version.Version != 1 {
		t.Fatalf("version = %+v want bill-1 version 1", version)
	}
	if version.Total != 300 {
		t.Fatalf("total = %d want 300", version.Total)
	}
	if version.State != impl.BillStateSent {
		t.Fatalf("state = %q want sent", version.State)
	}
	stored, ok := b.BillAt("bill-1", 1)
	if !ok || stored.Total != 300 || len(stored.Lines) != 2 {
		t.Fatalf("stored version = %+v ok=%v", stored, ok)
	}
}

func TestRecordBillValidation(t *testing.T) {
	b := impl.NewDeltaBillBook()
	if _, err := b.RecordBill("", []impl.BillLine{{LineKey: "A", Description: "x", Amount: 1}}); !errors.Is(err, impl.ErrInvalidBillID) {
		t.Fatalf("empty bill id error = %v want ErrInvalidBillID", err)
	}
	if _, err := b.RecordBill("bill-1", nil); !errors.Is(err, impl.ErrInvalidLine) {
		t.Fatalf("nil lines error = %v want ErrInvalidLine", err)
	}
	if _, err := b.RecordBill("bill-1", []impl.BillLine{}); !errors.Is(err, impl.ErrInvalidLine) {
		t.Fatalf("empty lines error = %v want ErrInvalidLine", err)
	}
	if _, err := b.RecordBill("bill-1", []impl.BillLine{{LineKey: "", Description: "x", Amount: 1}}); !errors.Is(err, impl.ErrInvalidLine) {
		t.Fatalf("empty line key error = %v want ErrInvalidLine", err)
	}
	if _, err := b.RecordBill("bill-1", []impl.BillLine{{LineKey: "A", Description: "", Amount: 1}}); !errors.Is(err, impl.ErrInvalidLine) {
		t.Fatalf("empty description error = %v want ErrInvalidLine", err)
	}
	if _, err := b.RecordBill("bill-1", []impl.BillLine{
		{LineKey: "A", Description: "x", Amount: 1},
		{LineKey: "A", Description: "y", Amount: 2},
	}); !errors.Is(err, impl.ErrDuplicateLineKey) {
		t.Fatalf("duplicate key error = %v want ErrDuplicateLineKey", err)
	}
}

func TestRecordBillAppendsVersion(t *testing.T) {
	b := impl.NewDeltaBillBook()
	mustRecord(t, b, "bill-1", []impl.BillLine{{LineKey: "A", Description: "fee", Amount: 100}})
	second := mustRecord(t, b, "bill-1", []impl.BillLine{{LineKey: "A", Description: "fee", Amount: 130}})
	if second.Version != 2 || second.Total != 130 {
		t.Fatalf("second version = %+v want version 2 total 130", second)
	}
	latest, ok := b.LatestBill("bill-1")
	if !ok || latest.Version != 2 || latest.Total != 130 {
		t.Fatalf("latest = %+v ok=%v", latest, ok)
	}
	first, ok := b.BillAt("bill-1", 1)
	if !ok || first.Total != 100 || first.Version != 1 {
		t.Fatalf("first = %+v ok=%v want total 100", first, ok)
	}
}

func TestBillLookupUnknown(t *testing.T) {
	b := impl.NewDeltaBillBook()
	if _, ok := b.BillAt("missing", 1); ok {
		t.Fatalf("BillAt(missing) reported present")
	}
	if _, ok := b.LatestBill("missing"); ok {
		t.Fatalf("LatestBill(missing) reported present")
	}
	mustRecord(t, b, "bill-1", []impl.BillLine{{LineKey: "A", Description: "fee", Amount: 10}})
	if _, ok := b.BillAt("bill-1", 2); ok {
		t.Fatalf("BillAt(bill-1,2) reported present")
	}
}

func TestCompareVersionsReportsChangedAddedRemoved(t *testing.T) {
	b := impl.NewDeltaBillBook()
	mustRecord(t, b, "bill-1", []impl.BillLine{
		{LineKey: "A", Description: "alpha", Amount: 100},
		{LineKey: "B", Description: "beta", Amount: 200},
		{LineKey: "C", Description: "gamma", Amount: 300},
	})
	mustRecord(t, b, "bill-1", []impl.BillLine{
		{LineKey: "A", Description: "alpha", Amount: 150},
		{LineKey: "C", Description: "gamma", Amount: 300},
		{LineKey: "D", Description: "delta", Amount: 400},
	})
	lines, err := b.CompareVersions("bill-1", 1, 2)
	if err != nil {
		t.Fatalf("CompareVersions failed: %v", err)
	}
	if len(lines) != 3 {
		t.Fatalf("delta lines = %d want 3: %+v", len(lines), lines)
	}
	want := []struct {
		key       string
		kind      string
		oldAmount int64
		newAmount int64
	}{
		{"A", impl.DeltaKindChanged, 100, 150},
		{"B", impl.DeltaKindRemoved, 200, 0},
		{"D", impl.DeltaKindAdded, 0, 400},
	}
	for i, w := range want {
		got := lines[i]
		if got.LineKey != w.key || got.Kind != w.kind || got.OldAmount != w.oldAmount || got.NewAmount != w.newAmount {
			t.Fatalf("line %d = %+v want key=%s kind=%s old=%d new=%d", i, got, w.key, w.kind, w.oldAmount, w.newAmount)
		}
		if got.ReasonCode != "" {
			t.Fatalf("line %d reason = %q want empty", i, got.ReasonCode)
		}
	}
}

func TestCompareVersionsRejectsBadVersions(t *testing.T) {
	b := impl.NewDeltaBillBook()
	mustRecord(t, b, "bill-1", []impl.BillLine{{LineKey: "A", Description: "fee", Amount: 100}})
	if _, err := b.CompareVersions("missing", 1, 2); !errors.Is(err, impl.ErrBillNotFound) {
		t.Fatalf("unknown bill error = %v want ErrBillNotFound", err)
	}
	if _, err := b.CompareVersions("bill-1", 1, 9); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("unknown target version error = %v want ErrVersionNotFound", err)
	}
	if _, err := b.CompareVersions("bill-1", 0, 1); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("zero base version error = %v want ErrVersionNotFound", err)
	}
	if _, err := b.CompareVersions("bill-1", 1, 1); !errors.Is(err, impl.ErrNoChanges) {
		t.Fatalf("same version error = %v want ErrNoChanges", err)
	}
	mustRecord(t, b, "bill-1", []impl.BillLine{{LineKey: "A", Description: "fee", Amount: 100}})
	if _, err := b.CompareVersions("bill-1", 1, 2); !errors.Is(err, impl.ErrNoChanges) {
		t.Fatalf("identical content error = %v want ErrNoChanges", err)
	}
}

func TestDraftDeltaReferencesBaseVersion(t *testing.T) {
	b := impl.NewDeltaBillBook()
	mustRecord(t, b, "bill-1", []impl.BillLine{
		{LineKey: "A", Description: "alpha", Amount: 100},
		{LineKey: "B", Description: "beta", Amount: 200},
	})
	mustRecord(t, b, "bill-1", []impl.BillLine{
		{LineKey: "A", Description: "alpha", Amount: 150},
		{LineKey: "B", Description: "beta", Amount: 200},
		{LineKey: "D", Description: "delta", Amount: 400},
	})
	delta := mustDraft(t, b, "bill-1")
	if delta.DeltaID == "" || delta.BillID != "bill-1" || delta.BaseVersion != 1 {
		t.Fatalf("draft = %+v want base version 1", delta)
	}
	if delta.State != impl.DeltaStateDraft {
		t.Fatalf("draft state = %q want draft", delta.State)
	}
	if len(delta.Lines) != 2 {
		t.Fatalf("draft lines = %d want 2: %+v", len(delta.Lines), delta.Lines)
	}
	if delta.Lines[0].LineKey != "A" || delta.Lines[1].LineKey != "D" {
		t.Fatalf("draft keys = %+v want A then D", delta.Lines)
	}
	if got := b.RemainingRedraws("bill-1"); got != impl.DefaultRedrawLimit-1 {
		t.Fatalf("remaining redraws = %d want %d", got, impl.DefaultRedrawLimit-1)
	}
	original, _ := b.BillAt("bill-1", 1)
	if original.Total != 300 {
		t.Fatalf("original total = %d want 300", original.Total)
	}
}

func TestDraftDeltaRequiresTwoVersions(t *testing.T) {
	b := impl.NewDeltaBillBook()
	mustRecord(t, b, "bill-1", []impl.BillLine{{LineKey: "A", Description: "fee", Amount: 100}})
	if _, err := b.DraftDelta("bill-1"); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("single version error = %v want ErrVersionNotFound", err)
	}
	if got := b.RemainingRedraws("bill-1"); got != impl.DefaultRedrawLimit {
		t.Fatalf("remaining redraws = %d want %d untouched", got, impl.DefaultRedrawLimit)
	}
}

func TestDraftDeltaHonorsRedrawLimit(t *testing.T) {
	b := impl.NewDeltaBillBook()
	mustRecord(t, b, "bill-1", []impl.BillLine{{LineKey: "A", Description: "fee", Amount: 100}})
	mustRecord(t, b, "bill-1", []impl.BillLine{{LineKey: "A", Description: "fee", Amount: 120}})
	if err := b.SetRedrawLimit("bill-1", 1); err != nil {
		t.Fatalf("SetRedrawLimit(1) failed: %v", err)
	}
	if got := b.RemainingRedraws("bill-1"); got != 1 {
		t.Fatalf("remaining = %d want 1", got)
	}
	mustDraft(t, b, "bill-1")
	if got := b.RemainingRedraws("bill-1"); got != 0 {
		t.Fatalf("remaining after draft = %d want 0", got)
	}
	if _, err := b.DraftDelta("bill-1"); !errors.Is(err, impl.ErrRedrawLimit) {
		t.Fatalf("second draft error = %v want ErrRedrawLimit", err)
	}
	if err := b.SetRedrawLimit("bill-1", -1); !errors.Is(err, impl.ErrInvalidRedrawLimit) {
		t.Fatalf("negative limit error = %v want ErrInvalidRedrawLimit", err)
	}
	if err := b.SetRedrawLimit("missing", 2); !errors.Is(err, impl.ErrBillNotFound) {
		t.Fatalf("unknown bill limit error = %v want ErrBillNotFound", err)
	}
}

func TestAttachReasonChecksLineAndDelta(t *testing.T) {
	b := impl.NewDeltaBillBook()
	mustRecord(t, b, "bill-1", []impl.BillLine{{LineKey: "A", Description: "fee", Amount: 100}})
	mustRecord(t, b, "bill-1", []impl.BillLine{{LineKey: "A", Description: "fee", Amount: 150}})
	delta := mustDraft(t, b, "bill-1")
	if err := b.AttachReason(delta.DeltaID, "A", "invoice correction"); err != nil {
		t.Fatalf("AttachReason failed: %v", err)
	}
	stored, ok := b.Delta(delta.DeltaID)
	if !ok || len(stored.Lines) != 1 || stored.Lines[0].ReasonCode != "invoice correction" {
		t.Fatalf("stored delta = %+v ok=%v", stored, ok)
	}
	if err := b.AttachReason(delta.DeltaID, "Z", "why"); !errors.Is(err, impl.ErrDeltaLineNotFound) {
		t.Fatalf("unknown line error = %v want ErrDeltaLineNotFound", err)
	}
	if err := b.AttachReason(delta.DeltaID, "A", "  "); !errors.Is(err, impl.ErrInvalidReason) {
		t.Fatalf("blank reason error = %v want ErrInvalidReason", err)
	}
	if err := b.AttachReason("missing", "A", "why"); !errors.Is(err, impl.ErrDeltaNotFound) {
		t.Fatalf("unknown delta error = %v want ErrDeltaNotFound", err)
	}
	attachAllReasons(t, b, delta, "invoice correction")
	if _, err := b.SendDelta(delta.DeltaID); err != nil {
		t.Fatalf("SendDelta failed: %v", err)
	}
	if err := b.AttachReason(delta.DeltaID, "A", "late"); !errors.Is(err, impl.ErrDeltaState) {
		t.Fatalf("attach after send error = %v want ErrDeltaState", err)
	}
}

func TestSendDeltaRequiresAllReasons(t *testing.T) {
	b := impl.NewDeltaBillBook()
	mustRecord(t, b, "bill-1", []impl.BillLine{
		{LineKey: "A", Description: "alpha", Amount: 100},
		{LineKey: "B", Description: "beta", Amount: 200},
	})
	mustRecord(t, b, "bill-1", []impl.BillLine{
		{LineKey: "A", Description: "alpha", Amount: 150},
		{LineKey: "B", Description: "beta", Amount: 250},
	})
	delta := mustDraft(t, b, "bill-1")
	if err := b.AttachReason(delta.DeltaID, "A", "rate change"); err != nil {
		t.Fatalf("AttachReason A failed: %v", err)
	}
	if _, err := b.SendDelta(delta.DeltaID); !errors.Is(err, impl.ErrMissingReason) {
		t.Fatalf("missing reason error = %v want ErrMissingReason", err)
	}
	if err := b.AttachReason(delta.DeltaID, "B", "usage change"); err != nil {
		t.Fatalf("AttachReason B failed: %v", err)
	}
	sent := mustSend(t, b, delta.DeltaID)
	if sent.State != impl.DeltaStateSent {
		t.Fatalf("sent state = %q want sent", sent.State)
	}
	if _, err := b.SendDelta(delta.DeltaID); !errors.Is(err, impl.ErrDeltaState) {
		t.Fatalf("second send error = %v want ErrDeltaState", err)
	}
}

func TestConfirmDeltaMarksOriginalAdjusted(t *testing.T) {
	b := impl.NewDeltaBillBook()
	mustRecord(t, b, "bill-1", []impl.BillLine{{LineKey: "A", Description: "fee", Amount: 100}})
	mustRecord(t, b, "bill-1", []impl.BillLine{{LineKey: "A", Description: "fee", Amount: 120}})
	delta := mustDraft(t, b, "bill-1")
	attachAllReasons(t, b, delta, "recalculation")
	confirmed := mustSend(t, b, delta.DeltaID)
	if confirmed.State != impl.DeltaStateSent {
		t.Fatalf("sent state = %q", confirmed.State)
	}
	done, err := b.ConfirmDelta(delta.DeltaID)
	if err != nil {
		t.Fatalf("ConfirmDelta failed: %v", err)
	}
	if done.State != impl.DeltaStateConfirmed {
		t.Fatalf("confirmed state = %q want confirmed", done.State)
	}
	original, ok := b.BillAt("bill-1", 1)
	if !ok || original.State != impl.BillStateAdjusted {
		t.Fatalf("original = %+v ok=%v want adjusted", original, ok)
	}
}

func TestRejectDeltaMarksRejected(t *testing.T) {
	b := impl.NewDeltaBillBook()
	mustRecord(t, b, "bill-1", []impl.BillLine{{LineKey: "A", Description: "fee", Amount: 100}})
	mustRecord(t, b, "bill-1", []impl.BillLine{{LineKey: "A", Description: "fee", Amount: 120}})
	delta := mustDraft(t, b, "bill-1")
	attachAllReasons(t, b, delta, "recalculation")
	mustSend(t, b, delta.DeltaID)
	rejected, err := b.RejectDelta(delta.DeltaID)
	if err != nil {
		t.Fatalf("RejectDelta failed: %v", err)
	}
	if rejected.State != impl.DeltaStateRejected {
		t.Fatalf("rejected state = %q want rejected", rejected.State)
	}
	if _, err := b.ConfirmDelta(delta.DeltaID); !errors.Is(err, impl.ErrDeltaState) {
		t.Fatalf("confirm after reject error = %v want ErrDeltaState", err)
	}
}

func TestUnknownDeltaErrors(t *testing.T) {
	b := impl.NewDeltaBillBook()
	mustRecord(t, b, "bill-1", []impl.BillLine{{LineKey: "A", Description: "fee", Amount: 100}})
	if err := b.AttachReason("missing", "A", "why"); !errors.Is(err, impl.ErrDeltaNotFound) {
		t.Fatalf("attach unknown error = %v want ErrDeltaNotFound", err)
	}
	if _, err := b.SendDelta("missing"); !errors.Is(err, impl.ErrDeltaNotFound) {
		t.Fatalf("send unknown error = %v want ErrDeltaNotFound", err)
	}
	if _, err := b.ConfirmDelta("missing"); !errors.Is(err, impl.ErrDeltaNotFound) {
		t.Fatalf("confirm unknown error = %v want ErrDeltaNotFound", err)
	}
	if _, err := b.RejectDelta("missing"); !errors.Is(err, impl.ErrDeltaNotFound) {
		t.Fatalf("reject unknown error = %v want ErrDeltaNotFound", err)
	}
	if _, ok := b.Delta("missing"); ok {
		t.Fatalf("Delta(missing) reported present")
	}
	if got := b.Deltas("bill-1"); len(got) != 0 {
		t.Fatalf("deltas = %+v want empty", got)
	}
}

func TestOriginalVersionStaysReadOnlyAfterSend(t *testing.T) {
	b := impl.NewDeltaBillBook()
	mustRecord(t, b, "bill-1", []impl.BillLine{{LineKey: "A", Description: "fee", Amount: 100}})
	mustRecord(t, b, "bill-1", []impl.BillLine{{LineKey: "A", Description: "fee", Amount: 130}})
	delta := mustDraft(t, b, "bill-1")
	attachAllReasons(t, b, delta, "recalculation")
	mustSend(t, b, delta.DeltaID)
	original, ok := b.BillAt("bill-1", 1)
	if !ok || original.Total != 100 || len(original.Lines) != 1 || original.Lines[0].Amount != 100 {
		t.Fatalf("original = %+v ok=%v want amount 100", original, ok)
	}
	if original.State != impl.BillStateSent {
		t.Fatalf("original state = %q want sent before confirmation", original.State)
	}
	latest, _ := b.LatestBill("bill-1")
	if latest.Total != 130 {
		t.Fatalf("latest total = %d want 130", latest.Total)
	}
}
