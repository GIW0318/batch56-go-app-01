// Command acceptance runs the audit-chain acceptance scenarios required by
// the task brief: a 300-entry shuffled append with zero breaks, a duplicate
// sequence write, and an unfillable gap with its break range and head digest.
// It also exercises pending overflow conversion and snapshot/restore parity.
package main

import (
	"errors"
	"fmt"
	"math/rand"
	"os"
	"reflect"
	"strings"

	task "gsb/batch56-go-app-audit-01"
)

type report struct {
	failures []string
}

func (r *report) check(ok bool, format string, args ...any) {
	if ok {
		fmt.Printf("  [PASS] %s\n", fmt.Sprintf(format, args...))
		return
	}
	msg := fmt.Sprintf(format, args...)
	r.failures = append(r.failures, msg)
	fmt.Printf("  [FAIL] %s\n", msg)
}

func mustAppend(r *report, a *task.AuditChainSplicer, tenant string, seq int64, digest, prev, payload string) task.AuditEntry {
	entry, err := a.Append(tenant, seq, digest, prev, payload)
	if err != nil {
		r.check(false, "Append(%s, seq=%d, digest=%s) unexpected error: %v", tenant, seq, digest, err)
		return task.AuditEntry{}
	}
	return entry
}

func main() {
	r := &report{}
	fmt.Println("============================================================")
	fmt.Println(" AuditChainSplicer acceptance demo  module=gsb/batch56-go-app-audit-01")
	fmt.Println("============================================================")

	scenarioShuffled300(r)
	scenarioDuplicateSeq(r)
	scenarioGapBreak(r)
	scenarioFillGap(r)
	scenarioOverflowAndSnapshot(r)

	fmt.Println("============================================================")
	if len(r.failures) == 0 {
		fmt.Println(" ALL ACCEPTANCE CHECKS PASSED: 300 shuffled zero-break / duplicate kept / gap break+head / bound+快照一致")
		fmt.Println("============================================================")
		os.Exit(0)
	}
	fmt.Printf(" acceptance failures: %d\n", len(r.failures))
	for _, f := range r.failures {
		fmt.Printf("   - %s\n", f)
	}
	fmt.Println("============================================================")
	os.Exit(1)
}

// scenarioShuffled300 is the headline acceptance: 300 entries of one
// continuous hash chain arrive in a fixed shuffled order; one AttachPending
// drains every hanging level and VerifyRange(1,300) reports 300 ordinary
// entries and zero breaks.
func scenarioShuffled300(r *report) {
	const n = int64(300)
	tenant := "tenant-300-shuffle"
	fmt.Printf("\n[Scenario 1] %d shuffled appends -> range verification (want breaks=0, count=300)\n", n)

	a := task.NewAuditChainSplicer(1024)
	digestOf := func(seq int64) string { return fmt.Sprintf("d%03d", seq) }

	rng := rand.New(rand.NewSource(20261203))
	order := rng.Perm(int(n))
	preview := make([]int64, 12)
	for i := 0; i < len(preview); i++ {
		preview[i] = int64(order[i]) + 1
	}
	fmt.Printf("  fixed shuffle seed=20261203, first 12 arrival seqs: %v ...\n", preview)

	direct, pendingAtArrival := 0, 0
	for _, idx := range order {
		seq := int64(idx) + 1
		prev := ""
		if seq > 1 {
			prev = digestOf(seq - 1)
		}
		entry := mustAppend(r, a, tenant, seq, digestOf(seq), prev, fmt.Sprintf("audit-row-seq-%03d", seq))
		switch entry.State {
		case task.StateAppended:
			direct++
		case task.StatePending:
			pendingAtArrival++
		}
	}
	fmt.Printf("  arrivals: total=%d direct-on-chain=%d into-pending=%d\n", n, direct, pendingAtArrival)

	spliced, err := a.AttachPending(tenant)
	r.check(err == nil, "AttachPending after shuffle returned error: %v", err)
	fmt.Printf("  AttachPending spliced in one call: %d entries (multi-level)\n", spliced)

	report, err := a.VerifyRange(tenant, 1, n)
	r.check(err == nil, "VerifyRange(1,300) returned error: %v", err)
	head, headErr := a.Head(tenant)
	r.check(headErr == nil, "Head returned error: %v", headErr)
	pendingLeft := len(a.ListPending(tenant))

	fmt.Printf("  VerifyRange(%s, 1, %d): Count=%d want=%d Breaks=%d FirstDigest=%s LastDigest=%s Head=%s pendingLeft=%d\n",
		tenant, n, report.Count, n, len(report.Breaks), report.FirstDigest, report.LastDigest, head, pendingLeft)

	r.check(spliced == pendingAtArrival, "spliced %d must equal pending arrivals %d", spliced, pendingAtArrival)
	r.check(report.Count == int(n), "range count = %d, want 300", report.Count)
	r.check(len(report.Breaks) == 0, "breaks after shuffle splice = %d, want 0", len(report.Breaks))
	r.check(report.FirstDigest == digestOf(1), "first digest = %s, want %s", report.FirstDigest, digestOf(1))
	r.check(report.LastDigest == digestOf(n), "last digest = %s, want %s", report.LastDigest, digestOf(n))
	r.check(head == digestOf(n), "head = %s, want %s", head, digestOf(n))
	r.check(pendingLeft == 0, "pending left after splice = %d, want 0", pendingLeft)

	sub, err := a.VerifyRange(tenant, 101, 200)
	r.check(err == nil && sub.Count == 100 && len(sub.Breaks) == 0,
		"sub-range VerifyRange(101,200): Count=%d Breaks=%d err=%v, want 100/0", sub.Count, len(sub.Breaks), err)
}

