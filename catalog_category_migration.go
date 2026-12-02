package task

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var (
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
	ErrInvalidMigration  = errors.New("invalid migration")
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
	mu sync.RWMutex

	categories map[categoryKey]categoryRecord
	latest     map[string]int
	skus       map[string]SKU
	migrations map[string]*Migration
}

type categoryKey struct {
	categoryID string
	version    int
}

type categoryRecord struct {
	category Category
	attrs    map[string]AttrSpec
}

// NewCategoryMigrationPlanner builds an empty planner.
func NewCategoryMigrationPlanner() *CategoryMigrationPlanner {
	return &CategoryMigrationPlanner{
		categories: make(map[categoryKey]categoryRecord),
		latest:     make(map[string]int),
		skus:       make(map[string]SKU),
		migrations: make(map[string]*Migration),
	}
}

// RegisterCategory registers one immutable category version.
func (p *CategoryMigrationPlanner) RegisterCategory(categoryID string, version int, attrs []AttrSpec) (Category, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if strings.TrimSpace(categoryID) == "" || version <= 0 {
		return Category{}, ErrInvalidCategory
	}
	key := categoryKey{categoryID: categoryID, version: version}
	if _, exists := p.categories[key]; exists {
		return Category{}, ErrCategoryExists
	}

	attrsCopy := make([]AttrSpec, len(attrs))
	seen := make(map[string]struct{}, len(attrs))
	for i, attr := range attrs {
		if strings.TrimSpace(attr.Name) == "" || strings.TrimSpace(attr.Type) == "" {
			return Category{}, ErrInvalidCategory
		}
		if _, exists := seen[attr.Name]; exists {
			return Category{}, ErrInvalidCategory
		}
		seen[attr.Name] = struct{}{}
		attrsCopy[i] = attr
	}

	category := Category{
		CategoryID: categoryID,
		Version:    version,
		Attributes: attrsCopy,
	}
	attrIndex := make(map[string]AttrSpec, len(attrsCopy))
	for _, attr := range attrsCopy {
		attrIndex[attr.Name] = attr
	}
	p.categories[key] = categoryRecord{category: category, attrs: attrIndex}
	if current, exists := p.latest[categoryID]; !exists || version > current {
		p.latest[categoryID] = version
	}

	return cloneCategory(category), nil
}

// CreateSKU creates one SKU in the latest registered version of a category.
func (p *CategoryMigrationPlanner) CreateSKU(skuID, categoryID string, attrs map[string]string) (SKU, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if strings.TrimSpace(skuID) == "" {
		return SKU{}, ErrInvalidSKU
	}
	version, exists := p.latest[categoryID]
	if !exists {
		return SKU{}, ErrCategoryNotFound
	}
	if _, exists := p.skus[skuID]; exists {
		return SKU{}, ErrSKUExists
	}

	category, exists := p.categories[categoryKey{categoryID: categoryID, version: version}]
	if !exists {
		return SKU{}, ErrCategoryNotFound
	}
	for _, attr := range category.category.Attributes {
		if !attr.Required {
			continue
		}
		value, provided := attrs[attr.Name]
		if !provided || strings.TrimSpace(value) == "" {
			return SKU{}, ErrBlockingGap
		}
		if err := validateAttributeValue(attr, value); err != nil {
			return SKU{}, err
		}
	}

	sku := SKU{
		SKUID:           skuID,
		CategoryID:      categoryID,
		CategoryVersion: version,
		Attributes:      cloneStringMap(attrs),
	}
	p.skus[skuID] = sku
	return cloneSKU(sku), nil
}

