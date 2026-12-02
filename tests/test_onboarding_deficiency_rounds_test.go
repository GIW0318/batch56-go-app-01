package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-onboarding-03"
)

func mustOnboardingCase(t *testing.T, maxRounds int, deadline int64) *impl.OnboardingDeficiencyRounds {
	t.Helper()
	c, err := impl.NewOnboardingDeficiencyRounds("case-77", maxRounds, deadline)
	if err != nil {
		t.Fatalf("NewOnboardingDeficiencyRounds failed: %v", err)
	}
	return c
}

func defaultRejectionItems() []impl.DeficiencyInput {
	return []impl.DeficiencyInput{
		{ItemNo: 1, MaterialType: "license", EvidenceVersion: 3},
		{ItemNo: 2, MaterialType: "license", EvidenceVersion: 4},
		{ItemNo: 3, MaterialType: "insurance", EvidenceVersion: 2},
	}
}

func mustReject(t *testing.T, c *impl.OnboardingDeficiencyRounds, items []impl.DeficiencyInput) {
	t.Helper()
	if err := c.RejectWithDeficiencies(items); err != nil {
		t.Fatalf("RejectWithDeficiencies failed: %v", err)
	}
}

func mustOnboardingRound(t *testing.T, c *impl.OnboardingDeficiencyRounds, at int64) int {
	t.Helper()
	round, err := c.OpenRound(at)
	if err != nil {
		t.Fatalf("OpenRound failed: %v", err)
	}
	return round
}

func mustSubmitSupplement(t *testing.T, c *impl.OnboardingDeficiencyRounds, material string, version int, at int64) impl.Supplement {
	t.Helper()
	supplement, err := c.SubmitSupplement(material, version, at)
	if err != nil {
		t.Fatalf("SubmitSupplement(%q,%d) failed: %v", material, version, err)
	}
	return supplement
}

func mustReviewSupplement(t *testing.T, c *impl.OnboardingDeficiencyRounds, id string, decisions []impl.ItemDecision) impl.ReviewResult {
	t.Helper()
	result, err := c.ReviewSupplement(id, decisions)
	if err != nil {
		t.Fatalf("ReviewSupplement(%q) failed: %v", id, err)
	}
	return result
}

func TestNewOnboardingCaseRejectsInvalidInput(t *testing.T) {
	if _, err := impl.NewOnboardingDeficiencyRounds("", 3, 1000); !errors.Is(err, impl.ErrInvalidCase) {
		t.Fatalf("blank case error = %v, want ErrInvalidCase", err)
	}
	if _, err := impl.NewOnboardingDeficiencyRounds("case-1", 0, 1000); !errors.Is(err, impl.ErrInvalidCase) {
		t.Fatalf("zero rounds error = %v, want ErrInvalidCase", err)
	}
	if _, err := impl.NewOnboardingDeficiencyRounds("case-1", -1, 1000); !errors.Is(err, impl.ErrInvalidCase) {
		t.Fatalf("negative rounds error = %v, want ErrInvalidCase", err)
	}
	if _, err := impl.NewOnboardingDeficiencyRounds("case-1", 3, 0); !errors.Is(err, impl.ErrInvalidCase) {
		t.Fatalf("zero deadline error = %v, want ErrInvalidCase", err)
	}
}

func TestNewOnboardingCaseStartsReviewing(t *testing.T) {
	c := mustOnboardingCase(t, 3, 1000)
	if got := c.State(); got != impl.CaseReviewing {
		t.Fatalf("state = %q, want %q", got, impl.CaseReviewing)
	}
	if got := c.Rounds(); got != 0 {
		t.Fatalf("rounds = %d, want 0", got)
	}
	if got := c.Deadline(); got != 1000 {
		t.Fatalf("deadline = %d, want 1000", got)
	}
	if got := c.Deficiencies(); len(got) != 0 {
		t.Fatalf("deficiencies = %+v, want none", got)
	}
	if _, err := c.OpenRound(10); !errors.Is(err, impl.ErrRoundNotOpen) {
		t.Fatalf("open round before rejection error = %v, want ErrRoundNotOpen", err)
	}
}

