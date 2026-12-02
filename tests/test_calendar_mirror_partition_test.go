package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-calendar-08"
)

func mustBind(t *testing.T, s *impl.CalendarMirrorPartitionSync, partitionID, externalCalendar string) {
	t.Helper()
	if err := s.BindCalendar(partitionID, externalCalendar); err != nil {
		t.Fatalf("BindCalendar(%q, %q) failed: %v", partitionID, externalCalendar, err)
	}
}

func mustLocal(t *testing.T, s *impl.CalendarMirrorPartitionSync, partitionID string, event impl.LocalEvent) impl.Event {
	t.Helper()
	created, err := s.AddLocalEvent(partitionID, event)
	if err != nil {
		t.Fatalf("AddLocalEvent(%q, %+v) failed: %v", partitionID, event, err)
	}
	return created
}

func mustImport(t *testing.T, s *impl.CalendarMirrorPartitionSync, partitionID string, events []impl.ExternalEvent) impl.ImportReport {
	t.Helper()
	report, err := s.ImportSnapshot(partitionID, events)
	if err != nil {
		t.Fatalf("ImportSnapshot(%q, %d events) failed: %v", partitionID, len(events), err)
	}
	return report
}

func TestBindCalendarBindsOnce(t *testing.T) {
	s := impl.NewCalendarMirrorPartitionSync()
	mustBind(t, s, "part-1", "ext-cal")

	state, err := s.GetSyncState("part-1")
	if err != nil {
		t.Fatalf("GetSyncState failed: %v", err)
	}
	if state.PartitionID != "part-1" || state.ExternalCalendar != "ext-cal" || state.State != "synced" {
		t.Fatalf("state = %+v", state)
	}
	mustBind(t, s, "part-1", "ext-cal")
	if err := s.BindCalendar("part-1", "ext-other"); !errors.Is(err, impl.ErrAlreadyBound) {
		t.Fatalf("rebind error = %v, want ErrAlreadyBound", err)
	}
	if err := s.BindCalendar("", "ext-cal"); !errors.Is(err, impl.ErrInvalidPartition) {
		t.Fatalf("empty partition error = %v, want ErrInvalidPartition", err)
	}
}

func TestImportSnapshotCreatesAndDeduplicates(t *testing.T) {
	s := impl.NewCalendarMirrorPartitionSync()
	mustBind(t, s, "part-1", "ext-cal")
	events := []impl.ExternalEvent{
		{ExternalID: "ext-a", Revision: 1, Title: "A", StartUnix: 100, EndUnix: 200},
		{ExternalID: "ext-b", Revision: 1, Title: "B", StartUnix: 300, EndUnix: 400},
	}

	first := mustImport(t, s, "part-1", events)
	if first.Created != 2 || first.Total != 2 {
		t.Fatalf("first import = %+v", first)
	}
	second := mustImport(t, s, "part-1", events)
	if second.Created != 0 || second.Skipped != 2 || second.Total != 2 {
		t.Fatalf("second import = %+v", second)
	}
	if got := len(s.ListEvents("part-1")); got != 2 {
		t.Fatalf("event count = %d, want 2", got)
	}
	state, err := s.GetSyncState("part-1")
	if err != nil {
		t.Fatalf("GetSyncState failed: %v", err)
	}
	if state.Mirrored != 2 || state.LocalOnly != 0 {
		t.Fatalf("state = %+v", state)
	}
}

func TestAddLocalEventSurvivesImportSnapshot(t *testing.T) {
	s := impl.NewCalendarMirrorPartitionSync()
	mustBind(t, s, "part-1", "ext-cal")
	local := mustLocal(t, s, "part-1", impl.LocalEvent{
		LocalID: "local-1", Title: "手建日程", StartUnix: 10, EndUnix: 20, Color: "blue", Reminder: 5,
	})
	if local.Source != "local" || local.LocalID != "local-1" {
		t.Fatalf("local event = %+v", local)
	}
	mustImport(t, s, "part-1", []impl.ExternalEvent{
		{ExternalID: "ext-a", Revision: 1, Title: "A", StartUnix: 100, EndUnix: 200},
	})

	locals := s.ListLocalOnly("part-1")
	if len(locals) != 1 || locals[0].LocalID != "local-1" || locals[0].Deleted {
		t.Fatalf("local only = %+v", locals)
	}
	state, err := s.GetSyncState("part-1")
	if err != nil {
		t.Fatalf("GetSyncState failed: %v", err)
	}
	if state.Mirrored != 1 || state.LocalOnly != 1 {
		t.Fatalf("state = %+v", state)
	}
}

