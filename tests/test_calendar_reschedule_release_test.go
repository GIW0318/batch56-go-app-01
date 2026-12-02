package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-calendar-05"
)

func newLedger(t *testing.T) *impl.CalendarRescheduleReleaseLedger {
	t.Helper()
	l := impl.NewCalendarRescheduleReleaseLedger()
	if l == nil {
		t.Fatalf("NewCalendarRescheduleReleaseLedger returned nil")
	}
	return l
}

func slotOf(start, end int64) impl.Interval {
	return impl.Interval{Start: start, End: end}
}

func mustCreateEvent(t *testing.T, l *impl.CalendarRescheduleReleaseLedger, eventID string, slot impl.Interval) impl.EventVersion {
	t.Helper()
	version, err := l.CreateEvent(eventID, slot)
	if err != nil {
		t.Fatalf("CreateEvent(%q, %+v) failed: %v", eventID, slot, err)
	}
	return version
}

func mustReschedule(t *testing.T, l *impl.CalendarRescheduleReleaseLedger, eventID string, slot impl.Interval) impl.RescheduleResult {
	t.Helper()
	result, err := l.Reschedule(eventID, slot)
	if err != nil {
		t.Fatalf("Reschedule(%q, %+v) failed: %v", eventID, slot, err)
	}
	return result
}

func versionOf(t *testing.T, l *impl.CalendarRescheduleReleaseLedger, eventID string, version int) impl.EventVersion {
	t.Helper()
	for _, candidate := range l.EventVersions(eventID) {
		if candidate.Version == version {
			return candidate
		}
	}
	t.Fatalf("event %q has no version %d", eventID, version)
	return impl.EventVersion{}
}

func countState(versions []impl.EventVersion, state string) int {
	count := 0
	for _, version := range versions {
		if version.State == state {
			count++
		}
	}
	return count
}

func TestCreateEventRejectsInvalidSlot(t *testing.T) {
	l := newLedger(t)
	if _, err := l.CreateEvent("ev-1", slotOf(20, 10)); !errors.Is(err, impl.ErrInvalidSlot) {
		t.Fatalf("reversed slot error = %v, want ErrInvalidSlot", err)
	}
	if _, err := l.CreateEvent("ev-1", slotOf(10, 10)); !errors.Is(err, impl.ErrInvalidSlot) {
		t.Fatalf("empty slot error = %v, want ErrInvalidSlot", err)
	}
}

func TestCreateEventRejectsDuplicate(t *testing.T) {
	l := newLedger(t)
	mustCreateEvent(t, l, "ev-1", slotOf(0, 10))
	if _, err := l.CreateEvent("ev-1", slotOf(20, 30)); !errors.Is(err, impl.ErrEventExists) {
		t.Fatalf("duplicate event error = %v, want ErrEventExists", err)
	}
}

func TestCreateEventRejectsConflict(t *testing.T) {
	l := newLedger(t)
	mustCreateEvent(t, l, "ev-1", slotOf(10, 20))
	if _, err := l.CreateEvent("ev-2", slotOf(15, 25)); !errors.Is(err, impl.ErrSlotConflict) {
		t.Fatalf("overlapping event error = %v, want ErrSlotConflict", err)
	}
	if versions := l.EventVersions("ev-2"); len(versions) != 0 {
		t.Fatalf("conflicting event versions = %+v, want none", versions)
	}
}

func TestRescheduleCreatesNewVersion(t *testing.T) {
	l := newLedger(t)
	mustCreateEvent(t, l, "ev-1", slotOf(10, 20))
	result := mustReschedule(t, l, "ev-1", slotOf(30, 40))
	if result.Seq != 1 || result.Active.Version != 2 || result.Active.State != impl.VersionActive {
		t.Fatalf("result = %+v, want sequence 1 with active version 2", result)
	}
	if result.PendingRelease.Version != 1 || result.PendingRelease.Acked {
		t.Fatalf("pending release = %+v, want unacknowledged version 1", result.PendingRelease)
	}
	pending := l.ListPendingReleases("ev-1")
	if len(pending) != 1 || pending[0].Version != 1 || pending[0].Slot != slotOf(10, 20) {
		t.Fatalf("pending releases = %+v, want version 1 on the old slot", pending)
	}
	if old := versionOf(t, l, "ev-1", 1); old.State != impl.VersionPendingRelease {
		t.Fatalf("old version state = %q, want %q", old.State, impl.VersionPendingRelease)
	}
	if fresh := versionOf(t, l, "ev-1", 2); fresh.State != impl.VersionActive {
		t.Fatalf("new version state = %q, want %q", fresh.State, impl.VersionActive)
	}
}