// scenarioDuplicateSeq proves same-tenant+same-seq writes always return the
// first stored entry, including across two batches, without second counting.
func scenarioDuplicateSeq(r *report) {
	tenant := "tenant-duplicate"
	fmt.Println("\n[Scenario 2] duplicate seq writes (incl. across batches) -> first entry kept")

	a := task.NewAuditChainSplicer(8)
	first1 := mustAppend(r, a, tenant, 1, "d1", "", "customer-service-change-A001")
	first2 := mustAppend(r, a, tenant, 2, "d2", "d1", "finance-payment-B002")

	batch1, err := a.AppendBatch(tenant, []task.EntryInput{
		{Seq: 3, Digest: "d3", PrevDigest: "d2", Payload: "batch1-original-seq3"},
	})
	r.check(err == nil && len(batch1) == 1, "first AppendBatch(seq3) failed: %v", err)
	first3 := batch1[0]

	dup1, err := a.Append(tenant, 1, "d1-tampered", "d2", "tampered-digest-and-payload")
	r.check(err == nil, "duplicate seq1 must return original, got error: %v", err)
	fmt.Printf("  first  seq1: Digest=%s Payload=%q State=%s\n", first1.Digest, first1.Payload, first1.State)
	fmt.Printf("  dup    seq1: Digest=%s Payload=%q State=%s (arrived digest=d1-tampered)\n", dup1.Digest, dup1.Payload, dup1.State)
	r.check(dup1.Digest == first1.Digest && dup1.Payload == first1.Payload,
		"duplicate seq1 not original: got(%s,%q) want(%s,%q)", dup1.Digest, dup1.Payload, first1.Digest, first1.Payload)

	dupBatch, err := a.AppendBatch(tenant, []task.EntryInput{
		{Seq: 2, Digest: "d2-batch-rewrite", PrevDigest: "d1", Payload: "batch2-rewrite-seq2"},
		{Seq: 3, Digest: "d3-batch-rewrite", PrevDigest: "d2", Payload: "batch2-rewrite-seq3"},
	})
	r.check(err == nil && len(dupBatch) == 2, "cross-batch duplicate AppendBatch failed: %v", err)
	if len(dupBatch) == 2 {
		fmt.Printf("  cross-batch dup seq2: Digest=%s Payload=%q (first was d2 / %q)\n", dupBatch[0].Digest, dupBatch[0].Payload, first2.Payload)
		fmt.Printf("  cross-batch dup seq3: Digest=%s Payload=%q (batch1 was d3 / %q)\n", dupBatch[1].Digest, dupBatch[1].Payload, first3.Payload)
		r.check(dupBatch[0].Digest == first2.Digest && dupBatch[0].Payload == first2.Payload, "cross-batch dup seq2 rewrote original")
		r.check(dupBatch[1].Digest == first3.Digest && dupBatch[1].Payload == first3.Payload, "cross-batch dup seq3 rewrote batch1 entry")
	}

	report, err := a.VerifyRange(tenant, 1, 3)
	r.check(err == nil, "duplicate scenario VerifyRange failed: %v", err)
	head, _ := a.Head(tenant)
	fmt.Printf("  VerifyRange(%s,1,3): Count=%d want=3 Breaks=%d FirstDigest=%s LastDigest=%s Head=%s pending=%d\n",
		tenant, report.Count, len(report.Breaks), report.FirstDigest, report.LastDigest, head, len(a.ListPending(tenant)))
	r.check(report.Count == 3, "count after duplicate writes = %d, want 3 (no double count)", report.Count)
	r.check(len(report.Breaks) == 0, "duplicate scenario must have no breaks")
	r.check(head == "d3", "head = %s, want d3 (duplicates never move head)", head)
}

