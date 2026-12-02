package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-dispatch-10"
)

func mustBeginRound(t *testing.T, l *impl.SnapshotLog, orderID string, round int, at int64) impl.DecisionSnapshot {
	t.Helper()
	snap, err := l.BeginRound(orderID, round, at)
	if err != nil {
		t.Fatalf("begin round %s/%d: %v", orderID, round, err)
	}
	return snap
}

func mustCaptureCandidates(t *testing.T, l *impl.SnapshotLog, orderID string, round int, candidates []impl.Candidate) {
	t.Helper()
	if err := l.CaptureCandidates(orderID, round, candidates); err != nil {
		t.Fatalf("capture candidates %s/%d: %v", orderID, round, err)
	}
}

func mustCaptureCapacity(t *testing.T, l *impl.SnapshotLog, orderID string, round, capacity, quote int) {
	t.Helper()
	if err := l.CaptureCapacity(orderID, round, capacity, quote); err != nil {
		t.Fatalf("capture capacity %s/%d: %v", orderID, round, err)
	}
}

func mustSeal(t *testing.T, l *impl.SnapshotLog, orderID string, round int) impl.DecisionSnapshot {
	t.Helper()
	snap, err := l.SealSnapshot(orderID, round)
	if err != nil {
		t.Fatalf("seal %s/%d: %v", orderID, round, err)
	}
	return snap
}

func mustSealRound(t *testing.T, l *impl.SnapshotLog, orderID string, round, capacity, quote int, candidates []impl.Candidate) impl.DecisionSnapshot {
	t.Helper()
	mustBeginRound(t, l, orderID, round, 100)
	mustCaptureCandidates(t, l, orderID, round, candidates)
	mustCaptureCapacity(t, l, orderID, round, capacity, quote)
	return mustSeal(t, l, orderID, round)
}

func TestRoundKeyFormat(t *testing.T) {
	if got := impl.RoundKey("o1", 2); got != "o1#2" {
		t.Fatalf("RoundKey(o1,2) = %q, want o1#2", got)
	}
	if got := impl.RoundKey("o1", 10); got != "o1#10" {
		t.Fatalf("RoundKey(o1,10) = %q, want o1#10", got)
	}
	if impl.RoundKey("o1", 2) == impl.RoundKey("o2", 2) {
		t.Fatalf("round key does not include the order id")
	}
}

func TestBeginRoundCapturesCurrentRule(t *testing.T) {
	l := impl.NewSnapshotLog()
	if err := l.SetRuleVersion(""); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty rule version: got %v", err)
	}
	if err := l.SetRuleVersion("r7"); err != nil {
		t.Fatalf("set rule version: %v", err)
	}
	if _, err := l.BeginRound("", 1, 100); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty order: got %v", err)
	}
	if _, err := l.BeginRound("o1", 0, 100); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("zero round: got %v", err)
	}
	snap := mustBeginRound(t, l, "o1", 1, 100)
	if snap.OrderID != "o1" || snap.Round != 1 || snap.RuleVersion != "r7" || snap.Sealed {
		t.Fatalf("unexpected round snapshot: %+v", snap)
	}
}

func TestSealRequiresCandidates(t *testing.T) {
	l := impl.NewSnapshotLog()
	mustBeginRound(t, l, "o1", 1, 100)
	mustCaptureCapacity(t, l, "o1", 1, 3, 500)
	if _, err := l.SealSnapshot("o1", 1); !errors.Is(err, impl.ErrSnapshotIncomplete) {
		t.Fatalf("seal without candidates: got %v", err)
	}
}

func TestSealRequiresCapacity(t *testing.T) {
	l := impl.NewSnapshotLog()
	mustBeginRound(t, l, "o1", 1, 100)
	mustCaptureCandidates(t, l, "o1", 1, []impl.Candidate{{ID: "A", Score: 10}, {ID: "B", Score: 20}})
	if _, err := l.SealSnapshot("o1", 1); !errors.Is(err, impl.ErrSnapshotIncomplete) {
		t.Fatalf("seal without capacity: got %v", err)
	}
}

