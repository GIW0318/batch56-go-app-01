package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
)

var (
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
	if strings.TrimSpace(productID) == "" {
		return nil, ErrInvalidProduct
	}
	return &VariantMatrixBuilder{
		productID: productID,
		variants:  make(map[string]*Variant),
	}, nil
}

// DeclareAxes replaces the declared attribute axes after validation.
func (b *VariantMatrixBuilder) DeclareAxes(axes []Axis) error {
	if err := validateAxes(axes); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.axes = cloneAxes(axes)
	return nil
}

// GenerateMatrix generates the variants of the current axe declaration.
func (b *VariantMatrixBuilder) GenerateMatrix() ([]Variant, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.axes) == 0 {
		return nil, ErrNoAxes
	}

	desired := make(map[string]bool)
	for _, values := range cartesianProduct(b.axes) {
		code := b.codeLocked(values)
		desired[code] = true
		if _, exists := b.variants[code]; !exists {
			b.variants[code] = &Variant{
				Code:      code,
				ProductID: b.productID,
				Values:    append([]string(nil), values...),
				Status:    VariantActive,
			}
		}
	}

	// Combinations absent from the new declaration are retired in code order;
	// they stay in the map as tombstones instead of being deleted.
	missing := make([]string, 0)
	for code, variant := range b.variants {
		if variant.Status == VariantActive && !desired[code] {
			missing = append(missing, code)
		}
	}
	sort.Strings(missing)
	for _, code := range missing {
		if variant, ok := b.variants[code]; ok && variant.Status == VariantActive {
			variant.Status = VariantRetired
			variant.Tombstone = true
		}
	}

	return b.activeVariantsLocked(), nil
}

// DiffMatrix compares a proposed axe declaration with the current matrix.
func (b *VariantMatrixBuilder) DiffMatrix(axes []Axis) (MatrixDiff, error) {
	if err := validateAxes(axes); err != nil {
		return MatrixDiff{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	proposed := make(map[string]bool)
	for _, values := range cartesianProduct(axes) {
		proposed[b.codeLocked(values)] = true
	}

	diff := MatrixDiff{
		Added:     make([]string, 0),
		Retired:   make([]string, 0),
		Unchanged: make([]string, 0),
	}
	for _, variant := range b.activeVariantsLocked() {
		if proposed[variant.Code] {
			diff.Unchanged = append(diff.Unchanged, variant.Code)
		} else {
			diff.Retired = append(diff.Retired, variant.Code)
		}
	}
	for code := range proposed {
		if _, exists := b.variants[code]; !exists {
			diff.Added = append(diff.Added, code)
		}
	}
	sort.Strings(diff.Added)
	sort.Strings(diff.Retired)
	sort.Strings(diff.Unchanged)
	return diff, nil
}

// RetireVariant turns one variant into a tombstone keeping its code.
func (b *VariantMatrixBuilder) RetireVariant(code string) (Variant, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	variant, ok := b.variants[code]
	if !ok {
		return Variant{}, ErrVariantNotFound
	}
	if variant.Tombstone {
		return Variant{}, ErrVariantRetired
	}
	variant.Status = VariantRetired
	variant.Tombstone = true
	return snapshotVariant(variant), nil
}

// StabilizeCode derives the stable code of one value combination.
func (b *VariantMatrixBuilder) StabilizeCode(values []string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.axes) == 0 || len(values) != len(b.axes) {
		return "", ErrInvalidVariant
	}
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			return "", ErrInvalidVariant
		}
	}
	return b.codeLocked(values), nil
}

// PublishMatrix publishes the current active variants as a new version.
func (b *VariantMatrixBuilder) PublishMatrix() (MatrixVersion, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	codes := b.activeCodesLocked()
	if len(codes) == 0 {
		return MatrixVersion{}, ErrNoVariants
	}
	if len(b.versions) > 0 && sameStringSet(b.versions[len(b.versions)-1].VariantCodes, codes) {
		return MatrixVersion{}, ErrNothingToPublish
	}
	for i := range b.versions {
		b.versions[i].Superseded = true
	}
	version := MatrixVersion{
		Version:      len(b.versions) + 1,
		ProductID:    b.productID,
		VariantCodes: codes,
	}
	b.versions = append(b.versions, version)
	return version, nil
}

// ResolveLegacyVariant resolves one code including retired tombstones.
func (b *VariantMatrixBuilder) ResolveLegacyVariant(code string) (Variant, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	variant, ok := b.variants[code]
	if !ok {
		return Variant{}, ErrVariantNotFound
	}
	return snapshotVariant(variant), nil
}

// ListRetired returns the tombstoned variants sorted by code.
func (b *VariantMatrixBuilder) ListRetired() []Variant {
	b.mu.Lock()
	defer b.mu.Unlock()
	retired := make([]Variant, 0)
	for _, variant := range b.variants {
		if variant.Tombstone {
			retired = append(retired, snapshotVariant(variant))
		}
	}
	sort.Slice(retired, func(i, j int) bool { return retired[i].Code < retired[j].Code })
	return retired
}

