package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-survey-03"
)

func newSurveyCase(t *testing.T) *impl.SurveyInvalidVerdictCase {
	t.Helper()
	c := impl.NewSurveyInvalidVerdictCase()
	rules := []impl.InvalidRule{
		{RuleID: impl.RuleShortDuration, Points: 40},
		{RuleID: impl.RuleStraightLine, Points: 30},
		{RuleID: impl.RuleTrapWrong, Points: 40},
		{RuleID: impl.RuleOpenTooShort, Points: 25},
	}
	if _, err := c.SetRuleSet(1, rules); err != nil {
		t.Fatalf("SetRuleSet failed: %v", err)
	}
	if err := c.SetThreshold(60); err != nil {
		t.Fatalf("SetThreshold failed: %v", err)
	}
	return c
}

func cleanAnswer(answerID string) impl.AnswerSnapshot {
	return impl.AnswerSnapshot{
		AnswerID:      answerID,
		Revision:      1,
		DurationSec:   300,
		StraightLine:  false,
		TrapWrong:     false,
		OpenAnswerLen: 200,
	}
}

func dirtyAnswer(answerID string) impl.AnswerSnapshot {
	return impl.AnswerSnapshot{
		AnswerID:      answerID,
		Revision:      1,
		DurationSec:   30,
		StraightLine:  false,
		TrapWrong:     false,
		OpenAnswerLen: 10,
	}
}

func mustEvaluate(t *testing.T, c *impl.SurveyInvalidVerdictCase, snapshot impl.AnswerSnapshot) impl.Verdict {
	t.Helper()
	verdict, err := c.EvaluateInvalid(snapshot)
	if err != nil {
		t.Fatalf("EvaluateInvalid(%q) failed: %v", snapshot.AnswerID, err)
	}
	return verdict
}

func appealAndReview(t *testing.T, c *impl.SurveyInvalidVerdictCase, overturn bool) (impl.Verdict, impl.Appeal) {
	t.Helper()
	verdict := mustEvaluate(t, c, dirtyAnswer("answer-1"))
	appeal, err := c.FileAppeal(verdict.VerdictID, "评分规则适用有误")
	if err != nil {
		t.Fatalf("FileAppeal failed: %v", err)
	}
	reviewed, err := c.ReviewAppeal(appeal.AppealID, overturn, "复核意见")
	if err != nil {
		t.Fatalf("ReviewAppeal failed: %v", err)
	}
	return reviewed, appeal
}

func TestEvaluateInvalidMarksCleanAnswerValid(t *testing.T) {
	c := newSurveyCase(t)
	verdict := mustEvaluate(t, c, cleanAnswer("answer-1"))
	if verdict.State != impl.VerdictValid {
		t.Fatalf("state = %q, want %q", verdict.State, impl.VerdictValid)
	}
	if verdict.Score != 0 {
		t.Fatalf("score = %d, want 0", verdict.Score)
	}
	if verdict.Version != 1 || verdict.RuleVersion != 1 {
		t.Fatalf("verdict version = %d rule version = %d, want 1 and 1", verdict.Version, verdict.RuleVersion)
	}
}

func TestEvaluateInvalidAccumulatesRuleHits(t *testing.T) {
	c := newSurveyCase(t)
	verdict := mustEvaluate(t, c, dirtyAnswer("answer-1"))
	if verdict.State != impl.VerdictInvalid {
		t.Fatalf("state = %q, want %q", verdict.State, impl.VerdictInvalid)
	}
	if verdict.Score != 65 {
		t.Fatalf("score = %d, want 65", verdict.Score)
	}
	if len(verdict.Hits) != 2 {
		t.Fatalf("hit count = %d, want 2", len(verdict.Hits))
	}
	hitPoints := map[string]int{}
	for _, hit := range verdict.Hits {
		hitPoints[hit.RuleID] = hit.Points
	}
	if hitPoints[impl.RuleShortDuration] != 40 || hitPoints[impl.RuleOpenTooShort] != 25 {
		t.Fatalf("hits = %+v, want short_duration 40 and open_too_short 25", verdict.Hits)
	}
}

