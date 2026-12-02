package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-geo-07"
)

func newLedger(t *testing.T, window int64) *impl.GeoTransferMergeLedger {
	t.Helper()
	ledger, err := impl.NewGeoTransferMergeLedger(window)
	if err != nil {
		t.Fatalf("NewGeoTransferMergeLedger(%d) failed: %v", window, err)
	}
	return ledger
}

func mustMove(t *testing.T, ledger *impl.GeoTransferMergeLedger, moveID, subject, from, to string, at int64) impl.Move {
	t.Helper()
	move, err := ledger.RecordMove(moveID, subject, from, to, at)
	if err != nil {
		t.Fatalf("RecordMove(%q, %q, %q, %q, %d) failed: %v", moveID, subject, from, to, at, err)
	}
	return move
}

func mustMerge(t *testing.T, ledger *impl.GeoTransferMergeLedger, subject string) []impl.Transfer {
	t.Helper()
	transfers, err := ledger.MergeTransfer(subject)
	if err != nil {
		t.Fatalf("MergeTransfer(%q) failed: %v", subject, err)
	}
	return transfers
}

func twoHopLedger(t *testing.T) *impl.GeoTransferMergeLedger {
	t.Helper()
	ledger := newLedger(t, 100)
	mustMove(t, ledger, "m1", "subject-1", "A", "B", 100)
	mustMove(t, ledger, "m2", "subject-1", "B", "C", 160)
	return ledger
}

func TestNewLedgerRejectsNonPositiveWindow(t *testing.T) {
	if _, err := impl.NewGeoTransferMergeLedger(0); !errors.Is(err, impl.ErrInvalidWindow) {
		t.Fatalf("zero window error = %v, want ErrInvalidWindow", err)
	}
	if _, err := impl.NewGeoTransferMergeLedger(-5); !errors.Is(err, impl.ErrInvalidWindow) {
		t.Fatalf("negative window error = %v, want ErrInvalidWindow", err)
	}
}

func TestRecordMoveRejectsInvalidInput(t *testing.T) {
	ledger := newLedger(t, 100)
	if _, err := ledger.RecordMove("m1", "subject-1", "", "B", 100); !errors.Is(err, impl.ErrInvalidMove) {
		t.Fatalf("empty origin error = %v, want ErrInvalidMove", err)
	}
	if _, err := ledger.RecordMove("m2", "subject-1", "A", "B", 0); !errors.Is(err, impl.ErrInvalidMove) {
		t.Fatalf("zero timestamp error = %v, want ErrInvalidMove", err)
	}
	if _, err := ledger.RecordMove("m3", "subject-1", "A", "A", 100); !errors.Is(err, impl.ErrInvalidMove) {
		t.Fatalf("same zone error = %v, want ErrInvalidMove", err)
	}
}

func TestRecordMoveRejectsDuplicateMoveID(t *testing.T) {
	ledger := newLedger(t, 100)
	mustMove(t, ledger, "m1", "subject-1", "A", "B", 100)
	if _, err := ledger.RecordMove("m1", "subject-1", "B", "C", 160); !errors.Is(err, impl.ErrDuplicateMove) {
		t.Fatalf("duplicate move error = %v, want ErrDuplicateMove", err)
	}
}

func TestMergeTransferRejectsNoPendingMoves(t *testing.T) {
	ledger := newLedger(t, 100)
	if _, err := ledger.MergeTransfer("subject-1"); !errors.Is(err, impl.ErrNoPendingMoves) {
		t.Fatalf("merge without moves error = %v, want ErrNoPendingMoves", err)
	}
}

func TestThreeZoneMoveMergesSingleTransfer(t *testing.T) {
	ledger := twoHopLedger(t)
	transfers := mustMerge(t, ledger, "subject-1")
	if len(transfers) != 1 {
		t.Fatalf("transfers = %+v, want one merged transfer for the three-zone move", transfers)
	}
	transfer := transfers[0]
	if transfer.Origin != "A" || transfer.Destination != "C" {
		t.Fatalf("transfer route = %q to %q, want A to C", transfer.Origin, transfer.Destination)
	}
	if len(transfer.Waypoints) != 1 || transfer.Waypoints[0] != "B" {
		t.Fatalf("waypoints = %v, want [B]", transfer.Waypoints)
	}
	if transfer.StartedAt != 100 || transfer.EndedAt != 160 {
		t.Fatalf("transfer times = %d to %d, want 100 to 160", transfer.StartedAt, transfer.EndedAt)
	}
	if transfer.Status != impl.TransferMerged {
		t.Fatalf("status = %q, want %q", transfer.Status, impl.TransferMerged)
	}
}

