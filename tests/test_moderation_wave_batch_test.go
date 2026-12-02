package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-moderation-05"
)

func threeWaveItems() []impl.Item {
	return []impl.Item{
		{Key: "a", Risk: 1, Action: "remove"},
		{Key: "b", Risk: 1, Action: "remove"},
		{Key: "c", Risk: 2, Action: "limit"},
		{Key: "d", Risk: 3, Action: "ban"},
	}
}

func TestCreateBatchRejectsEmptyID(t *testing.T) {
	batch := impl.NewModerationWaveBatch()
	err := batch.CreateBatch("", threeWaveItems())
	if !errors.Is(err, impl.ErrInvalidBatch) {
		t.Fatalf("create error = %v, want ErrInvalidBatch", err)
	}
}

func TestCreateBatchRejectsEmptyItems(t *testing.T) {
	batch := impl.NewModerationWaveBatch()
	err := batch.CreateBatch("mb-1", nil)
	if !errors.Is(err, impl.ErrInvalidBatch) {
		t.Fatalf("create error = %v, want ErrInvalidBatch", err)
	}
}

func TestWavesAreRiskOrdered(t *testing.T) {
	batch := impl.NewModerationWaveBatch()
	items := []impl.Item{
		{Key: "high", Risk: 3, Action: "ban"},
		{Key: "low", Risk: 1, Action: "remove"},
		{Key: "mid", Risk: 2, Action: "limit"},
	}
	if err := batch.CreateBatch("mb-1", items); err != nil {
		t.Fatalf("creating the batch failed: %v", err)
	}
	waves := batch.Waves()
	if len(waves) != 3 || waves[0] != 1 || waves[1] != 2 || waves[2] != 3 {
		t.Fatalf("waves = %v, want [1 2 3]", waves)
	}
}

func TestFreezeLocksMembersAndNextBatch(t *testing.T) {
	batch := impl.NewModerationWaveBatch()
	if err := batch.CreateBatch("mb-1", threeWaveItems()[:2]); err != nil {
		t.Fatalf("creating the batch failed: %v", err)
	}
	if err := batch.FreezeMembers(100); err != nil {
		t.Fatalf("freezing members failed: %v", err)
	}
	if err := batch.OfferItem("late", 1, "remove"); err != nil {
		t.Fatalf("offering a late item failed: %v", err)
	}
	if count := batch.MemberCount(); count != 2 {
		t.Fatalf("member count = %d, want 2", count)
	}
	next := batch.NextBatchKeys()
	if len(next) != 1 || next[0] != "late" {
		t.Fatalf("next batch keys = %v, want [late]", next)
	}
	if state := batch.BatchState(); state != "frozen" {
		t.Fatalf("batch state = %q, want frozen", state)
	}
}

func TestRunWaveRejectsSkip(t *testing.T) {
	batch := impl.NewModerationWaveBatch()
	if err := batch.CreateBatch("mb-1", threeWaveItems()); err != nil {
		t.Fatalf("creating the batch failed: %v", err)
	}
	if err := batch.FreezeMembers(100); err != nil {
		t.Fatalf("freezing members failed: %v", err)
	}
	err := batch.RunWave(2)
	if !errors.Is(err, impl.ErrWaveOrder) {
		t.Fatalf("run wave error = %v, want ErrWaveOrder", err)
	}
	if state := batch.WaveState(2); state != "pending" {
		t.Fatalf("wave 2 state = %q, want pending", state)
	}
	if results := batch.Results(); len(results) != 0 {
		t.Fatalf("results = %v, want none", results)
	}
}

func TestRunLowRiskWaveAppliesMembers(t *testing.T) {
	batch := impl.NewModerationWaveBatch()
	if err := batch.CreateBatch("mb-1", threeWaveItems()); err != nil {
		t.Fatalf("creating the batch failed: %v", err)
	}
	if err := batch.FreezeMembers(100); err != nil {
		t.Fatalf("freezing members failed: %v", err)
	}
	if err := batch.RunWave(1); err != nil {
		t.Fatalf("running wave 1 failed: %v", err)
	}
	results := batch.Results()
	if len(results) != 2 || results[0].Key != "a" || results[1].Key != "b" {
		t.Fatalf("results = %v, want keys [a b]", results)
	}
	if wave := results[0].Wave; wave != 1 {
		t.Fatalf("result wave = %d, want 1", wave)
	}
	if state := batch.WaveState(1); state != "executed" {
		t.Fatalf("wave 1 state = %q, want executed", state)
	}
	if state := batch.BatchState(); state != "running" {
		t.Fatalf("batch state = %q, want running", state)
	}
}

