package edgecheck

import (
	"errors"
	"fmt"
	"strconv"
	"testing"

	impl "gsb/batch56-go-app-audit-08"
)

func newMerger(maxSegments, maxEntries int) *impl.AuditShardMerger {
	return impl.NewAuditShardMerger(impl.MergePolicy{
		MaxSegmentsPerMerge: maxSegments,
		MaxEntriesPerMerge:  maxEntries,
	})
}

func register(t *testing.T, m *impl.AuditShardMerger, shardID string) {
	t.Helper()
	if err := m.RegisterShard(shardID); err != nil {
		t.Fatalf("RegisterShard(%q): %v", shardID, err)
	}
}

func appendEntry(t *testing.T, m *impl.AuditShardMerger, shardID, subject string, ts int64) impl.AuditEntry {
	t.Helper()
	entry, err := m.AppendEntry(shardID, subject, "payload-"+subject, ts)
	if err != nil {
		t.Fatalf("AppendEntry(%q,%q): %v", shardID, subject, err)
	}
	return entry
}

func seal(t *testing.T, m *impl.AuditShardMerger, shardID string, from, to int) impl.Segment {
	t.Helper()
	segment, err := m.SealSegment(shardID, from, to)
	if err != nil {
		t.Fatalf("SealSegment(%q,%d,%d): %v", shardID, from, to, err)
	}
	return segment
}

func refOf(segment impl.Segment) impl.SegmentRef {
	return impl.SegmentRef{
		ShardID:    segment.ShardID,
		FromSeq:    segment.FromSeq,
		ToSeq:      segment.ToSeq,
		HeadDigest: segment.HeadDigest,
		TailDigest: segment.TailDigest,
	}
}

func subjectOrder(entries []impl.AuditEntry) []string {
	out := make([]string, len(entries))
	for i, entry := range entries {
		out[i] = entry.Subject
	}
	return out
}

