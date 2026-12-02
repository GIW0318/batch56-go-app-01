package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch56-go-app-dispatch-02"
)

func concurrencyConfig(rounds ...[]string) impl.OrderConfig {
	return impl.OrderConfig{RoundTimeout: time.Minute, CandidatesByRound: rounds}
}

func TestConcurrentAcceptsProduceExactlyOneAssignment(t *testing.T) {
	board := impl.NewRoundBoard("concurrency-board")
	if err := board.RegisterOrder("race-order", concurrencyConfig([]string{"d1", "d2", "d3", "d4", "d5"})); err != nil {
		t.Fatal(err)
	}
	if _, err := board.OfferRound("race-order", dispatchT0); err != nil {
		t.Fatal(err)
	}

	const goroutineCount = 64
	var wg sync.WaitGroup
	results := make([]impl.AcceptResult, goroutineCount)
	errs := make([]error, goroutineCount)
	start := make(chan struct{})

	for index := 0; index < goroutineCount; index++ {
		driverID := fmt.Sprintf("d%d", index%5+1)
		wg.Add(1)
		go func(index int, driverID string) {
			defer wg.Done()
			<-start
			results[index], errs[index] = board.AcceptInRound("race-order", driverID, dispatchT0.Add(5*time.Second))
		}(index, driverID)
	}
	close(start)
	wg.Wait()

	acceptedCount := 0
	decidedCount := 0
	for index := range results {
		if results[index].Accepted {
			acceptedCount++
			if errs[index] != nil {
				t.Fatalf("accepted result %d returned error %v", index, errs[index])
			}
		}
		if errors.Is(errs[index], impl.ErrRoundDecided) {
			decidedCount++
		}
	}
	if acceptedCount != 1 {
		t.Fatalf("accepted count = %d, want 1; results=%+v", acceptedCount, results)
	}
	if decidedCount != goroutineCount-1 {
		t.Fatalf("ErrRoundDecided count = %d, want %d", decidedCount, goroutineCount-1)
	}
	assignment, ok := board.Assignment("race-order")
	if !ok {
		t.Fatal("assignment missing after concurrent accepts")
	}
	matchingAccepted := 0
	for _, result := range results {
		if result.Accepted && result.DriverID == assignment.DriverID {
			matchingAccepted++
		}
	}
	if matchingAccepted != 1 {
		t.Fatalf("matching accepted results = %d, assignment=%+v", matchingAccepted, assignment)
	}
}

func TestConcurrentOrdersDoNotBlockEachOther(t *testing.T) {
	board := impl.NewRoundBoard("multi-order-board")
	const orderCount = 20
	for index := 0; index < orderCount; index++ {
		orderID := fmt.Sprintf("order-%02d", index)
		driverID := fmt.Sprintf("driver-%02d", index)
		if err := board.RegisterOrder(orderID, concurrencyConfig([]string{driverID})); err != nil {
			t.Fatal(err)
		}
		if _, err := board.OfferRound(orderID, dispatchT0); err != nil {
			t.Fatal(err)
		}
	}

	var wg sync.WaitGroup
	for index := 0; index < orderCount; index++ {
		orderID := fmt.Sprintf("order-%02d", index)
		driverID := fmt.Sprintf("driver-%02d", index)
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := board.AcceptInRound(orderID, driverID, dispatchT0.Add(time.Second))
			if err != nil || !result.Accepted {
				t.Errorf("order %s result=%+v err=%v", orderID, result, err)
			}
		}()
	}
	wg.Wait()

	for index := 0; index < orderCount; index++ {
		orderID := fmt.Sprintf("order-%02d", index)
		driverID := fmt.Sprintf("driver-%02d", index)
		assignment, ok := board.Assignment(orderID)
		if !ok || assignment.DriverID != driverID {
			t.Fatalf("order %s assignment=%+v ok=%v, want %s", orderID, assignment, ok, driverID)
		}
	}
}

func TestBoundaryAtDeadlineIsLate(t *testing.T) {
	board := impl.NewRoundBoard("boundary-board")
	if err := board.RegisterOrder("boundary-order", concurrencyConfig([]string{"d1"})); err != nil {
		t.Fatal(err)
	}
	view, err := board.OfferRound("boundary-order", dispatchT0)
	if err != nil {
		t.Fatal(err)
	}
	result, err := board.AcceptInRound("boundary-order", "d1", view.Deadline)
	if err != nil {
		t.Fatalf("accept at deadline returned error: %v", err)
	}
	if result.Accepted || !result.Late {
		t.Fatalf("deadline result = %+v, want late", result)
	}
	if _, ok := board.Assignment("boundary-order"); ok {
		t.Fatal("accept at deadline created assignment")
	}
}
