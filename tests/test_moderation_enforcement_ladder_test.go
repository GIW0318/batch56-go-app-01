package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch56-go-app-moderation-02"
)

var moderationT0 = time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)

func newModerationTestLadder(t *testing.T) *impl.ModerationEnforcementLadder {
	t.Helper()
	ladder, err := impl.NewModerationEnforcementLadder(impl.LadderConfig{
		Window:            24 * time.Hour,
		EscalateThreshold: 3,
		Cooldown:          6 * time.Hour,
		MaxLevel:          3,
	})
	if err != nil {
		t.Fatalf("NewModerationEnforcementLadder returned error: %v", err)
	}
	return ladder
}

func registerModerationCase(t *testing.T, ladder *impl.ModerationEnforcementLadder, id, author string, created, effective time.Time) {
	t.Helper()
	if err := ladder.RegisterCase(impl.ModerationCase{
		ID:            id,
		AuthorID:      author,
		CreatedAt:     created,
		EffectiveTime: effective,
	}); err != nil {
		t.Fatalf("RegisterCase(%q) returned error: %v", id, err)
	}
}

func effectiveModerationCase(t *testing.T, ladder *impl.ModerationEnforcementLadder, id string, at time.Time) impl.LevelChange {
	t.Helper()
	change, err := ladder.EffectiveAt(id, at)
	if err != nil {
		t.Fatalf("EffectiveAt(%q) returned error: %v", id, err)
	}
	return change
}

func escalateModerationOnce(t *testing.T, ladder *impl.ModerationEnforcementLadder, author string) {
	t.Helper()
	for i := 0; i < 3; i++ {
		id := author + "-c" + moderationIndex(i)
		effective := moderationT0.Add(time.Duration(i-3) * time.Hour)
		registerModerationCase(t, ladder, id, author, effective.Add(-time.Hour), effective)
		effectiveModerationCase(t, ladder, id, effective)
	}
}

func moderationIndex(i int) string {
	switch i {
	case 0:
		return "1"
	case 1:
		return "2"
	default:
		return "3"
	}
}

func TestNewLadderValidatesConfig(t *testing.T) {
	badConfigs := []impl.LadderConfig{
		{Window: 0, EscalateThreshold: 3, Cooldown: time.Hour, MaxLevel: 3},
		{Window: time.Hour, EscalateThreshold: 0, Cooldown: time.Hour, MaxLevel: 3},
		{Window: time.Hour, EscalateThreshold: 3, Cooldown: -time.Hour, MaxLevel: 3},
		{Window: time.Hour, EscalateThreshold: 3, Cooldown: time.Hour, MaxLevel: 0},
	}
	for i, cfg := range badConfigs {
		if _, err := impl.NewModerationEnforcementLadder(cfg); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("bad config %d error = %v, want ErrInvalidConfig", i, err)
		}
	}
	ladder, err := impl.NewModerationEnforcementLadder(impl.LadderConfig{Window: 24 * time.Hour, EscalateThreshold: 3, Cooldown: 6 * time.Hour, MaxLevel: 3})
	if err != nil {
		t.Fatalf("valid config returned error: %v", err)
	}
	if ladder == nil {
		t.Fatal("valid config returned nil ladder")
	}
}

func TestRegisterCaseValidatesInput(t *testing.T) {
	ladder := newModerationTestLadder(t)
	if err := ladder.RegisterCase(impl.ModerationCase{ID: "", AuthorID: "a1", EffectiveTime: moderationT0}); !errors.Is(err, impl.ErrInvalidCase) {
		t.Fatalf("empty case id error = %v, want ErrInvalidCase", err)
	}
	if err := ladder.RegisterCase(impl.ModerationCase{ID: "c1", AuthorID: "", EffectiveTime: moderationT0}); !errors.Is(err, impl.ErrInvalidCase) {
		t.Fatalf("empty author error = %v, want ErrInvalidCase", err)
	}
	registerModerationCase(t, ladder, "c1", "a1", moderationT0.Add(-time.Hour), moderationT0)
	if err := ladder.RegisterCase(impl.ModerationCase{ID: "c1", AuthorID: "a1", EffectiveTime: moderationT0}); !errors.Is(err, impl.ErrInvalidCase) {
		t.Fatalf("duplicate case error = %v, want ErrInvalidCase", err)
	}
	stored, ok := ladder.CaseOf("c1")
	if !ok || stored.AuthorID != "a1" {
		t.Fatalf("CaseOf = %+v, %v, want author a1", stored, ok)
	}
}

