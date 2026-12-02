package task

import (
	"errors"
	"math"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-survey-07"
)

const scoreEpsilon = 1e-9

func newRegistry(t *testing.T) *impl.SurveyStatsSnapshotRegistry {
	t.Helper()
	reg := impl.NewSurveyStatsSnapshotRegistry()
	if reg == nil {
		t.Fatalf("NewSurveyStatsSnapshotRegistry returned nil")
	}
	return reg
}

func weightV1() []impl.QuestionWeight {
	return []impl.QuestionWeight{
		{QuestionID: "q1", Weight: 1},
		{QuestionID: "q2", Weight: 3},
	}
}

func weightV2() []impl.QuestionWeight {
	return []impl.QuestionWeight{
		{QuestionID: "q2", Weight: 1},
		{QuestionID: "q3", Weight: 2},
	}
}

func mustWeightVersion(t *testing.T, reg *impl.SurveyStatsSnapshotRegistry, version string, weights []impl.QuestionWeight) {
	t.Helper()
	if err := reg.RegisterWeightVersion(version, weights); err != nil {
		t.Fatalf("RegisterWeightVersion(%q) failed: %v", version, err)
	}
}

func mustResponse(t *testing.T, reg *impl.SurveyStatsSnapshotRegistry, seq int64, respondent, question string, score float64) {
	t.Helper()
	if err := reg.RecordResponse(seq, respondent, question, score); err != nil {
		t.Fatalf("RecordResponse(seq=%d, %q, %q, %v) failed: %v", seq, respondent, question, score, err)
	}
}

func mustSnapshot(t *testing.T, reg *impl.SurveyStatsSnapshotRegistry, watermark int64, weightVersion, voidRule string) impl.Snapshot {
	t.Helper()
	snap, err := reg.TakeSnapshot(watermark, weightVersion, voidRule)
	if err != nil {
		t.Fatalf("TakeSnapshot(watermark=%d, %q, %q) failed: %v", watermark, weightVersion, voidRule, err)
	}
	return snap
}

func seededRegistry(t *testing.T) *impl.SurveyStatsSnapshotRegistry {
	t.Helper()
	reg := newRegistry(t)
	mustWeightVersion(t, reg, "w1", weightV1())
	mustResponse(t, reg, 1, "r1", "q1", 80)
	mustResponse(t, reg, 2, "r2", "q1", 90)
	mustResponse(t, reg, 3, "r3", "q2", 60)
	mustResponse(t, reg, 4, "r4", "q2", 0)
	return reg
}

func questionOf(t *testing.T, result impl.StatsResult, questionID string) impl.QuestionStat {
	t.Helper()
	for _, stat := range result.Questions {
		if stat.QuestionID == questionID {
			return stat
		}
	}
	t.Fatalf("question %q missing from result %+v", questionID, result)
	return impl.QuestionStat{}
}

func sameScore(got, want float64) bool {
	return math.Abs(got-want) < scoreEpsilon
}

func TestNewRegistryStartsEmpty(t *testing.T) {
	reg := newRegistry(t)
	mustWeightVersion(t, reg, "w1", weightV1())
	if got := reg.SnapshotCount(); got != 0 {
		t.Fatalf("SnapshotCount = %d, want 0", got)
	}
	if got := len(reg.ListSnapshots()); got != 0 {
		t.Fatalf("len(ListSnapshots) = %d, want 0", got)
	}
	if _, ok := reg.GetSnapshot("snap-1"); ok {
		t.Fatalf("GetSnapshot(\"snap-1\") reported an unknown snapshot as present")
	}
}

func TestTakeSnapshotRequiresRegisteredWeightVersion(t *testing.T) {
	reg := newRegistry(t)
	mustWeightVersion(t, reg, "w1", weightV1())
	if _, err := reg.TakeSnapshot(10, "w9", impl.VoidRuleKeepAll); !errors.Is(err, impl.ErrUnknownWeightVersion) {
		t.Fatalf("TakeSnapshot with unknown weight version error = %v, want ErrUnknownWeightVersion", err)
	}
}

func TestTakeSnapshotRejectsInvalidWatermarkAndVoidRule(t *testing.T) {
	reg := newRegistry(t)
	mustWeightVersion(t, reg, "w1", weightV1())
	if _, err := reg.TakeSnapshot(-1, "w1", impl.VoidRuleKeepAll); !errors.Is(err, impl.ErrInvalidWatermark) {
		t.Fatalf("negative watermark error = %v, want ErrInvalidWatermark", err)
	}
	if _, err := reg.TakeSnapshot(10, "w1", "guess"); !errors.Is(err, impl.ErrUnknownVoidRule) {
		t.Fatalf("unknown void rule error = %v, want ErrUnknownVoidRule", err)
	}
}

