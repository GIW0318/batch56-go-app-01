package task

import (
	"errors"
	"strings"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-geo-09"
)

func geoDraft(device, fence, direction string, version int, evidence string) impl.EventDraft {
	return impl.EventDraft{
		DeviceID:     device,
		FenceID:      fence,
		Direction:    direction,
		StateVersion: version,
		Evidence:     evidence,
	}
}

func mustEmit(t *testing.T, l *impl.GeoEventVersionLedger, d impl.EventDraft) impl.GeoEvent {
	t.Helper()
	result, err := l.EmitEvent(d)
	if err != nil {
		t.Fatalf("emit event: %v", err)
	}
	if !result.Created {
		t.Fatalf("expected new event, got %+v", result)
	}
	return result.Event
}

func TestExplainKeyIncludesStateVersion(t *testing.T) {
	l := impl.NewGeoEventVersionLedger()
	first, err := l.ExplainKey(geoDraft("dev-1", "fence-1", impl.DirectionEnter, 1, "gps-a"))
	if err != nil {
		t.Fatalf("explain key: %v", err)
	}
	second, err := l.ExplainKey(geoDraft("dev-1", "fence-1", impl.DirectionEnter, 2, "gps-a"))
	if err != nil {
		t.Fatalf("explain key: %v", err)
	}
	if first == second {
		t.Fatalf("state version must be part of the idempotency key")
	}
	for _, part := range []string{"dev-1", "fence-1", impl.DirectionEnter} {
		if !strings.Contains(first, part) {
			t.Fatalf("key %q does not contain %q", first, part)
		}
	}
}

func TestEmitEventRejectsInvalidDraft(t *testing.T) {
	l := impl.NewGeoEventVersionLedger()
	if _, err := l.EmitEvent(geoDraft("", "fence-1", impl.DirectionEnter, 1, "gps")); !errors.Is(err, impl.ErrInvalidEvent) {
		t.Fatalf("want ErrInvalidEvent, got %v", err)
	}
	if _, err := l.EmitEvent(geoDraft("dev-1", "fence-1", "sideways", 1, "gps")); !errors.Is(err, impl.ErrInvalidDirection) {
		t.Fatalf("want ErrInvalidDirection, got %v", err)
	}
}

func TestEmitEventCreatesFirstEvent(t *testing.T) {
	l := impl.NewGeoEventVersionLedger()
	event := mustEmit(t, l, geoDraft("dev-1", "fence-1", impl.DirectionEnter, 1, "gps-a"))
	if event.EventID == "" || event.State != impl.EventEmitted {
		t.Fatalf("unexpected event: %+v", event)
	}
	state, err := l.GetEventState("dev-1", "fence-1")
	if err != nil {
		t.Fatalf("get state: %v", err)
	}
	if state.StateVersion != 1 || state.Direction != impl.DirectionEnter || state.EventID != event.EventID {
		t.Fatalf("unexpected fence state: %+v", state)
	}
}

func TestEmitSameKeyOnlyOneEffectiveEvent(t *testing.T) {
	l := impl.NewGeoEventVersionLedger()
	first := mustEmit(t, l, geoDraft("dev-1", "fence-1", impl.DirectionEnter, 1, "gps-a"))
	result, err := l.EmitEvent(geoDraft("dev-1", "fence-1", impl.DirectionEnter, 1, "gps-a"))
	if err != nil {
		t.Fatalf("duplicate emit: %v", err)
	}
	if result.Created || !result.Duplicate {
		t.Fatalf("want duplicate result, got %+v", result)
	}
	if result.Event.EventID != first.EventID {
		t.Fatalf("duplicate must return the existing event")
	}
	events := l.ListEvents("dev-1", "fence-1")
	if len(events) != 1 {
		t.Fatalf("want 1 effective event, got %d", len(events))
	}
}

func TestEmitAdvancedVersionCreatesNewEvent(t *testing.T) {
	l := impl.NewGeoEventVersionLedger()
	mustEmit(t, l, geoDraft("dev-1", "fence-1", impl.DirectionEnter, 1, "gps-a"))
	mustEmit(t, l, geoDraft("dev-1", "fence-1", impl.DirectionExit, 2, "gps-b"))
	state, err := l.GetEventState("dev-1", "fence-1")
	if err != nil {
		t.Fatalf("get state: %v", err)
	}
	if state.StateVersion != 2 || state.Direction != impl.DirectionExit {
		t.Fatalf("state must advance, got %+v", state)
	}
}

