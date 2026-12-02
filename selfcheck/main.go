package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"os"
	"reflect"
	"sync"
	"sync/atomic"

	cal "gsb/batch56-go-app-calendar-03"
)

const (
	checkCalendar = "cal-selfcheck"
	detailViewer  = "detail-viewer"
	busyViewer    = "busy-viewer"
)

func expectedDetailFields() []string {
	return []string{cal.FieldStart, cal.FieldEnd, cal.FieldStatus, cal.FieldTitle, cal.FieldAttendees}
}

func expectedBusyFields() []string {
	return []string{cal.FieldStart, cal.FieldEnd, cal.FieldStatus}
}

func validateBlockOrderAndDetail(result cal.FreeBusyResult, requireDetails bool) error {
	if !reflect.DeepEqual(result.Fields, expectedDetailFields()) && requireDetails {
		return fmt.Errorf("detail fields = %v, want %v", result.Fields, expectedDetailFields())
	}
	if !requireDetails && !reflect.DeepEqual(result.Fields, expectedBusyFields()) {
		return fmt.Errorf("busy fields = %v, want %v", result.Fields, expectedBusyFields())
	}

	for index, block := range result.Blocks {
		if block.Status != cal.EventTentative && block.Status != cal.EventConfirmed {
			return fmt.Errorf("block %s has non-busy status %q", block.EventID, block.Status)
		}
		if requireDetails {
			if block.Title == "" || len(block.Attendees) == 0 {
				return fmt.Errorf("detail block %s leaked empty title/attendees: %+v", block.EventID, block)
			}
		} else if block.Title != "" || len(block.Attendees) != 0 {
			return fmt.Errorf("busy-only block %s leaked details: %+v", block.EventID, block)
		}
		if index == 0 {
			continue
		}
		previous := result.Blocks[index-1]
		if previous.Start > block.Start ||
			(previous.Start == block.Start && previous.End > block.End) ||
			(previous.Start == block.Start && previous.End == block.End && previous.EventID > block.EventID) {
			return fmt.Errorf("blocks are not sorted at %d: %+v after %+v", index, block, previous)
		}
	}
	return nil
}

