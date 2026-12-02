package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
)

func zzLedger(t *testing.T) *SchedulingTriggerDedup {
	t.Helper()
	return NewSchedulingTriggerDedup()
}

func zzMustRegister(t *testing.T, s *SchedulingTriggerDedup, planID string, ats ...int64) {
	t.Helper()
	if err := s.RegisterPlan(planID, ats); err != nil {
		t.Fatalf("RegisterPlan(%q, %v): %v", planID, ats, err)
	}
}

func zzPointAt(t *testing.T, s *SchedulingTriggerDedup, at int64) Point {
	t.Helper()
	for _, p := range s.Points() {
		if p.NominalAt == at {
			return p
		}
	}
	t.Fatalf("no point at %d", at)
	return Point{}
}

func zzNominals(points []Point) []int64 {
	out := make([]int64, len(points))
	for i, p := range points {
		out[i] = p.NominalAt
	}
	return out
}

func TestZZRegisterValidationOrderAndIdentity(t *testing.T) {
	s := zzLedger(t)

	if err := s.RegisterPlan("", []int64{1}); !errors.Is(err, ErrInvalidPlanID) {
		t.Fatalf("empty plan id err = %v, want ErrInvalidPlanID", err)
	}
	if err := s.RegisterPlan("p", nil); !errors.Is(err, ErrInvalidNominalTime) {
		t.Fatalf("nil ats err = %v, want ErrInvalidNominalTime", err)
	}
	if err := s.RegisterPlan("p", []int64{}); !errors.Is(err, ErrInvalidNominalTime) {
		t.Fatalf("empty ats err = %v, want ErrInvalidNominalTime", err)
	}
	if err := s.RegisterPlan("p", []int64{300, 100, 200, 100}); !errors.Is(err, ErrInvalidNominalTime) {
		t.Fatalf("duplicate ats err = %v, want ErrInvalidNominalTime", err)
	}

	zzMustRegister(t, s, "p", 300, 100, 200)
	if err := s.RegisterPlan("p", []int64{1}); !errors.Is(err, ErrPlanExists) {
		t.Fatalf("duplicate plan err = %v, want ErrPlanExists", err)
	}

	points := s.Points()
	if got := zzNominals(points); !reflect.DeepEqual(got, []int64{100, 200, 300}) {
		t.Fatalf("order = %v, want [100 200 300]", got)
	}
	ids := map[string]struct{}{}
	for i, p := range points {
		if p.ID == "" {
			t.Fatalf("point %d has empty id", i)
		}
		if _, dup := ids[p.ID]; dup {
			t.Fatalf("duplicate id %q", p.ID)
		}
		ids[p.ID] = struct{}{}
		if p.Kind != KindPlanned || p.State != PointPending || p.Manual || p.RequestKey != "" {
			t.Fatalf("planned point %+v has wrong initial shape", p)
		}
		if p.QueueSeq != int64(i+1) {
			t.Fatalf("QueueSeq[%d] = %d, want %d", i, p.QueueSeq, i+1)
		}
	}
	if st := s.Stats(); st != (TriggerStats{PlannedPoints: 3}) {
		t.Fatalf("stats = %+v, want 3 planned", st)
	}

	zzMustRegister(t, s, "q", 5)
	if len(s.Points()) != 4 {
		t.Fatalf("total points = %d, want 4", len(s.Points()))
	}
}