func TestApplyDeltaUpdatesWhitelistedFields(t *testing.T) {
	s := impl.NewCalendarMirrorPartitionSync()
	mustBind(t, s, "part-1", "ext-cal")
	mustImport(t, s, "part-1", []impl.ExternalEvent{
		{ExternalID: "ext-a", Revision: 1, Title: "A", StartUnix: 100, EndUnix: 200, Notes: "n1"},
	})

	report, err := s.ApplyDelta("part-1", []impl.ExternalEvent{
		{ExternalID: "ext-a", Revision: 2, Title: "A2", StartUnix: 150, EndUnix: 250, Notes: "n2"},
	})
	if err != nil {
		t.Fatalf("ApplyDelta failed: %v", err)
	}
	if report.Updated != 1 || report.Created != 0 {
		t.Fatalf("report = %+v", report)
	}
	events := s.ListEvents("part-1")
	if len(events) != 1 {
		t.Fatalf("event count = %d, want 1", len(events))
	}
	event := events[0]
	if event.Title != "A2" || event.StartUnix != 150 || event.EndUnix != 250 || event.Notes != "n2" || event.Revision != 2 {
		t.Fatalf("updated event = %+v", event)
	}
}

func TestApplyDeltaPreservesLocalFields(t *testing.T) {
	s := impl.NewCalendarMirrorPartitionSync()
	mustBind(t, s, "part-1", "ext-cal")
	mustImport(t, s, "part-1", []impl.ExternalEvent{
		{ExternalID: "ext-a", Revision: 1, Title: "A", StartUnix: 100, EndUnix: 200},
	})
	events := s.ListEvents("part-1")
	if len(events) != 1 {
		t.Fatalf("event count = %d, want 1", len(events))
	}
	if err := s.SetLocalFields("part-1", events[0].LocalID, "red", 15); err != nil {
		t.Fatalf("SetLocalFields failed: %v", err)
	}

	if _, err := s.ApplyDelta("part-1", []impl.ExternalEvent{
		{ExternalID: "ext-a", Revision: 2, Title: "A2", StartUnix: 120, EndUnix: 220},
	}); err != nil {
		t.Fatalf("ApplyDelta failed: %v", err)
	}
	events = s.ListEvents("part-1")
	if len(events) != 1 || events[0].Color != "red" || events[0].Reminder != 15 {
		t.Fatalf("event after delta = %+v", events)
	}
}

func TestApplyDeltaSameRevisionSkipped(t *testing.T) {
	s := impl.NewCalendarMirrorPartitionSync()
	mustBind(t, s, "part-1", "ext-cal")
	events := []impl.ExternalEvent{
		{ExternalID: "ext-a", Revision: 1, Title: "A", StartUnix: 100, EndUnix: 200},
	}
	mustImport(t, s, "part-1", events)

	report, err := s.ApplyDelta("part-1", events)
	if err != nil {
		t.Fatalf("ApplyDelta failed: %v", err)
	}
	if report.Created != 0 || report.Updated != 0 || report.Skipped != 1 {
		t.Fatalf("report = %+v, want one skipped", report)
	}
	if got := len(s.ListEvents("part-1")); got != 1 {
		t.Fatalf("event count = %d, want 1", got)
	}
}

