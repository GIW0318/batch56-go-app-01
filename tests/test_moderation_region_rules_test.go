package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-moderation-06"
)

func mustRegisterPack(t *testing.T, m *impl.ModerationRegionRules, pack impl.RulePack) {
	t.Helper()
	if err := m.RegisterRulePack(pack); err != nil {
		t.Fatalf("RegisterRulePack(%s v%d): %v", pack.ID, pack.Version, err)
	}
}

func findPack(packs []impl.RulePack, id string) (impl.RulePack, bool) {
	for _, pack := range packs {
		if pack.ID == id {
			return pack, true
		}
	}
	return impl.RulePack{}, false
}

func TestRegisterRulePackRejectsDuplicateVersion(t *testing.T) {
	m := impl.NewModerationRegionRules()
	pack := impl.RulePack{ID: "cn-pack", Regions: []string{"cn"}, Severity: 3, Priority: 1, Version: 1}
	mustRegisterPack(t, m, pack)
	if err := m.RegisterRulePack(pack); !errors.Is(err, impl.ErrRulePackExists) {
		t.Fatalf("want ErrRulePackExists, got %v", err)
	}
}

func TestRegisterRulePackRejectsInvalidSeverity(t *testing.T) {
	m := impl.NewModerationRegionRules()
	err := m.RegisterRulePack(impl.RulePack{ID: "cn-pack", Regions: []string{"cn"}, Severity: 0, Priority: 1, Version: 1})
	if !errors.Is(err, impl.ErrInvalidRulePack) {
		t.Fatalf("want ErrInvalidRulePack, got %v", err)
	}
}

func TestMatchRegionsReturnsLatestVersion(t *testing.T) {
	m := impl.NewModerationRegionRules()
	mustRegisterPack(t, m, impl.RulePack{ID: "cn-pack", Regions: []string{"cn"}, Severity: 2, Priority: 1, Version: 1})
	mustRegisterPack(t, m, impl.RulePack{ID: "cn-pack", Regions: []string{"cn"}, Severity: 3, Priority: 1, Version: 2})
	mustRegisterPack(t, m, impl.RulePack{ID: "us-pack", Regions: []string{"us"}, Severity: 4, Priority: 1, Version: 1})
	matched := m.MatchRegions([]string{"cn", "us"})
	if len(matched) != 2 {
		t.Fatalf("matched packs = %d, want 2", len(matched))
	}
	cn, ok := findPack(matched, "cn-pack")
	if !ok {
		t.Fatalf("cn-pack missing from matches")
	}
	if cn.Version != 2 {
		t.Fatalf("cn-pack version = %d, want 2", cn.Version)
	}
}

func TestMatchRegionsIgnoresRetired(t *testing.T) {
	m := impl.NewModerationRegionRules()
	mustRegisterPack(t, m, impl.RulePack{ID: "cn-pack", Regions: []string{"cn"}, Severity: 2, Priority: 1, Version: 1})
	mustRegisterPack(t, m, impl.RulePack{ID: "cn-pack", Regions: []string{"cn"}, Severity: 4, Priority: 1, Version: 2})
	if err := m.RetireRulePack("cn-pack", 2); err != nil {
		t.Fatalf("RetireRulePack: %v", err)
	}
	matched := m.MatchRegions([]string{"cn"})
	if len(matched) != 1 {
		t.Fatalf("matched packs = %d, want 1", len(matched))
	}
	if matched[0].Version != 1 {
		t.Fatalf("matched version = %d, want 1", matched[0].Version)
	}
}

func TestArbitratePicksStrictestSeverity(t *testing.T) {
	m := impl.NewModerationRegionRules()
	verdict, err := m.Arbitrate([]impl.RulePack{
		{ID: "lenient", Regions: []string{"cn"}, Severity: 2, Priority: 1, Version: 1},
		{ID: "strict", Regions: []string{"cn"}, Severity: 5, Priority: 1, Version: 1},
	})
	if err != nil {
		t.Fatalf("Arbitrate: %v", err)
	}
	if verdict.PackID != "strict" || verdict.Severity != 5 {
		t.Fatalf("verdict = %+v, want strict pack with severity 5", verdict)
	}
}

