package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-onboarding-06"
)

func newOnboardingArbiter(t *testing.T, caseID string, version int, identity, risk bool) *impl.OnboardingDecisionArbiter {
	t.Helper()
	a := impl.NewOnboardingDecisionArbiter()
	if err := a.OpenCase(caseID, version, identity, risk); err != nil {
		t.Fatalf("OpenCase(%s): %v", caseID, err)
	}
	return a
}

func submitOnboarding(t *testing.T, a *impl.OnboardingDecisionArbiter, caseID, entry, outcome string, version int) impl.Decision {
	t.Helper()
	d, err := a.SubmitDecision(caseID, entry, outcome, version)
	if err != nil {
		t.Fatalf("SubmitDecision(%s/%s/%s): %v", caseID, entry, outcome, err)
	}
	return d
}

func TestOpenCaseRejectsDuplicate(t *testing.T) {
	a := impl.NewOnboardingDecisionArbiter()
	if err := a.OpenCase("case-1", 1, true, false); err != nil {
		t.Fatalf("OpenCase(first): %v", err)
	}
	if err := a.OpenCase("case-1", 2, true, false); !errors.Is(err, impl.ErrCaseExists) {
		t.Fatalf("want ErrCaseExists, got %v", err)
	}
}

func TestOpenCaseRejectsZeroVersion(t *testing.T) {
	a := impl.NewOnboardingDecisionArbiter()
	if err := a.OpenCase("case-1", 0, true, true); !errors.Is(err, impl.ErrInvalidCase) {
		t.Fatalf("want ErrInvalidCase, got %v", err)
	}
}

func TestPrecheckInitialRequiresIdentity(t *testing.T) {
	a := newOnboardingArbiter(t, "case-1", 1, false, true)
	ok, err := a.Precheck("case-1", impl.EntryInitial)
	if err != nil {
		t.Fatalf("Precheck(initial): %v", err)
	}
	if ok {
		t.Fatalf("initial precheck passed without identity verification")
	}
	b := newOnboardingArbiter(t, "case-2", 1, true, false)
	ok, err = b.Precheck("case-2", impl.EntryInitial)
	if err != nil {
		t.Fatalf("Precheck(initial) verified case: %v", err)
	}
	if !ok {
		t.Fatalf("initial precheck failed for a verified case")
	}
}

func TestPrecheckReviewRequiresInitialDecision(t *testing.T) {
	a := newOnboardingArbiter(t, "case-1", 1, true, false)
	ok, err := a.Precheck("case-1", impl.EntryReview)
	if err != nil {
		t.Fatalf("Precheck(review): %v", err)
	}
	if ok {
		t.Fatalf("review precheck passed before any initial decision")
	}
	submitOnboarding(t, a, "case-1", impl.EntryInitial, impl.OutcomeApprove, 1)
	ok, err = a.Precheck("case-1", impl.EntryReview)
	if err != nil {
		t.Fatalf("Precheck(review) after initial: %v", err)
	}
	if !ok {
		t.Fatalf("review precheck failed after an initial decision")
	}
}

func TestPrecheckUnknownEntryReturnsError(t *testing.T) {
	a := newOnboardingArbiter(t, "case-1", 1, true, true)
	if _, err := a.Precheck("case-1", "appeal"); !errors.Is(err, impl.ErrUnknownEntry) {
		t.Fatalf("want ErrUnknownEntry, got %v", err)
	}
}

func TestSubmitDecisionBecomesEffectiveWhenPrecheckMet(t *testing.T) {
	a := newOnboardingArbiter(t, "case-1", 1, true, false)
	d := submitOnboarding(t, a, "case-1", impl.EntryInitial, impl.OutcomeApprove, 1)
	if d.State != impl.DecisionEffective {
		t.Fatalf("state = %q, want %q", d.State, impl.DecisionEffective)
	}
	current, ok := a.EffectiveDecision("case-1")
	if !ok {
		t.Fatalf("EffectiveDecision(case-1) not found")
	}
	if current.ID != d.ID {
		t.Fatalf("effective decision = %s, want %s", current.ID, d.ID)
	}
}