func TestApplyDeltaIgnoresStaleRevision(t *testing.T) {
	s := impl.NewCalendarMirrorPartitionSync()
	mustBind(t, s, "part-1", "ext-cal")
	mustImport(t, s, "part-1", []impl.ExternalEvent{
		{ExternalID: "ext-a", Revision: 2, Title: "A2", StartUnix: 100, EndUnix: 200},
	})

	report, err := s.ApplyDelta("part-1", []impl.ExternalEvent{
		{ExternalID: "ext-a", Revision: 1, Title: "A1", StartUnix: 100, EndUnix: 200},
	})
	if err != nil {
		t.Fatalf("ApplyDelta failed: %v", err)
	}
	if report.Skipped != 1 || report.Updated != 0 {
		t.Fatalf("report = %+v, want one skipped", report)
	}
	events := s.ListEvents("part-1")
	if len(events) != 1 || events[0].Title != "A2" || events[0].Revision != 2 {
		t.Fatalf("event = %+v, want revision 2 kept", events)
	}
}

func TestDeleteMirroredCreatesTombstone(t *testing.T) {
	s := impl.NewCalendarMirrorPartitionSync()
	mustBind(t, s, "part-1", "ext-cal")
	mustImport(t, s, "part-1", []impl.ExternalEvent{
		{ExternalID: "ext-a", Revision: 1, Title: "A", StartUnix: 100, EndUnix: 200},
	})

	if err := s.DeleteMirrored("part-1", "ext-a"); err != nil {
		t.Fatalf("DeleteMirrored failed: %v", err)
	}
	if err := s.DeleteMirrored("part-1", "ext-a"); err != nil {
		t.Fatalf("repeated DeleteMirrored failed: %v", err)
	}
	state, err := s.GetSyncState("part-1")
	if err != nil {
		t.Fatalf("GetSyncState failed: %v", err)
	}
	if state.Tombstones != 1 || state.Mirrored != 0 {
		t.Fatalf("state = %+v, want one tombstone", state)
	}
	events := s.ListEvents("part-1")
	if len(events) != 1 || !events[0].Deleted {
		t.Fatalf("events = %+v, want one tombstone", events)
	}
}

func TestDeleteMirroredLeavesLocalOnly(t *testing.T) {
	s := impl.NewCalendarMirrorPartitionSync()
	mustBind(t, s, "part-1", "ext-cal")
	mustLocal(t, s, "part-1", impl.LocalEvent{
		LocalID: "local-1", ExternalID: "ext-a", Title: "本地保留", StartUnix: 10, EndUnix: 20,
	})

	if err := s.DeleteMirrored("part-1", "ext-a"); err != nil {
		t.Fatalf("DeleteMirrored failed: %v", err)
	}
	locals := s.ListLocalOnly("part-1")
	if len(locals) != 1 || locals[0].Deleted {
		t.Fatalf("local only = %+v, want untouched", locals)
	}
	state, err := s.GetSyncState("part-1")
	if err != nil {
		t.Fatalf("GetSyncState failed: %v", err)
	}
	if state.Tombstones != 0 {
		t.Fatalf("state = %+v, want no tombstone", state)
	}
}

