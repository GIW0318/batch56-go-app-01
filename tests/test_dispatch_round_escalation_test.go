package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch56-go-app-dispatch-02"
)

var dispatchT0 = time.Date(2026, 7, 3, 17, 0, 0, 0, time.UTC)

func dispatchTestConfig() impl.OrderConfig {
	return impl.OrderConfig{
		RoundTimeout: 30 * time.Second,
		CandidatesByRound: [][]string{
			{"d2", "d1"},
			{"d3"},
			{"d4"},
		},
	}
}

func registerDispatchOrder(t *testing.T, board *impl.DispatchRound, orderID string, cfg impl.OrderConfig) {
	t.Helper()
	if err := board.RegisterOrder(orderID, cfg); err != nil {
		t.Fatalf("RegisterOrder(%q) returned error: %v", orderID, err)
	}
}

func TestRegisterOrderValidatesConfig(t *testing.T) {
	board := impl.NewRoundBoard("board-1")
	if err := board.RegisterOrder("", dispatchTestConfig()); !errors.Is(err, impl.ErrInvalidOrder) {
		t.Fatalf("empty order id error = %v, want ErrInvalidOrder", err)
	}
	cfg := dispatchTestConfig()
	cfg.RoundTimeout = 0
	if err := board.RegisterOrder("o1", cfg); !errors.Is(err, impl.ErrInvalidOrder) {
		t.Fatalf("zero timeout error = %v, want ErrInvalidOrder", err)
	}
	cfg = dispatchTestConfig()
	cfg.CandidatesByRound[0] = nil
	if err := board.RegisterOrder("o1", cfg); !errors.Is(err, impl.ErrInvalidOrder) {
		t.Fatalf("empty candidate round error = %v, want ErrInvalidOrder", err)
	}
	cfg = dispatchTestConfig()
	cfg.CandidatesByRound[0] = []string{"d1", "d1"}
	if err := board.RegisterOrder("o1", cfg); !errors.Is(err, impl.ErrInvalidOrder) {
		t.Fatalf("duplicate candidate error = %v, want ErrInvalidOrder", err)
	}
	registerDispatchOrder(t, board, "o1", dispatchTestConfig())
	if err := board.RegisterOrder("o1", dispatchTestConfig()); !errors.Is(err, impl.ErrInvalidOrder) {
		t.Fatalf("duplicate order error = %v, want ErrInvalidOrder", err)
	}
}

func TestOfferRoundFreezesCandidateOrder(t *testing.T) {
	board := impl.NewRoundBoard("board-1")
	registerDispatchOrder(t, board, "o1", dispatchTestConfig())
	view, err := board.OfferRound("o1", dispatchT0)
	if err != nil {
		t.Fatalf("OfferRound returned error: %v", err)
	}
	if view.Round != 1 || view.State != impl.OrderOffered {
		t.Fatalf("round view = %+v, want round 1 offered", view)
	}
	if len(view.Candidates) != 2 || view.Candidates[0] != "d2" || view.Candidates[1] != "d1" {
		t.Fatalf("candidates = %v, want [d2 d1]", view.Candidates)
	}
	if !view.Deadline.Equal(dispatchT0.Add(30 * time.Second)) {
		t.Fatalf("deadline = %s, want %s", view.Deadline, dispatchT0.Add(30*time.Second))
	}
	current, ok := board.CurrentRound("o1")
	if !ok || current.Round != 1 {
		t.Fatalf("CurrentRound = %+v, %v, want round 1", current, ok)
	}
}

func TestAcceptBeforeDeadlineAssigns(t *testing.T) {
	board := impl.NewRoundBoard("board-1")
	registerDispatchOrder(t, board, "o1", dispatchTestConfig())
	if _, err := board.OfferRound("o1", dispatchT0); err != nil {
		t.Fatalf("OfferRound returned error: %v", err)
	}
	result, err := board.AcceptInRound("o1", "d1", dispatchT0.Add(10*time.Second))
	if err != nil {
		t.Fatalf("AcceptInRound returned error: %v", err)
	}
	if !result.Accepted || result.Late || result.Round != 1 {
		t.Fatalf("accept result = %+v, want accepted round 1", result)
	}
	assignment, ok := board.Assignment("o1")
	if !ok {
		t.Fatal("Assignment did not find accepted order")
	}
	if assignment.DriverID != "d1" || assignment.Round != 1 {
		t.Fatalf("assignment = %+v, want driver d1 round 1", assignment)
	}
}

