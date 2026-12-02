package task

import (
	"errors"
	"reflect"
	"testing"
	"time"

	impl "gsb/batch56-go-app-dispatch-02"
)

var deliveryShanghaiLocation = time.FixedZone("Asia/Shanghai", 8*60*60)

func deliveryShanghaiTime(day time.Time, hour, minute, second int) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), hour, minute, second, 0, deliveryShanghaiLocation)
}

func TestDeliveryRecordThreeRoundExhaustionReplay(t *testing.T) {
	location := time.FixedZone("Asia/Shanghai", 8*60*60)
	day := time.Date(2026, 7, 3, 0, 0, 0, 0, location)
	at := func(hour, minute, second int) time.Time {
		return deliveryShanghaiTime(day, hour, minute, second)
	}

	board := impl.NewRoundBoard("board-dispatch-02")
	orderID := "OD-20260703-1703-EXH"
	config := impl.OrderConfig{
		RoundTimeout: time.Minute,
		CandidatesByRound: [][]string{
			{"DRV-101", "DRV-102"},
			{"DRV-203"},
			{"DRV-304"},
		},
	}
	if err := board.RegisterOrder(orderID, config); err != nil {
		t.Fatalf("RegisterOrder: %v", err)
	}

	first, err := board.OfferRound(orderID, at(17, 3, 0))
	if err != nil {
		t.Fatalf("OfferRound r1: %v", err)
	}
	if first.Round != 1 || first.State != impl.OrderOffered {
		t.Fatalf("r1 view = %+v", first)
	}
	if got := first.Candidates; len(got) != 2 || got[0] != "DRV-101" || got[1] != "DRV-102" {
		t.Fatalf("r1 candidates = %v", got)
	}
	if want := at(17, 4, 0); !first.Deadline.Equal(want) {
		t.Fatalf("r1 deadline = %s, want %s", first.Deadline, want)
	}
	frozen, err := board.FreezeCandidates(orderID, 1)
	if err != nil {
		t.Fatalf("FreezeCandidates r1: %v", err)
	}
	frozen[0] = "changed"
	if again, _ := board.FreezeCandidates(orderID, 1); again[0] != "DRV-101" {
		t.Fatalf("frozen r1 copy mutated internal list: %v", again)
	}

	second, err := board.AdvanceOnTimeout(orderID, at(17, 4, 5))
	if err != nil {
		t.Fatalf("Advance r1: %v", err)
	}
	if second.Round != 2 || second.State != impl.OrderOffered || len(second.Candidates) != 1 || second.Candidates[0] != "DRV-203" {
		t.Fatalf("r2 view = %+v", second)
	}

	third, err := board.AdvanceOnTimeout(orderID, at(17, 5, 10))
	if err != nil {
		t.Fatalf("Advance r2: %v", err)
	}
	if third.Round != 3 || third.State != impl.OrderOffered || len(third.Candidates) != 1 || third.Candidates[0] != "DRV-304" {
		t.Fatalf("r3 view = %+v", third)
	}

	terminal, err := board.AdvanceOnTimeout(orderID, at(17, 6, 15))
	if err != nil {
		t.Fatalf("Advance r3 exhausted: %v", err)
	}
	if terminal.State != impl.OrderManual || terminal.Round != 3 {
		t.Fatalf("terminal view = %+v, want round 3 manual", terminal)
	}

	if state, err := board.OrderState(orderID); err != nil || state != impl.OrderManual {
		t.Fatalf("state = %q, %v; want manual", state, err)
	}
	pool := board.ManualPool()
	if len(pool) != 1 || pool[0] != orderID {
		t.Fatalf("ManualPool = %v, want [%s]", pool, orderID)
	}
	if current, ok := board.CurrentRound(orderID); ok {
		t.Fatalf("current round after manual = %+v, true; want absent", current)
	}
	if assignment, ok := board.Assignment(orderID); ok {
		t.Fatalf("assignment after exhaustion = %+v, true; want absent", assignment)
	}

	history := board.RoundHistory(orderID)
	if len(history) != 3 {
		t.Fatalf("history length = %d, want 3: %+v", len(history), history)
	}
	wantHistory := []impl.RoundRecord{
		{Round: 1, Candidates: []string{"DRV-101", "DRV-102"}, Outcome: impl.RoundOutcomeTimeout, StartedAt: at(17, 3, 0), EndedAt: at(17, 4, 5)},
		{Round: 2, Candidates: []string{"DRV-203"}, Outcome: impl.RoundOutcomeTimeout, StartedAt: at(17, 4, 5), EndedAt: at(17, 5, 10)},
		{Round: 3, Candidates: []string{"DRV-304"}, Outcome: impl.RoundOutcomeTimeout, StartedAt: at(17, 5, 10), EndedAt: at(17, 6, 15)},
	}
	for index, want := range wantHistory {
		got := history[index]
		if got.Round != want.Round || got.Outcome != want.Outcome ||
			len(got.Candidates) != len(want.Candidates) || got.StartedAt != want.StartedAt || got.EndedAt != want.EndedAt {
			t.Fatalf("history[%d] = %+v, want %+v", index, got, want)
		}
		for candidateIndex := range want.Candidates {
			if got.Candidates[candidateIndex] != want.Candidates[candidateIndex] {
				t.Fatalf("history[%d] candidates = %v, want %v", index, got.Candidates, want.Candidates)
			}
		}
	}

	ticket, err := board.EscalateManual(orderID, at(17, 6, 15))
	if err != nil {
		t.Fatalf("EscalateManual after auto exhaustion: %v", err)
	}
	if ticket.OrderID != orderID || ticket.Pool != "board-dispatch-02" || ticket.Reason != "all candidate rounds exhausted" || !ticket.At.Equal(at(17, 6, 15)) {
		t.Fatalf("auto ticket = %+v", ticket)
	}
	if _, err := board.AdvanceOnTimeout(orderID, at(17, 7, 15)); !errors.Is(err, impl.ErrOrderState) {
		t.Fatalf("Advance after manual error = %v, want ErrOrderState", err)
	}

	data, err := board.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := impl.NewRoundBoard("board-dispatch-02")
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got := restored.RoundHistory(orderID); len(got) != 3 {
		t.Fatalf("restored history length = %d, want 3", len(got))
	}
	if got := restored.ManualPool(); len(got) != 1 || got[0] != orderID {
		t.Fatalf("restored pool = %v", got)
	}
}

