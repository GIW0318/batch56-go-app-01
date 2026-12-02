package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-audit-02"
)

func mustReconciler(t *testing.T) *impl.AuditAnchorReconciler {
	t.Helper()
	return impl.NewAuditAnchorReconciler()
}

func mustRegister(t *testing.T, r *impl.AuditAnchorReconciler, objectID string, version int, at int64) {
	t.Helper()
	if _, err := r.RegisterVersion(objectID, version, at); err != nil {
		t.Fatalf("register %s v%d: %v", objectID, version, err)
	}
}

func mustAnchor(t *testing.T, r *impl.AuditAnchorReconciler, entryID, objectID string, version int, at int64) {
	t.Helper()
	if _, err := r.AnchorEntry(entryID, objectID, version, at); err != nil {
		t.Fatalf("anchor %s: %v", entryID, err)
	}
}

func TestNewReconcilerStartsEmpty(t *testing.T) {
	r := mustReconciler(t)
	if got := r.VersionCount(); got != 0 {
		t.Fatalf("want 0 versions, got %d", got)
	}
	if got := r.EntryCount(); got != 0 {
		t.Fatalf("want 0 entries, got %d", got)
	}
	if got := r.SnapshotSeq(); got != 0 {
		t.Fatalf("want seq 0, got %d", got)
	}
	report, err := r.Reconcile(0)
	if err != nil {
		t.Fatalf("reconcile empty: %v", err)
	}
	if report.SnapshotSeq != 0 || report.Matched != 0 || len(report.Missing) != 0 || len(report.Dangling) != 0 {
		t.Fatalf("empty report = %+v", report)
	}
	if len(r.ListMissing()) != 0 || len(r.ListDangling()) != 0 {
		t.Fatalf("empty lists must stay empty")
	}
}

func TestRegisterVersionRejectsInvalidInput(t *testing.T) {
	r := mustReconciler(t)
	if _, err := r.RegisterVersion("", 1, 100); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("want ErrInvalidVersion for empty object, got %v", err)
	}
	if _, err := r.RegisterVersion("A", 0, 100); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("want ErrInvalidVersion for version 0, got %v", err)
	}
	if _, err := r.RegisterVersion("A", 1, 0); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("want ErrInvalidVersion for zero time, got %v", err)
	}
	if got := r.VersionCount(); got != 0 {
		t.Fatalf("invalid registrations must not count, got %d", got)
	}
}

func TestRegisterVersionAdvancesSnapshotAndRejectsDuplicate(t *testing.T) {
	r := mustReconciler(t)
	got, err := r.RegisterVersion("A", 1, 100)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if got.ObjectID != "A" || got.Version != 1 || got.OccurredAt != 100 {
		t.Fatalf("version = %+v", got)
	}
	if _, err := r.RegisterVersion("A", 1, 200); !errors.Is(err, impl.ErrDuplicateVersion) {
		t.Fatalf("want ErrDuplicateVersion, got %v", err)
	}
	if got := r.SnapshotSeq(); got != 1 {
		t.Fatalf("want seq 1, got %d", got)
	}
	if got := r.VersionCount(); got != 1 {
		t.Fatalf("want 1 version, got %d", got)
	}
}

func TestAnchorEntryRejectsInvalidEntry(t *testing.T) {
	r := mustReconciler(t)
	if _, err := r.AnchorEntry("", "A", 1, 100); !errors.Is(err, impl.ErrInvalidEntry) {
		t.Fatalf("want ErrInvalidEntry for empty id, got %v", err)
	}
	if _, err := r.AnchorEntry("e-1", "A", 0, 100); !errors.Is(err, impl.ErrInvalidEntry) {
		t.Fatalf("want ErrInvalidEntry for version 0, got %v", err)
	}
	mustRegister(t, r, "A", 1, 100)
	if _, err := r.AnchorEntry("e-1", "A", 1, 110); err != nil {
		t.Fatalf("anchor: %v", err)
	}
	if _, err := r.AnchorEntry("e-1", "A", 1, 120); !errors.Is(err, impl.ErrDuplicateEntry) {
		t.Fatalf("want ErrDuplicateEntry, got %v", err)
	}
	if got := r.EntryCount(); got != 1 {
		t.Fatalf("want 1 entry, got %d", got)
	}
}

