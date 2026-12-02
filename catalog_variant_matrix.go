package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidProduct   = errors.New("invalid product id")
	ErrInvalidAxis      = errors.New("invalid attribute axis")
	ErrDuplicateAxis    = errors.New("duplicate attribute axis")
	ErrNoAxes           = errors.New("no attribute axes declared")
	ErrInvalidVariant   = errors.New("invalid variant")
	ErrVariantNotFound  = errors.New("variant not found")
	ErrVariantRetired   = errors.New("variant is already retired")
	ErrNoVariants       = errors.New("no active variants to publish")
	ErrNothingToPublish = errors.New("matrix is unchanged since the last published version")
)

// Variant status values.
const (
	VariantActive  = "active"
	VariantRetired = "retired"
)

// Axis is one attribute axis with its ordered values.
type Axis struct {
	Name   string
	Values []string
}

// Variant is one cell of the cartesian product of the attribute axes.
type Variant struct {
	Code      string
	ProductID string
	Values    []string
	Status    string
	Tombstone bool
	Price     int64
	Stock     int64
	Sold      int64
}

// MatrixVersion is one published snapshot of the active variant codes.
type MatrixVersion struct {
	Version      int
	ProductID    string
	VariantCodes []string
	Superseded   bool
}

// MatrixDiff lists what a proposed axis declaration would add and retire.
type MatrixDiff struct {
	Added     []string
	Retired   []string
	Unchanged []string
}

// VariantMatrixBuilder builds and versions the variant matrix of one product.
type VariantMatrixBuilder struct {
	mu        sync.Mutex
	productID string
	axes      []Axis
	variants  map[string]*Variant
	versions  []MatrixVersion
}

// NewVariantMatrixBuilder builds a matrix builder for one product.
func NewVariantMatrixBuilder(productID string) (*VariantMatrixBuilder, error) {
	return nil, errNotImplemented
}

// DeclareAxes replaces the declared attribute axes after validation.
func (b *VariantMatrixBuilder) DeclareAxes(axes []Axis) error {
	return errNotImplemented
}

// GenerateMatrix generates the variants of the current axe declaration.
func (b *VariantMatrixBuilder) GenerateMatrix() ([]Variant, error) {
	return nil, errNotImplemented
}

// DiffMatrix compares a proposed axe declaration with the current matrix.
func (b *VariantMatrixBuilder) DiffMatrix(axes []Axis) (MatrixDiff, error) {
	return MatrixDiff{}, errNotImplemented
}

// RetireVariant turns one variant into a tombstone keeping its code.
func (b *VariantMatrixBuilder) RetireVariant(code string) (Variant, error) {
	return Variant{}, errNotImplemented
}

// StabilizeCode derives the stable code of one value combination.
func (b *VariantMatrixBuilder) StabilizeCode(values []string) (string, error) {
	return "", errNotImplemented
}

// PublishMatrix publishes the current active variants as a new version.
func (b *VariantMatrixBuilder) PublishMatrix() (MatrixVersion, error) {
	return MatrixVersion{}, errNotImplemented
}

// ResolveLegacyVariant resolves one code including retired tombstones.
func (b *VariantMatrixBuilder) ResolveLegacyVariant(code string) (Variant, error) {
	return Variant{}, errNotImplemented
}

// ListRetired returns the tombstoned variants sorted by code.
func (b *VariantMatrixBuilder) ListRetired() []Variant {
	return nil
}

// ListVariants returns every variant sorted by code.
func (b *VariantMatrixBuilder) ListVariants() []Variant {
	return nil
}

// SetVariantPrice updates the price of one active variant.
func (b *VariantMatrixBuilder) SetVariantPrice(code string, price int64) error {
	return errNotImplemented
}

// SetVariantStock updates the stock of one active variant.
func (b *VariantMatrixBuilder) SetVariantStock(code string, stock int64) error {
	return errNotImplemented
}

// RecordSale books sold units on one active variant.
func (b *VariantMatrixBuilder) RecordSale(code string, qty int64) error {
	return errNotImplemented
}

// CurrentVersion returns the latest published version number.
func (b *VariantMatrixBuilder) CurrentVersion() int {
	return 0
}

// VariantCount returns how many variants exist including tombstones.
func (b *VariantMatrixBuilder) VariantCount() int {
	return 0
}

// ListVersions returns the published versions in order.
func (b *VariantMatrixBuilder) ListVersions() []MatrixVersion {
	return nil
}
