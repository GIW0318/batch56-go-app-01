package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch56-go-app-survey-07"
)

func TestRegisterWeightVersionValidation(t *testing.T) {
	reg := newRegistry(t)
	if err := reg.RegisterWeightVersion("", weightV1()); !errors.Is(err, impl.ErrInvalidWeightVersion) {
		t.Fatalf("empty version error = %v, want ErrInvalidWeightVersion", err)
	}
	if err := reg.RegisterWeightVersion("w1", nil); !errors.Is(err, impl.ErrInvalidWeightVersion) {
		t.Fatalf("empty weights error = %v, want ErrInvalidWeightVersion", err)
	}
	invalid := []impl.QuestionWeight{
		{QuestionID: "q1", Weight: -1},
		{QuestionID: "q1", Weight: math.NaN()},
		{QuestionID: "q1", Weight: math.Inf(1)},
	}
	for _, weight := range invalid {
		if err := reg.RegisterWeightVersion("bad", []impl.QuestionWeight{weight}); !errors.Is(err, impl.ErrInvalidWeight) {
			t.Fatalf("invalid weight %+v error = %v, want ErrInvalidWeight", weight, err)
		}
	}
	duplicateQuestions := []impl.QuestionWeight{
		{QuestionID: "q1", Weight: 1},
		{QuestionID: "q1", Weight: 2},
	}
	if err := reg.RegisterWeightVersion("duplicate", duplicateQuestions); !errors.Is(err, impl.ErrInvalidWeight) {
		t.Fatalf("duplicate question error = %v, want ErrInvalidWeight", err)
	}
	mustWeightVersion(t, reg, "w1", weightV1())
	if err := reg.RegisterWeightVersion("w1", weightV1()); !errors.Is(err, impl.ErrWeightVersionExists) {
		t.Fatalf("duplicate version error = %v, want ErrWeightVersionExists", err)
	}
}

func TestRecordResponseValidation(t *testing.T) {
	reg := newRegistry(t)
	invalid := []struct {
		seq        int64
		respondent string
		question   string
		score      float64
	}{
		{0, "r1", "q1", 1},
		{-1, "r1", "q1", 1},
		{1, "", "q1", 1},
		{1, "r1", "", 1},
		{1, "r1", "q1", -1},
		{1, "r1", "q1", 101},
		{1, "r1", "q1", math.NaN()},
	}
	for _, response := range invalid {
		if err := reg.RecordResponse(response.seq, response.respondent, response.question, response.score); !errors.Is(err, impl.ErrInvalidResponse) {
			t.Fatalf("invalid response %+v error = %v, want ErrInvalidResponse", response, err)
		}
	}
	mustResponse(t, reg, 1, "r1", "q1", 50)
	if err := reg.RecordResponse(1, "r2", "q2", 60); !errors.Is(err, impl.ErrInvalidResponse) {
		t.Fatalf("duplicate seq error = %v, want ErrInvalidResponse", err)
	}
}

func TestSnapshotPublishesOnComputeAndFreezesResponses(t *testing.T) {
	reg := newRegistry(t)
	mustWeightVersion(t, reg, "w1", weightV1())
	mustResponse(t, reg, 1, "r1", "q1", 80)

	snapshot := mustSnapshot(t, reg, 10, "w1", impl.VoidRuleKeepAll)
	stored, ok := reg.GetSnapshot(snapshot.ID)
	if !ok || stored.Status != impl.SnapshotDraft {
		t.Fatalf("new snapshot = %+v, %v, want draft", stored, ok)
	}
	first, err := reg.ComputeStats(snapshot.ID)
	if err != nil {
		t.Fatalf("ComputeStats failed: %v", err)
	}
	stored, _ = reg.GetSnapshot(snapshot.ID)
	if stored.Status != impl.SnapshotPublished {
		t.Fatalf("computed snapshot status = %q, want published", stored.Status)
	}

	mustResponse(t, reg, 2, "r2", "q1", 20)
	repeated, err := reg.ComputeStats(snapshot.ID)
	if err != nil {
		t.Fatalf("repeat ComputeStats failed: %v", err)
	}
	if repeated.ResponseCount != first.ResponseCount || !sameScore(repeated.Total, first.Total) {
		t.Fatalf("late low-seq response changed snapshot: first=%+v repeated=%+v", first, repeated)
	}
	reproduced, err := reg.Reproduce(snapshot.ID)
	if err != nil {
		t.Fatalf("Reproduce failed: %v", err)
	}
	if reproduced.ResponseCount != first.ResponseCount || !sameScore(reproduced.Total, first.Total) {
		t.Fatalf("reproduced snapshot = %+v, want %+v", reproduced, first)
	}
}

func TestRetiredSnapshotStillExports(t *testing.T) {
	reg := seededRegistry(t)
	snapshot := mustSnapshot(t, reg, 4, "w1", impl.VoidRuleKeepAll)
	before, err := reg.ExportWithSnapshot(snapshot.ID)
	if err != nil {
		t.Fatalf("ExportWithSnapshot before retire failed: %v", err)
	}
	if _, err := reg.RetireSnapshot(snapshot.ID); err != nil {
		t.Fatalf("RetireSnapshot failed: %v", err)
	}
	after, err := reg.ExportWithSnapshot(snapshot.ID)
	if err != nil {
		t.Fatalf("ExportWithSnapshot after retire failed: %v", err)
	}
	if len(after.Numbers) != len(before.Numbers) {
		t.Fatalf("retired export has %d numbers, want %d", len(after.Numbers), len(before.Numbers))
	}
	for i := range before.Numbers {
		if after.Numbers[i] != before.Numbers[i] {
			t.Fatalf("retired export number %d = %+v, want %+v", i, after.Numbers[i], before.Numbers[i])
		}
	}
}