func runConcurrencySelfCheck() error {
	arbiter := cal.NewCalendarFreeBusyArbiter()
	if err := arbiter.SetVisibility(detailViewer, checkCalendar, cal.VisibilityDetail); err != nil {
		return err
	}
	if err := arbiter.SetVisibility(busyViewer, checkCalendar, cal.VisibilityBusyOnly); err != nil {
		return err
	}

	const workers = 16
	const eventsPerWorker = 8
	const totalEvents = workers * eventsPerWorker
	rangeEnd := int64(totalEvents*1000 + 1000)

	var successfulMutations atomic.Int64
	errorCh := make(chan error, 4096)
	reportError := func(err error) {
		if err == nil {
			return
		}
		select {
		case errorCh <- err:
		default:
		}
	}

	stopReaders := make(chan struct{})
	var readerWG sync.WaitGroup
	for reader := 0; reader < 4; reader++ {
		readerWG.Add(1)
		go func() {
			defer readerWG.Done()
			for {
				select {
				case <-stopReaders:
					return
				default:
				}

				watermark := arbiter.Watermark(checkCalendar)
				result, err := arbiter.QueryFreeBusy(detailViewer, checkCalendar, 0, rangeEnd, watermark)
				if errors.Is(err, cal.ErrWatermarkStale) || errors.Is(err, cal.ErrWatermarkAhead) {
					continue
				}
				if err != nil {
					reportError(fmt.Errorf("concurrent reader at watermark %d: %w", watermark, err))
					return
				}
				if err := validateBlockOrderAndDetail(result, true); err != nil {
					reportError(err)
					return
				}
			}
		}()
	}

	var reserveConfirmWG sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		reserveConfirmWG.Add(1)
		go func(worker int) {
			defer reserveConfirmWG.Done()
			for offset := 0; offset < eventsPerWorker; offset++ {
				sequence := worker*eventsPerWorker + offset
				eventID := fmt.Sprintf("evt-%04d", sequence)
				start := int64(sequence) * 1000
				end := start + 100
				attendees := []string{fmt.Sprintf("attendee-%04d", sequence)}

				if err := arbiter.ReserveTentative(checkCalendar, eventID, "并发评审", start, end, attendees); err != nil {
					reportError(fmt.Errorf("reserve %s: %w", eventID, err))
					continue
				}
				successfulMutations.Add(1)

				if _, err := arbiter.ConfirmEvent(checkCalendar, eventID); err != nil {
					reportError(fmt.Errorf("confirm %s: %w", eventID, err))
					continue
				}
				successfulMutations.Add(1)
			}
		}(worker)
	}
	reserveConfirmWG.Wait()

	phaseOneWatermark := arbiter.Watermark(checkCalendar)
	detailResult, err := arbiter.QueryFreeBusy(detailViewer, checkCalendar, 0, rangeEnd, phaseOneWatermark)
	if err != nil {
		return fmt.Errorf("phase-one detail query: %w", err)
	}
	if len(detailResult.Blocks) != totalEvents {
		return fmt.Errorf("phase-one blocks = %d, want %d", len(detailResult.Blocks), totalEvents)
	}
	if err := validateBlockOrderAndDetail(detailResult, true); err != nil {
		return err
	}
	busyResult, err := arbiter.QueryFreeBusy(busyViewer, checkCalendar, 0, rangeEnd, phaseOneWatermark)
	if err != nil {
		return fmt.Errorf("phase-one busy query: %w", err)
	}
	if len(busyResult.Blocks) != totalEvents {
		return fmt.Errorf("phase-one busy blocks = %d, want %d", len(busyResult.Blocks), totalEvents)
	}
	if err := validateBlockOrderAndDetail(busyResult, false); err != nil {
		return err
	}

	var releaseWG sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		releaseWG.Add(1)
		go func(worker int) {
			defer releaseWG.Done()
			for offset := 0; offset < eventsPerWorker; offset++ {
				sequence := worker*eventsPerWorker + offset
				eventID := fmt.Sprintf("evt-%04d", sequence)
				if err := arbiter.ReleaseEvent(checkCalendar, eventID); err != nil {
					reportError(fmt.Errorf("release %s: %w", eventID, err))
					continue
				}
				successfulMutations.Add(1)
			}
		}(worker)
	}
	releaseWG.Wait()
	close(stopReaders)
	readerWG.Wait()
	close(errorCh)

	var failures []error
	for err := range errorCh {
		failures = append(failures, err)
	}
	if len(failures) != 0 {
		return fmt.Errorf("concurrent self-check recorded %d failures; first: %w", len(failures), failures[0])
	}

	expectedWatermark := int64(3 * totalEvents)
	finalWatermark := arbiter.Watermark(checkCalendar)
	if finalWatermark != expectedWatermark || successfulMutations.Load() != expectedWatermark {
		return fmt.Errorf("watermark = %d, successful mutations = %d, want %d", finalWatermark, successfulMutations.Load(), expectedWatermark)
	}
	finalResult, err := arbiter.QueryFreeBusy(detailViewer, checkCalendar, 0, rangeEnd, finalWatermark)
	if err != nil {
		return fmt.Errorf("final query: %w", err)
	}
	if len(finalResult.Blocks) != 0 {
		return fmt.Errorf("final blocks = %d, want none after release", len(finalResult.Blocks))
	}
	if _, err := arbiter.QueryFreeBusy(detailViewer, checkCalendar, 0, rangeEnd, finalWatermark-1); !errors.Is(err, cal.ErrWatermarkStale) {
		return fmt.Errorf("previous watermark error = %w, want ErrWatermarkStale", err)
	}
	if _, err := arbiter.QueryFreeBusy(detailViewer, checkCalendar, 0, rangeEnd, finalWatermark+1); !errors.Is(err, cal.ErrWatermarkAhead) {
		return fmt.Errorf("next watermark error = %w, want ErrWatermarkAhead", err)
	}

	fmt.Printf("[concurrency] workers=%d events=%d lifecycle-mutations=%d readers=%d\n", workers, totalEvents, expectedWatermark, 4)
	fmt.Printf("[concurrency] phase-one wm=%d blocks=%d; final wm=%d active-blocks=%d\n", phaseOneWatermark, totalEvents, finalWatermark, len(finalResult.Blocks))
	fmt.Println("[concurrency] PASS: mixed reserve/confirm/release, exact watermark count, sorted views, no partial query state")
	return nil
}