func TestEvaluateInvalidBindsSnapshotRevision(t *testing.T) {
	c := newSurveyCase(t)
	verdict := mustEvaluate(t, c, dirtyAnswer("answer-1"))
	revised, err := c.ReviseAnswer("answer-1", 600, false, false, 500)
	if err != nil {
		t.Fatalf("ReviseAnswer failed: %v", err)
	}
	if revised.Revision != 2 {
		t.Fatalf("revised revision = %d, want 2", revised.Revision)
	}
	stored, err := c.GetVerdict(verdict.VerdictID)
	if err != nil {
		t.Fatalf("GetVerdict failed: %v", err)
	}
	if stored.SnapshotRevision != 1 || stored.Score != 65 || stored.State != impl.VerdictInvalid {
		t.Fatalf("stored verdict = %+v, want original snapshot at score 65 invalid", stored)
	}
	second := mustEvaluate(t, c, revised)
	if second.SnapshotRevision != 2 || second.Score != 0 || second.State != impl.VerdictValid {
		t.Fatalf("second verdict = %+v, want revision 2 valid with score 0", second)
	}
}

func TestEvaluateWithoutRulesRejected(t *testing.T) {
	c := impl.NewSurveyInvalidVerdictCase()
	if _, err := c.EvaluateInvalid(cleanAnswer("answer-1")); !errors.Is(err, impl.ErrRulesNotConfigured) {
		t.Fatalf("evaluate without rules error = %v, want ErrRulesNotConfigured", err)
	}
	if err := c.SetThreshold(0); !errors.Is(err, impl.ErrInvalidThreshold) {
		t.Fatalf("zero threshold error = %v, want ErrInvalidThreshold", err)
	}
	if _, err := c.SetRuleSet(1, []impl.InvalidRule{{RuleID: impl.RuleShortDuration, Points: 10}}); err != nil {
		t.Fatalf("SetRuleSet failed: %v", err)
	}
	if _, err := c.EvaluateInvalid(cleanAnswer("answer-1")); !errors.Is(err, impl.ErrRulesNotConfigured) {
		t.Fatalf("evaluate without threshold error = %v, want ErrRulesNotConfigured", err)
	}
}

func TestSetRuleSetValidatesVersionAndRules(t *testing.T) {
	c := impl.NewSurveyInvalidVerdictCase()
	rs, err := c.SetRuleSet(7, []impl.InvalidRule{
		{RuleID: impl.RuleShortDuration, Points: 40},
		{RuleID: impl.RuleOpenTooShort, Points: 25},
	})
	if err != nil {
		t.Fatalf("SetRuleSet failed: %v", err)
	}
	if rs.Version != 7 {
		t.Fatalf("rule set version = %d, want 7", rs.Version)
	}
	if got := c.GetRuleSet(); got.Version != 7 || len(got.Rules) != 2 {
		t.Fatalf("stored rule set = %+v, want version 7 with two rules", got)
	}
	if _, err := c.SetRuleSet(0, []impl.InvalidRule{{RuleID: impl.RuleShortDuration, Points: 1}}); !errors.Is(err, impl.ErrInvalidRuleSet) {
		t.Fatalf("zero version error = %v, want ErrInvalidRuleSet", err)
	}
	if _, err := c.SetRuleSet(1, []impl.InvalidRule{{RuleID: "mystery", Points: 1}}); !errors.Is(err, impl.ErrInvalidRuleSet) {
		t.Fatalf("unknown rule error = %v, want ErrInvalidRuleSet", err)
	}
	if _, err := c.SetRuleSet(1, []impl.InvalidRule{{RuleID: impl.RuleShortDuration, Points: 0}}); !errors.Is(err, impl.ErrInvalidRuleSet) {
		t.Fatalf("zero points error = %v, want ErrInvalidRuleSet", err)
	}
}

func TestFileAppealRequiresInvalidVerdict(t *testing.T) {
	c := newSurveyCase(t)
	verdict := mustEvaluate(t, c, cleanAnswer("answer-1"))
	if _, err := c.FileAppeal(verdict.VerdictID, "想再评一次"); !errors.Is(err, impl.ErrVerdictNotAppealable) {
		t.Fatalf("appeal on valid verdict error = %v, want ErrVerdictNotAppealable", err)
	}
	if _, ok := c.AppealOf(verdict.VerdictID); ok {
		t.Fatalf("valid verdict has an appeal, want none")
	}
}