func TestReconcileReportsMissingAndDangling(t *testing.T) {
	r := mustReconciler(t)
	mustRegister(t, r, "A", 1, 100)
	mustRegister(t, r, "A", 2, 200)
	mustRegister(t, r, "A", 3, 300)
	mustRegister(t, r, "B", 1, 150)
	mustRegister(t, r, "B", 2, 250)
	mustAnchor(t, r, "e-a1", "A", 1, 400)
	mustAnchor(t, r, "e-a2", "A", 2, 410)
	mustAnchor(t, r, "e-b2", "B", 2, 420)
	mustAnchor(t, r, "e-b9", "B", 9, 430)
	report, err := r.Reconcile(r.SnapshotSeq())
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if report.SnapshotSeq != r.SnapshotSeq() {
		t.Fatalf("report seq = %d, want %d", report.SnapshotSeq, r.SnapshotSeq())
	}
	if report.Matched != 3 {
		t.Fatalf("want 3 matched, got %d", report.Matched)
	}
	wantMissing := []impl.VersionRef{{ObjectID: "A", Version: 3}, {ObjectID: "B", Version: 1}}
	if len(report.Missing) != 2 {
		t.Fatalf("want 2 missing, got %+v", report.Missing)
	}
	for i, want := range wantMissing {
		if report.Missing[i] != want {
			t.Fatalf("missing[%d] = %+v, want %+v", i, report.Missing[i], want)
		}
	}
	if len(report.Dangling) != 1 {
		t.Fatalf("want 1 dangling, got %+v", report.Dangling)
	}
	wantDangling := impl.EntryRef{EntryID: "e-b9", ObjectID: "B", Version: 9}
	if report.Dangling[0] != wantDangling {
		t.Fatalf("dangling[0] = %+v", report.Dangling[0])
	}
}

func TestReconcileRejectsMovedSnapshot(t *testing.T) {
	r := mustReconciler(t)
	mustRegister(t, r, "A", 1, 100)
	seq := r.SnapshotSeq()
	mustAnchor(t, r, "e-1", "A", 1, 200)
	if _, err := r.Reconcile(seq); !errors.Is(err, impl.ErrSnapshotMoved) {
		t.Fatalf("want ErrSnapshotMoved, got %v", err)
	}
	report, err := r.Reconcile(r.SnapshotSeq())
	if err != nil {
		t.Fatalf("reconcile at latest: %v", err)
	}
	if report.Matched != 1 || len(report.Missing) != 0 {
		t.Fatalf("latest report = %+v", report)
	}
}

func TestReconcileListsMatchReport(t *testing.T) {
	r := mustReconciler(t)
	mustRegister(t, r, "A", 1, 100)
	mustRegister(t, r, "A", 2, 200)
	mustAnchor(t, r, "e-a1", "A", 1, 300)
	mustAnchor(t, r, "e-x", "A", 7, 310)
	report, err := r.Reconcile(r.SnapshotSeq())
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	missing := r.ListMissing()
	if len(missing) != len(report.Missing) || len(missing) != 1 || missing[0].Version != 2 {
		t.Fatalf("ListMissing = %+v, report = %+v", missing, report.Missing)
	}
	dangling := r.ListDangling()
	if len(dangling) != len(report.Dangling) || len(dangling) != 1 || dangling[0].EntryID != "e-x" {
		t.Fatalf("ListDangling = %+v, report = %+v", dangling, report.Dangling)
	}
	mustAnchor(t, r, "e-a2", "A", 2, 400)
	report2, err := r.Reconcile(r.SnapshotSeq())
	if err != nil {
		t.Fatalf("reconcile again: %v", err)
	}
	if len(report2.Missing) != 0 {
		t.Fatalf("second report missing = %+v", report2.Missing)
	}
	if len(report2.Dangling) != 1 {
		t.Fatalf("second report dangling = %+v", report2.Dangling)
	}
}

