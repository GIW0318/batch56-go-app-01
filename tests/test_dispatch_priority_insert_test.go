package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-dispatch-04"
)

func mustBoard(t *testing.T, total int) *impl.PriorityInsert {
	t.Helper()
	board, err := impl.NewPriorityBoard(total)
	if err != nil {
		t.Fatalf("NewPriorityBoard(%d) failed: %v", total, err)
	}
	return board
}

func mustEnqueue(t *testing.T, board *impl.PriorityInsert, orderID string) int {
	t.Helper()
	seq, err := board.EnqueueNormal(orderID)
	if err != nil {
		t.Fatalf("EnqueueNormal(%q) failed: %v", orderID, err)
	}
	return seq
}

func mustRequestInsert(t *testing.T, board *impl.PriorityInsert, orderID string, priority int) impl.Insert {
	t.Helper()
	insert, err := board.RequestInsert(orderID, priority)
	if err != nil {
		t.Fatalf("RequestInsert(%q, %d) failed: %v", orderID, priority, err)
	}
	return insert
}

func mustOccupy(t *testing.T, board *impl.PriorityInsert, orderID string) {
	t.Helper()
	if err := board.OccupySlot(orderID); err != nil {
		t.Fatalf("OccupySlot(%q) failed: %v", orderID, err)
	}
}

func mustReleaseSlot(t *testing.T, board *impl.PriorityInsert, orderID string) {
	t.Helper()
	if err := board.ReleaseSlot(orderID); err != nil {
		t.Fatalf("ReleaseSlot(%q) failed: %v", orderID, err)
	}
}

func mustDispatch(t *testing.T, board *impl.PriorityInsert) string {
	t.Helper()
	orderID, ok := board.DispatchNormal()
	if !ok {
		t.Fatal("DispatchNormal returned false, want a normal order")
	}
	return orderID
}

func TestNewBoardDefaults(t *testing.T) {
	board := mustBoard(t, 10)
	state := board.State()
	if state.Total != 10 || state.RatioPercent != 30 || state.Reserved != 3 || state.NormalCapacity != 7 {
		t.Fatalf("default state = %+v", state)
	}
	if state.NormalUsed != 0 || state.ReservedUsed != 0 || len(state.Queue) != 0 || len(state.Accepted) != 0 {
		t.Fatalf("default usage = %+v", state)
	}
	if _, err := impl.NewPriorityBoard(0); !errors.Is(err, impl.ErrInvalidBoard) {
		t.Fatalf("zero capacity error = %v, want ErrInvalidBoard", err)
	}
}

func TestSetReservedRatioUpdatesCapacity(t *testing.T) {
	board := mustBoard(t, 10)
	if err := board.SetReservedRatio(40); err != nil {
		t.Fatalf("SetReservedRatio(40) failed: %v", err)
	}
	state := board.State()
	if state.RatioPercent != 40 || state.Reserved != 4 || state.NormalCapacity != 6 {
		t.Fatalf("state after 40%% = %+v", state)
	}
	if err := board.SetReservedRatio(0); err != nil {
		t.Fatalf("SetReservedRatio(0) failed: %v", err)
	}
	state = board.State()
	if state.Reserved != 0 || state.NormalCapacity != 10 {
		t.Fatalf("state after 0%% = %+v", state)
	}
	if err := board.SetReservedRatio(100); err != nil {
		t.Fatalf("SetReservedRatio(100) failed: %v", err)
	}
	state = board.State()
	if state.Reserved != 10 || state.NormalCapacity != 0 {
		t.Fatalf("state after 100%% = %+v", state)
	}
}

