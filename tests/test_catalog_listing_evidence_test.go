package task

import (
	"errors"
	"strings"
	"testing"

	impl "gsb/batch56-go-app-catalog-09"
)

func mustRegister(t *testing.T, g *impl.ListingEvidenceGate, kind, evidenceID string, version int, validUntil int64) {
	t.Helper()
	if err := g.RegisterEvidence(kind, evidenceID, version, validUntil); err != nil {
		t.Fatalf("register evidence: %v", err)
	}
}

func mustSubmit(t *testing.T, g *impl.ListingEvidenceGate, listingID, productID string) impl.Listing {
	t.Helper()
	listing, err := g.SubmitListing(listingID, productID)
	if err != nil {
		t.Fatalf("submit listing: %v", err)
	}
	return listing
}

func mustBind(t *testing.T, g *impl.ListingEvidenceGate, listingID, kind, evidenceID string, version int) {
	t.Helper()
	if err := g.BindEvidence(listingID, kind, evidenceID, version); err != nil {
		t.Fatalf("bind evidence: %v", err)
	}
}

func mustBindAllValid(t *testing.T, g *impl.ListingEvidenceGate, listingID string) {
	t.Helper()
	mustRegister(t, g, impl.EvidencePrice, "price-1", 1, 1000)
	mustRegister(t, g, impl.EvidenceCompliance, "comp-1", 1, 1000)
	mustRegister(t, g, impl.EvidenceChannel, "channel-1", 1, 1000)
	mustBind(t, g, listingID, impl.EvidencePrice, "price-1", 1)
	mustBind(t, g, listingID, impl.EvidenceCompliance, "comp-1", 1)
	mustBind(t, g, listingID, impl.EvidenceChannel, "channel-1", 1)
}

func TestRegisterEvidenceRejectsUnknownKind(t *testing.T) {
	g := impl.NewListingEvidenceGate()
	if err := g.RegisterEvidence("certificate", "c-1", 1, 1000); !errors.Is(err, impl.ErrInvalidKind) {
		t.Fatalf("want ErrInvalidKind, got %v", err)
	}
}

func TestRegisterEvidenceRejectsInvalidVersion(t *testing.T) {
	g := impl.NewListingEvidenceGate()
	if err := g.RegisterEvidence(impl.EvidencePrice, "p-1", 0, 1000); !errors.Is(err, impl.ErrInvalidEvidence) {
		t.Fatalf("want ErrInvalidEvidence for version 0, got %v", err)
	}
	if err := g.RegisterEvidence(impl.EvidencePrice, "p-1", 1, 0); !errors.Is(err, impl.ErrInvalidEvidence) {
		t.Fatalf("want ErrInvalidEvidence for zero validity, got %v", err)
	}
}

func TestRegisterEvidenceVersionImmutable(t *testing.T) {
	g := impl.NewListingEvidenceGate()
	mustRegister(t, g, impl.EvidenceCompliance, "c-1", 1, 1000)
	if err := g.RegisterEvidence(impl.EvidenceCompliance, "c-1", 1, 2000); !errors.Is(err, impl.ErrEvidenceImmutable) {
		t.Fatalf("want ErrEvidenceImmutable, got %v", err)
	}
	if err := g.RegisterEvidence(impl.EvidenceCompliance, "c-1", 1, 1000); err != nil {
		t.Fatalf("identical registration must be idempotent: %v", err)
	}
}

func TestSubmitListingRejectsDuplicateAndEmpty(t *testing.T) {
	g := impl.NewListingEvidenceGate()
	if _, err := g.SubmitListing("", "product-1"); !errors.Is(err, impl.ErrInvalidListing) {
		t.Fatalf("want ErrInvalidListing, got %v", err)
	}
	mustSubmit(t, g, "listing-1", "product-1")
	if _, err := g.SubmitListing("listing-1", "product-2"); !errors.Is(err, impl.ErrListingExists) {
		t.Fatalf("want ErrListingExists, got %v", err)
	}
}

func TestBindEvidenceRejectsUnknownEvidence(t *testing.T) {
	g := impl.NewListingEvidenceGate()
	mustSubmit(t, g, "listing-1", "product-1")
	if err := g.BindEvidence("listing-1", impl.EvidencePrice, "missing", 1); !errors.Is(err, impl.ErrEvidenceUnknown) {
		t.Fatalf("want ErrEvidenceUnknown, got %v", err)
	}
}