func TestRejectWithDeficienciesValidation(t *testing.T) {
	c := mustOnboardingCase(t, 3, 1000)
	if err := c.RejectWithDeficiencies(nil); !errors.Is(err, impl.ErrNoDeficiencies) {
		t.Fatalf("empty rejection error = %v, want ErrNoDeficiencies", err)
	}
	duplicate := []impl.DeficiencyInput{
		{ItemNo: 1, MaterialType: "license", EvidenceVersion: 1},
		{ItemNo: 1, MaterialType: "insurance", EvidenceVersion: 1},
	}
	if err := c.RejectWithDeficiencies(duplicate); !errors.Is(err, impl.ErrDuplicateDeficiency) {
		t.Fatalf("duplicate item error = %v, want ErrDuplicateDeficiency", err)
	}
	if err := c.RejectWithDeficiencies([]impl.DeficiencyInput{{ItemNo: 1, MaterialType: "", EvidenceVersion: 1}}); !errors.Is(err, impl.ErrInvalidDeficiency) {
		t.Fatalf("blank material error = %v, want ErrInvalidDeficiency", err)
	}
	if err := c.RejectWithDeficiencies([]impl.DeficiencyInput{{ItemNo: 1, MaterialType: "license", EvidenceVersion: 0}}); !errors.Is(err, impl.ErrInvalidDeficiency) {
		t.Fatalf("zero evidence error = %v, want ErrInvalidDeficiency", err)
	}
	if err := c.RejectWithDeficiencies([]impl.DeficiencyInput{{ItemNo: 0, MaterialType: "license", EvidenceVersion: 1}}); !errors.Is(err, impl.ErrInvalidDeficiency) {
		t.Fatalf("zero item number error = %v, want ErrInvalidDeficiency", err)
	}
	if got := c.State(); got != impl.CaseReviewing {
		t.Fatalf("state after rejected inputs = %q, want %q", got, impl.CaseReviewing)
	}
}

func TestRejectWithDeficienciesStoresItems(t *testing.T) {
	c := mustOnboardingCase(t, 3, 1000)
	mustReject(t, c, defaultRejectionItems())
	if got := c.State(); got != impl.CaseRejected {
		t.Fatalf("state = %q, want %q", got, impl.CaseRejected)
	}
	items := c.Deficiencies()
	if len(items) != 3 {
		t.Fatalf("deficiencies length = %d, want 3", len(items))
	}
	if items[0].ItemNo != 1 || items[0].MaterialType != "license" || items[0].EvidenceVersion != 3 || items[0].State != impl.ItemOpen {
		t.Fatalf("first item = %+v, want open item 1 license version 3", items[0])
	}
	if items[2].ItemNo != 3 || items[2].MaterialType != "insurance" {
		t.Fatalf("third item = %+v, want item 3 insurance", items[2])
	}
	items[0].State = "tampered"
	if got := c.Deficiencies()[0].State; got != impl.ItemOpen {
		t.Fatalf("deficiencies were mutated through the returned slice: %q", got)
	}
}

func TestOpenRoundAdvancesOncePerRound(t *testing.T) {
	c := mustOnboardingCase(t, 3, 1000)
	mustReject(t, c, defaultRejectionItems())
	round := mustOnboardingRound(t, c, 10)
	if round != 1 {
		t.Fatalf("round = %d, want 1", round)
	}
	if got := c.Rounds(); got != 1 {
		t.Fatalf("rounds = %d, want 1", got)
	}
	if got := c.State(); got != impl.CaseSupplementOpen {
		t.Fatalf("state = %q, want %q", got, impl.CaseSupplementOpen)
	}
	if _, err := c.OpenRound(11); !errors.Is(err, impl.ErrRoundAlreadyOpen) {
		t.Fatalf("second open error = %v, want ErrRoundAlreadyOpen", err)
	}
}

func TestOpenRoundStopsWhenRoundsExhausted(t *testing.T) {
	c := mustOnboardingCase(t, 2, 1000)
	mustReject(t, c, []impl.DeficiencyInput{{ItemNo: 1, MaterialType: "license", EvidenceVersion: 1}})
	for round := 1; round <= 2; round++ {
		if got := mustOnboardingRound(t, c, int64(round*10)); got != round {
			t.Fatalf("round = %d, want %d", got, round)
		}
		supplement := mustSubmitSupplement(t, c, "license", 10+round, int64(round*10+1))
		result := mustReviewSupplement(t, c, supplement.ID, []impl.ItemDecision{{ItemNo: 1, Accepted: false}})
		if len(result.Open) != 1 {
			t.Fatalf("open items = %v, want the item to stay open", result.Open)
		}
	}
	if _, err := c.OpenRound(50); !errors.Is(err, impl.ErrRoundsExhausted) {
		t.Fatalf("open past limit error = %v, want ErrRoundsExhausted", err)
	}
}