func TestRescheduleConflictKeepsOriginal(t *testing.T) {
	l := newLedger(t)
	mustCreateEvent(t, l, "ev-1", slotOf(10, 20))
	mustCreateEvent(t, l, "ev-2", slotOf(30, 40))
	if _, err := l.Reschedule("ev-1", slotOf(35, 45)); !errors.Is(err, impl.ErrSlotConflict) {
		t.Fatalf("conflicting reschedule error = %v, want ErrSlotConflict", err)
	}
	if versions := l.EventVersions("ev-1"); len(versions) != 1 || versions[0].State != impl.VersionActive {
		t.Fatalf("versions after conflict = %+v, want the original active version", versions)
	}
	if pending := l.ListPendingReleases("ev-1"); len(pending) != 0 {
		t.Fatalf("pending releases after conflict = %+v, want none", pending)
	}
	if timeline := l.GetEventTimeline("ev-1"); len(timeline) != 0 {
		t.Fatalf("timeline after conflict = %+v, want none", timeline)
	}
}

func TestOldVersionOccupiesUntilAck(t *testing.T) {
	l := newLedger(t)
	mustCreateEvent(t, l, "ev-1", slotOf(10, 20))
	mustReschedule(t, l, "ev-1", slotOf(30, 40))
	occupancy := l.ExplainOccupancy(slotOf(10, 20))
	if len(occupancy) != 1 {
		t.Fatalf("occupancy of the old slot = %+v, want one pending version", occupancy)
	}
	if occupancy[0].EventID != "ev-1" || occupancy[0].Version != 1 || occupancy[0].State != impl.VersionPendingRelease {
		t.Fatalf("occupancy = %+v, want ev-1 version 1 pending release", occupancy[0])
	}
	if busy := l.BusyIntervals(); len(busy) != 2 {
		t.Fatalf("busy interval count = %d, want 2 (old and new slot)", len(busy))
	}
}

func TestAckReleaseFreesOldSlot(t *testing.T) {
	l := newLedger(t)
	mustCreateEvent(t, l, "ev-1", slotOf(10, 20))
	mustReschedule(t, l, "ev-1", slotOf(30, 40))
	acked, err := l.AckRelease("ev-1", 1)
	if err != nil {
		t.Fatalf("AckRelease failed: %v", err)
	}
	if !acked.Acked || acked.Version != 1 {
		t.Fatalf("acknowledged release = %+v, want version 1 acknowledged", acked)
	}
	if pending := l.ListPendingReleases("ev-1"); len(pending) != 0 {
		t.Fatalf("pending releases = %+v, want none after ack", pending)
	}
	if occupancy := l.ExplainOccupancy(slotOf(10, 20)); len(occupancy) != 0 {
		t.Fatalf("old slot occupancy = %+v, want none after ack", occupancy)
	}
	busy := l.BusyIntervals()
	if len(busy) != 1 || busy[0].Slot != slotOf(30, 40) {
		t.Fatalf("busy intervals = %+v, want only the new slot", busy)
	}
	if old := versionOf(t, l, "ev-1", 1); old.State != impl.VersionReleased {
		t.Fatalf("old version state = %q, want %q", old.State, impl.VersionReleased)
	}
}

func TestAckReleaseIdempotent(t *testing.T) {
	l := newLedger(t)
	mustCreateEvent(t, l, "ev-1", slotOf(10, 20))
	mustReschedule(t, l, "ev-1", slotOf(30, 40))
	if _, err := l.AckRelease("ev-1", 1); err != nil {
		t.Fatalf("first AckRelease failed: %v", err)
	}
	mustCreateEvent(t, l, "ev-2", slotOf(10, 20))
	again, err := l.AckRelease("ev-1", 1)
	if err != nil {
		t.Fatalf("repeated AckRelease failed: %v", err)
	}
	if !again.Acked {
		t.Fatalf("repeated ack = %+v, want acknowledged", again)
	}
	occupancy := l.ExplainOccupancy(slotOf(10, 20))
	if len(occupancy) != 1 || occupancy[0].EventID != "ev-2" {
		t.Fatalf("old slot occupancy = %+v, want the newly booked ev-2 only", occupancy)
	}
	if busy := l.BusyIntervals(); len(busy) != 2 {
		t.Fatalf("busy interval count = %d, want 2", len(busy))
	}
}