func TestTakeSnapshotWithSameCaliberReusesSnapshot(t *testing.T) {
	reg := newRegistry(t)
	mustWeightVersion(t, reg, "w1", weightV1())
	first := mustSnapshot(t, reg, 10, "w1", impl.VoidRuleKeepAll)
	second := mustSnapshot(t, reg, 10, "w1", impl.VoidRuleKeepAll)
	if second.ID != first.ID {
		t.Fatalf("second snapshot id = %q, want reuse of %q", second.ID, first.ID)
	}
	if got := reg.SnapshotCount(); got != 1 {
		t.Fatalf("SnapshotCount = %d, want 1", got)
	}
}

func TestNewCaliberSupersedesPublishedSnapshot(t *testing.T) {
	reg := newRegistry(t)
	mustWeightVersion(t, reg, "w1", weightV1())
	mustWeightVersion(t, reg, "w2", weightV2())
	first := mustSnapshot(t, reg, 10, "w1", impl.VoidRuleKeepAll)
	if _, err := reg.ComputeStats(first.ID); err != nil {
		t.Fatalf("ComputeStats(%q) failed: %v", first.ID, err)
	}
	second := mustSnapshot(t, reg, 10, "w2", impl.VoidRuleKeepAll)
	if second.ID == first.ID {
		t.Fatalf("caliber change reused snapshot id %q", first.ID)
	}
	if got := reg.SnapshotCount(); got != 2 {
		t.Fatalf("SnapshotCount = %d, want 2", got)
	}
	old, ok := reg.GetSnapshot(first.ID)
	if !ok {
		t.Fatalf("superseded snapshot %q disappeared", first.ID)
	}
	if old.Status != impl.SnapshotSuperseded {
		t.Fatalf("old snapshot status = %q, want %q", old.Status, impl.SnapshotSuperseded)
	}
}

func TestComputeStatsAggregatesValidResponses(t *testing.T) {
	reg := seededRegistry(t)
	snap := mustSnapshot(t, reg, 4, "w1", impl.VoidRuleKeepAll)
	result, err := reg.ComputeStats(snap.ID)
	if err != nil {
		t.Fatalf("ComputeStats(%q) failed: %v", snap.ID, err)
	}
	if result.SnapshotID != snap.ID || result.QuestionCount != 2 || result.ResponseCount != 4 {
		t.Fatalf("result header = %+v, want snapshot %q with 2 questions and 4 responses", result, snap.ID)
	}
	q1 := questionOf(t, result, "q1")
	if q1.ValidCount != 2 || !sameScore(q1.Score, 85) || !sameScore(q1.Weight, 1) {
		t.Fatalf("q1 stat = %+v, want count 2 score 85 weight 1", q1)
	}
	q2 := questionOf(t, result, "q2")
	if q2.ValidCount != 2 || !sameScore(q2.Score, 30) || !sameScore(q2.Weight, 3) {
		t.Fatalf("q2 stat = %+v, want count 2 score 30 weight 3", q2)
	}
	if !sameScore(result.Total, 43.75) {
		t.Fatalf("total = %v, want 43.75", result.Total)
	}
}

func TestComputeStatsAppliesVoidRuleVersion(t *testing.T) {
	reg := seededRegistry(t)
	snap := mustSnapshot(t, reg, 4, "w1", impl.VoidRuleDropNonPositive)
	result, err := reg.ComputeStats(snap.ID)
	if err != nil {
		t.Fatalf("ComputeStats(%q) failed: %v", snap.ID, err)
	}
	if result.ResponseCount != 3 {
		t.Fatalf("ResponseCount = %d, want 3 after the non-positive answer was voided", result.ResponseCount)
	}
	q2 := questionOf(t, result, "q2")
	if q2.ValidCount != 1 || !sameScore(q2.Score, 60) {
		t.Fatalf("q2 stat = %+v, want count 1 score 60", q2)
	}
	if !sameScore(result.Total, 66.25) {
		t.Fatalf("total = %v, want 66.25", result.Total)
	}
}

func TestComputeStatsHonorsWatermark(t *testing.T) {
	reg := seededRegistry(t)
	snap := mustSnapshot(t, reg, 2, "w1", impl.VoidRuleKeepAll)
	result, err := reg.ComputeStats(snap.ID)
	if err != nil {
		t.Fatalf("ComputeStats(%q) failed: %v", snap.ID, err)
	}
	if result.ResponseCount != 2 {
		t.Fatalf("ResponseCount = %d, want only the 2 responses below the watermark", result.ResponseCount)
	}
	q2 := questionOf(t, result, "q2")
	if q2.ValidCount != 0 || !sameScore(q2.Score, 0) {
		t.Fatalf("q2 stat = %+v, want empty stat above the watermark", q2)
	}
	if !sameScore(result.Total, 85) {
		t.Fatalf("total = %v, want 85 from q1 alone", result.Total)
	}
}

