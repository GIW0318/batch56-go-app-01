package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-filevault-10"
)

func newVault(t *testing.T, limit int) *impl.FilevaultArchiveRecall {
	t.Helper()
	v, err := impl.NewFilevaultArchiveRecall(limit)
	if err != nil {
		t.Fatalf("NewFilevaultArchiveRecall(%d) failed: %v", limit, err)
	}
	return v
}

func putObject(t *testing.T, v *impl.FilevaultArchiveRecall, objectID string, size int64) impl.VaultObject {
	t.Helper()
	obj, err := v.PutObject(objectID, "acct-1", size)
	if err != nil {
		t.Fatalf("PutObject(%q, %d) failed: %v", objectID, size, err)
	}
	return obj
}

func archiveObject(t *testing.T, v *impl.FilevaultArchiveRecall, objectID string) impl.VaultObject {
	t.Helper()
	obj, err := v.Archive(objectID)
	if err != nil {
		t.Fatalf("Archive(%q) failed: %v", objectID, err)
	}
	return obj
}

func requestRecall(t *testing.T, v *impl.FilevaultArchiveRecall, objectID string, priority int, now int64) impl.RecallRequest {
	t.Helper()
	req, err := v.RequestRecall(objectID, priority, now)
	if err != nil {
		t.Fatalf("RequestRecall(%q, %d, %d) failed: %v", objectID, priority, now, err)
	}
	return req
}

func TestNewRejectsNonPositiveInFlightLimit(t *testing.T) {
	if _, err := impl.NewFilevaultArchiveRecall(0); !errors.Is(err, impl.ErrInvalidLimit) {
		t.Fatalf("zero limit error = %v, want ErrInvalidLimit", err)
	}
	if _, err := impl.NewFilevaultArchiveRecall(-3); !errors.Is(err, impl.ErrInvalidLimit) {
		t.Fatalf("negative limit error = %v, want ErrInvalidLimit", err)
	}
	v := newVault(t, 4)
	if v == nil {
		t.Fatalf("valid limit returned nil store")
	}
}

func TestPutObjectValidation(t *testing.T) {
	v := newVault(t, 4)
	if _, err := v.PutObject("", "acct", 10); !errors.Is(err, impl.ErrInvalidObject) {
		t.Fatalf("empty object id error = %v, want ErrInvalidObject", err)
	}
	if _, err := v.PutObject("obj", "", 10); !errors.Is(err, impl.ErrInvalidObject) {
		t.Fatalf("empty account id error = %v, want ErrInvalidObject", err)
	}
	if _, err := v.PutObject("obj", "acct", 0); !errors.Is(err, impl.ErrInvalidObject) {
		t.Fatalf("zero size error = %v, want ErrInvalidObject", err)
	}
	obj := putObject(t, v, "obj", 10)
	if obj.State != impl.ObjectOnline || obj.Size != 10 {
		t.Fatalf("put object = %+v, want online size 10", obj)
	}
	if _, err := v.PutObject("obj", "acct", 10); !errors.Is(err, impl.ErrObjectExists) {
		t.Fatalf("duplicate object error = %v, want ErrObjectExists", err)
	}
}

func TestArchiveOnlyMovesOnlineObjects(t *testing.T) {
	v := newVault(t, 4)
	putObject(t, v, "obj", 10)
	archived := archiveObject(t, v, "obj")
	if archived.State != impl.ObjectArchived {
		t.Fatalf("archived state = %q, want archived", archived.State)
	}
	if _, err := v.Archive("obj"); !errors.Is(err, impl.ErrObjectState) {
		t.Fatalf("second archive error = %v, want ErrObjectState", err)
	}
	if _, err := v.Archive("missing"); !errors.Is(err, impl.ErrObjectNotFound) {
		t.Fatalf("archive unknown error = %v, want ErrObjectNotFound", err)
	}
}

func TestReadArchivedWithoutRecallIsNotReadable(t *testing.T) {
	v := newVault(t, 4)
	putObject(t, v, "obj", 10)
	archiveObject(t, v, "obj")
	res, err := v.ReadWindow("obj", 1, 200)
	if err != nil {
		t.Fatalf("ReadWindow failed: %v", err)
	}
	if res.Readable {
		t.Fatalf("archived object without recall reported readable")
	}
	if res.State != impl.ObjectArchived {
		t.Fatalf("read state = %q, want archived", res.State)
	}
}

