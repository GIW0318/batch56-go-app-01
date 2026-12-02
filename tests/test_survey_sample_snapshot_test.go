package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-survey-09"
)

func surveyPool() []impl.Response {
	return []impl.Response{
		{ResponseID: "r1", Stratum: "east", Content: "answer-1"},
		{ResponseID: "r2", Stratum: "east", Content: "answer-2"},
		{ResponseID: "r3", Stratum: "west", Content: "answer-3"},
		{ResponseID: "r4", Stratum: "west", Content: "answer-4"},
	}
}

func flatSurveyPool() []impl.Response {
	return []impl.Response{
		{ResponseID: "r1", Stratum: "only", Content: "answer-1"},
		{ResponseID: "r2", Stratum: "only", Content: "answer-2"},
		{ResponseID: "r3", Stratum: "only", Content: "answer-3"},
		{ResponseID: "r4", Stratum: "only", Content: "answer-4"},
	}
}

func mustFreeze(t *testing.T, d *impl.SurveySampleSnapshotDraw, batch string, pool []impl.Response) {
	t.Helper()
	if err := d.FreezePool(batch, pool); err != nil {
		t.Fatalf("freeze pool: %v", err)
	}
}

func mustDraw(t *testing.T, d *impl.SurveySampleSnapshotDraw, batch string, size int) []impl.Sample {
	t.Helper()
	samples, err := d.DrawSample(batch, size)
	if err != nil {
		t.Fatalf("draw sample: %v", err)
	}
	return samples
}

func TestFreezePoolRejectsEmptyBatchID(t *testing.T) {
	d := impl.NewSurveySampleSnapshotDraw()
	err := d.FreezePool("", surveyPool())
	if !errors.Is(err, impl.ErrInvalidBatch) {
		t.Fatalf("want ErrInvalidBatch, got %v", err)
	}
}

func TestFreezePoolRejectsDuplicateResponse(t *testing.T) {
	d := impl.NewSurveySampleSnapshotDraw()
	pool := []impl.Response{
		{ResponseID: "r1", Stratum: "east", Content: "answer-1"},
		{ResponseID: "r1", Stratum: "west", Content: "answer-2"},
	}
	err := d.FreezePool("batch-dup", pool)
	if !errors.Is(err, impl.ErrDuplicateResponse) {
		t.Fatalf("want ErrDuplicateResponse, got %v", err)
	}
}

func TestFreezePoolCannotFreezeTwice(t *testing.T) {
	d := impl.NewSurveySampleSnapshotDraw()
	mustFreeze(t, d, "batch-1", surveyPool())
	if err := d.FreezePool("batch-1", surveyPool()); !errors.Is(err, impl.ErrPoolFrozen) {
		t.Fatalf("want ErrPoolFrozen, got %v", err)
	}
}

func TestDrawSampleRequiresFrozenPool(t *testing.T) {
	d := impl.NewSurveySampleSnapshotDraw()
	_, err := d.DrawSample("missing-batch", 1)
	if !errors.Is(err, impl.ErrUnknownBatch) {
		t.Fatalf("want ErrUnknownBatch, got %v", err)
	}
}

func TestDrawSampleCreatesSnapshotWithFrozenContent(t *testing.T) {
	d := impl.NewSurveySampleSnapshotDraw()
	mustFreeze(t, d, "batch-2", surveyPool())
	samples := mustDraw(t, d, "batch-2", 2)
	if len(samples) != 2 {
		t.Fatalf("want 2 samples, got %d", len(samples))
	}
	content := map[string]string{"r1": "answer-1", "r2": "answer-2", "r3": "answer-3", "r4": "answer-4"}
	for _, sample := range samples {
		if sample.SnapshotContent != content[sample.ResponseID] {
			t.Fatalf("snapshot content for %s = %q, want %q", sample.ResponseID, sample.SnapshotContent, content[sample.ResponseID])
		}
		if sample.SnapshotVersion != 1 {
			t.Fatalf("snapshot version for %s = %d, want 1", sample.ResponseID, sample.SnapshotVersion)
		}
	}
}

func TestDrawSampleSkipsAlreadySampledResponses(t *testing.T) {
	d := impl.NewSurveySampleSnapshotDraw()
	mustFreeze(t, d, "batch-3", surveyPool())
	first := mustDraw(t, d, "batch-3", 2)
	second := mustDraw(t, d, "batch-3", 2)
	seen := map[string]bool{}
	for _, sample := range append(first, second...) {
		if seen[sample.ResponseID] {
			t.Fatalf("response %s sampled twice in one batch", sample.ResponseID)
		}
		seen[sample.ResponseID] = true
	}
	if len(seen) != 4 {
		t.Fatalf("want 4 distinct responses, got %d", len(seen))
	}
}

func TestDrawSampleRejectsOversizedRequest(t *testing.T) {
	d := impl.NewSurveySampleSnapshotDraw()
	mustFreeze(t, d, "batch-4", surveyPool())
	if _, err := d.DrawSample("batch-4", 9); !errors.Is(err, impl.ErrInvalidSize) {
		t.Fatalf("want ErrInvalidSize, got %v", err)
	}
	if got := len(d.ListSample("batch-4")); got != 0 {
		t.Fatalf("oversized draw must not add samples, got %d", got)
	}
}

func TestMarkSampledRejectsDuplicate(t *testing.T) {
	d := impl.NewSurveySampleSnapshotDraw()
	mustFreeze(t, d, "batch-5", surveyPool())
	if err := d.MarkSampled("batch-5", "r1"); err != nil {
		t.Fatalf("first mark sampled: %v", err)
	}
	if err := d.MarkSampled("batch-5", "r1"); !errors.Is(err, impl.ErrAlreadySampled) {
		t.Fatalf("want ErrAlreadySampled, got %v", err)
	}
}