func gapSignature(gaps []impl.Gap) []string {
	out := make([]string, len(gaps))
	for i, gap := range gaps {
		out[i] = gap.Kind + ":" + gap.ShardID + ":" +
			strconv.Itoa(gap.FromIngest) + "-" + strconv.Itoa(gap.ToIngest)
	}
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func equalGaps(a, b []impl.Gap) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestEdgeResultIDContentAddressedAndOrderIndependent(t *testing.T) {
	m := newMerger(10, 200)
	register(t, m, "alpha")
	register(t, m, "beta")
	appendEntry(t, m, "alpha", "a1", 100)
	appendEntry(t, m, "beta", "b1", 100)
	appendEntry(t, m, "alpha", "a2", 300)
	segA := seal(t, m, "alpha", 1, 2)
	segB := seal(t, m, "beta", 1, 1)

	reqOrdered := impl.MergeRequest{FromIngest: 1, ToIngest: 3, Segments: []impl.SegmentRef{refOf(segA), refOf(segB)}}
	first, err := m.Merge(reqOrdered)
	if err != nil {
		t.Fatalf("first Merge: %v", err)
	}

	reqReordered := impl.MergeRequest{FromIngest: 1, ToIngest: 3, Segments: []impl.SegmentRef{refOf(segB), refOf(segA)}}
	reordered, err := m.Merge(reqReordered)
	if err != nil {
		t.Fatalf("reordered Merge: %v", err)
	}
	replayed, err := m.ReplayMerge(reqOrdered)
	if err != nil {
		t.Fatalf("ReplayMerge: %v", err)
	}

	if first.ResultID == "" || first.ResultID != reordered.ResultID || first.ResultID != replayed.ResultID {
		t.Fatalf("result ids differ: first=%q reordered=%q replay=%q",
			first.ResultID, reordered.ResultID, replayed.ResultID)
	}
	if got := subjectOrder(first.Entries); len(got) != 3 || got[0] != "a1" || got[1] != "b1" || got[2] != "a2" {
		t.Fatalf("order = %v, want [a1 b1 a2] by ingest", got)
	}
	if got := subjectOrder(reordered.Entries); !equalStrings(got, subjectOrder(first.Entries)) {
		t.Fatalf("reordered order %v differs from %v", got, subjectOrder(first.Entries))
	}

	stored, err := m.Result(first.ResultID)
	if err != nil {
		t.Fatalf("Result: %v", err)
	}
	if stored.ResultID != first.ResultID || len(stored.Entries) != 3 {
		t.Fatalf("stored result = %+v", stored)
	}

	differentTarget, err := m.Merge(impl.MergeRequest{FromIngest: 1, ToIngest: 2, Segments: []impl.SegmentRef{refOf(segA), refOf(segB)}})
	if err != nil {
		t.Fatalf("merge different target: %v", err)
	}
	if differentTarget.ResultID == first.ResultID {
		t.Fatalf("target change must change result id")
	}

	differentSet, err := m.Merge(impl.MergeRequest{FromIngest: 1, ToIngest: 3, Segments: []impl.SegmentRef{refOf(segA)}})
	if err != nil {
		t.Fatalf("merge different set: %v", err)
	}
	if differentSet.ResultID == first.ResultID {
		t.Fatalf("segment set change must change result id")
	}
	if differentSet.Complete {
		t.Fatalf("single-shard merge over two-shard target must be incomplete")
	}
}

func TestEdgeReturnedSlicesAreCopies(t *testing.T) {
	m := newMerger(10, 200)
	register(t, m, "alpha")
	register(t, m, "beta")
	appendEntry(t, m, "alpha", "a1", 100)
	appendEntry(t, m, "beta", "b1", 200)
	segA := seal(t, m, "alpha", 1, 1)
	seal(t, m, "beta", 1, 1)

	req := impl.MergeRequest{FromIngest: 1, ToIngest: 2, Segments: []impl.SegmentRef{refOf(segA)}}
	result, err := m.Merge(req)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}

	result.Entries[0].Subject = "MUTATED-RESULT"
	result.Gaps[0].Kind = "MUTATED-GAP"

	entriesCopy, err := m.ResultEntries(result.ResultID)
	if err != nil {
		t.Fatalf("ResultEntries: %v", err)
	}
	entriesCopy[0].Subject = "MUTATED-COPY"

	gapsCopy, err := m.ListGaps(result.ResultID)
	if err != nil {
		t.Fatalf("ListGaps: %v", err)
	}
	gapsCopy[0].ShardID = "MUTATED-SHARD"

	replayed, err := m.ReplayMerge(req)
	if err != nil {
		t.Fatalf("ReplayMerge: %v", err)
	}
	if replayed.Entries[0].Subject != "a1" {
		t.Fatalf("stored entry mutated through returned slices: %q", replayed.Entries[0].Subject)
	}
	if len(replayed.Gaps) != 1 || replayed.Gaps[0].Kind != impl.GapMissingShard || replayed.Gaps[0].ShardID != "beta" {
		t.Fatalf("stored gaps mutated: %+v", replayed.Gaps)
	}

	freshGaps, _ := m.ListGaps(result.ResultID)
	if freshGaps[0].ShardID != "beta" || freshGaps[0].Kind != "missing_shard" {
		t.Fatalf("ListGaps copy leaked mutation: %+v", freshGaps[0])
	}
}

func TestEdgeReferenceValidation(t *testing.T) {
	m := newMerger(10, 200)
	register(t, m, "alpha")
	appendEntry(t, m, "alpha", "s1", 10)
	appendEntry(t, m, "alpha", "s2", 20)
	segment := seal(t, m, "alpha", 1, 2)
	good := refOf(segment)

	if _, err := m.Merge(impl.MergeRequest{
		FromIngest: 1, ToIngest: 2,
		Segments: []impl.SegmentRef{good, good},
	}); !errors.Is(err, impl.ErrDuplicateSegment) {
		t.Fatalf("duplicate ref error = %v, want ErrDuplicateSegment", err)
	}

	tailTampered := good
	tailTampered.TailDigest = "1111111111111111111111111111111111111111111111111111111111111111"
	if _, err := m.Merge(impl.MergeRequest{
		FromIngest: 1, ToIngest: 2,
		Segments: []impl.SegmentRef{tailTampered},
	}); !errors.Is(err, impl.ErrSegmentDigestMismatch) {
		t.Fatalf("tail tamper error = %v, want ErrSegmentDigestMismatch", err)
	}

	if _, err := m.Merge(impl.MergeRequest{
		FromIngest: 1, ToIngest: 1,
		Segments: []impl.SegmentRef{{ShardID: "ghost", FromSeq: 1, ToSeq: 1}},
	}); !errors.Is(err, impl.ErrUnknownShard) {
		t.Fatalf("unknown shard error = %v, want ErrUnknownShard", err)
	}

	if _, err := m.Merge(impl.MergeRequest{
		FromIngest: 1, ToIngest: 2,
		Segments: []impl.SegmentRef{{
			ShardID: "alpha", FromSeq: 1, ToSeq: 2,
			HeadDigest: good.HeadDigest, TailDigest: good.TailDigest,
		}},
	}); err != nil {
		t.Fatalf("valid single merge failed: %v", err)
	}
}