func TestSetReservedRatioRejectsOutOfRange(t *testing.T) {
	board := mustBoard(t, 10)
	if err := board.SetReservedRatio(-1); !errors.Is(err, impl.ErrInvalidRatio) {
		t.Fatalf("negative ratio error = %v, want ErrInvalidRatio", err)
	}
	if err := board.SetReservedRatio(101); !errors.Is(err, impl.ErrInvalidRatio) {
		t.Fatalf("over ratio error = %v, want ErrInvalidRatio", err)
	}
	state := board.State()
	if state.RatioPercent != 30 || state.Reserved != 3 {
		t.Fatalf("state after rejected ratio = %+v", state)
	}
}

func TestSetReservedRatioRejectsSqueezingNormal(t *testing.T) {
	board := mustBoard(t, 10)
	for i := 1; i <= 8; i++ {
		mustEnqueue(t, board, orderID(i))
	}
	for i := 0; i < 7; i++ {
		mustDispatch(t, board)
	}
	if err := board.SetReservedRatio(40); !errors.Is(err, impl.ErrRatioConflict) {
		t.Fatalf("ratio squeeze error = %v, want ErrRatioConflict", err)
	}
	state := board.State()
	if state.RatioPercent != 30 || state.Reserved != 3 || state.NormalUsed != 7 {
		t.Fatalf("state after conflict = %+v", state)
	}
}

func TestEnqueueNormalAssignsSequence(t *testing.T) {
	board := mustBoard(t, 10)
	if seq := mustEnqueue(t, board, "n1"); seq != 1 {
		t.Fatalf("first sequence = %d, want 1", seq)
	}
	if seq := mustEnqueue(t, board, "n2"); seq != 2 {
		t.Fatalf("second sequence = %d, want 2", seq)
	}
	if seq := mustEnqueue(t, board, "n3"); seq != 3 {
		t.Fatalf("third sequence = %d, want 3", seq)
	}
	queue := board.NormalQueue()
	if len(queue) != 3 || queue[0] != "n1" || queue[1] != "n2" || queue[2] != "n3" {
		t.Fatalf("queue = %v", queue)
	}
	if _, err := board.EnqueueNormal("n1"); !errors.Is(err, impl.ErrOrderExists) {
		t.Fatalf("duplicate order error = %v, want ErrOrderExists", err)
	}
	if _, err := board.EnqueueNormal("  "); !errors.Is(err, impl.ErrInvalidOrder) {
		t.Fatalf("blank order error = %v, want ErrInvalidOrder", err)
	}
}

func TestDispatchNormalStopsAtCapacity(t *testing.T) {
	board := mustBoard(t, 10)
	for i := 1; i <= 8; i++ {
		mustEnqueue(t, board, orderID(i))
	}
	for i := 0; i < 7; i++ {
		mustDispatch(t, board)
	}
	if orderID, ok := board.DispatchNormal(); ok || orderID != "" {
		t.Fatalf("eighth dispatch = %q, %v, want blocked", orderID, ok)
	}
	state := board.State()
	if state.NormalUsed != 7 || state.ReservedUsed != 0 {
		t.Fatalf("state after dispatch = %+v", state)
	}
}

func TestInsertKeepsNormalSequenceAndUsesReserved(t *testing.T) {
	board := mustBoard(t, 10)
	mustEnqueue(t, board, "n1")
	mustEnqueue(t, board, "n2")
	mustEnqueue(t, board, "n3")
	before := board.NormalQueue()

	insert := mustRequestInsert(t, board, "i1", 3)
	if insert.State != impl.InsertAdmitted || insert.Priority != 3 {
		t.Fatalf("admitted insert = %+v", insert)
	}
	mustOccupy(t, board, "i1")
	state := board.State()
	if state.ReservedUsed != 1 || state.NormalUsed != 0 {
		t.Fatalf("state after insert = %+v", state)
	}
	after := board.ResumeNormalQueue()
	if len(after) != len(before) {
		t.Fatalf("queue length changed from %d to %d", len(before), len(after))
	}
	for i := range before {
		if after[i] != before[i] {
			t.Fatalf("queue[%d] = %q, want %q", i, after[i], before[i])
		}
	}
	stored, ok := board.InsertOf("i1")
	if !ok || stored.State != impl.InsertOccupied {
		t.Fatalf("stored insert = %+v, ok=%v", stored, ok)
	}
}

