package task

import (
	"bytes"
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-moderation-05"
)

func edgeItems() []impl.Item {
	return []impl.Item{
		{Key: "a", Risk: 1, Action: "remove"},
		{Key: "b", Risk: 1, Action: "remove"},
		{Key: "c", Risk: 2, Action: "limit"},
		{Key: "d", Risk: 3, Action: "ban"},
	}
}

func prepared(t *testing.T) *impl.ModerationWaveBatch {
	t.Helper()
	batch := impl.NewModerationWaveBatch()
	if err := batch.CreateBatch("mb-1", edgeItems()); err != nil {
		t.Fatal(err)
	}
	if err := batch.FreezeMembers(100); err != nil {
		t.Fatal(err)
	}
	return batch
}

func TestModerationWaveBatchValidation(t *testing.T) {
	batch := impl.NewModerationWaveBatch()
	if err := batch.CreateBatch("mb-1", []impl.Item{{Key: "a", Risk: 1}, {Key: "a", Risk: 2}}); !errors.Is(err, impl.ErrInvalidBatch) {
		t.Fatalf("duplicate error = %v", err)
	}
	batch = impl.NewModerationWaveBatch()
	if err := batch.CreateBatch("mb-1", []impl.Item{{Key: "a", Risk: 4}}); !errors.Is(err, impl.ErrInvalidBatch) {
		t.Fatalf("risk error = %v", err)
	}
	batch = impl.NewModerationWaveBatch()
	if err := batch.OfferItem("a", 1, "remove"); !errors.Is(err, impl.ErrInvalidBatch) {
		t.Fatalf("offer before create = %v", err)
	}
}

func TestEdgeAbortAndRestore(t *testing.T) {
	batch := prepared(t)
	if err := batch.RunWave(1); err != nil {
		t.Fatal(err)
	}
	if err := batch.AbortBatch("wrong roster"); err != nil {
		t.Fatal(err)
	}
	if got := batch.NextBatchKeys(); len(got) != 2 || got[0] != "c" || got[1] != "d" {
		t.Fatalf("next = %v", got)
	}
	if got := batch.MemberCount(); got != 4 {
		t.Fatalf("members = %d", got)
	}
	if got := batch.Results(); len(got) != 2 || got[0].Key != "a" || got[1].Key != "b" {
		t.Fatalf("results = %v", got)
	}
	if err := batch.RunWave(2); !errors.Is(err, impl.ErrBatchAborted) {
		t.Fatalf("run after abort = %v", err)
	}
	if err := batch.RollbackWave(1); !errors.Is(err, impl.ErrBatchAborted) {
		t.Fatalf("rollback after abort = %v", err)
	}
	if err := batch.ConfirmWave(3); !errors.Is(err, impl.ErrBatchAborted) {
		t.Fatalf("confirm after abort = %v", err)
	}
	if err := batch.ApplyItem("a", "x"); !errors.Is(err, impl.ErrBatchAborted) {
		t.Fatalf("apply after abort = %v", err)
	}
	if err := batch.OfferItem("late", 2, "limit"); err != nil {
		t.Fatal(err)
	}
	if got := batch.NextBatchKeys(); len(got) != 3 || got[2] != "late" {
		t.Fatalf("next after offer = %v", got)
	}

	data, err := batch.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	restored := impl.NewModerationWaveBatch()
	if err := restored.Restore(data); err != nil {
		t.Fatal(err)
	}
	if err := restored.Restore(data); err != nil {
		t.Fatal(err)
	}
	data2, err := restored.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, data2) {
		t.Fatalf("snapshot changed after restore\n%s\n%s", data, data2)
	}
}