func runSnapshotSelfCheck() error {
	arbiter := cal.NewCalendarFreeBusyArbiter()
	const calendarID = "cal-snapshot"
	const viewer = "alice"
	if err := arbiter.SetVisibility(viewer, calendarID, cal.VisibilityDetail); err != nil {
		return err
	}

	seedEvents := []struct {
		id        string
		title     string
		start     int64
		end       int64
		attendees []string
		confirm   bool
	}{
		{id: "e-1000", title: "10:00 产品排期评审", start: 600, end: 660, attendees: []string{"alice", "bob"}},
		{id: "e-1140", title: "11:40 下游排期对齐", start: 700, end: 760, attendees: []string{"carol"}, confirm: true},
		{id: "e-cross-day", title: "跨日交接", start: 1430, end: 1500, attendees: []string{"dana"}},
	}
	for _, event := range seedEvents {
		if err := arbiter.ReserveTentative(calendarID, event.id, event.title, event.start, event.end, event.attendees); err != nil {
			return err
		}
		if event.confirm {
			if _, err := arbiter.ConfirmEvent(calendarID, event.id); err != nil {
				return err
			}
		}
	}

	watermarkBefore := arbiter.Watermark(calendarID)
	beforeDetail, err := arbiter.QueryFreeBusy(viewer, calendarID, 0, 2880, watermarkBefore)
	if err != nil {
		return err
	}
	beforeBusy, err := arbiter.QueryFreeBusy("unset-viewer", calendarID, 0, 2880, watermarkBefore)
	if err != nil {
		return err
	}
	snapshotFirst, err := arbiter.SnapshotBusy(calendarID)
	if err != nil {
		return err
	}
	snapshotSecond, err := arbiter.SnapshotBusy(calendarID)
	if err != nil {
		return err
	}
	if !bytes.Equal(snapshotFirst, snapshotSecond) {
		return errors.New("two snapshots at the same state differ")
	}
	digest := sha256.Sum256(snapshotFirst)

	if err := arbiter.ReleaseEvent(calendarID, "e-1000"); err != nil {
		return err
	}
	if err := arbiter.ReserveTentative(calendarID, "e-after-snapshot", "快照后新增", 900, 960, []string{"eve"}); err != nil {
		return err
	}
	if _, err := arbiter.ConfirmEvent(calendarID, "e-cross-day"); err != nil {
		return err
	}
	if current := arbiter.Watermark(calendarID); current == watermarkBefore {
		return fmt.Errorf("post-snapshot watermark remained %d", current)
	}

	if err := arbiter.RestoreBusy(calendarID, []byte("{not-json")); !errors.Is(err, cal.ErrInvalidArgument) {
		return fmt.Errorf("corrupt restore error = %v, want ErrInvalidArgument", err)
	}
	if current := arbiter.Watermark(calendarID); current != watermarkBefore+3 {
		return fmt.Errorf("corrupt restore changed watermark to %d", current)
	}

	if err := arbiter.RestoreBusy(calendarID, snapshotFirst); err != nil {
		return err
	}
	if restoredWatermark := arbiter.Watermark(calendarID); restoredWatermark != watermarkBefore {
		return fmt.Errorf("restored watermark = %d, want snapshot %d", restoredWatermark, watermarkBefore)
	}

	afterDetail, err := arbiter.QueryFreeBusy(viewer, calendarID, 0, 2880, watermarkBefore)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(beforeDetail, afterDetail) {
		return fmt.Errorf("detail query after restore differs\nbefore=%#v\nafter=%#v", beforeDetail, afterDetail)
	}
	afterBusy, err := arbiter.QueryFreeBusy("unset-viewer", calendarID, 0, 2880, watermarkBefore)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(beforeBusy, afterBusy) {
		return fmt.Errorf("busy query after restore differs\nbefore=%#v\nafter=%#v", beforeBusy, afterBusy)
	}
	if _, err := arbiter.QueryFreeBusy(viewer, calendarID, 0, 2880, watermarkBefore+1); !errors.Is(err, cal.ErrWatermarkAhead) {
		return fmt.Errorf("query after restored wm+1 error = %v, want ErrWatermarkAhead", err)
	}

	dayOne, err := arbiter.QueryFreeBusy(viewer, calendarID, 0, 1440, watermarkBefore)
	if err != nil {
		return err
	}
	if len(dayOne.Blocks) != 3 {
		return fmt.Errorf("day-one blocks = %d, want 3 (cross-day event intersects)", len(dayOne.Blocks))
	}
	dayTwo, err := arbiter.QueryFreeBusy(viewer, calendarID, 1440, 2880, watermarkBefore)
	if err != nil {
		return err
	}
	if len(dayTwo.Blocks) != 1 || dayTwo.Blocks[0].EventID != "e-cross-day" {
		return fmt.Errorf("day-two blocks = %+v, want only e-cross-day", dayTwo.Blocks)
	}
	edgeBeforeStart, err := arbiter.QueryFreeBusy(viewer, calendarID, 0, 1430, watermarkBefore)
	if err != nil {
		return err
	}
	for _, block := range edgeBeforeStart.Blocks {
		if block.EventID == "e-cross-day" {
			return errors.New("event starting at query end was included at the half-open edge")
		}
	}
	edgeAtStart, err := arbiter.QueryFreeBusy(viewer, calendarID, 1430, 2880, watermarkBefore)
	if err != nil {
		return err
	}
	if len(edgeAtStart.Blocks) != 1 || edgeAtStart.Blocks[0].EventID != "e-cross-day" {
		return fmt.Errorf("query starting at event start blocks = %+v, want e-cross-day", edgeAtStart.Blocks)
	}

	explained, err := arbiter.ExplainBlock(calendarID, "e-1000")
	if err != nil {
		return err
	}
	if explained.Status != cal.EventTentative || explained.Title != "10:00 产品排期评审" || !reflect.DeepEqual(explained.Attendees, []string{"alice", "bob"}) {
		return fmt.Errorf("restored ExplainBlock = %+v", explained)
	}

	fmt.Printf("[snapshot] snapshot-bytes=%d sha256=%s\n", len(snapshotFirst), hex.EncodeToString(digest[:]))
	fmt.Printf("[snapshot] watermark before=%d; post-mutation=%d; restored=%d\n", watermarkBefore, watermarkBefore+3, arbiter.Watermark(calendarID))
	fmt.Printf("[snapshot] restored full-range detail blocks=%d; day1=%d day2=%d\n", len(afterDetail.Blocks), len(dayOne.Blocks), len(dayTwo.Blocks))
	fmt.Println("[snapshot] PASS: deterministic snapshot, atomic restore, DeepEqual query, half-open cross-day edges")
	return nil
}