func TestEffectiveCaseCountsInWindow(t *testing.T) {
	ladder := newModerationTestLadder(t)
	registerModerationCase(t, ladder, "c1", "a1", moderationT0.Add(-3*time.Hour), moderationT0.Add(-2*time.Hour))
	registerModerationCase(t, ladder, "c2", "a1", moderationT0.Add(-2*time.Hour), moderationT0.Add(-time.Hour))
	effectiveModerationCase(t, ladder, "c1", moderationT0.Add(-2*time.Hour))
	effectiveModerationCase(t, ladder, "c2", moderationT0.Add(-time.Hour))
	count, err := ladder.WindowCounts("a1", moderationT0)
	if err != nil {
		t.Fatalf("WindowCounts returned error: %v", err)
	}
	if count != 2 {
		t.Fatalf("window count = %d, want 2", count)
	}
}

func TestEffectiveAtUnknownCaseRejected(t *testing.T) {
	ladder := newModerationTestLadder(t)
	if _, err := ladder.EffectiveAt("missing", moderationT0); !errors.Is(err, impl.ErrCaseNotFound) {
		t.Fatalf("unknown case error = %v, want ErrCaseNotFound", err)
	}
}

func TestEscalationAtThreshold(t *testing.T) {
	ladder := newModerationTestLadder(t)
	escalateModerationOnce(t, ladder, "a1")
	if level := ladder.CurrentLevel("a1"); level != 1 {
		t.Fatalf("level after threshold = %d, want 1", level)
	}
	changes := ladder.Levels("a1")
	if len(changes) != 1 {
		t.Fatalf("level change count = %d, want 1", len(changes))
	}
	if changes[0].From != 0 || changes[0].To != 1 {
		t.Fatalf("level change = %+v, want 0 -> 1", changes[0])
	}
	wantCooldown := moderationT0.Add(-time.Hour).Add(6 * time.Hour)
	cooldown, ok := ladder.CooldownUntil("a1")
	if !ok || !cooldown.Equal(wantCooldown) {
		t.Fatalf("cooldown = %s, %v, want %s", cooldown, ok, wantCooldown)
	}
}

func TestCooldownBlocksEscalation(t *testing.T) {
	ladder := newModerationTestLadder(t)
	escalateModerationOnce(t, ladder, "a1")
	for i := 0; i < 3; i++ {
		id := "cooldown-" + moderationIndex(i)
		effective := moderationT0.Add(time.Duration(i+1) * time.Hour)
		registerModerationCase(t, ladder, id, "a1", effective.Add(-time.Minute), effective)
		effectiveModerationCase(t, ladder, id, effective)
	}
	if level := ladder.CurrentLevel("a1"); level != 1 {
		t.Fatalf("level during cooldown = %d, want 1", level)
	}
	wantCooldown := moderationT0.Add(-time.Hour).Add(6 * time.Hour)
	cooldown, ok := ladder.CooldownUntil("a1")
	if !ok || !cooldown.Equal(wantCooldown) {
		t.Fatalf("cooldown = %s, %v, want unchanged %s", cooldown, ok, wantCooldown)
	}
	if got := len(ladder.Levels("a1")); got != 1 {
		t.Fatalf("level change count = %d, want 1", got)
	}
}