func TestHighRiskWaveNeedsConfirmation(t *testing.T) {
	batch := impl.NewModerationWaveBatch()
	if err := batch.CreateBatch("mb-1", threeWaveItems()); err != nil {
		t.Fatalf("creating the batch failed: %v", err)
	}
	if err := batch.FreezeMembers(100); err != nil {
		t.Fatalf("freezing members failed: %v", err)
	}
	for _, wave := range []int{1, 2} {
		if err := batch.RunWave(wave); err != nil {
			t.Fatalf("running wave %d failed: %v", wave, err)
		}
	}
	err := batch.RunWave(3)
	if !errors.Is(err, impl.ErrWaveNotConfirmed) {
		t.Fatalf("run wave 3 error = %v, want ErrWaveNotConfirmed", err)
	}
	if state := batch.WaveState(3); state != "pending" {
		t.Fatalf("wave 3 state = %q, want pending", state)
	}
	if results := batch.Results(); len(results) != 3 {
		t.Fatalf("results = %d, want 3 (wave 3 must not run)", len(results))
	}
}

func TestConfirmThenRunHighRisk(t *testing.T) {
	batch := impl.NewModerationWaveBatch()
	if err := batch.CreateBatch("mb-1", threeWaveItems()); err != nil {
		t.Fatalf("creating the batch failed: %v", err)
	}
	if err := batch.FreezeMembers(100); err != nil {
		t.Fatalf("freezing members failed: %v", err)
	}
	for _, wave := range []int{1, 2} {
		if err := batch.RunWave(wave); err != nil {
			t.Fatalf("running wave %d failed: %v", wave, err)
		}
	}
	if err := batch.ConfirmWave(3); err != nil {
		t.Fatalf("confirming wave 3 failed: %v", err)
	}
	if err := batch.RunWave(3); err != nil {
		t.Fatalf("running confirmed wave 3 failed: %v", err)
	}
	if state := batch.WaveState(3); state != "executed" {
		t.Fatalf("wave 3 state = %q, want executed", state)
	}
	results := batch.Results()
	if len(results) != 4 || results[3].Key != "d" {
		t.Fatalf("results = %v, want four results ending with d", results)
	}
}

func TestConfirmLowRiskRejected(t *testing.T) {
	batch := impl.NewModerationWaveBatch()
	if err := batch.CreateBatch("mb-1", threeWaveItems()); err != nil {
		t.Fatalf("creating the batch failed: %v", err)
	}
	if err := batch.FreezeMembers(100); err != nil {
		t.Fatalf("freezing members failed: %v", err)
	}
	err := batch.ConfirmWave(1)
	if !errors.Is(err, impl.ErrInvalidBatch) {
		t.Fatalf("confirm wave 1 error = %v, want ErrInvalidBatch", err)
	}
}

func TestAbortKeepsExecutedResults(t *testing.T) {
	batch := impl.NewModerationWaveBatch()
	if err := batch.CreateBatch("mb-1", threeWaveItems()); err != nil {
		t.Fatalf("creating the batch failed: %v", err)
	}
	if err := batch.FreezeMembers(100); err != nil {
		t.Fatalf("freezing members failed: %v", err)
	}
	if err := batch.RunWave(1); err != nil {
		t.Fatalf("running wave 1 failed: %v", err)
	}
	if err := batch.AbortBatch("member list is wrong"); err != nil {
		t.Fatalf("aborting the batch failed: %v", err)
	}
	if state := batch.BatchState(); state != "aborted" {
		t.Fatalf("batch state = %q, want aborted", state)
	}
	if results := batch.Results(); len(results) != 2 {
		t.Fatalf("results = %d after abort, want 2", len(results))
	}
	if err := batch.RunWave(2); !errors.Is(err, impl.ErrBatchAborted) {
		t.Fatalf("run wave after abort error = %v, want ErrBatchAborted", err)
	}
	if state := batch.WaveState(2); state != "pending" {
		t.Fatalf("wave 2 state = %q, want pending", state)
	}
}

func TestRollbackLowRiskWave(t *testing.T) {
	batch := impl.NewModerationWaveBatch()
	if err := batch.CreateBatch("mb-1", threeWaveItems()); err != nil {
		t.Fatalf("creating the batch failed: %v", err)
	}
	if err := batch.FreezeMembers(100); err != nil {
		t.Fatalf("freezing members failed: %v", err)
	}
	if err := batch.RunWave(1); err != nil {
		t.Fatalf("running wave 1 failed: %v", err)
	}
	if err := batch.RollbackWave(1); err != nil {
		t.Fatalf("rolling back wave 1 failed: %v", err)
	}
	if state := batch.WaveState(1); state != "rolledback" {
		t.Fatalf("wave 1 state = %q, want rolledback", state)
	}
	if results := batch.Results(); len(results) != 0 {
		t.Fatalf("results = %v after rollback, want none", results)
	}
}

