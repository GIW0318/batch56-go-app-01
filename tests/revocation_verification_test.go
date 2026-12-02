package task

import (
	"sync"
	"testing"

	impl "gsb/batch56-go-app-session-07"
)

func TestVerificationOfflineReplayAndWatermark(t *testing.T) {
	fanout := impl.NewLogoutRevocationSets()
	if err := fanout.RegisterDevice("tablet-offline", "acct-replay"); err != nil {
		t.Fatalf("register device: %v", err)
	}
	for _, session := range []struct {
		id    string
		epoch int64
	}{
		{id: "s-100", epoch: 1},
		{id: "s-200", epoch: 4},
		{id: "s-300", epoch: 8},
	} {
		if err := fanout.RegisterSession("tablet-offline", session.id, session.epoch); err != nil {
			t.Fatalf("register session %s: %v", session.id, err)
		}
	}

	if _, err := fanout.AppendLogout("ev-s200", "acct-replay", impl.ScopeSession, "s-200", 5); err != nil {
		t.Fatalf("append watermark event: %v", err)
	}
	if _, err := fanout.AppendLogout("ev-s100-late", "acct-replay", impl.ScopeSession, "s-100", 2); err != nil {
		t.Fatalf("append late event: %v", err)
	}

	before, err := fanout.MergeIntoDevice("tablet-offline", "ev-s200")
	if err != nil {
		t.Fatalf("merge watermark event: %v", err)
	}
	missingBefore := fanout.DetectMissing("tablet-offline")
	t.Logf("offline before fill: revoked=%v watermark=%d missing=%v", before.Revoked, before.Watermark, missingBefore)

	after, err := fanout.ReconcileWatermark("tablet-offline", before.Watermark)
	if err != nil {
		t.Fatalf("reconcile at current watermark: %v", err)
	}
	t.Logf("offline after fill:  revoked=%v watermark=%d missing=%v", after.Revoked, after.Watermark, fanout.DetectMissing("tablet-offline"))

	late, err := fanout.MergeIntoDevice("tablet-offline", "ev-s100-late")
	if err != nil {
		t.Fatalf("replay late event: %v", err)
	}
	t.Logf("late event replay:   revoked=%v watermark=%d cleanups=%d", late.Revoked, late.Watermark, late.Cleanups)
	t.Logf("watermark boundary:  s-300 createdEpoch=8 survives watermark=%d", late.Watermark)

	if !sameVerificationStrings(before.Revoked, []string{"s-200"}) || before.Watermark != 5 {
		t.Fatalf("before fill = %+v, want s-200 at watermark 5", before)
	}
	if !sameVerificationStrings(missingBefore, []string{"s-100"}) {
		t.Fatalf("missing before fill = %v, want [s-100]", missingBefore)
	}
	if !sameVerificationStrings(after.Revoked, []string{"s-100", "s-200"}) || after.Watermark != 5 {
		t.Fatalf("after fill = %+v, want s-100/s-200 at watermark 5", after)
	}
	if !sameVerificationStrings(late.Revoked, []string{"s-100", "s-200"}) {
		t.Fatalf("after late replay = %v, want s-100/s-200", late.Revoked)
	}
	if len(fanout.DetectMissing("tablet-offline")) != 0 {
		t.Fatalf("missing after replay = %v, want none", fanout.DetectMissing("tablet-offline"))
	}
}

func TestVerificationOutOfOrderAndConcurrentUnion(t *testing.T) {
	buildOrdered := func(reverse bool) impl.DeviceState {
		fanout := impl.NewLogoutRevocationSets()
		if err := fanout.RegisterDevice("device-order", "acct-order"); err != nil {
			t.Fatalf("register device: %v", err)
		}
		for index, sessionID := range []string{"s-a", "s-b", "s-c"} {
			if err := fanout.RegisterSession("device-order", sessionID, int64(index+1)); err != nil {
				t.Fatalf("register session %s: %v", sessionID, err)
			}
		}
		if _, err := fanout.AppendLogout("ev-session", "acct-order", impl.ScopeSession, "s-a", 3); err != nil {
			t.Fatalf("append session event: %v", err)
		}
		if _, err := fanout.AppendLogout("ev-device", "acct-order", impl.ScopeDevice, "device-order", 4); err != nil {
			t.Fatalf("append device event: %v", err)
		}

		order := []string{"ev-session", "ev-device"}
		if reverse {
			order = []string{"ev-device", "ev-session"}
		}
		for _, eventID := range order {
			if _, err := fanout.MergeIntoDevice("device-order", eventID); err != nil {
				t.Fatalf("merge %s: %v", eventID, err)
			}
		}
		state, err := fanout.GetDevice("device-order")
		if err != nil {
			t.Fatalf("get device: %v", err)
		}
		return state
	}

	forward := buildOrdered(false)
	reverse := buildOrdered(true)
	t.Logf("out-of-order forward: revoked=%v watermark=%d cleanups=%d", forward.Revoked, forward.Watermark, forward.Cleanups)
	t.Logf("out-of-order reverse: revoked=%v watermark=%d cleanups=%d", reverse.Revoked, reverse.Watermark, reverse.Cleanups)
	if !sameVerificationStrings(forward.Revoked, reverse.Revoked) || forward.Watermark != reverse.Watermark {
		t.Fatalf("order changed the union or watermark: forward=%+v reverse=%+v", forward, reverse)
	}
	if forward.Cleanups != 2 || reverse.Cleanups != 1 {
		t.Fatalf("first-event attribution changed: forward=%+v reverse=%+v", forward, reverse)
	}

	fanout := impl.NewLogoutRevocationSets()
	if err := fanout.RegisterDevice("device-concurrent", "acct-concurrent"); err != nil {
		t.Fatalf("register concurrent device: %v", err)
	}
	const workers = 12
	eventIDs := make([]string, workers)
	want := make([]string, workers)
	for index := 0; index < workers; index++ {
		sessionID := "s-" + string(rune('a'+index))
		eventID := "ev-" + string(rune('a'+index))
		want[index] = sessionID
		eventIDs[index] = eventID
		if err := fanout.RegisterSession("device-concurrent", sessionID, int64(index)); err != nil {
			t.Fatalf("register concurrent session: %v", err)
		}
		if _, err := fanout.AppendLogout(eventID, "acct-concurrent", impl.ScopeSession, sessionID, int64(workers)); err != nil {
			t.Fatalf("append concurrent event: %v", err)
		}
	}

	start := make(chan struct{})
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for _, eventID := range eventIDs {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			<-start
			_, err := fanout.MergeIntoDevice("device-concurrent", id)
			errs <- err
		}(eventID)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent merge: %v", err)
		}
	}

	state, err := fanout.GetDevice("device-concurrent")
	if err != nil {
		t.Fatalf("get concurrent device: %v", err)
	}
	t.Logf("concurrent merge:    revoked=%v watermark=%d cleanups=%d", state.Revoked, state.Watermark, state.Cleanups)
	if !sameVerificationStrings(state.Revoked, want) {
		t.Fatalf("concurrent revoked = %v, want %v", state.Revoked, want)
	}
	if state.Cleanups != workers {
		t.Fatalf("concurrent cleanups = %d, want %d", state.Cleanups, workers)
	}
}

func sameVerificationStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for index := range got {
		if got[index] != want[index] {
			return false
		}
	}
	return true
}