// scenarioGapBreak records an unrecoverable gap with MarkBreak, shows the
// break interval and the head digest, proves late gap arrivals are rejected
// and that post-break entries link through the marker digest.
func scenarioGapBreak(r *report) {
	tenant := "tenant-gap-mark"
	fmt.Println("\n[Scenario 3] unrecoverable gap -> MarkBreak checklist (break range + head digest)")

	a := task.NewAuditChainSplicer(8)
	mustAppend(r, a, tenant, 1, "d1", "", "chain-head-record")
	mustAppend(r, a, tenant, 2, "d2", "d1", "finance-payment-link")

	reason := "three late customer-service records cannot link to d2; seq=3 confirmed missing and unrecoverable"
	marker, err := a.MarkBreak(tenant, 3, 3, reason)
	r.check(err == nil, "MarkBreak(3,3) failed: %v", err)
	headAfterMarker, headErr := a.Head(tenant)
	r.check(headErr == nil, "Head after MarkBreak failed: %v", headErr)

	fmt.Printf("  break marker: Seq=%d State=%s\n", marker.Seq, marker.State)
	fmt.Printf("  break range : FromSeq=3 ToSeq=3 reason=%q\n", reason)
	fmt.Printf("  marker digest (head right after MarkBreak): %s\n", marker.Digest)
	fmt.Printf("  Head() after MarkBreak                    : %s  match=%v\n", headAfterMarker, headAfterMarker == marker.Digest)
	r.check(marker.State == task.StateBreak && marker.Digest != "", "marker state/digest invalid: %+v", marker)
	r.check(headAfterMarker == marker.Digest, "head did not advance to marker digest")

	late, lateErr := a.Append(tenant, 3, "late-d3-retry", "d2", "one of the late records re-arriving")
	r.check(errors.Is(lateErr, task.ErrSeqBehindBreak),
		"post-break gap seq must be rejected with ErrSeqBehindBreak, entry=%+v err=%v", late, lateErr)
	fmt.Printf("  late seq=3 re-arrival after break -> rejected: %v\n", lateErr)

	after := mustAppend(r, a, tenant, 4, "d4", marker.Digest, "new record after break")
	r.check(after.State == task.StateAppended, "seq4 linking to marker must append directly, state=%s", after.State)
	headFinal, _ := a.Head(tenant)

	report, err := a.VerifyRange(tenant, 1, 4)
	r.check(err == nil, "gap scenario VerifyRange failed: %v", err)
	fmt.Printf("  VerifyRange(%s,1,4) checklist:\n", tenant)
	fmt.Printf("    ordinary Count=%d (seqs 1,2,4; marker is not ordinary)\n", report.Count)
	fmt.Printf("    Breaks=%+v\n", report.Breaks)
	fmt.Printf("    FirstDigest=%s LastDigest=%s\n", report.FirstDigest, report.LastDigest)
	fmt.Printf("    final Head=%s (marker digest=%s)\n", headFinal, marker.Digest)

	r.check(report.Count == 3, "ordinary count in gap range = %d, want 3", report.Count)
	r.check(len(report.Breaks) == 1 && report.Breaks[0].FromSeq == 3 && report.Breaks[0].ToSeq == 3,
		"break list = %+v, want [{3 3}]", report.Breaks)
	r.check(report.FirstDigest == "d1" && report.LastDigest == "d4", "range digests = %s..%s, want d1..d4", report.FirstDigest, report.LastDigest)
	r.check(headFinal == "d4", "head after continuation = %s, want d4", headFinal)
}

// scenarioFillGap covers a multi-position interval in one registration.
func scenarioFillGap(r *report) {
	tenant := "tenant-gap-fill"
	fmt.Println("\n[Scenario 3b] FillGap registers interval 3..5 in one call")

	a := task.NewAuditChainSplicer(8)
	mustAppend(r, a, tenant, 1, "d1", "", "chain-head")
	mustAppend(r, a, tenant, 2, "d2", "d1", "linked")
	covered, err := a.FillGap(tenant, 3, 5)
	r.check(err == nil && covered == 3, "FillGap(3,5) = (%d,%v), want (3,nil)", covered, err)

	head, _ := a.Head(tenant)
	report, err := a.VerifyRange(tenant, 1, 5)
	r.check(err == nil, "FillGap VerifyRange failed: %v", err)
	fmt.Printf("  FillGap covered positions=%d; Head(marker)=%s\n", covered, head)
	fmt.Printf("  VerifyRange(1,5): Count=%d Breaks=%+v First=%s Last=%s\n",
		report.Count, report.Breaks, report.FirstDigest, report.LastDigest)
	r.check(len(report.Breaks) == 1 && report.Breaks[0] == (task.BreakRange{FromSeq: 3, ToSeq: 5}),
		"FillGap breaks = %+v, want {3 5}", report.Breaks)
	r.check(head != "" && head != "d2", "FillGap head must advance to marker digest, got %q", head)

	for _, seq := range []int64{3, 4, 5} {
		_, err := a.Append(tenant, seq, fmt.Sprintf("late-d%d", seq), "d2", "late record inside filled gap")
		r.check(errors.Is(err, task.ErrSeqBehindBreak), "seq=%d after FillGap must be rejected, err=%v", seq, err)
	}
}