func TestEvaluateRequiresAllThreeEvidenceKinds(t *testing.T) {
	g := impl.NewListingEvidenceGate()
	mustSubmit(t, g, "listing-1", "product-1")
	mustRegister(t, g, impl.EvidencePrice, "price-1", 1, 1000)
	mustBind(t, g, "listing-1", impl.EvidencePrice, "price-1", 1)
	result, err := g.EvaluateEligibility("listing-1", 100)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if result.Eligible {
		t.Fatalf("listing without compliance and channel evidence must be rejected")
	}
	if len(result.Missing) != 2 {
		t.Fatalf("want 2 missing kinds, got %v", result.Missing)
	}
	explained := strings.Join(g.ExplainBlock("listing-1", 100), " ")
	for _, kind := range []string{impl.EvidenceCompliance, impl.EvidenceChannel} {
		if !strings.Contains(explained, kind) {
			t.Fatalf("block explanation %q missing %s", explained, kind)
		}
	}
}

func TestEvaluateListsWhenAllEvidenceValid(t *testing.T) {
	g := impl.NewListingEvidenceGate()
	mustSubmit(t, g, "listing-1", "product-1")
	mustBindAllValid(t, g, "listing-1")
	result, err := g.EvaluateEligibility("listing-1", 100)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if !result.Eligible || len(result.Missing) != 0 || len(result.Blocked) != 0 {
		t.Fatalf("want eligible listing, got %+v", result)
	}
	state, err := g.ListingState("listing-1")
	if err != nil {
		t.Fatalf("listing state: %v", err)
	}
	if state != impl.ListingListed {
		t.Fatalf("want %s, got %s", impl.ListingListed, state)
	}
}

func TestEvaluateBlocksExpiredCompliance(t *testing.T) {
	g := impl.NewListingEvidenceGate()
	mustSubmit(t, g, "listing-1", "product-1")
	mustRegister(t, g, impl.EvidencePrice, "price-1", 1, 1000)
	mustRegister(t, g, impl.EvidenceCompliance, "comp-1", 1, 50)
	mustRegister(t, g, impl.EvidenceChannel, "channel-1", 1, 1000)
	mustBind(t, g, "listing-1", impl.EvidencePrice, "price-1", 1)
	mustBind(t, g, "listing-1", impl.EvidenceCompliance, "comp-1", 1)
	mustBind(t, g, "listing-1", impl.EvidenceChannel, "channel-1", 1)
	result, err := g.EvaluateEligibility("listing-1", 100)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if result.Eligible {
		t.Fatalf("expired compliance evidence must block listing")
	}
	joined := strings.Join(result.Blocked, " ")
	if !strings.Contains(joined, impl.EvidenceCompliance) {
		t.Fatalf("blocked reasons %q do not mention compliance", joined)
	}
}

func TestEvaluateBlocksRevokedPrice(t *testing.T) {
	g := impl.NewListingEvidenceGate()
	mustSubmit(t, g, "listing-1", "product-1")
	mustRegister(t, g, impl.EvidencePrice, "price-1", 1, 1000)
	mustRegister(t, g, impl.EvidenceCompliance, "comp-1", 1, 1000)
	mustRegister(t, g, impl.EvidenceChannel, "channel-1", 1, 1000)
	if err := g.ExpireEvidence(impl.EvidencePrice, "price-1", 1); err != nil {
		t.Fatalf("expire evidence: %v", err)
	}
	mustBind(t, g, "listing-1", impl.EvidencePrice, "price-1", 1)
	mustBind(t, g, "listing-1", impl.EvidenceCompliance, "comp-1", 1)
	mustBind(t, g, "listing-1", impl.EvidenceChannel, "channel-1", 1)
	result, err := g.EvaluateEligibility("listing-1", 100)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if result.Eligible {
		t.Fatalf("revoked price evidence must block listing")
	}
	if !strings.Contains(strings.Join(result.Blocked, " "), impl.EvidencePrice) {
		t.Fatalf("blocked reasons do not mention price: %v", result.Blocked)
	}
}

func TestExpireEvidenceSuspendsListedListing(t *testing.T) {
	g := impl.NewListingEvidenceGate()
	mustSubmit(t, g, "listing-1", "product-1")
	mustBindAllValid(t, g, "listing-1")
	if _, err := g.EvaluateEligibility("listing-1", 100); err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if err := g.ExpireEvidence(impl.EvidenceCompliance, "comp-1", 1); err != nil {
		t.Fatalf("expire evidence: %v", err)
	}
	state, err := g.ListingState("listing-1")
	if err != nil {
		t.Fatalf("listing state: %v", err)
	}
	if state != impl.ListingSuspended {
		t.Fatalf("want suspended listing, got %q", state)
	}
	blocked := g.ListBlocked()
	if len(blocked) != 1 || blocked[0] != "listing-1" {
		t.Fatalf("want listing-1 blocked, got %v", blocked)
	}
}

