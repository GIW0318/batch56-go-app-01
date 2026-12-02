package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-dispatch-01"
)

func mustIssue(t *testing.T, board *impl.DispatchToken, orderID string, now, ttl int64) impl.Token {
	t.Helper()
	token, err := board.IssueToken(orderID, now, ttl)
	if err != nil {
		t.Fatalf("IssueToken(%q, %d, %d) failed: %v", orderID, now, ttl, err)
	}
	return token
}

func mustAccept(t *testing.T, board *impl.DispatchToken, orderID, driverID, tokenID string, now int64) impl.AcceptResult {
	t.Helper()
	result, err := board.Accept(orderID, driverID, tokenID, now)
	if err != nil {
		t.Fatalf("Accept(%q, %q, %q, %d) failed: %v", orderID, driverID, tokenID, now, err)
	}
	return result
}

func TestIssueTokenStartsAtFirstGeneration(t *testing.T) {
	board := impl.NewDispatchBoard()
	token := mustIssue(t, board, "order-1", 100, 50)
	if token.Generation != 1 || token.State != impl.TokenActive || token.ExpiresAt != 150 {
		t.Fatalf("first token = %+v, want generation 1 active until 150", token)
	}
	if count := board.DispatchCount("order-1"); count != 1 {
		t.Fatalf("dispatch count = %d, want 1", count)
	}
	state, err := board.OrderStateOf("order-1")
	if err != nil {
		t.Fatalf("OrderStateOf failed: %v", err)
	}
	if state.State != impl.OrderDispatched || state.Generation != 1 {
		t.Fatalf("order state = %+v, want dispatched at generation 1", state)
	}
}

func TestIssueTokenRejectsEmptyOrderID(t *testing.T) {
	board := impl.NewDispatchBoard()
	if _, err := board.IssueToken("", 0, 30); !errors.Is(err, impl.ErrInvalidOrderID) {
		t.Fatalf("empty order id error = %v, want ErrInvalidOrderID", err)
	}
	if _, err := board.IssueToken("order-1", 0, 0); !errors.Is(err, impl.ErrInvalidTTL) {
		t.Fatalf("zero ttl error = %v, want ErrInvalidTTL", err)
	}
}

func TestAcceptRejectsUnknownToken(t *testing.T) {
	board := impl.NewDispatchBoard()
	mustIssue(t, board, "order-1", 0, 100)
	if _, err := board.Accept("order-1", "drv-1", "tok-404", 10); !errors.Is(err, impl.ErrTokenNotFound) {
		t.Fatalf("unknown token error = %v, want ErrTokenNotFound", err)
	}
}

func TestAcceptAdvancesGeneration(t *testing.T) {
	board := impl.NewDispatchBoard()
	token := mustIssue(t, board, "order-1", 0, 100)
	result := mustAccept(t, board, "order-1", "drv-1", token.TokenID, 10)
	if !result.Accepted || result.Reason != impl.AcceptOK {
		t.Fatalf("accept result = %+v, want accepted", result)
	}
	if result.Acceptance.DriverID != "drv-1" || result.Acceptance.Generation != 1 {
		t.Fatalf("acceptance = %+v, want drv-1 at generation 1", result.Acceptance)
	}
	generation, err := board.CurrentGeneration("order-1")
	if err != nil {
		t.Fatalf("CurrentGeneration failed: %v", err)
	}
	if generation != 2 {
		t.Fatalf("generation after accept = %d, want 2", generation)
	}
	state, err := board.OrderStateOf("order-1")
	if err != nil {
		t.Fatalf("OrderStateOf failed: %v", err)
	}
	if state.State != impl.OrderAccepted {
		t.Fatalf("order state = %+v, want accepted", state)
	}
}

func TestAcceptSecondDriverSameTokenIsRejected(t *testing.T) {
	board := impl.NewDispatchBoard()
	token := mustIssue(t, board, "order-1", 0, 100)
	mustAccept(t, board, "order-1", "drv-1", token.TokenID, 10)
	second := mustAccept(t, board, "order-1", "drv-2", token.TokenID, 11)
	if second.Accepted {
		t.Fatalf("second driver result = %+v, want rejection", second)
	}
	if second.Reason != impl.AcceptAlready {
		t.Fatalf("second driver reason = %q, want %q", second.Reason, impl.AcceptAlready)
	}
}

func TestConcurrentAcceptsProduceSingleWinner(t *testing.T) {
	board := impl.NewDispatchBoard()
	token := mustIssue(t, board, "order-1", 0, 1000)
	var wg sync.WaitGroup
	results := make(chan impl.AcceptResult, 8)
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			driverID := "drv-" + string(rune('a'+i))
			result, err := board.Accept("order-1", driverID, token.TokenID, 10)
			if err != nil {
				errs <- err
				return
			}
			results <- result
		}(i)
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Accept failed: %v", err)
	}
	winners := 0
	for result := range results {
		if result.Accepted {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("winners = %d, want exactly 1", winners)
	}
}

