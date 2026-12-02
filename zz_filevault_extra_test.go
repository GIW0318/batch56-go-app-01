package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
)

func zzLowerPolicy() NamePolicy {
	return NamePolicy{Lowercase: true, MaxObjects: 100}
}

// The deterministic key/suffix vectors below are the same values recorded in
// artifacts/filevault_name_normalizer_report.md, so the implementation stays
// compatible with the delivered specimen.
func TestZZReportHashVectors(t *testing.T) {
	const key = "key-ff153e03d117b3be8d5c9b973d3875ed57b41e3850e306a4cb45114cdd86ac29"
	if got := makeIdentityKey("finance", "report"); got != key {
		t.Fatalf("identity key = %q, want %q", got, key)
	}
	wantSuffix := map[int64]string{
		2: "c574d9cb9c96",
		3: "6195472cc0e4",
		4: "bdb4b0ede56a",
		5: "fef2e1eacb39",
		6: "eb37ff4e76c7",
	}
	for seq, want := range wantSuffix {
		if got := conflictSuffix(key, seq); got != want {
			t.Fatalf("suffix seq %d = %q, want %q", seq, got, want)
		}
		wantDisplay := fmt.Sprintf("report~%s~%d", want, seq)
		if got := suffixedDisplayName("report", key, seq); got != wantDisplay {
			t.Fatalf("display seq %d = %q, want %q", seq, got, wantDisplay)
		}
	}
}

func TestZZNormalizePolicyTransformsAreOptIn(t *testing.T) {
	n, err := NewFilevaultNameNormalizer(map[string]NamePolicy{
		"trim":  {TrimSpaces: true, MaxObjects: 10},
		"wide":  {FoldWidth: true, MaxObjects: 10},
		"lower": {Lowercase: true, MaxObjects: 10},
		"none":  {MaxObjects: 10},
	})
	if err != nil {
		t.Fatal(err)
	}

	if got, err := n.Normalize("trim", "  Report.TXT  "); err != nil || got != "Report.TXT" {
		t.Fatalf("trim-only normalize = %q, %v", got, err)
	}
	if got, err := n.Normalize("wide", "ＡＢＣ－１"); err != nil || got != "ABC-1" {
		t.Fatalf("fold-only normalize = %q, %v", got, err)
	}
	if got, err := n.Normalize("lower", "Ｒｅｐｏｒｔ"); err != nil || got != "ｒｅｐｏｒｔ" {
		t.Fatalf("lower-only normalize = %q, %v (full-width must stay unfolded)", got, err)
	}
	if got, err := n.Normalize("none", "  Report "); err != nil || got != "  Report " {
		t.Fatalf("no-policy normalize = %q, %v", got, err)
	}
	if _, err := n.Normalize("none", ""); !errors.Is(err, ErrEmptyName) {
		t.Fatalf("empty name error = %v, want ErrEmptyName", err)
	}
	if _, err := n.Normalize("trim", "   "); !errors.Is(err, ErrEmptyName) {
		t.Fatalf("whitespace-only name error = %v, want ErrEmptyName", err)
	}
	if _, err := n.Normalize("ghost", "x"); !errors.Is(err, ErrUnknownNamespace) {
		t.Fatalf("unknown namespace error = %v, want ErrUnknownNamespace", err)
	}
}

