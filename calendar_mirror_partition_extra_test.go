package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"
)

func bindExtra(t *testing.T, s *CalendarMirrorPartitionSync, partitionID string) {
	t.Helper()
	if err := s.BindCalendar(partitionID, "ext-cal"); err != nil {
		t.Fatalf("BindCalendar failed: %v", err)
	}
}

func mustLocalExtra(t *testing.T, s *CalendarMirrorPartitionSync, partitionID string, event LocalEvent) Event {
	t.Helper()
	created, err := s.AddLocalEvent(partitionID, event)
	if err != nil {
		t.Fatalf("AddLocalEvent failed: %v", err)
	}
	return created
}

func findEventByExternal(t *testing.T, s *CalendarMirrorPartitionSync, partitionID, externalID string) Event {
	t.Helper()
	for _, event := range s.ListEvents(partitionID) {
		if event.ExternalID == externalID {
			return event
		}
	}
	t.Fatalf("event with external id %q not found", externalID)
	return Event{}
}

func TestExtraBindEmptyIdentifiersAndConflict(t *testing.T) {
	s := NewCalendarMirrorPartitionSync()
	if !errors.Is(s.BindCalendar("", "ext-cal"), ErrInvalidPartition) {
		t.Fatal("empty partition must return ErrInvalidPartition")
	}
	if !errors.Is(s.BindCalendar("p", ""), ErrInvalidPartition) {
		t.Fatal("empty external calendar must return ErrInvalidPartition")
	}
	bindExtra(t, s, "p")
	if err := s.BindCalendar("p", "ext-cal"); err != nil {
		t.Fatalf("same calendar rebind must be idempotent: %v", err)
	}
	if !errors.Is(s.BindCalendar("p", "ext-other"), ErrAlreadyBound) {
		t.Fatal("rebind to another calendar must return ErrAlreadyBound")
	}
	if _, err := s.GetSyncState("missing"); !errors.Is(err, ErrPartitionNotFound) {
		t.Fatalf("missing partition state error = %v", err)
	}
}

func TestExtraDuplicatePullsAndRevisionRulesOneCard(t *testing.T) {
	s := NewCalendarMirrorPartitionSync()
	bindExtra(t, s, "p")

	batch := []ExternalEvent{
		{ExternalID: "ext-a", Revision: 1, Title: "A", StartUnix: 100, EndUnix: 200},
		{ExternalID: "ext-a", Revision: 1, Title: "A", StartUnix: 100, EndUnix: 200},
	}
	report, err := s.ApplyDelta("p", batch)
	if err != nil {
		t.Fatalf("duplicate batch failed: %v", err)
	}
	if report.Created != 1 || report.Skipped != 1 {
		t.Fatalf("duplicate batch report = %+v", report)
	}
	if events := s.ListEvents("p"); len(events) != 1 {
		t.Fatalf("after duplicate pull events = %d, want 1", len(events))
	}

	again, err := s.ApplyDelta("p", []ExternalEvent{batch[0]})
	if err != nil || again.Skipped != 1 || again.Created != 0 {
		t.Fatalf("same revision replay report = %+v err=%v", again, err)
	}

	updated, err := s.ApplyDelta("p", []ExternalEvent{
		{ExternalID: "ext-a", Revision: 2, Title: "A2", StartUnix: 150, EndUnix: 250, Notes: "n"},
	})
	if err != nil || updated.Updated != 1 {
		t.Fatalf("revision bump report = %+v err=%v", updated, err)
	}
	stale, err := s.ApplyDelta("p", []ExternalEvent{
		{ExternalID: "ext-a", Revision: 1, Title: "stale", StartUnix: 1, EndUnix: 2},
	})
	if err != nil || stale.Skipped != 1 {
		t.Fatalf("stale revision report = %+v err=%v", stale, err)
	}
	event := findEventByExternal(t, s, "p", "ext-a")
	if event.Revision != 2 || event.Title != "A2" || event.Notes != "n" {
		t.Fatalf("final event = %+v", event)
	}
	if events := s.ListEvents("p"); len(events) != 1 {
		t.Fatalf("identity (ext-a, rev) paths produced %d records", len(events))
	}
}