func TestInsertPriorityCap(t *testing.T) {
	board := mustBoard(t, 10)
	if err := board.SetReservedRatio(40); err != nil {
		t.Fatalf("SetReservedRatio(40) failed: %v", err)
	}
	mustRequestInsert(t, board, "p3-a", 3)
	mustOccupy(t, board, "p3-a")
	mustRequestInsert(t, board, "p3-b", 3)
	mustOccupy(t, board, "p3-b")
	if _, err := board.RequestInsert("p3-c", 3); !errors.Is(err, impl.ErrPriorityQuotaFull) {
		t.Fatalf("third priority-3 error = %v, want ErrPriorityQuotaFull", err)
	}
	mustRequestInsert(t, board, "p2-a", 2)
	mustOccupy(t, board, "p2-a")
	mustRequestInsert(t, board, "p2-b", 2)
	mustOccupy(t, board, "p2-b")
	state := board.State()
	if state.ReservedUsed != 4 {
		t.Fatalf("reserved used = %d, want 4", state.ReservedUsed)
	}
}

func TestInsertFailsWhenReservedFull(t *testing.T) {
	board := mustBoard(t, 10)
	if err := board.SetReservedRatio(40); err != nil {
		t.Fatalf("SetReservedRatio(40) failed: %v", err)
	}
	for _, order := range []string{"p3-a", "p3-b"} {
		mustRequestInsert(t, board, order, 3)
		mustOccupy(t, board, order)
	}
	for _, order := range []string{"p2-a", "p2-b"} {
		mustRequestInsert(t, board, order, 2)
		mustOccupy(t, board, order)
	}
	if _, err := board.RequestInsert("p1-a", 1); !errors.Is(err, impl.ErrReservedFull) {
		t.Fatalf("insert on full reserved error = %v, want ErrReservedFull", err)
	}
	if used := board.State().ReservedUsed; used != 4 {
		t.Fatalf("reserved used = %d, want 4", used)
	}
}

func TestFailedInsertDoesNotConsumeQuota(t *testing.T) {
	board := mustBoard(t, 10)
	if err := board.SetReservedRatio(40); err != nil {
		t.Fatalf("SetReservedRatio(40) failed: %v", err)
	}
	for _, order := range []string{"p3-a", "p3-b"} {
		mustRequestInsert(t, board, order, 3)
		mustOccupy(t, board, order)
	}
	for _, order := range []string{"p2-a", "p2-b"} {
		mustRequestInsert(t, board, order, 2)
		mustOccupy(t, board, order)
	}
	if _, err := board.RequestInsert("p1-a", 1); !errors.Is(err, impl.ErrReservedFull) {
		t.Fatalf("failed insert error = %v, want ErrReservedFull", err)
	}
	if used := board.State().ReservedUsed; used != 4 {
		t.Fatalf("quota after failure = %d, want 4", used)
	}
	mustReleaseSlot(t, board, "p2-a")
	if used := board.State().ReservedUsed; used != 3 {
		t.Fatalf("quota after release = %d, want 3", used)
	}
	mustRequestInsert(t, board, "p1-a", 1)
	mustOccupy(t, board, "p1-a")
	if used := board.State().ReservedUsed; used != 4 {
		t.Fatalf("quota after retry = %d, want 4", used)
	}
}

func TestInsertKeyNormalizes(t *testing.T) {
	board := mustBoard(t, 10)
	keys := []string{board.InsertKey(" ORD-9 "), board.InsertKey("ord-9"), board.InsertKey("Ord-9")}
	for i := 1; i < len(keys); i++ {
		if keys[i] != keys[0] {
			t.Fatalf("key[%d] = %q, want %q", i, keys[i], keys[0])
		}
	}
	if keys[0] != "ord-9" {
		t.Fatalf("normalized key = %q, want ord-9", keys[0])
	}
}