func TestSuspendedListingDoesNotAutoRecover(t *testing.T) {
	g := impl.NewListingEvidenceGate()
	mustSubmit(t, g, "listing-1", "product-1")
	mustBindAllValid(t, g, "listing-1")
	if _, err := g.EvaluateEligibility("listing-1", 100); err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if err := g.ExpireEvidence(impl.EvidenceCompliance, "comp-1", 1); err != nil {
		t.Fatalf("expire evidence: %v", err)
	}
	mustRegister(t, g, impl.EvidenceCompliance, "comp-1", 2, 2000)
	result, err := g.EvaluateEligibility("listing-1", 300)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if result.Eligible {
		t.Fatalf("suspended listing must not recover without a new application")
	}
	state, err := g.ListingState("listing-1")
	if err != nil {
		t.Fatalf("listing state: %v", err)
	}
	if state != impl.ListingSuspended {
		t.Fatalf("want suspended listing, got %q", state)
	}
}

func TestRelistRequiresNewListing(t *testing.T) {
	g := impl.NewListingEvidenceGate()
	mustSubmit(t, g, "listing-1", "product-1")
	mustBindAllValid(t, g, "listing-1")
	if _, err := g.EvaluateEligibility("listing-1", 100); err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if err := g.ExpireEvidence(impl.EvidenceCompliance, "comp-1", 1); err != nil {
		t.Fatalf("expire evidence: %v", err)
	}
	if _, err := g.Relist("listing-1"); !errors.Is(err, impl.ErrNewListingRequired) {
		t.Fatalf("want ErrNewListingRequired, got %v", err)
	}
}

func TestNewListingBindsCurrentEvidence(t *testing.T) {
	g := impl.NewListingEvidenceGate()
	mustSubmit(t, g, "listing-1", "product-1")
	mustBindAllValid(t, g, "listing-1")
	if _, err := g.EvaluateEligibility("listing-1", 100); err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if err := g.ExpireEvidence(impl.EvidenceCompliance, "comp-1", 1); err != nil {
		t.Fatalf("expire evidence: %v", err)
	}
	mustRegister(t, g, impl.EvidenceCompliance, "comp-1", 2, 2000)
	mustSubmit(t, g, "listing-2", "product-1")
	mustBind(t, g, "listing-2", impl.EvidencePrice, "price-1", 1)
	mustBind(t, g, "listing-2", impl.EvidenceCompliance, "comp-1", 2)
	mustBind(t, g, "listing-2", impl.EvidenceChannel, "channel-1", 1)
	result, err := g.EvaluateEligibility("listing-2", 300)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if !result.Eligible {
		t.Fatalf("new listing with current evidence must be eligible: %+v", result)
	}
	old, err := g.ListingState("listing-1")
	if err != nil {
		t.Fatalf("old listing state: %v", err)
	}
	if old != impl.ListingSuspended {
		t.Fatalf("old listing must stay suspended, got %q", old)
	}
}

func TestEvidenceSnapshotKeepsBoundVersion(t *testing.T) {
	g := impl.NewListingEvidenceGate()
	mustSubmit(t, g, "listing-1", "product-1")
	mustBindAllValid(t, g, "listing-1")
	mustRegister(t, g, impl.EvidenceCompliance, "comp-1", 2, 2000)
	snapshot, err := g.EvidenceSnapshot("listing-1")
	if err != nil {
		t.Fatalf("evidence snapshot: %v", err)
	}
	binding, ok := snapshot[impl.EvidenceCompliance]
	if !ok || binding.Version != 1 || binding.EvidenceID != "comp-1" {
		t.Fatalf("snapshot must keep bound version 1, got %+v", binding)
	}
}

func TestBindEvidenceLockedAfterListing(t *testing.T) {
	g := impl.NewListingEvidenceGate()
	mustSubmit(t, g, "listing-1", "product-1")
	mustBindAllValid(t, g, "listing-1")
	if _, err := g.EvaluateEligibility("listing-1", 100); err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	mustRegister(t, g, impl.EvidencePrice, "price-1", 2, 2000)
	if err := g.BindEvidence("listing-1", impl.EvidencePrice, "price-1", 2); !errors.Is(err, impl.ErrListingLocked) {
		t.Fatalf("want ErrListingLocked, got %v", err)
	}
}
