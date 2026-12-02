package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-catalog-01"
)

func newMerger(t *testing.T) *impl.DuplicateMasterMerger {
	t.Helper()
	m := impl.NewDuplicateMasterMerger()
	if m == nil {
		t.Fatal("NewDuplicateMasterMerger returned nil")
	}
	return m
}

func mustMaster(t *testing.T, m *impl.DuplicateMasterMerger, code, brand, spec, barcode, title, category string) impl.Master {
	t.Helper()
	master, err := m.RegisterMaster(code, brand, spec, barcode, title, category)
	if err != nil {
		t.Fatalf("RegisterMaster(%q) failed: %v", code, err)
	}
	return master
}

func mustPropose(t *testing.T, m *impl.DuplicateMasterMerger, codeA, codeB string, at int64) impl.Candidate {
	t.Helper()
	candidate, err := m.ProposeCandidate(codeA, codeB, at)
	if err != nil {
		t.Fatalf("ProposeCandidate(%q, %q) failed: %v", codeA, codeB, err)
	}
	return candidate
}

func mustMerge(t *testing.T, m *impl.DuplicateMasterMerger, candidateID string, at int64) impl.MergeRecord {
	t.Helper()
	record, err := m.MergeMaster(candidateID, at)
	if err != nil {
		t.Fatalf("MergeMaster(%q) failed: %v", candidateID, err)
	}
	return record
}

func mustGetMaster(t *testing.T, m *impl.DuplicateMasterMerger, code string) impl.Master {
	t.Helper()
	master, err := m.GetMaster(code)
	if err != nil {
		t.Fatalf("GetMaster(%q) failed: %v", code, err)
	}
	return master
}

func TestRegisterMasterValidatesCode(t *testing.T) {
	m := newMerger(t)
	master := mustMaster(t, m, "SKU-A", "Acme", "500g", "6901", "Green Tea", "drink")
	if master.Code != "SKU-A" || master.State != impl.MasterActive || master.MergedInto != "" {
		t.Fatalf("registered master = %+v, want an active record", master)
	}
	if _, err := m.RegisterMaster("SKU-A", "Acme", "500g", "6901", "Other", "drink"); !errors.Is(err, impl.ErrCodeExists) {
		t.Fatalf("duplicate code error = %v, want ErrCodeExists", err)
	}
	if _, err := m.RegisterMaster("", "Acme", "500g", "6901", "Other", "drink"); !errors.Is(err, impl.ErrInvalidCode) {
		t.Fatalf("blank code error = %v, want ErrInvalidCode", err)
	}
	stored := mustGetMaster(t, m, "SKU-A")
	if stored.Barcode != "6901" || stored.Brand != "Acme" {
		t.Fatalf("stored master = %+v, want the registered fields", stored)
	}
	if _, err := m.GetMaster("SKU-GHOST"); !errors.Is(err, impl.ErrCodeNotFound) {
		t.Fatalf("unknown code error = %v, want ErrCodeNotFound", err)
	}
}

func TestStrongKeyPairIsQueuedAutomatically(t *testing.T) {
	m := newMerger(t)
	mustMaster(t, m, "SKU-A", "Acme", "500g", "6901", "Green Tea", "drink")
	mustMaster(t, m, "SKU-B", "Acme", "500g", "6901", "Green Tea Bag", "drink")
	candidate := mustPropose(t, m, "SKU-A", "SKU-B", 10)
	if candidate.Strength != impl.CandidateStrong || candidate.State != impl.CandidateQueued {
		t.Fatalf("candidate = %+v, want a strong key queued for merge", candidate)
	}
	if candidate.CandidateID == "" || candidate.StrongKey == "" {
		t.Fatalf("candidate = %+v, want an id and a computed strong key", candidate)
	}
	if candidates := m.ListCandidates(); len(candidates) != 1 {
		t.Fatalf("candidate count = %d, want 1", len(candidates))
	}
}

