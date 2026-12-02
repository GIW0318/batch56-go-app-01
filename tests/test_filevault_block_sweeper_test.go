package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-filevault-08"
)

func newSweeper(maxPerRound int) *impl.FilevaultBlockSweeper {
	return impl.NewFilevaultBlockSweeper(impl.SweepPolicy{MaxBlocksPerRound: maxPerRound})
}

func mustBlock(t *testing.T, s *impl.FilevaultBlockSweeper, blockID string, size int64) impl.Block {
	t.Helper()
	block, err := s.RegisterBlock(blockID, size)
	if err != nil {
		t.Fatalf("RegisterBlock(%q, %d) failed: %v", blockID, size, err)
	}
	return block
}

func mustFile(t *testing.T, s *impl.FilevaultBlockSweeper, fileID string, blockIDs []string) {
	t.Helper()
	if err := s.PutFile(fileID, blockIDs); err != nil {
		t.Fatalf("PutFile(%q, %v) failed: %v", fileID, blockIDs, err)
	}
}

func mustMark(t *testing.T, s *impl.FilevaultBlockSweeper) impl.MarkReport {
	t.Helper()
	report, err := s.MarkRoots()
	if err != nil {
		t.Fatalf("MarkRoots failed: %v", err)
	}
	return report
}

func mustBegin(t *testing.T, s *impl.FilevaultBlockSweeper) int {
	t.Helper()
	epoch, err := s.BeginSweep()
	if err != nil {
		t.Fatalf("BeginSweep failed: %v", err)
	}
	return epoch
}

func mustSweep(t *testing.T, s *impl.FilevaultBlockSweeper, limit int) impl.SweepReport {
	t.Helper()
	report, err := s.Sweep(limit)
	if err != nil {
		t.Fatalf("Sweep(%d) failed: %v", limit, err)
	}
	return report
}

func TestRegisterBlockAndExplain(t *testing.T) {
	s := newSweeper(5)
	block := mustBlock(t, s, "blk-1", 100)
	if block.ID != "blk-1" || block.Size != 100 || block.State != "live" {
		t.Fatalf("block = %+v", block)
	}
	explanation, err := s.ExplainBlock("blk-1")
	if err != nil {
		t.Fatalf("ExplainBlock failed: %v", err)
	}
	if explanation.State != "live" || explanation.Reason != "unreferenced" || explanation.Epoch != 0 {
		t.Fatalf("explanation = %+v", explanation)
	}
	if _, err := s.RegisterBlock("blk-1", 100); !errors.Is(err, impl.ErrBlockExists) {
		t.Fatalf("duplicate block error = %v, want ErrBlockExists", err)
	}
	if _, err := s.RegisterBlock("", 10); !errors.Is(err, impl.ErrInvalidBlock) {
		t.Fatalf("empty block error = %v, want ErrInvalidBlock", err)
	}
	if _, err := s.RegisterBlock("blk-2", -1); !errors.Is(err, impl.ErrInvalidBlock) {
		t.Fatalf("negative size error = %v, want ErrInvalidBlock", err)
	}
}

func TestMarkRootsFromFileMetadata(t *testing.T) {
	s := newSweeper(5)
	mustBlock(t, s, "blk-1", 100)
	mustBlock(t, s, "blk-2", 200)
	mustFile(t, s, "file-1", []string{"blk-1"})

	report := mustMark(t, s)
	if report.MarkedBlocks != 1 || report.MarkedBytes != 100 || report.Roots != 1 {
		t.Fatalf("mark report = %+v", report)
	}
	explanation, err := s.ExplainBlock("blk-1")
	if err != nil {
		t.Fatalf("ExplainBlock failed: %v", err)
	}
	if explanation.Reason != "file:file-1" {
		t.Fatalf("reason = %q, want file:file-1", explanation.Reason)
	}
}

func TestMarkRootsFromVersionMapping(t *testing.T) {
	s := newSweeper(5)
	mustBlock(t, s, "blk-1", 100)
	mustBlock(t, s, "blk-2", 200)
	if err := s.MapVersion("ver-1", []string{"blk-2"}); err != nil {
		t.Fatalf("MapVersion failed: %v", err)
	}

	report := mustMark(t, s)
	if report.MarkedBlocks != 1 || report.MarkedBytes != 200 || report.Roots != 1 {
		t.Fatalf("mark report = %+v", report)
	}
	explanation, err := s.ExplainBlock("blk-2")
	if err != nil {
		t.Fatalf("ExplainBlock failed: %v", err)
	}
	if explanation.Reason != "version:ver-1" {
		t.Fatalf("reason = %q, want version:ver-1", explanation.Reason)
	}
}