func TestEdgeSealLifecycleAndCoverage(t *testing.T) {
	m := newMerger(10, 200)
	if _, err := m.SealSegment("ghost", 1, 1); !errors.Is(err, impl.ErrUnknownShard) {
		t.Fatalf("seal ghost = %v, want ErrUnknownShard", err)
	}
	register(t, m, "alpha")
	for i := 1; i <= 3; i++ {
		appendEntry(t, m, "alpha", "s", int64(i*10))
	}
	first := seal(t, m, "alpha", 1, 1)
	again := seal(t, m, "alpha", 1, 1)
	if again.SegmentID != first.SegmentID || again.Count != 1 {
		t.Fatalf("repeat seal did not return original: %+v vs %+v", again, first)
	}
	seal(t, m, "alpha", 2, 2)
	coverage, err := m.GetCoverage("alpha")
	if err != nil || len(coverage) != 1 || coverage[0] != (impl.SeqRange{FromSeq: 1, ToSeq: 2}) {
		t.Fatalf("coverage after adjacent seals = %+v, err=%v", coverage, err)
	}
	if _, err := m.SealSegment("alpha", 1, 2); !errors.Is(err, impl.ErrSegmentOverlap) {
		t.Fatalf("overlap seal = %v, want ErrSegmentOverlap", err)
	}
	if _, err := m.SealSegment("alpha", 2, 3); !errors.Is(err, impl.ErrSegmentOverlap) {
		t.Fatalf("contained overlap seal = %v, want ErrSegmentOverlap", err)
	}
	if _, err := m.SealSegment("alpha", 1, 4); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("out-of-range seal = %v, want ErrInvalidRange", err)
	}
	if _, err := m.SealSegment("alpha", 0, 1); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("zero-based seal = %v, want ErrInvalidRange", err)
	}
}

func TestEdgeGapRunsGroupByIngestInterval(t *testing.T) {
	m := newMerger(10, 200)
	register(t, m, "alpha")
	for i := 1; i <= 5; i++ {
		appendEntry(t, m, "alpha", "s", int64(i*10))
	}
	segOne := seal(t, m, "alpha", 1, 1)
	segThree := seal(t, m, "alpha", 3, 3)

	result, err := m.Merge(impl.MergeRequest{
		FromIngest: 1, ToIngest: 5,
		Segments: []impl.SegmentRef{refOf(segOne), refOf(segThree)},
	})
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if result.Complete {
		t.Fatalf("expected incomplete result")
	}
	want := []impl.Gap{
		{Kind: impl.GapMissingSegment, ShardID: "alpha", FromIngest: 2, ToIngest: 2},
		{Kind: impl.GapMissingSegment, ShardID: "alpha", FromIngest: 4, ToIngest: 5},
	}
	if !equalGaps(result.Gaps, want) {
		t.Fatalf("result gaps = %+v, want %+v", result.Gaps, want)
	}
	stored, err := m.ListGaps(result.ResultID)
	if err != nil {
		t.Fatalf("ListGaps: %v", err)
	}
	if !equalGaps(stored, want) {
		t.Fatalf("ListGaps = %+v, want %+v", stored, want)
	}
	replayed, err := m.ReplayMerge(impl.MergeRequest{
		FromIngest: 1, ToIngest: 5,
		Segments: []impl.SegmentRef{refOf(segThree), refOf(segOne)},
	})
	if err != nil {
		t.Fatalf("replay reordered: %v", err)
	}
	if replayed.ResultID != result.ResultID || !equalGaps(replayed.Gaps, want) {
		t.Fatalf("replay drifted: id=%s gaps=%+v", replayed.ResultID, replayed.Gaps)
	}
}

