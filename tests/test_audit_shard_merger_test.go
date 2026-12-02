package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-audit-08"
)

func newMerger(maxSegments, maxEntries int) *impl.AuditShardMerger {
	return impl.NewAuditShardMerger(impl.MergePolicy{
		MaxSegmentsPerMerge: maxSegments,
		MaxEntriesPerMerge:  maxEntries,
	})
}

func mustShard(t *testing.T, m *impl.AuditShardMerger, shardID string) {
	t.Helper()
	if err := m.RegisterShard(shardID); err != nil {
		t.Fatalf("RegisterShard(%q) failed: %v", shardID, err)
	}
}

func mustEntry(t *testing.T, m *impl.AuditShardMerger, shardID, subject, payload string, ts int64) impl.AuditEntry {
	t.Helper()
	entry, err := m.AppendEntry(shardID, subject, payload, ts)
	if err != nil {
		t.Fatalf("AppendEntry(%q, %q, %q, %d) failed: %v", shardID, subject, payload, ts, err)
	}
	return entry
}

func mustSeal(t *testing.T, m *impl.AuditShardMerger, shardID string, from, to int) impl.Segment {
	t.Helper()
	segment, err := m.SealSegment(shardID, from, to)
	if err != nil {
		t.Fatalf("SealSegment(%q, %d, %d) failed: %v", shardID, from, to, err)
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

func TestRegisterShardRejectsDuplicate(t *testing.T) {
	m := newMerger(10, 100)
	mustShard(t, m, "orders")

	if err := m.RegisterShard("orders"); !errors.Is(err, impl.ErrShardExists) {
		t.Fatalf("duplicate RegisterShard error = %v, want ErrShardExists", err)
	}
	if err := m.RegisterShard(""); !errors.Is(err, impl.ErrInvalidShard) {
		t.Fatalf("empty RegisterShard error = %v, want ErrInvalidShard", err)
	}
}

func TestAppendEntryAssignsSequences(t *testing.T) {
	m := newMerger(10, 100)
	mustShard(t, m, "orders")

	first := mustEntry(t, m, "orders", "order-1", "created", 100)
	second := mustEntry(t, m, "orders", "order-2", "paid", 200)
	if first.Seq != 1 || second.Seq != 2 {
		t.Fatalf("shard sequences = %d, %d, want 1, 2", first.Seq, second.Seq)
	}
	if first.IngestSeq != 1 || second.IngestSeq != 2 {
		t.Fatalf("ingest sequences = %d, %d, want 1, 2", first.IngestSeq, second.IngestSeq)
	}
	if first.Digest == "" || second.Digest == "" || first.Digest == second.Digest {
		t.Fatalf("digests = %q, %q", first.Digest, second.Digest)
	}
	if _, err := m.AppendEntry("ghost", "x", "y", 1); !errors.Is(err, impl.ErrUnknownShard) {
		t.Fatalf("unknown shard error = %v, want ErrUnknownShard", err)
	}
	if _, err := m.AppendEntry("orders", "", "y", 1); !errors.Is(err, impl.ErrInvalidEntry) {
		t.Fatalf("empty subject error = %v, want ErrInvalidEntry", err)
	}
}

func TestListShardsReportsCounts(t *testing.T) {
	m := newMerger(10, 100)
	mustShard(t, m, "alpha")
	mustShard(t, m, "beta")
	mustEntry(t, m, "alpha", "s1", "p1", 10)
	mustEntry(t, m, "alpha", "s2", "p2", 20)
	mustEntry(t, m, "beta", "s3", "p3", 30)
	mustSeal(t, m, "alpha", 1, 1)

	infos := m.ListShards()
	if len(infos) != 2 {
		t.Fatalf("ListShards length = %d, want 2", len(infos))
	}
	if infos[0].ShardID != "alpha" || infos[1].ShardID != "beta" {
		t.Fatalf("shard order = %q, %q", infos[0].ShardID, infos[1].ShardID)
	}
	if infos[0].Entries != 2 || infos[0].FirstSeq != 1 || infos[0].LastSeq != 2 || infos[0].Segments != 1 {
		t.Fatalf("alpha info = %+v", infos[0])
	}
	if infos[1].Entries != 1 || infos[1].Segments != 0 {
		t.Fatalf("beta info = %+v", infos[1])
	}
}

func TestSealSegmentCapturesHeadTail(t *testing.T) {
	m := newMerger(10, 100)
	mustShard(t, m, "alpha")
	first := mustEntry(t, m, "alpha", "s1", "p1", 10)
	mustEntry(t, m, "alpha", "s2", "p2", 20)
	last := mustEntry(t, m, "alpha", "s3", "p3", 30)

	segment := mustSeal(t, m, "alpha", 1, 3)
	if !segment.Sealed || segment.Count != 3 || segment.FromSeq != 1 || segment.ToSeq != 3 {
		t.Fatalf("segment = %+v", segment)
	}
	if segment.HeadDigest != first.Digest || segment.TailDigest != last.Digest {
		t.Fatalf("segment digests = %q, %q, want %q, %q",
			segment.HeadDigest, segment.TailDigest, first.Digest, last.Digest)
	}
	if segment.SegmentID == "" {
		t.Fatalf("segment id is empty")
	}
	if _, err := m.SealSegment("alpha", 1, 4); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("out of range seal error = %v, want ErrInvalidRange", err)
	}
	if _, err := m.SealSegment("alpha", 0, 1); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("zero based seal error = %v, want ErrInvalidRange", err)
	}
}