func TestArbitrateTieBreaksByPriority(t *testing.T) {
	m := impl.NewModerationRegionRules()
	verdict, err := m.Arbitrate([]impl.RulePack{
		{ID: "low-priority", Regions: []string{"cn"}, Severity: 3, Priority: 5, Version: 1},
		{ID: "high-priority", Regions: []string{"cn"}, Severity: 3, Priority: 1, Version: 1},
	})
	if err != nil {
		t.Fatalf("Arbitrate: %v", err)
	}
	if verdict.PackID != "high-priority" {
		t.Fatalf("verdict = %+v, want high-priority pack", verdict)
	}
}

func TestArbitrateTieBreaksByHigherVersion(t *testing.T) {
	m := impl.NewModerationRegionRules()
	verdict, err := m.Arbitrate([]impl.RulePack{
		{ID: "old", Regions: []string{"cn"}, Severity: 3, Priority: 1, Version: 1},
		{ID: "new", Regions: []string{"cn"}, Severity: 3, Priority: 1, Version: 2},
	})
	if err != nil {
		t.Fatalf("Arbitrate: %v", err)
	}
	if verdict.PackID != "new" || verdict.PackVersion != 2 {
		t.Fatalf("verdict = %+v, want new pack version 2", verdict)
	}
}

func TestPrecedenceOrdersSeverityPriorityVersion(t *testing.T) {
	m := impl.NewModerationRegionRules()
	base := impl.RulePack{ID: "base", Regions: []string{"cn"}, Severity: 3, Priority: 2, Version: 1}
	if got := m.Precedence(impl.RulePack{ID: "strict", Regions: []string{"cn"}, Severity: 4, Priority: 2, Version: 1}, base); got <= 0 {
		t.Fatalf("higher severity precedence = %d, want positive", got)
	}
	if got := m.Precedence(impl.RulePack{ID: "urgent", Regions: []string{"cn"}, Severity: 3, Priority: 1, Version: 1}, base); got <= 0 {
		t.Fatalf("lower priority number precedence = %d, want positive", got)
	}
	if got := m.Precedence(base, impl.RulePack{ID: "base", Regions: []string{"cn"}, Severity: 3, Priority: 2, Version: 2}); got >= 0 {
		t.Fatalf("older version precedence = %d, want negative", got)
	}
}

func TestPinRulesSnapshotsCurrentVersions(t *testing.T) {
	m := impl.NewModerationRegionRules()
	if err := m.RegisterContent("content-1", []string{"cn"}); err != nil {
		t.Fatalf("RegisterContent: %v", err)
	}
	mustRegisterPack(t, m, impl.RulePack{ID: "cn-pack", Regions: []string{"cn"}, Severity: 2, Priority: 1, Version: 1})
	pinned, err := m.PinRules("report-1", "content-1")
	if err != nil {
		t.Fatalf("PinRules: %v", err)
	}
	if len(pinned) != 1 || pinned[0].Version != 1 || pinned[0].Severity != 2 {
		t.Fatalf("pinned = %+v, want cn-pack version 1 severity 2", pinned)
	}
	mustRegisterPack(t, m, impl.RulePack{ID: "cn-pack", Regions: []string{"cn"}, Severity: 5, Priority: 1, Version: 2})
	rules := m.CaseRules("report-1")
	if len(rules) != 1 || rules[0].Version != 1 {
		t.Fatalf("case rules = %+v, want the pinned version 1", rules)
	}
}

func TestDecideUsesPinnedVersionAfterUpdate(t *testing.T) {
	m := impl.NewModerationRegionRules()
	if err := m.RegisterContent("content-1", []string{"cn"}); err != nil {
		t.Fatalf("RegisterContent: %v", err)
	}
	mustRegisterPack(t, m, impl.RulePack{ID: "cn-pack", Regions: []string{"cn"}, Severity: 2, Priority: 1, Version: 1})
	if _, err := m.PinRules("report-1", "content-1"); err != nil {
		t.Fatalf("PinRules: %v", err)
	}
	mustRegisterPack(t, m, impl.RulePack{ID: "cn-pack", Regions: []string{"cn"}, Severity: 5, Priority: 1, Version: 2})
	verdict, err := m.Decide("report-1")
	if err != nil {
		t.Fatalf("Decide: %v", err)
	}
	if verdict.PackVersion != 1 || verdict.Severity != 2 {
		t.Fatalf("verdict = %+v, want the pinned version 1 severity 2", verdict)
	}
}