func TestSecondAcceptInSameRoundHasNoEffect(t *testing.T) {
	board := impl.NewRoundBoard("board-1")
	registerDispatchOrder(t, board, "o1", dispatchTestConfig())
	if _, err := board.OfferRound("o1", dispatchT0); err != nil {
		t.Fatalf("OfferRound returned error: %v", err)
	}
	if _, err := board.AcceptInRound("o1", "d1", dispatchT0.Add(10*time.Second)); err != nil {
		t.Fatalf("first AcceptInRound returned error: %v", err)
	}
	result, err := board.AcceptInRound("o1", "d2", dispatchT0.Add(11*time.Second))
	if !errors.Is(err, impl.ErrRoundDecided) {
		t.Fatalf("second accept error = %v, want ErrRoundDecided", err)
	}
	if result.Accepted {
		t.Fatalf("second accept result = %+v, want not accepted", result)
	}
	assignment, ok := board.Assignment("o1")
	if !ok || assignment.DriverID != "d1" {
		t.Fatalf("assignment = %+v, %v, want driver d1", assignment, ok)
	}
	if got := len(board.LateAccepts("o1")); got != 0 {
		t.Fatalf("late accept count = %d, want 0", got)
	}
}

func TestAcceptAfterDeadlineIsLate(t *testing.T) {
	board := impl.NewRoundBoard("board-1")
	registerDispatchOrder(t, board, "o1", dispatchTestConfig())
	if _, err := board.OfferRound("o1", dispatchT0); err != nil {
		t.Fatalf("OfferRound returned error: %v", err)
	}
	result, err := board.AcceptInRound("o1", "d1", dispatchT0.Add(31*time.Second))
	if err != nil {
		t.Fatalf("late AcceptInRound returned error: %v", err)
	}
	if result.Accepted || !result.Late {
		t.Fatalf("late accept result = %+v, want accepted=false late=true", result)
	}
	if _, ok := board.Assignment("o1"); ok {
		t.Fatal("late accept created an assignment")
	}
	late := board.LateAccepts("o1")
	if len(late) != 1 {
		t.Fatalf("late accept count = %d, want 1", len(late))
	}
	if late[0].DriverID != "d1" || !late[0].Deadline.Equal(dispatchT0.Add(30*time.Second)) {
		t.Fatalf("late record = %+v, want d1 at original deadline", late[0])
	}
}

func TestAdvanceOnTimeoutStartsNextRound(t *testing.T) {
	board := impl.NewRoundBoard("board-1")
	registerDispatchOrder(t, board, "o1", dispatchTestConfig())
	if _, err := board.OfferRound("o1", dispatchT0); err != nil {
		t.Fatalf("OfferRound returned error: %v", err)
	}
	view, err := board.AdvanceOnTimeout("o1", dispatchT0.Add(31*time.Second))
	if err != nil {
		t.Fatalf("AdvanceOnTimeout returned error: %v", err)
	}
	if view.Round != 2 || view.State != impl.OrderOffered {
		t.Fatalf("second round view = %+v, want round 2 offered", view)
	}
	if len(view.Candidates) != 1 || view.Candidates[0] != "d3" {
		t.Fatalf("second round candidates = %v, want [d3]", view.Candidates)
	}
	history := board.RoundHistory("o1")
	if len(history) != 1 || history[0].Outcome != impl.RoundOutcomeTimeout {
		t.Fatalf("history = %+v, want one timeout record", history)
	}
}

func TestAdvanceDoesNotReorderFrozenCandidates(t *testing.T) {
	board := impl.NewRoundBoard("board-1")
	cfg := impl.OrderConfig{
		RoundTimeout: 30 * time.Second,
		CandidatesByRound: [][]string{
			{"d1"},
			{"z", "a"},
		},
	}
	registerDispatchOrder(t, board, "o1", cfg)
	if _, err := board.OfferRound("o1", dispatchT0); err != nil {
		t.Fatalf("OfferRound returned error: %v", err)
	}
	if _, err := board.AdvanceOnTimeout("o1", dispatchT0.Add(31*time.Second)); err != nil {
		t.Fatalf("AdvanceOnTimeout returned error: %v", err)
	}
	frozen, err := board.FreezeCandidates("o1", 2)
	if err != nil {
		t.Fatalf("FreezeCandidates returned error: %v", err)
	}
	if len(frozen) != 2 || frozen[0] != "z" || frozen[1] != "a" {
		t.Fatalf("frozen round 2 candidates = %v, want [z a]", frozen)
	}
}