func TestSubmitSupplementMatchesOpenItems(t *testing.T) {
	c := mustOnboardingCase(t, 3, 1000)
	mustReject(t, c, defaultRejectionItems())
	mustOnboardingRound(t, c, 10)
	supplement := mustSubmitSupplement(t, c, "license", 5, 20)
	if supplement.Round != 1 || supplement.MaterialType != "license" || supplement.EvidenceVersion != 5 || supplement.ID == "" {
		t.Fatalf("supplement = %+v, want round 1 license version 5", supplement)
	}
	if len(supplement.Items) != 2 || supplement.Items[0] != 1 || supplement.Items[1] != 2 {
		t.Fatalf("supplement items = %v, want [1 2]", supplement.Items)
	}
	if got := c.State(); got != impl.CaseSupplementSubmitted {
		t.Fatalf("state = %q, want %q", got, impl.CaseSupplementSubmitted)
	}
	if _, err := c.SubmitSupplement("unknown", 1, 21); !errors.Is(err, impl.ErrMaterialNotRequired) {
		t.Fatalf("unknown material error = %v, want ErrMaterialNotRequired", err)
	}
	if _, err := c.SubmitSupplement("license", 0, 21); !errors.Is(err, impl.ErrInvalidSupplement) {
		t.Fatalf("zero evidence supplement error = %v, want ErrInvalidSupplement", err)
	}
	if _, err := c.SubmitSupplement("", 1, 21); !errors.Is(err, impl.ErrInvalidSupplement) {
		t.Fatalf("blank material supplement error = %v, want ErrInvalidSupplement", err)
	}
}

func TestSubmitSupplementAfterDeadlineRejected(t *testing.T) {
	c := mustOnboardingCase(t, 3, 100)
	mustReject(t, c, defaultRejectionItems())
	mustOnboardingRound(t, c, 10)
	if _, err := c.SubmitSupplement("license", 5, 101); !errors.Is(err, impl.ErrDeadlinePassed) {
		t.Fatalf("late supplement error = %v, want ErrDeadlinePassed", err)
	}
	if got := c.Rounds(); got != 1 {
		t.Fatalf("rounds after late submit = %d, want 1", got)
	}
	if got := c.State(); got != impl.CaseSupplementOpen {
		t.Fatalf("state after late submit = %q, want %q", got, impl.CaseSupplementOpen)
	}

	late := mustOnboardingCase(t, 3, 100)
	mustReject(t, late, defaultRejectionItems())
	if _, err := late.OpenRound(101); !errors.Is(err, impl.ErrDeadlinePassed) {
		t.Fatalf("late open error = %v, want ErrDeadlinePassed", err)
	}
	if err := late.CloseFinal(101); err != nil {
		t.Fatalf("final close after deadline failed: %v", err)
	}
}

func TestReviewSupplementOnlyTouchesOpenItems(t *testing.T) {
	c := mustOnboardingCase(t, 3, 1000)
	mustReject(t, c, defaultRejectionItems())
	mustOnboardingRound(t, c, 10)
	supplement := mustSubmitSupplement(t, c, "license", 5, 20)
	result := mustReviewSupplement(t, c, supplement.ID, []impl.ItemDecision{
		{ItemNo: 1, Accepted: true, Reason: "clear"},
		{ItemNo: 2, Accepted: false, Reason: "missing signature"},
	})
	if len(result.Accepted) != 1 || result.Accepted[0] != 1 {
		t.Fatalf("accepted = %v, want [1]", result.Accepted)
	}
	if len(result.Open) != 2 || result.Open[0] != 2 || result.Open[1] != 3 {
		t.Fatalf("open = %v, want [2 3]", result.Open)
	}
	if len(result.Locked) != 1 || result.Locked[0] != 1 {
		t.Fatalf("locked = %v, want [1]", result.Locked)
	}
	items := c.Deficiencies()
	if items[0].State != impl.ItemLocked || items[0].ClosedRound != 1 {
		t.Fatalf("first item = %+v, want locked in round 1", items[0])
	}
	if items[1].State != impl.ItemOpen || items[2].State != impl.ItemOpen {
		t.Fatalf("remaining items = %+v, want items 2 and 3 open", items)
	}
	if got := c.State(); got != impl.CaseRejected {
		t.Fatalf("state = %q, want %q", got, impl.CaseRejected)
	}
}