func TestEmitSameVersionConflictingDirectionRejected(t *testing.T) {
	l := impl.NewGeoEventVersionLedger()
	mustEmit(t, l, geoDraft("dev-1", "fence-1", impl.DirectionEnter, 1, "gps-a"))
	if _, err := l.EmitEvent(geoDraft("dev-1", "fence-1", impl.DirectionExit, 1, "gps-b")); !errors.Is(err, impl.ErrVersionConflict) {
		t.Fatalf("want ErrVersionConflict, got %v", err)
	}
	state, err := l.GetEventState("dev-1", "fence-1")
	if err != nil {
		t.Fatalf("get state: %v", err)
	}
	if state.StateVersion != 1 || state.Direction != impl.DirectionEnter {
		t.Fatalf("conflicting event must not change state: %+v", state)
	}
}

func TestLowerVersionOnlyUpdatesEvidence(t *testing.T) {
	l := impl.NewGeoEventVersionLedger()
	mustEmit(t, l, geoDraft("dev-1", "fence-1", impl.DirectionEnter, 1, "gps-a"))
	mustEmit(t, l, geoDraft("dev-1", "fence-1", impl.DirectionExit, 2, "gps-b"))
	result, err := l.EmitEvent(geoDraft("dev-1", "fence-1", impl.DirectionExit, 1, "gps-late"))
	if err != nil {
		t.Fatalf("late emit: %v", err)
	}
	if !result.Stale || result.Created {
		t.Fatalf("want stale result, got %+v", result)
	}
	state, err := l.GetEventState("dev-1", "fence-1")
	if err != nil {
		t.Fatalf("get state: %v", err)
	}
	if state.StateVersion != 2 || state.Direction != impl.DirectionExit {
		t.Fatalf("late event must not change current state: %+v", state)
	}
	if len(state.Evidence) != 1 || state.Evidence[0] != "gps-late" {
		t.Fatalf("late evidence not recorded: %+v", state.Evidence)
	}
}

func TestDedupeEventDoesNotCreateEvent(t *testing.T) {
	l := impl.NewGeoEventVersionLedger()
	mustEmit(t, l, geoDraft("dev-1", "fence-1", impl.DirectionEnter, 1, "gps-a"))
	seen, err := l.DedupeEvent(geoDraft("dev-1", "fence-1", impl.DirectionEnter, 1, "gps-a"))
	if err != nil {
		t.Fatalf("dedupe: %v", err)
	}
	if !seen {
		t.Fatalf("existing key must be reported as duplicate")
	}
	fresh, err := l.DedupeEvent(geoDraft("dev-1", "fence-1", impl.DirectionExit, 2, "gps-b"))
	if err != nil {
		t.Fatalf("dedupe: %v", err)
	}
	if fresh {
		t.Fatalf("unknown key must not be reported as duplicate")
	}
	if got := l.EventCount(); got != 1 {
		t.Fatalf("dedupe must not create events, count=%d", got)
	}
}

func TestAckEventCountsDistinctDownstreams(t *testing.T) {
	l := impl.NewGeoEventVersionLedger()
	event := mustEmit(t, l, geoDraft("dev-1", "fence-1", impl.DirectionEnter, 1, "gps-a"))
	count, err := l.AckEvent(event.EventID, "downstream-a")
	if err != nil {
		t.Fatalf("ack: %v", err)
	}
	if count != 1 {
		t.Fatalf("want 1 ack, got %d", count)
	}
	count, err = l.AckEvent(event.EventID, "downstream-b")
	if err != nil {
		t.Fatalf("ack: %v", err)
	}
	if count != 2 {
		t.Fatalf("want 2 acks, got %d", count)
	}
	count, err = l.AckEvent(event.EventID, "downstream-a")
	if err != nil {
		t.Fatalf("repeat ack: %v", err)
	}
	if count != 2 {
		t.Fatalf("repeated ack must not count again, got %d", count)
	}
	replayed, err := l.ReplayEvent(event.EventID)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if replayed.State != impl.EventAcked {
		t.Fatalf("want acked state, got %q", replayed.State)
	}
}

