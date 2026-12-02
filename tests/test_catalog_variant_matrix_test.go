package task

import (
	"errors"
	"sort"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-catalog-07"
)

func newBuilder(t *testing.T) *impl.VariantMatrixBuilder {
	t.Helper()
	builder, err := impl.NewVariantMatrixBuilder("shoe-1")
	if err != nil {
		t.Fatalf("NewVariantMatrixBuilder failed: %v", err)
	}
	return builder
}

func colorSizeAxes() []impl.Axis {
	return []impl.Axis{
		{Name: "color", Values: []string{"red", "blue"}},
		{Name: "size", Values: []string{"S", "M"}},
	}
}

func colorSizeGreenAxes() []impl.Axis {
	return []impl.Axis{
		{Name: "color", Values: []string{"red", "blue", "green"}},
		{Name: "size", Values: []string{"S", "M"}},
	}
}

func mustAxes(t *testing.T, builder *impl.VariantMatrixBuilder, axes []impl.Axis) {
	t.Helper()
	if err := builder.DeclareAxes(axes); err != nil {
		t.Fatalf("DeclareAxes(%+v) failed: %v", axes, err)
	}
}

func mustGenerate(t *testing.T, builder *impl.VariantMatrixBuilder) []impl.Variant {
	t.Helper()
	variants, err := builder.GenerateMatrix()
	if err != nil {
		t.Fatalf("GenerateMatrix failed: %v", err)
	}
	return variants
}

func mustCode(t *testing.T, builder *impl.VariantMatrixBuilder, values []string) string {
	t.Helper()
	code, err := builder.StabilizeCode(values)
	if err != nil {
		t.Fatalf("StabilizeCode(%v) failed: %v", values, err)
	}
	return code
}

func variantByCode(t *testing.T, variants []impl.Variant, code string) impl.Variant {
	t.Helper()
	for _, variant := range variants {
		if variant.Code == code {
			return variant
		}
	}
	t.Fatalf("variant %q missing from %+v", code, variants)
	return impl.Variant{}
}