// PlanMigration opens one migration and binds both category versions.
func (p *CategoryMigrationPlanner) PlanMigration(migrationID, skuID, toCategoryID string) (Migration, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if strings.TrimSpace(migrationID) == "" {
		return Migration{}, ErrInvalidMigration
	}
	sku, exists := p.skus[skuID]
	if !exists {
		return Migration{}, ErrSKUNotFound
	}
	toVersion, exists := p.latest[toCategoryID]
	if !exists {
		return Migration{}, ErrCategoryNotFound
	}
	if _, exists := p.migrations[migrationID]; exists {
		return Migration{}, ErrMigrationExists
	}

	migration := &Migration{
		MigrationID:  migrationID,
		SKUID:        skuID,
		FromCategory: sku.CategoryID,
		ToCategory:   toCategoryID,
		FromVersion:  sku.CategoryVersion,
		ToVersion:    toVersion,
		State:        MigrationDraft,
		Diff:         AttributeDiff{},
		Values:       make(map[string]string),
		Original:     cloneStringMap(sku.Attributes),
	}
	p.migrations[migrationID] = migration
	return cloneMigration(*migration), nil
}

// GetSKU returns one SKU bound to its current category version.
func (p *CategoryMigrationPlanner) GetSKU(skuID string) (SKU, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	sku, exists := p.skus[skuID]
	if !exists {
		return SKU{}, ErrSKUNotFound
	}
	return cloneSKU(sku), nil
}

// DiffAttributes computes the common, mapped and gap attribute lists.
func (p *CategoryMigrationPlanner) DiffAttributes(migrationID string) (AttributeDiff, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	migration, exists := p.migrations[migrationID]
	if !exists {
		return AttributeDiff{}, ErrMigrationNotFound
	}

	diff := p.buildDiffLocked(migration)
	migration.Diff = cloneDiff(diff)
	if migration.State == MigrationDraft {
		migration.State = MigrationPrechecked
	}
	return cloneDiff(diff), nil
}

// InheritCommon copies values of common attributes into the migration.
func (p *CategoryMigrationPlanner) InheritCommon(migrationID string) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	migration, exists := p.migrations[migrationID]
	if !exists {
		return 0, ErrMigrationNotFound
	}
	if migration.State == MigrationActive || migration.State == MigrationRolledBack {
		return 0, ErrMigrationState
	}

	diff := p.buildDiffLocked(migration)
	migration.Diff = cloneDiff(diff)
	if migration.State == MigrationDraft {
		migration.State = MigrationPrechecked
	}
	if migration.Values == nil {
		migration.Values = make(map[string]string)
	}

	oldCategory, exists := p.categoryLocked(migration.FromCategory, migration.FromVersion)
	if !exists {
		return 0, ErrCategoryNotFound
	}

	copied := 0
	for _, name := range diff.Common {
		oldAttr, exists := oldCategory.attrs[name]
		if !exists {
			continue
		}
		if _, exists := migration.Values[name]; exists {
			continue
		}
		value, exists := migration.Original[name]
		if !exists || strings.TrimSpace(value) == "" {
			continue
		}
		if err := validateAttributeValue(oldAttr, value); err != nil {
			continue
		}
		migration.Values[name] = value
		copied++
	}
	migration.Diff = cloneDiff(p.buildDiffLocked(migration))

	return copied, nil
}

// FillGap records one explicit value for a mapped or gap attribute.
func (p *CategoryMigrationPlanner) FillGap(migrationID, name, value string) (Migration, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	migration, exists := p.migrations[migrationID]
	if !exists {
		return Migration{}, ErrMigrationNotFound
	}
	if migration.State == MigrationActive || migration.State == MigrationRolledBack {
		return Migration{}, ErrMigrationState
	}

	diff := p.buildDiffLocked(migration)
	migration.Diff = cloneDiff(diff)
	if migration.State == MigrationDraft {
		migration.State = MigrationPrechecked
	}

	attr, isMapped, isGap := targetAttributeForFill(diff, p.targetAttributesLocked(migration), name)
	if !isMapped && !isGap {
		return Migration{}, ErrUnknownAttribute
	}
	if strings.TrimSpace(value) == "" {
		return Migration{}, ErrAttributeType
	}
	if err := validateAttributeValue(attr, value); err != nil {
		return Migration{}, err
	}
	if migration.Values == nil {
		migration.Values = make(map[string]string)
	}
	migration.Values[name] = value
	migration.Diff = cloneDiff(p.buildDiffLocked(migration))

	return cloneMigration(*migration), nil
}

