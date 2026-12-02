package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-filevault-04"
)

func TestPublisherValidatesConstructionAndSeedInputs(t *testing.T) {
	if p, err := impl.NewFilevaultStagingPublisher(0); !errors.Is(err, impl.ErrInvalidQuota) || p != nil {
		t.Fatalf("zero quota: publisher=%v err=%v", p, err)
	}
	if p, err := impl.NewFilevaultStagingPublisher(-1); !errors.Is(err, impl.ErrInvalidQuota) || p != nil {
		t.Fatalf("negative quota: publisher=%v err=%v", p, err)
	}

	p := mustPublisher(t, testQuota)
	if _, err := p.SeedFile("", "v1", []byte("x")); !errors.Is(err, impl.ErrInvalidFileID) {
		t.Fatalf("empty file id: got %v, want ErrInvalidFileID", err)
	}
	if _, err := p.SeedFile("page.txt", "", []byte("x")); !errors.Is(err, impl.ErrInvalidVersionID) {
		t.Fatalf("empty version id: got %v, want ErrInvalidVersionID", err)
	}
}

func TestGetStagedReturnsCopy(t *testing.T) {
	p := mustPublisher(t, testQuota)
	seedVersion(t, p)
	mustStageBegin(t, p, "page.txt", "stage-1", "v1")
	mustStageChunk(t, p, "stage-1", []byte("draft"))

	first, err := p.GetStaged("stage-1")
	if err != nil {
		t.Fatalf("GetStaged: %v", err)
	}
	first[0] = 'X'
	second, err := p.GetStaged("stage-1")
	if err != nil {
		t.Fatalf("GetStaged again: %v", err)
	}
	if string(second) != "draft" {
		t.Fatalf("staged content after caller mutation = %q, want draft", string(second))
	}
}

func TestStagingQuotaIsSharedAcrossFilesAndReleased(t *testing.T) {
	p := mustPublisher(t, 10)
	if _, err := p.SeedFile("page.txt", "page-v1", []byte("old")); err != nil {
		t.Fatalf("SeedFile page: %v", err)
	}
	if _, err := p.SeedFile("image.txt", "image-v1", []byte("old")); err != nil {
		t.Fatalf("SeedFile image: %v", err)
	}

	mustStageBegin(t, p, "page.txt", "page-stage", "page-v1")
	mustStageBegin(t, p, "image.txt", "image-stage", "image-v1")
	mustStageChunk(t, p, "page-stage", []byte("abcdef"))
	if _, err := p.StageChunk("image-stage", []byte("ghijkl")); !errors.Is(err, impl.ErrStageQuotaExceed) {
		t.Fatalf("shared quota: got %v, want ErrStageQuotaExceed", err)
	}

	if err := p.DiscardStage("page-stage"); err != nil {
		t.Fatalf("DiscardStage: %v", err)
	}
	if n := mustStageChunk(t, p, "image-stage", []byte("ghijkl")); n != 6 {
		t.Fatalf("image stage bytes after release = %d, want 6", n)
	}
}

func TestSuccessfulCommitReleasesItsStagingCapacity(t *testing.T) {
	p := mustPublisher(t, 6)
	seedVersion(t, p)
	mustStageBegin(t, p, "page.txt", "stage-1", "v1")
	mustStageChunk(t, p, "stage-1", []byte("first!"))
	mustCommit(t, p, "page.txt", "stage-1", 1)

	mustStageBegin(t, p, "page.txt", "stage-2", "stage-1")
	if n := mustStageChunk(t, p, "stage-2", []byte("second")); n != 6 {
		t.Fatalf("new stage bytes after commit = %d, want 6", n)
	}
}