func TestAckUnknownOrActiveVersionRejected(t *testing.T) {
	l := newLedger(t)
	mustCreateEvent(t, l, "ev-1", slotOf(10, 20))
	if _, err := l.AckRelease("ev-1", 99); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("unknown version ack error = %v, want ErrVersionNotFound", err)
	}
	if _, err := l.AckRelease("ev-1", 1); !errors.Is(err, impl.ErrVersionNotPending) {
		t.Fatalf("active version ack error = %v, want ErrVersionNotPending", err)
	}
}

func TestConsecutiveRescheduleKeepsLatestPending(t *testing.T) {
	l := newLedger(t)
	mustCreateEvent(t, l, "ev-1", slotOf(10, 20))
	mustReschedule(t, l, "ev-1", slotOf(30, 40))
	mustReschedule(t, l, "ev-1", slotOf(50, 60))
	pending := l.ListPendingReleases("ev-1")
	if len(pending) != 1 || pending[0].Version != 2 || pending[0].Slot != slotOf(30, 40) {
		t.Fatalf("pending releases = %+v, want only version 2", pending)
	}
	if occupancy := l.ExplainOccupancy(slotOf(10, 20)); len(occupancy) != 0 {
		t.Fatalf("superseded slot occupancy = %+v, want none", occupancy)
	}
	if occupancy := l.ExplainOccupancy(slotOf(30, 40)); len(occupancy) != 1 || occupancy[0].Version != 2 {
		t.Fatalf("latest pending occupancy = %+v, want version 2", occupancy)
	}
	if busy := l.BusyIntervals(); len(busy) != 2 {
		t.Fatalf("busy interval count = %d, want 2", len(busy))
	}
	versions := l.EventVersions("ev-1")
	if len(versions) != 3 {
		t.Fatalf("version count = %d, want 3", len(versions))
	}
	if countState(versions, impl.VersionActive) != 1 ||
		countState(versions, impl.VersionPendingRelease) != 1 ||
		countState(versions, impl.VersionSuperseded) != 1 {
		t.Fatalf("version states = %+v, want one active, one pending and one superseded", versions)
	}
}

func TestTimelineOrderAndVersions(t *testing.T) {
	l := newLedger(t)
	mustCreateEvent(t, l, "ev-1", slotOf(10, 20))
	mustReschedule(t, l, "ev-1", slotOf(30, 40))
	mustReschedule(t, l, "ev-1", slotOf(50, 60))
	timeline := l.GetEventTimeline("ev-1")
	if len(timeline) != 2 {
		t.Fatalf("timeline length = %d, want 2", len(timeline))
	}
	if timeline[0].Seq != 1 || timeline[0].From != slotOf(10, 20) || timeline[0].To != slotOf(30, 40) || timeline[0].NewVersion != 2 {
		t.Fatalf("first timeline entry = %+v, want 10-20 to 30-40 as version 2", timeline[0])
	}
	if timeline[1].Seq != 2 || timeline[1].From != slotOf(30, 40) || timeline[1].To != slotOf(50, 60) || timeline[1].NewVersion != 3 {
		t.Fatalf("second timeline entry = %+v, want 30-40 to 50-60 as version 3", timeline[1])
	}
	versions := l.EventVersions("ev-1")
	if len(versions) != 3 {
		t.Fatalf("version count = %d, want 3", len(versions))
	}
	for i, version := range versions {
		if version.Version != i+1 {
			t.Fatalf("versions = %+v, want ascending 1..3", versions)
		}
	}
}