func TestWaypointsProduceNoArrivals(t *testing.T) {
	ledger := twoHopLedger(t)
	mustMerge(t, ledger, "subject-1")
	arrivals := ledger.Arrivals("subject-1")
	if len(arrivals) != 1 {
		t.Fatalf("arrivals = %+v, want a single arrival at the destination", arrivals)
	}
	if arrivals[0].Zone != "C" || arrivals[0].At != 160 {
		t.Fatalf("arrival = %+v, want zone C at 160", arrivals[0])
	}
	if arrivals[0].SubjectID != "subject-1" || arrivals[0].TransferID == "" {
		t.Fatalf("arrival = %+v, want the subject and a transfer reference", arrivals[0])
	}
}

func TestGapBeyondWindowCreatesTwoTransfers(t *testing.T) {
	ledger := newLedger(t, 100)
	mustMove(t, ledger, "m1", "subject-1", "A", "B", 100)
	mustMove(t, ledger, "m2", "subject-1", "B", "C", 400)
	transfers := mustMerge(t, ledger, "subject-1")
	if len(transfers) != 2 {
		t.Fatalf("transfers = %+v, want two transfers when the gap exceeds the window", transfers)
	}
	if transfers[0].Origin != "A" || transfers[0].Destination != "B" {
		t.Fatalf("first transfer = %+v, want A to B", transfers[0])
	}
	if transfers[1].Origin != "B" || transfers[1].Destination != "C" {
		t.Fatalf("second transfer = %+v, want B to C", transfers[1])
	}
	arrivals := ledger.Arrivals("subject-1")
	if len(arrivals) != 2 || arrivals[0].Zone != "B" || arrivals[1].Zone != "C" {
		t.Fatalf("arrivals = %+v, want B then C", arrivals)
	}
}

func TestMergeRequiresContiguousZones(t *testing.T) {
	ledger := newLedger(t, 100)
	mustMove(t, ledger, "m1", "subject-1", "A", "B", 100)
	mustMove(t, ledger, "m2", "subject-1", "C", "D", 150)
	transfers := mustMerge(t, ledger, "subject-1")
	if len(transfers) != 2 {
		t.Fatalf("transfers = %+v, want two transfers for non-contiguous zones", transfers)
	}
	if len(transfers[0].Waypoints) != 0 || len(transfers[1].Waypoints) != 0 {
		t.Fatalf("waypoints = %v / %v, want none", transfers[0].Waypoints, transfers[1].Waypoints)
	}
}

func TestListTransfersIsolatedBySubject(t *testing.T) {
	ledger := newLedger(t, 100)
	mustMove(t, ledger, "m1", "subject-1", "A", "B", 100)
	mustMove(t, ledger, "m2", "subject-2", "X", "Y", 100)
	mustMerge(t, ledger, "subject-1")
	mustMerge(t, ledger, "subject-2")
	first := ledger.ListTransfers("subject-1")
	second := ledger.ListTransfers("subject-2")
	if len(first) != 1 || first[0].Origin != "A" || first[0].Destination != "B" {
		t.Fatalf("subject-1 transfers = %+v, want one A to B", first)
	}
	if len(second) != 1 || second[0].Origin != "X" || second[0].Destination != "Y" {
		t.Fatalf("subject-2 transfers = %+v, want one X to Y", second)
	}
}

func TestSplitTransferCreatesChildrenWithParent(t *testing.T) {
	ledger := twoHopLedger(t)
	mustMerge(t, ledger, "subject-1")
	transfers := ledger.ListTransfers("subject-1")
	if len(transfers) != 1 {
		t.Fatalf("transfers = %+v, want one before split", transfers)
	}
	parent := transfers[0]
	children, err := ledger.SplitTransfer(parent.TransferID, 130)
	if err != nil {
		t.Fatalf("SplitTransfer failed: %v", err)
	}
	if len(children) != 2 {
		t.Fatalf("children = %+v, want two", children)
	}
	for _, child := range children {
		if child.ParentID != parent.TransferID {
			t.Fatalf("child %+v parent = %q, want %q", child, child.ParentID, parent.TransferID)
		}
	}
	if children[0].Origin != "A" || children[0].Destination != "B" || children[0].EndedAt != 100 {
		t.Fatalf("first child = %+v, want A to B ending 100", children[0])
	}
	if children[1].Origin != "B" || children[1].Destination != "C" || children[1].StartedAt != 160 {
		t.Fatalf("second child = %+v, want B to C starting 160", children[1])
	}
	state, err := ledger.GetTransferState(parent.TransferID)
	if err != nil {
		t.Fatalf("GetTransferState failed: %v", err)
	}
	if state.Status != impl.TransferSplit {
		t.Fatalf("parent status = %q, want %q", state.Status, impl.TransferSplit)
	}
}

