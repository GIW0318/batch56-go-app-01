package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch56-go-app-audit-01"
)

func newSplicer(t *testing.T, maxPending int) *impl.AuditChainSplicer {
	t.Helper()
	a := impl.NewAuditChainSplicer(maxPending)
	if a == nil {
		t.Fatal("NewAuditChainSplicer returned nil")
	}
	return a
}

func mustAppend(t *testing.T, a *impl.AuditChainSplicer, tenant string, seq int64, digest, prev, payload string) impl.AuditEntry {
	t.Helper()
	entry, err := a.Append(tenant, seq, digest, prev, payload)
	if err != nil {
		t.Fatalf("Append(%q, %d, %q, %q) failed: %v", tenant, seq, digest, prev, err)
	}
	return entry
}

func TestAppendFirstEntrySetsHead(t *testing.T) {
	a := newSplicer(t, 8)
	entry := mustAppend(t, a, "t1", 1, "d1", "", "created")
	if entry.State != impl.StateAppended {
		t.Fatalf("first entry state = %q, want %q", entry.State, impl.StateAppended)
	}
	head, err := a.Head("t1")
	if err != nil {
		t.Fatalf("Head failed: %v", err)
	}
	if head != "d1" {
		t.Fatalf("head = %q, want d1", head)
	}
}

func TestAppendRejectsMissingDigest(t *testing.T) {
	a := newSplicer(t, 8)
	if _, err := a.Append("t1", 1, "", "", "created"); !errors.Is(err, impl.ErrDigestRequired) {
		t.Fatalf("missing digest error = %v, want ErrDigestRequired", err)
	}
}

func TestDuplicateSeqReturnsExistingEntry(t *testing.T) {
	a := newSplicer(t, 8)
	first := mustAppend(t, a, "t1", 1, "d1", "", "created")
	second := mustAppend(t, a, "t1", 1, "d9", "d1", "rewritten")
	if second.Digest != first.Digest {
		t.Fatalf("duplicate seq digest = %q, want the original %q", second.Digest, first.Digest)
	}
	if second.Payload != "created" {
		t.Fatalf("duplicate seq payload = %q, want the original payload", second.Payload)
	}
	report, err := a.VerifyRange("t1", 1, 1)
	if err != nil {
		t.Fatalf("VerifyRange failed: %v", err)
	}
	if report.Count != 1 {
		t.Fatalf("range count = %d, want 1 record after a duplicate write", report.Count)
	}
}

func TestOutOfOrderEntryGoesPending(t *testing.T) {
	a := newSplicer(t, 8)
	entry := mustAppend(t, a, "t1", 2, "d2", "d1", "second")
	if entry.State != impl.StatePending {
		t.Fatalf("entry state = %q, want %q", entry.State, impl.StatePending)
	}
	pending := a.ListPending("t1")
	if len(pending) != 1 || pending[0].Seq != 2 || pending[0].State != impl.StatePending {
		t.Fatalf("pending = %+v, want the hanging seq 2 entry", pending)
	}
}

func TestAttachPendingSplicesInSequenceOrder(t *testing.T) {
	a := newSplicer(t, 8)
	mustAppend(t, a, "t1", 3, "d3", "d2", "third")
	mustAppend(t, a, "t1", 2, "d2", "d1", "second")
	mustAppend(t, a, "t1", 1, "d1", "", "first")

	spliced, err := a.AttachPending("t1")
	if err != nil {
		t.Fatalf("AttachPending failed: %v", err)
	}
	if spliced != 2 {
		t.Fatalf("spliced = %d, want 2", spliced)
	}
	report, err := a.VerifyRange("t1", 1, 3)
	if err != nil {
		t.Fatalf("VerifyRange failed: %v", err)
	}
	if report.Count != 3 {
		t.Fatalf("range count = %d, want 3", report.Count)
	}
	if report.FirstDigest != "d1" || report.LastDigest != "d3" {
		t.Fatalf("range digests = %q..%q, want d1..d3", report.FirstDigest, report.LastDigest)
	}
	if len(a.ListPending("t1")) != 0 {
		t.Fatalf("pending = %d, want empty after splicing", len(a.ListPending("t1")))
	}
}