func TestSubmitWithUnmetPrecheckGoesPending(t *testing.T) {
	a := newOnboardingArbiter(t, "case-1", 1, false, false)
	d := submitOnboarding(t, a, "case-1", impl.EntryInitial, impl.OutcomeApprove, 1)
	if d.State != impl.DecisionPending {
		t.Fatalf("state = %q, want %q", d.State, impl.DecisionPending)
	}
	if _, ok := a.EffectiveDecision("case-1"); ok {
		t.Fatalf("pending decision must not become effective")
	}
}

func TestSubmitRejectsStaleVersion(t *testing.T) {
	a := newOnboardingArbiter(t, "case-1", 2, true, false)
	if _, err := a.SubmitDecision("case-1", impl.EntryInitial, impl.OutcomeApprove, 1); !errors.Is(err, impl.ErrVersionConflict) {
		t.Fatalf("want ErrVersionConflict, got %v", err)
	}
}

func TestSecondSameOutcomeDoesNotReplaceEffective(t *testing.T) {
	a := newOnboardingArbiter(t, "case-1", 1, true, false)
	first := submitOnboarding(t, a, "case-1", impl.EntryInitial, impl.OutcomeApprove, 1)
	second := submitOnboarding(t, a, "case-1", impl.EntryReview, impl.OutcomeApprove, 1)
	if second.State == impl.DecisionEffective {
		t.Fatalf("second same-outcome decision must not become effective")
	}
	current, ok := a.EffectiveDecision("case-1")
	if !ok || current.ID != first.ID {
		t.Fatalf("effective decision changed to %+v, want %s", current, first.ID)
	}
	if got := len(a.Objections("case-1")); got != 0 {
		t.Fatalf("objections = %d, want 0 for a same-outcome decision", got)
	}
}

func TestContraryDecisionCreatesObjection(t *testing.T) {
	a := newOnboardingArbiter(t, "case-1", 1, true, false)
	first := submitOnboarding(t, a, "case-1", impl.EntryInitial, impl.OutcomeApprove, 1)
	second := submitOnboarding(t, a, "case-1", impl.EntryReview, impl.OutcomeReject, 1)
	if second.State == impl.DecisionEffective {
		t.Fatalf("contrary decision must not become effective")
	}
	objections := a.Objections("case-1")
	if len(objections) != 1 {
		t.Fatalf("objections = %d, want 1", len(objections))
	}
	if objections[0].DecisionID != first.ID {
		t.Fatalf("objection references %s, want %s", objections[0].DecisionID, first.ID)
	}
	if objections[0].State != impl.ObjectionOpen {
		t.Fatalf("objection state = %q, want %q", objections[0].State, impl.ObjectionOpen)
	}
	current, ok := a.EffectiveDecision("case-1")
	if !ok || current.ID != first.ID {
		t.Fatalf("effective decision changed to %+v, want %s", current, first.ID)
	}
}

func TestRaiseObjectionKeepsDecisionContent(t *testing.T) {
	a := newOnboardingArbiter(t, "case-1", 1, true, false)
	first := submitOnboarding(t, a, "case-1", impl.EntryInitial, impl.OutcomeApprove, 1)
	objectionID, err := a.RaiseObjection("case-1", first.ID, "materials were incomplete")
	if err != nil {
		t.Fatalf("RaiseObjection: %v", err)
	}
	if objectionID == "" {
		t.Fatalf("RaiseObjection returned an empty identifier")
	}
	objection, err := a.ReviewObjection(objectionID)
	if err != nil {
		t.Fatalf("ReviewObjection: %v", err)
	}
	if objection.State != impl.ObjectionOpen || objection.Reason != "materials were incomplete" {
		t.Fatalf("objection = %+v, want open with the submitted reason", objection)
	}
	decisions := a.Decisions("case-1")
	if len(decisions) != 1 {
		t.Fatalf("decisions = %d, want 1", len(decisions))
	}
	if decisions[0].Outcome != impl.OutcomeApprove {
		t.Fatalf("decision outcome = %q, want %q", decisions[0].Outcome, impl.OutcomeApprove)
	}
}