func TestEdgeExplainOrderSingleShard(t *testing.T) {
	m := newMerger(10, 200)
	register(t, m, "solo")
	appendEntry(t, m, "solo", "x1", 10)
	appendEntry(t, m, "solo", "x2", 20)
	segment := seal(t, m, "solo", 1, 2)
	result, err := m.Merge(impl.MergeRequest{FromIngest: 1, ToIngest: 2, Segments: []impl.SegmentRef{refOf(segment)}})
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	report, err := m.ExplainOrder(result.ResultID)
	if err != nil {
		t.Fatalf("ExplainOrder: %v", err)
	}
	if report.Strategy != impl.OrderStrategyIngestSequence || report.EntryCount != 2 ||
		report.FirstIngest != 1 || report.LastIngest != 2 || report.CrossShard {
		t.Fatalf("report = %+v", report)
	}
	if _, err := m.ExplainOrder("missing"); !errors.Is(err, impl.ErrResultNotFound) {
		t.Fatalf("ExplainOrder missing = %v, want ErrResultNotFound", err)
	}
}

func TestEdgeLimitsBoundaryAndHardStop(t *testing.T) {
	m := newMerger(2, 4)
	register(t, m, "alpha")
	register(t, m, "beta")
	appendEntry(t, m, "alpha", "a1", 10)
	appendEntry(t, m, "alpha", "a2", 20)
	appendEntry(t, m, "beta", "b1", 30)
	appendEntry(t, m, "beta", "b2", 40)
	segA := seal(t, m, "alpha", 1, 2)
	segB := seal(t, m, "beta", 1, 2)
	req := impl.MergeRequest{FromIngest: 1, ToIngest: 4, Segments: []impl.SegmentRef{refOf(segA), refOf(segB)}}
	if _, err := m.Merge(req); err != nil {
		t.Fatalf("at-limit merge should pass: %v", err)
	}

	strictEntries := newMerger(10, 2)
	register(t, strictEntries, "alpha")
	for i := 1; i <= 3; i++ {
		appendEntry(t, strictEntries, "alpha", "s", int64(i))
	}
	three := seal(t, strictEntries, "alpha", 1, 3)
	if _, err := strictEntries.Merge(impl.MergeRequest{
		FromIngest: 1, ToIngest: 3, Segments: []impl.SegmentRef{refOf(three)},
	}); !errors.Is(err, impl.ErrMergeTooLarge) {
		t.Fatalf("entry hard limit error = %v, want ErrMergeTooLarge", err)
	}

	strictSegments := newMerger(1, 100)
	register(t, strictSegments, "alpha")
	register(t, strictSegments, "beta")
	appendEntry(t, strictSegments, "alpha", "a", 1)
	appendEntry(t, strictSegments, "beta", "b", 2)
	onlyA := seal(t, strictSegments, "alpha", 1, 1)
	onlyB := seal(t, strictSegments, "beta", 1, 1)
	if _, err := strictSegments.Merge(impl.MergeRequest{
		FromIngest: 1, ToIngest: 2,
		Segments: []impl.SegmentRef{refOf(onlyA), refOf(onlyB)},
	}); !errors.Is(err, impl.ErrMergeTooLarge) {
		t.Fatalf("segment hard limit error = %v, want ErrMergeTooLarge", err)
	}
}