func TestWeakKeyPairIsOnlySuggested(t *testing.T) {
	m := newMerger(t)
	mustMaster(t, m, "SKU-A", "Acme", "500g", "6901", "Green Tea", "drink")
	mustMaster(t, m, "SKU-B", "Acme", "500g", "6902", "Green Tea", "drink")
	candidate := mustPropose(t, m, "SKU-A", "SKU-B", 10)
	if candidate.Strength != impl.CandidateWeak || candidate.State != impl.CandidateSuggested {
		t.Fatalf("candidate = %+v, want a weak key held for review", candidate)
	}
}

func TestClassifyStrongKeyReturnsStrength(t *testing.T) {
	m := newMerger(t)
	mustMaster(t, m, "SKU-A", "Acme", "500g", "6901", "Green Tea", "drink")
	mustMaster(t, m, "SKU-B", "Acme", "500g", "6901", "Green Tea Bag", "drink")
	mustMaster(t, m, "SKU-C", "Acme", "500g", "6902", "Green Tea", "drink")
	strong := mustPropose(t, m, "SKU-A", "SKU-B", 10)
	weak := mustPropose(t, m, "SKU-A", "SKU-C", 20)
	got, err := m.ClassifyStrongKey(strong.CandidateID)
	if err != nil {
		t.Fatalf("ClassifyStrongKey failed: %v", err)
	}
	if got != impl.CandidateStrong {
		t.Fatalf("strong candidate classified as %q, want %q", got, impl.CandidateStrong)
	}
	got, err = m.ClassifyStrongKey(weak.CandidateID)
	if err != nil {
		t.Fatalf("ClassifyStrongKey failed: %v", err)
	}
	if got != impl.CandidateWeak {
		t.Fatalf("weak candidate classified as %q, want %q", got, impl.CandidateWeak)
	}
	if _, err := m.ClassifyStrongKey("candidate-ghost"); !errors.Is(err, impl.ErrCandidateNotFound) {
		t.Fatalf("unknown candidate error = %v, want ErrCandidateNotFound", err)
	}
}

func TestQueueManualReviewMovesWeakCandidate(t *testing.T) {
	m := newMerger(t)
	mustMaster(t, m, "SKU-A", "Acme", "500g", "6901", "Green Tea", "drink")
	mustMaster(t, m, "SKU-B", "Acme", "500g", "6902", "Green Tea", "drink")
	mustMaster(t, m, "SKU-C", "Acme", "500g", "6901", "Green Tea", "drink")
	weak := mustPropose(t, m, "SKU-A", "SKU-B", 10)
	queued, err := m.QueueManualReview(weak.CandidateID, 20)
	if err != nil {
		t.Fatalf("QueueManualReview failed: %v", err)
	}
	if queued.State != impl.CandidateManual {
		t.Fatalf("candidate state = %q, want %q", queued.State, impl.CandidateManual)
	}
	strong := mustPropose(t, m, "SKU-A", "SKU-C", 30)
	if _, err := m.QueueManualReview(strong.CandidateID, 40); !errors.Is(err, impl.ErrNotWeakKey) {
		t.Fatalf("manual review of a strong candidate error = %v, want ErrNotWeakKey", err)
	}
}

func TestMergeMigratesMappingsAndPrices(t *testing.T) {
	m := newMerger(t)
	mustMaster(t, m, "SKU-A", "Acme", "500g", "6901", "Green Tea", "drink")
	mustMaster(t, m, "SKU-B", "Acme", "500g", "6901", "Green Tea Bag", "drink")
	if err := m.AddMapping("SKU-A", "channel-a", "ext-a"); err != nil {
		t.Fatalf("AddMapping for SKU-A failed: %v", err)
	}
	if err := m.AddMapping("SKU-B", "channel-b", "ext-b"); err != nil {
		t.Fatalf("AddMapping for SKU-B failed: %v", err)
	}
	if err := m.AddPricePoint("SKU-A", 10, 100); err != nil {
		t.Fatalf("AddPricePoint for SKU-A failed: %v", err)
	}
	if err := m.AddPricePoint("SKU-B", 20, 200); err != nil {
		t.Fatalf("AddPricePoint for SKU-B failed: %v", err)
	}
	candidate := mustPropose(t, m, "SKU-A", "SKU-B", 30)
	record := mustMerge(t, m, candidate.CandidateID, 40)
	if record.MasterCode != "SKU-A" || record.RetiredCode != "SKU-B" {
		t.Fatalf("merge record = %+v, want SKU-B merged into SKU-A", record)
	}
	if record.MigratedMappings != 1 || record.MigratedPrices != 1 {
		t.Fatalf("merge record = %+v, want one mapping and one price migrated", record)
	}
	mappings := m.ListMappings("SKU-A")
	if len(mappings) != 2 {
		t.Fatalf("mappings of SKU-A = %d, want both channel listings", len(mappings))
	}
	if mappings[0].Channel != "channel-a" || mappings[1].Channel != "channel-b" {
		t.Fatalf("mappings = %+v, want them sorted by channel", mappings)
	}
	prices := m.ListPrices("SKU-A")
	if len(prices) != 2 || prices[0].At != 10 || prices[1].At != 20 {
		t.Fatalf("prices of SKU-A = %+v, want both points in time order", prices)
	}
}