func TestAppendBatchKeepsArrivalOrder(t *testing.T) {
	a := newSplicer(t, 8)
	inputs := []impl.EntryInput{
		{Seq: 3, Digest: "d3", PrevDigest: "d2", Payload: "third"},
		{Seq: 1, Digest: "d1", PrevDigest: "", Payload: "first"},
		{Seq: 2, Digest: "d2", PrevDigest: "d1", Payload: "second"},
	}
	entries, err := a.AppendBatch("t1", inputs)
	if err != nil {
		t.Fatalf("AppendBatch failed: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("batch results = %d, want 3", len(entries))
	}
	spliced, err := a.AttachPending("t1")
	if err != nil {
		t.Fatalf("AttachPending failed: %v", err)
	}
	if spliced != 2 {
		t.Fatalf("spliced = %d, want 2 pending entries", spliced)
	}
	report, err := a.VerifyRange("t1", 1, 3)
	if err != nil {
		t.Fatalf("VerifyRange failed: %v", err)
	}
	if report.Count != 3 {
		t.Fatalf("range count = %d, want 3", report.Count)
	}
}

func TestVerifyRangeReportsNoBreakForContinuousChain(t *testing.T) {
	a := newSplicer(t, 8)
	prev := ""
	for seq := int64(1); seq <= 5; seq++ {
		digest := "d" + string(rune('0'+seq))
		mustAppend(t, a, "t1", seq, digest, prev, "row")
		prev = digest
	}
	report, err := a.VerifyRange("t1", 1, 5)
	if err != nil {
		t.Fatalf("VerifyRange failed: %v", err)
	}
	if report.Count != 5 {
		t.Fatalf("range count = %d, want 5", report.Count)
	}
	if len(report.Breaks) != 0 {
		t.Fatalf("breaks = %+v, want none", report.Breaks)
	}
	if report.FirstDigest != "d1" || report.LastDigest != "d5" {
		t.Fatalf("range digests = %q..%q, want d1..d5", report.FirstDigest, report.LastDigest)
	}
}

func TestMarkBreakAppendsMarkerAndChainContinues(t *testing.T) {
	a := newSplicer(t, 8)
	mustAppend(t, a, "t1", 1, "d1", "", "first")
	mustAppend(t, a, "t1", 2, "d2", "d1", "second")

	marker, err := a.MarkBreak("t1", 3, 3, "predecessor never arrived")
	if err != nil {
		t.Fatalf("MarkBreak failed: %v", err)
	}
	if marker.State != impl.StateBreak || marker.Digest == "" {
		t.Fatalf("marker = %+v, want a break entry with a digest", marker)
	}
	head, err := a.Head("t1")
	if err != nil {
		t.Fatalf("Head failed: %v", err)
	}
	if head != marker.Digest {
		t.Fatalf("head = %q, want the break marker digest %q", head, marker.Digest)
	}
	mustAppend(t, a, "t1", 4, "d4", marker.Digest, "after break")

	report, err := a.VerifyRange("t1", 1, 4)
	if err != nil {
		t.Fatalf("VerifyRange failed: %v", err)
	}
	if report.Count != 3 {
		t.Fatalf("range count = %d, want 3 ordinary entries around one break", report.Count)
	}
	if len(report.Breaks) != 1 {
		t.Fatalf("breaks = %+v, want exactly one break range", report.Breaks)
	}
	if report.Breaks[0].FromSeq != 3 || report.Breaks[0].ToSeq != 3 {
		t.Fatalf("break range = %+v, want 3..3", report.Breaks[0])
	}
}

func TestMarkBreakRequiresReason(t *testing.T) {
	a := newSplicer(t, 8)
	mustAppend(t, a, "t1", 1, "d1", "", "first")
	if _, err := a.MarkBreak("t1", 2, 2, ""); !errors.Is(err, impl.ErrReasonRequired) {
		t.Fatalf("empty reason error = %v, want ErrReasonRequired", err)
	}
}

func TestFillGapCoversRange(t *testing.T) {
	a := newSplicer(t, 8)
	mustAppend(t, a, "t1", 1, "d1", "", "first")
	mustAppend(t, a, "t1", 2, "d2", "d1", "second")
	covered, err := a.FillGap("t1", 3, 5)
	if err != nil {
		t.Fatalf("FillGap failed: %v", err)
	}
	if covered != 3 {
		t.Fatalf("covered = %d, want 3 sequence positions", covered)
	}
	head, err := a.Head("t1")
	if err != nil {
		t.Fatalf("Head failed: %v", err)
	}
	if head == "" || head == "d2" {
		t.Fatalf("head = %q, want the fill marker digest", head)
	}
	report, err := a.VerifyRange("t1", 1, 5)
	if err != nil {
		t.Fatalf("VerifyRange failed: %v", err)
	}
	if len(report.Breaks) != 1 || report.Breaks[0].FromSeq != 3 || report.Breaks[0].ToSeq != 5 {
		t.Fatalf("breaks = %+v, want one range 3..5", report.Breaks)
	}
}

func TestPendingAreaIsBounded(t *testing.T) {
	a := newSplicer(t, 2)
	mustAppend(t, a, "t1", 10, "d10", "x1", "orphan ten")
	mustAppend(t, a, "t1", 20, "d20", "x2", "orphan twenty")
	mustAppend(t, a, "t1", 30, "d30", "x3", "orphan thirty")

	pending := a.ListPending("t1")
	if len(pending) > 2 {
		t.Fatalf("pending = %d, want at most the configured bound 2", len(pending))
	}
	report, err := a.VerifyRange("t1", 1, 100)
	if err != nil {
		t.Fatalf("VerifyRange failed: %v", err)
	}
	if len(report.Breaks) == 0 {
		t.Fatal("pending overflow did not record a break marker")
	}
}

func TestListPendingSortedBySeq(t *testing.T) {
	a := newSplicer(t, 8)
	mustAppend(t, a, "t1", 9, "d9", "x9", "nine")
	mustAppend(t, a, "t1", 3, "d3", "x3", "three")
	mustAppend(t, a, "t1", 7, "d7", "x7", "seven")
	pending := a.ListPending("t1")
	if len(pending) != 3 {
		t.Fatalf("pending = %d, want 3", len(pending))
	}
	for i := 1; i < len(pending); i++ {
		if pending[i].Seq <= pending[i-1].Seq {
			t.Fatalf("pending not sorted at %d: %d then %d", i, pending[i-1].Seq, pending[i].Seq)
		}
	}
}

func TestVerifyRangeRejectsInvalidRange(t *testing.T) {
	a := newSplicer(t, 8)
	mustAppend(t, a, "t1", 1, "d1", "", "first")
	if _, err := a.VerifyRange("t1", 3, 1); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("reversed range error = %v, want ErrInvalidRange", err)
	}
	if _, err := a.VerifyRange("t1", 0, 1); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("zero-based range error = %v, want ErrInvalidRange", err)
	}
}

