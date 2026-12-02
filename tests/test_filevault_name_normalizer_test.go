package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-filevault-09"
)

func mustNormalizer(t *testing.T, policies map[string]impl.NamePolicy) *impl.FilevaultNameNormalizer {
	t.Helper()
	normalizer, err := impl.NewFilevaultNameNormalizer(policies)
	if err != nil {
		t.Fatalf("NewFilevaultNameNormalizer failed: %v", err)
	}
	if normalizer == nil {
		t.Fatal("NewFilevaultNameNormalizer returned a nil normalizer")
	}
	return normalizer
}

func lowerPolicy() impl.NamePolicy {
	return impl.NamePolicy{Lowercase: true, MaxObjects: 100}
}

func mustReserve(t *testing.T, normalizer *impl.FilevaultNameNormalizer, namespace, name string, seq int64) impl.FileObject {
	t.Helper()
	object, err := normalizer.ReserveName(namespace, name, seq)
	if err != nil {
		t.Fatalf("ReserveName(%s, %s, %d) failed: %v", namespace, name, seq, err)
	}
	return object
}

func TestNormalizeFoldsCase(t *testing.T) {
	normalizer := mustNormalizer(t, map[string]impl.NamePolicy{"docs": lowerPolicy()})
	upper, err := normalizer.Normalize("docs", "Invoice.TXT")
	if err != nil {
		t.Fatalf("Normalize upper failed: %v", err)
	}
	lower, err := normalizer.Normalize("docs", "invoice.txt")
	if err != nil {
		t.Fatalf("Normalize lower failed: %v", err)
	}
	if upper != lower {
		t.Fatalf("case variants normalized differently: %q vs %q", upper, lower)
	}
	if lower != "invoice.txt" {
		t.Fatalf("normalized name = %q, want invoice.txt", lower)
	}
}

func TestNormalizeFoldsWidth(t *testing.T) {
	normalizer := mustNormalizer(t, map[string]impl.NamePolicy{
		"docs": {FoldWidth: true, MaxObjects: 100},
	})
	wide, err := normalizer.Normalize("docs", "ＡＢＣ－１.txt")
	if err != nil {
		t.Fatalf("Normalize wide failed: %v", err)
	}
	narrow, err := normalizer.Normalize("docs", "ABC-1.txt")
	if err != nil {
		t.Fatalf("Normalize narrow failed: %v", err)
	}
	if wide != narrow {
		t.Fatalf("full width and half width normalized differently: %q vs %q", wide, narrow)
	}
}

func TestNormalizeKeepsCaseWhenPolicyOff(t *testing.T) {
	normalizer := mustNormalizer(t, map[string]impl.NamePolicy{
		"raw": {MaxObjects: 100},
	})
	upper, err := normalizer.Normalize("raw", "Report.TXT")
	if err != nil {
		t.Fatalf("Normalize upper failed: %v", err)
	}
	lower, err := normalizer.Normalize("raw", "report.txt")
	if err != nil {
		t.Fatalf("Normalize lower failed: %v", err)
	}
	if upper == lower {
		t.Fatalf("case sensitive policy folded %q and %q", upper, lower)
	}
}

func TestGetPolicyReturnsConfigured(t *testing.T) {
	normalizer := mustNormalizer(t, map[string]impl.NamePolicy{
		"docs": {Lowercase: true, FoldWidth: true, TrimSpaces: true, MaxObjects: 7},
	})
	policy, ok := normalizer.GetPolicy("docs")
	if !ok {
		t.Fatal("GetPolicy(docs) reported missing")
	}
	if !policy.Lowercase || !policy.FoldWidth || !policy.TrimSpaces || policy.MaxObjects != 7 {
		t.Fatalf("policy = %+v, want the configured flags and limit 7", policy)
	}
	if _, ok := normalizer.GetPolicy("missing"); ok {
		t.Fatal("GetPolicy(missing) reported a policy")
	}
}

func TestReserveNameOccupiesKey(t *testing.T) {
	normalizer := mustNormalizer(t, map[string]impl.NamePolicy{"docs": lowerPolicy()})
	object := mustReserve(t, normalizer, "docs", "Report.txt", 1)
	if object.ID == "" || object.IdentityKey == "" {
		t.Fatalf("reserved object is missing identity fields: %+v", object)
	}
	if object.State != impl.NameStateOccupied {
		t.Fatalf("state = %q, want occupied", object.State)
	}
	if object.BaseName != "report.txt" || object.DisplayName != "report.txt" {
		t.Fatalf("names = %q / %q, want report.txt", object.BaseName, object.DisplayName)
	}
	if got := len(normalizer.Objects("docs")); got != 1 {
		t.Fatalf("object count = %d, want 1", got)
	}
	listed := normalizer.ListByKey("docs", object.IdentityKey)
	if len(listed) != 1 || listed[0].ID != object.ID {
		t.Fatalf("ListByKey = %+v, want the reserved object", listed)
	}
}