func TestComputeStatsIsStableAcrossRepeats(t *testing.T) {
	reg := seededRegistry(t)
	snap := mustSnapshot(t, reg, 4, "w1", impl.VoidRuleKeepAll)
	first, err := reg.ComputeStats(snap.ID)
	if err != nil {
		t.Fatalf("first ComputeStats failed: %v", err)
	}
	second, err := reg.ComputeStats(snap.ID)
	if err != nil {
		t.Fatalf("second ComputeStats failed: %v", err)
	}
	if len(second.Questions) != len(first.Questions) {
		t.Fatalf("question count = %d on repeat, want %d", len(second.Questions), len(first.Questions))
	}
	for i := range first.Questions {
		if second.Questions[i] != first.Questions[i] {
			t.Fatalf("question %d = %+v on repeat, want %+v", i, second.Questions[i], first.Questions[i])
		}
	}
	if !sameScore(second.Total, first.Total) || second.ResponseCount != first.ResponseCount {
		t.Fatalf("repeat result = %+v, want %+v", second, first)
	}
}

func TestReproduceMatchesComputedStats(t *testing.T) {
	reg := seededRegistry(t)
	snap := mustSnapshot(t, reg, 4, "w1", impl.VoidRuleKeepAll)
	computed, err := reg.ComputeStats(snap.ID)
	if err != nil {
		t.Fatalf("ComputeStats failed: %v", err)
	}
	reproduced, err := reg.Reproduce(snap.ID)
	if err != nil {
		t.Fatalf("Reproduce failed: %v", err)
	}
	if reproduced.SnapshotID != snap.ID || reproduced.ResponseCount != computed.ResponseCount {
		t.Fatalf("reproduced = %+v, want %+v", reproduced, computed)
	}
	for i := range computed.Questions {
		if reproduced.Questions[i] != computed.Questions[i] {
			t.Fatalf("reproduced question %d = %+v, want %+v", i, reproduced.Questions[i], computed.Questions[i])
		}
	}
}

func TestExportCarriesSnapshotID(t *testing.T) {
	reg := seededRegistry(t)
	snap := mustSnapshot(t, reg, 4, "w1", impl.VoidRuleKeepAll)
	bundle, err := reg.ExportWithSnapshot(snap.ID)
	if err != nil {
		t.Fatalf("ExportWithSnapshot failed: %v", err)
	}
	if bundle.SnapshotID != snap.ID {
		t.Fatalf("bundle snapshot id = %q, want %q", bundle.SnapshotID, snap.ID)
	}
	if len(bundle.Numbers) != 3 {
		t.Fatalf("exported numbers = %d, want 3: %+v", len(bundle.Numbers), bundle.Numbers)
	}
	seen := map[string]bool{}
	for _, number := range bundle.Numbers {
		if number.SnapshotID != snap.ID {
			t.Fatalf("number %+v does not carry snapshot %q", number, snap.ID)
		}
		seen[number.Name] = true
	}
	for _, name := range []string{"q1", "q2", "total"} {
		if !seen[name] {
			t.Fatalf("exported numbers %+v missing %q", bundle.Numbers, name)
		}
	}
	if _, err := reg.ExportWithSnapshot("snap-404"); !errors.Is(err, impl.ErrSnapshotNotFound) {
		t.Fatalf("export of unknown snapshot error = %v, want ErrSnapshotNotFound", err)
	}
}

func TestCompareSnapshotsReportsThreeKinds(t *testing.T) {
	reg := seededRegistry(t)
	mustWeightVersion(t, reg, "w2", weightV2())
	from := mustSnapshot(t, reg, 2, "w1", impl.VoidRuleKeepAll)
	to := mustSnapshot(t, reg, 4, "w2", impl.VoidRuleDropNonPositive)
	diff, err := reg.CompareSnapshots(from.ID, to.ID)
	if err != nil {
		t.Fatalf("CompareSnapshots failed: %v", err)
	}
	if diff.FromID != from.ID || diff.ToID != to.ID {
		t.Fatalf("diff header = %+v, want %q to %q", diff, from.ID, to.ID)
	}
	if len(diff.Entered) != 1 || diff.Entered[0] != "q3" {
		t.Fatalf("entered = %v, want [q3]", diff.Entered)
	}
	if len(diff.Exited) != 1 || diff.Exited[0] != "q1" {
		t.Fatalf("exited = %v, want [q1]", diff.Exited)
	}
	if len(diff.Changed) != 1 {
		t.Fatalf("changed = %+v, want a single q2 delta", diff.Changed)
	}
	delta := diff.Changed[0]
	if delta.QuestionID != "q2" || delta.FromCount != 0 || delta.ToCount != 1 || !sameScore(delta.ToScore, 60) {
		t.Fatalf("changed delta = %+v, want q2 from count 0 to count 1 score 60", delta)
	}
	if _, err := reg.CompareSnapshots(from.ID, from.ID); !errors.Is(err, impl.ErrSameSnapshot) {
		t.Fatalf("self comparison error = %v, want ErrSameSnapshot", err)
	}
}