func TestSealSelectsHighestScore(t *testing.T) {
	l := impl.NewSnapshotLog()
	snap := mustSealRound(t, l, "o1", 1, 3, 500, []impl.Candidate{
		{ID: "A", Score: 80},
		{ID: "B", Score: 95},
		{ID: "C", Score: 90},
	})
	if !snap.Sealed || snap.Winner != "B" {
		t.Fatalf("seal result = %+v, want sealed winner B", snap)
	}
	if snap.RegionCapacity != 3 || snap.ExternalQuote != 500 {
		t.Fatalf("capacity terms = %+v", snap)
	}
}

func TestSealTieBreaksByCandidateID(t *testing.T) {
	l := impl.NewSnapshotLog()
	snap := mustSealRound(t, l, "o1", 1, 2, 100, []impl.Candidate{
		{ID: "B", Score: 90},
		{ID: "A", Score: 90},
	})
	if snap.Winner != "A" {
		t.Fatalf("tie winner = %q, want A", snap.Winner)
	}
}

func TestSealIsIdempotent(t *testing.T) {
	l := impl.NewSnapshotLog()
	first := mustSealRound(t, l, "o1", 1, 2, 100, []impl.Candidate{{ID: "A", Score: 10}, {ID: "B", Score: 20}})
	second := mustSeal(t, l, "o1", 1)
	if first.Winner != second.Winner || first.Round != second.Round || !second.Sealed {
		t.Fatalf("second seal changed snapshot: %+v vs %+v", second, first)
	}
	chain, err := l.ChainOf("o1")
	if err != nil {
		t.Fatalf("chain: %v", err)
	}
	if len(chain) != 1 {
		t.Fatalf("chain = %v, want one round", chain)
	}
}

func TestSealedSnapshotRejectsLateCapture(t *testing.T) {
	l := impl.NewSnapshotLog()
	mustSealRound(t, l, "o1", 1, 2, 100, []impl.Candidate{{ID: "A", Score: 10}})
	if err := l.CaptureCandidates("o1", 1, []impl.Candidate{{ID: "Z", Score: 99}}); !errors.Is(err, impl.ErrSnapshotSealed) {
		t.Fatalf("late candidates: got %v", err)
	}
	if err := l.CaptureCapacity("o1", 1, 9, 900); !errors.Is(err, impl.ErrSnapshotSealed) {
		t.Fatalf("late capacity: got %v", err)
	}
}

func TestDuplicateBeginKeepsOriginalRule(t *testing.T) {
	l := impl.NewSnapshotLog()
	if err := l.SetRuleVersion("r1"); err != nil {
		t.Fatalf("set rule: %v", err)
	}
	mustSealRound(t, l, "o1", 1, 2, 100, []impl.Candidate{{ID: "A", Score: 10}})
	if err := l.SetRuleVersion("r2"); err != nil {
		t.Fatalf("set rule: %v", err)
	}
	again := mustBeginRound(t, l, "o1", 1, 500)
	if again.RuleVersion != "r1" {
		t.Fatalf("duplicate begin changed rule version: %+v", again)
	}
	if !again.Sealed {
		t.Fatalf("duplicate begin unsealed the round: %+v", again)
	}
}

func TestReplayUsesSnapshotOutcome(t *testing.T) {
	l := impl.NewSnapshotLog()
	if err := l.SetRuleVersion("r1"); err != nil {
		t.Fatalf("set rule: %v", err)
	}
	sealed := mustSealRound(t, l, "o1", 1, 2, 100, []impl.Candidate{{ID: "A", Score: 10}, {ID: "B", Score: 20}})
	replay, err := l.ReplayRound("o1", 1)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if replay.Winner != sealed.Winner || replay.RuleVersion != "r1" {
		t.Fatalf("replay = %+v, want winner %q rule r1", replay, sealed.Winner)
	}
	if replay.BrokenChain {
		t.Fatalf("replay marked a broken chain: %+v", replay)
	}
}

