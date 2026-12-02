package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-catalog-08"
)

func importRow(rowID, parentID, businessKey, title string, price int64) impl.ImportRow {
	return impl.ImportRow{RowID: rowID, ParentRowID: parentID, BusinessKey: businessKey, Title: title, Price: price}
}

func parseBatch(t *testing.T, p *impl.ImportRootAtomicPlanner, batchID string, rows []impl.ImportRow) impl.ParsedBatch {
	t.Helper()
	parsed, err := p.ParseBatch(batchID, rows)
	if err != nil {
		t.Fatalf("ParseBatch(%q) failed: %v", batchID, err)
	}
	return parsed
}

func rootAndChild() []impl.ImportRow {
	return []impl.ImportRow{
		importRow("r1", "", "sku-root", "Root", 100),
		importRow("c1", "r1", "sku-child", "Child", 40),
	}
}

func TestParseBatchBuildsForest(t *testing.T) {
	p := impl.NewImportRootAtomicPlanner()
	rows := []impl.ImportRow{
		importRow("r1", "", "sku-root", "Root", 100),
		importRow("c1", "r1", "sku-child", "Child", 40),
		importRow("r2", "", "sku-second", "Second", 20),
	}
	parsed := parseBatch(t, p, "b1", rows)
	if parsed.State != impl.BatchParsed || parsed.RowCount != 3 {
		t.Fatalf("parsed = %+v, want parsed batch with 3 rows", parsed)
	}
	if len(parsed.Roots) != 2 || parsed.Roots[0] != "r1" || parsed.Roots[1] != "r2" {
		t.Fatalf("roots = %+v, want r1 and r2 in input order", parsed.Roots)
	}
	if len(parsed.Cycles) != 0 || len(parsed.Orphans) != 0 {
		t.Fatalf("parsed = %+v, want no cycles and no orphans", parsed)
	}
}

func TestParseBatchRejectsInvalid(t *testing.T) {
	p := impl.NewImportRootAtomicPlanner()
	if _, err := p.ParseBatch("", rootAndChild()); !errors.Is(err, impl.ErrInvalidBatch) {
		t.Fatalf("empty batch id error = %v, want ErrInvalidBatch", err)
	}
	if _, err := p.ParseBatch("b1", nil); !errors.Is(err, impl.ErrEmptyBatch) {
		t.Fatalf("empty rows error = %v, want ErrEmptyBatch", err)
	}
	if _, err := p.ParseBatch("b1", []impl.ImportRow{importRow("", "", "k1", "t", 1)}); !errors.Is(err, impl.ErrInvalidRow) {
		t.Fatalf("empty row id error = %v, want ErrInvalidRow", err)
	}
	duplicated := []impl.ImportRow{importRow("r1", "", "k1", "t", 1), importRow("r1", "", "k2", "t", 2)}
	if _, err := p.ParseBatch("b1", duplicated); !errors.Is(err, impl.ErrDuplicateRowID) {
		t.Fatalf("duplicate row id error = %v, want ErrDuplicateRowID", err)
	}
}

func TestBuildDependencyGraphMapsChildren(t *testing.T) {
	p := impl.NewImportRootAtomicPlanner()
	parseBatch(t, p, "b1", rootAndChild())
	graph, err := p.BuildDependencyGraph("b1")
	if err != nil {
		t.Fatalf("BuildDependencyGraph failed: %v", err)
	}
	if len(graph.Roots) != 1 || graph.Roots[0] != "r1" {
		t.Fatalf("roots = %+v, want r1", graph.Roots)
	}
	children := graph.Children["r1"]
	if len(children) != 1 || children[0] != "c1" {
		t.Fatalf("children of r1 = %+v, want c1", children)
	}
	if len(graph.Cycles) != 0 {
		t.Fatalf("cycles = %+v, want none", graph.Cycles)
	}
}