func TestSecondAppealForSameVerdictVersionRejected(t *testing.T) {
	c := newSurveyCase(t)
	verdict := mustEvaluate(t, c, dirtyAnswer("answer-1"))
	first, err := c.FileAppeal(verdict.VerdictID, "时长统计有误")
	if err != nil {
		t.Fatalf("first appeal failed: %v", err)
	}
	if first.State != "filed" {
		t.Fatalf("appeal state = %q, want filed", first.State)
	}
	if _, err := c.FileAppeal(verdict.VerdictID, "再补一条理由"); !errors.Is(err, impl.ErrAppealExists) {
		t.Fatalf("second appeal error = %v, want ErrAppealExists", err)
	}
	stored, err := c.GetVerdict(verdict.VerdictID)
	if err != nil {
		t.Fatalf("GetVerdict failed: %v", err)
	}
	if stored.State != impl.VerdictAppealing {
		t.Fatalf("verdict state = %q, want appealing", stored.State)
	}
}

func TestReviewAppealUpholdWritesConclusion(t *testing.T) {
	c := newSurveyCase(t)
	reviewed, _ := appealAndReview(t, c, false)
	if reviewed.State != impl.VerdictUpheld || reviewed.Version != 1 {
		t.Fatalf("reviewed verdict = %+v, want upheld at version 1", reviewed)
	}
	if reviewed.Conclusion == "" {
		t.Fatalf("upheld verdict has empty conclusion")
	}
	if got := c.StatsCount("answer-1"); got != 0 {
		t.Fatalf("stats count = %d, want 0", got)
	}
	history := c.GetVerdictHistory(reviewed.VerdictID)
	if len(history) != 2 {
		t.Fatalf("history length = %d, want 2", len(history))
	}
	conclusions := 0
	for _, entry := range history {
		if entry.Kind == impl.HistoryConclusion {
			conclusions++
			if entry.State != impl.VerdictUpheld {
				t.Fatalf("conclusion entry = %+v, want upheld", entry)
			}
		}
	}
	if conclusions != 1 {
		t.Fatalf("history = %+v, want exactly one conclusion", history)
	}
}

func TestReviewAppealOverturnCreatesNewVersion(t *testing.T) {
	c := newSurveyCase(t)
	reviewed, appeal := appealAndReview(t, c, true)
	if reviewed.State != impl.VerdictOverturned || reviewed.Version != 2 {
		t.Fatalf("reviewed verdict = %+v, want overturned at version 2", reviewed)
	}
	current, err := c.GetVerdict(reviewed.VerdictID)
	if err != nil {
		t.Fatalf("GetVerdict failed: %v", err)
	}
	if current.Version != 2 || current.State != impl.VerdictOverturned {
		t.Fatalf("current verdict = %+v, want version 2 overturned", current)
	}
	history := c.GetVerdictHistory(reviewed.VerdictID)
	if len(history) != 2 {
		t.Fatalf("history length = %d, want 2", len(history))
	}
	if history[0].Version != 1 || history[0].State != impl.VerdictInvalid || history[0].Score != 65 || history[0].RuleVersion != 1 {
		t.Fatalf("original history entry = %+v, want invalid version 1 with score 65", history[0])
	}
	storedAppeal, ok := c.AppealOf(reviewed.VerdictID)
	if !ok || storedAppeal.State != "decided" || storedAppeal.Outcome != "overturned" {
		t.Fatalf("appeal after review = %+v ok=%v, want decided overturned", storedAppeal, ok)
	}
	if appeal.VerdictVersion != 1 {
		t.Fatalf("appeal verdict version = %d, want 1", appeal.VerdictVersion)
	}
}

func TestRestoreToStatsAfterOverturn(t *testing.T) {
	c := newSurveyCase(t)
	reviewed, _ := appealAndReview(t, c, true)
	result, err := c.RestoreToStats(reviewed.VerdictID)
	if err != nil {
		t.Fatalf("RestoreToStats failed: %v", err)
	}
	if !result.Restored {
		t.Fatalf("restore result = %+v, want restored", result)
	}
	if result.StatsCount != 1 || result.AnswerID != "answer-1" {
		t.Fatalf("restore result = %+v, want one answer restored", result)
	}
	if got := c.StatsCount("answer-1"); got != 1 {
		t.Fatalf("stats count = %d, want 1", got)
	}
	if _, err := c.RestoreToStats(reviewed.VerdictID); !errors.Is(err, impl.ErrAlreadyRestored) {
		t.Fatalf("second restore error = %v, want ErrAlreadyRestored", err)
	}
	if got := c.StatsCount("answer-1"); got != 1 {
		t.Fatalf("stats count after second restore = %d, want 1", got)
	}
}

