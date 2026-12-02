package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-onboarding-01"
)

func mustOpenDossier(t *testing.T, a *impl.OnboardingIntakeAssembler, key string, required []string) impl.Dossier {
	t.Helper()
	dossier, err := a.OpenDossier(key, required)
	if err != nil {
		t.Fatalf("OpenDossier(%q, %v) failed: %v", key, required, err)
	}
	return dossier
}

func mustSubmitMaterial(t *testing.T, a *impl.OnboardingIntakeAssembler, dossierID, materialType, digest, source string) impl.Material {
	t.Helper()
	material, err := a.SubmitMaterial(dossierID, materialType, digest, source)
	if err != nil {
		t.Fatalf("SubmitMaterial(%q, %q, %q, %q) failed: %v", dossierID, materialType, digest, source, err)
	}
	return material
}

func reviewReadyDossier(t *testing.T, a *impl.OnboardingIntakeAssembler) impl.Dossier {
	t.Helper()
	dossier := mustOpenDossier(t, a, "merchant-1", []string{"license"})
	mustSubmitMaterial(t, a, dossier.DossierID, "license", "sha-license-1", "web")
	if _, err := a.SealDossier(dossier.DossierID); err != nil {
		t.Fatalf("SealDossier failed: %v", err)
	}
	reviewed, err := a.SubmitForReview(dossier.DossierID)
	if err != nil {
		t.Fatalf("SubmitForReview failed: %v", err)
	}
	return reviewed
}

func TestOpenDossierRejectsEmptyNaturalKey(t *testing.T) {
	a := impl.NewOnboardingIntakeAssembler()
	if _, err := a.OpenDossier("", []string{"license"}); !errors.Is(err, impl.ErrInvalidNaturalKey) {
		t.Fatalf("empty natural key error = %v, want ErrInvalidNaturalKey", err)
	}
}

func TestOpenSameNaturalKeyReturnsSameDossier(t *testing.T) {
	a := impl.NewOnboardingIntakeAssembler()
	first := mustOpenDossier(t, a, "merchant-1", []string{"license"})
	second := mustOpenDossier(t, a, "merchant-1", []string{"license"})
	if second.DossierID != first.DossierID {
		t.Fatalf("second dossier id = %q, want %q", second.DossierID, first.DossierID)
	}
	if second.State != impl.DossierCollecting || second.Version != 0 {
		t.Fatalf("second dossier = %+v, want collecting at version 0", second)
	}
}

func TestOpenDossierRejectsEmptyRequiredSet(t *testing.T) {
	a := impl.NewOnboardingIntakeAssembler()
	if _, err := a.OpenDossier("merchant-1", nil); !errors.Is(err, impl.ErrInvalidRequired) {
		t.Fatalf("empty required set error = %v, want ErrInvalidRequired", err)
	}
}

func TestSubmitMaterialDeduplicatesDigestAndSource(t *testing.T) {
	a := impl.NewOnboardingIntakeAssembler()
	dossier := mustOpenDossier(t, a, "merchant-1", []string{"license"})
	first := mustSubmitMaterial(t, a, dossier.DossierID, "license", "sha-license-1", "web")
	mustSubmitMaterial(t, a, dossier.DossierID, "license", "sha-license-1", "web")
	second := mustSubmitMaterial(t, a, dossier.DossierID, "license", "sha-license-1", "store")
	if second.MaterialID != first.MaterialID {
		t.Fatalf("replayed material id = %q, want %q", second.MaterialID, first.MaterialID)
	}
	materials := a.Materials(dossier.DossierID)
	if len(materials) != 1 {
		t.Fatalf("material count = %d, want 1", len(materials))
	}
	if len(materials[0].Sources) != 2 {
		t.Fatalf("sources = %v, want web and store", materials[0].Sources)
	}
}

func TestSubmitMaterialOpensConflictForDifferentDigest(t *testing.T) {
	a := impl.NewOnboardingIntakeAssembler()
	dossier := mustOpenDossier(t, a, "merchant-1", []string{"license"})
	mustSubmitMaterial(t, a, dossier.DossierID, "license", "sha-license-1", "web")
	mustSubmitMaterial(t, a, dossier.DossierID, "license", "sha-license-2", "store")
	if got := len(a.Materials(dossier.DossierID)); got != 2 {
		t.Fatalf("material count = %d, want 2", got)
	}
	conflicts := a.Conflicts(dossier.DossierID)
	if len(conflicts) != 1 || conflicts[0].State != impl.ConflictPending {
		t.Fatalf("conflicts = %+v, want one pending conflict", conflicts)
	}
	state, err := a.DossierState(dossier.DossierID)
	if err != nil {
		t.Fatalf("DossierState failed: %v", err)
	}
	if state.ConflictCount != 1 {
		t.Fatalf("conflict count = %d, want 1", state.ConflictCount)
	}
}