func TestRejectedCommitCanContinueThenRetryFromNewBase(t *testing.T) {
	p := mustPublisher(t, testQuota)
	seedVersion(t, p)

	mustStageBegin(t, p, "page.txt", "stage-1", "v1")
	mustStageChunk(t, p, "stage-1", []byte("first"))
	mustStageBegin(t, p, "page.txt", "stage-2", "v1")
	mustStageChunk(t, p, "stage-2", []byte("stale"))
	mustCommit(t, p, "page.txt", "stage-1", 1)
	if _, err := p.Commit("page.txt", "stage-2", 2); !errors.Is(err, impl.ErrBaseAdvanced) {
		t.Fatalf("stale base commit: got %v, want ErrBaseAdvanced", err)
	}
	status, err := p.PromoteStatus("page.txt")
	if err != nil {
		t.Fatalf("PromoteStatus after rejected commit: %v", err)
	}
	if status.VersionID != "stage-1" || status.Bytes != int64(len("first")) {
		t.Fatalf("visible status after rejected commit = %+v, want stage-1 with 5 bytes", status)
	}
	pending, err := p.ListPending("page.txt")
	if err != nil {
		t.Fatalf("ListPending after rejected commit: %v", err)
	}
	if len(pending) != 1 || pending[0].StageID != "stage-2" || pending[0].BaseVersion != "v1" {
		t.Fatalf("pending after rejected commit = %+v, want stage-2 on base v1", pending)
	}
	if n := mustStageChunk(t, p, "stage-2", []byte(" continued")); n != int64(len("stale continued")) {
		t.Fatalf("stage bytes after rejected commit = %d", n)
	}
	if err := p.DiscardStage("stage-2"); err != nil {
		t.Fatalf("discard rejected stage: %v", err)
	}

	mustStageBegin(t, p, "page.txt", "stage-3", "stage-1")
	mustStageChunk(t, p, "stage-3", []byte("retried"))
	retried := mustCommit(t, p, "page.txt", "stage-3", 2)
	if retried.VersionID != "stage-3" {
		t.Fatalf("retried version = %q, want stage-3", retried.VersionID)
	}
	visible, err := p.VisibleContent("page.txt")
	if err != nil {
		t.Fatalf("VisibleContent: %v", err)
	}
	if string(visible) != "retried" {
		t.Fatalf("visible content = %q, want retried", string(visible))
	}
}

func TestRejectedStaleSequenceLeavesStageWritable(t *testing.T) {
	p := mustPublisher(t, testQuota)
	seedVersion(t, p)
	mustStageBegin(t, p, "page.txt", "stage-1", "v1")
	mustStageChunk(t, p, "stage-1", []byte("first"))
	mustCommit(t, p, "page.txt", "stage-1", 1)

	mustStageBegin(t, p, "page.txt", "stage-2", "stage-1")
	mustStageChunk(t, p, "stage-2", []byte("second"))
	if _, err := p.Commit("page.txt", "stage-2", 1); !errors.Is(err, impl.ErrStaleCommitSeq) {
		t.Fatalf("stale sequence: got %v, want ErrStaleCommitSeq", err)
	}
	if n := mustStageChunk(t, p, "stage-2", []byte(" part")); n != int64(len("second part")) {
		t.Fatalf("stage bytes after stale sequence = %d", n)
	}
	mustCommit(t, p, "page.txt", "stage-2", 2)
}

func TestStageIDIsReservedAcrossFiles(t *testing.T) {
	p := mustPublisher(t, testQuota)
	if _, err := p.SeedFile("page.txt", "page-v1", []byte("a")); err != nil {
		t.Fatalf("SeedFile page: %v", err)
	}
	if _, err := p.SeedFile("image.txt", "image-v1", []byte("b")); err != nil {
		t.Fatalf("SeedFile image: %v", err)
	}
	mustStageBegin(t, p, "page.txt", "shared-stage", "page-v1")
	if _, err := p.StageBegin("image.txt", "shared-stage", "image-v1"); !errors.Is(err, impl.ErrStageExists) {
		t.Fatalf("cross-file duplicate stage id: got %v, want ErrStageExists", err)
	}
}

func TestDifferentFilesCommitConcurrently(t *testing.T) {
	p := mustPublisher(t, testQuota)
	const files = 16
	for i := 0; i < files; i++ {
		if _, err := p.SeedFile(fmt.Sprintf("file-%d", i), "v1", []byte("old")); err != nil {
			t.Fatalf("SeedFile %d: %v", i, err)
		}
		if _, err := p.StageBegin(fmt.Sprintf("file-%d", i), fmt.Sprintf("stage-%d", i), "v1"); err != nil {
			t.Fatalf("StageBegin %d: %v", i, err)
		}
		if _, err := p.StageChunk(fmt.Sprintf("stage-%d", i), []byte(fmt.Sprintf("new-%d", i))); err != nil {
			t.Fatalf("StageChunk %d: %v", i, err)
		}
	}

	var wg sync.WaitGroup
	errs := make(chan error, files)
	for i := 0; i < files; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := p.Commit(fmt.Sprintf("file-%d", i), fmt.Sprintf("stage-%d", i), 1)
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent commit: %v", err)
		}
	}
	for i := 0; i < files; i++ {
		visible, err := p.VisibleContent(fmt.Sprintf("file-%d", i))
		if err != nil {
			t.Fatalf("VisibleContent %d: %v", i, err)
		}
		if want := fmt.Sprintf("new-%d", i); string(visible) != want {
			t.Fatalf("file-%d content = %q, want %q", i, visible, want)
		}
	}
}