func TestListByObjectOrdersEntries(t *testing.T) {
	r := mustReconciler(t)
	mustRegister(t, r, "A", 1, 100)
	mustAnchor(t, r, "e-z", "A", 1, 300)
	mustAnchor(t, r, "e-b", "A", 1, 100)
	mustAnchor(t, r, "e-a", "A", 1, 100)
	entries := r.ListByObject("A")
	if len(entries) != 3 {
		t.Fatalf("want 3 entries, got %d", len(entries))
	}
	order := []string{"e-a", "e-b", "e-z"}
	for i, want := range order {
		if entries[i].EntryID != want {
			t.Fatalf("entries[%d] = %s, want %s", i, entries[i].EntryID, want)
		}
	}
	if got := r.ListByObject("B"); len(got) != 0 {
		t.Fatalf("unknown object must return no entries, got %+v", got)
	}
}

func TestBackfillNoteClearsMissing(t *testing.T) {
	r := mustReconciler(t)
	mustRegister(t, r, "A", 1, 100)
	mustRegister(t, r, "A", 2, 300)
	mustAnchor(t, r, "e-1", "A", 1, 400)
	report, err := r.Reconcile(r.SnapshotSeq())
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if len(report.Missing) != 1 || report.Missing[0].Version != 2 {
		t.Fatalf("missing before backfill = %+v", report.Missing)
	}
	note, err := r.BackfillNote("A", 2, 500)
	if err != nil {
		t.Fatalf("backfill: %v", err)
	}
	if !note.Applied || note.ObjectID != "A" || note.Version != 2 || note.RecordedAt != 500 || note.EntryID == "" {
		t.Fatalf("backfill note = %+v", note)
	}
	if got := r.BackfillCount("A"); got != 1 {
		t.Fatalf("want 1 backfill, got %d", got)
	}
	report, err = r.Reconcile(r.SnapshotSeq())
	if err != nil {
		t.Fatalf("reconcile after backfill: %v", err)
	}
	if len(report.Missing) != 0 || report.Matched != 2 || report.Backfilled != 1 {
		t.Fatalf("report after backfill = %+v", report)
	}
}

func TestBackfillKeepsOriginalVersionTime(t *testing.T) {
	r := mustReconciler(t)
	mustRegister(t, r, "A", 1, 100)
	mustRegister(t, r, "A", 2, 300)
	mustAnchor(t, r, "e-1", "A", 1, 400)
	if _, err := r.BackfillNote("A", 2, 900); err != nil {
		t.Fatalf("backfill: %v", err)
	}
	versions := r.VersionsFor("A")
	if len(versions) != 2 || versions[1].Version != 2 || versions[1].OccurredAt != 300 {
		t.Fatalf("versions after backfill = %+v", versions)
	}
	coverage, err := r.GetCoverage("A")
	if err != nil {
		t.Fatalf("coverage: %v", err)
	}
	if coverage.From != 100 || coverage.To != 300 || coverage.Anchored != 2 || coverage.Missing != 0 || coverage.Sealed {
		t.Fatalf("coverage = %+v", coverage)
	}
	if got := r.VersionCount(); got != 2 {
		t.Fatalf("backfill must not add versions, got %d", got)
	}
}

func TestBackfillRejectsSealedInterval(t *testing.T) {
	r := mustReconciler(t)
	mustRegister(t, r, "A", 1, 100)
	if err := r.SealPeriod("A", 1000, 2000); err != nil {
		t.Fatalf("seal: %v", err)
	}
	if _, err := r.BackfillNote("A", 1, 1500); !errors.Is(err, impl.ErrSealed) {
		t.Fatalf("want ErrSealed, got %v", err)
	}
	if got := r.BackfillCount("A"); got != 0 {
		t.Fatalf("sealed backfill must not be registered, got %d", got)
	}
	if _, err := r.BackfillNote("A", 9, 2500); !errors.Is(err, impl.ErrInvalidBackfill) {
		t.Fatalf("want ErrInvalidBackfill for unknown version, got %v", err)
	}
}