func TestRebuildMirrorReplacesAndKeepsLocal(t *testing.T) {
	s := impl.NewCalendarMirrorPartitionSync()
	mustBind(t, s, "part-1", "ext-cal")
	mustImport(t, s, "part-1", []impl.ExternalEvent{
		{ExternalID: "ext-a", Revision: 1, Title: "A", StartUnix: 100, EndUnix: 200},
		{ExternalID: "ext-b", Revision: 1, Title: "B", StartUnix: 300, EndUnix: 400},
	})
	mustLocal(t, s, "part-1", impl.LocalEvent{
		LocalID: "local-1", Title: "手建日程", StartUnix: 10, EndUnix: 20,
	})

	report, err := s.RebuildMirror("part-1", []impl.ExternalEvent{
		{ExternalID: "ext-a", Revision: 2, Title: "A2", StartUnix: 110, EndUnix: 210},
		{ExternalID: "ext-c", Revision: 1, Title: "C", StartUnix: 500, EndUnix: 600},
	})
	if err != nil {
		t.Fatalf("RebuildMirror failed: %v", err)
	}
	if report.Mirrored != 2 || report.LocalKept != 1 || report.Removed != 1 {
		t.Fatalf("report = %+v", report)
	}
	events := s.ListEvents("part-1")
	if len(events) != 3 {
		t.Fatalf("event count = %d, want 3", len(events))
	}
	byExternal := make(map[string]impl.Event)
	for _, event := range events {
		byExternal[event.ExternalID] = event
	}
	if byExternal["ext-a"].Title != "A2" || byExternal["ext-a"].Revision != 2 {
		t.Fatalf("ext-a = %+v", byExternal["ext-a"])
	}
	if _, found := byExternal["ext-b"]; found {
		t.Fatalf("ext-b should be removed by rebuild")
	}
	if byExternal["ext-c"].Title != "C" {
		t.Fatalf("ext-c = %+v", byExternal["ext-c"])
	}
	if locals := s.ListLocalOnly("part-1"); len(locals) != 1 || locals[0].LocalID != "local-1" {
		t.Fatalf("local only = %+v", locals)
	}
	state, err := s.GetSyncState("part-1")
	if err != nil {
		t.Fatalf("GetSyncState failed: %v", err)
	}
	if state.Mirrored != 2 || state.LocalOnly != 1 {
		t.Fatalf("state = %+v", state)
	}
}

func TestRebuildMirrorInvalidSnapshotKeepsPartition(t *testing.T) {
	s := impl.NewCalendarMirrorPartitionSync()
	mustBind(t, s, "part-1", "ext-cal")
	mustImport(t, s, "part-1", []impl.ExternalEvent{
		{ExternalID: "ext-a", Revision: 1, Title: "A", StartUnix: 100, EndUnix: 200},
	})
	before := s.ListEvents("part-1")

	_, err := s.RebuildMirror("part-1", []impl.ExternalEvent{
		{ExternalID: "ext-b", Revision: 1, Title: "B", StartUnix: 300, EndUnix: 200},
	})
	if !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("RebuildMirror error = %v, want ErrInvalidSnapshot", err)
	}
	after := s.ListEvents("part-1")
	if len(after) != len(before) || len(after) != 1 {
		t.Fatalf("events after failed rebuild = %+v", after)
	}
	if after[0].LocalID != before[0].LocalID || after[0].Title != "A" || after[0].Revision != 1 {
		t.Fatalf("event after failed rebuild = %+v, want unchanged", after[0])
	}
}

func TestExplainOwnershipReportsSources(t *testing.T) {
	s := impl.NewCalendarMirrorPartitionSync()
	mustBind(t, s, "part-1", "ext-cal")
	mustImport(t, s, "part-1", []impl.ExternalEvent{
		{ExternalID: "ext-a", Revision: 3, Title: "A", StartUnix: 100, EndUnix: 200},
	})
	local := mustLocal(t, s, "part-1", impl.LocalEvent{
		LocalID: "local-1", Title: "手建", StartUnix: 10, EndUnix: 20,
	})
	mirrored := s.ListEvents("part-1")[0]
	if mirrored.Source != "mirrored" {
		mirrored = s.ListEvents("part-1")[1]
	}

	mirrorOwnership, err := s.ExplainOwnership("part-1", mirrored.LocalID)
	if err != nil {
		t.Fatalf("ExplainOwnership(mirrored) failed: %v", err)
	}
	if mirrorOwnership.Source != "mirrored" || mirrorOwnership.ExternalID != "ext-a" ||
		mirrorOwnership.Revision != 3 || mirrorOwnership.Reason != "mirrored" {
		t.Fatalf("mirrored ownership = %+v", mirrorOwnership)
	}
	localOwnership, err := s.ExplainOwnership("part-1", local.LocalID)
	if err != nil {
		t.Fatalf("ExplainOwnership(local) failed: %v", err)
	}
	if localOwnership.Source != "local" || localOwnership.Reason != "local_only" {
		t.Fatalf("local ownership = %+v", localOwnership)
	}
	if _, err := s.ExplainOwnership("part-1", "ghost"); !errors.Is(err, impl.ErrEventNotFound) {
		t.Fatalf("unknown event error = %v, want ErrEventNotFound", err)
	}
}