func TestMergeWritesTombstoneThatResolves(t *testing.T) {
	m := newMerger(t)
	mustMaster(t, m, "SKU-A", "Acme", "500g", "6901", "Green Tea", "drink")
	mustMaster(t, m, "SKU-B", "Acme", "500g", "6901", "Green Tea Bag", "drink")
	candidate := mustPropose(t, m, "SKU-A", "SKU-B", 10)
	record := mustMerge(t, m, candidate.CandidateID, 20)
	if record.MergeID == "" {
		t.Fatal("merge record has an empty id")
	}
	resolved, err := m.ResolveCode("SKU-B")
	if err != nil {
		t.Fatalf("ResolveCode failed: %v", err)
	}
	if resolved != "SKU-A" {
		t.Fatalf("retired code resolves to %q, want SKU-A", resolved)
	}
	retired := mustGetMaster(t, m, "SKU-B")
	if retired.State != impl.MasterMerged || retired.MergedInto != "SKU-A" {
		t.Fatalf("retired master = %+v, want it merged into SKU-A", retired)
	}
	if self, err := m.ResolveCode("SKU-A"); err != nil || self != "SKU-A" {
		t.Fatalf("active code resolved to %q, %v; want itself", self, err)
	}
	if _, err := m.ResolveCode("SKU-GHOST"); !errors.Is(err, impl.ErrCodeNotFound) {
		t.Fatalf("unknown code error = %v, want ErrCodeNotFound", err)
	}
}

func TestMergeRejectsWeakCandidate(t *testing.T) {
	m := newMerger(t)
	mustMaster(t, m, "SKU-A", "Acme", "500g", "6901", "Green Tea", "drink")
	mustMaster(t, m, "SKU-B", "Acme", "500g", "6902", "Green Tea", "drink")
	candidate := mustPropose(t, m, "SKU-A", "SKU-B", 10)
	if _, err := m.MergeMaster(candidate.CandidateID, 20); !errors.Is(err, impl.ErrNotStrongKey) {
		t.Fatalf("weak merge error = %v, want ErrNotStrongKey", err)
	}
	secondary := mustGetMaster(t, m, "SKU-B")
	if secondary.State != impl.MasterActive {
		t.Fatalf("weak candidate changed the secondary master: %+v", secondary)
	}
	if merges := m.ListMerges(); len(merges) != 0 {
		t.Fatalf("merge records = %d, want none", len(merges))
	}
}

func TestMergeRejectsUnknownCandidate(t *testing.T) {
	m := newMerger(t)
	mustMaster(t, m, "SKU-A", "Acme", "500g", "6901", "Green Tea", "drink")
	if _, err := m.MergeMaster("candidate-ghost", 10); !errors.Is(err, impl.ErrCandidateNotFound) {
		t.Fatalf("unknown candidate merge error = %v, want ErrCandidateNotFound", err)
	}
}