func TestCancelRescheduleRestoresPrevious(t *testing.T) {
	l := newLedger(t)
	mustCreateEvent(t, l, "ev-1", slotOf(10, 20))
	mustReschedule(t, l, "ev-1", slotOf(30, 40))
	if err := l.CancelReschedule("ev-1", 1); err != nil {
		t.Fatalf("CancelReschedule failed: %v", err)
	}
	if old := versionOf(t, l, "ev-1", 1); old.State != impl.VersionActive {
		t.Fatalf("old version state = %q, want active after cancel", old.State)
	}
	if fresh := versionOf(t, l, "ev-1", 2); fresh.State != impl.VersionCancelled {
		t.Fatalf("new version state = %q, want cancelled", fresh.State)
	}
	if pending := l.ListPendingReleases("ev-1"); len(pending) != 0 {
		t.Fatalf("pending releases = %+v, want none after cancel", pending)
	}
	busy := l.BusyIntervals()
	if len(busy) != 1 || busy[0].Slot != slotOf(10, 20) {
		t.Fatalf("busy intervals = %+v, want only the restored slot", busy)
	}
	if occupancy := l.ExplainOccupancy(slotOf(30, 40)); len(occupancy) != 0 {
		t.Fatalf("cancelled slot occupancy = %+v, want none", occupancy)
	}
}

func TestCancelRescheduleUnknownAndAcked(t *testing.T) {
	l := newLedger(t)
	mustCreateEvent(t, l, "ev-1", slotOf(10, 20))
	mustReschedule(t, l, "ev-1", slotOf(30, 40))
	if err := l.CancelReschedule("ev-1", 99); !errors.Is(err, impl.ErrRescheduleNotFound) {
		t.Fatalf("unknown reschedule error = %v, want ErrRescheduleNotFound", err)
	}
	if _, err := l.AckRelease("ev-1", 1); err != nil {
		t.Fatalf("AckRelease failed: %v", err)
	}
	if err := l.CancelReschedule("ev-1", 1); !errors.Is(err, impl.ErrReleaseAlreadyAcked) {
		t.Fatalf("cancel after ack error = %v, want ErrReleaseAlreadyAcked", err)
	}
}

func TestPreemptSlotDoesNotReleaseOld(t *testing.T) {
	l := newLedger(t)
	mustCreateEvent(t, l, "ev-1", slotOf(10, 20))
	preempted, err := l.PreemptSlot("ev-1", slotOf(30, 40))
	if err != nil {
		t.Fatalf("PreemptSlot failed: %v", err)
	}
	if preempted.Version != 2 || preempted.State != impl.VersionActive {
		t.Fatalf("preempted version = %+v, want active version 2", preempted)
	}
	if old := versionOf(t, l, "ev-1", 1); old.State != impl.VersionActive {
		t.Fatalf("old version state = %q, want still active before release", old.State)
	}
	if busy := l.BusyIntervals(); len(busy) != 2 {
		t.Fatalf("busy interval count = %d, want two occupied slots", len(busy))
	}
	release, err := l.ReleaseSlot("ev-1", 1)
	if err != nil {
		t.Fatalf("ReleaseSlot failed: %v", err)
	}
	if release.Version != 1 || release.Acked {
		t.Fatalf("release = %+v, want unacknowledged version 1", release)
	}
	if pending := l.ListPendingReleases("ev-1"); len(pending) != 1 || pending[0].Version != 1 {
		t.Fatalf("pending releases = %+v, want version 1", pending)
	}
	if old := versionOf(t, l, "ev-1", 1); old.State != impl.VersionPendingRelease {
		t.Fatalf("old version state = %q, want pending release", old.State)
	}
}

func TestConcurrentRescheduleSerialized(t *testing.T) {
	l := newLedger(t)
	mustCreateEvent(t, l, "ev-1", slotOf(0, 10))
	const workers = 8
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			start := int64(100 + idx*10)
			_, err := l.Reschedule("ev-1", slotOf(start, start+5))
			errs[idx] = err
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d failed: %v", i, err)
		}
	}
	versions := l.EventVersions("ev-1")
	if len(versions) != workers+1 {
		t.Fatalf("version count = %d, want %d", len(versions), workers+1)
	}
	if countState(versions, impl.VersionActive) != 1 {
		t.Fatalf("active versions = %d, want 1", countState(versions, impl.VersionActive))
	}
	if countState(versions, impl.VersionPendingRelease) != 1 {
		t.Fatalf("pending versions = %d, want 1", countState(versions, impl.VersionPendingRelease))
	}
	if pending := l.ListPendingReleases("ev-1"); len(pending) != 1 {
		t.Fatalf("pending releases = %+v, want exactly one", pending)
	}
	if busy := l.BusyIntervals(); len(busy) != 2 {
		t.Fatalf("busy interval count = %d, want 2", len(busy))
	}
}