// scenarioOverflowAndSnapshot checks oldest-arrival eviction into a break and
// snapshot/restore parity including continuation after restore.
func scenarioOverflowAndSnapshot(r *report) {
	tenant := "tenant-bounds-snapshot"
	fmt.Println("\n[Extra] pending bound=2 overflow -> oldest arrival becomes break; snapshot/restore parity")

	a := task.NewAuditChainSplicer(2)
	mustAppend(r, a, tenant, 10, "d10", "x1", "orphan ten (oldest arrival)")
	mustAppend(r, a, tenant, 20, "d20", "x2", "orphan twenty")
	mustAppend(r, a, tenant, 30, "d30", "x3", "orphan thirty")

	pending := a.ListPending(tenant)
	seqs := make([]int64, 0, len(pending))
	for _, e := range pending {
		seqs = append(seqs, e.Seq)
	}
	reportBefore, err := a.VerifyRange(tenant, 1, 100)
	r.check(err == nil, "overflow VerifyRange failed: %v", err)
	fmt.Printf("  after 3 orphans with bound=2, ListPending seqs(sorted)=%v len=%d\n", seqs, len(pending))
	fmt.Printf("  VerifyRange(1,100) Breaks=%+v (oldest arrival seq=10 converted)\n", reportBefore.Breaks)
	r.check(len(pending) <= 2, "pending length %d exceeds bound 2", len(pending))
	r.check(len(reportBefore.Breaks) == 1 && reportBefore.Breaks[0] == (task.BreakRange{FromSeq: 10, ToSeq: 10}),
		"overflow must convert oldest arrival seq10 to break {10,10}, got %+v", reportBefore.Breaks)

	snapshot, err := a.Snapshot()
	r.check(err == nil && len(snapshot) > 0, "Snapshot failed: %v", err)

	restored := task.NewAuditChainSplicer(2)
	r.check(restored.Restore(snapshot) == nil, "Restore failed")

	headA, _ := a.Head(tenant)
	headB, _ := restored.Head(tenant)
	pendingB := restored.ListPending(tenant)
	reportB, _ := restored.VerifyRange(tenant, 1, 100)
	fmt.Printf("  after restore: head equal=%v; pending DeepEqual=%v; breaks DeepEqual=%v\n",
		headA == headB, reflect.DeepEqual(pending, pendingB), reflect.DeepEqual(reportBefore.Breaks, reportB.Breaks))
	r.check(headA == headB, "restored head mismatch: %q vs %q", headA, headB)
	r.check(reflect.DeepEqual(pending, pendingB), "restored pending area mismatch")
	r.check(reflect.DeepEqual(reportBefore.Breaks, reportB.Breaks), "restored break intervals mismatch")

	// Continue both replicas with the identical arrival; the overflow
	// eviction must then yield identical reports, heads and pending areas.
	mustAppend(r, a, tenant, 40, "d40", "x4", "after-snapshot-continuation")
	mustAppend(r, restored, tenant, 40, "d40", "x4", "after-snapshot-continuation")

	repA, _ := a.VerifyRange(tenant, 1, 100)
	repB2, _ := restored.VerifyRange(tenant, 1, 100)
	headA2, _ := a.Head(tenant)
	headB2, _ := restored.Head(tenant)
	pendA2 := a.ListPending(tenant)
	pendB2 := restored.ListPending(tenant)
	fmt.Printf("  same seq40 continuation after restore: Breaks A=%+v B=%+v\n", repA.Breaks, repB2.Breaks)
	fmt.Printf("  post-continuation head equal=%v (%s); pending DeepEqual=%v\n", headA2 == headB2, headA2, reflect.DeepEqual(pendA2, pendB2))
	r.check(reflect.DeepEqual(repA, repB2), "post-restore continuation reports differ")
	r.check(headA2 == headB2, "post-restore continuation heads differ")
	r.check(reflect.DeepEqual(pendA2, pendB2), "post-restore continuation pending differ")

	r.check(strings.Contains(string(snapshot), "AuditChainSplicer:snapshot"), "snapshot missing magic marker")
}