func TestEscalationAfterCooldown(t *testing.T) {
	ladder := newModerationTestLadder(t)
	escalateModerationOnce(t, ladder, "a1")
	for i := 0; i < 3; i++ {
		id := "after-" + moderationIndex(i)
		effective := moderationT0.Add(time.Duration(7+i) * time.Hour)
		registerModerationCase(t, ladder, id, "a1", effective.Add(-time.Minute), effective)
		effectiveModerationCase(t, ladder, id, effective)
	}
	if level := ladder.CurrentLevel("a1"); level != 2 {
		t.Fatalf("level after cooldown = %d, want 2", level)
	}
	changes := ladder.Levels("a1")
	if len(changes) != 2 || changes[1].From != 1 || changes[1].To != 2 {
		t.Fatalf("level changes = %+v, want second change 1 -> 2", changes)
	}
}

func TestManualIncreaseOneLevel(t *testing.T) {
	ladder := newModerationTestLadder(t)
	change, err := ladder.ManualAdjust("a1", 1, "alice", moderationT0)
	if err != nil {
		t.Fatalf("ManualAdjust returned error: %v", err)
	}
	if change.From != 0 || change.To != 1 || change.Approver != "alice" {
		t.Fatalf("manual change = %+v, want 0 -> 1 by alice", change)
	}
	if level := ladder.CurrentLevel("a1"); level != 1 {
		t.Fatalf("level after manual increase = %d, want 1", level)
	}
	adjustments := ladder.Adjustments("a1")
	if len(adjustments) != 1 || !adjustments[0].Accepted || adjustments[0].Approver != "alice" {
		t.Fatalf("adjustments = %+v, want one accepted alice record", adjustments)
	}
}

func TestManualIncreaseMoreThanOneRejected(t *testing.T) {
	ladder := newModerationTestLadder(t)
	if _, err := ladder.ManualAdjust("a1", 2, "bob", moderationT0); !errors.Is(err, impl.ErrManualStepTooLarge) {
		t.Fatalf("manual step error = %v, want ErrManualStepTooLarge", err)
	}
	if level := ladder.CurrentLevel("a1"); level != 0 {
		t.Fatalf("level after rejected manual increase = %d, want 0", level)
	}
	adjustments := ladder.Adjustments("a1")
	if len(adjustments) != 1 {
		t.Fatalf("adjustment count = %d, want 1", len(adjustments))
	}
	if adjustments[0].Accepted || adjustments[0].Approver != "bob" {
		t.Fatalf("rejected adjustment = %+v, want approver bob recorded", adjustments[0])
	}
}

func TestManualIncreaseRequiresApprover(t *testing.T) {
	ladder := newModerationTestLadder(t)
	if _, err := ladder.ManualAdjust("a1", 1, "", moderationT0); !errors.Is(err, impl.ErrApproverRequired) {
		t.Fatalf("missing approver error = %v, want ErrApproverRequired", err)
	}
	if level := ladder.CurrentLevel("a1"); level != 0 {
		t.Fatalf("level = %d, want 0", level)
	}
}

func TestManualDecreaseDoesNotResetWindow(t *testing.T) {
	ladder := newModerationTestLadder(t)
	registerModerationCase(t, ladder, "c1", "a1", moderationT0.Add(-3*time.Hour), moderationT0.Add(-2*time.Hour))
	registerModerationCase(t, ladder, "c2", "a1", moderationT0.Add(-2*time.Hour), moderationT0.Add(-time.Hour))
	effectiveModerationCase(t, ladder, "c1", moderationT0.Add(-2*time.Hour))
	effectiveModerationCase(t, ladder, "c2", moderationT0.Add(-time.Hour))
	if _, err := ladder.ManualAdjust("a1", 1, "carol", moderationT0); err != nil {
		t.Fatalf("manual increase returned error: %v", err)
	}
	before, err := ladder.WindowCounts("a1", moderationT0)
	if err != nil {
		t.Fatalf("WindowCounts before decrease returned error: %v", err)
	}
	if before != 2 {
		t.Fatalf("window count before decrease = %d, want 2", before)
	}
	if _, err := ladder.ManualAdjust("a1", -1, "carol", moderationT0); err != nil {
		t.Fatalf("manual decrease returned error: %v", err)
	}
	after, err := ladder.WindowCounts("a1", moderationT0)
	if err != nil {
		t.Fatalf("WindowCounts after decrease returned error: %v", err)
	}
	if after != before {
		t.Fatalf("window count after decrease = %d, want unchanged %d", after, before)
	}
	if level := ladder.CurrentLevel("a1"); level != 0 {
		t.Fatalf("level after manual decrease = %d, want 0", level)
	}
}

