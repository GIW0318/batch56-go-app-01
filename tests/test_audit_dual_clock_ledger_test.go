package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-audit-06"
)

const auditEpoch int64 = 1_000_000

func newLedger(t *testing.T) *impl.AuditDualClockLedger {
	t.Helper()
	l, err := impl.NewAuditDualClockLedger(auditEpoch)
	if err != nil {
		t.Fatalf("NewAuditDualClockLedger failed: %v", err)
	}
	return l
}

func appendEntry(t *testing.T, l *impl.AuditDualClockLedger, tenantID, entryID string, eventAt int64) impl.AuditEntry {
	t.Helper()
	e, err := l.AppendWithEventTime(tenantID, entryID, eventAt, "op="+entryID)
	if err != nil {
		t.Fatalf("AppendWithEventTime(%q, %q, %d) failed: %v", tenantID, entryID, eventAt, err)
	}
	return e
}

func TestNewLedgerRejectsNegativeEpoch(t *testing.T) {
	if _, err := impl.NewAuditDualClockLedger(-1); !errors.Is(err, impl.ErrInvalidEpoch) {
		t.Fatalf("negative epoch error = %v, want ErrInvalidEpoch", err)
	}
}

func TestAppendRejectsEmptyTenantOrEntry(t *testing.T) {
	l := newLedger(t)
	if _, err := l.AppendWithEventTime("", "e1", 10, ""); !errors.Is(err, impl.ErrInvalidEntry) {
		t.Fatalf("empty tenant error = %v, want ErrInvalidEntry", err)
	}
	if _, err := l.AppendWithEventTime("t1", "", 10, ""); !errors.Is(err, impl.ErrInvalidEntry) {
		t.Fatalf("empty entry error = %v, want ErrInvalidEntry", err)
	}
}

func TestAppendRejectsDuplicateEntryID(t *testing.T) {
	l := newLedger(t)
	appendEntry(t, l, "t1", "e1", 100)
	if _, err := l.AppendWithEventTime("t1", "e1", 200, "again"); !errors.Is(err, impl.ErrEntryExists) {
		t.Fatalf("duplicate entry error = %v, want ErrEntryExists", err)
	}
}

func TestAppendAssignsMonotonicIngestSeq(t *testing.T) {
	l := newLedger(t)
	appendEntry(t, l, "t1", "e1", 300)
	appendEntry(t, l, "t1", "e2", 100)
	appendEntry(t, l, "t1", "e3", 200)
	entries := l.Entries("t1")
	if len(entries) != 3 {
		t.Fatalf("entry count = %d, want 3", len(entries))
	}
	for i, e := range entries {
		if e.IngestSeq != int64(i+1) {
			t.Fatalf("entry %d ingest seq = %d, want %d", i, e.IngestSeq, i+1)
		}
		if e.IngestAt != auditEpoch+int64(i+1) {
			t.Fatalf("entry %d ingest time = %d, want %d", i, e.IngestAt, auditEpoch+int64(i+1))
		}
		if i > 0 && e.IngestAt <= entries[i-1].IngestAt {
			t.Fatalf("ingest time not increasing at entry %d", i)
		}
	}
}

func TestChainOrderFollowsIngestNotEventTime(t *testing.T) {
	l := newLedger(t)
	appendEntry(t, l, "t1", "late-event", 500)
	appendEntry(t, l, "t1", "early-event", 100)
	entries := l.Entries("t1")
	if len(entries) != 2 {
		t.Fatalf("entry count = %d, want 2", len(entries))
	}
	if entries[0].EntryID != "late-event" || entries[1].EntryID != "early-event" {
		t.Fatalf("chain order = [%s %s], want [late-event early-event]", entries[0].EntryID, entries[1].EntryID)
	}
}

func TestLateMarkedAgainstWatermark(t *testing.T) {
	l := newLedger(t)
	if _, err := l.AdvanceWatermark("t1", 1000); err != nil {
		t.Fatalf("AdvanceWatermark failed: %v", err)
	}
	before := appendEntry(t, l, "t1", "before", 900)
	equal := appendEntry(t, l, "t1", "equal", 1000)
	after := appendEntry(t, l, "t1", "after", 1001)
	if !before.Late {
		t.Fatalf("entry before watermark not marked late")
	}
	if equal.Late || after.Late {
		t.Fatalf("entry at or after watermark marked late: equal=%v after=%v", equal.Late, after.Late)
	}
	late := l.ListLate("t1")
	if len(late) != 1 || late[0].EntryID != "before" {
		t.Fatalf("late list = %+v, want only entry before", late)
	}
}