func TestDeliveryRecordLateAcceptAssignmentReplay(t *testing.T) {
	location := time.FixedZone("Asia/Shanghai", 8*60*60)
	day := time.Date(2026, 7, 3, 0, 0, 0, 0, location)
	at := func(hour, minute, second int) time.Time {
		return deliveryShanghaiTime(day, hour, minute, second)
	}

	board := impl.NewRoundBoard("board-dispatch-02")
	orderID := "OD-20260703-1703-PEAK"
	config := impl.OrderConfig{
		RoundTimeout: time.Minute,
		CandidatesByRound: [][]string{
			{"DRV-JIA", "DRV-YI"},
		},
	}
	if err := board.RegisterOrder(orderID, config); err != nil {
		t.Fatalf("RegisterOrder: %v", err)
	}
	view, err := board.OfferRound(orderID, at(17, 3, 0))
	if err != nil {
		t.Fatalf("OfferRound: %v", err)
	}
	if !view.Deadline.Equal(at(17, 4, 0)) {
		t.Fatalf("deadline = %s, want %s", view.Deadline, at(17, 4, 0))
	}

	jia, err := board.AcceptInRound(orderID, "DRV-JIA", at(17, 3, 42))
	if err != nil {
		t.Fatalf("Jia AcceptInRound: %v", err)
	}
	if !jia.Accepted || jia.Late || jia.Round != 1 {
		t.Fatalf("Jia result = %+v, want accepted round 1", jia)
	}
	assignment, ok := board.Assignment(orderID)
	if !ok {
		t.Fatal("Jia assignment missing")
	}
	wantAssignment := impl.Assignment{OrderID: orderID, DriverID: "DRV-JIA", Round: 1, At: at(17, 3, 42)}
	if assignment != wantAssignment {
		t.Fatalf("assignment = %+v, want %+v", assignment, wantAssignment)
	}

	yi, err := board.AcceptInRound(orderID, "DRV-YI", at(17, 4, 7))
	if !errors.Is(err, impl.ErrRoundDecided) {
		t.Fatalf("Yi realtime accept error = %v, want ErrRoundDecided", err)
	}
	if yi.Accepted || yi.Late || yi.Round != 1 {
		t.Fatalf("Yi result = %+v, want rejected round 1", yi)
	}
	if err := board.MarkLate(orderID, "DRV-YI", at(17, 4, 7)); err != nil {
		t.Fatalf("MarkLate: %v", err)
	}
	late := board.LateAccepts(orderID)
	wantLate := []impl.LateAccept{{
		OrderID:  orderID,
		DriverID: "DRV-YI",
		Round:    1,
		At:       at(17, 4, 7),
		Deadline: at(17, 4, 0),
	}}
	if len(late) != 1 || late[0] != wantLate[0] {
		t.Fatalf("late accepts = %+v, want %+v", late, wantLate)
	}

	assignmentAfterLate, ok := board.Assignment(orderID)
	if !ok || assignmentAfterLate != wantAssignment {
		t.Fatalf("assignment after late = %+v, %v; want unchanged %+v", assignmentAfterLate, ok, wantAssignment)
	}
	history := board.RoundHistory(orderID)
	wantHistory := []impl.RoundRecord{{
		Round:      1,
		Candidates: []string{"DRV-JIA", "DRV-YI"},
		Outcome:    impl.RoundOutcomeAccepted,
		StartedAt:  at(17, 3, 0),
		EndedAt:    at(17, 3, 42),
	}}
	if len(history) != 1 || !reflect.DeepEqual(history[0], wantHistory[0]) {
		t.Fatalf("history = %+v, want %+v", history, wantHistory)
	}
	state, err := board.OrderState(orderID)
	if err != nil || state != impl.OrderAssigned {
		t.Fatalf("state = %q, %v; want assigned", state, err)
	}

	data, err := board.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := impl.NewRoundBoard("board-dispatch-02")
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	restoredAssignment, ok := restored.Assignment(orderID)
	if !ok ||
		restoredAssignment.OrderID != wantAssignment.OrderID ||
		restoredAssignment.DriverID != wantAssignment.DriverID ||
		restoredAssignment.Round != wantAssignment.Round ||
		!restoredAssignment.At.Equal(wantAssignment.At) {
		t.Fatalf("restored assignment = %+v, %v", restoredAssignment, ok)
	}
	restoredLate := restored.LateAccepts(orderID)
	if len(restoredLate) != 1 {
		t.Fatalf("restored late = %+v", restoredLate)
	}
	restoredLateRecord := restoredLate[0]
	wantLateRecord := wantLate[0]
	if restoredLateRecord.OrderID != wantLateRecord.OrderID ||
		restoredLateRecord.DriverID != wantLateRecord.DriverID ||
		restoredLateRecord.Round != wantLateRecord.Round ||
		!restoredLateRecord.At.Equal(wantLateRecord.At) ||
		!restoredLateRecord.Deadline.Equal(wantLateRecord.Deadline) {
		t.Fatalf("restored late = %+v, want %+v", restoredLateRecord, wantLateRecord)
	}
	restoredHistory := restored.RoundHistory(orderID)
	if len(restoredHistory) != 1 {
		t.Fatalf("restored history = %+v", restoredHistory)
	}
	restoredRecord := restoredHistory[0]
	wantRecord := wantHistory[0]
	if restoredRecord.Round != wantRecord.Round ||
		restoredRecord.Outcome != wantRecord.Outcome ||
		!reflect.DeepEqual(restoredRecord.Candidates, wantRecord.Candidates) ||
		!restoredRecord.StartedAt.Equal(wantRecord.StartedAt) ||
		!restoredRecord.EndedAt.Equal(wantRecord.EndedAt) {
		t.Fatalf("restored history = %+v, want %+v", restoredRecord, wantRecord)
	}
	restoredState, err := restored.OrderState(orderID)
	if err != nil || restoredState != impl.OrderAssigned {
		t.Fatalf("restored state = %q, %v", restoredState, err)
	}
}