func TestInsertIsIdempotentByKey(t *testing.T) {
	board := mustBoard(t, 10)
	first := mustRequestInsert(t, board, "ORD-7", 2)
	second := mustRequestInsert(t, board, " ord-7 ", 2)
	if first.ID != second.ID {
		t.Fatalf("second insert id = %q, want %q", second.ID, first.ID)
	}
	if used := board.State().ReservedUsed; used != 0 {
		t.Fatalf("reserved used = %d, want 0 before occupy", used)
	}
	mustOccupy(t, board, "ORD-7")
	if err := board.OccupySlot("ORD-7"); !errors.Is(err, impl.ErrAlreadyOccupied) {
		t.Fatalf("second occupy error = %v, want ErrAlreadyOccupied", err)
	}
}

func TestCheckPreemptableRejectsAcceptedOrder(t *testing.T) {
	board := mustBoard(t, 10)
	mustEnqueue(t, board, "n1")
	mustEnqueue(t, board, "n2")
	mustDispatch(t, board)

	preemptable, err := board.CheckPreemptable("n1")
	if err != nil {
		t.Fatalf("CheckPreemptable(n1) failed: %v", err)
	}
	if preemptable {
		t.Fatal("accepted order reported preemptable, want false")
	}
	preemptable, err = board.CheckPreemptable("n2")
	if err != nil {
		t.Fatalf("CheckPreemptable(n2) failed: %v", err)
	}
	if !preemptable {
		t.Fatal("queued order reported not preemptable, want true")
	}
	if _, err := board.CheckPreemptable("missing"); !errors.Is(err, impl.ErrOrderNotFound) {
		t.Fatalf("unknown order error = %v, want ErrOrderNotFound", err)
	}
}

func TestReleaseSlotFreesReservedOnce(t *testing.T) {
	board := mustBoard(t, 10)
	mustRequestInsert(t, board, "i1", 2)
	mustOccupy(t, board, "i1")
	if used := board.State().ReservedUsed; used != 1 {
		t.Fatalf("reserved used = %d, want 1", used)
	}
	mustReleaseSlot(t, board, "i1")
	if used := board.State().ReservedUsed; used != 0 {
		t.Fatalf("reserved used after release = %d, want 0", used)
	}
	mustReleaseSlot(t, board, "i1")
	if used := board.State().ReservedUsed; used != 0 {
		t.Fatalf("reserved used after second release = %d, want 0", used)
	}
	mustRequestInsert(t, board, "i2", 2)
	mustOccupy(t, board, "i2")
	if used := board.State().ReservedUsed; used != 1 {
		t.Fatalf("reserved used after new insert = %d, want 1", used)
	}
}

func TestSnapshotRestoresBoard(t *testing.T) {
	board := mustBoard(t, 10)
	mustEnqueue(t, board, "n1")
	mustEnqueue(t, board, "n2")
	mustDispatch(t, board)
	mustRequestInsert(t, board, "i1", 2)
	mustOccupy(t, board, "i1")

	data, err := board.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := mustBoard(t, 10)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	state := restored.State()
	if state.RatioPercent != 30 || state.ReservedUsed != 1 || state.NormalUsed != 1 {
		t.Fatalf("restored state = %+v", state)
	}
	if len(state.Queue) != 1 || state.Queue[0] != "n2" {
		t.Fatalf("restored queue = %v", state.Queue)
	}
	if len(state.Accepted) != 1 || state.Accepted[0] != "n1" {
		t.Fatalf("restored accepted = %v", state.Accepted)
	}
	insert, ok := restored.InsertOf("i1")
	if !ok || insert.State != impl.InsertOccupied {
		t.Fatalf("restored insert = %+v, ok=%v", insert, ok)
	}
}

func orderID(i int) string {
	return "n" + string(rune('0'+i))
}
