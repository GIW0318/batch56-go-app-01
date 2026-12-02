package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-onboarding-05"
)

func reviewStages() []impl.StageSpec {
	return []impl.StageSpec{
		{Name: "初审", LimitSeconds: 600},
		{Name: "复核", LimitSeconds: 900},
	}
}

func TestClaimStartsStageClock(t *testing.T) {
	review := impl.NewOnboardingReviewEscalation("case-1", reviewStages())
	if err := review.ClaimReview("alice", 1000); err != nil {
		t.Fatalf("claiming the case failed: %v", err)
	}
	elapsed, remaining, paused := review.StageClock(1030)
	if elapsed != 30 || remaining != 570 || paused {
		t.Fatalf("clock = %d/%d paused=%v, want 30/570 false", elapsed, remaining, paused)
	}
	if owner := review.Owner(); owner != "alice" {
		t.Fatalf("owner = %q, want alice", owner)
	}
	if state := review.State(); state != "reviewing" {
		t.Fatalf("state = %q, want reviewing", state)
	}
}

func TestClaimByOtherReviewerRejected(t *testing.T) {
	review := impl.NewOnboardingReviewEscalation("case-1", reviewStages())
	if err := review.ClaimReview("alice", 1000); err != nil {
		t.Fatalf("claiming the case failed: %v", err)
	}
	err := review.ClaimReview("bob", 1010)
	if !errors.Is(err, impl.ErrAlreadyClaimed) {
		t.Fatalf("second claim error = %v, want ErrAlreadyClaimed", err)
	}
	if owner := review.Owner(); owner != "alice" {
		t.Fatalf("owner = %q, want alice", owner)
	}
}

func TestPauseRequiresSupplementReason(t *testing.T) {
	review := impl.NewOnboardingReviewEscalation("case-1", reviewStages())
	if err := review.ClaimReview("alice", 1000); err != nil {
		t.Fatalf("claiming the case failed: %v", err)
	}
	err := review.PauseClock("holiday", 1030)
	if !errors.Is(err, impl.ErrPauseReason) {
		t.Fatalf("pause error = %v, want ErrPauseReason", err)
	}
	elapsed, _, paused := review.StageClock(1100)
	if elapsed != 100 || paused {
		t.Fatalf("clock after rejected pause = %d paused=%v, want 100 false", elapsed, paused)
	}
}

func TestPauseStopsClock(t *testing.T) {
	review := impl.NewOnboardingReviewEscalation("case-1", reviewStages())
	if err := review.ClaimReview("alice", 1000); err != nil {
		t.Fatalf("claiming the case failed: %v", err)
	}
	if err := review.PauseClock("supplement", 1030); err != nil {
		t.Fatalf("pausing for supplement failed: %v", err)
	}
	elapsed, remaining, paused := review.StageClock(1200)
	if elapsed != 30 || remaining != 570 || !paused {
		t.Fatalf("clock = %d/%d paused=%v, want 30/570 true", elapsed, remaining, paused)
	}
}

func TestResumeContinuesClock(t *testing.T) {
	review := impl.NewOnboardingReviewEscalation("case-1", reviewStages())
	if err := review.ClaimReview("alice", 1000); err != nil {
		t.Fatalf("claiming the case failed: %v", err)
	}
	if err := review.PauseClock("supplement", 1030); err != nil {
		t.Fatalf("pausing for supplement failed: %v", err)
	}
	if err := review.ResumeClock(1090); err != nil {
		t.Fatalf("resuming the clock failed: %v", err)
	}
	elapsed, remaining, paused := review.StageClock(1110)
	if elapsed != 50 || remaining != 550 || paused {
		t.Fatalf("clock = %d/%d paused=%v, want 50/550 false", elapsed, remaining, paused)
	}
}

func TestSubmitSupplementResetsClock(t *testing.T) {
	review := impl.NewOnboardingReviewEscalation("case-1", reviewStages())
	if err := review.ClaimReview("alice", 1000); err != nil {
		t.Fatalf("claiming the case failed: %v", err)
	}
	if err := review.PauseClock("supplement", 1030); err != nil {
		t.Fatalf("pausing for supplement failed: %v", err)
	}
	if err := review.SubmitSupplement("alice", 1100); err != nil {
		t.Fatalf("submitting supplement failed: %v", err)
	}
	elapsed, remaining, paused := review.StageClock(1110)
	if elapsed != 10 || remaining != 590 || paused {
		t.Fatalf("clock = %d/%d paused=%v, want 10/590 false", elapsed, remaining, paused)
	}
}