func TestEdgeHandoverJiaYiBingScenario(t *testing.T) {
	m := newMerger(64, 1024)
	register(t, m, "jia")
	register(t, m, "yi")
	register(t, m, "bing")

	const base int64 = 1700000000
	const tieTS int64 = base + 100
	appendEntry(t, m, "yi", "Y-001", tieTS)
	appendEntry(t, m, "jia", "J-001", tieTS)
	for k := 2; k <= 22; k++ {
		appendEntry(t, m, "jia", fmt.Sprintf("J-%03d", k), base+1000+int64(k)*10)
		appendEntry(t, m, "yi", fmt.Sprintf("Y-%03d", k), base+1005+int64(k)*10)
	}
	for k := 23; k <= 30; k++ {
		appendEntry(t, m, "jia", fmt.Sprintf("J-%03d", k), base+2000+int64(k)*10)
	}
	for k := 1; k <= 8; k++ {
		appendEntry(t, m, "bing", fmt.Sprintf("B-%03d", k), base+3000+int64(k)*10)
	}
	for k := 31; k <= 40; k++ {
		appendEntry(t, m, "jia", fmt.Sprintf("J-%03d", k), base+4000+int64(k)*10)
	}

	segJia := seal(t, m, "jia", 1, 40)
	segYi := seal(t, m, "yi", 1, 22)
	segBing := seal(t, m, "bing", 1, 8)

	req := impl.MergeRequest{
		FromIngest: 1, ToIngest: 60,
		Segments: []impl.SegmentRef{refOf(segJia), refOf(segYi)},
	}
	result, err := m.Merge(req)
	if err != nil {
		t.Fatalf("handover Merge: %v", err)
	}
	if result.Complete {
		t.Fatalf("handover merge must be incomplete (bing missing)")
	}
	if len(result.Entries) != 62 {
		t.Fatalf("actual entry count = %d, want 62 (jia 40 + yi 22)", len(result.Entries))
	}
	wantGaps := []impl.Gap{{Kind: impl.GapMissingShard, ShardID: "bing", FromIngest: 53, ToIngest: 60}}
	if !equalGaps(result.Gaps, wantGaps) {
		t.Fatalf("handover gaps = %+v, want %+v", result.Gaps, wantGaps)
	}
	if result.Entries[0].Subject != "Y-001" || result.Entries[0].IngestSeq != 1 || result.Entries[0].ShardID != "yi" {
		t.Fatalf("first ordered entry = %+v", result.Entries[0])
	}
	if result.Entries[1].Subject != "J-001" || result.Entries[1].IngestSeq != 2 || result.Entries[1].ShardID != "jia" {
		t.Fatalf("second ordered entry = %+v", result.Entries[1])
	}
	if result.Entries[0].Timestamp != result.Entries[1].Timestamp {
		t.Fatalf(" tie pair timestamps differ")
	}
	report, err := m.ExplainOrder(result.ResultID)
	if err != nil {
		t.Fatalf("ExplainOrder: %v", err)
	}
	if report.Strategy != "ingest_sequence" || report.EntryCount != 62 ||
		report.FirstIngest != 1 || report.LastIngest != 70 || !report.CrossShard {
		t.Fatalf("handover report = %+v", report)
	}

	reordered := impl.MergeRequest{
		FromIngest: 1, ToIngest: 60,
		Segments: []impl.SegmentRef{refOf(segYi), refOf(segJia)},
	}
	replay, err := m.ReplayMerge(reordered)
	if err != nil {
		t.Fatalf("replay reordered: %v", err)
	}
	if replay.ResultID != result.ResultID {
		t.Fatalf("replay id %s != merge id %s", replay.ResultID, result.ResultID)
	}
	if !equalStrings(gapSignature(replay.Gaps), gapSignature(result.Gaps)) {
		t.Fatalf("gap drift: %v vs %v", gapSignature(replay.Gaps), gapSignature(result.Gaps))
	}

	full, err := m.Merge(impl.MergeRequest{
		FromIngest: 1, ToIngest: 70,
		Segments: []impl.SegmentRef{refOf(segJia), refOf(segYi), refOf(segBing)},
	})
	if err != nil {
		t.Fatalf("full merge: %v", err)
	}
	if !full.Complete || len(full.Entries) != 70 || len(full.Gaps) != 0 {
		t.Fatalf("full merge = complete %v entries %d gaps %+v", full.Complete, len(full.Entries), full.Gaps)
	}
	if full.ResultID == result.ResultID {
		t.Fatalf("full and partial merges must not share result id")
	}
}