func TestExplainDeltaReportsKindAndValues(t *testing.T) {
	reg := seededRegistry(t)
	mustWeightVersion(t, reg, "w2", weightV2())
	from := mustSnapshot(t, reg, 2, "w1", impl.VoidRuleKeepAll)
	to := mustSnapshot(t, reg, 4, "w2", impl.VoidRuleDropNonPositive)
	changed, err := reg.ExplainDelta(from.ID, to.ID, "q2")
	if err != nil {
		t.Fatalf("ExplainDelta(q2) failed: %v", err)
	}
	if changed.Kind != "changed" || changed.FromCount != 0 || changed.ToCount != 1 || !sameScore(changed.ToScore, 60) {
		t.Fatalf("q2 explanation = %+v, want changed with 0 to 1 and score 60", changed)
	}
	entered, err := reg.ExplainDelta(from.ID, to.ID, "q3")
	if err != nil || entered.Kind != "entered" {
		t.Fatalf("q3 explanation = %+v, %v, want kind entered", entered, err)
	}
	exited, err := reg.ExplainDelta(from.ID, to.ID, "q1")
	if err != nil || exited.Kind != "exited" {
		t.Fatalf("q1 explanation = %+v, %v, want kind exited", exited, err)
	}
	if _, err := reg.ExplainDelta(from.ID, to.ID, "q9"); !errors.Is(err, impl.ErrQuestionNotFound) {
		t.Fatalf("unknown question error = %v, want ErrQuestionNotFound", err)
	}
}

func TestRetireSnapshotBlocksComputeKeepsReproduce(t *testing.T) {
	reg := seededRegistry(t)
	snap := mustSnapshot(t, reg, 4, "w1", impl.VoidRuleKeepAll)
	computed, err := reg.ComputeStats(snap.ID)
	if err != nil {
		t.Fatalf("ComputeStats failed: %v", err)
	}
	retired, err := reg.RetireSnapshot(snap.ID)
	if err != nil {
		t.Fatalf("RetireSnapshot failed: %v", err)
	}
	if retired.Status != impl.SnapshotRetired {
		t.Fatalf("retired status = %q, want %q", retired.Status, impl.SnapshotRetired)
	}
	if _, err := reg.ComputeStats(snap.ID); !errors.Is(err, impl.ErrSnapshotRetired) {
		t.Fatalf("ComputeStats on retired snapshot error = %v, want ErrSnapshotRetired", err)
	}
	reproduced, err := reg.Reproduce(snap.ID)
	if err != nil {
		t.Fatalf("Reproduce on retired snapshot failed: %v", err)
	}
	if !sameScore(reproduced.Total, computed.Total) || reproduced.ResponseCount != computed.ResponseCount {
		t.Fatalf("reproduced retired result = %+v, want %+v", reproduced, computed)
	}
	if _, err := reg.RetireSnapshot(snap.ID); !errors.Is(err, impl.ErrSnapshotRetired) {
		t.Fatalf("second retire error = %v, want ErrSnapshotRetired", err)
	}
}

func TestConcurrentTakeSnapshotCreatesSingleSnapshot(t *testing.T) {
	reg := newRegistry(t)
	mustWeightVersion(t, reg, "w1", weightV1())
	const workers = 8
	ids := make(chan string, workers)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			snap, err := reg.TakeSnapshot(20, "w1", impl.VoidRuleKeepAll)
			if err != nil {
				errs <- err
				return
			}
			ids <- snap.ID
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent TakeSnapshot failed: %v", err)
	}
	var first string
	seen := 0
	for id := range ids {
		if first == "" {
			first = id
		}
		if id != first {
			t.Fatalf("concurrent snapshots got ids %q and %q, want one caliber snapshot", first, id)
		}
		seen++
	}
	if seen != workers {
		t.Fatalf("successful snapshots = %d, want %d", seen, workers)
	}
	if got := reg.SnapshotCount(); got != 1 {
		t.Fatalf("SnapshotCount = %d, want 1", got)
	}
}
