// Command demo reproduces the two incident scenarios of the cancel book:
// a duplicated cancel request and concurrent cancel submissions. All sample
// data is written exclusively through the public CancelRelease entry points.
//
// Usage:
//
//	go run ./demo duplicate
//	go run ./demo concurrent
package main

import (
	"fmt"
	"os"
	"sync"
	"time"

	task "gsb/batch56-go-app-dispatch-06"
)

func newBook() *task.CancelRelease {
	book := task.NewCancelBook(task.CancelConfig{PerKMMinor: 120, PerWaitMinuteMinor: 50})
	must(book.RegisterArea("east", 3))
	must(book.RegisterOrder(task.Order{ID: "order-1", AreaID: "east", DriverID: "driver-1"}))
	must(book.SetTripRecord("order-1", 2.0))
	return book
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func report(book *task.CancelRelease, label string, cancel task.Cancellation) {
	fmt.Printf("[%s] key=%s stage=%s compensation=%s released=%v\n",
		label, cancel.Key, cancel.Stage, cancel.CompensationID, cancel.Released)
	if comp, ok := book.Compensation(cancel.OrderID); ok {
		fmt.Printf("[%s] compensation id=%s mileage=%d wait=%d total=%d state=%s\n",
			label, comp.ID, comp.MileageMinor, comp.WaitMinor, comp.TotalMinor, comp.State)
	}
	fmt.Printf("[%s] free capacity in east = %d\n", label, book.CapacityInArea("east"))
}

func runDuplicate() {
	fmt.Printf("scenario=duplicate-cancel started=%s\n", time.Now().Format(time.RFC3339))
	book := newBook()
	fmt.Println("setup: area east capacity 3, order-1 accepted, trip record 2.0 km")
	first, err := book.CancelAfterAccept("order-1", "req-1", 2.0, 3)
	must(err)
	report(book, "submit#1", first)
	second, err := book.CancelAfterAccept("order-1", "req-1", 2.0, 3)
	must(err)
	report(book, "submit#2", second)
	if first.CompensationID != second.CompensationID {
		panic("duplicate cancel produced a second compensation")
	}
	fmt.Printf("verdict: same cancel key %s converged to one cancellation and one compensation\n", first.Key)
}

func runConcurrent() {
	fmt.Printf("scenario=concurrent-cancel started=%s\n", time.Now().Format(time.RFC3339))
	book := newBook()
	fmt.Println("setup: area east capacity 3, order-1 accepted, trip record 2.0 km")
	const submitters = 8
	cancels := make([]task.Cancellation, submitters)
	errs := make([]error, submitters)
	var wg sync.WaitGroup
	for i := 0; i < submitters; i++ {
		wg.Add(1)
		go func(slot int) {
			defer wg.Done()
			cancels[slot], errs[slot] = book.CancelAfterAccept("order-1", "req-1", 2.0, 3)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		must(err)
		fmt.Printf("[goroutine-%d] key=%s compensation=%s released=%v\n",
			i, cancels[i].Key, cancels[i].CompensationID, cancels[i].Released)
	}
	for i := 1; i < submitters; i++ {
		if cancels[i].CompensationID != cancels[0].CompensationID {
			panic("concurrent cancels produced diverging compensations")
		}
	}
	comp, ok := book.Compensation("order-1")
	if !ok {
		panic("compensation missing after concurrent cancel")
	}
	fmt.Printf("result: compensation id=%s total=%d state=%s\n", comp.ID, comp.TotalMinor, comp.State)
	fmt.Printf("result: free capacity in east = %d (released exactly once)\n", book.CapacityInArea("east"))
	fmt.Println("verdict: 8 concurrent submissions converged to one cancellation, one compensation, one release")
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: demo <duplicate|concurrent>")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "duplicate":
		runDuplicate()
	case "concurrent":
		runConcurrent()
	default:
		fmt.Fprintln(os.Stderr, "unknown scenario: "+os.Args[1])
		os.Exit(2)
	}
}