func TestMarkRootsFromUploadSession(t *testing.T) {
	s := newSweeper(5)
	mustBlock(t, s, "blk-1", 100)
	mustBlock(t, s, "blk-2", 200)
	if err := s.StartSession("sess-1", []string{"blk-2"}); err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}

	report := mustMark(t, s)
	if report.MarkedBlocks != 1 || report.MarkedBytes != 200 || report.Roots != 1 {
		t.Fatalf("mark report = %+v", report)
	}
	explanation, err := s.ExplainBlock("blk-2")
	if err != nil {
		t.Fatalf("ExplainBlock failed: %v", err)
	}
	if explanation.Reason != "session:sess-1" {
		t.Fatalf("reason = %q, want session:sess-1", explanation.Reason)
	}
}

func TestMarkRootsCountsSharedBlockOnce(t *testing.T) {
	s := newSweeper(5)
	mustBlock(t, s, "blk-1", 100)
	mustFile(t, s, "file-1", []string{"blk-1"})
	if err := s.MapVersion("ver-1", []string{"blk-1"}); err != nil {
		t.Fatalf("MapVersion failed: %v", err)
	}

	report := mustMark(t, s)
	if report.MarkedBlocks != 1 || report.MarkedBytes != 100 || report.Roots != 2 {
		t.Fatalf("mark report = %+v", report)
	}
}

func TestSweepRequiresMarkRootsBeforeBegin(t *testing.T) {
	s := newSweeper(5)
	mustBlock(t, s, "blk-1", 100)

	if _, err := s.BeginSweep(); !errors.Is(err, impl.ErrRootsNotMarked) {
		t.Fatalf("BeginSweep before MarkRoots error = %v, want ErrRootsNotMarked", err)
	}
}

func TestSweepRequiresActiveSweep(t *testing.T) {
	s := newSweeper(5)
	mustBlock(t, s, "blk-1", 100)
	mustMark(t, s)

	if _, err := s.Sweep(1); !errors.Is(err, impl.ErrSweepNotActive) {
		t.Fatalf("Sweep before BeginSweep error = %v, want ErrSweepNotActive", err)
	}
}

func TestSweepReleasesOnlyUnmarkedAndListsOrphans(t *testing.T) {
	s := newSweeper(10)
	mustBlock(t, s, "blk-1", 100)
	mustBlock(t, s, "blk-2", 200)
	mustFile(t, s, "file-1", []string{"blk-1"})
	mustMark(t, s)

	orphans := s.ListOrphans()
	if len(orphans) != 1 || orphans[0].ID != "blk-2" || orphans[0].Size != 200 {
		t.Fatalf("orphans = %+v, want [blk-2]", orphans)
	}
	epoch := mustBegin(t, s)
	report := mustSweep(t, s, 10)
	if report.Epoch != epoch || len(report.Released) != 1 || report.Released[0] != "blk-2" ||
		report.ReleasedBytes != 200 || report.Remaining != 0 || report.AlreadySwept {
		t.Fatalf("sweep report = %+v", report)
	}
	explanation, err := s.ExplainBlock("blk-2")
	if err != nil {
		t.Fatalf("ExplainBlock failed: %v", err)
	}
	if explanation.State != "swept" || explanation.Epoch != epoch {
		t.Fatalf("swept explanation = %+v", explanation)
	}
	if kept, err := s.ExplainBlock("blk-1"); err != nil || kept.State != "live" {
		t.Fatalf("referenced block explanation = %+v, %v", kept, err)
	}
	if left := s.ListOrphans(); len(left) != 0 {
		t.Fatalf("orphans after sweep = %+v, want empty", left)
	}
}

func TestSweepHonorsRoundLimitAndPolicy(t *testing.T) {
	s := newSweeper(5)
	mustBlock(t, s, "blk-1", 1)
	mustBlock(t, s, "blk-2", 2)
	mustBlock(t, s, "blk-3", 3)
	mustMark(t, s)
	mustBegin(t, s)

	first := mustSweep(t, s, 2)
	if len(first.Released) != 2 || first.Released[0] != "blk-1" || first.Released[1] != "blk-2" ||
		first.ReleasedBytes != 3 || first.Remaining != 1 {
		t.Fatalf("first round = %+v", first)
	}
	if _, err := s.Sweep(6); !errors.Is(err, impl.ErrInvalidLimit) {
		t.Fatalf("over policy limit error = %v, want ErrInvalidLimit", err)
	}
	if _, err := s.Sweep(0); !errors.Is(err, impl.ErrInvalidLimit) {
		t.Fatalf("zero limit error = %v, want ErrInvalidLimit", err)
	}
	second := mustSweep(t, s, 5)
	if len(second.Released) != 1 || second.Released[0] != "blk-3" || second.Remaining != 0 {
		t.Fatalf("second round = %+v", second)
	}
}