func TestGetCoverageMergesSealedRanges(t *testing.T) {
	m := newMerger(10, 100)
	mustShard(t, m, "alpha")
	for i := 1; i <= 4; i++ {
		mustEntry(t, m, "alpha", "s", "p", int64(i*10))
	}
	mustSeal(t, m, "alpha", 1, 2)
	mustSeal(t, m, "alpha", 3, 4)

	coverage, err := m.GetCoverage("alpha")
	if err != nil {
		t.Fatalf("GetCoverage failed: %v", err)
	}
	if len(coverage) != 1 || coverage[0].FromSeq != 1 || coverage[0].ToSeq != 4 {
		t.Fatalf("coverage = %+v, want one range 1..4", coverage)
	}
	for i := 5; i <= 7; i++ {
		mustEntry(t, m, "alpha", "s", "p", int64(i*10))
	}
	mustSeal(t, m, "alpha", 6, 7)
	coverage, err = m.GetCoverage("alpha")
	if err != nil {
		t.Fatalf("GetCoverage after second range failed: %v", err)
	}
	if len(coverage) != 2 || coverage[1].FromSeq != 6 || coverage[1].ToSeq != 7 {
		t.Fatalf("coverage = %+v, want ranges 1..4 and 6..7", coverage)
	}
	if _, err := m.GetCoverage("ghost"); !errors.Is(err, impl.ErrUnknownShard) {
		t.Fatalf("unknown shard coverage error = %v, want ErrUnknownShard", err)
	}
}

func TestMergeCompleteResultOrdersByIngest(t *testing.T) {
	m := newMerger(10, 100)
	mustShard(t, m, "alpha")
	mustShard(t, m, "beta")
	mustEntry(t, m, "alpha", "a1", "p", 100)
	mustEntry(t, m, "beta", "b1", "p", 200)
	mustEntry(t, m, "alpha", "a2", "p", 300)
	mustEntry(t, m, "beta", "b2", "p", 400)
	segA := mustSeal(t, m, "alpha", 1, 2)
	segB := mustSeal(t, m, "beta", 1, 2)

	result, err := m.Merge(impl.MergeRequest{
		FromIngest: 1,
		ToIngest:   4,
		Segments:   []impl.SegmentRef{refOf(segA), refOf(segB)},
	})
	if err != nil {
		t.Fatalf("Merge failed: %v", err)
	}
	if !result.Complete || len(result.Gaps) != 0 {
		t.Fatalf("merge = complete %v, gaps %+v", result.Complete, result.Gaps)
	}
	if result.ResultID == "" {
		t.Fatalf("result id is empty")
	}
	wantSubjects := []string{"a1", "b1", "a2", "b2"}
	if len(result.Entries) != len(wantSubjects) {
		t.Fatalf("entry count = %d, want %d", len(result.Entries), len(wantSubjects))
	}
	for i, want := range wantSubjects {
		if result.Entries[i].Subject != want {
			t.Fatalf("entry[%d].Subject = %q, want %q", i, result.Entries[i].Subject, want)
		}
		if result.Entries[i].IngestSeq != i+1 {
			t.Fatalf("entry[%d].IngestSeq = %d, want %d", i, result.Entries[i].IngestSeq, i+1)
		}
	}

	first, err := m.ResultEntries(result.ResultID)
	if err != nil {
		t.Fatalf("ResultEntries failed: %v", err)
	}
	first[0].Payload = "mutated"
	again, err := m.ResultEntries(result.ResultID)
	if err != nil {
		t.Fatalf("second ResultEntries failed: %v", err)
	}
	if again[0].Payload == "mutated" {
		t.Fatalf("stored result was mutated through its copy")
	}
}