func TestSplitRejectsBoundaryOutsideRange(t *testing.T) {
	ledger := twoHopLedger(t)
	mustMerge(t, ledger, "subject-1")
	parent := ledger.ListTransfers("subject-1")[0]
	if _, err := ledger.SplitTransfer(parent.TransferID, parent.StartedAt); !errors.Is(err, impl.ErrInvalidSplitPoint) {
		t.Fatalf("split at start error = %v, want ErrInvalidSplitPoint", err)
	}
	if _, err := ledger.SplitTransfer(parent.TransferID, 5000); !errors.Is(err, impl.ErrInvalidSplitPoint) {
		t.Fatalf("split beyond end error = %v, want ErrInvalidSplitPoint", err)
	}
}

func TestCloseTransferMarksClosedAndRejectsSecond(t *testing.T) {
	ledger := twoHopLedger(t)
	mustMerge(t, ledger, "subject-1")
	parent := ledger.ListTransfers("subject-1")[0]
	closed, err := ledger.CloseTransfer(parent.TransferID)
	if err != nil {
		t.Fatalf("CloseTransfer failed: %v", err)
	}
	if closed.Status != impl.TransferClosed {
		t.Fatalf("closed status = %q, want %q", closed.Status, impl.TransferClosed)
	}
	if _, err := ledger.CloseTransfer(parent.TransferID); !errors.Is(err, impl.ErrTransferClosed) {
		t.Fatalf("second close error = %v, want ErrTransferClosed", err)
	}
}

func TestReplayEvidenceIsIdempotent(t *testing.T) {
	ledger := twoHopLedger(t)
	mustMerge(t, ledger, "subject-1")
	parent := ledger.ListTransfers("subject-1")[0]
	first, err := ledger.ReplayEvidence(parent.TransferID, "ev-1", 170)
	if err != nil {
		t.Fatalf("first ReplayEvidence failed: %v", err)
	}
	second, err := ledger.ReplayEvidence(parent.TransferID, "ev-1", 190)
	if err != nil {
		t.Fatalf("replayed ReplayEvidence failed: %v", err)
	}
	if len(first.Evidence) != 1 || len(second.Evidence) != 1 || second.Evidence[0] != "ev-1" {
		t.Fatalf("evidence = %v / %v, want a single ev-1", first.Evidence, second.Evidence)
	}
	if second.StartedAt != 100 || second.EndedAt != 160 {
		t.Fatalf("times after replay = %d to %d, want unchanged 100 to 160", second.StartedAt, second.EndedAt)
	}
	if _, err := ledger.ReplayEvidence("t-404", "ev-2", 200); !errors.Is(err, impl.ErrTransferNotFound) {
		t.Fatalf("evidence for unknown transfer error = %v, want ErrTransferNotFound", err)
	}
}

func TestExplainPathReportsSegments(t *testing.T) {
	ledger := twoHopLedger(t)
	mustMerge(t, ledger, "subject-1")
	parent := ledger.ListTransfers("subject-1")[0]
	path, err := ledger.ExplainPath(parent.TransferID)
	if err != nil {
		t.Fatalf("ExplainPath failed: %v", err)
	}
	if path.Origin != "A" || path.Destination != "C" {
		t.Fatalf("path route = %q to %q, want A to C", path.Origin, path.Destination)
	}
	if len(path.Waypoints) != 1 || path.Waypoints[0] != "B" {
		t.Fatalf("path waypoints = %v, want [B]", path.Waypoints)
	}
	if path.Segments != 2 {
		t.Fatalf("path segments = %d, want 2", path.Segments)
	}
	if path.StartedAt != 100 || path.EndedAt != 160 {
		t.Fatalf("path times = %d to %d, want 100 to 160", path.StartedAt, path.EndedAt)
	}
}

func TestConcurrentRecordMoveKeepsAllMoves(t *testing.T) {
	ledger := newLedger(t, 100)
	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			moveID := "m-" + string(rune('a'+index))
			if _, err := ledger.RecordMove(moveID, "subject-1", "Z", "Y", int64(100+index)); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent RecordMove failed: %v", err)
	}
	if got := ledger.MoveCount("subject-1"); got != workers {
		t.Fatalf("MoveCount = %d, want %d", got, workers)
	}
}