func TestDowngradeRequiresTwoCleanWindows(t *testing.T) {
	ladder := newModerationTestLadder(t)
	escalateModerationOnce(t, ladder, "a1")
	change, err := ladder.EvaluateDowngrade("a1", moderationT0.Add(49*time.Hour))
	if err != nil {
		t.Fatalf("EvaluateDowngrade returned error: %v", err)
	}
	if change.From != 1 || change.To != 0 {
		t.Fatalf("downgrade change = %+v, want one step 1 -> 0", change)
	}
	if level := ladder.CurrentLevel("a1"); level != 0 {
		t.Fatalf("level after downgrade = %d, want 0", level)
	}
}

func TestDowngradeBlockedByRecentCase(t *testing.T) {
	ladder := newModerationTestLadder(t)
	escalateModerationOnce(t, ladder, "a1")
	effective := moderationT0.Add(25 * time.Hour)
	registerModerationCase(t, ladder, "recent", "a1", effective.Add(-time.Minute), effective)
	effectiveModerationCase(t, ladder, "recent", effective)
	change, err := ladder.EvaluateDowngrade("a1", moderationT0.Add(49*time.Hour))
	if err != nil {
		t.Fatalf("EvaluateDowngrade returned error: %v", err)
	}
	if change.To != 1 {
		t.Fatalf("downgrade change = %+v, want level kept at 1", change)
	}
	if level := ladder.CurrentLevel("a1"); level != 1 {
		t.Fatalf("level = %d, want 1", level)
	}
}

func TestWindowUsesEffectiveTimeNotCreatedTime(t *testing.T) {
	ladder := newModerationTestLadder(t)
	registerModerationCase(t, ladder, "c1", "a1", moderationT0.Add(-10*time.Hour), moderationT0)
	effectiveModerationCase(t, ladder, "c1", moderationT0)
	count, err := ladder.WindowCounts("a1", moderationT0)
	if err != nil {
		t.Fatalf("WindowCounts returned error: %v", err)
	}
	if count != 1 {
		t.Fatalf("window count = %d, want 1 counted by effective time", count)
	}
}

func TestSnapshotRestoreKeepsLevelAndCounts(t *testing.T) {
	ladder := newModerationTestLadder(t)
	escalateModerationOnce(t, ladder, "a1")
	before, err := ladder.WindowCounts("a1", moderationT0)
	if err != nil {
		t.Fatalf("WindowCounts returned error: %v", err)
	}
	data, err := ladder.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot returned error: %v", err)
	}
	restored, err := impl.NewModerationEnforcementLadder(impl.LadderConfig{Window: 24 * time.Hour, EscalateThreshold: 3, Cooldown: 6 * time.Hour, MaxLevel: 3})
	if err != nil {
		t.Fatalf("NewModerationEnforcementLadder returned error: %v", err)
	}
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore returned error: %v", err)
	}
	if level := restored.CurrentLevel("a1"); level != 1 {
		t.Fatalf("restored level = %d, want 1", level)
	}
	after, err := restored.WindowCounts("a1", moderationT0)
	if err != nil {
		t.Fatalf("restored WindowCounts returned error: %v", err)
	}
	if after != before {
		t.Fatalf("restored window count = %d, want %d", after, before)
	}
}