// ListVariants returns every variant sorted by code.
func (b *VariantMatrixBuilder) ListVariants() []Variant {
	b.mu.Lock()
	defer b.mu.Unlock()
	all := make([]Variant, 0, len(b.variants))
	for _, variant := range b.variants {
		all = append(all, snapshotVariant(variant))
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Code < all[j].Code })
	return all
}

// SetVariantPrice updates the price of one active variant.
func (b *VariantMatrixBuilder) SetVariantPrice(code string, price int64) error {
	if price < 0 {
		return ErrInvalidVariant
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	variant, ok := b.variants[code]
	if !ok {
		return ErrVariantNotFound
	}
	if variant.Tombstone {
		return ErrVariantRetired
	}
	variant.Price = price
	return nil
}

// SetVariantStock updates the stock of one active variant.
func (b *VariantMatrixBuilder) SetVariantStock(code string, stock int64) error {
	if stock < 0 {
		return ErrInvalidVariant
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	variant, ok := b.variants[code]
	if !ok {
		return ErrVariantNotFound
	}
	if variant.Tombstone {
		return ErrVariantRetired
	}
	variant.Stock = stock
	return nil
}

// RecordSale books sold units on one active variant.
func (b *VariantMatrixBuilder) RecordSale(code string, qty int64) error {
	if qty <= 0 {
		return ErrInvalidVariant
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	variant, ok := b.variants[code]
	if !ok {
		return ErrVariantNotFound
	}
	if variant.Tombstone {
		return ErrVariantRetired
	}
	variant.Sold += qty
	return nil
}

// CurrentVersion returns the latest published version number.
func (b *VariantMatrixBuilder) CurrentVersion() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.versions)
}

// VariantCount returns how many variants exist including tombstones.
func (b *VariantMatrixBuilder) VariantCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.variants)
}

// ListVersions returns the published versions in order.
func (b *VariantMatrixBuilder) ListVersions() []MatrixVersion {
	b.mu.Lock()
	defer b.mu.Unlock()
	versions := make([]MatrixVersion, len(b.versions))
	for i, version := range b.versions {
		versions[i] = MatrixVersion{
			Version:      version.Version,
			ProductID:    version.ProductID,
			VariantCodes: append([]string(nil), version.VariantCodes...),
			Superseded:   version.Superseded,
		}
	}
	return versions
}

func validateAxes(axes []Axis) error {
	if len(axes) == 0 {
		return ErrNoAxes
	}
	names := make(map[string]bool, len(axes))
	for _, axis := range axes {
		if strings.TrimSpace(axis.Name) == "" || len(axis.Values) == 0 {
			return ErrInvalidAxis
		}
		if names[axis.Name] {
			return ErrDuplicateAxis
		}
		names[axis.Name] = true
		seen := make(map[string]bool, len(axis.Values))
		for _, value := range axis.Values {
			if strings.TrimSpace(value) == "" || seen[value] {
				return ErrInvalidAxis
			}
			seen[value] = true
		}
	}
	return nil
}

func cloneAxes(axes []Axis) []Axis {
	cloned := make([]Axis, len(axes))
	for i, axis := range axes {
		cloned[i] = Axis{
			Name:   axis.Name,
			Values: append([]string(nil), axis.Values...),
		}
	}
	return cloned
}

func cartesianProduct(axes []Axis) [][]string {
	combos := [][]string{{}}
	for _, axis := range axes {
		next := make([][]string, 0, len(combos)*len(axis.Values))
		for _, combo := range combos {
			for _, value := range axis.Values {
				extended := make([]string, 0, len(combo)+1)
				extended = append(extended, combo...)
				extended = append(extended, value)
				next = append(next, extended)
			}
		}
		combos = next
	}
	return combos
}

// codeLocked derives a stable code from the product id and the axis-ordered
// values, so the same combination always maps to the same code.
func (b *VariantMatrixBuilder) codeLocked(values []string) string {
	return b.productID + "|" + strings.Join(values, "|")
}

func (b *VariantMatrixBuilder) activeVariantsLocked() []Variant {
	active := make([]Variant, 0, len(b.variants))
	for _, variant := range b.variants {
		if !variant.Tombstone {
			active = append(active, snapshotVariant(variant))
		}
	}
	sort.Slice(active, func(i, j int) bool { return active[i].Code < active[j].Code })
	return active
}

func (b *VariantMatrixBuilder) activeCodesLocked() []string {
	active := b.activeVariantsLocked()
	codes := make([]string, len(active))
	for i, variant := range active {
		codes[i] = variant.Code
	}
	return codes
}

func snapshotVariant(variant *Variant) Variant {
	return Variant{
		Code:      variant.Code,
		ProductID: variant.ProductID,
		Values:    append([]string(nil), variant.Values...),
		Status:    variant.Status,
		Tombstone: variant.Tombstone,
		Price:     variant.Price,
		Stock:     variant.Stock,
		Sold:      variant.Sold,
	}
}

func sameStringSet(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	seen := make(map[string]int, len(left))
	for _, value := range left {
		seen[value]++
	}
	for _, value := range right {
		if seen[value] == 0 {
			return false
		}
		seen[value]--
	}
	return true
}
