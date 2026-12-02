package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-filevault-04"
)

const testQuota = 1024

func mustPublisher(t *testing.T, quota int64) *impl.FilevaultStagingPublisher {
	t.Helper()
	p, err := impl.NewFilevaultStagingPublisher(quota)
	if err != nil {
		t.Fatalf("NewFilevaultStagingPublisher: %v", err)
	}
	if p == nil {
		t.Fatalf("NewFilevaultStagingPublisher returned nil publisher")
	}
	return p
}

func seedVersion(t *testing.T, p *impl.FilevaultStagingPublisher) impl.Version {
	t.Helper()
	v, err := p.SeedFile("page.txt", "v1", []byte("old content"))
	if err != nil {
		t.Fatalf("SeedFile: %v", err)
	}
	return v
}

func mustStageBegin(t *testing.T, p *impl.FilevaultStagingPublisher, fileID, stageID, base string) impl.Stage {
	t.Helper()
	st, err := p.StageBegin(fileID, stageID, base)
	if err != nil {
		t.Fatalf("StageBegin(%q): %v", stageID, err)
	}
	return st
}

func mustStageChunk(t *testing.T, p *impl.FilevaultStagingPublisher, stageID string, chunk []byte) int64 {
	t.Helper()
	n, err := p.StageChunk(stageID, chunk)
	if err != nil {
		t.Fatalf("StageChunk(%q): %v", stageID, err)
	}
	return n
}

func mustCommit(t *testing.T, p *impl.FilevaultStagingPublisher, fileID, stageID string, seq int64) impl.Version {
	t.Helper()
	v, err := p.Commit(fileID, stageID, seq)
	if err != nil {
		t.Fatalf("Commit(%q, %q, %d): %v", fileID, stageID, seq, err)
	}
	return v
}

func TestSeedFileRejectsDuplicate(t *testing.T) {
	p := mustPublisher(t, testQuota)
	seedVersion(t, p)
	if _, err := p.SeedFile("page.txt", "v9", []byte("x")); !errors.Is(err, impl.ErrFileExists) {
		t.Fatalf("duplicate SeedFile: got %v, want ErrFileExists", err)
	}
}

func TestStageBeginRejectsAdvancedBase(t *testing.T) {
	p := mustPublisher(t, testQuota)
	seedVersion(t, p)
	if _, err := p.StageBegin("page.txt", "stage-1", "v0"); !errors.Is(err, impl.ErrBaseAdvanced) {
		t.Fatalf("stale base: got %v, want ErrBaseAdvanced", err)
	}
	if _, err := p.StageBegin("missing.txt", "stage-1", "v1"); !errors.Is(err, impl.ErrUnknownFile) {
		t.Fatalf("unknown file: got %v, want ErrUnknownFile", err)
	}
}

func TestStageBeginRejectsDuplicateStageID(t *testing.T) {
	p := mustPublisher(t, testQuota)
	seedVersion(t, p)
	mustStageBegin(t, p, "page.txt", "stage-1", "v1")
	if _, err := p.StageBegin("page.txt", "stage-1", "v1"); !errors.Is(err, impl.ErrStageExists) {
		t.Fatalf("duplicate stage id: got %v, want ErrStageExists", err)
	}
}

func TestStageChunkAccumulatesBytes(t *testing.T) {
	p := mustPublisher(t, testQuota)
	seedVersion(t, p)
	mustStageBegin(t, p, "page.txt", "stage-1", "v1")
	if n := mustStageChunk(t, p, "stage-1", []byte("abc")); n != 3 {
		t.Fatalf("first chunk bytes = %d, want 3", n)
	}
	if n := mustStageChunk(t, p, "stage-1", []byte("defgh")); n != 8 {
		t.Fatalf("second chunk total = %d, want 8", n)
	}
	staged, err := p.GetStaged("stage-1")
	if err != nil {
		t.Fatalf("GetStaged: %v", err)
	}
	if string(staged) != "abcdefgh" {
		t.Fatalf("staged content = %q, want abcdefgh", string(staged))
	}
}

func TestStageChunkRejectsEmpty(t *testing.T) {
	p := mustPublisher(t, testQuota)
	seedVersion(t, p)
	mustStageBegin(t, p, "page.txt", "stage-1", "v1")
	if _, err := p.StageChunk("stage-1", nil); !errors.Is(err, impl.ErrInvalidChunk) {
		t.Fatalf("empty chunk: got %v, want ErrInvalidChunk", err)
	}
	if _, err := p.StageChunk("stage-404", []byte("x")); !errors.Is(err, impl.ErrUnknownStage) {
		t.Fatalf("unknown stage: got %v, want ErrUnknownStage", err)
	}
}

func TestStageChunkRespectsStagingCapacity(t *testing.T) {
	p := mustPublisher(t, 10)
	seedVersion(t, p)
	mustStageBegin(t, p, "page.txt", "stage-1", "v1")
	mustStageChunk(t, p, "stage-1", []byte("abcdef"))
	if _, err := p.StageChunk("stage-1", []byte("ghijkl")); !errors.Is(err, impl.ErrStageQuotaExceed) {
		t.Fatalf("over staging quota: got %v, want ErrStageQuotaExceed", err)
	}
	staged, err := p.GetStaged("stage-1")
	if err != nil {
		t.Fatalf("GetStaged: %v", err)
	}
	if string(staged) != "abcdef" {
		t.Fatalf("staged content after rejected chunk = %q, want abcdef", string(staged))
	}
}