func TestEscalateBeforeTimeoutRejected(t *testing.T) {
	review := impl.NewOnboardingReviewEscalation("case-1", reviewStages())
	if err := review.ClaimReview("alice", 1000); err != nil {
		t.Fatalf("claiming the case failed: %v", err)
	}
	err := review.Escalate(1030)
	if !errors.Is(err, impl.ErrNotTimedOut) {
		t.Fatalf("escalate error = %v, want ErrNotTimedOut", err)
	}
	if count := review.Escalations(); count != 0 {
		t.Fatalf("escalations = %d, want 0", count)
	}
}

func TestEscalateAddsOneSeat(t *testing.T) {
	review := impl.NewOnboardingReviewEscalation("case-1", reviewStages())
	if err := review.ClaimReview("alice", 1000); err != nil {
		t.Fatalf("claiming the case failed: %v", err)
	}
	if err := review.Escalate(1700); err != nil {
		t.Fatalf("escalating after timeout failed: %v", err)
	}
	if count := review.Escalations(); count != 1 {
		t.Fatalf("escalations = %d, want 1", count)
	}
	if count := review.StageEscalations(); count != 1 {
		t.Fatalf("stage escalations = %d, want 1", count)
	}
	if state := review.State(); state != "reviewing" {
		t.Fatalf("state = %q, want reviewing (escalation is not a decision)", state)
	}
	if seats := review.Seats(); len(seats) != 0 {
		t.Fatalf("seats = %v, want none before a reviewer takes the seat", seats)
	}
}

func TestThirdEscalationRejected(t *testing.T) {
	review := impl.NewOnboardingReviewEscalation("case-1", reviewStages())
	if err := review.ClaimReview("alice", 1000); err != nil {
		t.Fatalf("claiming the case failed: %v", err)
	}
	if err := review.Escalate(1700); err != nil {
		t.Fatalf("first escalation failed: %v", err)
	}
	if err := review.Escalate(1800); err != nil {
		t.Fatalf("second escalation failed: %v", err)
	}
	if err := review.Escalate(1900); !errors.Is(err, impl.ErrStageLimit) {
		t.Fatalf("third escalation error = %v, want ErrStageLimit", err)
	}
	if count := review.Escalations(); count != 2 {
		t.Fatalf("escalations = %d, want 2", count)
	}
	if !review.SupervisorQueue() {
		t.Fatalf("case must enter the supervisor queue after the second escalation")
	}
}

func TestEscalationsRetainedAfterSupplement(t *testing.T) {
	review := impl.NewOnboardingReviewEscalation("case-1", reviewStages())
	if err := review.ClaimReview("alice", 1000); err != nil {
		t.Fatalf("claiming the case failed: %v", err)
	}
	if err := review.Escalate(1700); err != nil {
		t.Fatalf("escalating after timeout failed: %v", err)
	}
	if err := review.SubmitSupplement("alice", 1800); err != nil {
		t.Fatalf("submitting supplement failed: %v", err)
	}
	if count := review.Escalations(); count != 1 {
		t.Fatalf("total escalations after supplement = %d, want 1", count)
	}
	if count := review.StageEscalations(); count != 1 {
		t.Fatalf("stage escalations after supplement = %d, want 1", count)
	}
	elapsed, remaining, paused := review.StageClock(1830)
	if elapsed != 30 || remaining != 570 || paused {
		t.Fatalf("clock = %d/%d paused=%v, want 30/570 false", elapsed, remaining, paused)
	}
}