func TestConsumeWinningToken(t *testing.T) {
	board := impl.NewDispatchBoard()
	token := mustIssue(t, board, "order-1", 0, 100)
	mustAccept(t, board, "order-1", "drv-1", token.TokenID, 10)
	consumed, err := board.ConsumeToken("order-1", token.TokenID)
	if err != nil {
		t.Fatalf("ConsumeToken failed: %v", err)
	}
	if consumed.State != impl.TokenConsumed {
		t.Fatalf("consumed token = %+v, want consumed state", consumed)
	}
	if _, err := board.ConsumeToken("order-1", token.TokenID); !errors.Is(err, impl.ErrTokenState) {
		t.Fatalf("second consume error = %v, want ErrTokenState", err)
	}
}

func TestConsumeTokenBeforeAcceptIsRejected(t *testing.T) {
	board := impl.NewDispatchBoard()
	token := mustIssue(t, board, "order-1", 0, 100)
	if _, err := board.ConsumeToken("order-1", token.TokenID); !errors.Is(err, impl.ErrTokenState) {
		t.Fatalf("consume before accept error = %v, want ErrTokenState", err)
	}
}

func TestRejectStaleReportsGeneration(t *testing.T) {
	board := impl.NewDispatchBoard()
	first := mustIssue(t, board, "order-1", 0, 100)
	mustIssue(t, board, "order-1", 1, 100)
	rejected, err := board.RejectStale("order-1", first.TokenID)
	if err != nil {
		t.Fatalf("RejectStale failed: %v", err)
	}
	if rejected.Accepted || rejected.Reason != impl.AcceptStale {
		t.Fatalf("stale rejection = %+v, want reason %q", rejected, impl.AcceptStale)
	}
	if _, err := board.RejectStale("order-1", "tok-404"); !errors.Is(err, impl.ErrTokenNotFound) {
		t.Fatalf("unknown stale token error = %v, want ErrTokenNotFound", err)
	}
}

func TestCancelOrderMarksCancelled(t *testing.T) {
	board := impl.NewDispatchBoard()
	mustIssue(t, board, "order-1", 0, 100)
	state, err := board.CancelOrder("order-1", "customer_request")
	if err != nil {
		t.Fatalf("CancelOrder failed: %v", err)
	}
	if state.State != impl.OrderCancelled || state.Cancellations != 1 {
		t.Fatalf("cancelled order = %+v, want cancelled state and one cancellation", state)
	}
}

func TestCancelOrderTwiceIsRejected(t *testing.T) {
	board := impl.NewDispatchBoard()
	mustIssue(t, board, "order-1", 0, 100)
	if _, err := board.CancelOrder("order-1", "customer_request"); err != nil {
		t.Fatalf("first CancelOrder failed: %v", err)
	}
	if _, err := board.CancelOrder("order-1", "duplicate"); !errors.Is(err, impl.ErrOrderCancelled) {
		t.Fatalf("second CancelOrder error = %v, want ErrOrderCancelled", err)
	}
}

func TestResultOfEmptyBeforeAccept(t *testing.T) {
	board := impl.NewDispatchBoard()
	mustIssue(t, board, "order-1", 0, 100)
	if _, ok := board.ResultOf("order-1"); ok {
		t.Fatalf("ResultOf returned a result before any acceptance")
	}
}

func TestIssueAgainSupersedesPreviousToken(t *testing.T) {
	board := impl.NewDispatchBoard()
	first := mustIssue(t, board, "order-1", 0, 100)
	second := mustIssue(t, board, "order-1", 1, 100)
	if second.Generation <= first.Generation {
		t.Fatalf("second token generation = %d, want greater than %d", second.Generation, first.Generation)
	}
	current, err := board.TokenOf("order-1")
	if err != nil {
		t.Fatalf("TokenOf failed: %v", err)
	}
	if current.TokenID != second.TokenID || current.State != impl.TokenActive {
		t.Fatalf("current token = %+v, want %+v active", current, second)
	}
	stale := mustAccept(t, board, "order-1", "drv-1", first.TokenID, 2)
	if stale.Accepted || stale.Reason != impl.AcceptAlready {
		t.Fatalf("superseded token acceptance = %+v, want rejection %q", stale, impl.AcceptAlready)
	}
}

func TestExpiredTokenIsRejected(t *testing.T) {
	board := impl.NewDispatchBoard()
	token := mustIssue(t, board, "order-1", 0, 10)
	result := mustAccept(t, board, "order-1", "drv-1", token.TokenID, 10)
	if result.Accepted || result.Reason != impl.AcceptExpired {
		t.Fatalf("expired token acceptance = %+v, want rejection %q", result, impl.AcceptExpired)
	}
}

func TestOrderStateTracksToken(t *testing.T) {
	board := impl.NewDispatchBoard()
	token := mustIssue(t, board, "order-1", 0, 60)
	state, err := board.OrderStateOf("order-1")
	if err != nil {
		t.Fatalf("OrderStateOf failed: %v", err)
	}
	if state.CurrentToken != token.TokenID || state.Cancellations != 0 {
		t.Fatalf("order state = %+v, want current token %q", state, token.TokenID)
	}
	if _, err := board.OrderStateOf("order-404"); !errors.Is(err, impl.ErrOrderNotFound) {
		t.Fatalf("unknown order state error = %v, want ErrOrderNotFound", err)
	}
}
