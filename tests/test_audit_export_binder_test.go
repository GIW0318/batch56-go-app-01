package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-audit-05"
)

func newBinder(t *testing.T, maxPages, maxEntries, pageSize int) *impl.AuditExportBinder {
	t.Helper()
	b := impl.NewAuditExportBinder(maxPages, maxEntries, pageSize)
	if b == nil {
		t.Fatalf("NewAuditExportBinder returned nil")
	}
	return b
}

func mustAppend(t *testing.T, b *impl.AuditExportBinder, tenant, payload string) impl.Entry {
	t.Helper()
	entry, err := b.AppendEntry(tenant, payload)
	if err != nil {
		t.Fatalf("AppendEntry(%q, %q) failed: %v", tenant, payload, err)
	}
	if entry.ID == "" {
		t.Fatalf("AppendEntry(%q, %q) returned an empty id", tenant, payload)
	}
	return entry
}

func mustStart(t *testing.T, b *impl.AuditExportBinder, exportID string, tenants ...string) impl.Manifest {
	t.Helper()
	manifest, err := b.StartExport(exportID, tenants)
	if err != nil {
		t.Fatalf("StartExport(%q, %v) failed: %v", exportID, tenants, err)
	}
	return manifest
}

func mustNextPage(t *testing.T, b *impl.AuditExportBinder, exportID string) impl.Page {
	t.Helper()
	page, err := b.NextPage(exportID)
	if err != nil {
		t.Fatalf("NextPage(%q) failed: %v", exportID, err)
	}
	return page
}

func mustManifest(t *testing.T, b *impl.AuditExportBinder, exportID string) impl.Manifest {
	t.Helper()
	manifest, err := b.GetManifest(exportID)
	if err != nil {
		t.Fatalf("GetManifest(%q) failed: %v", exportID, err)
	}
	return manifest
}

func TestStartExportPinsChainHeads(t *testing.T) {
	b := newBinder(t, 10, 100, 2)
	mustAppend(t, b, "t1", "first")
	mustAppend(t, b, "t1", "second")
	head := b.ChainHead("t1")
	manifest := mustStart(t, b, "exp-1", "t1")
	if manifest.TenantHeads["t1"] != head || head == "" {
		t.Fatalf("pinned head = %q, want current head %q", manifest.TenantHeads["t1"], head)
	}
	if manifest.TotalEntries != 2 || manifest.State != impl.ExportPaging || manifest.Sealed {
		t.Fatalf("manifest = %+v, want paging with 2 pinned entries", manifest)
	}
}

func TestStartExportRejectsUnknownTenant(t *testing.T) {
	b := newBinder(t, 10, 100, 2)
	if _, err := b.StartExport("exp-1", []string{"ghost"}); !errors.Is(err, impl.ErrUnknownTenant) {
		t.Fatalf("unknown tenant error = %v, want ErrUnknownTenant", err)
	}
}

func TestStartExportRejectsEmptyTenants(t *testing.T) {
	b := newBinder(t, 10, 100, 2)
	if _, err := b.StartExport("exp-1", nil); !errors.Is(err, impl.ErrNoTenants) {
		t.Fatalf("empty tenant list error = %v, want ErrNoTenants", err)
	}
}

func TestStartExportRejectsDuplicateExport(t *testing.T) {
	b := newBinder(t, 10, 100, 2)
	mustAppend(t, b, "t1", "only")
	mustStart(t, b, "exp-1", "t1")
	if _, err := b.StartExport("exp-1", []string{"t1"}); !errors.Is(err, impl.ErrExportExists) {
		t.Fatalf("duplicate export error = %v, want ErrExportExists", err)
	}
}

func TestStartExportRejectsEntryOverLimit(t *testing.T) {
	b := newBinder(t, 10, 1, 2)
	mustAppend(t, b, "t1", "first")
	mustAppend(t, b, "t1", "second")
	if _, err := b.StartExport("exp-1", []string{"t1"}); !errors.Is(err, impl.ErrEntryLimit) {
		t.Fatalf("entry limit error = %v, want ErrEntryLimit", err)
	}
}

func TestNextPageReadsOnlyPinnedRange(t *testing.T) {
	b := newBinder(t, 10, 100, 10)
	first := mustAppend(t, b, "t1", "first")
	second := mustAppend(t, b, "t1", "second")
	mustStart(t, b, "exp-1", "t1")
	mustAppend(t, b, "t1", "after-start")
	page := mustNextPage(t, b, "exp-1")
	if len(page.Entries) != 2 {
		t.Fatalf("page entries = %d, want 2 pinned entries", len(page.Entries))
	}
	if page.Entries[0].ID != first.ID || page.Entries[1].ID != second.ID {
		t.Fatalf("page entries = %+v, want only the pinned pair", page.Entries)
	}
	if page.Cumulative != 2 {
		t.Fatalf("cumulative = %d, want 2", page.Cumulative)
	}
	if _, err := b.NextPage("exp-1"); !errors.Is(err, impl.ErrNoMorePages) {
		t.Fatalf("extra page error = %v, want ErrNoMorePages", err)
	}
}