func TestZZReserveValidationErrors(t *testing.T) {
	n, err := NewFilevaultNameNormalizer(map[string]NamePolicy{"docs": {Lowercase: true, MaxObjects: 10}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := n.ReserveName("docs", "x.txt", 0); !errors.Is(err, ErrInvalidUploadSeq) {
		t.Fatalf("seq 0 error = %v, want ErrInvalidUploadSeq", err)
	}
	if _, err := n.ReserveName("docs", "x.txt", -3); !errors.Is(err, ErrInvalidUploadSeq) {
		t.Fatalf("negative seq error = %v, want ErrInvalidUploadSeq", err)
	}
	if _, err := n.ReserveName("ghost", "x.txt", 1); !errors.Is(err, ErrUnknownNamespace) {
		t.Fatalf("unknown ns reserve error = %v, want ErrUnknownNamespace", err)
	}
	if _, err := n.ReserveName("docs", "", 1); !errors.Is(err, ErrEmptyName) {
		t.Fatalf("empty reserve error = %v, want ErrEmptyName", err)
	}
	if _, err := NewFilevaultNameNormalizer(map[string]NamePolicy{"bad": {MaxObjects: -1}}); !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("constructor invalid policy error = %v, want ErrInvalidPolicy", err)
	}
	if err := n.UpdatePolicy("docs", NamePolicy{MaxObjects: -1}); !errors.Is(err, ErrInvalidPolicy) {
		t.Fatalf("UpdatePolicy invalid error = %v, want ErrInvalidPolicy", err)
	}
}

func TestZZDuplicateReserveIsIdempotent(t *testing.T) {
	n, err := NewFilevaultNameNormalizer(map[string]NamePolicy{"docs": zzLowerPolicy()})
	if err != nil {
		t.Fatal(err)
	}
	first, err := n.ReserveName("docs", "same.txt", 1)
	if err != nil {
		t.Fatal(err)
	}
	second, err := n.ReserveName("docs", "same.txt", 2)
	if err != nil {
		t.Fatal(err)
	}
	repeatFirst, err := n.ReserveName("docs", "same.txt", 1)
	if err != nil {
		t.Fatal(err)
	}
	if repeatFirst.ID != first.ID {
		t.Fatalf("retry seq1 returned %s, want same record %s", repeatFirst.ID, first.ID)
	}
	repeatSecond, err := n.ReserveName("docs", "same.txt", 2)
	if err != nil {
		t.Fatal(err)
	}
	if repeatSecond.ID != second.ID || repeatSecond.DisplayName != second.DisplayName {
		t.Fatalf("retry seq2 drifted: %+v vs %+v", repeatSecond, second)
	}
	if got := len(n.Objects("docs")); got != 2 {
		t.Fatalf("object count after repeats = %d, want 2", got)
	}
	listed := n.ListByKey("docs", first.IdentityKey)
	if len(listed) != 2 {
		t.Fatalf("key members = %d, want 2", len(listed))
	}
}

func TestZZPolicyChangeDoesNotRetrocomputeKeys(t *testing.T) {
	n, err := NewFilevaultNameNormalizer(map[string]NamePolicy{"pol": {Lowercase: true, MaxObjects: 100}})
	if err != nil {
		t.Fatal(err)
	}
	old, err := n.ReserveName("pol", "Report.txt", 1)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := n.Normalize("pol", "Report.txt"); err != nil || got != "report.txt" {
		t.Fatalf("before update normalize = %q, %v", got, err)
	}
	if err := n.UpdatePolicy("pol", NamePolicy{Lowercase: false, MaxObjects: 100}); err != nil {
		t.Fatal(err)
	}
	policy, ok := n.GetPolicy("pol")
	if !ok || policy.Lowercase {
		t.Fatalf("policy after update = %+v, ok=%v", policy, ok)
	}
	if got, err := n.Normalize("pol", "Report.txt"); err != nil || got != "Report.txt" {
		t.Fatalf("after update normalize = %q, %v", got, err)
	}
	newObject, err := n.ReserveName("pol", "Report.txt", 2)
	if err != nil {
		t.Fatal(err)
	}
	if newObject.IdentityKey == old.IdentityKey {
		t.Fatalf("new policy registration reused old key %q", old.IdentityKey)
	}
	if key, ok := n.IdentityKey(old.ID); !ok || key != old.IdentityKey {
		t.Fatalf("existing key recomputed after policy change: %q %v", key, ok)
	}
	if listed := n.ListByKey("pol", old.IdentityKey); len(listed) != 1 || listed[0].ID != old.ID {
		t.Fatalf("old object no longer hangs under its original key: %+v", listed)
	}
	if got := len(n.Objects("pol")); got != 2 {
		t.Fatalf("objects = %d, want 2", got)
	}
}

func TestZZReleasePromotesKeeperAndAllowsReoccupy(t *testing.T) {
	n, err := NewFilevaultNameNormalizer(map[string]NamePolicy{"docs": zzLowerPolicy()})
	if err != nil {
		t.Fatal(err)
	}
	late, err := n.ReserveName("docs", "y.txt", 20)
	if err != nil {
		t.Fatal(err)
	}
	early, err := n.ReserveName("docs", "y.txt", 10)
	if err != nil {
		t.Fatal(err)
	}
	if err := n.ReleaseName(early.ID); err != nil {
		t.Fatal(err)
	}
	listed := n.ListByKey("docs", early.IdentityKey)
	if len(listed) != 1 || listed[0].ID != late.ID {
		t.Fatalf("after keeper release members = %+v, want only %s", listed, late.ID)
	}
	if listed[0].State != NameStateOccupied || listed[0].DisplayName != "y.txt" {
		t.Fatalf("promoted object = %+v, want occupied with canonical display", listed[0])
	}
	if _, ok := n.IdentityKey(early.ID); ok {
		t.Fatal("released object still resolves its identity key")
	}
	if err := n.ReleaseName(early.ID); !errors.Is(err, ErrObjectNotFound) {
		t.Fatalf("repeat release error = %v, want ErrObjectNotFound", err)
	}
	replacement, err := n.ReserveName("docs", "y.txt", 30)
	if err != nil {
		t.Fatal(err)
	}
	if replacement.ID == early.ID || replacement.IdentityKey != late.IdentityKey {
		t.Fatalf("re-register after release = %+v with late key %q", replacement, late.IdentityKey)
	}
	report, err := n.ResolveConflict("docs", late.IdentityKey)
	if err != nil {
		t.Fatal(err)
	}
	if report.KeeperID != late.ID || len(report.RenamedIDs) != 1 || report.RenamedIDs[0] != replacement.ID {
		t.Fatalf("report after reoccupy = %+v", report)
	}
}

func TestZZDirLimitHardBoundaryAfterRelease(t *testing.T) {
	n, err := NewFilevaultNameNormalizer(map[string]NamePolicy{"docs": {Lowercase: true, MaxObjects: 1}})
	if err != nil {
		t.Fatal(err)
	}
	first, err := n.ReserveName("docs", "one.txt", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := n.ReserveName("docs", "two.txt", 2); !errors.Is(err, ErrDirFull) {
		t.Fatalf("over limit error = %v, want ErrDirFull", err)
	}
	if got := len(n.Objects("docs")); got != 1 {
		t.Fatalf("count after rejection = %d, want 1", got)
	}
	if err := n.ReleaseName(first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := n.ReserveName("docs", "two.txt", 2); err != nil {
		t.Fatalf("reserve after release should fit: %v", err)
	}
}

func TestZZReleaseAllowsSameSeqReuse(t *testing.T) {
	n, err := NewFilevaultNameNormalizer(map[string]NamePolicy{"docs": zzLowerPolicy()})
	if err != nil {
		t.Fatal(err)
	}
	first, err := n.ReserveName("docs", "gone.txt", 5)
	if err != nil {
		t.Fatal(err)
	}
	if err := n.ReleaseName(first.ID); err != nil {
		t.Fatal(err)
	}
	reborn, err := n.ReserveName("docs", "GONE.TXT", 5)
	if err != nil {
		t.Fatalf("same seq after release should re-register: %v", err)
	}
	if reborn.ID == first.ID {
		t.Fatal("re-registration reused the released object ID")
	}
	if reborn.IdentityKey != first.IdentityKey {
		t.Fatalf("reborn key %q != original %q", reborn.IdentityKey, first.IdentityKey)
	}
	if key, ok := n.IdentityKey(first.ID); ok {
		t.Fatalf("released ID still known with key %q", key)
	}
	if got := len(n.Objects("docs")); got != 1 {
		t.Fatalf("objects = %d, want 1", got)
	}
	if listed := n.ListByKey("docs", first.IdentityKey); len(listed) != 1 || listed[0].ID != reborn.ID {
		t.Fatalf("key listing after reuse = %+v", listed)
	}
}

func TestZZRenameKeepsSeqStateAndKey(t *testing.T) {
	n, err := NewFilevaultNameNormalizer(map[string]NamePolicy{"docs": zzLowerPolicy()})
	if err != nil {
		t.Fatal(err)
	}
	object, err := n.ReserveName("docs", "doc.txt", 7)
	if err != nil {
		t.Fatal(err)
	}
	if err := n.Rename(object.ID, "季度报告-最终版.txt"); err != nil {
		t.Fatal(err)
	}
	listed := n.ListByKey("docs", object.IdentityKey)
	if len(listed) != 1 {
		t.Fatalf("members = %d, want 1", len(listed))
	}
	got := listed[0]
	if got.DisplayName != "季度报告-最终版.txt" {
		t.Fatalf("display = %q", got.DisplayName)
	}
	if got.IdentityKey != object.IdentityKey || got.UploadSeq != 7 || got.State != NameStateOccupied {
		t.Fatalf("rename mutated identity fields: %+v", got)
	}
}

func TestZZNamespaceScopedConflictReports(t *testing.T) {
	n, err := NewFilevaultNameNormalizer(map[string]NamePolicy{
		"ns-a": zzLowerPolicy(),
		"ns-b": zzLowerPolicy(),
	})
	if err != nil {
		t.Fatal(err)
	}
	a1, err := n.ReserveName("ns-a", "shared.txt", 1)
	if err != nil {
		t.Fatal(err)
	}
	a2, err := n.ReserveName("ns-a", "SHARED.TXT", 2)
	if err != nil {
		t.Fatal(err)
	}
	b1, err := n.ReserveName("ns-b", "shared.txt", 1)
	if err != nil {
		t.Fatal(err)
	}
	reportA, ok := n.ExplainConflict("ns-a", "shared.txt")
	if !ok || reportA.KeeperID != a1.ID || len(reportA.RenamedIDs) != 1 || reportA.RenamedIDs[0] != a2.ID {
		t.Fatalf("ns-a report = %+v ok=%v", reportA, ok)
	}
	if reportB, ok := n.ExplainConflict("ns-b", "shared.txt"); ok {
		t.Fatalf("ns-b should have no conflict with one object, got %+v", reportB)
	}
	if _, err := n.ResolveConflict("ns-b", a1.IdentityKey); !errors.Is(err, ErrObjectNotFound) {
		t.Fatalf("cross-namespace key resolution error = %v, want ErrObjectNotFound", err)
	}
	if got := len(n.Objects("ns-a")); got != 2 {
		t.Fatalf("ns-a objects = %d, want 2", got)
	}
	if got := len(n.Objects("ns-b")); got != 1 {
		t.Fatalf("ns-b objects = %d, want 1", got)
	}
	_ = b1
}

func TestZZConcurrentSameKeyThirtyTwoWorkers(t *testing.T) {
	n, err := NewFilevaultNameNormalizer(map[string]NamePolicy{"docs": {Lowercase: true, MaxObjects: 1000}})
	if err != nil {
		t.Fatal(err)
	}
	const workers = 32
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for seq := int64(1); seq <= workers; seq++ {
		wg.Add(1)
		go func(uploadSeq int64) {
			defer wg.Done()
			<-start
			_, reserveErr := n.ReserveName("docs", "Race.TXT", uploadSeq)
			if reserveErr != nil {
				errs <- reserveErr
			}
		}(seq)
	}
	close(start)
	wg.Wait()
	close(errs)
	for reserveErr := range errs {
		t.Fatalf("concurrent reserve failed: %v", reserveErr)
	}
	objects := n.Objects("docs")
	if len(objects) != workers {
		t.Fatalf("count = %d, want %d", len(objects), workers)
	}
	key := objects[0].IdentityKey
	report, err := n.ResolveConflict("docs", key)
	if err != nil {
		t.Fatal(err)
	}
	if report.KeeperID == "" || len(report.RenamedIDs) != workers-1 {
		t.Fatalf("report = %+v", report)
	}
	listed := n.ListByKey("docs", key)
	if len(listed) != workers {
		t.Fatalf("list = %d, want %d", len(listed), workers)
	}
	for index, object := range listed {
		if object.UploadSeq != int64(index+1) {
			t.Fatalf("ListByKey order at %d has seq %d", index, object.UploadSeq)
		}
	}
	names := make(map[string]struct{}, workers)
	occupied := 0
	for _, object := range listed {
		names[object.DisplayName] = struct{}{}
		if object.State == NameStateOccupied {
			occupied++
			if object.UploadSeq != 1 || object.DisplayName != "race.txt" {
				t.Fatalf("keeper wrong: %+v", object)
			}
		}
	}
	if occupied != 1 || len(names) != workers {
		t.Fatalf("occupied=%d distinctNames=%d", occupied, len(names))
	}
}