// CommitMigration binds the SKU to the target category version.
func (p *CategoryMigrationPlanner) CommitMigration(migrationID string) (CommitResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	migration, exists := p.migrations[migrationID]
	if !exists {
		return CommitResult{}, ErrMigrationNotFound
	}
	if migration.State == MigrationActive || migration.State == MigrationRolledBack {
		return CommitResult{}, ErrMigrationState
	}

	sku, exists := p.skus[migration.SKUID]
	if !exists {
		return CommitResult{}, ErrSKUNotFound
	}
	if sku.CategoryID != migration.FromCategory || sku.CategoryVersion != migration.FromVersion {
		return CommitResult{}, ErrMigrationState
	}
	target, exists := p.categoryLocked(migration.ToCategory, migration.ToVersion)
	if !exists {
		return CommitResult{}, ErrCategoryNotFound
	}

	diff := p.buildDiffLocked(migration)
	for _, attr := range target.category.Attributes {
		value, provided := migration.Values[attr.Name]
		if attr.Required && (!provided || strings.TrimSpace(value) == "") {
			return CommitResult{}, ErrBlockingGap
		}
		if isMappedAttribute(diff, attr.Name) && (!provided || strings.TrimSpace(value) == "") {
			return CommitResult{}, ErrBlockingGap
		}
		if provided && strings.TrimSpace(value) != "" {
			if err := validateAttributeValue(attr, value); err != nil {
				return CommitResult{}, err
			}
		}
	}

	migration.Diff = cloneDiff(diff)
	sku.CategoryID = migration.ToCategory
	sku.CategoryVersion = migration.ToVersion
	sku.Attributes = make(map[string]string, len(migration.Values))
	for _, attr := range target.category.Attributes {
		if value, exists := migration.Values[attr.Name]; exists {
			sku.Attributes[attr.Name] = value
		}
	}
	p.skus[sku.SKUID] = sku
	migration.State = MigrationActive

	return CommitResult{
		SKU:       cloneSKU(sku),
		Migration: cloneMigration(*migration),
	}, nil
}

// RollbackMigration restores the old category and keeps new values as a draft.
func (p *CategoryMigrationPlanner) RollbackMigration(migrationID string) (RollbackResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	migration, exists := p.migrations[migrationID]
	if !exists {
		return RollbackResult{}, ErrMigrationNotFound
	}
	if migration.State != MigrationActive {
		return RollbackResult{}, ErrMigrationState
	}

	sku, exists := p.skus[migration.SKUID]
	if !exists {
		return RollbackResult{}, ErrSKUNotFound
	}
	if migration.Values == nil {
		migration.Values = make(map[string]string)
	}

	sku.CategoryID = migration.FromCategory
	sku.CategoryVersion = migration.FromVersion
	sku.Attributes = cloneStringMap(migration.Original)
	p.skus[sku.SKUID] = sku
	migration.State = MigrationRolledBack

	return RollbackResult{
		SKU:       cloneSKU(sku),
		Migration: cloneMigration(*migration),
		Draft:     cloneStringMap(migration.Values),
	}, nil
}

// ListOrphans lists old-category attributes that the target category no longer has.
func (p *CategoryMigrationPlanner) ListOrphans(migrationID string) []string {
	p.mu.RLock()
	defer p.mu.RUnlock()

	migration, exists := p.migrations[migrationID]
	if !exists {
		return nil
	}
	from, exists := p.categoryLocked(migration.FromCategory, migration.FromVersion)
	if !exists {
		return nil
	}
	to, exists := p.categoryLocked(migration.ToCategory, migration.ToVersion)
	if !exists {
		return nil
	}

	orphans := make([]string, 0, len(from.category.Attributes))
	for _, attr := range from.category.Attributes {
		if _, exists := to.attrs[attr.Name]; !exists {
			orphans = append(orphans, attr.Name)
		}
	}
	sort.Strings(orphans)
	return orphans
}