func TestNextPageCumulativeAndPages(t *testing.T) {
	b := newBinder(t, 10, 100, 2)
	for i := 0; i < 5; i++ {
		mustAppend(t, b, "t1", "row")
	}
	mustStart(t, b, "exp-1", "t1")
	first := mustNextPage(t, b, "exp-1")
	second := mustNextPage(t, b, "exp-1")
	third := mustNextPage(t, b, "exp-1")
	if len(first.Entries) != 2 || first.Cumulative != 2 {
		t.Fatalf("first page = %+v, want 2 entries with cumulative 2", first)
	}
	if len(second.Entries) != 2 || second.Cumulative != 4 {
		t.Fatalf("second page = %+v, want 2 entries with cumulative 4", second)
	}
	if len(third.Entries) != 1 || third.Cumulative != 5 {
		t.Fatalf("third page = %+v, want 1 entry with cumulative 5", third)
	}
	if first.TailDigest == "" || second.TailDigest == "" || third.TailDigest == "" {
		t.Fatalf("page tail digests must not be empty")
	}
}

func TestNextPagePageLimit(t *testing.T) {
	b := newBinder(t, 1, 100, 1)
	for i := 0; i < 3; i++ {
		mustAppend(t, b, "t1", "row")
	}
	mustStart(t, b, "exp-1", "t1")
	mustNextPage(t, b, "exp-1")
	if _, err := b.NextPage("exp-1"); !errors.Is(err, impl.ErrPageLimit) {
		t.Fatalf("second page error = %v, want ErrPageLimit", err)
	}
}

func TestNextPageNoMorePages(t *testing.T) {
	b := newBinder(t, 10, 100, 5)
	mustAppend(t, b, "t1", "one")
	mustAppend(t, b, "t1", "two")
	mustStart(t, b, "exp-1", "t1")
	page := mustNextPage(t, b, "exp-1")
	if len(page.Entries) != 2 {
		t.Fatalf("page entries = %d, want 2", len(page.Entries))
	}
	if _, err := b.NextPage("exp-1"); !errors.Is(err, impl.ErrNoMorePages) {
		t.Fatalf("page after the end error = %v, want ErrNoMorePages", err)
	}
}

func TestInvalidatePageVoidsAndResumeRestarts(t *testing.T) {
	b := newBinder(t, 10, 100, 2)
	for i := 0; i < 5; i++ {
		mustAppend(t, b, "t1", "row")
	}
	manifest := mustStart(t, b, "exp-1", "t1")
	mustNextPage(t, b, "exp-1")
	second := mustNextPage(t, b, "exp-1")
	voided, err := b.InvalidatePage("exp-1", second.No, "chain break")
	if err != nil {
		t.Fatalf("InvalidatePage failed: %v", err)
	}
	if voided.Status != impl.PageVoided || voided.Reason != "chain break" {
		t.Fatalf("voided page = %+v, want voided with reason", voided)
	}
	if _, err := b.Resume("exp-1", manifest.TenantHeads); err != nil {
		t.Fatalf("Resume after invalidation failed: %v", err)
	}
	redo := mustNextPage(t, b, "exp-1")
	if redo.Entries[0].ID != second.Entries[0].ID || redo.Cumulative != second.Cumulative {
		t.Fatalf("re-exported page = %+v, want restart at %+v", redo, second)
	}
	pages := b.ListPages("exp-1")
	if len(pages) != 3 {
		t.Fatalf("page count = %d, want 3", len(pages))
	}
	if pages[1].Status != impl.PageVoided || pages[1].Reason != "chain break" {
		t.Fatalf("listed page = %+v, want the voided page kept with its reason", pages[1])
	}
	if pages[0].Status != impl.PageTaken || pages[2].Status != impl.PageTaken {
		t.Fatalf("listed pages = %+v, want first and last taken", pages)
	}
}

func TestResumeWithDivergedHeadRejected(t *testing.T) {
	b := newBinder(t, 10, 100, 2)
	mustAppend(t, b, "t1", "pinned")
	manifest := mustStart(t, b, "exp-1", "t1")
	mustAppend(t, b, "t1", "late")
	heads := map[string]string{"t1": b.ChainHead("t1")}
	if _, err := b.Resume("exp-1", heads); !errors.Is(err, impl.ErrChainDiverged) {
		t.Fatalf("diverged resume error = %v, want ErrChainDiverged", err)
	}
	after := mustManifest(t, b, "exp-1")
	if after.TotalEntries != manifest.TotalEntries || after.Sealed != manifest.Sealed {
		t.Fatalf("manifest after rejection = %+v, want unchanged %+v", after, manifest)
	}
}