func TestExhaustedCandidatesEscalateManual(t *testing.T) {
	board := impl.NewRoundBoard("board-1")
	cfg := impl.OrderConfig{
		RoundTimeout:      30 * time.Second,
		CandidatesByRound: [][]string{{"d1"}},
	}
	registerDispatchOrder(t, board, "o1", cfg)
	if _, err := board.OfferRound("o1", dispatchT0); err != nil {
		t.Fatalf("OfferRound returned error: %v", err)
	}
	if _, err := board.AdvanceOnTimeout("o1", dispatchT0.Add(31*time.Second)); err != nil {
		t.Fatalf("AdvanceOnTimeout returned error: %v", err)
	}
	pool := board.ManualPool()
	if len(pool) != 1 || pool[0] != "o1" {
		t.Fatalf("manual pool = %v, want [o1]", pool)
	}
	state, err := board.OrderState("o1")
	if err != nil {
		t.Fatalf("OrderState returned error: %v", err)
	}
	if state != impl.OrderManual {
		t.Fatalf("order state = %q, want %q", state, impl.OrderManual)
	}
	if _, ok := board.Assignment("o1"); ok {
		t.Fatal("exhausted order unexpectedly has an assignment")
	}
	if _, err := board.AdvanceOnTimeout("o1", dispatchT0.Add(62*time.Second)); !errors.Is(err, impl.ErrOrderState) {
		t.Fatalf("advance after manual error = %v, want ErrOrderState", err)
	}
}

func TestFreezeCandidatesReturnsCopy(t *testing.T) {
	board := impl.NewRoundBoard("board-1")
	registerDispatchOrder(t, board, "o1", dispatchTestConfig())
	if _, err := board.OfferRound("o1", dispatchT0); err != nil {
		t.Fatalf("OfferRound returned error: %v", err)
	}
	frozen, err := board.FreezeCandidates("o1", 1)
	if err != nil {
		t.Fatalf("FreezeCandidates returned error: %v", err)
	}
	if len(frozen) != 2 {
		t.Fatalf("frozen candidate count = %d, want 2", len(frozen))
	}
	frozen[0] = "hacked"
	again, err := board.FreezeCandidates("o1", 1)
	if err != nil {
		t.Fatalf("second FreezeCandidates returned error: %v", err)
	}
	if again[0] != "d2" {
		t.Fatalf("frozen candidates changed to %v, want original [d2 d1]", again)
	}
}

func TestRoundHistoryRecordsTimeoutRounds(t *testing.T) {
	board := impl.NewRoundBoard("board-1")
	registerDispatchOrder(t, board, "o1", dispatchTestConfig())
	if _, err := board.OfferRound("o1", dispatchT0); err != nil {
		t.Fatalf("OfferRound returned error: %v", err)
	}
	if _, err := board.AdvanceOnTimeout("o1", dispatchT0.Add(31*time.Second)); err != nil {
		t.Fatalf("first AdvanceOnTimeout returned error: %v", err)
	}
	if _, err := board.AdvanceOnTimeout("o1", dispatchT0.Add(62*time.Second)); err != nil {
		t.Fatalf("second AdvanceOnTimeout returned error: %v", err)
	}
	history := board.RoundHistory("o1")
	if len(history) != 2 {
		t.Fatalf("history length = %d, want 2", len(history))
	}
	for i, record := range history {
		if record.Round != i+1 {
			t.Fatalf("history %d round = %d, want %d", i, record.Round, i+1)
		}
		if record.Outcome != impl.RoundOutcomeTimeout {
			t.Fatalf("history %d outcome = %q, want timeout", i, record.Outcome)
		}
	}
	current, ok := board.CurrentRound("o1")
	if !ok || current.Round != 3 {
		t.Fatalf("current round = %+v, %v, want round 3", current, ok)
	}
}

func TestLateAcceptsRecordedWithoutAssignment(t *testing.T) {
	board := impl.NewRoundBoard("board-1")
	registerDispatchOrder(t, board, "o1", dispatchTestConfig())
	if _, err := board.OfferRound("o1", dispatchT0); err != nil {
		t.Fatalf("OfferRound returned error: %v", err)
	}
	if _, err := board.AcceptInRound("o1", "d1", dispatchT0.Add(31*time.Second)); err != nil {
		t.Fatalf("first late accept returned error: %v", err)
	}
	if _, err := board.AcceptInRound("o1", "d2", dispatchT0.Add(32*time.Second)); err != nil {
		t.Fatalf("second late accept returned error: %v", err)
	}
	late := board.LateAccepts("o1")
	if len(late) != 2 {
		t.Fatalf("late accept count = %d, want 2", len(late))
	}
	if late[0].DriverID != "d1" || late[1].DriverID != "d2" {
		t.Fatalf("late accept order = %+v, want d1 then d2", late)
	}
	if _, ok := board.Assignment("o1"); ok {
		t.Fatal("late accepts created an assignment")
	}
}