func TestChangeRegionsDoesNotAffectClosedCase(t *testing.T) {
	m := impl.NewModerationRegionRules()
	if err := m.RegisterContent("content-1", []string{"cn"}); err != nil {
		t.Fatalf("RegisterContent: %v", err)
	}
	mustRegisterPack(t, m, impl.RulePack{ID: "cn-pack", Regions: []string{"cn"}, Severity: 2, Priority: 1, Version: 1})
	mustRegisterPack(t, m, impl.RulePack{ID: "us-pack", Regions: []string{"us"}, Severity: 5, Priority: 1, Version: 1})
	if _, err := m.PinRules("report-1", "content-1"); err != nil {
		t.Fatalf("PinRules: %v", err)
	}
	if _, err := m.Decide("report-1"); err != nil {
		t.Fatalf("Decide: %v", err)
	}
	if err := m.ChangeRegions("content-1", []string{"cn", "us"}); err != nil {
		t.Fatalf("ChangeRegions: %v", err)
	}
	rules := m.CaseRules("report-1")
	if len(rules) != 1 || rules[0].PackID != "cn-pack" {
		t.Fatalf("case rules after region change = %+v, want only cn-pack", rules)
	}
}

func TestChangeRegionsAffectsLaterReports(t *testing.T) {
	m := impl.NewModerationRegionRules()
	if err := m.RegisterContent("content-1", []string{"cn"}); err != nil {
		t.Fatalf("RegisterContent: %v", err)
	}
	mustRegisterPack(t, m, impl.RulePack{ID: "cn-pack", Regions: []string{"cn"}, Severity: 2, Priority: 1, Version: 1})
	mustRegisterPack(t, m, impl.RulePack{ID: "us-pack", Regions: []string{"us"}, Severity: 5, Priority: 1, Version: 1})
	if err := m.ChangeRegions("content-1", []string{"cn", "us"}); err != nil {
		t.Fatalf("ChangeRegions: %v", err)
	}
	pinned, err := m.PinRules("report-2", "content-1")
	if err != nil {
		t.Fatalf("PinRules(report-2): %v", err)
	}
	if len(pinned) != 2 {
		t.Fatalf("pinned rules = %d, want 2", len(pinned))
	}
	verdict, err := m.Decide("report-2")
	if err != nil {
		t.Fatalf("Decide(report-2): %v", err)
	}
	if verdict.PackID != "us-pack" || verdict.Severity != 5 {
		t.Fatalf("verdict = %+v, want us-pack severity 5", verdict)
	}
}

func TestDecideRejectsUnknownReport(t *testing.T) {
	m := impl.NewModerationRegionRules()
	if _, err := m.Decide("missing"); !errors.Is(err, impl.ErrReportNotFound) {
		t.Fatalf("want ErrReportNotFound, got %v", err)
	}
}

func TestDecideIsSinglePerReport(t *testing.T) {
	m := impl.NewModerationRegionRules()
	if err := m.RegisterContent("content-1", []string{"cn"}); err != nil {
		t.Fatalf("RegisterContent: %v", err)
	}
	mustRegisterPack(t, m, impl.RulePack{ID: "cn-pack", Regions: []string{"cn"}, Severity: 2, Priority: 1, Version: 1})
	if _, err := m.PinRules("report-1", "content-1"); err != nil {
		t.Fatalf("PinRules: %v", err)
	}
	if _, err := m.Decide("report-1"); err != nil {
		t.Fatalf("Decide(first): %v", err)
	}
	if _, err := m.Decide("report-1"); !errors.Is(err, impl.ErrReportDecided) {
		t.Fatalf("want ErrReportDecided, got %v", err)
	}
}

func TestSnapshotRestorePreservesPinnedRules(t *testing.T) {
	m := impl.NewModerationRegionRules()
	if err := m.RegisterContent("content-1", []string{"cn"}); err != nil {
		t.Fatalf("RegisterContent: %v", err)
	}
	mustRegisterPack(t, m, impl.RulePack{ID: "cn-pack", Regions: []string{"cn"}, Severity: 2, Priority: 2, Version: 1})
	if _, err := m.PinRules("report-1", "content-1"); err != nil {
		t.Fatalf("PinRules: %v", err)
	}
	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(data) == 0 {
		t.Fatalf("Snapshot returned no data")
	}
	restored := impl.NewModerationRegionRules()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	rules := restored.CaseRules("report-1")
	if len(rules) != 1 || rules[0].PackID != "cn-pack" || rules[0].Version != 1 {
		t.Fatalf("restored case rules = %+v, want the pinned cn-pack version 1", rules)
	}
}