func TestMergeRejectsUnsealedSegment(t *testing.T) {
	m := newMerger(10, 100)
	mustShard(t, m, "alpha")
	first := mustEntry(t, m, "alpha", "s1", "p1", 10)
	last := mustEntry(t, m, "alpha", "s2", "p2", 20)

	_, err := m.Merge(impl.MergeRequest{
		FromIngest: 1,
		ToIngest:   2,
		Segments: []impl.SegmentRef{{
			ShardID:    "alpha",
			FromSeq:    1,
			ToSeq:      2,
			HeadDigest: first.Digest,
			TailDigest: last.Digest,
		}},
	})
	if !errors.Is(err, impl.ErrSegmentNotSealed) {
		t.Fatalf("Merge unsealed error = %v, want ErrSegmentNotSealed", err)
	}
}

func TestMergeRejectsTamperedDigest(t *testing.T) {
	m := newMerger(10, 100)
	mustShard(t, m, "alpha")
	mustEntry(t, m, "alpha", "s1", "p1", 10)
	mustEntry(t, m, "alpha", "s2", "p2", 20)
	segment := mustSeal(t, m, "alpha", 1, 2)
	ref := refOf(segment)
	ref.HeadDigest = "0000000000000000000000000000000000000000000000000000000000000000"

	_, err := m.Merge(impl.MergeRequest{FromIngest: 1, ToIngest: 2, Segments: []impl.SegmentRef{ref}})
	if !errors.Is(err, impl.ErrSegmentDigestMismatch) {
		t.Fatalf("Merge tampered error = %v, want ErrSegmentDigestMismatch", err)
	}
}

func TestMergeMarksMissingShard(t *testing.T) {
	m := newMerger(10, 100)
	mustShard(t, m, "alpha")
	mustShard(t, m, "beta")
	mustEntry(t, m, "alpha", "a1", "p", 100)
	mustEntry(t, m, "beta", "b1", "p", 200)
	segA := mustSeal(t, m, "alpha", 1, 1)
	mustSeal(t, m, "beta", 1, 1)

	result, err := m.Merge(impl.MergeRequest{
		FromIngest: 1,
		ToIngest:   2,
		Segments:   []impl.SegmentRef{refOf(segA)},
	})
	if err != nil {
		t.Fatalf("Merge failed: %v", err)
	}
	if result.Complete {
		t.Fatalf("merge reported complete while beta is missing")
	}
	gaps, err := m.ListGaps(result.ResultID)
	if err != nil {
		t.Fatalf("ListGaps failed: %v", err)
	}
	if len(gaps) != 1 {
		t.Fatalf("gaps = %+v, want one gap", gaps)
	}
	if gaps[0].Kind != "missing_shard" || gaps[0].ShardID != "beta" ||
		gaps[0].FromIngest != 2 || gaps[0].ToIngest != 2 {
		t.Fatalf("gap = %+v", gaps[0])
	}
	if len(result.Entries) != 1 || result.Entries[0].Subject != "a1" {
		t.Fatalf("partial entries = %+v", result.Entries)
	}
}

func TestMergeMarksMissingSegment(t *testing.T) {
	m := newMerger(10, 100)
	mustShard(t, m, "alpha")
	for i := 1; i <= 4; i++ {
		mustEntry(t, m, "alpha", "s", "p", int64(i*10))
	}
	early := mustSeal(t, m, "alpha", 1, 2)
	mustSeal(t, m, "alpha", 3, 4)

	result, err := m.Merge(impl.MergeRequest{
		FromIngest: 1,
		ToIngest:   4,
		Segments:   []impl.SegmentRef{refOf(early)},
	})
	if err != nil {
		t.Fatalf("Merge failed: %v", err)
	}
	if result.Complete || len(result.Entries) != 2 {
		t.Fatalf("merge = complete %v, entries %d", result.Complete, len(result.Entries))
	}
	if len(result.Gaps) != 1 {
		t.Fatalf("gaps = %+v, want one gap", result.Gaps)
	}
	gap := result.Gaps[0]
	if gap.Kind != "missing_segment" || gap.ShardID != "alpha" || gap.FromIngest != 3 || gap.ToIngest != 4 {
		t.Fatalf("gap = %+v", gap)
	}
}