func TestBuildDependencyGraphDetectsCycle(t *testing.T) {
	p := impl.NewImportRootAtomicPlanner()
	rows := []impl.ImportRow{
		importRow("x", "y", "sku-x", "X", 10),
		importRow("y", "x", "sku-y", "Y", 10),
	}
	parsed := parseBatch(t, p, "b1", rows)
	if len(parsed.Cycles) != 1 {
		t.Fatalf("cycles = %+v, want one cycle group", parsed.Cycles)
	}
	if len(parsed.Roots) != 0 {
		t.Fatalf("roots = %+v, want none for a pure cycle", parsed.Roots)
	}
	graph, err := p.BuildDependencyGraph("b1")
	if err != nil {
		t.Fatalf("BuildDependencyGraph failed: %v", err)
	}
	if len(graph.Cycles) != 1 || len(graph.Cycles[0]) != 2 {
		t.Fatalf("graph cycles = %+v, want one group of two rows", graph.Cycles)
	}
}

func TestBuildDependencyGraphMarksMissingParent(t *testing.T) {
	p := impl.NewImportRootAtomicPlanner()
	rows := []impl.ImportRow{importRow("m", "ghost", "sku-m", "M", 10)}
	parsed := parseBatch(t, p, "b1", rows)
	if len(parsed.Orphans) != 1 || parsed.Orphans[0] != "m" {
		t.Fatalf("orphans = %+v, want m", parsed.Orphans)
	}
	graph, err := p.BuildDependencyGraph("b1")
	if err != nil {
		t.Fatalf("BuildDependencyGraph failed: %v", err)
	}
	if len(graph.Orphans) != 1 || graph.Orphans[0] != "m" {
		t.Fatalf("graph orphans = %+v, want m", graph.Orphans)
	}
}

func TestValidateRootAcceptsGoodSubtree(t *testing.T) {
	p := impl.NewImportRootAtomicPlanner()
	parseBatch(t, p, "b1", rootAndChild())
	validation, err := p.ValidateRoot("b1", "r1")
	if err != nil {
		t.Fatalf("ValidateRoot failed: %v", err)
	}
	if !validation.Valid || validation.Reason != "" || validation.Rows != 2 {
		t.Fatalf("validation = %+v, want valid subtree of two rows", validation)
	}
	if validation.BusinessKey != "sku-root" {
		t.Fatalf("business key = %q, want sku-root", validation.BusinessKey)
	}
}

func TestValidateRootRejectsBadRoot(t *testing.T) {
	p := impl.NewImportRootAtomicPlanner()
	rows := []impl.ImportRow{
		importRow("bad", "", "sku-bad", "Bad", 0),
		importRow("orphan", "ghost", "sku-orphan", "Orphan", 10),
	}
	parseBatch(t, p, "b1", rows)
	bad, err := p.ValidateRoot("b1", "bad")
	if err != nil {
		t.Fatalf("ValidateRoot(bad) failed: %v", err)
	}
	if bad.Valid || bad.Reason != impl.ReasonInvalidPrice {
		t.Fatalf("bad root = %+v, want invalid price", bad)
	}
	orphan, err := p.ValidateRoot("b1", "orphan")
	if err != nil {
		t.Fatalf("ValidateRoot(orphan) failed: %v", err)
	}
	if orphan.Valid || orphan.Reason != impl.ReasonMissingParent {
		t.Fatalf("orphan root = %+v, want missing parent", orphan)
	}
	if _, err := p.ValidateRoot("b1", "r404"); !errors.Is(err, impl.ErrRootNotFound) {
		t.Fatalf("unknown root error = %v, want ErrRootNotFound", err)
	}
}

func TestApplyRootSubtreeInsertsTree(t *testing.T) {
	p := impl.NewImportRootAtomicPlanner()
	parseBatch(t, p, "b1", rootAndChild())
	result, err := p.ApplyRootSubtree("b1", "r1")
	if err != nil {
		t.Fatalf("ApplyRootSubtree failed: %v", err)
	}
	if result.Status != impl.RootAccepted || result.RowsApplied != 2 || result.Revision != 1 {
		t.Fatalf("result = %+v, want accepted subtree of two rows at revision 1", result)
	}
	if got := p.CatalogCount(); got != 2 {
		t.Fatalf("catalog count = %d, want 2", got)
	}
	item, ok := p.ItemOf("sku-root")
	if !ok || item.Title != "Root" || item.Price != 100 || item.RowID != "r1" {
		t.Fatalf("root item = %+v, ok = %v, want inserted root row", item, ok)
	}
	child, ok := p.ItemOf("sku-child")
	if !ok || child.Price != 40 {
		t.Fatalf("child item = %+v, ok = %v, want inserted child row", child, ok)
	}
}