func runContractEdgeSelfCheck() error {
	arbiter := cal.NewCalendarFreeBusyArbiter()
	const calendarID = "cal-edges"
	const viewer = "edge-viewer"

	if err := arbiter.ReserveTentative(calendarID, "bad-range", "bad", 100, 100, nil); !errors.Is(err, cal.ErrInvalidRange) {
		return fmt.Errorf("reserve equal endpoints error = %v, want ErrInvalidRange", err)
	}
	if _, err := arbiter.QueryFreeBusy(viewer, calendarID, 100, 100, 0); !errors.Is(err, cal.ErrInvalidRange) {
		return fmt.Errorf("query equal endpoints error = %v, want ErrInvalidRange", err)
	}
	if _, err := arbiter.CheckConflict(calendarID, 100, 100); !errors.Is(err, cal.ErrInvalidRange) {
		return fmt.Errorf("conflict equal endpoints error = %v, want ErrInvalidRange", err)
	}
	if err := arbiter.SetVisibility(viewer, calendarID, "admin"); !errors.Is(err, cal.ErrUnknownVisibility) {
		return fmt.Errorf("invalid visibility error = %v, want ErrUnknownVisibility", err)
	}

	defaultFields, err := arbiter.ListVisibleFields("new-viewer", calendarID)
	if err != nil || !reflect.DeepEqual(defaultFields, expectedBusyFields()) {
		return fmt.Errorf("default fields = %v, err=%v; want %v", defaultFields, err, expectedBusyFields())
	}
	if err := arbiter.SetVisibility(viewer, calendarID, cal.VisibilityDetail); err != nil {
		return err
	}
	detailFields, err := arbiter.ListVisibleFields(viewer, calendarID)
	if err != nil || !reflect.DeepEqual(detailFields, expectedDetailFields()) {
		return fmt.Errorf("detail fields = %v, err=%v; want %v", detailFields, err, expectedDetailFields())
	}

	if err := arbiter.ReserveTentative(calendarID, "e1", "10:00 评审", 600, 660, []string{"ann", "bob"}); err != nil {
		return err
	}
	watermark := arbiter.Watermark(calendarID)
	beforePermissionChange, err := arbiter.QueryFreeBusy(viewer, calendarID, 0, 1440, watermark)
	if err != nil {
		return err
	}
	if len(beforePermissionChange.Blocks) != 1 || beforePermissionChange.Blocks[0].Title == "" {
		return fmt.Errorf("detail query before permission change = %+v", beforePermissionChange)
	}

	if err := arbiter.SetVisibility(viewer, calendarID, cal.VisibilityBusyOnly); err != nil {
		return err
	}
	if arbiter.Watermark(calendarID) != watermark {
		return errors.New("visibility change must not advance occupancy watermark")
	}
	afterPermissionChange, err := arbiter.QueryFreeBusy(viewer, calendarID, 0, 1440, watermark)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(afterPermissionChange.Fields, expectedBusyFields()) ||
		afterPermissionChange.Blocks[0].Title != "" || len(afterPermissionChange.Blocks[0].Attendees) != 0 {
		return fmt.Errorf("permission change did not take effect immediately: %+v", afterPermissionChange)
	}

	if err := arbiter.ReserveTentative(calendarID, "e1", "重复编号", 600, 660, nil); !errors.Is(err, cal.ErrDuplicateEvent) {
		return fmt.Errorf("duplicate event error = %v, want ErrDuplicateEvent", err)
	}
	duplicateCheck, err := arbiter.QueryFreeBusy(viewer, calendarID, 0, 1440, watermark)
	if err != nil {
		return err
	}
	if len(duplicateCheck.Blocks) != 1 || duplicateCheck.Blocks[0].EventID != "e1" {
		return fmt.Errorf("duplicate tentative changed block set: %+v", duplicateCheck.Blocks)
	}

	if err := arbiter.ReserveTentative(calendarID, "e2", "11:00 相接", 660, 720, nil); err != nil {
		return err
	}
	if err := arbiter.ReserveTentative(calendarID, "e3", "重叠", 650, 700, nil); !errors.Is(err, cal.ErrOverlap) {
		return fmt.Errorf("overlapping reserve error = %v, want ErrOverlap", err)
	}
	touchingAfter, err := arbiter.CheckConflict(calendarID, 660, 720)
	if err != nil {
		return err
	}
	if len(touchingAfter) != 1 || touchingAfter[0].ID != "e2" {
		return fmt.Errorf("[660,720) conflicts = %+v, want e2 only", touchingAfter)
	}
	crossingBoth, err := arbiter.CheckConflict(calendarID, 650, 661)
	if err != nil {
		return err
	}
	if len(crossingBoth) != 2 || crossingBoth[0].ID != "e1" || crossingBoth[1].ID != "e2" {
		return fmt.Errorf("[650,661) conflicts = %+v, want e1 then e2", crossingBoth)
	}

	if got := arbiter.AdvanceWatermark("fresh-calendar"); got != 1 || arbiter.Watermark("fresh-calendar") != 1 {
		return fmt.Errorf("AdvanceWatermark(new) = %d/wm %d, want 1/1", got, arbiter.Watermark("fresh-calendar"))
	}
	if _, err := arbiter.QueryFreeBusy(viewer, "fresh-calendar", 0, 100, 0); !errors.Is(err, cal.ErrWatermarkStale) {
		return fmt.Errorf("fresh stale query error = %v, want ErrWatermarkStale", err)
	}
	if _, err := arbiter.QueryFreeBusy(viewer, "fresh-calendar", 0, 100, 1); err != nil {
		return fmt.Errorf("fresh current query failed: %w", err)
	}

	fmt.Println("[edges] PASS: ranges, visibility defaults/immediate change, duplicate identity, half-open overlap, watermark bounds")
	return nil
}

func main() {
	mode := flag.String("mode", "all", "self-check mode: concurrency, snapshot, or all")
	flag.Parse()

	var err error
	switch *mode {
	case "concurrency":
		err = runConcurrencySelfCheck()
	case "snapshot":
		err = runSnapshotSelfCheck()
	case "edges":
		err = runContractEdgeSelfCheck()
	case "all":
		if err = runConcurrencySelfCheck(); err == nil {
			err = runSnapshotSelfCheck()
		}
	default:
		fmt.Fprintf(flag.CommandLine.Output(), "unknown mode %q\n", *mode)
		os.Exit(2)
	}

	if err != nil {
		fmt.Printf("SELFCHECK FAIL: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("SELFCHECK ALL PASS")
}