func TestLockedItemsAreExcludedFromLaterSupplements(t *testing.T) {
	c := mustOnboardingCase(t, 3, 1000)
	mustReject(t, c, defaultRejectionItems())
	mustOnboardingRound(t, c, 10)
	first := mustSubmitSupplement(t, c, "license", 5, 20)
	mustReviewSupplement(t, c, first.ID, []impl.ItemDecision{{ItemNo: 1, Accepted: true}})

	if got := c.LockAccepted(); got != 1 {
		t.Fatalf("locked accepted count = %d, want 1", got)
	}
	if err := c.CloseItem(1); !errors.Is(err, impl.ErrItemNotOpen) {
		t.Fatalf("close locked item error = %v, want ErrItemNotOpen", err)
	}
	mustOnboardingRound(t, c, 30)
	second := mustSubmitSupplement(t, c, "license", 6, 31)
	if len(second.Items) != 1 || second.Items[0] != 2 {
		t.Fatalf("second supplement items = %v, want only [2]", second.Items)
	}
	if _, err := c.ReviewSupplement(second.ID, []impl.ItemDecision{{ItemNo: 1, Accepted: true}}); !errors.Is(err, impl.ErrItemNotInSupplement) {
		t.Fatalf("review locked item error = %v, want ErrItemNotInSupplement", err)
	}
	result := mustReviewSupplement(t, c, second.ID, []impl.ItemDecision{{ItemNo: 2, Accepted: true}})
	if len(result.Accepted) != 1 || result.Accepted[0] != 2 || len(result.Open) != 1 || result.Open[0] != 3 {
		t.Fatalf("second review = %+v, want item 2 locked and item 3 still open", result)
	}
}

func TestAmendLockedItemResetsWholeCase(t *testing.T) {
	c := mustOnboardingCase(t, 3, 1000)
	mustReject(t, c, defaultRejectionItems())
	mustOnboardingRound(t, c, 10)
	supplement := mustSubmitSupplement(t, c, "license", 5, 20)
	mustReviewSupplement(t, c, supplement.ID, []impl.ItemDecision{
		{ItemNo: 1, Accepted: true},
		{ItemNo: 2, Accepted: true},
	})

	result, err := c.AmendItem(2, "license", 9, 30)
	if err != nil {
		t.Fatalf("AmendItem failed: %v", err)
	}
	if result.Round != 0 || result.Reopened != 3 || result.State != impl.CaseRejected {
		t.Fatalf("amend result = %+v, want round 0 with all three reopened", result)
	}
	if got := c.Rounds(); got != 0 {
		t.Fatalf("rounds after amend = %d, want 0", got)
	}
	for _, item := range c.Deficiencies() {
		if item.State != impl.ItemOpen {
			t.Fatalf("item %d state = %q, want open", item.ItemNo, item.State)
		}
	}
	if got := mustOnboardingRound(t, c, 31); got != 1 {
		t.Fatalf("round after reset = %d, want 1", got)
	}
	if _, err := c.AmendItem(1, "license", 10, 32); !errors.Is(err, impl.ErrItemNotLocked) {
		t.Fatalf("amend open item error = %v, want ErrItemNotLocked", err)
	}
	if _, err := c.AmendItem(99, "license", 10, 32); !errors.Is(err, impl.ErrItemNotFound) {
		t.Fatalf("amend unknown item error = %v, want ErrItemNotFound", err)
	}
}

func TestExtendDeadlineOncePerRound(t *testing.T) {
	c := mustOnboardingCase(t, 3, 1000)
	mustReject(t, c, defaultRejectionItems())
	mustOnboardingRound(t, c, 10)
	if err := c.ExtendDeadline(500); !errors.Is(err, impl.ErrInvalidDeadline) {
		t.Fatalf("shorter deadline error = %v, want ErrInvalidDeadline", err)
	}
	if err := c.ExtendDeadline(2000); err != nil {
		t.Fatalf("ExtendDeadline failed: %v", err)
	}
	if got := c.Deadline(); got != 2000 {
		t.Fatalf("deadline = %d, want 2000", got)
	}
	if got := c.Rounds(); got != 1 {
		t.Fatalf("rounds after extension = %d, want 1", got)
	}
	if err := c.ExtendDeadline(2500); !errors.Is(err, impl.ErrDeadlineAlreadyExtended) {
		t.Fatalf("second extension error = %v, want ErrDeadlineAlreadyExtended", err)
	}
	if got := c.Deadline(); got != 2000 {
		t.Fatalf("deadline after rejected extension = %d, want 2000", got)
	}
}