func TestRequestRecallValidationAndDuplicate(t *testing.T) {
	v := newVault(t, 4)
	putObject(t, v, "obj", 10)
	if _, err := v.RequestRecall("obj", 1, 100); !errors.Is(err, impl.ErrObjectState) {
		t.Fatalf("recall of online object error = %v, want ErrObjectState", err)
	}
	archiveObject(t, v, "obj")
	if _, err := v.RequestRecall("obj", 0, 100); !errors.Is(err, impl.ErrInvalidPriority) {
		t.Fatalf("zero priority error = %v, want ErrInvalidPriority", err)
	}
	req := requestRecall(t, v, "obj", 1, 100)
	if req.State != impl.RecallQueued || req.Count != 1 {
		t.Fatalf("first request = %+v, want queued count 1", req)
	}
	if _, err := v.RequestRecall("obj", 1, 120); !errors.Is(err, impl.ErrRecallPending) {
		t.Fatalf("duplicate strict request error = %v, want ErrRecallPending", err)
	}
}

func TestMergeRecallAccumulatesCount(t *testing.T) {
	v := newVault(t, 4)
	putObject(t, v, "obj", 10)
	archiveObject(t, v, "obj")
	for i := 0; i < 3; i++ {
		if _, err := v.MergeRecall("obj", 1, int64(100+i)); err != nil {
			t.Fatalf("MergeRecall attempt %d failed: %v", i, err)
		}
	}
	state, err := v.GetRecallState("obj", 1)
	if err != nil {
		t.Fatalf("GetRecallState failed: %v", err)
	}
	if state.Count != 3 {
		t.Fatalf("merge count = %d, want 3", state.Count)
	}
	if got := len(v.ListRecalls()); got != 1 {
		t.Fatalf("recall request count = %d, want 1", got)
	}
}

func TestMergeRecallSeparatesPriorities(t *testing.T) {
	v := newVault(t, 4)
	putObject(t, v, "obj", 10)
	archiveObject(t, v, "obj")
	if _, err := v.MergeRecall("obj", 1, 100); err != nil {
		t.Fatalf("MergeRecall priority 1 failed: %v", err)
	}
	if _, err := v.MergeRecall("obj", 2, 110); err != nil {
		t.Fatalf("MergeRecall priority 2 failed: %v", err)
	}
	if got := len(v.ListRecalls()); got != 2 {
		t.Fatalf("recall request count = %d, want 2", got)
	}
	first, err := v.GetRecallState("obj", 1)
	if err != nil {
		t.Fatalf("GetRecallState priority 1 failed: %v", err)
	}
	second, err := v.GetRecallState("obj", 2)
	if err != nil {
		t.Fatalf("GetRecallState priority 2 failed: %v", err)
	}
	if first.Count != 1 || second.Count != 1 {
		t.Fatalf("counts = %d/%d, want 1/1", first.Count, second.Count)
	}
}

func TestAccountInFlightLimit(t *testing.T) {
	v := newVault(t, 2)
	for _, id := range []string{"obj-1", "obj-2", "obj-3"} {
		putObject(t, v, id, 10)
		archiveObject(t, v, id)
	}
	requestRecall(t, v, "obj-1", 1, 100)
	requestRecall(t, v, "obj-2", 1, 100)
	if _, err := v.RequestRecall("obj-3", 1, 100); !errors.Is(err, impl.ErrRecallLimit) {
		t.Fatalf("over-limit recall error = %v, want ErrRecallLimit", err)
	}
	if _, err := v.CancelRecall("obj-1", 1); err != nil {
		t.Fatalf("CancelRecall failed: %v", err)
	}
	if _, err := v.RequestRecall("obj-3", 1, 130); err != nil {
		t.Fatalf("recall after cancel failed: %v", err)
	}
}

func TestCompleteRecallOpensReadWindow(t *testing.T) {
	v := newVault(t, 4)
	putObject(t, v, "obj", 10)
	archiveObject(t, v, "obj")
	requestRecall(t, v, "obj", 1, 900)
	completed, err := v.CompleteRecall("obj", 1, 1000)
	if err != nil {
		t.Fatalf("CompleteRecall failed: %v", err)
	}
	if completed.State != impl.RecallCompleted || completed.CompletedAt != 1000 {
		t.Fatalf("completed request = %+v, want completed at 1000", completed)
	}
	res, err := v.ReadWindow("obj", 1, 1050)
	if err != nil {
		t.Fatalf("ReadWindow inside window failed: %v", err)
	}
	if !res.Readable || res.State != impl.ObjectReadable {
		t.Fatalf("window read = %+v, want readable", res)
	}
	if res.WindowExpiresAt != 1100 {
		t.Fatalf("window expiry = %d, want 1100", res.WindowExpiresAt)
	}
}