func TestMergeEnforcesSegmentLimit(t *testing.T) {
	m := newMerger(1, 100)
	mustShard(t, m, "alpha")
	mustShard(t, m, "beta")
	mustEntry(t, m, "alpha", "a1", "p", 100)
	mustEntry(t, m, "beta", "b1", "p", 200)
	segA := mustSeal(t, m, "alpha", 1, 1)
	segB := mustSeal(t, m, "beta", 1, 1)

	_, err := m.Merge(impl.MergeRequest{
		FromIngest: 1,
		ToIngest:   2,
		Segments:   []impl.SegmentRef{refOf(segA), refOf(segB)},
	})
	if !errors.Is(err, impl.ErrMergeTooLarge) {
		t.Fatalf("Merge segment limit error = %v, want ErrMergeTooLarge", err)
	}
}

func TestMergeEnforcesEntryLimit(t *testing.T) {
	m := newMerger(10, 2)
	mustShard(t, m, "alpha")
	for i := 1; i <= 3; i++ {
		mustEntry(t, m, "alpha", "s", "p", int64(i*10))
	}
	segment := mustSeal(t, m, "alpha", 1, 3)

	_, err := m.Merge(impl.MergeRequest{
		FromIngest: 1,
		ToIngest:   3,
		Segments:   []impl.SegmentRef{refOf(segment)},
	})
	if !errors.Is(err, impl.ErrMergeTooLarge) {
		t.Fatalf("Merge entry limit error = %v, want ErrMergeTooLarge", err)
	}
}

func TestReplayMergeReturnsCompleteCoverage(t *testing.T) {
	m := newMerger(10, 100)
	mustShard(t, m, "alpha")
	mustShard(t, m, "beta")
	mustEntry(t, m, "alpha", "a1", "p", 100)
	mustEntry(t, m, "beta", "b1", "p", 200)
	mustEntry(t, m, "alpha", "a2", "p", 300)
	segA := mustSeal(t, m, "alpha", 1, 2)
	segB := mustSeal(t, m, "beta", 1, 1)
	request := impl.MergeRequest{
		FromIngest: 1,
		ToIngest:   3,
		Segments:   []impl.SegmentRef{refOf(segA), refOf(segB)},
	}
	if _, err := m.Merge(request); err != nil {
		t.Fatalf("first Merge failed: %v", err)
	}
	replayed, err := m.ReplayMerge(request)
	if err != nil {
		t.Fatalf("ReplayMerge failed: %v", err)
	}
	if !replayed.Complete || len(replayed.Gaps) != 0 || len(replayed.Entries) != 3 {
		t.Fatalf("replay = complete %v, gaps %d, entries %d",
			replayed.Complete, len(replayed.Gaps), len(replayed.Entries))
	}
	if replayed.Entries[0].Subject != "a1" || replayed.Entries[2].Subject != "a2" {
		t.Fatalf("replay entries = %+v", replayed.Entries)
	}
}

func TestExplainOrderReportsIngestSequence(t *testing.T) {
	m := newMerger(10, 100)
	mustShard(t, m, "alpha")
	mustShard(t, m, "beta")
	mustEntry(t, m, "alpha", "a1", "p", 100)
	mustEntry(t, m, "beta", "b1", "p", 200)
	mustEntry(t, m, "alpha", "a2", "p", 300)
	segA := mustSeal(t, m, "alpha", 1, 2)
	segB := mustSeal(t, m, "beta", 1, 1)
	result, err := m.Merge(impl.MergeRequest{
		FromIngest: 1,
		ToIngest:   3,
		Segments:   []impl.SegmentRef{refOf(segA), refOf(segB)},
	})
	if err != nil {
		t.Fatalf("Merge failed: %v", err)
	}
	report, err := m.ExplainOrder(result.ResultID)
	if err != nil {
		t.Fatalf("ExplainOrder failed: %v", err)
	}
	if report.Strategy != "ingest_sequence" || report.EntryCount != 3 ||
		report.FirstIngest != 1 || report.LastIngest != 3 || !report.CrossShard {
		t.Fatalf("order report = %+v", report)
	}
}

func TestMergeRejectsUnknownShardRef(t *testing.T) {
	m := newMerger(10, 100)
	mustShard(t, m, "alpha")

	_, err := m.Merge(impl.MergeRequest{
		FromIngest: 1,
		ToIngest:   1,
		Segments: []impl.SegmentRef{{
			ShardID: "ghost",
			FromSeq: 1,
			ToSeq:   1,
		}},
	})
	if !errors.Is(err, impl.ErrUnknownShard) {
		t.Fatalf("unknown shard ref error = %v, want ErrUnknownShard", err)
	}
	if _, err := m.ListGaps("no-such-result"); !errors.Is(err, impl.ErrResultNotFound) {
		t.Fatalf("ListGaps(missing) error = %v, want ErrResultNotFound", err)
	}
}