func TestReserveCaseVariantConflicts(t *testing.T) {
	normalizer := mustNormalizer(t, map[string]impl.NamePolicy{"docs": lowerPolicy()})
	first := mustReserve(t, normalizer, "docs", "Report.txt", 1)
	second := mustReserve(t, normalizer, "docs", "report.txt", 2)
	if first.IdentityKey != second.IdentityKey {
		t.Fatalf("case variants got different keys: %q vs %q", first.IdentityKey, second.IdentityKey)
	}
	if second.State != impl.NameStateRenamed {
		t.Fatalf("second upload state = %q, want renamed", second.State)
	}
	if first.DisplayName == second.DisplayName {
		t.Fatalf("conflicting uploads share display name %q", first.DisplayName)
	}
	listed := normalizer.ListByKey("docs", first.IdentityKey)
	if len(listed) != 2 {
		t.Fatalf("objects under key = %d, want 2", len(listed))
	}
	if listed[0].ID != first.ID || listed[1].ID != second.ID {
		t.Fatalf("ListByKey order = %+v, want upload sequence order", listed)
	}
}

func TestReserveDistinctNamesSeparateKeys(t *testing.T) {
	normalizer := mustNormalizer(t, map[string]impl.NamePolicy{"docs": lowerPolicy()})
	first := mustReserve(t, normalizer, "docs", "alpha.txt", 1)
	second := mustReserve(t, normalizer, "docs", "beta.txt", 2)
	if first.IdentityKey == second.IdentityKey {
		t.Fatalf("distinct names share key %q", first.IdentityKey)
	}
	if got := len(normalizer.ListByKey("docs", first.IdentityKey)); got != 1 {
		t.Fatalf("alpha objects = %d, want 1", got)
	}
	if got := len(normalizer.ListByKey("docs", second.IdentityKey)); got != 1 {
		t.Fatalf("beta objects = %d, want 1", got)
	}
}

func TestResolveConflictKeepsLowestSeq(t *testing.T) {
	normalizer := mustNormalizer(t, map[string]impl.NamePolicy{"docs": lowerPolicy()})
	late := mustReserve(t, normalizer, "docs", "x.txt", 20)
	early := mustReserve(t, normalizer, "docs", "x.txt", 10)
	if late.IdentityKey != early.IdentityKey {
		t.Fatalf("same name got different keys: %q vs %q", late.IdentityKey, early.IdentityKey)
	}
	report, err := normalizer.ResolveConflict("docs", early.IdentityKey)
	if err != nil {
		t.Fatalf("ResolveConflict failed: %v", err)
	}
	if report.KeeperID != early.ID {
		t.Fatalf("keeper = %q, want the lower upload sequence %q", report.KeeperID, early.ID)
	}
	if len(report.RenamedIDs) != 1 || report.RenamedIDs[0] != late.ID {
		t.Fatalf("renamed ids = %v, want [%s]", report.RenamedIDs, late.ID)
	}
	listed := normalizer.ListByKey("docs", early.IdentityKey)
	if len(listed) != 2 || listed[0].ID != early.ID {
		t.Fatalf("ListByKey = %+v, want earliest upload first", listed)
	}
}

func TestConflictSuffixesAreDistinct(t *testing.T) {
	normalizer := mustNormalizer(t, map[string]impl.NamePolicy{"docs": lowerPolicy()})
	first := mustReserve(t, normalizer, "docs", "same.txt", 1)
	second := mustReserve(t, normalizer, "docs", "same.txt", 2)
	third := mustReserve(t, normalizer, "docs", "same.txt", 3)
	names := map[string]bool{
		first.DisplayName:  true,
		second.DisplayName: true,
		third.DisplayName:  true,
	}
	if len(names) != 3 {
		t.Fatalf("display names are not distinct: %q %q %q", first.DisplayName, second.DisplayName, third.DisplayName)
	}
	listed := normalizer.ListByKey("docs", first.IdentityKey)
	if len(listed) != 3 {
		t.Fatalf("objects under key = %d, want 3", len(listed))
	}
	occupied := 0
	for _, object := range listed {
		if object.State == impl.NameStateOccupied {
			occupied++
		}
	}
	if occupied != 1 {
		t.Fatalf("occupied object count = %d, want 1", occupied)
	}
}

func TestRenameKeepsIdentityKey(t *testing.T) {
	normalizer := mustNormalizer(t, map[string]impl.NamePolicy{"docs": lowerPolicy()})
	object := mustReserve(t, normalizer, "docs", "doc.txt", 1)
	if err := normalizer.Rename(object.ID, "renamed.txt"); err != nil {
		t.Fatalf("Rename failed: %v", err)
	}
	key, ok := normalizer.IdentityKey(object.ID)
	if !ok || key != object.IdentityKey {
		t.Fatalf("IdentityKey after rename = %q, %v; want %q", key, ok, object.IdentityKey)
	}
	listed := normalizer.ListByKey("docs", object.IdentityKey)
	if len(listed) != 1 || listed[0].DisplayName != "renamed.txt" {
		t.Fatalf("ListByKey after rename = %+v, want renamed display name under the same key", listed)
	}
	if err := normalizer.Rename("missing-object", "x.txt"); !errors.Is(err, impl.ErrObjectNotFound) {
		t.Fatalf("Rename(missing) error = %v, want ErrObjectNotFound", err)
	}
}

