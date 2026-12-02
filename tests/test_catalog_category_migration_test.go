package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-catalog-03"
)

func registerOldCategory(t *testing.T, p *impl.CategoryMigrationPlanner) {
	t.Helper()
	attrs := []impl.AttrSpec{
		{Name: "color", Type: "string", Required: true},
		{Name: "weight", Type: "string", Required: true},
		{Name: "legacy", Type: "string", Required: true},
	}
	if _, err := p.RegisterCategory("cat-old", 1, attrs); err != nil {
		t.Fatalf("RegisterCategory(cat-old) failed: %v", err)
	}
}

func registerNewCategory(t *testing.T, p *impl.CategoryMigrationPlanner) {
	t.Helper()
	attrs := []impl.AttrSpec{
		{Name: "color", Type: "string", Required: true},
		{Name: "weight", Type: "int", Required: true},
		{Name: "material", Type: "string", Required: true},
	}
	if _, err := p.RegisterCategory("cat-new", 2, attrs); err != nil {
		t.Fatalf("RegisterCategory(cat-new) failed: %v", err)
	}
}

func setupCatalog(t *testing.T) (*impl.CategoryMigrationPlanner, string) {
	t.Helper()
	p := impl.NewCategoryMigrationPlanner()
	registerOldCategory(t, p)
	registerNewCategory(t, p)
	if _, err := p.CreateSKU("sku-1", "cat-old", map[string]string{
		"color":  "red",
		"weight": "10",
		"legacy": "keep",
	}); err != nil {
		t.Fatalf("CreateSKU failed: %v", err)
	}
	if _, err := p.PlanMigration("mig-1", "sku-1", "cat-new"); err != nil {
		t.Fatalf("PlanMigration failed: %v", err)
	}
	return p, "mig-1"
}

func mustDiff(t *testing.T, p *impl.CategoryMigrationPlanner, migrationID string) impl.AttributeDiff {
	t.Helper()
	diff, err := p.DiffAttributes(migrationID)
	if err != nil {
		t.Fatalf("DiffAttributes(%q) failed: %v", migrationID, err)
	}
	return diff
}

func prepareCommittable(t *testing.T, p *impl.CategoryMigrationPlanner, migrationID string) {
	t.Helper()
	mustDiff(t, p, migrationID)
	if _, err := p.InheritCommon(migrationID); err != nil {
		t.Fatalf("InheritCommon failed: %v", err)
	}
	if _, err := p.FillGap(migrationID, "weight", "10"); err != nil {
		t.Fatalf("FillGap(weight) failed: %v", err)
	}
	if _, err := p.FillGap(migrationID, "material", "steel"); err != nil {
		t.Fatalf("FillGap(material) failed: %v", err)
	}
}

func TestRegisterCategoryRejectsDuplicateVersion(t *testing.T) {
	p := impl.NewCategoryMigrationPlanner()
	registerOldCategory(t, p)
	if _, err := p.RegisterCategory("cat-old", 1, []impl.AttrSpec{{Name: "color", Type: "string"}}); !errors.Is(err, impl.ErrCategoryExists) {
		t.Fatalf("duplicate category error = %v, want ErrCategoryExists", err)
	}
	if _, err := p.RegisterCategory("cat-x", 0, []impl.AttrSpec{{Name: "color", Type: "string"}}); !errors.Is(err, impl.ErrInvalidCategory) {
		t.Fatalf("zero version error = %v, want ErrInvalidCategory", err)
	}
	if _, err := p.RegisterCategory("cat-y", 1, []impl.AttrSpec{{Name: "", Type: "string"}}); !errors.Is(err, impl.ErrInvalidCategory) {
		t.Fatalf("empty attribute name error = %v, want ErrInvalidCategory", err)
	}
	if _, err := p.RegisterCategory("cat-z", 1, []impl.AttrSpec{{Name: "color", Type: "string"}, {Name: "color", Type: "int"}}); !errors.Is(err, impl.ErrInvalidCategory) {
		t.Fatalf("duplicate attribute error = %v, want ErrInvalidCategory", err)
	}
}