func TestCloseFinalRequiresExhaustionOrDeadline(t *testing.T) {
	c := mustOnboardingCase(t, 1, 1000)
	mustReject(t, c, defaultRejectionItems())
	if err := c.CloseFinal(500); !errors.Is(err, impl.ErrCloseNotAllowed) {
		t.Fatalf("early close error = %v, want ErrCloseNotAllowed", err)
	}
	mustOnboardingRound(t, c, 10)
	if err := c.CloseFinal(500); !errors.Is(err, impl.ErrCloseNotAllowed) {
		t.Fatalf("close while round open error = %v, want ErrCloseNotAllowed", err)
	}
	supplement := mustSubmitSupplement(t, c, "license", 5, 20)
	mustReviewSupplement(t, c, supplement.ID, []impl.ItemDecision{
		{ItemNo: 1, Accepted: false},
		{ItemNo: 2, Accepted: false},
	})
	if err := c.CloseFinal(500); err != nil {
		t.Fatalf("close after rounds exhausted failed: %v", err)
	}
	if got := c.State(); got != impl.CaseClosed {
		t.Fatalf("state = %q, want %q", got, impl.CaseClosed)
	}
}

func TestClosedCaseIsOneWay(t *testing.T) {
	c := mustOnboardingCase(t, 1, 1000)
	mustReject(t, c, defaultRejectionItems())
	mustOnboardingRound(t, c, 10)
	supplement := mustSubmitSupplement(t, c, "license", 5, 20)
	mustReviewSupplement(t, c, supplement.ID, []impl.ItemDecision{{ItemNo: 1, Accepted: false}})
	if err := c.CloseFinal(500); err != nil {
		t.Fatalf("CloseFinal failed: %v", err)
	}
	if _, err := c.SubmitSupplement("license", 6, 30); !errors.Is(err, impl.ErrCaseClosed) {
		t.Fatalf("supplement after close error = %v, want ErrCaseClosed", err)
	}
	if err := c.RejectWithDeficiencies(defaultRejectionItems()); !errors.Is(err, impl.ErrCaseClosed) {
		t.Fatalf("rejection after close error = %v, want ErrCaseClosed", err)
	}
	if _, err := c.OpenRound(30); !errors.Is(err, impl.ErrCaseClosed) {
		t.Fatalf("open after close error = %v, want ErrCaseClosed", err)
	}
	if _, err := c.AmendItem(1, "license", 7, 30); !errors.Is(err, impl.ErrCaseClosed) {
		t.Fatalf("amend after close error = %v, want ErrCaseClosed", err)
	}
	if err := c.CloseFinal(30); !errors.Is(err, impl.ErrCaseClosed) {
		t.Fatalf("second close error = %v, want ErrCaseClosed", err)
	}
}

func TestSnapshotRestoreKeepsOnboardingState(t *testing.T) {
	c := mustOnboardingCase(t, 3, 1000)
	mustReject(t, c, defaultRejectionItems())
	mustOnboardingRound(t, c, 10)
	supplement := mustSubmitSupplement(t, c, "license", 5, 20)
	mustReviewSupplement(t, c, supplement.ID, []impl.ItemDecision{{ItemNo: 1, Accepted: true}})

	snap := c.Snapshot()
	if snap.CaseID != "case-77" || snap.MaxRounds != 3 || snap.Deadline != 1000 || snap.Round != 1 || snap.State != impl.CaseRejected {
		t.Fatalf("snapshot identity = %+v", snap)
	}
	if len(snap.Deficiencies) != 3 || snap.Deficiencies[0].State != impl.ItemLocked {
		t.Fatalf("snapshot deficiencies = %+v, want item 1 locked", snap.Deficiencies)
	}

	fresh := mustOnboardingCase(t, 1, 1)
	if err := fresh.Restore(snap); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := fresh.Rounds(); got != 1 {
		t.Fatalf("restored rounds = %d, want 1", got)
	}
	if got := fresh.Deadline(); got != 1000 {
		t.Fatalf("restored deadline = %d, want 1000", got)
	}
	items := fresh.Deficiencies()
	if len(items) != 3 || items[0].State != impl.ItemLocked || items[0].ClosedRound != 1 {
		t.Fatalf("restored deficiencies = %+v, want item 1 locked in round 1", items)
	}
	if got := fresh.LockAccepted(); got != 1 {
		t.Fatalf("restored locked count = %d, want 1", got)
	}

	bad := snap
	bad.MaxRounds = 0
	if err := fresh.Restore(bad); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad snapshot error = %v, want ErrBadSnapshot", err)
	}
}
