package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-filevault-06"
)

func newVault(t *testing.T, quota, retention int64, maxBatch int) *impl.FilevaultTrashLedger {
	t.Helper()
	l, err := impl.NewFilevaultTrashLedger(quota, retention, maxBatch)
	if err != nil {
		t.Fatalf("NewFilevaultTrashLedger(%d, %d, %d) failed: %v", quota, retention, maxBatch, err)
	}
	return l
}

func mustDir(t *testing.T, l *impl.FilevaultTrashLedger, path string) {
	t.Helper()
	if err := l.CreateDir(path); err != nil {
		t.Fatalf("CreateDir(%q) failed: %v", path, err)
	}
}

func mustObject(t *testing.T, l *impl.FilevaultTrashLedger, id, parent string, size int64) {
	t.Helper()
	if err := l.AddObject(id, parent, size); err != nil {
		t.Fatalf("AddObject(%q, %q, %d) failed: %v", id, parent, size, err)
	}
}

func mustTrash(t *testing.T, l *impl.FilevaultTrashLedger, batch string, at int64, ids ...string) impl.TrashReceipt {
	t.Helper()
	receipt, err := l.MoveToTrash(batch, ids, at)
	if err != nil {
		t.Fatalf("MoveToTrash(%q, %v, %d) failed: %v", batch, ids, at, err)
	}
	return receipt
}

func TestNewLedgerRejectsInvalidConfig(t *testing.T) {
	if _, err := impl.NewFilevaultTrashLedger(0, 100, 5); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero quota error = %v, want ErrInvalidConfig", err)
	}
	if _, err := impl.NewFilevaultTrashLedger(100, 0, 5); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero retention error = %v, want ErrInvalidConfig", err)
	}
	if _, err := impl.NewFilevaultTrashLedger(100, 100, 0); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero batch limit error = %v, want ErrInvalidConfig", err)
	}
}

func TestAddObjectRejectsMissingParent(t *testing.T) {
	l := newVault(t, 1000, 100, 5)
	if err := l.AddObject("o1", "/vault/missing", 10); !errors.Is(err, impl.ErrParentNotFound) {
		t.Fatalf("missing parent error = %v, want ErrParentNotFound", err)
	}
}

func TestAddObjectRejectsQuotaExceed(t *testing.T) {
	l := newVault(t, 20, 100, 5)
	mustDir(t, l, "/vault/a")
	mustObject(t, l, "o1", "/vault/a", 15)
	if err := l.AddObject("o2", "/vault/a", 10); !errors.Is(err, impl.ErrQuotaExceed) {
		t.Fatalf("quota exceed error = %v, want ErrQuotaExceed", err)
	}
	if got := l.GetQuota().Used; got != 15 {
		t.Fatalf("used after rejected object = %d, want 15", got)
	}
}

func TestMoveToTrashKeepsQuotaUsed(t *testing.T) {
	l := newVault(t, 1000, 100, 5)
	mustDir(t, l, "/vault/a")
	mustObject(t, l, "o1", "/vault/a", 40)
	receipt := mustTrash(t, l, "b1", 100, "o1")
	if receipt.ObjectCount != 1 {
		t.Fatalf("trash receipt count = %d, want 1", receipt.ObjectCount)
	}
	if receipt.ExpiresAt != 200 {
		t.Fatalf("trash receipt expiry = %d, want 200", receipt.ExpiresAt)
	}
	q := l.GetQuota()
	if q.Used != 40 || q.ActiveUsed != 0 || q.TrashUsed != 40 {
		t.Fatalf("quota after trash = %+v, want used 40 all in trash", q)
	}
	if got := len(l.ListTrash()); got != 1 {
		t.Fatalf("trash listing size = %d, want 1", got)
	}
}

func TestMoveToTrashRejectsOversizedBatch(t *testing.T) {
	l := newVault(t, 1000, 100, 2)
	mustDir(t, l, "/vault/a")
	mustObject(t, l, "o1", "/vault/a", 10)
	mustObject(t, l, "o2", "/vault/a", 10)
	mustObject(t, l, "o3", "/vault/a", 10)
	if _, err := l.MoveToTrash("b1", []string{"o1", "o2", "o3"}, 100); !errors.Is(err, impl.ErrBatchTooLarge) {
		t.Fatalf("oversized batch error = %v, want ErrBatchTooLarge", err)
	}
	obj, err := l.ObjectState("o1")
	if err != nil {
		t.Fatalf("ObjectState failed: %v", err)
	}
	if obj.State != "active" {
		t.Fatalf("object state after rejected batch = %q, want active", obj.State)
	}
	if got := len(l.ListTrash()); got != 0 {
		t.Fatalf("trash listing after rejected batch = %d, want 0", got)
	}
}