func TestUpholdKeepsEffectiveDecision(t *testing.T) {
	a := newOnboardingArbiter(t, "case-1", 1, true, false)
	first := submitOnboarding(t, a, "case-1", impl.EntryInitial, impl.OutcomeApprove, 1)
	objectionID, err := a.RaiseObjection("case-1", first.ID, "recheck requested")
	if err != nil {
		t.Fatalf("RaiseObjection: %v", err)
	}
	if err := a.Uphold(objectionID); err != nil {
		t.Fatalf("Uphold: %v", err)
	}
	objection, err := a.ReviewObjection(objectionID)
	if err != nil {
		t.Fatalf("ReviewObjection: %v", err)
	}
	if objection.State != impl.ObjectionUpheld {
		t.Fatalf("objection state = %q, want %q", objection.State, impl.ObjectionUpheld)
	}
	current, ok := a.EffectiveDecision("case-1")
	if !ok || current.ID != first.ID {
		t.Fatalf("effective decision = %+v, want %s", current, first.ID)
	}
}

func TestOverturnCreatesNewEffectiveAndKeepsOriginal(t *testing.T) {
	a := newOnboardingArbiter(t, "case-1", 1, true, false)
	first := submitOnboarding(t, a, "case-1", impl.EntryInitial, impl.OutcomeApprove, 1)
	objectionID, err := a.RaiseObjection("case-1", first.ID, "new evidence")
	if err != nil {
		t.Fatalf("RaiseObjection: %v", err)
	}
	if err := a.Overturn(objectionID); err != nil {
		t.Fatalf("Overturn: %v", err)
	}
	current, ok := a.EffectiveDecision("case-1")
	if !ok {
		t.Fatalf("EffectiveDecision(case-1) not found after overturn")
	}
	if current.ID == first.ID {
		t.Fatalf("overturn did not install a new effective decision")
	}
	if current.Outcome != impl.OutcomeReject {
		t.Fatalf("new outcome = %q, want %q", current.Outcome, impl.OutcomeReject)
	}
	if current.Replaces != first.ID || !current.FromOverturn {
		t.Fatalf("new decision = %+v, want replaces %s and overturn marker", current, first.ID)
	}
	decisions := a.Decisions("case-1")
	if len(decisions) != 2 {
		t.Fatalf("decisions = %d, want 2", len(decisions))
	}
	if decisions[0].State != impl.DecisionReversed {
		t.Fatalf("original decision state = %q, want %q", decisions[0].State, impl.DecisionReversed)
	}
}

func TestSnapshotRestorePreservesEffectiveAndObjections(t *testing.T) {
	a := newOnboardingArbiter(t, "case-1", 1, true, false)
	first := submitOnboarding(t, a, "case-1", impl.EntryInitial, impl.OutcomeApprove, 1)
	objectionID, err := a.RaiseObjection("case-1", first.ID, "recheck")
	if err != nil {
		t.Fatalf("RaiseObjection: %v", err)
	}
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(data) == 0 {
		t.Fatalf("Snapshot returned no data")
	}
	restored := impl.NewOnboardingDecisionArbiter()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	current, ok := restored.EffectiveDecision("case-1")
	if !ok || current.ID != first.ID {
		t.Fatalf("restored effective decision = %+v, want %s", current, first.ID)
	}
	if got := len(restored.Decisions("case-1")); got != 1 {
		t.Fatalf("restored decisions = %d, want 1", got)
	}
	objections := restored.Objections("case-1")
	if len(objections) != 1 || objections[0].ID != objectionID {
		t.Fatalf("restored objections = %+v, want the original objection", objections)
	}
}

func TestConcurrentSubmitSingleEffective(t *testing.T) {
	a := newOnboardingArbiter(t, "case-1", 1, true, true)
	entries := []string{impl.EntryInitial, impl.EntryReview, impl.EntryRisk}
	outcomes := []string{impl.OutcomeApprove, impl.OutcomeReject}
	var wg sync.WaitGroup
	errs := make(chan error, 12)
	for i := 0; i < 12; i++ {
		entry := entries[i%len(entries)]
		outcome := outcomes[i%len(outcomes)]
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := a.SubmitDecision("case-1", entry, outcome, 1)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent submit failed: %v", err)
		}
	}
	if _, ok := a.EffectiveDecision("case-1"); !ok {
		t.Fatalf("EffectiveDecision(case-1) not found after concurrent submits")
	}
	effective := 0
	for _, d := range a.Decisions("case-1") {
		if d.State == impl.DecisionEffective {
			effective++
		}
	}
	if effective != 1 {
		t.Fatalf("effective decisions = %d, want exactly 1", effective)
	}
}