func TestHeadRejectsUnknownTenant(t *testing.T) {
	a := newSplicer(t, 8)
	if _, err := a.Head("ghost"); !errors.Is(err, impl.ErrTenantNotFound) {
		t.Fatalf("unknown tenant error = %v, want ErrTenantNotFound", err)
	}
}

func TestSnapshotRestorePreservesChainAndPending(t *testing.T) {
	a := newSplicer(t, 8)
	mustAppend(t, a, "t1", 1, "d1", "", "first")
	mustAppend(t, a, "t1", 2, "d2", "d1", "second")
	mustAppend(t, a, "t1", 5, "d5", "d4", "hanging")

	snapshot, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newSplicer(t, 8)
	if err := restored.Restore(snapshot); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	beforeHead, err := a.Head("t1")
	if err != nil {
		t.Fatalf("Head failed: %v", err)
	}
	afterHead, err := restored.Head("t1")
	if err != nil {
		t.Fatalf("restored Head failed: %v", err)
	}
	if afterHead != beforeHead {
		t.Fatalf("restored head = %q, want %q", afterHead, beforeHead)
	}
	if !reflect.DeepEqual(a.ListPending("t1"), restored.ListPending("t1")) {
		t.Fatalf("pending after restore = %+v, want %+v", restored.ListPending("t1"), a.ListPending("t1"))
	}
}