func TestStagedContentInvisibleOnReadPath(t *testing.T) {
	p := mustPublisher(t, testQuota)
	seedVersion(t, p)
	mustStageBegin(t, p, "page.txt", "stage-1", "v1")
	mustStageChunk(t, p, "stage-1", []byte("brand new"))
	visible, err := p.VisibleContent("page.txt")
	if err != nil {
		t.Fatalf("VisibleContent: %v", err)
	}
	if string(visible) != "old content" {
		t.Fatalf("visible content before commit = %q, want old content", string(visible))
	}
	status, err := p.PromoteStatus("page.txt")
	if err != nil {
		t.Fatalf("PromoteStatus: %v", err)
	}
	if status.VersionID != "v1" {
		t.Fatalf("visible version before commit = %q, want v1", status.VersionID)
	}
}

func TestCommitSwitchesVisibleVersion(t *testing.T) {
	p := mustPublisher(t, testQuota)
	seedVersion(t, p)
	mustStageBegin(t, p, "page.txt", "stage-1", "v1")
	mustStageChunk(t, p, "stage-1", []byte("new content"))
	v := mustCommit(t, p, "page.txt", "stage-1", 1)
	if v.VersionID != "stage-1" || v.CommitSeq != 1 || v.State != impl.VersionVisible {
		t.Fatalf("committed version = %+v, want stage-1 seq 1 visible", v)
	}
	visible, err := p.VisibleContent("page.txt")
	if err != nil {
		t.Fatalf("VisibleContent: %v", err)
	}
	if string(visible) != "new content" {
		t.Fatalf("visible content after commit = %q, want new content", string(visible))
	}
	if _, err := p.GetStaged("stage-1"); !errors.Is(err, impl.ErrStageState) {
		t.Fatalf("GetStaged after commit: got %v, want ErrStageState", err)
	}
}

func TestCommitRejectsBaseAdvanced(t *testing.T) {
	p := mustPublisher(t, testQuota)
	seedVersion(t, p)
	mustStageBegin(t, p, "page.txt", "stage-1", "v1")
	mustStageBegin(t, p, "page.txt", "stage-2", "v1")
	mustStageChunk(t, p, "stage-1", []byte("first"))
	mustStageChunk(t, p, "stage-2", []byte("second"))
	mustCommit(t, p, "page.txt", "stage-1", 1)
	if _, err := p.Commit("page.txt", "stage-2", 2); !errors.Is(err, impl.ErrBaseAdvanced) {
		t.Fatalf("commit on advanced base: got %v, want ErrBaseAdvanced", err)
	}
	visible, err := p.VisibleContent("page.txt")
	if err != nil {
		t.Fatalf("VisibleContent: %v", err)
	}
	if string(visible) != "first" {
		t.Fatalf("visible content = %q, want first", string(visible))
	}
}

func TestCommitRejectsStaleCommitSeq(t *testing.T) {
	p := mustPublisher(t, testQuota)
	seedVersion(t, p)
	mustStageBegin(t, p, "page.txt", "stage-1", "v1")
	mustStageChunk(t, p, "stage-1", []byte("first"))
	mustCommit(t, p, "page.txt", "stage-1", 5)
	mustStageBegin(t, p, "page.txt", "stage-2", "stage-1")
	mustStageChunk(t, p, "stage-2", []byte("second"))
	if _, err := p.Commit("page.txt", "stage-2", 5); !errors.Is(err, impl.ErrStaleCommitSeq) {
		t.Fatalf("equal commit seq: got %v, want ErrStaleCommitSeq", err)
	}
	if _, err := p.Commit("page.txt", "stage-2", 3); !errors.Is(err, impl.ErrStaleCommitSeq) {
		t.Fatalf("lower commit seq: got %v, want ErrStaleCommitSeq", err)
	}
	if _, err := p.Commit("page.txt", "stage-2", 0); !errors.Is(err, impl.ErrInvalidCommitSeq) {
		t.Fatalf("zero commit seq: got %v, want ErrInvalidCommitSeq", err)
	}
	visible, err := p.VisibleContent("page.txt")
	if err != nil {
		t.Fatalf("VisibleContent: %v", err)
	}
	if string(visible) != "first" {
		t.Fatalf("visible content after rejected commits = %q, want first", string(visible))
	}
}