func TestRestoreToStatsRequiresOverturn(t *testing.T) {
	c := newSurveyCase(t)
	verdict := mustEvaluate(t, c, dirtyAnswer("answer-1"))
	if _, err := c.RestoreToStats(verdict.VerdictID); !errors.Is(err, impl.ErrVerdictNotOverturned) {
		t.Fatalf("restore on invalid verdict error = %v, want ErrVerdictNotOverturned", err)
	}
	if _, err := c.FileAppeal(verdict.VerdictID, "时长统计有误"); err != nil {
		t.Fatalf("FileAppeal failed: %v", err)
	}
	if _, err := c.RestoreToStats(verdict.VerdictID); !errors.Is(err, impl.ErrVerdictNotOverturned) {
		t.Fatalf("restore during appeal error = %v, want ErrVerdictNotOverturned", err)
	}
}

func TestGetVerdictAndAppealNotFound(t *testing.T) {
	c := newSurveyCase(t)
	if _, err := c.GetVerdict("verdict-missing"); !errors.Is(err, impl.ErrVerdictNotFound) {
		t.Fatalf("missing verdict error = %v, want ErrVerdictNotFound", err)
	}
	if _, err := c.ReviewAppeal("appeal-missing", true, ""); !errors.Is(err, impl.ErrAppealNotFound) {
		t.Fatalf("missing appeal error = %v, want ErrAppealNotFound", err)
	}
}

func TestListVerdictsGroupsByAnswer(t *testing.T) {
	c := newSurveyCase(t)
	first := mustEvaluate(t, c, dirtyAnswer("answer-1"))
	second := mustEvaluate(t, c, dirtyAnswer("answer-2"))
	if got := c.ListVerdicts("answer-1"); len(got) != 1 || got[0].VerdictID != first.VerdictID {
		t.Fatalf("answer-1 verdicts = %+v, want only %q", got, first.VerdictID)
	}
	if got := c.ListVerdicts("answer-2"); len(got) != 1 || got[0].VerdictID != second.VerdictID {
		t.Fatalf("answer-2 verdicts = %+v, want only %q", got, second.VerdictID)
	}
	if got := c.ListVerdicts("answer-unknown"); len(got) != 0 {
		t.Fatalf("unknown answer verdicts = %+v, want none", got)
	}
}

func TestExplainRuleReturnsHitOrErrRuleNotHit(t *testing.T) {
	c := newSurveyCase(t)
	verdict := mustEvaluate(t, c, dirtyAnswer("answer-1"))
	hit, err := c.ExplainRule(verdict.VerdictID, impl.RuleShortDuration)
	if err != nil {
		t.Fatalf("ExplainRule failed: %v", err)
	}
	if hit.Points != 40 || hit.Detail == "" {
		t.Fatalf("hit = %+v, want 40 points with detail", hit)
	}
	if _, err := c.ExplainRule(verdict.VerdictID, impl.RuleStraightLine); !errors.Is(err, impl.ErrRuleNotHit) {
		t.Fatalf("unhit rule error = %v, want ErrRuleNotHit", err)
	}
}

func TestSnapshotRestoreKeepsVerdictState(t *testing.T) {
	c := newSurveyCase(t)
	reviewed, _ := appealAndReview(t, c, true)
	if _, err := c.RestoreToStats(reviewed.VerdictID); err != nil {
		t.Fatalf("RestoreToStats failed: %v", err)
	}
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewSurveyInvalidVerdictCase()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	current, err := restored.GetVerdict(reviewed.VerdictID)
	if err != nil {
		t.Fatalf("GetVerdict after restore failed: %v", err)
	}
	if current.Version != 2 || current.State != impl.VerdictOverturned {
		t.Fatalf("restored verdict = %+v, want version 2 overturned", current)
	}
	if got := restored.StatsCount("answer-1"); got != 1 {
		t.Fatalf("restored stats count = %d, want 1", got)
	}
	if got := restored.GetRuleSet(); got.Version != 1 {
		t.Fatalf("restored rule version = %d, want 1", got.Version)
	}
	if err := restored.Restore([]byte("not a snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad snapshot error = %v, want ErrBadSnapshot", err)
	}
}