func TestExtraWhitelistOverwriteClearsMissingFieldsAndKeepsLocal(t *testing.T) {
	s := NewCalendarMirrorPartitionSync()
	bindExtra(t, s, "p")
	if _, err := s.ImportSnapshot("p", []ExternalEvent{
		{ExternalID: "ext-a", Revision: 1, Title: "T", StartUnix: 100, EndUnix: 200, Notes: "old-notes"},
	}); err != nil {
		t.Fatal(err)
	}
	event := findEventByExternal(t, s, "p", "ext-a")
	if err := s.SetLocalFields("p", event.LocalID, "purple", 7); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyDelta("p", []ExternalEvent{
		{ExternalID: "ext-a", Revision: 2},
	}); err != nil {
		t.Fatal(err)
	}
	after := findEventByExternal(t, s, "p", "ext-a")
	if after.Title != "" || after.StartUnix != 0 || after.EndUnix != 0 || after.Notes != "" {
		t.Fatalf("missing external fields must overwrite with zero values: %+v", after)
	}
	if after.Color != "purple" || after.Reminder != 7 {
		t.Fatalf("local fields must survive overwrite: %+v", after)
	}
}

func TestExtraConvertedEventProtectedFromDeleteDeltaAndRebuild(t *testing.T) {
	s := NewCalendarMirrorPartitionSync()
	bindExtra(t, s, "p")
	if _, err := s.ImportSnapshot("p", []ExternalEvent{
		{ExternalID: "ext-a", Revision: 1, Title: "Mirror meeting", StartUnix: 100, EndUnix: 200, Notes: "keep-me"},
	}); err != nil {
		t.Fatal(err)
	}
	mirror := findEventByExternal(t, s, "p", "ext-a")
	if err := s.ConvertToLocal("p", mirror.LocalID); err != nil {
		t.Fatalf("ConvertToLocal failed: %v", err)
	}
	if err := s.ConvertToLocal("p", mirror.LocalID); err != nil {
		t.Fatalf("converting an already local event must be idempotent: %v", err)
	}

	if err := s.DeleteMirrored("p", "ext-a"); err != nil {
		t.Fatalf("delete after conversion must be a no-op: %v", err)
	}
	if err := s.DeleteMirrored("p", "ext-a"); err != nil {
		t.Fatalf("repeated delete after conversion must be a no-op: %v", err)
	}

	delta, err := s.ApplyDelta("p", []ExternalEvent{
		{ExternalID: "ext-a", Revision: 9, Title: "External tries to overwrite", StartUnix: 1, EndUnix: 2},
	})
	if err != nil || delta.Skipped != 1 {
		t.Fatalf("delta against converted identity = %+v err=%v", delta, err)
	}

	rebuild, err := s.RebuildMirror("p", []ExternalEvent{
		{ExternalID: "ext-a", Revision: 9, Title: "Snapshot tries to re-mirror", StartUnix: 1, EndUnix: 2},
		{ExternalID: "ext-b", Revision: 1, Title: "New mirror", StartUnix: 300, EndUnix: 400},
	})
	if err != nil {
		t.Fatalf("RebuildMirror failed: %v", err)
	}
	if rebuild.Mirrored != 1 || rebuild.LocalKept != 1 {
		t.Fatalf("rebuild report = %+v, want Mirrored=1 LocalKept=1", rebuild)
	}

	events := s.ListEvents("p")
	if len(events) != 2 {
		t.Fatalf("events = %d, want converted local + ext-b mirror", len(events))
	}
	var converted *Event
	externalCounts := map[string]int{}
	for i := range events {
		event := events[i]
		externalCounts[event.ExternalID]++
		if event.ExternalID == "ext-a" {
			converted = &events[i]
		}
	}
	if externalCounts["ext-a"] != 1 || externalCounts["ext-b"] != 1 {
		t.Fatalf("external id multiplicity = %v", externalCounts)
	}
	if converted == nil || converted.Source != sourceLocal || converted.Deleted {
		t.Fatalf("converted event = %+v", converted)
	}
	if converted.Title != "Mirror meeting" || converted.Revision != 1 || converted.Notes != "keep-me" {
		t.Fatalf("converted local record was overwritten: %+v", converted)
	}
	ownership, err := s.ExplainOwnership("p", converted.LocalID)
	if err != nil {
		t.Fatal(err)
	}
	if ownership.Source != sourceLocal || ownership.Reason != reasonLocalOnly ||
		ownership.ExternalID != "ext-a" || ownership.Revision != 1 || ownership.Deleted {
		t.Fatalf("ownership = %+v", ownership)
	}
	state, err := s.GetSyncState("p")
	if err != nil {
		t.Fatal(err)
	}
	if state.Mirrored != 1 || state.LocalOnly != 1 || state.Tombstones != 0 {
		t.Fatalf("state = %+v", state)
	}
}