func TestSealPeriodValidatesRange(t *testing.T) {
	r := mustReconciler(t)
	mustRegister(t, r, "A", 1, 100)
	seq := r.SnapshotSeq()
	if err := r.SealPeriod("A", 0, 100); !errors.Is(err, impl.ErrInvalidSeal) {
		t.Fatalf("want ErrInvalidSeal for zero from, got %v", err)
	}
	if err := r.SealPeriod("A", 300, 200); !errors.Is(err, impl.ErrInvalidSeal) {
		t.Fatalf("want ErrInvalidSeal for inverted range, got %v", err)
	}
	if err := r.SealPeriod("B", 100, 200); !errors.Is(err, impl.ErrUnknownObject) {
		t.Fatalf("want ErrUnknownObject, got %v", err)
	}
	if err := r.SealPeriod("A", 100, 200); err != nil {
		t.Fatalf("seal: %v", err)
	}
	if got := r.SnapshotSeq(); got != seq+1 {
		t.Fatalf("seal must advance snapshot, got %d want %d", got, seq+1)
	}
	if err := r.SealPeriod("A", 300, 400); !errors.Is(err, impl.ErrAlreadySealed) {
		t.Fatalf("want ErrAlreadySealed, got %v", err)
	}
	coverage, err := r.GetCoverage("A")
	if err != nil {
		t.Fatalf("coverage: %v", err)
	}
	if !coverage.Sealed {
		t.Fatalf("coverage must report sealed")
	}
}

func TestGetCoverageRejectsUnknownObject(t *testing.T) {
	r := mustReconciler(t)
	if _, err := r.GetCoverage("Z"); !errors.Is(err, impl.ErrUnknownObject) {
		t.Fatalf("want ErrUnknownObject, got %v", err)
	}
	mustRegister(t, r, "A", 1, 100)
	mustRegister(t, r, "A", 2, 300)
	mustAnchor(t, r, "e-1", "A", 1, 400)
	coverage, err := r.GetCoverage("A")
	if err != nil {
		t.Fatalf("coverage: %v", err)
	}
	if coverage.From != 100 || coverage.To != 100 || coverage.Anchored != 1 || coverage.Missing != 1 {
		t.Fatalf("coverage = %+v", coverage)
	}
	if coverage.ObjectID != "A" || coverage.Sealed {
		t.Fatalf("coverage identity = %+v", coverage)
	}
}

func TestReconcileCountsStayConsistent(t *testing.T) {
	r := mustReconciler(t)
	mustRegister(t, r, "A", 1, 100)
	mustRegister(t, r, "A", 2, 200)
	mustRegister(t, r, "A", 3, 300)
	mustRegister(t, r, "B", 1, 150)
	mustRegister(t, r, "B", 2, 250)
	mustAnchor(t, r, "e-a1", "A", 1, 400)
	mustAnchor(t, r, "e-a2", "A", 2, 410)
	mustAnchor(t, r, "e-b2", "B", 2, 420)
	mustAnchor(t, r, "e-b9", "B", 9, 430)
	report, err := r.Reconcile(r.SnapshotSeq())
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if report.Matched+len(report.Missing) != r.VersionCount() {
		t.Fatalf("matched+missing = %d, want %d", report.Matched+len(report.Missing), r.VersionCount())
	}
	if report.Matched+len(report.Dangling) != r.EntryCount() {
		t.Fatalf("matched+dangling = %d, want %d", report.Matched+len(report.Dangling), r.EntryCount())
	}
	if report.Backfilled != 0 {
		t.Fatalf("want 0 backfilled, got %d", report.Backfilled)
	}
}

func TestConcurrentAnchorKeepsCountsConsistent(t *testing.T) {
	r := mustReconciler(t)
	const versions = 50
	for i := 1; i <= versions; i++ {
		mustRegister(t, r, "bulk", i, int64(1000+i))
	}
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < 5; i++ {
				version := w*5 + i + 1
				r.AnchorEntry(fmt.Sprintf("e-%d-%d", w, i), "bulk", version, int64(5000+w*10+i))
			}
		}(w)
	}
	for w := 0; w < 2; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				r.Reconcile(r.SnapshotSeq())
			}
		}()
	}
	wg.Wait()
	if got := r.VersionCount(); got != versions {
		t.Fatalf("want %d versions, got %d", versions, got)
	}
	if got := r.EntryCount(); got != 40 {
		t.Fatalf("want 40 entries, got %d", got)
	}
	report, err := r.Reconcile(r.SnapshotSeq())
	if err != nil {
		t.Fatalf("final reconcile: %v", err)
	}
	if report.Matched != 40 || len(report.Missing) != versions-40 || len(report.Dangling) != 0 {
		t.Fatalf("final report = %+v", report)
	}
	if report.Matched+len(report.Missing) != r.VersionCount() || report.Matched+len(report.Dangling) != r.EntryCount() {
		t.Fatalf("count invariant broken: %+v", report)
	}
}