func TestMoveToTrashRejectsUnknownObject(t *testing.T) {
	l := newVault(t, 1000, 100, 5)
	if _, err := l.MoveToTrash("b1", []string{"missing"}, 100); !errors.Is(err, impl.ErrObjectNotFound) {
		t.Fatalf("unknown object error = %v, want ErrObjectNotFound", err)
	}
}

func TestPurgeReleasesQuotaOnce(t *testing.T) {
	l := newVault(t, 1000, 100, 5)
	mustDir(t, l, "/vault/a")
	mustObject(t, l, "o1", "/vault/a", 40)
	mustTrash(t, l, "b1", 100, "o1")
	first, err := l.Purge("o1")
	if err != nil {
		t.Fatalf("Purge failed: %v", err)
	}
	if first.ReleasedBytes != 40 || first.AlreadyReleased {
		t.Fatalf("first purge = %+v, want 40 released once", first)
	}
	if got := l.GetQuota().Used; got != 0 {
		t.Fatalf("used after purge = %d, want 0", got)
	}
	second, err := l.Purge("o1")
	if err != nil {
		t.Fatalf("second Purge failed: %v", err)
	}
	if second.ReleasedBytes != 0 || !second.AlreadyReleased {
		t.Fatalf("second purge = %+v, want already released with zero bytes", second)
	}
	if got := l.GetQuota().Used; got != 0 {
		t.Fatalf("used after second purge = %d, want 0", got)
	}
}

func TestPurgeBatchIsIdempotent(t *testing.T) {
	l := newVault(t, 1000, 100, 5)
	mustDir(t, l, "/vault/a")
	mustObject(t, l, "o1", "/vault/a", 10)
	mustObject(t, l, "o2", "/vault/a", 20)
	mustTrash(t, l, "b1", 100, "o1", "o2")
	first, err := l.PurgeBatch("b1")
	if err != nil {
		t.Fatalf("PurgeBatch failed: %v", err)
	}
	if first.ReleasedBytes != 30 || first.Remaining != 0 || first.AlreadyReleased {
		t.Fatalf("first batch purge = %+v, want 30 released and nothing remaining", first)
	}
	if got := l.GetQuota().Used; got != 0 {
		t.Fatalf("used after batch purge = %d, want 0", got)
	}
	second, err := l.PurgeBatch("b1")
	if err != nil {
		t.Fatalf("second PurgeBatch failed: %v", err)
	}
	if second.ReleasedBytes != 0 || !second.AlreadyReleased {
		t.Fatalf("second batch purge = %+v, want already released with zero bytes", second)
	}
	if got := l.GetQuota().Used; got != 0 {
		t.Fatalf("used after second batch purge = %d, want 0", got)
	}
}

func TestRestoreRebuildsDeletedParent(t *testing.T) {
	l := newVault(t, 1000, 100, 5)
	mustDir(t, l, "/vault/a")
	mustObject(t, l, "o1", "/vault/a", 40)
	mustTrash(t, l, "b1", 100, "o1")
	if err := l.DeleteDir("/vault/a"); err != nil {
		t.Fatalf("DeleteDir failed: %v", err)
	}
	res, err := l.Restore("o1")
	if err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if !res.RebuiltParent {
		t.Fatalf("restore did not report parent rebuild")
	}
	if res.ShadowPath == "" {
		t.Fatalf("restore shadow path is empty")
	}
	if !l.DirExists(res.ShadowPath) {
		t.Fatalf("shadow directory %q not registered", res.ShadowPath)
	}
	obj, err := l.ObjectState("o1")
	if err != nil {
		t.Fatalf("ObjectState failed: %v", err)
	}
	if obj.State != "active" {
		t.Fatalf("restored object state = %q, want active", obj.State)
	}
}

func TestRestoreRejectsUnknownObject(t *testing.T) {
	l := newVault(t, 1000, 100, 5)
	if _, err := l.Restore("missing"); !errors.Is(err, impl.ErrObjectNotFound) {
		t.Fatalf("unknown restore error = %v, want ErrObjectNotFound", err)
	}
}

