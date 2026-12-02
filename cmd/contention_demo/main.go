// Command contention_demo drives many concurrent composite reservations
// against one resource and records the single-winner outcome.
package main

import (
	"errors"
	"fmt"
	"sync"
	"time"

	task "gsb/batch56-go-app-booking-06"
)

func main() {
	const resource = "multi-function-hall"
	const contenders = 24

	book := task.NewCapacityBook()
	if err := book.DeclareDimensions(resource, []task.DimUsage{
		{Name: "power", Amount: 10},
		{Name: "weight", Amount: 100},
	}); err != nil {
		panic(err)
	}
	if err := book.DefineService(resource, task.ServiceSpec{
		ID: "stage-rig",
		Dims: []task.DimUsage{
			{Name: "power", Amount: 7},
			{Name: "weight", Amount: 80},
		},
	}); err != nil {
		panic(err)
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	winners := make([]string, 0, 1)
	exceeded := 0
	otherErrors := 0

	begin := time.Now()
	for i := 0; i < contenders; i++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			<-start
			id, err := book.ReserveComposite(resource, []string{"stage-rig"})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				winners = append(winners, fmt.Sprintf("worker-%02d:%s", worker, id))
			case errors.Is(err, task.ErrCapacityExceeded):
				exceeded++
			default:
				otherErrors++
			}
		}(i + 1)
	}
	close(start)
	wg.Wait()
	elapsed := time.Since(begin)

	vec, err := book.RecomputeAvailable(resource)
	if err != nil {
		panic(err)
	}

	fmt.Printf("resource            : %s\n", resource)
	fmt.Printf("parallel contenders : %d\n", contenders)
	fmt.Printf("elapsed             : %s\n", elapsed)
	fmt.Printf("winning bookings    : %d %v\n", len(winners), winners)
	fmt.Printf("ErrCapacityExceeded : %d\n", exceeded)
	fmt.Printf("other errors        : %d\n", otherErrors)
	fmt.Printf("booking records     : %d %v\n", len(book.BookingsFor(resource)), book.BookingsFor(resource))
	fmt.Printf("remaining capacity  : power=%d weight=%d\n", vec.Values["power"], vec.Values["weight"])

	if len(winners) != 1 || exceeded != contenders-1 || otherErrors != 0 {
		panic("atomicity invariant broken")
	}
	if vec.Values["power"] != 3 || vec.Values["weight"] != 20 {
		panic("hard capacity limit broken")
	}
	fmt.Println("invariant           : exactly one winner, no partial occupancy, no overdraft")
}