func TestCreateSKURejectsUnknownCategory(t *testing.T) {
	p := impl.NewCategoryMigrationPlanner()
	registerOldCategory(t, p)
	if _, err := p.CreateSKU("sku-x", "cat-missing", map[string]string{"color": "red"}); !errors.Is(err, impl.ErrCategoryNotFound) {
		t.Fatalf("unknown category error = %v, want ErrCategoryNotFound", err)
	}
	if _, err := p.CreateSKU("sku-1", "cat-old", map[string]string{"color": "red", "weight": "10", "legacy": "keep"}); err != nil {
		t.Fatalf("CreateSKU failed: %v", err)
	}
	if _, err := p.CreateSKU("sku-1", "cat-old", map[string]string{"color": "blue"}); !errors.Is(err, impl.ErrSKUExists) {
		t.Fatalf("duplicate SKU error = %v, want ErrSKUExists", err)
	}
	if _, err := p.CreateSKU("", "cat-old", map[string]string{"color": "red"}); !errors.Is(err, impl.ErrInvalidSKU) {
		t.Fatalf("empty SKU error = %v, want ErrInvalidSKU", err)
	}
}

func TestPlanMigrationBindsBothVersions(t *testing.T) {
	p, migrationID := setupCatalog(t)
	migration, err := p.MigrationState(migrationID)
	if err != nil {
		t.Fatalf("MigrationState failed: %v", err)
	}
	if migration.FromCategory != "cat-old" || migration.FromVersion != 1 {
		t.Fatalf("source binding = %s v%d, want cat-old v1", migration.FromCategory, migration.FromVersion)
	}
	if migration.ToCategory != "cat-new" || migration.ToVersion != 2 {
		t.Fatalf("target binding = %s v%d, want cat-new v2", migration.ToCategory, migration.ToVersion)
	}
	if migration.State != impl.MigrationDraft {
		t.Fatalf("migration state = %q, want draft", migration.State)
	}
}

func TestPlanMigrationUnknownSKU(t *testing.T) {
	p := impl.NewCategoryMigrationPlanner()
	registerOldCategory(t, p)
	registerNewCategory(t, p)
	if _, err := p.PlanMigration("mig-x", "sku-missing", "cat-new"); !errors.Is(err, impl.ErrSKUNotFound) {
		t.Fatalf("unknown SKU error = %v, want ErrSKUNotFound", err)
	}
	if _, err := p.PlanMigration("mig-x", "sku-1", "cat-missing"); !errors.Is(err, impl.ErrSKUNotFound) {
		t.Fatalf("unknown SKU before target error = %v, want ErrSKUNotFound", err)
	}
	if _, err := p.CreateSKU("sku-1", "cat-old", map[string]string{"color": "red", "weight": "10", "legacy": "keep"}); err != nil {
		t.Fatalf("CreateSKU failed: %v", err)
	}
	if _, err := p.PlanMigration("mig-x", "sku-1", "cat-missing"); !errors.Is(err, impl.ErrCategoryNotFound) {
		t.Fatalf("unknown target error = %v, want ErrCategoryNotFound", err)
	}
	if _, err := p.PlanMigration("mig-1", "sku-1", "cat-new"); err != nil {
		t.Fatalf("PlanMigration failed: %v", err)
	}
	if _, err := p.PlanMigration("mig-1", "sku-1", "cat-new"); !errors.Is(err, impl.ErrMigrationExists) {
		t.Fatalf("duplicate migration error = %v, want ErrMigrationExists", err)
	}
}

func TestDiffAttributesSplitsCommonMappedAndGaps(t *testing.T) {
	p, migrationID := setupCatalog(t)
	diff := mustDiff(t, p, migrationID)
	if len(diff.Common) != 1 || diff.Common[0] != "color" {
		t.Fatalf("common = %v, want [color]", diff.Common)
	}
	if len(diff.Mapped) != 1 || diff.Mapped[0].Name != "weight" {
		t.Fatalf("mapped = %+v, want weight", diff.Mapped)
	}
	if len(diff.Gaps) != 1 || diff.Gaps[0].Name != "material" || !diff.Gaps[0].Required || !diff.Gaps[0].Blocking {
		t.Fatalf("gaps = %+v, want blocking required material", diff.Gaps)
	}
	migration, err := p.MigrationState(migrationID)
	if err != nil {
		t.Fatalf("MigrationState failed: %v", err)
	}
	if migration.State != impl.MigrationPrechecked {
		t.Fatalf("migration state = %q, want prechecked", migration.State)
	}
}