func TestApplyRootSubtreeRejectsWhenRootFails(t *testing.T) {
	p := impl.NewImportRootAtomicPlanner()
	rows := []impl.ImportRow{
		importRow("r1", "", "sku-root", "Root", 0),
		importRow("c1", "r1", "sku-child", "Child", 40),
	}
	parseBatch(t, p, "b1", rows)
	result, err := p.ApplyRootSubtree("b1", "r1")
	if err != nil {
		t.Fatalf("ApplyRootSubtree failed: %v", err)
	}
	if result.Status != impl.RootRejected || result.Reason != impl.ReasonInvalidPrice || result.RowsApplied != 0 {
		t.Fatalf("result = %+v, want rejected root with no rows applied", result)
	}
	if got := p.CatalogCount(); got != 0 {
		t.Fatalf("catalog count = %d, want 0 for a rejected root", got)
	}
}

func TestApplyRootSubtreeRejectsDuplicateKeyAgainstCatalog(t *testing.T) {
	p := impl.NewImportRootAtomicPlanner()
	parseBatch(t, p, "b1", []impl.ImportRow{importRow("r1", "", "sku-a", "A", 100)})
	if _, err := p.ApplyRootSubtree("b1", "r1"); err != nil {
		t.Fatalf("first ApplyRootSubtree failed: %v", err)
	}
	rows := []impl.ImportRow{
		importRow("r2", "", "sku-b", "B", 100),
		importRow("c2", "r2", "sku-a", "Clash", 10),
	}
	parseBatch(t, p, "b2", rows)
	result, err := p.ApplyRootSubtree("b2", "r2")
	if err != nil {
		t.Fatalf("second ApplyRootSubtree failed: %v", err)
	}
	if result.Status != impl.RootRejected || result.Reason != impl.ReasonDuplicateKey {
		t.Fatalf("result = %+v, want rejected duplicate key", result)
	}
	if got := p.CatalogCount(); got != 1 {
		t.Fatalf("catalog count = %d, want 1 after rejected subtree", got)
	}
	if _, ok := p.ItemOf("sku-b"); ok {
		t.Fatal("parent of a rejected subtree leaked into the catalog")
	}
}

func TestSubtreeInTopologicalOrder(t *testing.T) {
	p := impl.NewImportRootAtomicPlanner()
	rows := []impl.ImportRow{
		importRow("r1", "", "sku-root", "Root", 100),
		importRow("c1", "r1", "sku-c1", "C1", 10),
		importRow("c2", "r1", "sku-c2", "C2", 20),
		importRow("g1", "c1", "sku-g1", "G1", 5),
	}
	parseBatch(t, p, "b1", rows)
	subtree, err := p.SubtreeOf("b1", "r1")
	if err != nil {
		t.Fatalf("SubtreeOf failed: %v", err)
	}
	got := make([]string, len(subtree))
	for i, row := range subtree {
		got[i] = row.RowID
	}
	want := []string{"r1", "c1", "g1", "c2"}
	if len(got) != len(want) {
		t.Fatalf("subtree = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("subtree = %v, want %v", got, want)
		}
	}
	if _, err := p.SubtreeOf("b1", "r404"); !errors.Is(err, impl.ErrRootNotFound) {
		t.Fatalf("unknown root error = %v, want ErrRootNotFound", err)
	}
}

func TestReportPartialCountsByRoot(t *testing.T) {
	p := impl.NewImportRootAtomicPlanner()
	rows := []impl.ImportRow{
		importRow("good", "", "sku-good", "Good", 100),
		importRow("bad", "", "sku-bad", "Bad", 0),
	}
	parseBatch(t, p, "b1", rows)
	if _, err := p.ApplyRootSubtree("b1", "good"); err != nil {
		t.Fatalf("apply good root failed: %v", err)
	}
	if _, err := p.ApplyRootSubtree("b1", "bad"); err != nil {
		t.Fatalf("apply bad root failed: %v", err)
	}
	report, err := p.ReportPartial("b1")
	if err != nil {
		t.Fatalf("ReportPartial failed: %v", err)
	}
	if report.Status != impl.BatchPartialSuccess || report.Accepted != 1 || report.Rejected != 1 {
		t.Fatalf("report = %+v, want partial success with 1 accepted and 1 rejected", report)
	}
	if len(report.Roots) != 2 {
		t.Fatalf("report roots = %+v, want 2 root outcomes", report.Roots)
	}
}