func TestZZInvalidCallsLeaveNoTrace(t *testing.T) {
	s := zzLedger(t)
	zzMustRegister(t, s, "p", 100, 200)
	before := s.Points()
	beforeStats := s.Stats()

	cases := []struct {
		name string
		run  func() error
		want error
	}{
		{"manual unknown plan", func() error { _, e := s.ManualTrigger("missing", 100, "k"); return e }, ErrPlanNotFound},
		{"manual empty key", func() error { _, e := s.ManualTrigger("p", 100, ""); return e }, ErrInvalidRequestKey},
		{"manual unknown moment", func() error { _, e := s.ManualTrigger("p", 999, "k"); return e }, ErrPointNotFound},
		{"attach unknown point", func() error { _, e := s.AttachManual("pt-999", "k"); return e }, ErrPointNotFound},
		{"attach empty key", func() error { _, e := s.AttachManual(before[0].ID, ""); return e }, ErrInvalidRequestKey},
		{"open unknown plan", func() error { _, e := s.OpenManualPoint("missing", 1, "k"); return e }, ErrPlanNotFound},
		{"open empty key", func() error { _, e := s.OpenManualPoint("p", 1, ""); return e }, ErrInvalidRequestKey},
		{"claim unknown", func() error { _, e := s.Claim("pt-999"); return e }, ErrPointNotFound},
		{"complete unknown", func() error { _, e := s.Complete("pt-999", "r"); return e }, ErrPointNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.run(); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}

	after := s.Points()
	if !reflect.DeepEqual(after, before) {
		t.Fatalf("points changed after invalid calls:\nbefore=%+v\nafter=%+v", before, after)
	}
	if st := s.Stats(); st != beforeStats {
		t.Fatalf("stats changed: %+v vs %+v", st, beforeStats)
	}
}

func TestZZMarkPromoteAttachAndKeyDedup(t *testing.T) {
	s := zzLedger(t)
	zzMustRegister(t, s, "p", 100, 200, 300)

	first, err := s.ManualTrigger("p", 300, "k3")
	if err != nil {
		t.Fatal(err)
	}
	if first.Action != ActionMarked || first.Reused || first.Point.Kind != KindPlanned ||
		!first.Point.Manual || first.Point.RequestKey != "k3" {
		t.Fatalf("first mark outcome = %+v", first)
	}
	if got := zzNominals(s.Points()); !reflect.DeepEqual(got, []int64{300, 100, 200}) {
		t.Fatalf("order after mark 300 = %v", got)
	}

	p200 := zzPointAt(t, s, 200)
	attached, err := s.AttachManual(p200.ID, "k2")
	if err != nil {
		t.Fatal(err)
	}
	if attached.ID != p200.ID || !attached.Manual || attached.RequestKey != "k2" {
		t.Fatalf("attach outcome = %+v", attached)
	}
	if got := zzNominals(s.Points()); !reflect.DeepEqual(got, []int64{200, 300, 100}) {
		t.Fatalf("order after attach 200 = %v", got)
	}

	replay3, err := s.ManualTrigger("p", 300, "k3")
	if err != nil {
		t.Fatal(err)
	}
	if !replay3.Reused || replay3.Action != ActionDeduplicated || replay3.Point.ID != first.Point.ID {
		t.Fatalf("replay k3 = %+v, want reuse %s", replay3, first.Point.ID)
	}
	if got := zzNominals(s.Points()); !reflect.DeepEqual(got, []int64{200, 300, 100}) {
		t.Fatalf("order changed on replay = %v", got)
	}

	replay2, err := s.ManualTrigger("p", 200, "k2")
	if err != nil {
		t.Fatal(err)
	}
	if !replay2.Reused || replay2.Point.ID != p200.ID {
		t.Fatalf("attach key replay = %+v, want reuse %s", replay2, p200.ID)
	}

	k1a, err := s.ManualTrigger("p", 100, "k1a")
	if err != nil {
		t.Fatal(err)
	}
	k1b, err := s.ManualTrigger("p", 100, "k1b")
	if err != nil {
		t.Fatal(err)
	}
	if k1b.Point.ID != k1a.Point.ID || k1b.Point.Kind != KindPlanned {
		t.Fatalf("distinct keys on pending moment must converge: %s vs %s", k1a.Point.ID, k1b.Point.ID)
	}
	if len(s.Points()) != 3 {
		t.Fatalf("point count = %d, want 3 (no new points)", len(s.Points()))
	}
	for _, key := range []string{"k1a", "k1b"} {
		out, err := s.ManualTrigger("p", 100, key)
		if err != nil || !out.Reused || out.Point.ID != k1a.Point.ID {
			t.Fatalf("key %s replay = %+v err=%v", key, out, err)
		}
	}
	if st := s.Stats(); st.PlannedPoints != 3 || st.ManualPoints != 0 || st.PlannedCompleted != 0 {
		t.Fatalf("stats after marks = %+v", st)
	}
}

func TestZZClaimedLifecycleAndDoneOpensManual(t *testing.T) {
	s := zzLedger(t)
	zzMustRegister(t, s, "p", 100)
	marked, err := s.ManualTrigger("p", 100, "keep-key")
	if err != nil {
		t.Fatal(err)
	}
	plannedID := marked.Point.ID

	claimed, err := s.Claim(plannedID)
	if err != nil {
		t.Fatal(err)
	}
	if claimed.State != PointClaimed || !claimed.Manual || claimed.RequestKey != "keep-key" {
		t.Fatalf("claim changed mark/key: %+v", claimed)
	}

	if _, err := s.ManualTrigger("p", 100, "fresh-key"); !errors.Is(err, ErrPointInFlight) {
		t.Fatalf("manual on claimed = %v, want ErrPointInFlight", err)
	}
	if _, err := s.AttachManual(plannedID, "other"); !errors.Is(err, ErrPointInFlight) {
		t.Fatalf("attach on claimed = %v, want ErrPointInFlight", err)
	}

	retry, err := s.ManualTrigger("p", 100, "keep-key")
	if err != nil || !retry.Reused || retry.Point.ID != plannedID || retry.Point.State != PointClaimed {
		t.Fatalf("retry after claim = %+v err=%v", retry, err)
	}
	if _, err := s.Claim(plannedID); !errors.Is(err, ErrPointInFlight) {
		t.Fatalf("second claim = %v", err)
	}

	done, err := s.Complete(plannedID, "report-ok")
	if err != nil || done.State != PointDone || done.Result != "report-ok" {
		t.Fatalf("complete = %+v err=%v", done, err)
	}
	for _, op := range []func() error{
		func() error { _, e := s.Complete(plannedID, "again"); return e },
		func() error { _, e := s.Claim(plannedID); return e },
		func() error { _, e := s.AttachManual(plannedID, "late"); return e },
	} {
		if err := op(); !errors.Is(err, ErrPointDone) {
			t.Fatalf("post-done op err = %v, want ErrPointDone", err)
		}
	}

	afterDone, err := s.ManualTrigger("p", 100, "after-done-key")
	if err != nil {
		t.Fatal(err)
	}
	if afterDone.Action != ActionOpened || afterDone.Point.Kind != KindManual || afterDone.Point.ID == plannedID {
		t.Fatalf("after-done outcome = %+v", afterDone)
	}
	var originalPoint Point
	for _, p := range s.Points() {
		if p.ID == plannedID {
			originalPoint = p
		}
	}
	if originalPoint.State != PointDone || originalPoint.Result != "report-ok" {
		t.Fatalf("original overwritten: %+v", originalPoint)
	}

	manualClaimed, err := s.Claim(afterDone.Point.ID)
	if err != nil {
		t.Fatal(err)
	}
	if manualClaimed.Kind != KindManual {
		t.Fatalf("manual claim kind = %q", manualClaimed.Kind)
	}
	if _, err := s.Complete(afterDone.Point.ID, "manual-run"); err != nil {
		t.Fatal(err)
	}
	st := s.Stats()
	if st.PlannedPoints != 1 || st.PlannedCompleted != 1 || st.ManualPoints != 1 || st.ManualCompleted != 1 {
		t.Fatalf("stats = %+v", st)
	}
}

func TestZZOpenManualDedupAndDoesNotTouchPlanned(t *testing.T) {
	s := zzLedger(t)
	zzMustRegister(t, s, "p", 100)
	planned := zzPointAt(t, s, 100)

	m1, err := s.OpenManualPoint("p", 100, "mk1")
	if err != nil {
		t.Fatal(err)
	}
	if m1.Kind != KindManual || m1.State != PointPending || !m1.Manual {
		t.Fatalf("open = %+v", m1)
	}
	m1Again, err := s.OpenManualPoint("p", 100, "mk1")
	if err != nil || m1Again.ID != m1.ID {
		t.Fatalf("open same key = %+v err=%v", m1Again, err)
	}
	m2, err := s.OpenManualPoint("p", 100, "mk2")
	if err != nil || m2.ID == m1.ID {
		t.Fatalf("open distinct key = %+v err=%v", m2, err)
	}
	if len(s.Points()) != 3 {
		t.Fatalf("points = %d, want planned + 2 manual", len(s.Points()))
	}

	viaTrigger, err := s.ManualTrigger("p", 100, "mk1")
	if err != nil || !viaTrigger.Reused || viaTrigger.Point.ID != m1.ID {
		t.Fatalf("trigger on open key = %+v err=%v", viaTrigger, err)
	}

	var plannedAfter Point
	for _, p := range s.Points() {
		if p.ID == planned.ID {
			plannedAfter = p
		}
	}
	if plannedAfter.Manual || plannedAfter.RequestKey != "" || plannedAfter.State != PointPending {
		t.Fatalf("planned point touched by OpenManualPoint: %+v", plannedAfter)
	}
	if st := s.Stats(); st.ManualPoints != 2 || st.PlannedPoints != 1 {
		t.Fatalf("stats = %+v", st)
	}
}

func TestZZRequestKeyInjectiveAndStable(t *testing.T) {
	s := zzLedger(t)
	pairs := []struct {
		plan string
		at   int64
	}{
		{"nightly", 100}, {"nightly", 200}, {"weekly", 100},
		{"a", 1}, {"a", 2}, {"a:1", 2}, {"a", 12},
		{"x|y", -1}, {"x", -1}, {"", 0}, {"", 1}, {"p with spaces", 42},
	}
	keys := make(map[string]struct{}, len(pairs))
	for i, pr := range pairs {
		k1 := s.RequestKey(pr.plan, pr.at)
		k2 := s.RequestKey(pr.plan, pr.at)
		if k1 == "" || k1 != k2 {
			t.Fatalf("RequestKey(%q,%d) = %q/%q unstable or empty", pr.plan, pr.at, k1, k2)
		}
		if _, ok := keys[k1]; ok {
			t.Fatalf("key collision at pair %d (%+v): %q", i, pr, k1)
		}
		keys[k1] = struct{}{}
	}
	other := NewSchedulingTriggerDedup()
	if other.RequestKey("nightly", 100) != s.RequestKey("nightly", 100) {
		t.Fatalf("RequestKey must be a pure function of inputs")
	}
}

func zzBuildRichLedger(t *testing.T) (*SchedulingTriggerDedup, map[string]string) {
	t.Helper()
	s := zzLedger(t)
	zzMustRegister(t, s, "p1", 100, 200, 300)
	zzMustRegister(t, s, "p2", 50)

	keyID := map[string]string{}
	o, err := s.ManualTrigger("p1", 300, "key-a")
	if err != nil {
		t.Fatal(err)
	}
	keyID["key-a"] = o.Point.ID
	o, err = s.ManualTrigger("p1", 200, "key-b")
	if err != nil {
		t.Fatal(err)
	}
	keyID["key-b"] = o.Point.ID

	p100 := zzPointAt(t, s, 100)
	if _, err := s.Claim(p100.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Complete(p100.ID, "done-100"); err != nil {
		t.Fatal(err)
	}

	p200 := zzPointAt(t, s, 200)
	if _, err := s.Claim(p200.ID); err != nil {
		t.Fatal(err)
	}

	p300 := zzPointAt(t, s, 300)
	if _, err := s.AttachManual(p300.ID, "key-a2"); err != nil {
		t.Fatal(err)
	}
	keyID["key-a2"] = p300.ID

	o, err = s.ManualTrigger("p2", 50, "key-p2")
	if err != nil {
		t.Fatal(err)
	}
	keyID["key-p2"] = o.Point.ID

	o, err = s.ManualTrigger("p1", 100, "key-after-done")
	if err != nil || o.Action != ActionOpened {
		t.Fatalf("after-done = %+v err=%v", o, err)
	}
	keyID["key-after-done"] = o.Point.ID
	if _, err := s.Claim(o.Point.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Complete(o.Point.ID, "manual-result"); err != nil {
		t.Fatal(err)
	}

	mOpen, err := s.OpenManualPoint("p2", 50, "key-open")
	if err != nil {
		t.Fatal(err)
	}
	keyID["key-open"] = mOpen.ID
	return s, keyID
}

func TestZZSnapshotRestoreFullFidelity(t *testing.T) {
	s, keyID := zzBuildRichLedger(t)
	beforePoints := s.Points()
	beforeStats := s.Stats()
	data, err := s.Snapshot()
	if err != nil || len(data) == 0 {
		t.Fatalf("Snapshot: data=%d err=%v", len(data), err)
	}

	restored := zzLedger(t)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	afterPoints := restored.Points()
	if !reflect.DeepEqual(afterPoints, beforePoints) {
		t.Fatalf("points mismatch after restore\nbefore=%+v\nafter =%+v", beforePoints, afterPoints)
	}
	if st := restored.Stats(); !reflect.DeepEqual(st, beforeStats) {
		t.Fatalf("stats after restore = %+v, want %+v", st, beforeStats)
	}
	if err := restored.RegisterPlan("p1", []int64{9}); !errors.Is(err, ErrPlanExists) {
		t.Fatalf("plan registry not restored: %v", err)
	}

	type keyTarget struct {
		plan string
		at   int64
	}
	targets := map[string]keyTarget{
		"key-a":          {"p1", 300},
		"key-b":          {"p1", 200},
		"key-a2":         {"p1", 300},
		"key-p2":         {"p2", 50},
		"key-after-done": {"p1", 100},
		"key-open":       {"p2", 50},
	}
	for key, wantID := range keyID {
		target := targets[key]
		out, err := restored.ManualTrigger(target.plan, target.at, key)
		if err != nil {
			t.Fatalf("replay key %s after restore: %v", key, err)
		}
		if !out.Reused || out.Point.ID != wantID {
			t.Fatalf("key %s after restore = %+v, want reuse %s", key, out, wantID)
		}
	}

	if err := restored.RegisterPlan("p3", []int64{7}); err != nil {
		t.Fatal(err)
	}
	newPoint, err := restored.OpenManualPoint("p3", 7, "post-restore-key")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range afterPoints {
		if p.ID == newPoint.ID {
			t.Fatalf("new id %q collided with restored id", newPoint.ID)
		}
	}

	replacement := zzLedger(t)
	zzMustRegister(t, replacement, "old-plan", 1)
	if err := replacement.Restore(data); err != nil {
		t.Fatal(err)
	}
	if got := replacement.Points(); !reflect.DeepEqual(got, beforePoints) {
		t.Fatalf("restore into non-empty store did not replace state")
	}
	if _, err := replacement.ManualTrigger("old-plan", 1, "k"); !errors.Is(err, ErrPlanNotFound) {
		t.Fatalf("old plan still present after replacement restore: %v", err)
	}
	if err := replacement.RegisterPlan("old-plan", []int64{2}); err != nil {
		t.Fatalf("old plan should be re-registerable after replacement restore: %v", err)
	}
}

func TestZZSnapshotCorruptionRejectedAndStateIntact(t *testing.T) {
	s, keyID := zzBuildRichLedger(t)
	good, err := s.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	wantPoints := s.Points()
	wantStats := s.Stats()

	bad := [][]byte{
		nil,
		{},
		[]byte("not a snapshot at all"),
		[]byte(`{"format":"other","version":1,"checksum":"x","core":{}}`),
		good[:len(good)/2],
		good[:1],
	}
	for i, data := range bad {
		if err := s.Restore(data); !errors.Is(err, ErrSnapshotInvalid) {
			t.Fatalf("bad-%d Restore(%d bytes) err = %v, want ErrSnapshotInvalid", i, len(data), err)
		}
	}

	for _, pos := range []int{0, len(good) / 8, len(good) / 2, 3 * len(good) / 4, len(good) - 2, len(good) - 1} {
		corrupt := append([]byte(nil), good...)
		corrupt[pos] ^= 0xff
		if err := s.Restore(corrupt); !errors.Is(err, ErrSnapshotInvalid) {
			t.Fatalf("flipped byte at %d (len %d) err = %v, want ErrSnapshotInvalid", pos, len(good), err)
		}
	}

	tampered := zzTamperChecksum(t, good)
	if err := s.Restore(tampered); !errors.Is(err, ErrSnapshotInvalid) {
		t.Fatalf("tampered checksum restore err = %v", err)
	}
	if err := s.Restore(zzHandCraftedBadSnapshot(t)); !errors.Is(err, ErrSnapshotInvalid) {
		t.Fatalf("hand-crafted bad snapshot err = nil, want ErrSnapshotInvalid")
	}

	if got := s.Points(); !reflect.DeepEqual(got, wantPoints) {
		t.Fatalf("live points changed after failed restores")
	}
	if st := s.Stats(); !reflect.DeepEqual(st, wantStats) {
		t.Fatalf("live stats changed after failed restores: %+v", st)
	}
	out, err := s.ManualTrigger("p1", 300, "key-a")
	if err != nil || !out.Reused || out.Point.ID != keyID["key-a"] {
		t.Fatalf("dedup broken after failed restores: %+v err=%v", out, err)
	}
}

func zzTamperChecksum(t *testing.T, data []byte) []byte {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	doc["checksum"] = "0000000000000000000000000000000000000000000000000000000000000000"
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func zzHandCraftedBadSnapshot(t *testing.T) []byte {
	t.Helper()
	core := snapshotCore{
		IDSeq: 1,
		Plans: []string{"p"},
		Points: []snapshotPointDTO{{
			ID: "pt-1", PlanID: "p", NominalAt: 100, Kind: KindPlanned, State: PointPending,
		}},
		Queue:       []string{"pt-missing"},
		RequestKeys: map[string]string{},
	}
	coreBytes, err := json.Marshal(core)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(coreBytes)
	env := snapshotEnvelope{Format: snapshotFormat, Version: snapshotVersion, Checksum: hex.EncodeToString(sum[:]), Core: coreBytes}
	out, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestZZConcurrentSameKeyPendingSinglePoint(t *testing.T) {
	s := zzLedger(t)
	zzMustRegister(t, s, "p", 100)
	const workers = 64
	var wg sync.WaitGroup
	ids := make([]string, workers)
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			out, err := s.ManualTrigger("p", 100, "race-pending-key")
			if err != nil {
				errs[idx] = err
				return
			}
			ids[idx] = out.Point.ID
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d: %v", i, err)
		}
		if ids[i] != ids[0] {
			t.Fatalf("worker %d id %q != %q", i, ids[i], ids[0])
		}
	}
	if len(s.Points()) != 1 {
		t.Fatalf("points = %d, want 1", len(s.Points()))
	}
}

func TestZZConcurrentSameKeyAfterDoneSingleManual(t *testing.T) {
	s := zzLedger(t)
	zzMustRegister(t, s, "p", 100)
	planned := zzPointAt(t, s, 100)
	if _, err := s.Claim(planned.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Complete(planned.ID, "done"); err != nil {
		t.Fatal(err)
	}

	const workers = 48
	var wg sync.WaitGroup
	var opened int64
	ids := make([]string, workers)
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			out, err := s.ManualTrigger("p", 100, "race-after-done-key")
			if err != nil {
				errs[idx] = err
				return
			}
			ids[idx] = out.Point.ID
			if out.Action == ActionOpened {
				atomic.AddInt64(&opened, 1)
			}
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d: %v", i, err)
		}
		if ids[i] != ids[0] {
			t.Fatalf("worker %d id %q != %q", i, ids[i], ids[0])
		}
	}
	points := s.Points()
	if len(points) != 2 {
		t.Fatalf("points = %d, want planned + 1 manual", len(points))
	}
	var manualCount int
	for _, p := range points {
		if p.Kind == KindManual {
			manualCount++
		}
	}
	if manualCount != 1 {
		t.Fatalf("manual points = %d, want 1", manualCount)
	}
	if opened != 1 {
		t.Fatalf("ActionOpened count = %d, want exactly 1", opened)
	}
}

func TestZZConcurrentDistinctKeysConvergeOnPlanned(t *testing.T) {
	s := zzLedger(t)
	zzMustRegister(t, s, "p", 100)
	const keys = 32
	var wg sync.WaitGroup
	errCh := make(chan error, keys)
	for i := 0; i < keys; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			key := fmt.Sprintf("distinct-%d", i)
			out, err := s.ManualTrigger("p", 100, key)
			if err != nil {
				errCh <- err
				return
			}
			if out.Point.Kind != KindPlanned {
				errCh <- fmt.Errorf("key %s produced kind %s", key, out.Point.Kind)
			}
			replay, err := s.ManualTrigger("p", 100, key)
			if err != nil || !replay.Reused || replay.Point.ID != out.Point.ID {
				errCh <- fmt.Errorf("replay %s failed: %+v %v", key, replay, err)
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
	if len(s.Points()) != 1 {
		t.Fatalf("points = %d, want exactly the planned point", len(s.Points()))
	}
}

func TestZZConcurrentClaimCompleteExactlyOnce(t *testing.T) {
	s := zzLedger(t)
	ats := []int64{1, 2, 3, 4, 5, 6, 7, 8}
	zzMustRegister(t, s, "p", ats...)
	points := s.Points()

	var claimOK, claimBusy int64
	var wg sync.WaitGroup
	for _, p := range points {
		point := p
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := s.Claim(point.ID); err == nil {
				atomic.AddInt64(&claimOK, 1)
			} else if errors.Is(err, ErrPointInFlight) {
				atomic.AddInt64(&claimBusy, 1)
			} else {
				t.Errorf("claim %s unexpected %v", point.ID, err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := s.Claim(point.ID); err == nil {
				atomic.AddInt64(&claimOK, 1)
			} else if errors.Is(err, ErrPointInFlight) {
				atomic.AddInt64(&claimBusy, 1)
			} else {
				t.Errorf("claim2 %s unexpected %v", point.ID, err)
			}
		}()
	}
	wg.Wait()
	if claimOK != int64(len(points)) || claimBusy != int64(len(points)) {
		t.Fatalf("claim ok=%d busy=%d, want %d each", claimOK, claimBusy, len(points))
	}

	var completeOK, completeDone int64
	for _, p := range points {
		point := p
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := s.Complete(point.ID, "r"); err == nil {
				atomic.AddInt64(&completeOK, 1)
			} else if errors.Is(err, ErrPointDone) {
				atomic.AddInt64(&completeDone, 1)
			} else {
				t.Errorf("complete %s unexpected %v", point.ID, err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := s.Complete(point.ID, "r"); err == nil {
				atomic.AddInt64(&completeOK, 1)
			} else if errors.Is(err, ErrPointDone) {
				atomic.AddInt64(&completeDone, 1)
			} else {
				t.Errorf("complete2 %s unexpected %v", point.ID, err)
			}
		}()
	}
	wg.Wait()
	if completeOK != int64(len(points)) || completeDone != int64(len(points)) {
		t.Fatalf("complete ok=%d done=%d, want %d each", completeOK, completeDone, len(points))
	}
	for _, p := range s.Points() {
		if p.State != PointDone || p.Result != "r" {
			t.Fatalf("point %s final = %+v", p.ID, p)
		}
	}
	if st := s.Stats(); st.PlannedPoints != len(points) || st.PlannedCompleted != len(points) {
		t.Fatalf("stats = %+v", st)
	}
}

func TestZZConcurrentSnapshotWithWriters(t *testing.T) {
	s := zzLedger(t)
	zzMustRegister(t, s, "p", 100, 200)
	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 4000; i++ {
			key := fmt.Sprintf("writer-key-%d", i%16)
			at := []int64{100, 200}[i%2]
			if _, err := s.ManualTrigger("p", at, key); err != nil {
				t.Errorf("writer trigger: %v", err)
				return
			}
		}
	}()

	var snapMu sync.Mutex
	snapshots := make([][]byte, 0, 200)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			data, err := s.Snapshot()
			if err != nil {
				t.Errorf("snapshot: %v", err)
				return
			}
			snapMu.Lock()
			snapshots = append(snapshots, append([]byte(nil), data...))
			snapMu.Unlock()
		}
	}()

	wg.Wait()

	snapMu.Lock()
	defer snapMu.Unlock()
	if len(snapshots) != 200 {
		t.Fatalf("captured %d snapshots, want 200", len(snapshots))
	}
	for i, data := range snapshots {
		restored := NewSchedulingTriggerDedup()
		if err := restored.Restore(data); err != nil {
			t.Fatalf("snapshot %d restores: %v", i, err)
		}
		if len(restored.Points()) != 2 {
			t.Fatalf("snapshot %d restored %d points", i, len(restored.Points()))
		}
	}
}