func TestLateEntryDoesNotRegressWatermark(t *testing.T) {
	l := newLedger(t)
	if _, err := l.AdvanceWatermark("t1", 1000); err != nil {
		t.Fatalf("AdvanceWatermark failed: %v", err)
	}
	appendEntry(t, l, "t1", "late", 700)
	wm, err := l.GetWatermark("t1")
	if err != nil {
		t.Fatalf("GetWatermark failed: %v", err)
	}
	if wm != 1000 {
		t.Fatalf("watermark after late entry = %d, want 1000", wm)
	}
}

func TestAdvanceWatermarkIsMonotonic(t *testing.T) {
	l := newLedger(t)
	if wm, err := l.AdvanceWatermark("t1", 1000); err != nil || wm != 1000 {
		t.Fatalf("first advance = (%d, %v), want (1000, nil)", wm, err)
	}
	if wm, err := l.AdvanceWatermark("t1", 500); err != nil || wm != 1000 {
		t.Fatalf("backward advance = (%d, %v), want (1000, nil)", wm, err)
	}
	if wm, err := l.AdvanceWatermark("t1", 1500); err != nil || wm != 1500 {
		t.Fatalf("forward advance = (%d, %v), want (1500, nil)", wm, err)
	}
}

func TestQueryByEventRangeSortsEvents(t *testing.T) {
	l := newLedger(t)
	appendEntry(t, l, "t1", "e1", 300)
	appendEntry(t, l, "t1", "e2", 100)
	appendEntry(t, l, "t1", "e3", 200)
	got, err := l.QueryByEventRange("t1", 50, 400)
	if err != nil {
		t.Fatalf("QueryByEventRange failed: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("range entry count = %d, want 3", len(got))
	}
	want := []int64{100, 200, 300}
	for i, w := range want {
		if got[i].EventAt != w {
			t.Fatalf("range entry %d event time = %d, want %d", i, got[i].EventAt, w)
		}
	}
}

func TestQueryByIngestRangeUsesIngestOrder(t *testing.T) {
	l := newLedger(t)
	appendEntry(t, l, "t1", "e1", 300)
	appendEntry(t, l, "t1", "e2", 100)
	appendEntry(t, l, "t1", "e3", 200)
	all, err := l.QueryByIngestRange("t1", 1, 3)
	if err != nil {
		t.Fatalf("QueryByIngestRange(1,3) failed: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("ingest range count = %d, want 3", len(all))
	}
	want := []string{"e1", "e2", "e3"}
	for i, id := range want {
		if all[i].EntryID != id {
			t.Fatalf("ingest order %d = %q, want %q", i, all[i].EntryID, id)
		}
	}
	middle, err := l.QueryByIngestRange("t1", 2, 2)
	if err != nil {
		t.Fatalf("QueryByIngestRange(2,2) failed: %v", err)
	}
	if len(middle) != 1 || middle[0].EntryID != "e2" {
		t.Fatalf("middle ingest range = %+v, want only e2", middle)
	}
}

func TestReclassifyLateChangesMarkOnly(t *testing.T) {
	l := newLedger(t)
	if _, err := l.AdvanceWatermark("t1", 1000); err != nil {
		t.Fatalf("AdvanceWatermark failed: %v", err)
	}
	appendEntry(t, l, "t1", "late-one", 900)
	updated, err := l.ReclassifyLate("t1", "late-one", false)
	if err != nil {
		t.Fatalf("ReclassifyLate failed: %v", err)
	}
	if updated.Late {
		t.Fatalf("reclassified entry still late")
	}
	if got := len(l.ListLate("t1")); got != 0 {
		t.Fatalf("late list after reclassify = %d, want 0", got)
	}
	if got, err := l.Count("t1"); err != nil || got != 1 {
		t.Fatalf("entry count after reclassify = (%d, %v), want (1, nil)", got, err)
	}
	chain, err := l.QueryByIngestRange("t1", 1, 1)
	if err != nil {
		t.Fatalf("QueryByIngestRange failed: %v", err)
	}
	if len(chain) != 1 || chain[0].EntryID != "late-one" || chain[0].IngestSeq != 1 {
		t.Fatalf("chain after reclassify = %+v, want original position", chain)
	}
}

func TestReclassifyRejectsUnknownEntry(t *testing.T) {
	l := newLedger(t)
	appendEntry(t, l, "t1", "e1", 100)
	if _, err := l.ReclassifyLate("t1", "missing", true); !errors.Is(err, impl.ErrEntryNotFound) {
		t.Fatalf("unknown reclassify error = %v, want ErrEntryNotFound", err)
	}
}

func TestSnapshotWatermarkReportsCurrentValues(t *testing.T) {
	l := newLedger(t)
	appendEntry(t, l, "t1", "e1", 100)
	appendEntry(t, l, "t1", "e2", 200)
	if _, err := l.AdvanceWatermark("t1", 800); err != nil {
		t.Fatalf("AdvanceWatermark failed: %v", err)
	}
	snap, err := l.SnapshotWatermark("t1", 5000)
	if err != nil {
		t.Fatalf("SnapshotWatermark failed: %v", err)
	}
	if snap.TenantID != "t1" {
		t.Fatalf("snapshot tenant = %q, want t1", snap.TenantID)
	}
	if snap.Watermark != 800 {
		t.Fatalf("snapshot watermark = %d, want 800", snap.Watermark)
	}
	if snap.EntryCount != 2 {
		t.Fatalf("snapshot entry count = %d, want 2", snap.EntryCount)
	}
	if snap.ExportedAt != 5000 {
		t.Fatalf("snapshot export time = %d, want 5000", snap.ExportedAt)
	}
	digest, err := l.ChainDigest("t1")
	if err != nil {
		t.Fatalf("ChainDigest failed: %v", err)
	}
	if snap.Digest == "" || snap.Digest != digest {
		t.Fatalf("snapshot digest = %q, want chain digest %q", snap.Digest, digest)
	}
}

func TestTenantIsolation(t *testing.T) {
	l := newLedger(t)
	if _, err := l.AdvanceWatermark("tenant-a", 100); err != nil {
		t.Fatalf("advance tenant-a failed: %v", err)
	}
	if _, err := l.AdvanceWatermark("tenant-b", 200); err != nil {
		t.Fatalf("advance tenant-b failed: %v", err)
	}
	a := appendEntry(t, l, "tenant-a", "a1", 150)
	b := appendEntry(t, l, "tenant-b", "b1", 150)
	if a.Late {
		t.Fatalf("tenant-a entry marked late")
	}
	if !b.Late {
		t.Fatalf("tenant-b entry not marked late")
	}
	if got := len(l.ListLate("tenant-a")); got != 0 {
		t.Fatalf("tenant-a late count = %d, want 0", got)
	}
	if got := len(l.ListLate("tenant-b")); got != 1 {
		t.Fatalf("tenant-b late count = %d, want 1", got)
	}
	if got, err := l.Count("tenant-a"); err != nil || got != 1 {
		t.Fatalf("tenant-a count = (%d, %v), want (1, nil)", got, err)
	}
	if got, err := l.Count("tenant-b"); err != nil || got != 1 {
		t.Fatalf("tenant-b count = (%d, %v), want (1, nil)", got, err)
	}
}

func TestConcurrentAppendAssignsUniqueSeq(t *testing.T) {
	l := newLedger(t)
	const workers = 16
	const perWorker = 10
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				id := "e-" + string(rune('a'+worker)) + "-" + string(rune('0'+i))
				if _, err := l.AppendWithEventTime("t1", id, int64(worker*100+i), ""); err != nil {
					t.Errorf("concurrent append failed: %v", err)
					return
				}
			}
		}(w)
	}
	wg.Wait()
	count, err := l.Count("t1")
	if err != nil {
		t.Fatalf("Count failed: %v", err)
	}
	if count != workers*perWorker {
		t.Fatalf("concurrent entry count = %d, want %d", count, workers*perWorker)
	}
	seen := map[int64]bool{}
	for _, e := range l.Entries("t1") {
		if seen[e.IngestSeq] {
			t.Fatalf("duplicate ingest seq %d", e.IngestSeq)
		}
		seen[e.IngestSeq] = true
	}
	if len(seen) != workers*perWorker {
		t.Fatalf("unique ingest seq = %d, want %d", len(seen), workers*perWorker)
	}
}