func TestDiffAttributesRequiresPlannedMigration(t *testing.T) {
	p := impl.NewCategoryMigrationPlanner()
	if _, err := p.DiffAttributes("mig-missing"); !errors.Is(err, impl.ErrMigrationNotFound) {
		t.Fatalf("missing migration error = %v, want ErrMigrationNotFound", err)
	}
	if _, err := p.MigrationState("mig-missing"); !errors.Is(err, impl.ErrMigrationNotFound) {
		t.Fatalf("missing migration state error = %v, want ErrMigrationNotFound", err)
	}
}

func TestSameNameDifferentTypeIsMappedNotCommon(t *testing.T) {
	p, migrationID := setupCatalog(t)
	diff := mustDiff(t, p, migrationID)
	for _, name := range diff.Common {
		if name == "weight" {
			t.Fatalf("weight appeared in common list %v, want mapped", diff.Common)
		}
	}
	mapping := diff.Mapped[0]
	if mapping.FromType != "string" || mapping.ToType != "int" || mapping.Note == "" {
		t.Fatalf("mapping = %+v, want string to int with note", mapping)
	}
}

func TestInheritCommonCopiesValues(t *testing.T) {
	p, migrationID := setupCatalog(t)
	mustDiff(t, p, migrationID)
	count, err := p.InheritCommon(migrationID)
	if err != nil {
		t.Fatalf("InheritCommon failed: %v", err)
	}
	if count != 1 {
		t.Fatalf("inherited count = %d, want 1", count)
	}
	migration, err := p.MigrationState(migrationID)
	if err != nil {
		t.Fatalf("MigrationState failed: %v", err)
	}
	if migration.Values["color"] != "red" {
		t.Fatalf("inherited color = %q, want red", migration.Values["color"])
	}
	if _, ok := migration.Values["weight"]; ok {
		t.Fatalf("weight was inherited, want explicit mapping only")
	}
}

func TestFillGapRejectsUnknownAttribute(t *testing.T) {
	p, migrationID := setupCatalog(t)
	mustDiff(t, p, migrationID)
	gap, err := p.ExplainGap(migrationID, "material")
	if err != nil {
		t.Fatalf("ExplainGap failed: %v", err)
	}
	if !gap.Blocking || !gap.Required || gap.Reason == "" {
		t.Fatalf("gap = %+v, want blocking required material with reason", gap)
	}
	if _, err := p.FillGap(migrationID, "mystery", "value"); !errors.Is(err, impl.ErrUnknownAttribute) {
		t.Fatalf("unknown attribute error = %v, want ErrUnknownAttribute", err)
	}
	if _, err := p.FillGap(migrationID, "material", ""); !errors.Is(err, impl.ErrAttributeType) {
		t.Fatalf("empty value error = %v, want ErrAttributeType", err)
	}
	filled, err := p.FillGap(migrationID, "material", "steel")
	if err != nil {
		t.Fatalf("FillGap(material) failed: %v", err)
	}
	if filled.Values["material"] != "steel" {
		t.Fatalf("filled material = %q, want steel", filled.Values["material"])
	}
	after, err := p.ExplainGap(migrationID, "material")
	if err != nil {
		t.Fatalf("ExplainGap after fill failed: %v", err)
	}
	if after.Blocking {
		t.Fatalf("gap after fill = %+v, want no longer blocking", after)
	}
}

func TestCommitRejectsBlockingGap(t *testing.T) {
	p, migrationID := setupCatalog(t)
	mustDiff(t, p, migrationID)
	if _, err := p.InheritCommon(migrationID); err != nil {
		t.Fatalf("InheritCommon failed: %v", err)
	}
	if _, err := p.FillGap(migrationID, "weight", "10"); err != nil {
		t.Fatalf("FillGap(weight) failed: %v", err)
	}
	if _, err := p.CommitMigration(migrationID); !errors.Is(err, impl.ErrBlockingGap) {
		t.Fatalf("commit with gap error = %v, want ErrBlockingGap", err)
	}
	sku, err := p.GetSKU("sku-1")
	if err != nil {
		t.Fatalf("GetSKU failed: %v", err)
	}
	if sku.CategoryID != "cat-old" || sku.CategoryVersion != 1 {
		t.Fatalf("SKU after failed commit = %s v%d, want cat-old v1", sku.CategoryID, sku.CategoryVersion)
	}
}