func TestSealBlocksFurtherPages(t *testing.T) {
	b := newBinder(t, 10, 100, 2)
	mustAppend(t, b, "t1", "one")
	mustAppend(t, b, "t1", "two")
	mustStart(t, b, "exp-1", "t1")
	page := mustNextPage(t, b, "exp-1")
	sealed, err := b.SealManifest("exp-1")
	if err != nil {
		t.Fatalf("SealManifest failed: %v", err)
	}
	if !sealed.Sealed || sealed.State != impl.ExportSealed {
		t.Fatalf("sealed manifest = %+v, want sealed state", sealed)
	}
	if _, err := b.NextPage("exp-1"); !errors.Is(err, impl.ErrExportClosed) {
		t.Fatalf("page after seal error = %v, want ErrExportClosed", err)
	}
	if _, err := b.InvalidatePage("exp-1", page.No, "late"); !errors.Is(err, impl.ErrExportClosed) {
		t.Fatalf("invalidate after seal error = %v, want ErrExportClosed", err)
	}
	if _, err := b.Resume("exp-1", sealed.TenantHeads); !errors.Is(err, impl.ErrExportClosed) {
		t.Fatalf("resume after seal error = %v, want ErrExportClosed", err)
	}
	if _, err := b.SealManifest("exp-1"); !errors.Is(err, impl.ErrExportClosed) {
		t.Fatalf("second seal error = %v, want ErrExportClosed", err)
	}
}

func TestCancelExportBlocksFurtherPages(t *testing.T) {
	b := newBinder(t, 10, 100, 2)
	mustAppend(t, b, "t1", "one")
	mustStart(t, b, "exp-1", "t1")
	if err := b.CancelExport("exp-1"); err != nil {
		t.Fatalf("CancelExport failed: %v", err)
	}
	if state := b.ExportState("exp-1"); state != impl.ExportCancelled {
		t.Fatalf("state = %q, want %q", state, impl.ExportCancelled)
	}
	if _, err := b.NextPage("exp-1"); !errors.Is(err, impl.ErrExportClosed) {
		t.Fatalf("page after cancel error = %v, want ErrExportClosed", err)
	}
	if _, err := b.SealManifest("exp-1"); !errors.Is(err, impl.ErrExportClosed) {
		t.Fatalf("seal after cancel error = %v, want ErrExportClosed", err)
	}
}

func TestUnknownPageAndExportRejected(t *testing.T) {
	b := newBinder(t, 10, 100, 2)
	mustAppend(t, b, "t1", "one")
	mustStart(t, b, "exp-1", "t1")
	if _, err := b.InvalidatePage("exp-1", 99, "late"); !errors.Is(err, impl.ErrPageNotFound) {
		t.Fatalf("unknown page error = %v, want ErrPageNotFound", err)
	}
	if _, err := b.GetManifest("exp-missing"); !errors.Is(err, impl.ErrExportNotFound) {
		t.Fatalf("unknown export error = %v, want ErrExportNotFound", err)
	}
	if _, err := b.NextPage("exp-missing"); !errors.Is(err, impl.ErrExportNotFound) {
		t.Fatalf("unknown export page error = %v, want ErrExportNotFound", err)
	}
}

func TestConcurrentNextPageAssignsUniquePages(t *testing.T) {
	b := newBinder(t, 20, 100, 1)
	for i := 0; i < 10; i++ {
		mustAppend(t, b, "t1", "row")
	}
	mustStart(t, b, "exp-1", "t1")
	const workers = 10
	pages := make([]impl.Page, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			page, err := b.NextPage("exp-1")
			if err != nil {
				errs[idx] = err
				return
			}
			pages[idx] = page
		}(i)
	}
	wg.Wait()
	numbers := map[int]bool{}
	cumulative := map[int64]bool{}
	entryIDs := map[string]bool{}
	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d failed: %v", i, errs[i])
		}
		if len(pages[i].Entries) != 1 {
			t.Fatalf("worker %d page = %+v, want one entry", i, pages[i])
		}
		if numbers[pages[i].No] {
			t.Fatalf("page number %d assigned twice", pages[i].No)
		}
		numbers[pages[i].No] = true
		if cumulative[pages[i].Cumulative] {
			t.Fatalf("cumulative %d assigned twice", pages[i].Cumulative)
		}
		cumulative[pages[i].Cumulative] = true
		if entryIDs[pages[i].Entries[0].ID] {
			t.Fatalf("entry %q delivered twice", pages[i].Entries[0].ID)
		}
		entryIDs[pages[i].Entries[0].ID] = true
	}
	if len(numbers) != workers || len(cumulative) != workers || len(entryIDs) != workers {
		t.Fatalf("unique pages=%d cumulative=%d entries=%d, want %d each",
			len(numbers), len(cumulative), len(entryIDs), workers)
	}
}