// ExplainGap returns one gap attribute with its blocking reason.
func (p *CategoryMigrationPlanner) ExplainGap(migrationID, name string) (AttrGap, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	migration, exists := p.migrations[migrationID]
	if !exists {
		return AttrGap{}, ErrMigrationNotFound
	}
	target, exists := p.categoryLocked(migration.ToCategory, migration.ToVersion)
	if !exists {
		return AttrGap{}, ErrCategoryNotFound
	}
	diff := p.buildDiffLocked(migration)

	attr, mapped, gap := targetAttributeForFill(diff, target, name)
	if !mapped && !gap {
		return AttrGap{}, ErrUnknownAttribute
	}
	hasValue := hasNonEmptyValue(migration.Values, name)
	blocking := false
	reason := ""
	if mapped {
		blocking = !hasValue
		for _, mapping := range diff.Mapped {
			if mapping.Name == name {
				reason = mapping.Note
				break
			}
		}
		if blocking {
			reason += "; an explicit target value is required"
		}
	} else {
		blocking = attr.Required && !hasValue
		switch {
		case hasValue:
			reason = "target attribute has an explicit value"
		case attr.Required:
			reason = "required target attribute has no value"
		default:
			reason = "optional target attribute has no value"
		}
	}

	return AttrGap{
		Name:     attr.Name,
		Type:     attr.Type,
		Unit:     attr.Unit,
		Required: attr.Required,
		Blocking: blocking,
		Reason:   reason,
	}, nil
}

// MigrationState returns one migration request.
func (p *CategoryMigrationPlanner) MigrationState(migrationID string) (Migration, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	migration, exists := p.migrations[migrationID]
	if !exists {
		return Migration{}, ErrMigrationNotFound
	}
	return cloneMigration(*migration), nil
}

// DraftValues returns the new-category values kept after rollback.
func (p *CategoryMigrationPlanner) DraftValues(migrationID string) map[string]string {
	p.mu.RLock()
	defer p.mu.RUnlock()

	migration, exists := p.migrations[migrationID]
	if !exists || migration.State != MigrationRolledBack {
		return nil
	}
	return cloneStringMap(migration.Values)
}

func (p *CategoryMigrationPlanner) categoryLocked(categoryID string, version int) (categoryRecord, bool) {
	category, exists := p.categories[categoryKey{categoryID: categoryID, version: version}]
	return category, exists
}

func (p *CategoryMigrationPlanner) targetAttributesLocked(migration *Migration) categoryRecord {
	category, _ := p.categoryLocked(migration.ToCategory, migration.ToVersion)
	return category
}

func (p *CategoryMigrationPlanner) buildDiffLocked(migration *Migration) AttributeDiff {
	from, _ := p.categoryLocked(migration.FromCategory, migration.FromVersion)
	to, _ := p.categoryLocked(migration.ToCategory, migration.ToVersion)

	common := make([]string, 0, len(to.category.Attributes))
	mapped := make([]AttrMapping, 0, len(to.category.Attributes))
	gaps := make([]AttrGap, 0, len(to.category.Attributes))

	for _, targetAttr := range to.category.Attributes {
		fromAttr, exists := from.attrs[targetAttr.Name]
		if !exists {
			gaps = append(gaps, AttrGap{
				Name:     targetAttr.Name,
				Type:     targetAttr.Type,
				Unit:     targetAttr.Unit,
				Required: targetAttr.Required,
				Blocking: targetAttr.Required && !hasNonEmptyValue(migration.Values, targetAttr.Name),
				Reason:   gapReason(targetAttr.Required, hasNonEmptyValue(migration.Values, targetAttr.Name)),
			})
			continue
		}

		switch {
		case fromAttr.Type == targetAttr.Type && fromAttr.Unit == targetAttr.Unit:
			common = append(common, targetAttr.Name)
		default:
			mapped = append(mapped, AttrMapping{
				Name:     targetAttr.Name,
				FromType: fromAttr.Type,
				ToType:   targetAttr.Type,
				Note:     mappingNote(fromAttr, targetAttr),
			})
		}
	}

	sort.Strings(common)
	sort.Slice(mapped, func(i, j int) bool {
		return mapped[i].Name < mapped[j].Name
	})
	sort.Slice(gaps, func(i, j int) bool {
		return gaps[i].Name < gaps[j].Name
	})

	return AttributeDiff{
		Common: common,
		Mapped: mapped,
		Gaps:   gaps,
	}
}