func TestExtraFailedRebuildIsAtomicAndWholeSnapshotValidated(t *testing.T) {
	s := NewCalendarMirrorPartitionSync()
	bindExtra(t, s, "p")
	mustLocalExtra(t, s, "p", LocalEvent{LocalID: "local-1", Title: "手建", StartUnix: 10, EndUnix: 20})
	if _, err := s.ImportSnapshot("p", []ExternalEvent{
		{ExternalID: "ext-a", Revision: 1, Title: "A", StartUnix: 100, EndUnix: 200},
	}); err != nil {
		t.Fatal(err)
	}
	before := s.ListEvents("p")
	beforeState, err := s.GetSyncState("p")
	if err != nil {
		t.Fatal(err)
	}

	bad := []ExternalEvent{
		{ExternalID: "ext-good", Revision: 1, Title: "Good", StartUnix: 1, EndUnix: 2},
		{ExternalID: "ext-bad-time", Revision: 1, Title: "Bad time", StartUnix: 300, EndUnix: 200},
		{ExternalID: "", Revision: 1, Title: "Missing id", StartUnix: 1, EndUnix: 2},
	}
	if _, err := s.RebuildMirror("p", bad); !errors.Is(err, ErrInvalidSnapshot) {
		t.Fatalf("bad rebuild error = %v, want ErrInvalidSnapshot", err)
	}
	after := s.ListEvents("p")
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("partition changed after failed rebuild:\nbefore=%+v\nafter=%+v", before, after)
	}
	afterState, err := s.GetSyncState("p")
	if err != nil {
		t.Fatal(err)
	}
	if afterState != beforeState {
		t.Fatalf("state changed after failed rebuild: before=%+v after=%+v", beforeState, afterState)
	}
}

func TestExtraImportBatchValidationIsAtomic(t *testing.T) {
	s := NewCalendarMirrorPartitionSync()
	bindExtra(t, s, "p")
	if _, err := s.ImportSnapshot("p", []ExternalEvent{
		{ExternalID: "ext-a", Revision: 1, Title: "A", StartUnix: 100, EndUnix: 200},
	}); err != nil {
		t.Fatal(err)
	}
	_, err := s.ImportSnapshot("p", []ExternalEvent{
		{ExternalID: "ext-b", Revision: 1, Title: "B", StartUnix: 1, EndUnix: 2},
		{ExternalID: "ext-c", Revision: 1, Title: "C", StartUnix: 300, EndUnix: 200},
	})
	if !errors.Is(err, ErrInvalidEvent) {
		t.Fatalf("malformed import error = %v, want ErrInvalidEvent", err)
	}
	if events := s.ListEvents("p"); len(events) != 1 || events[0].ExternalID != "ext-a" {
		t.Fatalf("failed batch must not partially apply: %+v", events)
	}
}

func TestExtraListReturnsCopiesAndStableOrder(t *testing.T) {
	s := NewCalendarMirrorPartitionSync()
	bindExtra(t, s, "p")
	mustLocalExtra(t, s, "p", LocalEvent{LocalID: "zz-local", Title: "Z", StartUnix: 1, EndUnix: 2})
	mustLocalExtra(t, s, "p", LocalEvent{LocalID: "aa-local", Title: "A", StartUnix: 1, EndUnix: 2})
	if _, err := s.ImportSnapshot("p", []ExternalEvent{
		{ExternalID: "ext-a", Revision: 1, Title: "M", StartUnix: 1, EndUnix: 2},
	}); err != nil {
		t.Fatal(err)
	}

	first := s.ListEvents("p")
	second := s.ListEvents("p")
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("repeated queries diverge:\nfirst=%+v\nsecond=%+v", first, second)
	}
	for i := 1; i < len(first); i++ {
		if first[i-1].LocalID >= first[i].LocalID {
			t.Fatalf("events not sorted by LocalID: %q before %q", first[i-1].LocalID, first[i].LocalID)
		}
	}
	first[0].Title = "MUTATED-CALLER-COPY"
	first[0].Color = "hacked"
	again := s.ListEvents("p")
	for _, event := range again {
		if event.Title == "MUTATED-CALLER-COPY" || event.Color == "hacked" {
			t.Fatalf("returned slice aliases stored state: %+v", event)
		}
	}

	locals := s.ListLocalOnly("p")
	if len(locals) != 2 || locals[0].LocalID != "aa-local" || locals[1].LocalID != "zz-local" {
		t.Fatalf("ListLocalOnly order/contents = %+v", locals)
	}
}