func TestAdvanceAfterAcceptRejected(t *testing.T) {
	board := impl.NewRoundBoard("board-1")
	registerDispatchOrder(t, board, "o1", dispatchTestConfig())
	if _, err := board.OfferRound("o1", dispatchT0); err != nil {
		t.Fatalf("OfferRound returned error: %v", err)
	}
	if _, err := board.AcceptInRound("o1", "d1", dispatchT0.Add(10*time.Second)); err != nil {
		t.Fatalf("AcceptInRound returned error: %v", err)
	}
	if _, err := board.AdvanceOnTimeout("o1", dispatchT0.Add(31*time.Second)); !errors.Is(err, impl.ErrOrderState) {
		t.Fatalf("advance after accept error = %v, want ErrOrderState", err)
	}
	assignment, ok := board.Assignment("o1")
	if !ok || assignment.DriverID != "d1" {
		t.Fatalf("assignment after rejected advance = %+v, %v, want d1", assignment, ok)
	}
}

func TestUnknownOrderErrors(t *testing.T) {
	board := impl.NewRoundBoard("board-1")
	if _, err := board.OfferRound("missing", dispatchT0); !errors.Is(err, impl.ErrOrderNotFound) {
		t.Fatalf("unknown offer error = %v, want ErrOrderNotFound", err)
	}
	if _, err := board.AcceptInRound("missing", "d1", dispatchT0); !errors.Is(err, impl.ErrOrderNotFound) {
		t.Fatalf("unknown accept error = %v, want ErrOrderNotFound", err)
	}
	if _, err := board.FreezeCandidates("missing", 1); !errors.Is(err, impl.ErrOrderNotFound) {
		t.Fatalf("unknown freeze error = %v, want ErrOrderNotFound", err)
	}
	if _, err := board.OrderState("missing"); !errors.Is(err, impl.ErrOrderNotFound) {
		t.Fatalf("unknown state error = %v, want ErrOrderNotFound", err)
	}
}

func TestSnapshotRestoreKeepsAssignment(t *testing.T) {
	board := impl.NewRoundBoard("board-1")
	registerDispatchOrder(t, board, "o1", dispatchTestConfig())
	if _, err := board.OfferRound("o1", dispatchT0); err != nil {
		t.Fatalf("OfferRound returned error: %v", err)
	}
	if _, err := board.AcceptInRound("o1", "d1", dispatchT0.Add(10*time.Second)); err != nil {
		t.Fatalf("AcceptInRound returned error: %v", err)
	}
	data, err := board.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot returned error: %v", err)
	}
	restored := impl.NewRoundBoard("board-1")
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore returned error: %v", err)
	}
	assignment, ok := restored.Assignment("o1")
	if !ok || assignment.DriverID != "d1" {
		t.Fatalf("restored assignment = %+v, %v, want d1", assignment, ok)
	}
	if got := len(restored.RoundHistory("o1")); got != 1 {
		t.Fatalf("restored history length = %d, want 1", got)
	}
	state, err := restored.OrderState("o1")
	if err != nil {
		t.Fatalf("restored OrderState returned error: %v", err)
	}
	if state != impl.OrderAssigned {
		t.Fatalf("restored order state = %q, want %q", state, impl.OrderAssigned)
	}
}

func TestOrderStateTransitions(t *testing.T) {
	board := impl.NewRoundBoard("board-1")
	registerDispatchOrder(t, board, "o1", dispatchTestConfig())
	state, err := board.OrderState("o1")
	if err != nil {
		t.Fatalf("OrderState after register returned error: %v", err)
	}
	if state != impl.OrderWaiting {
		t.Fatalf("state after register = %q, want %q", state, impl.OrderWaiting)
	}
	if _, err := board.OfferRound("o1", dispatchT0); err != nil {
		t.Fatalf("OfferRound returned error: %v", err)
	}
	state, err = board.OrderState("o1")
	if err != nil {
		t.Fatalf("OrderState after offer returned error: %v", err)
	}
	if state != impl.OrderOffered {
		t.Fatalf("state after offer = %q, want %q", state, impl.OrderOffered)
	}
	if _, err := board.AcceptInRound("o1", "d1", dispatchT0.Add(10*time.Second)); err != nil {
		t.Fatalf("AcceptInRound returned error: %v", err)
	}
	state, err = board.OrderState("o1")
	if err != nil {
		t.Fatalf("OrderState after accept returned error: %v", err)
	}
	if state != impl.OrderAssigned {
		t.Fatalf("state after accept = %q, want %q", state, impl.OrderAssigned)
	}
}