func TestAckEventConcurrentSameDownstream(t *testing.T) {
	l := impl.NewGeoEventVersionLedger()
	event := mustEmit(t, l, geoDraft("dev-1", "fence-1", impl.DirectionEnter, 1, "gps-a"))
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := l.AckEvent(event.EventID, "downstream-a"); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent ack: %v", err)
	}
	count, err := l.AckCount(event.EventID)
	if err != nil {
		t.Fatalf("ack count: %v", err)
	}
	if count != 1 {
		t.Fatalf("same downstream must count once, got %d", count)
	}
}

func TestAckEventRejectsUnknownEvent(t *testing.T) {
	l := impl.NewGeoEventVersionLedger()
	if _, err := l.AckEvent("missing-event", "downstream-a"); !errors.Is(err, impl.ErrEventUnknown) {
		t.Fatalf("want ErrEventUnknown, got %v", err)
	}
}

func TestListDuplicatesTracksRepeatCount(t *testing.T) {
	l := impl.NewGeoEventVersionLedger()
	draft := geoDraft("dev-1", "fence-1", impl.DirectionEnter, 1, "gps-a")
	mustEmit(t, l, draft)
	for i := 0; i < 2; i++ {
		if _, err := l.EmitEvent(draft); err != nil {
			t.Fatalf("duplicate emit: %v", err)
		}
	}
	records := l.ListDuplicates()
	if len(records) != 1 {
		t.Fatalf("want 1 duplicate record, got %d", len(records))
	}
	if records[0].Count != 2 {
		t.Fatalf("want duplicate count 2, got %d", records[0].Count)
	}
}

func TestReverseEventAppendsAndKeepsOriginal(t *testing.T) {
	l := impl.NewGeoEventVersionLedger()
	original := mustEmit(t, l, geoDraft("dev-1", "fence-1", impl.DirectionEnter, 1, "gps-a"))
	reverse, err := l.ReverseEvent(original.EventID, "misjudged")
	if err != nil {
		t.Fatalf("reverse event: %v", err)
	}
	if reverse.ReverseOf != original.EventID || reverse.Direction != impl.DirectionExit {
		t.Fatalf("unexpected reverse event: %+v", reverse)
	}
	events := l.ListEvents("dev-1", "fence-1")
	if len(events) != 2 {
		t.Fatalf("want original and reverse event, got %d", len(events))
	}
	kept := false
	for _, event := range events {
		if event.EventID == original.EventID {
			kept = true
			if event.State != impl.EventReversed {
				t.Fatalf("original must be marked reversed, got %q", event.State)
			}
		}
	}
	if !kept {
		t.Fatalf("original event was deleted")
	}
}

func TestReverseEventTwiceRejected(t *testing.T) {
	l := impl.NewGeoEventVersionLedger()
	original := mustEmit(t, l, geoDraft("dev-1", "fence-1", impl.DirectionEnter, 1, "gps-a"))
	if _, err := l.ReverseEvent(original.EventID, "misjudged"); err != nil {
		t.Fatalf("first reverse: %v", err)
	}
	if _, err := l.ReverseEvent(original.EventID, "again"); !errors.Is(err, impl.ErrAlreadyReversed) {
		t.Fatalf("want ErrAlreadyReversed, got %v", err)
	}
}

func TestConcurrentEmitCreatesSingleEvent(t *testing.T) {
	l := impl.NewGeoEventVersionLedger()
	draft := geoDraft("dev-1", "fence-1", impl.DirectionEnter, 1, "gps-a")
	var wg sync.WaitGroup
	created := make(chan bool, 8)
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := l.EmitEvent(draft)
			if err != nil {
				errs <- err
				return
			}
			created <- result.Created
		}()
	}
	wg.Wait()
	close(created)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent emit: %v", err)
	}
	newCount := 0
	for isNew := range created {
		if isNew {
			newCount++
		}
	}
	if newCount != 1 {
		t.Fatalf("want exactly one created event, got %d", newCount)
	}
	if got := l.EventCount(); got != 1 {
		t.Fatalf("want one event record, got %d", got)
	}
}