func TestListByKeyNamespaceScoped(t *testing.T) {
	normalizer := mustNormalizer(t, map[string]impl.NamePolicy{
		"ns-a": lowerPolicy(),
		"ns-b": lowerPolicy(),
	})
	first := mustReserve(t, normalizer, "ns-a", "shared.txt", 1)
	second := mustReserve(t, normalizer, "ns-b", "shared.txt", 1)
	if first.IdentityKey == second.IdentityKey {
		t.Fatalf("namespaces share key %q", first.IdentityKey)
	}
	if got := len(normalizer.ListByKey("ns-a", first.IdentityKey)); got != 1 {
		t.Fatalf("ns-a objects = %d, want 1", got)
	}
	if got := len(normalizer.ListByKey("ns-b", second.IdentityKey)); got != 1 {
		t.Fatalf("ns-b objects = %d, want 1", got)
	}
}

func TestReleaseNameRemovesObject(t *testing.T) {
	normalizer := mustNormalizer(t, map[string]impl.NamePolicy{"docs": lowerPolicy()})
	object := mustReserve(t, normalizer, "docs", "gone.txt", 1)
	if err := normalizer.ReleaseName(object.ID); err != nil {
		t.Fatalf("ReleaseName failed: %v", err)
	}
	if got := len(normalizer.Objects("docs")); got != 0 {
		t.Fatalf("object count after release = %d, want 0", got)
	}
	if got := len(normalizer.ListByKey("docs", object.IdentityKey)); got != 0 {
		t.Fatalf("objects under released key = %d, want 0", got)
	}
	if _, ok := normalizer.IdentityKey(object.ID); ok {
		t.Fatal("IdentityKey still reports a released object")
	}
	if err := normalizer.ReleaseName(object.ID); !errors.Is(err, impl.ErrObjectNotFound) {
		t.Fatalf("second ReleaseName error = %v, want ErrObjectNotFound", err)
	}
}

func TestExplainConflictReports(t *testing.T) {
	normalizer := mustNormalizer(t, map[string]impl.NamePolicy{"docs": lowerPolicy()})
	first := mustReserve(t, normalizer, "docs", "Case.TXT", 3)
	second := mustReserve(t, normalizer, "docs", "case.txt", 4)
	report, ok := normalizer.ExplainConflict("docs", "CASE.txt")
	if !ok {
		t.Fatal("ExplainConflict reported no conflict")
	}
	if report.KeeperID != first.ID || len(report.RenamedIDs) != 1 || report.RenamedIDs[0] != second.ID {
		t.Fatalf("conflict report = %+v, want keeper %s and renamed %s", report, first.ID, second.ID)
	}
	if report.IdentityKey != first.IdentityKey {
		t.Fatalf("report key = %q, want %q", report.IdentityKey, first.IdentityKey)
	}
	if _, ok := normalizer.ExplainConflict("docs", "unique.txt"); ok {
		t.Fatal("ExplainConflict reported a conflict for a unique name")
	}
}

func TestReserveRejectsBeyondDirLimit(t *testing.T) {
	normalizer := mustNormalizer(t, map[string]impl.NamePolicy{
		"docs": {Lowercase: true, MaxObjects: 2},
	})
	mustReserve(t, normalizer, "docs", "one.txt", 1)
	mustReserve(t, normalizer, "docs", "two.txt", 2)
	if _, err := normalizer.ReserveName("docs", "three.txt", 3); !errors.Is(err, impl.ErrDirFull) {
		t.Fatalf("ReserveName beyond limit error = %v, want ErrDirFull", err)
	}
	if got := len(normalizer.Objects("docs")); got != 2 {
		t.Fatalf("object count after rejected reserve = %d, want 2", got)
	}
}

func TestConcurrentReserveSameKeyOneKeeper(t *testing.T) {
	normalizer := mustNormalizer(t, map[string]impl.NamePolicy{
		"docs": {Lowercase: true, MaxObjects: 100},
	})
	const workers = 6
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(seq int64) {
			defer wg.Done()
			if _, err := normalizer.ReserveName("docs", "Race.TXT", seq); err != nil {
				errs <- err
			}
		}(int64(i + 1))
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent ReserveName failed: %v", err)
	}
	objects := normalizer.Objects("docs")
	if len(objects) != workers {
		t.Fatalf("object count = %d, want %d", len(objects), workers)
	}
	occupied := 0
	displayNames := make(map[string]bool, workers)
	for _, object := range objects {
		if object.State == impl.NameStateOccupied {
			occupied++
			if object.UploadSeq != 1 {
				t.Fatalf("keeper upload seq = %d, want 1", object.UploadSeq)
			}
		}
		displayNames[object.DisplayName] = true
	}
	if occupied != 1 {
		t.Fatalf("occupied object count = %d, want 1", occupied)
	}
	if len(displayNames) != workers {
		t.Fatalf("display name count = %d, want %d distinct names", len(displayNames), workers)
	}
}