func TestSweepSameEpochDoesNotReleaseTwice(t *testing.T) {
	s := newSweeper(10)
	mustBlock(t, s, "blk-1", 100)
	mustBlock(t, s, "blk-2", 200)
	mustMark(t, s)
	epoch := mustBegin(t, s)

	first := mustSweep(t, s, 10)
	if len(first.Released) != 2 || first.ReleasedBytes != 300 {
		t.Fatalf("first sweep = %+v", first)
	}
	again := mustSweep(t, s, 10)
	if len(again.Released) != 0 || again.ReleasedBytes != 0 || again.Remaining != 0 ||
		!again.AlreadySwept || again.Epoch != epoch {
		t.Fatalf("repeated sweep = %+v", again)
	}
}

func TestGetEpochAdvancesPerSweep(t *testing.T) {
	s := newSweeper(10)
	if got := s.GetEpoch(); got != 0 {
		t.Fatalf("initial epoch = %d, want 0", got)
	}
	mustBlock(t, s, "blk-1", 100)
	mustMark(t, s)
	if epoch := mustBegin(t, s); epoch != 1 {
		t.Fatalf("first epoch = %d, want 1", epoch)
	}
	mustSweep(t, s, 10)
	mustMark(t, s)
	if epoch := mustBegin(t, s); epoch != 2 {
		t.Fatalf("second epoch = %d, want 2", epoch)
	}
	if got := s.GetEpoch(); got != 2 {
		t.Fatalf("GetEpoch = %d, want 2", got)
	}
}

func TestSubmitDuringSweepRejectsSweptBlock(t *testing.T) {
	s := newSweeper(10)
	mustBlock(t, s, "blk-1", 100)
	mustMark(t, s)
	epoch := mustBegin(t, s)
	mustSweep(t, s, 10)

	accepted, err := s.SubmitDuringSweep("blk-1", epoch)
	if !errors.Is(err, impl.ErrBlockSwept) {
		t.Fatalf("SubmitDuringSweep error = %v, want ErrBlockSwept", err)
	}
	if accepted {
		t.Fatalf("SubmitDuringSweep accepted a swept block")
	}
	if _, err := s.SubmitDuringSweep("blk-missing", epoch); !errors.Is(err, impl.ErrUnknownBlock) {
		t.Fatalf("unknown block error = %v, want ErrUnknownBlock", err)
	}
}

func TestRetransmitThenSubmitAccepted(t *testing.T) {
	s := newSweeper(10)
	mustBlock(t, s, "blk-1", 100)
	mustMark(t, s)
	epoch := mustBegin(t, s)
	mustSweep(t, s, 10)

	block, err := s.RetransmitBlock("blk-1", 150)
	if err != nil {
		t.Fatalf("RetransmitBlock failed: %v", err)
	}
	if block.State != "live" || block.Size != 150 {
		t.Fatalf("retransmitted block = %+v", block)
	}
	accepted, err := s.SubmitDuringSweep("blk-1", epoch)
	if err != nil || !accepted {
		t.Fatalf("SubmitDuringSweep after retransmit = (%v, %v), want (true, nil)", accepted, err)
	}
}

func TestVerifyRefsDetectsMissingBlock(t *testing.T) {
	s := newSweeper(10)
	mustBlock(t, s, "blk-1", 100)
	mustFile(t, s, "file-1", []string{"blk-1", "blk-9"})

	missing, err := s.VerifyRefs("file-1")
	if err != nil {
		t.Fatalf("VerifyRefs failed: %v", err)
	}
	if len(missing) != 1 || missing[0] != "blk-9" {
		t.Fatalf("missing refs = %v, want [blk-9]", missing)
	}
	mustFile(t, s, "file-2", []string{"blk-1"})
	if missing, err := s.VerifyRefs("file-2"); err != nil || len(missing) != 0 {
		t.Fatalf("healthy refs = %v, %v, want empty", missing, err)
	}
	if _, err := s.VerifyRefs("file-missing"); !errors.Is(err, impl.ErrUnknownFile) {
		t.Fatalf("unknown file error = %v, want ErrUnknownFile", err)
	}
}

func TestAbortSweepStopsSweeping(t *testing.T) {
	s := newSweeper(10)
	mustBlock(t, s, "blk-1", 100)
	mustBlock(t, s, "blk-2", 200)
	mustMark(t, s)
	mustBegin(t, s)
	first := mustSweep(t, s, 1)
	if len(first.Released) != 1 {
		t.Fatalf("first round = %+v", first)
	}
	if err := s.AbortSweep(); err != nil {
		t.Fatalf("AbortSweep failed: %v", err)
	}
	if _, err := s.Sweep(10); !errors.Is(err, impl.ErrSweepNotActive) {
		t.Fatalf("Sweep after abort error = %v, want ErrSweepNotActive", err)
	}
	if err := s.AbortSweep(); !errors.Is(err, impl.ErrSweepNotActive) {
		t.Fatalf("second AbortSweep error = %v, want ErrSweepNotActive", err)
	}
}