func TestMergeCannotBeCommittedTwice(t *testing.T) {
	m := newMerger(t)
	mustMaster(t, m, "SKU-A", "Acme", "500g", "6901", "Green Tea", "drink")
	mustMaster(t, m, "SKU-B", "Acme", "500g", "6901", "Green Tea Bag", "drink")
	candidate := mustPropose(t, m, "SKU-A", "SKU-B", 10)
	mustMerge(t, m, candidate.CandidateID, 20)
	if _, err := m.MergeMaster(candidate.CandidateID, 30); !errors.Is(err, impl.ErrCandidateState) {
		t.Fatalf("second merge error = %v, want ErrCandidateState", err)
	}
	if merges := m.ListMerges(); len(merges) != 1 {
		t.Fatalf("merge records = %d, want exactly one tombstone", len(merges))
	}
	if resolved, err := m.ResolveCode("SKU-B"); err != nil || resolved != "SKU-A" {
		t.Fatalf("retired code resolved to %q, %v; want SKU-A", resolved, err)
	}
}

func TestRetiredCodeCannotBeRegisteredAgain(t *testing.T) {
	m := newMerger(t)
	mustMaster(t, m, "SKU-A", "Acme", "500g", "6901", "Green Tea", "drink")
	mustMaster(t, m, "SKU-B", "Acme", "500g", "6901", "Green Tea Bag", "drink")
	candidate := mustPropose(t, m, "SKU-A", "SKU-B", 10)
	mustMerge(t, m, candidate.CandidateID, 20)
	if _, err := m.RegisterMaster("SKU-B", "Acme", "500g", "6901", "New Tea", "drink"); !errors.Is(err, impl.ErrCodeRetired) {
		t.Fatalf("re-register of a retired code error = %v, want ErrCodeRetired", err)
	}
	fresh := mustMaster(t, m, "SKU-C", "Acme", "250g", "7001", "Black Tea", "drink")
	if fresh.State != impl.MasterActive {
		t.Fatalf("fresh master = %+v, want an active record", fresh)
	}
}

func TestLateChannelMappingMovesToMaster(t *testing.T) {
	m := newMerger(t)
	mustMaster(t, m, "SKU-A", "Acme", "500g", "6901", "Green Tea", "drink")
	mustMaster(t, m, "SKU-B", "Acme", "500g", "6901", "Green Tea Bag", "drink")
	if err := m.AddMapping("SKU-B", "channel-b", "ext-b"); err != nil {
		t.Fatalf("AddMapping failed: %v", err)
	}
	candidate := mustPropose(t, m, "SKU-A", "SKU-B", 10)
	mustMerge(t, m, candidate.CandidateID, 20)
	if got := len(m.ListMappings("SKU-A")); got != 1 {
		t.Fatalf("mappings after merge = %d, want the migrated one", got)
	}
	if err := m.AddMapping("SKU-B", "channel-c", "ext-c"); err != nil {
		t.Fatalf("late AddMapping on a retired code failed: %v", err)
	}
	if got := len(m.ListMappings("SKU-A")); got != 1 {
		t.Fatalf("mappings before migration = %d, want the late one still under the tombstone", got)
	}
	moved, err := m.MigrateMappings("SKU-B")
	if err != nil {
		t.Fatalf("MigrateMappings failed: %v", err)
	}
	if moved != 1 {
		t.Fatalf("migrated mappings = %d, want 1", moved)
	}
	mappings := m.ListMappings("SKU-A")
	if len(mappings) != 2 || mappings[0].Channel != "channel-b" || mappings[1].Channel != "channel-c" {
		t.Fatalf("mappings after migration = %+v, want both channel listings", mappings)
	}
	if _, err := m.MigrateMappings("SKU-A"); !errors.Is(err, impl.ErrNotRetired) {
		t.Fatalf("migration of an active code error = %v, want ErrNotRetired", err)
	}
}