func TestReimportSameFileRegistersDuplicate(t *testing.T) {
	p := impl.NewImportRootAtomicPlanner()
	rows := rootAndChild()
	parseBatch(t, p, "b1", rows)
	if _, err := p.ApplyRootSubtree("b1", "r1"); err != nil {
		t.Fatalf("ApplyRootSubtree failed: %v", err)
	}
	report, err := p.ReimportBatch("b1", rows)
	if err != nil {
		t.Fatalf("ReimportBatch failed: %v", err)
	}
	if report.Duplicates != 1 || report.Revised != 0 || report.Accepted != 0 {
		t.Fatalf("report = %+v, want one duplicate registration", report)
	}
	if got := p.CatalogCount(); got != 2 {
		t.Fatalf("catalog count = %d, want 2 after reimport of the same file", got)
	}
	revision, err := p.RevisionOf("sku-root")
	if err != nil {
		t.Fatalf("RevisionOf failed: %v", err)
	}
	if revision != 1 {
		t.Fatalf("revision = %d, want unchanged 1", revision)
	}
}

func TestReimportChangedContentCreatesRevision(t *testing.T) {
	p := impl.NewImportRootAtomicPlanner()
	rows := rootAndChild()
	parseBatch(t, p, "b1", rows)
	if _, err := p.ApplyRootSubtree("b1", "r1"); err != nil {
		t.Fatalf("ApplyRootSubtree failed: %v", err)
	}
	changed := []impl.ImportRow{
		importRow("r1", "", "sku-root", "Root", 100),
		importRow("c1", "r1", "sku-child", "Child", 55),
	}
	report, err := p.ReimportBatch("b1", changed)
	if err != nil {
		t.Fatalf("ReimportBatch failed: %v", err)
	}
	if report.Revised != 1 || report.Duplicates != 0 {
		t.Fatalf("report = %+v, want one revised root", report)
	}
	if got := p.CatalogCount(); got != 2 {
		t.Fatalf("catalog count = %d, want 2 after revision", got)
	}
	revision, err := p.RevisionOf("sku-child")
	if err != nil {
		t.Fatalf("RevisionOf failed: %v", err)
	}
	if revision != 2 {
		t.Fatalf("revision = %d, want 2 after changed content", revision)
	}
	child, _ := p.ItemOf("sku-child")
	if child.Price != 55 {
		t.Fatalf("child price = %d, want revised 55", child.Price)
	}
}

func TestRejectCycleAndListRejected(t *testing.T) {
	p := impl.NewImportRootAtomicPlanner()
	rows := []impl.ImportRow{
		importRow("x", "y", "sku-x", "X", 10),
		importRow("y", "x", "sku-y", "Y", 10),
		importRow("r1", "", "sku-root", "Root", 100),
		importRow("c1", "r1", "sku-child", "Child", 40),
	}
	parseBatch(t, p, "b1", rows)
	rejected, err := p.RejectCycle("b1")
	if err != nil {
		t.Fatalf("RejectCycle failed: %v", err)
	}
	if len(rejected) != 1 || rejected[0].Reason != impl.ReasonCycle {
		t.Fatalf("rejected = %+v, want one cycle rejection", rejected)
	}
	if listed := p.ListRejected("b1"); len(listed) != 1 {
		t.Fatalf("listed rejections = %+v, want one", listed)
	}
	result, err := p.ApplyRootSubtree("b1", "r1")
	if err != nil {
		t.Fatalf("ApplyRootSubtree on healthy root failed: %v", err)
	}
	if result.Status != impl.RootAccepted || result.RowsApplied != 2 {
		t.Fatalf("result = %+v, want healthy root accepted next to the cycle", result)
	}
	if got := p.CatalogCount(); got != 2 {
		t.Fatalf("catalog count = %d, want 2", got)
	}
}