func TestReplayMarksMissingRound(t *testing.T) {
	l := impl.NewSnapshotLog()
	mustSealRound(t, l, "o1", 1, 2, 100, []impl.Candidate{{ID: "A", Score: 10}})
	third := mustSealRound(t, l, "o1", 3, 2, 100, []impl.Candidate{{ID: "C", Score: 30}})
	replay, err := l.ReplayRound("o1", 3)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if !replay.BrokenChain || replay.MissingRound != 2 {
		t.Fatalf("replay = %+v, want broken chain at round 2", replay)
	}
	if replay.Winner != third.Winner {
		t.Fatalf("replay winner = %q, want %q", replay.Winner, third.Winner)
	}
}

func TestChainOfListsSealedRoundsAscending(t *testing.T) {
	l := impl.NewSnapshotLog()
	mustSealRound(t, l, "o2", 3, 1, 10, []impl.Candidate{{ID: "C", Score: 1}})
	mustSealRound(t, l, "o2", 1, 1, 10, []impl.Candidate{{ID: "A", Score: 1}})
	chain, err := l.ChainOf("o2")
	if err != nil {
		t.Fatalf("chain: %v", err)
	}
	if len(chain) != 2 || chain[0] != 1 || chain[1] != 3 {
		t.Fatalf("chain = %v, want [1 3]", chain)
	}
}

func TestCompareOutcomeMatched(t *testing.T) {
	l := impl.NewSnapshotLog()
	sealed := mustSealRound(t, l, "o1", 1, 2, 100, []impl.Candidate{{ID: "A", Score: 10}, {ID: "B", Score: 20}})
	cmp, err := l.CompareOutcome("o1", 1)
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	if !cmp.Matched {
		t.Fatalf("comparison not matched: %+v", cmp)
	}
	if cmp.Recorded != sealed.Winner || cmp.Replayed != sealed.Winner {
		t.Fatalf("comparison = %+v, want both %q", cmp, sealed.Winner)
	}
}

func TestSnapshotUnknownRoundFails(t *testing.T) {
	l := impl.NewSnapshotLog()
	if _, err := l.SnapshotOf("o1", 9); !errors.Is(err, impl.ErrRoundNotFound) {
		t.Fatalf("snapshot unknown round: got %v", err)
	}
	if _, err := l.ChainOf("nope"); !errors.Is(err, impl.ErrOrderUnknown) {
		t.Fatalf("chain unknown order: got %v", err)
	}
}

func TestConcurrentSealSingleResult(t *testing.T) {
	l := impl.NewSnapshotLog()
	mustBeginRound(t, l, "o1", 1, 100)
	mustCaptureCandidates(t, l, "o1", 1, []impl.Candidate{{ID: "A", Score: 10}, {ID: "B", Score: 30}})
	mustCaptureCapacity(t, l, "o1", 1, 4, 400)
	const workers = 8
	snaps := make([]impl.DecisionSnapshot, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			snaps[idx], errs[idx] = l.SealSnapshot("o1", 1)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d: %v", i, err)
		}
	}
	for i := 1; i < workers; i++ {
		if snaps[i].Winner != snaps[0].Winner {
			t.Fatalf("worker %d winner %q, want %q", i, snaps[i].Winner, snaps[0].Winner)
		}
	}
	if snaps[0].Winner != "B" {
		t.Fatalf("winner = %q, want B", snaps[0].Winner)
	}
	chain, err := l.ChainOf("o1")
	if err != nil {
		t.Fatalf("chain: %v", err)
	}
	if len(chain) != 1 {
		t.Fatalf("chain = %v, want one round", chain)
	}
}