func TestAdvanceStageStartsFreshClock(t *testing.T) {
	review := impl.NewOnboardingReviewEscalation("case-1", reviewStages())
	if err := review.ClaimReview("alice", 1000); err != nil {
		t.Fatalf("claiming the case failed: %v", err)
	}
	if err := review.AdvanceStage("alice", 1100); err != nil {
		t.Fatalf("advancing the stage failed: %v", err)
	}
	if stage := review.CurrentStage(); stage != 1 {
		t.Fatalf("current stage = %d, want 1", stage)
	}
	elapsed, remaining, paused := review.StageClock(1130)
	if elapsed != 30 || remaining != 870 || paused {
		t.Fatalf("clock = %d/%d paused=%v, want 30/870 false", elapsed, remaining, paused)
	}
	if count := review.StageEscalations(); count != 0 {
		t.Fatalf("stage escalations = %d, want 0", count)
	}
}

func TestDecideByOwnerFinalizes(t *testing.T) {
	review := impl.NewOnboardingReviewEscalation("case-1", reviewStages())
	if err := review.ClaimReview("alice", 1000); err != nil {
		t.Fatalf("claiming the case failed: %v", err)
	}
	if err := review.Decide("alice", true, 1100); err != nil {
		t.Fatalf("owner decision failed: %v", err)
	}
	if state := review.State(); state != "approved" {
		t.Fatalf("state = %q, want approved", state)
	}
	if err := review.Decide("alice", false, 1200); !errors.Is(err, impl.ErrStageClosed) {
		t.Fatalf("second decision error = %v, want ErrStageClosed", err)
	}
	if state := review.State(); state != "approved" {
		t.Fatalf("state after second decision = %q, want approved", state)
	}
}

func TestDecideByStrangerRejected(t *testing.T) {
	review := impl.NewOnboardingReviewEscalation("case-1", reviewStages())
	if err := review.ClaimReview("alice", 1000); err != nil {
		t.Fatalf("claiming the case failed: %v", err)
	}
	err := review.Decide("bob", true, 1100)
	if !errors.Is(err, impl.ErrNotAuthorized) {
		t.Fatalf("stranger decision error = %v, want ErrNotAuthorized", err)
	}
	if state := review.State(); state != "reviewing" {
		t.Fatalf("state = %q, want reviewing", state)
	}
}

func TestTakeSeatThenDecide(t *testing.T) {
	review := impl.NewOnboardingReviewEscalation("case-1", reviewStages())
	if err := review.ClaimReview("alice", 1000); err != nil {
		t.Fatalf("claiming the case failed: %v", err)
	}
	if err := review.Escalate(1700); err != nil {
		t.Fatalf("escalating after timeout failed: %v", err)
	}
	if err := review.TakeSeat("lead", 1750); err != nil {
		t.Fatalf("taking the escalation seat failed: %v", err)
	}
	seats := review.Seats()
	if len(seats) != 1 || seats[0] != "lead" {
		t.Fatalf("seats = %v, want [lead]", seats)
	}
	if err := review.Decide("lead", false, 1800); err != nil {
		t.Fatalf("seat decision failed: %v", err)
	}
	if state := review.State(); state != "rejected" {
		t.Fatalf("state = %q, want rejected", state)
	}
}

func TestSnapshotRestoreKeepsState(t *testing.T) {
	review := impl.NewOnboardingReviewEscalation("case-1", reviewStages())
	if err := review.ClaimReview("alice", 1000); err != nil {
		t.Fatalf("claiming the case failed: %v", err)
	}
	if err := review.Escalate(1700); err != nil {
		t.Fatalf("escalating after timeout failed: %v", err)
	}
	data, err := review.Snapshot()
	if err != nil {
		t.Fatalf("snapshot failed: %v", err)
	}
	restored := impl.NewOnboardingReviewEscalation("case-1", reviewStages())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore failed: %v", err)
	}
	elapsed, remaining, paused := restored.StageClock(1800)
	if elapsed != 800 || remaining != -200 || paused {
		t.Fatalf("restored clock = %d/%d paused=%v, want 800/-200 false", elapsed, remaining, paused)
	}
	if count := restored.Escalations(); count != 1 {
		t.Fatalf("restored escalations = %d, want 1", count)
	}
	if owner := restored.Owner(); owner != "alice" {
		t.Fatalf("restored owner = %q, want alice", owner)
	}
	if state := restored.State(); state != "reviewing" {
		t.Fatalf("restored state = %q, want reviewing", state)
	}
}