func TestCommitBindsSKUToNewCategoryVersion(t *testing.T) {
	p, migrationID := setupCatalog(t)
	prepareCommittable(t, p, migrationID)
	result, err := p.CommitMigration(migrationID)
	if err != nil {
		t.Fatalf("CommitMigration failed: %v", err)
	}
	if result.SKU.CategoryID != "cat-new" || result.SKU.CategoryVersion != 2 {
		t.Fatalf("SKU = %s v%d, want cat-new v2", result.SKU.CategoryID, result.SKU.CategoryVersion)
	}
	want := map[string]string{"color": "red", "weight": "10", "material": "steel"}
	for name, value := range want {
		if result.SKU.Attributes[name] != value {
			t.Fatalf("SKU attribute %q = %q, want %q", name, result.SKU.Attributes[name], value)
		}
	}
	if result.Migration.State != impl.MigrationActive {
		t.Fatalf("migration state = %q, want active", result.Migration.State)
	}
}

func TestRollbackRestoresOldCategoryAndKeepsDraft(t *testing.T) {
	p, migrationID := setupCatalog(t)
	prepareCommittable(t, p, migrationID)
	if _, err := p.CommitMigration(migrationID); err != nil {
		t.Fatalf("CommitMigration failed: %v", err)
	}
	result, err := p.RollbackMigration(migrationID)
	if err != nil {
		t.Fatalf("RollbackMigration failed: %v", err)
	}
	if result.SKU.CategoryID != "cat-old" || result.SKU.CategoryVersion != 1 {
		t.Fatalf("rolled back SKU = %s v%d, want cat-old v1", result.SKU.CategoryID, result.SKU.CategoryVersion)
	}
	if result.SKU.Attributes["legacy"] != "keep" || result.SKU.Attributes["weight"] != "10" {
		t.Fatalf("rolled back attributes = %+v, want original values", result.SKU.Attributes)
	}
	if result.Draft["material"] != "steel" || result.Draft["weight"] != "10" {
		t.Fatalf("draft = %+v, want new category values kept", result.Draft)
	}
	if result.Migration.State != impl.MigrationRolledBack {
		t.Fatalf("migration state = %q, want rolled_back", result.Migration.State)
	}
	if draft := p.DraftValues(migrationID); draft["material"] != "steel" {
		t.Fatalf("DraftValues = %+v, want material steel", draft)
	}
}

func TestRollbackBeforeCommitRejected(t *testing.T) {
	p, migrationID := setupCatalog(t)
	prepareCommittable(t, p, migrationID)
	if _, err := p.RollbackMigration(migrationID); !errors.Is(err, impl.ErrMigrationState) {
		t.Fatalf("early rollback error = %v, want ErrMigrationState", err)
	}
}

func TestConcurrentCommitOnlyOneWins(t *testing.T) {
	p, migrationID := setupCatalog(t)
	prepareCommittable(t, p, migrationID)
	const workers = 8
	results := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := p.CommitMigration(migrationID)
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	successes := 0
	stateErrors := 0
	for err := range results {
		if err == nil {
			successes++
			continue
		}
		if !errors.Is(err, impl.ErrMigrationState) {
			t.Fatalf("concurrent commit error = %v, want ErrMigrationState", err)
		}
		stateErrors++
	}
	if successes != 1 || stateErrors != workers-1 {
		t.Fatalf("successes = %d state errors = %d, want 1 and %d", successes, stateErrors, workers-1)
	}
	migration, err := p.MigrationState(migrationID)
	if err != nil {
		t.Fatalf("MigrationState failed: %v", err)
	}
	if migration.State != impl.MigrationActive {
		t.Fatalf("migration state = %q, want active", migration.State)
	}
}

func TestListOrphansReportsOldOnlyAttributes(t *testing.T) {
	p, migrationID := setupCatalog(t)
	mustDiff(t, p, migrationID)
	orphans := p.ListOrphans(migrationID)
	if len(orphans) != 1 || orphans[0] != "legacy" {
		t.Fatalf("orphans = %v, want [legacy]", orphans)
	}
}