func TestSealDossierRequiresAllRequiredTypes(t *testing.T) {
	a := impl.NewOnboardingIntakeAssembler()
	dossier := mustOpenDossier(t, a, "merchant-1", []string{"license", "permit"})
	mustSubmitMaterial(t, a, dossier.DossierID, "license", "sha-license-1", "web")
	if _, err := a.SealDossier(dossier.DossierID); !errors.Is(err, impl.ErrDossierNotReady) {
		t.Fatalf("incomplete seal error = %v, want ErrDossierNotReady", err)
	}
}

func TestSealDossierMarksReady(t *testing.T) {
	a := impl.NewOnboardingIntakeAssembler()
	dossier := mustOpenDossier(t, a, "merchant-1", []string{"license"})
	mustSubmitMaterial(t, a, dossier.DossierID, "license", "sha-license-1", "web")
	sealed, err := a.SealDossier(dossier.DossierID)
	if err != nil {
		t.Fatalf("SealDossier failed: %v", err)
	}
	if sealed.State != impl.DossierReady {
		t.Fatalf("sealed dossier = %+v, want ready", sealed)
	}
}

func TestSubmitForReviewRequiresReadyDossier(t *testing.T) {
	a := impl.NewOnboardingIntakeAssembler()
	dossier := mustOpenDossier(t, a, "merchant-1", []string{"license"})
	mustSubmitMaterial(t, a, dossier.DossierID, "license", "sha-license-1", "web")
	if _, err := a.SubmitForReview(dossier.DossierID); !errors.Is(err, impl.ErrDossierNotReady) {
		t.Fatalf("review before seal error = %v, want ErrDossierNotReady", err)
	}
}

func TestUnresolvedConflictBlocksReview(t *testing.T) {
	a := impl.NewOnboardingIntakeAssembler()
	dossier := mustOpenDossier(t, a, "merchant-1", []string{"license"})
	mustSubmitMaterial(t, a, dossier.DossierID, "license", "sha-license-1", "web")
	mustSubmitMaterial(t, a, dossier.DossierID, "license", "sha-license-2", "store")
	if _, err := a.SubmitForReview(dossier.DossierID); !errors.Is(err, impl.ErrConflictUnresolved) {
		t.Fatalf("review with pending conflict error = %v, want ErrConflictUnresolved", err)
	}
}

func TestResolveConflictThenReview(t *testing.T) {
	a := impl.NewOnboardingIntakeAssembler()
	dossier := mustOpenDossier(t, a, "merchant-1", []string{"license"})
	mustSubmitMaterial(t, a, dossier.DossierID, "license", "sha-license-1", "web")
	mustSubmitMaterial(t, a, dossier.DossierID, "license", "sha-license-2", "store")
	conflict, err := a.ResolveConflict(dossier.DossierID, "license", "sha-license-2")
	if err != nil {
		t.Fatalf("ResolveConflict failed: %v", err)
	}
	if conflict.State != impl.ConflictResolved || conflict.SelectedDigest != "sha-license-2" {
		t.Fatalf("resolved conflict = %+v, want sha-license-2 selected", conflict)
	}
	if _, err := a.SealDossier(dossier.DossierID); err != nil {
		t.Fatalf("SealDossier after resolve failed: %v", err)
	}
	reviewed, err := a.SubmitForReview(dossier.DossierID)
	if err != nil {
		t.Fatalf("SubmitForReview after resolve failed: %v", err)
	}
	if reviewed.State != impl.DossierInReview || reviewed.Version != 1 {
		t.Fatalf("reviewed dossier = %+v, want in_review at version 1", reviewed)
	}
}