func targetAttributeForFill(diff AttributeDiff, target categoryRecord, name string) (AttrSpec, bool, bool) {
	attr, exists := target.attrs[name]
	if !exists {
		return AttrSpec{}, false, false
	}
	for _, mapping := range diff.Mapped {
		if mapping.Name == name {
			return attr, true, false
		}
	}
	for _, gap := range diff.Gaps {
		if gap.Name == name {
			return attr, false, true
		}
	}
	return AttrSpec{}, false, false
}

func isMappedAttribute(diff AttributeDiff, name string) bool {
	for _, mapping := range diff.Mapped {
		if mapping.Name == name {
			return true
		}
	}
	return false
}

func mappingNote(from, to AttrSpec) string {
	switch {
	case from.Type != to.Type && from.Unit != to.Unit:
		return fmt.Sprintf("type changed from %s to %s and unit changed from %q to %q; explicit target value required", from.Type, to.Type, from.Unit, to.Unit)
	case from.Type != to.Type:
		return fmt.Sprintf("type changed from %s to %s; explicit target value required", from.Type, to.Type)
	default:
		return fmt.Sprintf("unit changed from %q to %q; explicit target value required", from.Unit, to.Unit)
	}
}

func gapReason(required, hasValue bool) string {
	switch {
	case hasValue:
		return "target attribute has an explicit value"
	case required:
		return "required target attribute has no value"
	default:
		return "optional target attribute has no value"
	}
}

func hasNonEmptyValue(values map[string]string, name string) bool {
	value, exists := values[name]
	return exists && strings.TrimSpace(value) != ""
}

func validateAttributeValue(attr AttrSpec, value string) error {
	if strings.TrimSpace(value) == "" {
		return ErrAttributeType
	}

	switch strings.ToLower(strings.TrimSpace(attr.Type)) {
	case "string", "text", "varchar", "char":
		return nil
	case "int", "integer", "long", "short", "int8", "int16", "int32", "int64":
		if _, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64); err != nil {
			return ErrAttributeType
		}
	case "uint", "uint8", "uint16", "uint32", "uint64":
		if _, err := strconv.ParseUint(strings.TrimSpace(value), 10, 64); err != nil {
			return ErrAttributeType
		}
	case "number", "numeric", "float", "float32", "float64", "double", "decimal":
		number, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
			return ErrAttributeType
		}
	case "bool", "boolean":
		if _, err := strconv.ParseBool(strings.TrimSpace(value)); err != nil {
			return ErrAttributeType
		}
	default:
		return nil
	}
	return nil
}

func cloneCategory(category Category) Category {
	return Category{
		CategoryID: category.CategoryID,
		Version:    category.Version,
		Attributes: append([]AttrSpec(nil), category.Attributes...),
	}
}

func cloneSKU(sku SKU) SKU {
	return SKU{
		SKUID:           sku.SKUID,
		CategoryID:      sku.CategoryID,
		CategoryVersion: sku.CategoryVersion,
		Attributes:      cloneStringMap(sku.Attributes),
	}
}

func cloneMigration(migration Migration) Migration {
	return Migration{
		MigrationID:  migration.MigrationID,
		SKUID:        migration.SKUID,
		FromCategory: migration.FromCategory,
		ToCategory:   migration.ToCategory,
		FromVersion:  migration.FromVersion,
		ToVersion:    migration.ToVersion,
		State:        migration.State,
		Diff:         cloneDiff(migration.Diff),
		Values:       cloneStringMap(migration.Values),
		Original:     cloneStringMap(migration.Original),
	}
}

func cloneDiff(diff AttributeDiff) AttributeDiff {
	return AttributeDiff{
		Common: append([]string(nil), diff.Common...),
		Mapped: append([]AttrMapping(nil), diff.Mapped...),
		Gaps:   append([]AttrGap(nil), diff.Gaps...),
	}
}

func cloneStringMap(values map[string]string) map[string]string {
	if values == nil {
		return make(map[string]string)
	}
	clone := make(map[string]string, len(values))
	for key, value := range values {
		clone[key] = value
	}
	return clone
}