func sameCodes(got []string, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	left := append([]string(nil), got...)
	right := append([]string(nil), want...)
	sort.Strings(left)
	sort.Strings(right)
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func TestNewBuilderRejectsEmptyProduct(t *testing.T) {
	if _, err := impl.NewVariantMatrixBuilder(""); !errors.Is(err, impl.ErrInvalidProduct) {
		t.Fatalf("empty product error = %v, want ErrInvalidProduct", err)
	}
}

func TestDeclareAxesRejectsDuplicateAxisName(t *testing.T) {
	builder := newBuilder(t)
	axes := []impl.Axis{
		{Name: "color", Values: []string{"red"}},
		{Name: "color", Values: []string{"blue"}},
	}
	if err := builder.DeclareAxes(axes); !errors.Is(err, impl.ErrDuplicateAxis) {
		t.Fatalf("duplicate axis error = %v, want ErrDuplicateAxis", err)
	}
}

func TestDeclareAxesRejectsEmptyValues(t *testing.T) {
	builder := newBuilder(t)
	if err := builder.DeclareAxes([]impl.Axis{{Name: "color"}}); !errors.Is(err, impl.ErrInvalidAxis) {
		t.Fatalf("empty value list error = %v, want ErrInvalidAxis", err)
	}
	if err := builder.DeclareAxes([]impl.Axis{{Name: "color", Values: []string{"red", "red"}}}); !errors.Is(err, impl.ErrInvalidAxis) {
		t.Fatalf("duplicate value error = %v, want ErrInvalidAxis", err)
	}
}

func TestGenerateMatrixBuildsCartesianProduct(t *testing.T) {
	builder := newBuilder(t)
	mustAxes(t, builder, colorSizeAxes())
	variants := mustGenerate(t, builder)
	if len(variants) != 4 {
		t.Fatalf("variants = %+v, want the four color-size combinations", variants)
	}
	want := [][]string{{"red", "S"}, {"red", "M"}, {"blue", "S"}, {"blue", "M"}}
	for _, values := range want {
		code := mustCode(t, builder, values)
		variant := variantByCode(t, variants, code)
		if len(variant.Values) != 2 || variant.Values[0] != values[0] || variant.Values[1] != values[1] {
			t.Fatalf("variant %q values = %v, want %v", variant.Code, variant.Values, values)
		}
		if variant.Status != impl.VariantActive {
			t.Fatalf("variant %q status = %q, want %q", variant.Code, variant.Status, impl.VariantActive)
		}
	}
	if got := builder.VariantCount(); got != 4 {
		t.Fatalf("VariantCount = %d, want 4", got)
	}
}

func TestGenerateMatrixRequiresAxes(t *testing.T) {
	builder := newBuilder(t)
	if _, err := builder.GenerateMatrix(); !errors.Is(err, impl.ErrNoAxes) {
		t.Fatalf("generate without axes error = %v, want ErrNoAxes", err)
	}
}

func TestGenerateMatrixIsStableAcrossRepeats(t *testing.T) {
	builder := newBuilder(t)
	mustAxes(t, builder, colorSizeAxes())
	first := mustGenerate(t, builder)
	second := mustGenerate(t, builder)
	if len(first) != len(second) {
		t.Fatalf("repeat variants = %d, want %d", len(second), len(first))
	}
	firstCodes := make([]string, 0, len(first))
	secondCodes := make([]string, 0, len(second))
	for i := range first {
		firstCodes = append(firstCodes, first[i].Code)
		secondCodes = append(secondCodes, second[i].Code)
	}
	if !sameCodes(secondCodes, firstCodes) {
		t.Fatalf("repeat codes = %v, want %v", secondCodes, firstCodes)
	}
	if got := builder.VariantCount(); got != 4 {
		t.Fatalf("VariantCount after repeat = %d, want 4", got)
	}
}

func TestGenerateMatrixPreservesPriceAndStock(t *testing.T) {
	builder := newBuilder(t)
	mustAxes(t, builder, colorSizeAxes())
	mustGenerate(t, builder)
	target := mustCode(t, builder, []string{"red", "S"})
	if err := builder.SetVariantPrice(target, 199); err != nil {
		t.Fatalf("SetVariantPrice failed: %v", err)
	}
	if err := builder.SetVariantStock(target, 7); err != nil {
		t.Fatalf("SetVariantStock failed: %v", err)
	}
	mustAxes(t, builder, colorSizeGreenAxes())
	regenerated := mustGenerate(t, builder)
	kept := variantByCode(t, regenerated, target)
	if kept.Price != 199 || kept.Stock != 7 {
		t.Fatalf("kept variant = %+v, want price 199 and stock 7 preserved", kept)
	}
	green := variantByCode(t, regenerated, mustCode(t, builder, []string{"green", "M"}))
	if green.Price != 0 || green.Stock != 0 {
		t.Fatalf("new variant = %+v, want zero price and stock", green)
	}
}

func TestNewAxisValueAddsOnlyNewVariants(t *testing.T) {
	builder := newBuilder(t)
	mustAxes(t, builder, colorSizeAxes())
	before := mustGenerate(t, builder)
	beforeCodes := make([]string, 0, len(before))
	for _, variant := range before {
		beforeCodes = append(beforeCodes, variant.Code)
	}
	mustAxes(t, builder, colorSizeGreenAxes())
	after := mustGenerate(t, builder)
	if len(after) != 6 {
		t.Fatalf("variants after new value = %d, want 6", len(after))
	}
	for _, code := range beforeCodes {
		variantByCode(t, after, code)
	}
	greenS := mustCode(t, builder, []string{"green", "S"})
	greenM := mustCode(t, builder, []string{"green", "M"})
	variantByCode(t, after, greenS)
	variantByCode(t, after, greenM)
	if got := builder.VariantCount(); got != 6 {
		t.Fatalf("VariantCount = %d, want 6", got)
	}
}

func TestDiffMatrixReportsAddedAndRetired(t *testing.T) {
	builder := newBuilder(t)
	mustAxes(t, builder, colorSizeAxes())
	mustGenerate(t, builder)
	proposal := []impl.Axis{
		{Name: "color", Values: []string{"red", "green"}},
		{Name: "size", Values: []string{"S", "M"}},
	}
	diff, err := builder.DiffMatrix(proposal)
	if err != nil {
		t.Fatalf("DiffMatrix failed: %v", err)
	}
	wantAdded := []string{
		mustCode(t, builder, []string{"green", "S"}),
		mustCode(t, builder, []string{"green", "M"}),
	}
	wantRetired := []string{
		mustCode(t, builder, []string{"blue", "S"}),
		mustCode(t, builder, []string{"blue", "M"}),
	}
	wantUnchanged := []string{
		mustCode(t, builder, []string{"red", "S"}),
		mustCode(t, builder, []string{"red", "M"}),
	}
	if !sameCodes(diff.Added, wantAdded) {
		t.Fatalf("added = %v, want %v", diff.Added, wantAdded)
	}
	if !sameCodes(diff.Retired, wantRetired) {
		t.Fatalf("retired = %v, want %v", diff.Retired, wantRetired)
	}
	if !sameCodes(diff.Unchanged, wantUnchanged) {
		t.Fatalf("unchanged = %v, want %v", diff.Unchanged, wantUnchanged)
	}
	if got := builder.VariantCount(); got != 4 {
		t.Fatalf("VariantCount after diff = %d, want the matrix untouched at 4", got)
	}
}

func TestRetireVariantKeepsTombstoneAndData(t *testing.T) {
	builder := newBuilder(t)
	mustAxes(t, builder, colorSizeAxes())
	mustGenerate(t, builder)
	code := mustCode(t, builder, []string{"blue", "S"})
	if err := builder.SetVariantPrice(code, 88); err != nil {
		t.Fatalf("SetVariantPrice failed: %v", err)
	}
	retired, err := builder.RetireVariant(code)
	if err != nil {
		t.Fatalf("RetireVariant failed: %v", err)
	}
	if retired.Code != code || retired.Status != impl.VariantRetired || !retired.Tombstone {
		t.Fatalf("retired variant = %+v, want code %q in tombstone state", retired, code)
	}
	if retired.Price != 88 {
		t.Fatalf("retired price = %d, want 88 preserved", retired.Price)
	}
	retiredList := builder.ListRetired()
	if len(retiredList) != 1 || retiredList[0].Code != code {
		t.Fatalf("retired list = %+v, want only %q", retiredList, code)
	}
	if got := builder.VariantCount(); got != 4 {
		t.Fatalf("VariantCount after retire = %d, want 4 without physical deletion", got)
	}
}

func TestRetireVariantRejectsSecondRetire(t *testing.T) {
	builder := newBuilder(t)
	mustAxes(t, builder, colorSizeAxes())
	mustGenerate(t, builder)
	code := mustCode(t, builder, []string{"red", "M"})
	if _, err := builder.RetireVariant(code); err != nil {
		t.Fatalf("first retire failed: %v", err)
	}
	if _, err := builder.RetireVariant(code); !errors.Is(err, impl.ErrVariantRetired) {
		t.Fatalf("second retire error = %v, want ErrVariantRetired", err)
	}
	if _, err := builder.RetireVariant("variant-missing"); !errors.Is(err, impl.ErrVariantNotFound) {
		t.Fatalf("unknown variant error = %v, want ErrVariantNotFound", err)
	}
}

func TestResolveLegacyVariantFindsRetired(t *testing.T) {
	builder := newBuilder(t)
	mustAxes(t, builder, colorSizeAxes())
	mustGenerate(t, builder)
	code := mustCode(t, builder, []string{"red", "S"})
	if err := builder.RecordSale(code, 3); err != nil {
		t.Fatalf("RecordSale failed: %v", err)
	}
	if _, err := builder.RetireVariant(code); err != nil {
		t.Fatalf("RetireVariant failed: %v", err)
	}
	legacy, err := builder.ResolveLegacyVariant(code)
	if err != nil {
		t.Fatalf("ResolveLegacyVariant failed: %v", err)
	}
	if !legacy.Tombstone || legacy.Sold != 3 || legacy.Status != impl.VariantRetired {
		t.Fatalf("legacy variant = %+v, want tombstone with 3 sold units", legacy)
	}
	if _, err := builder.ResolveLegacyVariant("variant-missing"); !errors.Is(err, impl.ErrVariantNotFound) {
		t.Fatalf("unknown legacy variant error = %v, want ErrVariantNotFound", err)
	}
}

func TestPublishMatrixVersionAndSupersede(t *testing.T) {
	builder := newBuilder(t)
	mustAxes(t, builder, colorSizeAxes())
	mustGenerate(t, builder)
	first, err := builder.PublishMatrix()
	if err != nil {
		t.Fatalf("first PublishMatrix failed: %v", err)
	}
	if first.Version != 1 || len(first.VariantCodes) != 4 || first.Superseded {
		t.Fatalf("first version = %+v, want version 1 with four active codes", first)
	}
	oldCode := mustCode(t, builder, []string{"red", "S"})
	mustAxes(t, builder, colorSizeGreenAxes())
	mustGenerate(t, builder)
	second, err := builder.PublishMatrix()
	if err != nil {
		t.Fatalf("second PublishMatrix failed: %v", err)
	}
	if second.Version != 2 || len(second.VariantCodes) != 6 {
		t.Fatalf("second version = %+v, want version 2 with six codes", second)
	}
	if got := builder.CurrentVersion(); got != 2 {
		t.Fatalf("CurrentVersion = %d, want 2", got)
	}
	versions := builder.ListVersions()
	if len(versions) != 2 || !versions[0].Superseded || versions[1].Superseded {
		t.Fatalf("versions = %+v, want the first superseded and the second current", versions)
	}
	if _, err := builder.ResolveLegacyVariant(oldCode); err != nil {
		t.Fatalf("old version variant no longer resolvable: %v", err)
	}
}

func TestPublishSameMatrixTwiceRejected(t *testing.T) {
	builder := newBuilder(t)
	mustAxes(t, builder, colorSizeAxes())
	mustGenerate(t, builder)
	if _, err := builder.PublishMatrix(); err != nil {
		t.Fatalf("first publish failed: %v", err)
	}
	if _, err := builder.PublishMatrix(); !errors.Is(err, impl.ErrNothingToPublish) {
		t.Fatalf("second publish error = %v, want ErrNothingToPublish", err)
	}
	if got := builder.CurrentVersion(); got != 1 {
		t.Fatalf("CurrentVersion = %d, want 1", got)
	}
	if got := builder.VariantCount(); got != 4 {
		t.Fatalf("VariantCount = %d, want 4 unchanged", got)
	}
}

func TestConcurrentGenerateKeepsUniqueCodes(t *testing.T) {
	builder := newBuilder(t)
	mustAxes(t, builder, colorSizeAxes())
	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	results := make(chan []impl.Variant, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			variants, err := builder.GenerateMatrix()
			if err != nil {
				errs <- err
				return
			}
			results <- variants
		}()
	}
	wg.Wait()
	close(errs)
	close(results)
	for err := range errs {
		t.Fatalf("concurrent GenerateMatrix failed: %v", err)
	}
	for variants := range results {
		if len(variants) != 4 {
			t.Fatalf("concurrent result = %+v, want four variants", variants)
		}
		seen := map[string]bool{}
		for _, variant := range variants {
			if seen[variant.Code] {
				t.Fatalf("duplicate code %q in concurrent result", variant.Code)
			}
			seen[variant.Code] = true
		}
	}
	if got := builder.VariantCount(); got != 4 {
		t.Fatalf("VariantCount = %d, want 4", got)
	}
}