func TestResolveConflictRejectsUnknownDigestAndDoubleResolve(t *testing.T) {
	a := impl.NewOnboardingIntakeAssembler()
	dossier := mustOpenDossier(t, a, "merchant-1", []string{"license"})
	mustSubmitMaterial(t, a, dossier.DossierID, "license", "sha-license-1", "web")
	mustSubmitMaterial(t, a, dossier.DossierID, "license", "sha-license-2", "store")
	if _, err := a.ResolveConflict(dossier.DossierID, "license", "sha-license-9"); !errors.Is(err, impl.ErrConflictNotFound) {
		t.Fatalf("unknown digest error = %v, want ErrConflictNotFound", err)
	}
	if _, err := a.ResolveConflict(dossier.DossierID, "license", "sha-license-1"); err != nil {
		t.Fatalf("first resolve failed: %v", err)
	}
	if _, err := a.ResolveConflict(dossier.DossierID, "license", "sha-license-2"); !errors.Is(err, impl.ErrConflictResolved) {
		t.Fatalf("second resolve error = %v, want ErrConflictResolved", err)
	}
}

func TestAddSupplementKeepsReviewVersion(t *testing.T) {
	a := impl.NewOnboardingIntakeAssembler()
	reviewed := reviewReadyDossier(t, a)
	before := len(a.Materials(reviewed.DossierID))
	if _, err := a.AddSupplement(reviewed.DossierID, "license", "sha-license-supplement", "callcenter"); err != nil {
		t.Fatalf("AddSupplement failed: %v", err)
	}
	state, err := a.DossierState(reviewed.DossierID)
	if err != nil {
		t.Fatalf("DossierState failed: %v", err)
	}
	if state.State != impl.DossierInReview || state.Version != reviewed.Version {
		t.Fatalf("dossier after supplement = %+v, want in_review at version %d", state, reviewed.Version)
	}
	if got := len(a.Materials(reviewed.DossierID)); got != before {
		t.Fatalf("review material count = %d, want unchanged %d", got, before)
	}
}

func TestAddSupplementRequiresReviewState(t *testing.T) {
	a := impl.NewOnboardingIntakeAssembler()
	dossier := mustOpenDossier(t, a, "merchant-1", []string{"license"})
	if _, err := a.AddSupplement(dossier.DossierID, "license", "sha-license-1", "web"); !errors.Is(err, impl.ErrDossierState) {
		t.Fatalf("supplement in collecting error = %v, want ErrDossierState", err)
	}
}

func TestSnapshotRestoreKeepsConflicts(t *testing.T) {
	a := impl.NewOnboardingIntakeAssembler()
	dossier := mustOpenDossier(t, a, "merchant-1", []string{"license"})
	mustSubmitMaterial(t, a, dossier.DossierID, "license", "sha-license-1", "web")
	mustSubmitMaterial(t, a, dossier.DossierID, "license", "sha-license-2", "store")
	snapshot, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if _, err := a.ResolveConflict(dossier.DossierID, "license", "sha-license-1"); err != nil {
		t.Fatalf("ResolveConflict failed: %v", err)
	}
	if err := a.Restore(snapshot); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	conflicts := a.Conflicts(dossier.DossierID)
	if len(conflicts) != 1 || conflicts[0].State != impl.ConflictPending || conflicts[0].SelectedDigest != "" {
		t.Fatalf("restored conflicts = %+v, want one pending conflict without selection", conflicts)
	}
	state, err := a.DossierState(dossier.DossierID)
	if err != nil {
		t.Fatalf("DossierState after restore failed: %v", err)
	}
	if state.State != impl.DossierCollecting || state.ConflictCount != 1 {
		t.Fatalf("restored dossier = %+v, want collecting with one conflict", state)
	}
	if got := len(a.Materials(dossier.DossierID)); got != 2 {
		t.Fatalf("restored material count = %d, want 2", got)
	}
}

func TestConcurrentSubmitSameDigestRegistersOnce(t *testing.T) {
	a := impl.NewOnboardingIntakeAssembler()
	dossier := mustOpenDossier(t, a, "merchant-1", []string{"license"})
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			source := "channel-" + string(rune('a'+i))
			if _, err := a.SubmitMaterial(dossier.DossierID, "license", "sha-license-1", source); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent SubmitMaterial failed: %v", err)
	}
	materials := a.Materials(dossier.DossierID)
	if len(materials) != 1 {
		t.Fatalf("material count = %d, want 1", len(materials))
	}
	if len(materials[0].Sources) != 8 {
		t.Fatalf("source count = %d, want 8", len(materials[0].Sources))
	}
}