func TestCorrectResponseExpiresSnapshotWithoutRewriting(t *testing.T) {
	d := impl.NewSurveySampleSnapshotDraw()
	mustFreeze(t, d, "batch-6", flatSurveyPool())
	mustDraw(t, d, "batch-6", 1)
	if err := d.CorrectResponse("batch-6", "r1", "answer-1-fixed"); err != nil {
		t.Fatalf("correct response: %v", err)
	}
	state, err := d.GetSnapshotState("batch-6", "r1")
	if err != nil {
		t.Fatalf("snapshot state: %v", err)
	}
	if !state.Expired || state.State != impl.SampleExpired {
		t.Fatalf("snapshot must expire after correction, got %+v", state)
	}
	if state.Content != "answer-1" {
		t.Fatalf("snapshot content rewritten to %q", state.Content)
	}
}

func TestRecordScoreRejectsExpiredSnapshot(t *testing.T) {
	d := impl.NewSurveySampleSnapshotDraw()
	mustFreeze(t, d, "batch-7", flatSurveyPool())
	mustDraw(t, d, "batch-7", 1)
	if err := d.CorrectResponse("batch-7", "r1", "answer-1-fixed"); err != nil {
		t.Fatalf("correct response: %v", err)
	}
	if err := d.RecordScore("batch-7", "r1", 80); !errors.Is(err, impl.ErrSnapshotExpired) {
		t.Fatalf("want ErrSnapshotExpired, got %v", err)
	}
}

func TestRecordScoreMarksSampleScored(t *testing.T) {
	d := impl.NewSurveySampleSnapshotDraw()
	mustFreeze(t, d, "batch-8", flatSurveyPool())
	mustDraw(t, d, "batch-8", 1)
	if err := d.RecordScore("batch-8", "r1", 80); err != nil {
		t.Fatalf("record score: %v", err)
	}
	state, err := d.GetSnapshotState("batch-8", "r1")
	if err != nil {
		t.Fatalf("snapshot state: %v", err)
	}
	if state.State != impl.SampleScored || state.Score != 80 || state.Expired {
		t.Fatalf("unexpected scored state: %+v", state)
	}
}

func TestReopenForReviewRequiresExpiredSnapshot(t *testing.T) {
	d := impl.NewSurveySampleSnapshotDraw()
	mustFreeze(t, d, "batch-9", flatSurveyPool())
	mustDraw(t, d, "batch-9", 1)
	if _, err := d.ReopenForReview("batch-9", "r1"); !errors.Is(err, impl.ErrNotExpired) {
		t.Fatalf("want ErrNotExpired, got %v", err)
	}
}

func TestReopenForReviewCreatesNewSnapshotVersion(t *testing.T) {
	d := impl.NewSurveySampleSnapshotDraw()
	mustFreeze(t, d, "batch-10", flatSurveyPool())
	mustDraw(t, d, "batch-10", 1)
	if err := d.RecordScore("batch-10", "r1", 70); err != nil {
		t.Fatalf("record score: %v", err)
	}
	if err := d.CorrectResponse("batch-10", "r1", "answer-1-fixed"); err != nil {
		t.Fatalf("correct response: %v", err)
	}
	sample, err := d.ReopenForReview("batch-10", "r1")
	if err != nil {
		t.Fatalf("reopen for review: %v", err)
	}
	if sample.SnapshotVersion != 2 {
		t.Fatalf("want snapshot version 2, got %d", sample.SnapshotVersion)
	}
	if sample.SnapshotContent != "answer-1-fixed" || sample.State != impl.SampleOpen {
		t.Fatalf("unexpected reopened sample: %+v", sample)
	}
}

func TestScoreHistoryKeepsOldScoreAfterRescore(t *testing.T) {
	d := impl.NewSurveySampleSnapshotDraw()
	mustFreeze(t, d, "batch-11", flatSurveyPool())
	mustDraw(t, d, "batch-11", 1)
	if err := d.RecordScore("batch-11", "r1", 70); err != nil {
		t.Fatalf("first score: %v", err)
	}
	if err := d.CorrectResponse("batch-11", "r1", "answer-1-fixed"); err != nil {
		t.Fatalf("correct response: %v", err)
	}
	if _, err := d.ReopenForReview("batch-11", "r1"); err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if err := d.RecordScore("batch-11", "r1", 95); err != nil {
		t.Fatalf("second score: %v", err)
	}
	history := d.ScoreHistory("batch-11", "r1")
	if len(history) != 1 || history[0] != 70 {
		t.Fatalf("want history [70], got %v", history)
	}
	state, err := d.GetSnapshotState("batch-11", "r1")
	if err != nil {
		t.Fatalf("snapshot state: %v", err)
	}
	if state.Score != 95 {
		t.Fatalf("current score = %d, want 95", state.Score)
	}
}

func TestConcurrentDrawSampleHasNoDuplicates(t *testing.T) {
	d := impl.NewSurveySampleSnapshotDraw()
	pool := make([]impl.Response, 0, 8)
	for i := 1; i <= 8; i++ {
		pool = append(pool, impl.Response{ResponseID: "r" + string(rune('0'+i)), Stratum: "only", Content: "answer"})
	}
	mustFreeze(t, d, "batch-12", pool)
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := d.DrawSample("batch-12", 2); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent draw failed: %v", err)
	}
	samples := d.ListSample("batch-12")
	if len(samples) != 8 {
		t.Fatalf("want 8 samples, got %d", len(samples))
	}
	seen := map[string]bool{}
	for _, sample := range samples {
		if seen[sample.ResponseID] {
			t.Fatalf("duplicate sample for %s", sample.ResponseID)
		}
		seen[sample.ResponseID] = true
	}
}
