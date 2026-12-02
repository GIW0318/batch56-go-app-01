package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrCategoryExists    = errors.New("category version already registered")
	ErrInvalidCategory   = errors.New("invalid category")
	ErrCategoryNotFound  = errors.New("category not found")
	ErrSKUExists         = errors.New("sku already exists")
	ErrSKUNotFound       = errors.New("sku not found")
	ErrInvalidSKU        = errors.New("invalid sku")
	ErrMigrationExists   = errors.New("migration already exists")
	ErrMigrationNotFound = errors.New("migration not found")
	ErrMigrationState    = errors.New("migration state does not allow the operation")
	ErrUnknownAttribute  = errors.New("attribute is not part of the migration")
	ErrBlockingGap       = errors.New("blocking attribute gap remains")
	ErrAttributeType     = errors.New("attribute value does not match the target type")
)

// Migration states.
const (
	MigrationDraft      = "draft"
	MigrationPrechecked = "prechecked"
	MigrationPending    = "pending"
	MigrationActive     = "active"
	MigrationRolledBack = "rolled_back"
)

// Attribute diff kinds.
const (
	AttrKindCommon = "common"
	AttrKindMapped = "mapped"
	AttrKindGap    = "gap"
)

// AttrSpec is one attribute definition of a category version.
type AttrSpec struct {
	Name     string
	Type     string
	Unit     string
	Required bool
}

// Category is one immutable category version.
type Category struct {
	CategoryID string
	Version    int
	Attributes []AttrSpec
}

// AttrMapping is one same-name attribute whose type changed between category versions.
type AttrMapping struct {
	Name     string
	FromType string
	ToType   string
	Note     string
}

// AttrGap is one target-only attribute that the old category does not provide.
type AttrGap struct {
	Name     string
	Type     string
	Unit     string
	Required bool
	Blocking bool
	Reason   string
}

// AttributeDiff is the three-part attribute comparison produced by one precheck.
type AttributeDiff struct {
	Common []string
	Mapped []AttrMapping
	Gaps   []AttrGap
}

// SKU is one product bound to one category version.
type SKU struct {
	SKUID           string
	CategoryID      string
	CategoryVersion int
	Attributes      map[string]string
}

// Migration is one category migration request.
type Migration struct {
	MigrationID  string
	SKUID        string
	FromCategory string
	ToCategory   string
	FromVersion  int
	ToVersion    int
	State        string
	Diff         AttributeDiff
	Values       map[string]string
	Original     map[string]string
}

// CommitResult reports one committed migration.
type CommitResult struct {
	SKU       SKU
	Migration Migration
}

// RollbackResult reports one rolled back migration and its kept draft values.
type RollbackResult struct {
	SKU       SKU
	Migration Migration
	Draft     map[string]string
}

// CategoryMigrationPlanner plans and applies category migrations for SKUs.
type CategoryMigrationPlanner struct {
}

// NewCategoryMigrationPlanner builds an empty planner.
func NewCategoryMigrationPlanner() *CategoryMigrationPlanner {
	return &CategoryMigrationPlanner{}
}

// RegisterCategory registers one immutable category version.
func (p *CategoryMigrationPlanner) RegisterCategory(categoryID string, version int, attrs []AttrSpec) (Category, error) {
	return Category{}, errNotImplemented
}

// CreateSKU creates one SKU in the latest registered version of a category.
func (p *CategoryMigrationPlanner) CreateSKU(skuID, categoryID string, attrs map[string]string) (SKU, error) {
	return SKU{}, errNotImplemented
}

// PlanMigration opens one migration and binds both category versions.
func (p *CategoryMigrationPlanner) PlanMigration(migrationID, skuID, toCategoryID string) (Migration, error) {
	return Migration{}, errNotImplemented
}

// GetSKU returns one SKU bound to its current category version.
func (p *CategoryMigrationPlanner) GetSKU(skuID string) (SKU, error) {
	return SKU{}, errNotImplemented
}

// DiffAttributes computes the common, mapped and gap attribute lists.
func (p *CategoryMigrationPlanner) DiffAttributes(migrationID string) (AttributeDiff, error) {
	return AttributeDiff{}, errNotImplemented
}

// InheritCommon copies values of common attributes into the migration.
func (p *CategoryMigrationPlanner) InheritCommon(migrationID string) (int, error) {
	return 0, errNotImplemented
}

// FillGap records one explicit value for a mapped or gap attribute.
func (p *CategoryMigrationPlanner) FillGap(migrationID, name, value string) (Migration, error) {
	return Migration{}, errNotImplemented
}

// CommitMigration binds the SKU to the target category version.
func (p *CategoryMigrationPlanner) CommitMigration(migrationID string) (CommitResult, error) {
	return CommitResult{}, errNotImplemented
}

// RollbackMigration restores the old category and keeps new values as a draft.
func (p *CategoryMigrationPlanner) RollbackMigration(migrationID string) (RollbackResult, error) {
	return RollbackResult{}, errNotImplemented
}

// ListOrphans lists old-category attributes that the target category no longer has.
func (p *CategoryMigrationPlanner) ListOrphans(migrationID string) []string {
	return nil
}

// ExplainGap returns one gap attribute with its blocking reason.
func (p *CategoryMigrationPlanner) ExplainGap(migrationID, name string) (AttrGap, error) {
	return AttrGap{}, errNotImplemented
}

// MigrationState returns one migration request.
func (p *CategoryMigrationPlanner) MigrationState(migrationID string) (Migration, error) {
	return Migration{}, errNotImplemented
}

// DraftValues returns the new-category values kept after rollback.
func (p *CategoryMigrationPlanner) DraftValues(migrationID string) map[string]string {
	return nil
}