func TestEdgeRepeatAndRollback(t *testing.T) {
	batch := prepared(t)
	if err := batch.RunWave(1); err != nil {
		t.Fatal(err)
	}
	if err := batch.RunWave(1); err != nil {
		t.Fatalf("repeat run = %v", err)
	}
	if got := len(batch.Results()); got != 2 {
		t.Fatalf("results after repeat = %d", got)
	}
	if err := batch.RollbackWave(1); err != nil {
		t.Fatal(err)
	}
	if err := batch.RunWave(2); err != nil {
		t.Fatalf("run 2 after rollback = %v", err)
	}
	if err := batch.ConfirmWave(3); err != nil {
		t.Fatal(err)
	}
	if err := batch.ConfirmWave(3); err != nil {
		t.Fatalf("repeat confirm = %v", err)
	}
	if err := batch.RunWave(3); err != nil {
		t.Fatal(err)
	}
	if got := batch.Results(); len(got) != 2 || got[0].Key != "c" || got[1].Key != "d" {
		t.Fatalf("results = %v", got)
	}
	if err := batch.RollbackWave(1); err != nil {
		t.Fatalf("repeat rollback rolledback wave = %v", err)
	}
}

func TestEdgeApplyAndWaveDedup(t *testing.T) {
	batch := prepared(t)
	if err := batch.ApplyItem("c", "limit"); err != nil {
		t.Fatal(err)
	}
	if err := batch.ApplyItem("c", "ban"); err != nil {
		t.Fatal(err)
	}
	if got := batch.Results(); len(got) != 1 || got[0].Wave != 2 || got[0].Action != "ban" {
		t.Fatalf("results = %v", got)
	}
	if err := batch.RunWave(1); err != nil {
		t.Fatal(err)
	}
	if err := batch.RunWave(2); err != nil {
		t.Fatal(err)
	}
	if got := batch.Results(); len(got) != 3 || got[0].Key != "c" || got[0].Action != "limit" {
		t.Fatalf("results = %v", got)
	}
}

func TestEdgeConfirmRunRace(t *testing.T) {
	batch := prepared(t)
	if err := batch.RunWave(1); err != nil {
		t.Fatal(err)
	}
	if err := batch.RunWave(2); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	var confirmErr, runErr error
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		confirmErr = batch.ConfirmWave(3)
	}()
	go func() {
		defer wg.Done()
		<-start
		runErr = batch.RunWave(3)
	}()
	close(start)
	wg.Wait()
	if runErr != nil && !errors.Is(runErr, impl.ErrWaveNotConfirmed) {
		t.Fatalf("run err = %v", runErr)
	}
	if confirmErr != nil {
		t.Fatalf("confirm err = %v", confirmErr)
	}
	if err := batch.RunWave(3); err != nil {
		t.Fatal(err)
	}
	if got := batch.Results(); len(got) != 4 {
		t.Fatalf("results = %v", got)
	}
}

func TestEdgeAbortPreservesManualResult(t *testing.T) {
	batch := prepared(t)
	if err := batch.ApplyItem("c", "limit"); err != nil {
		t.Fatal(err)
	}
	if err := batch.AbortBatch("stop"); err != nil {
		t.Fatal(err)
	}
	if got := batch.Results(); len(got) != 1 || got[0].Key != "c" {
		t.Fatalf("results = %v", got)
	}
	if got := batch.NextBatchKeys(); len(got) != 4 || got[0] != "a" || got[3] != "d" {
		t.Fatalf("next = %v", got)
	}
}

func TestEdgeSnapshotRestoresConfirmation(t *testing.T) {
	batch := prepared(t)
	if err := batch.RunWave(1); err != nil {
		t.Fatal(err)
	}
	if err := batch.RunWave(2); err != nil {
		t.Fatal(err)
	}
	if err := batch.ConfirmWave(3); err != nil {
		t.Fatal(err)
	}
	data, err := batch.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	restored := impl.NewModerationWaveBatch()
	if err := restored.Restore(data); err != nil {
		t.Fatal(err)
	}
	if err := restored.RunWave(3); err != nil {
		t.Fatalf("restored confirmation not honored: %v", err)
	}
	if got := restored.Results(); len(got) != 4 {
		t.Fatalf("restored results = %v", got)
	}
}