func TestRetireCodeCreatesManualTombstone(t *testing.T) {
	m := newMerger(t)
	mustMaster(t, m, "SKU-A", "Acme", "500g", "6901", "Green Tea", "drink")
	mustMaster(t, m, "SKU-B", "Acme", "500g", "6901", "Green Tea Bag", "drink")
	record, err := m.RetireCode("SKU-B", "SKU-A", 50)
	if err != nil {
		t.Fatalf("RetireCode failed: %v", err)
	}
	if record.MasterCode != "SKU-A" || record.RetiredCode != "SKU-B" || record.At != 50 {
		t.Fatalf("retirement record = %+v, want SKU-B retired into SKU-A at 50", record)
	}
	if resolved, err := m.ResolveCode("SKU-B"); err != nil || resolved != "SKU-A" {
		t.Fatalf("retired code resolved to %q, %v; want SKU-A", resolved, err)
	}
	if _, err := m.RetireCode("SKU-B", "SKU-A", 60); !errors.Is(err, impl.ErrCodeRetired) {
		t.Fatalf("second retirement error = %v, want ErrCodeRetired", err)
	}
	if _, err := m.RegisterMaster("SKU-B", "Acme", "500g", "6901", "Again", "drink"); !errors.Is(err, impl.ErrCodeRetired) {
		t.Fatalf("re-register of the retired code error = %v, want ErrCodeRetired", err)
	}
}

func TestMergeIsIrreversible(t *testing.T) {
	m := newMerger(t)
	mustMaster(t, m, "SKU-A", "Acme", "500g", "6901", "Green Tea", "drink")
	mustMaster(t, m, "SKU-B", "Acme", "500g", "6901", "Green Tea Bag", "drink")
	candidate := mustPropose(t, m, "SKU-A", "SKU-B", 10)
	mustMerge(t, m, candidate.CandidateID, 20)
	if _, err := m.ProposeCandidate("SKU-A", "SKU-B", 30); !errors.Is(err, impl.ErrCodeRetired) {
		t.Fatalf("candidate on a retired code error = %v, want ErrCodeRetired", err)
	}
	if merges := m.ListMerges(); len(merges) != 1 {
		t.Fatalf("merge records = %d, want the single original merge", len(merges))
	}
	primary := mustGetMaster(t, m, "SKU-A")
	if primary.State != impl.MasterActive || primary.MergedInto != "" {
		t.Fatalf("primary master = %+v, want it still active", primary)
	}
}

func TestSnapshotRestorePreservesTombstones(t *testing.T) {
	m := newMerger(t)
	mustMaster(t, m, "SKU-A", "Acme", "500g", "6901", "Green Tea", "drink")
	mustMaster(t, m, "SKU-B", "Acme", "500g", "6901", "Green Tea Bag", "drink")
	if err := m.AddMapping("SKU-A", "channel-a", "ext-a"); err != nil {
		t.Fatalf("AddMapping failed: %v", err)
	}
	if err := m.AddMapping("SKU-B", "channel-b", "ext-b"); err != nil {
		t.Fatalf("AddMapping failed: %v", err)
	}
	if err := m.AddPricePoint("SKU-A", 10, 100); err != nil {
		t.Fatalf("AddPricePoint failed: %v", err)
	}
	if err := m.AddPricePoint("SKU-B", 20, 200); err != nil {
		t.Fatalf("AddPricePoint failed: %v", err)
	}
	candidate := mustPropose(t, m, "SKU-A", "SKU-B", 30)
	mustMerge(t, m, candidate.CandidateID, 40)
	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newMerger(t)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if resolved, err := restored.ResolveCode("SKU-B"); err != nil || resolved != "SKU-A" {
		t.Fatalf("restored tombstone resolved to %q, %v; want SKU-A", resolved, err)
	}
	if merges := restored.ListMerges(); len(merges) != 1 {
		t.Fatalf("restored merge records = %d, want 1", len(merges))
	}
	if mappings := restored.ListMappings("SKU-A"); len(mappings) != 2 {
		t.Fatalf("restored mappings = %+v, want both channel listings", mappings)
	}
	if prices := restored.ListPrices("SKU-A"); len(prices) != 2 {
		t.Fatalf("restored prices = %+v, want both price points", prices)
	}
	candidates := restored.ListCandidates()
	if len(candidates) != 1 || candidates[0].State != impl.CandidateMerged {
		t.Fatalf("restored candidates = %+v, want the merged candidate", candidates)
	}
}