func TestConvertToLocalChangesOwnership(t *testing.T) {
	s := impl.NewCalendarMirrorPartitionSync()
	mustBind(t, s, "part-1", "ext-cal")
	mustImport(t, s, "part-1", []impl.ExternalEvent{
		{ExternalID: "ext-a", Revision: 2, Title: "A", StartUnix: 100, EndUnix: 200},
	})
	events := s.ListEvents("part-1")
	if len(events) != 1 {
		t.Fatalf("event count = %d, want 1", len(events))
	}
	if err := s.ConvertToLocal("part-1", events[0].LocalID); err != nil {
		t.Fatalf("ConvertToLocal failed: %v", err)
	}
	ownership, err := s.ExplainOwnership("part-1", events[0].LocalID)
	if err != nil {
		t.Fatalf("ExplainOwnership failed: %v", err)
	}
	if ownership.Source != "local" || ownership.Reason != "local_only" {
		t.Fatalf("ownership = %+v", ownership)
	}
	state, err := s.GetSyncState("part-1")
	if err != nil {
		t.Fatalf("GetSyncState failed: %v", err)
	}
	if state.Mirrored != 0 || state.LocalOnly != 1 {
		t.Fatalf("state = %+v", state)
	}
}

func TestGetSyncStateCounts(t *testing.T) {
	s := impl.NewCalendarMirrorPartitionSync()
	mustBind(t, s, "part-1", "ext-cal")
	mustImport(t, s, "part-1", []impl.ExternalEvent{
		{ExternalID: "ext-a", Revision: 1, Title: "A", StartUnix: 100, EndUnix: 200},
		{ExternalID: "ext-b", Revision: 1, Title: "B", StartUnix: 300, EndUnix: 400},
	})
	mustLocal(t, s, "part-1", impl.LocalEvent{LocalID: "local-1", Title: "手建", StartUnix: 10, EndUnix: 20})
	if err := s.DeleteMirrored("part-1", "ext-b"); err != nil {
		t.Fatalf("DeleteMirrored failed: %v", err)
	}

	state, err := s.GetSyncState("part-1")
	if err != nil {
		t.Fatalf("GetSyncState failed: %v", err)
	}
	if state.Mirrored != 1 || state.LocalOnly != 1 || state.Tombstones != 1 {
		t.Fatalf("state = %+v", state)
	}
	if state.State != "synced" {
		t.Fatalf("partition state = %q, want synced", state.State)
	}
}

func TestPartitionRequiredBeforeSync(t *testing.T) {
	s := impl.NewCalendarMirrorPartitionSync()
	if _, err := s.ImportSnapshot("ghost", nil); !errors.Is(err, impl.ErrPartitionNotFound) {
		t.Fatalf("ImportSnapshot error = %v, want ErrPartitionNotFound", err)
	}
	if _, err := s.ApplyDelta("ghost", nil); !errors.Is(err, impl.ErrPartitionNotFound) {
		t.Fatalf("ApplyDelta error = %v, want ErrPartitionNotFound", err)
	}
	if err := s.DeleteMirrored("ghost", "ext-a"); !errors.Is(err, impl.ErrPartitionNotFound) {
		t.Fatalf("DeleteMirrored error = %v, want ErrPartitionNotFound", err)
	}
	if _, err := s.AddLocalEvent("ghost", impl.LocalEvent{LocalID: "local-1"}); !errors.Is(err, impl.ErrPartitionNotFound) {
		t.Fatalf("AddLocalEvent error = %v, want ErrPartitionNotFound", err)
	}
	if _, err := s.GetSyncState("ghost"); !errors.Is(err, impl.ErrPartitionNotFound) {
		t.Fatalf("GetSyncState error = %v, want ErrPartitionNotFound", err)
	}
	if _, err := s.RebuildMirror("ghost", nil); !errors.Is(err, impl.ErrPartitionNotFound) {
		t.Fatalf("RebuildMirror error = %v, want ErrPartitionNotFound", err)
	}
}