func TestExtraTombstoneOwnershipAndIdempotentDelete(t *testing.T) {
	s := NewCalendarMirrorPartitionSync()
	bindExtra(t, s, "p")
	if _, err := s.ImportSnapshot("p", []ExternalEvent{
		{ExternalID: "ext-a", Revision: 4, Title: "A", StartUnix: 100, EndUnix: 200},
	}); err != nil {
		t.Fatal(err)
	}
	event := findEventByExternal(t, s, "p", "ext-a")
	if err := s.DeleteMirrored("p", "ext-a"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteMirrored("p", "ext-a"); err != nil {
		t.Fatalf("delete must be idempotent: %v", err)
	}
	ownership, err := s.ExplainOwnership("p", event.LocalID)
	if err != nil {
		t.Fatal(err)
	}
	if !ownership.Deleted || ownership.Source != sourceMirrored ||
		ownership.ExternalID != "ext-a" || ownership.Revision != 4 || ownership.Reason == "" {
		t.Fatalf("tombstone ownership = %+v", ownership)
	}
	state, _ := s.GetSyncState("p")
	if state.Tombstones != 1 || state.Mirrored != 0 {
		t.Fatalf("state = %+v", state)
	}
	if err := s.DeleteMirrored("p", "never-seen"); err != nil {
		t.Fatalf("delete unknown external id must be nil: %v", err)
	}
}

func TestExtraConcurrentRebuildAndDeltaKeepsInvariants(t *testing.T) {
	s := NewCalendarMirrorPartitionSync()
	bindExtra(t, s, "p")
	mustLocalExtra(t, s, "p", LocalEvent{LocalID: "local-keep", Title: "手建", StartUnix: 1, EndUnix: 2})

	var workers sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		workers.Add(2)
		go func(worker int) {
			defer workers.Done()
			snapshot := []ExternalEvent{
				{ExternalID: "ext-shared", Revision: int64(worker + 1), Title: "snap", StartUnix: 1, EndUnix: 2},
				{ExternalID: "ext-snap-" + string(rune('a'+worker%3)), Revision: 1, Title: "snap-x", StartUnix: 1, EndUnix: 2},
			}
			if _, err := s.RebuildMirror("p", snapshot); err != nil {
				t.Errorf("concurrent rebuild failed: %v", err)
			}
		}(worker)
		go func(worker int) {
			defer workers.Done()
			deltas := []ExternalEvent{
				{ExternalID: "ext-delta-" + string(rune('a'+worker%4)), Revision: int64(worker + 1), Title: "delta", StartUnix: 1, EndUnix: 2},
				{ExternalID: "ext-shared", Revision: int64(worker + 100), Title: "delta-shared", StartUnix: 1, EndUnix: 2},
			}
			if _, err := s.ApplyDelta("p", deltas); err != nil {
				t.Errorf("concurrent delta failed: %v", err)
			}
		}(worker)
	}

	stop := make(chan struct{})
	var readers sync.WaitGroup
	readers.Add(1)
	go func() {
		defer readers.Done()
		for {
			select {
			case <-stop:
				return
			default:
				_ = s.ListEvents("p")
				_, _ = s.GetSyncState("p")
			}
		}
	}()

	workers.Wait()
	close(stop)
	readers.Wait()

	events := s.ListEvents("p")
	second := s.ListEvents("p")
	if !reflect.DeepEqual(events, second) {
		t.Fatal("concurrent workload left unstable query results")
	}
	state, err := s.GetSyncState("p")
	if err != nil {
		t.Fatal(err)
	}
	if state.Mirrored+state.LocalOnly+state.Tombstones != len(events) {
		t.Fatalf("counts %+v do not match %d events", state, len(events))
	}
	mirrorExternal := map[string]int{}
	for _, event := range events {
		if event.Source == sourceMirrored && !event.Deleted {
			mirrorExternal[event.ExternalID]++
		}
	}
	for externalID, count := range mirrorExternal {
		if count != 1 {
			t.Fatalf("external id %q has %d active mirror records, want 1", externalID, count)
		}
	}
	if state.LocalOnly != 1 {
		t.Fatalf("hand-built local event must survive all rebuilds, state=%+v", state)
	}
}