func TestRollbackHighRiskRejected(t *testing.T) {
	batch := impl.NewModerationWaveBatch()
	if err := batch.CreateBatch("mb-1", threeWaveItems()); err != nil {
		t.Fatalf("creating the batch failed: %v", err)
	}
	if err := batch.FreezeMembers(100); err != nil {
		t.Fatalf("freezing members failed: %v", err)
	}
	for _, wave := range []int{1, 2} {
		if err := batch.RunWave(wave); err != nil {
			t.Fatalf("running wave %d failed: %v", wave, err)
		}
	}
	if err := batch.ConfirmWave(3); err != nil {
		t.Fatalf("confirming wave 3 failed: %v", err)
	}
	if err := batch.RunWave(3); err != nil {
		t.Fatalf("running wave 3 failed: %v", err)
	}
	err := batch.RollbackWave(3)
	if !errors.Is(err, impl.ErrWaveOrder) {
		t.Fatalf("rollback wave 3 error = %v, want ErrWaveOrder", err)
	}
	if results := batch.Results(); len(results) != 4 {
		t.Fatalf("results = %d after rejected rollback, want 4", len(results))
	}
}

func TestApplyItemIsIdempotent(t *testing.T) {
	batch := impl.NewModerationWaveBatch()
	items := []impl.Item{
		{Key: "a", Risk: 2, Action: "limit"},
		{Key: "b", Risk: 1, Action: "remove"},
	}
	if err := batch.CreateBatch("mb-1", items); err != nil {
		t.Fatalf("creating the batch failed: %v", err)
	}
	if err := batch.FreezeMembers(100); err != nil {
		t.Fatalf("freezing members failed: %v", err)
	}
	if err := batch.ApplyItem("a", "remove"); err != nil {
		t.Fatalf("first item submission failed: %v", err)
	}
	if err := batch.ApplyItem("a", "ban"); err != nil {
		t.Fatalf("second item submission failed: %v", err)
	}
	results := batch.Results()
	if len(results) != 1 {
		t.Fatalf("results = %v, want exactly one entry for a", results)
	}
	if results[0].Key != "a" || results[0].Action != "ban" {
		t.Fatalf("result = %+v, want key a with action ban", results[0])
	}
	if wave := results[0].Wave; wave != 2 {
		t.Fatalf("result wave = %d, want 2", wave)
	}
}

func TestApplyItemUnknownKey(t *testing.T) {
	batch := impl.NewModerationWaveBatch()
	if err := batch.CreateBatch("mb-1", threeWaveItems()); err != nil {
		t.Fatalf("creating the batch failed: %v", err)
	}
	if err := batch.FreezeMembers(100); err != nil {
		t.Fatalf("freezing members failed: %v", err)
	}
	err := batch.ApplyItem("missing", "remove")
	if !errors.Is(err, impl.ErrItemUnknown) {
		t.Fatalf("apply error = %v, want ErrItemUnknown", err)
	}
}

func TestSnapshotRestoreKeepsState(t *testing.T) {
	batch := impl.NewModerationWaveBatch()
	if err := batch.CreateBatch("mb-1", threeWaveItems()); err != nil {
		t.Fatalf("creating the batch failed: %v", err)
	}
	if err := batch.FreezeMembers(100); err != nil {
		t.Fatalf("freezing members failed: %v", err)
	}
	if err := batch.RunWave(1); err != nil {
		t.Fatalf("running wave 1 failed: %v", err)
	}
	data, err := batch.Snapshot()
	if err != nil {
		t.Fatalf("snapshot failed: %v", err)
	}
	restored := impl.NewModerationWaveBatch()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore failed: %v", err)
	}
	if count := restored.MemberCount(); count != 4 {
		t.Fatalf("restored member count = %d, want 4", count)
	}
	results := restored.Results()
	if len(results) != 2 || results[0].Key != "a" || results[1].Key != "b" {
		t.Fatalf("restored results = %v, want keys [a b]", results)
	}
	if state := restored.BatchState(); state != "running" {
		t.Fatalf("restored batch state = %q, want running", state)
	}
	if state := restored.WaveState(1); state != "executed" {
		t.Fatalf("restored wave 1 state = %q, want executed", state)
	}
}