func TestConcurrentCommitOnlyOneWins(t *testing.T) {
	p := mustPublisher(t, testQuota)
	seedVersion(t, p)
	mustStageBegin(t, p, "page.txt", "stage-1", "v1")
	mustStageBegin(t, p, "page.txt", "stage-2", "v1")
	mustStageChunk(t, p, "stage-1", []byte("alpha"))
	mustStageChunk(t, p, "stage-2", []byte("beta"))
	type outcome struct {
		stage string
		err   error
	}
	const workers = 2
	results := make(chan outcome, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		stageID := "stage-1"
		seq := int64(1)
		if i == 1 {
			stageID = "stage-2"
			seq = 2
		}
		wg.Add(1)
		go func(stage string, commitSeq int64) {
			defer wg.Done()
			_, err := p.Commit("page.txt", stage, commitSeq)
			results <- outcome{stage: stage, err: err}
		}(stageID, seq)
	}
	wg.Wait()
	close(results)
	success := 0
	var winner string
	for res := range results {
		if res.err == nil {
			success++
			winner = res.stage
		}
	}
	if success != 1 {
		t.Fatalf("concurrent commit successes = %d, want 1", success)
	}
	visible, err := p.VisibleContent("page.txt")
	if err != nil {
		t.Fatalf("VisibleContent: %v", err)
	}
	want := "alpha"
	if winner == "stage-2" {
		want = "beta"
	}
	if string(visible) != want {
		t.Fatalf("visible content = %q, want %q from winning stage %s", string(visible), want, winner)
	}
	status, err := p.PromoteStatus("page.txt")
	if err != nil {
		t.Fatalf("PromoteStatus: %v", err)
	}
	if status.VersionID != winner {
		t.Fatalf("visible version = %q, want winning stage %q", status.VersionID, winner)
	}
}

func TestDiscardStageReleasesStage(t *testing.T) {
	p := mustPublisher(t, testQuota)
	seedVersion(t, p)
	mustStageBegin(t, p, "page.txt", "stage-1", "v1")
	mustStageChunk(t, p, "stage-1", []byte("draft"))
	if err := p.DiscardStage("stage-1"); err != nil {
		t.Fatalf("DiscardStage: %v", err)
	}
	if _, err := p.GetStaged("stage-1"); !errors.Is(err, impl.ErrStageState) {
		t.Fatalf("GetStaged after discard: got %v, want ErrStageState", err)
	}
	if err := p.DiscardStage("stage-1"); !errors.Is(err, impl.ErrStageState) {
		t.Fatalf("second discard: got %v, want ErrStageState", err)
	}
	pending, err := p.ListPending("page.txt")
	if err != nil {
		t.Fatalf("ListPending: %v", err)
	}
	if len(pending) != 0 {
		t.Fatalf("pending stages = %+v, want none", pending)
	}
}

func TestListPendingSortedByStageID(t *testing.T) {
	p := mustPublisher(t, testQuota)
	seedVersion(t, p)
	mustStageBegin(t, p, "page.txt", "stage-2", "v1")
	mustStageBegin(t, p, "page.txt", "stage-1", "v1")
	pending, err := p.ListPending("page.txt")
	if err != nil {
		t.Fatalf("ListPending: %v", err)
	}
	if len(pending) != 2 || pending[0].StageID != "stage-1" || pending[1].StageID != "stage-2" {
		t.Fatalf("pending stages = %+v, want [stage-1 stage-2]", pending)
	}
	if _, err := p.ListPending("missing.txt"); !errors.Is(err, impl.ErrUnknownFile) {
		t.Fatalf("unknown file: got %v, want ErrUnknownFile", err)
	}
}

func TestCheckBaseTracksVisibleVersion(t *testing.T) {
	p := mustPublisher(t, testQuota)
	seedVersion(t, p)
	if err := p.CheckBase("page.txt", "v1"); err != nil {
		t.Fatalf("CheckBase on current base: %v", err)
	}
	mustStageBegin(t, p, "page.txt", "stage-1", "v1")
	mustStageChunk(t, p, "stage-1", []byte("next"))
	mustCommit(t, p, "page.txt", "stage-1", 1)
	if err := p.CheckBase("page.txt", "v1"); !errors.Is(err, impl.ErrBaseAdvanced) {
		t.Fatalf("CheckBase on stale base: got %v, want ErrBaseAdvanced", err)
	}
	if err := p.CheckBase("page.txt", "stage-1"); err != nil {
		t.Fatalf("CheckBase on new base: %v", err)
	}
	if err := p.CheckBase("missing.txt", "v1"); !errors.Is(err, impl.ErrUnknownFile) {
		t.Fatalf("CheckBase unknown file: got %v, want ErrUnknownFile", err)
	}
}

func TestVisibleContentReturnsCopy(t *testing.T) {
	p := mustPublisher(t, testQuota)
	seedVersion(t, p)
	first, err := p.VisibleContent("page.txt")
	if err != nil {
		t.Fatalf("VisibleContent: %v", err)
	}
	first[0] = 'X'
	second, err := p.VisibleContent("page.txt")
	if err != nil {
		t.Fatalf("VisibleContent again: %v", err)
	}
	if string(second) != "old content" {
		t.Fatalf("visible content after caller mutation = %q, want old content", string(second))
	}
	if _, err := p.VisibleContent("missing.txt"); !errors.Is(err, impl.ErrUnknownFile) {
		t.Fatalf("unknown file: got %v, want ErrUnknownFile", err)
	}
}