func TestReadWindowExpiresAfterTTL(t *testing.T) {
	v := newVault(t, 4)
	putObject(t, v, "obj", 10)
	archiveObject(t, v, "obj")
	requestRecall(t, v, "obj", 1, 900)
	if _, err := v.CompleteRecall("obj", 1, 1000); err != nil {
		t.Fatalf("CompleteRecall failed: %v", err)
	}
	res, err := v.ReadWindow("obj", 1, 1200)
	if err != nil {
		t.Fatalf("ReadWindow after expiry failed: %v", err)
	}
	if res.Readable {
		t.Fatalf("expired window still readable: %+v", res)
	}
	if res.State != impl.ObjectArchived {
		t.Fatalf("state after window expiry = %q, want archived", res.State)
	}
}

func TestReadArchivedWithPendingRecallReturnsRecalling(t *testing.T) {
	v := newVault(t, 4)
	putObject(t, v, "obj", 10)
	archiveObject(t, v, "obj")
	requestRecall(t, v, "obj", 1, 100)
	res, err := v.ReadWindow("obj", 1, 101)
	if err != nil {
		t.Fatalf("ReadWindow with pending recall failed: %v", err)
	}
	if res.Readable {
		t.Fatalf("pending recall reported readable")
	}
	if res.State != impl.ReadStateRecalling {
		t.Fatalf("state = %q, want recalling", res.State)
	}
}

func TestDeleteRequiresCancellingActiveRecall(t *testing.T) {
	v := newVault(t, 4)
	putObject(t, v, "obj", 10)
	archiveObject(t, v, "obj")
	requestRecall(t, v, "obj", 1, 100)
	if _, err := v.DeleteArchived("obj"); !errors.Is(err, impl.ErrRecallPending) {
		t.Fatalf("delete during recall error = %v, want ErrRecallPending", err)
	}
	if _, err := v.CancelRecall("obj", 1); err != nil {
		t.Fatalf("CancelRecall failed: %v", err)
	}
	deleted, err := v.DeleteArchived("obj")
	if err != nil {
		t.Fatalf("delete after cancel failed: %v", err)
	}
	if deleted.State != impl.ObjectDeleted {
		t.Fatalf("deleted object state = %q, want deleted", deleted.State)
	}
	if _, err := v.ReadWindow("obj", 1, 200); !errors.Is(err, impl.ErrObjectNotFound) {
		t.Fatalf("read deleted object error = %v, want ErrObjectNotFound", err)
	}
}

func TestArchiveWhileRecallingIsRejected(t *testing.T) {
	v := newVault(t, 4)
	putObject(t, v, "obj", 10)
	archiveObject(t, v, "obj")
	requestRecall(t, v, "obj", 1, 100)
	if _, err := v.Archive("obj"); !errors.Is(err, impl.ErrObjectState) {
		t.Fatalf("archive during recall error = %v, want ErrObjectState", err)
	}
}

func TestFailRecallKeepsRequestRecord(t *testing.T) {
	v := newVault(t, 4)
	putObject(t, v, "obj", 10)
	archiveObject(t, v, "obj")
	requestRecall(t, v, "obj", 1, 100)
	failed, err := v.FailRecall("obj", 1, 200)
	if err != nil {
		t.Fatalf("FailRecall failed: %v", err)
	}
	if failed.State != impl.RecallFailed {
		t.Fatalf("failed request state = %q, want failed", failed.State)
	}
	recalls := v.ListRecalls()
	if len(recalls) != 1 || recalls[0].State != impl.RecallFailed {
		t.Fatalf("recall list after failure = %+v, want one failed request", recalls)
	}
	state, err := v.GetRecallState("obj", 1)
	if err != nil {
		t.Fatalf("GetRecallState after failure failed: %v", err)
	}
	if state.State != impl.RecallFailed {
		t.Fatalf("state after failure = %q, want failed", state.State)
	}
}

func TestConcurrentMergeCreatesSingleRequest(t *testing.T) {
	v := newVault(t, 8)
	putObject(t, v, "obj", 10)
	archiveObject(t, v, "obj")
	const workers = 8
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, err := v.MergeRecall("obj", 1, int64(100+i)); err != nil {
				errs <- fmt.Errorf("worker %d: %w", i, err)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent MergeRecall failed: %v", err)
	}
	state, err := v.GetRecallState("obj", 1)
	if err != nil {
		t.Fatalf("GetRecallState failed: %v", err)
	}
	if state.Count != workers {
		t.Fatalf("merged count = %d, want %d", state.Count, workers)
	}
	if got := len(v.ListRecalls()); got != 1 {
		t.Fatalf("recall request count = %d, want 1", got)
	}
}