func TestRestoreRejectsPurgedObject(t *testing.T) {
	l := newVault(t, 1000, 100, 5)
	mustDir(t, l, "/vault/a")
	mustObject(t, l, "o1", "/vault/a", 40)
	mustTrash(t, l, "b1", 100, "o1")
	if _, err := l.Purge("o1"); err != nil {
		t.Fatalf("Purge failed: %v", err)
	}
	if _, err := l.Restore("o1"); !errors.Is(err, impl.ErrObjectState) {
		t.Fatalf("restore purged object error = %v, want ErrObjectState", err)
	}
}

func TestRestoreRejectsExpiredBatch(t *testing.T) {
	l := newVault(t, 1000, 100, 5)
	mustDir(t, l, "/vault/a")
	mustObject(t, l, "o1", "/vault/a", 40)
	mustTrash(t, l, "b1", 100, "o1")
	if _, err := l.ExpireBatch(250); err != nil {
		t.Fatalf("ExpireBatch failed: %v", err)
	}
	if _, err := l.Restore("o1"); !errors.Is(err, impl.ErrBatchExpired) {
		t.Fatalf("restore expired object error = %v, want ErrBatchExpired", err)
	}
}

func TestExpireBatchOnlyDueBatchesNotMerged(t *testing.T) {
	l := newVault(t, 1000, 100, 5)
	mustDir(t, l, "/vault/a")
	mustObject(t, l, "o1", "/vault/a", 10)
	mustObject(t, l, "o2", "/vault/a", 20)
	mustObject(t, l, "o3", "/vault/a", 30)
	mustTrash(t, l, "b1", 0, "o1")
	mustTrash(t, l, "b2", 50, "o2")
	mustTrash(t, l, "b3", 200, "o3")
	report, err := l.ExpireBatch(250)
	if err != nil {
		t.Fatalf("ExpireBatch failed: %v", err)
	}
	if len(report.Batches) != 2 {
		t.Fatalf("expired batch count = %d, want 2", len(report.Batches))
	}
	if report.Batches[0].BatchID != "b1" || report.Batches[0].ReleasedBytes != 10 || report.Batches[0].Objects != 1 {
		t.Fatalf("first expired batch = %+v, want b1 with 10 bytes", report.Batches[0])
	}
	if report.Batches[1].BatchID != "b2" || report.Batches[1].ReleasedBytes != 20 {
		t.Fatalf("second expired batch = %+v, want b2 with 20 bytes", report.Batches[1])
	}
	third, err := l.BatchState("b3")
	if err != nil {
		t.Fatalf("BatchState(b3) failed: %v", err)
	}
	if third.State != "open" {
		t.Fatalf("not-yet-due batch state = %q, want open", third.State)
	}
	if got := l.GetQuota().Used; got != 30 {
		t.Fatalf("used after expiry scan = %d, want 30", got)
	}
}

func TestListTrashSortedByBatchAndObject(t *testing.T) {
	l := newVault(t, 1000, 100, 5)
	mustDir(t, l, "/vault/a")
	mustObject(t, l, "x", "/vault/a", 1)
	mustObject(t, l, "y", "/vault/a", 2)
	mustObject(t, l, "z", "/vault/a", 3)
	mustTrash(t, l, "b1", 10, "y", "x")
	mustTrash(t, l, "b2", 20, "z")
	entries := l.ListTrash()
	if len(entries) != 3 {
		t.Fatalf("trash listing size = %d, want 3", len(entries))
	}
	want := []string{"b1/x", "b1/y", "b2/z"}
	for i, w := range want {
		got := entries[i].BatchID + "/" + entries[i].ObjectID
		if got != w {
			t.Fatalf("trash entry %d = %q, want %q", i, got, w)
		}
	}
}

func TestQuotaStateBreakdown(t *testing.T) {
	l := newVault(t, 100, 100, 5)
	mustDir(t, l, "/vault/a")
	mustObject(t, l, "o1", "/vault/a", 10)
	mustObject(t, l, "o2", "/vault/a", 20)
	mustTrash(t, l, "b1", 10, "o2")
	q := l.GetQuota()
	if q.Total != 100 {
		t.Fatalf("quota total = %d, want 100", q.Total)
	}
	if q.Used != 30 || q.ActiveUsed != 10 || q.TrashUsed != 20 {
		t.Fatalf("quota breakdown = %+v, want used 30 with 10 active and 20 trashed", q)
	}
}
