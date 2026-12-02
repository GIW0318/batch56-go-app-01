// Command concurrent_rollback_check is the acceptance harness for the
// single-winner invariant: eight goroutines start a rollback to the same
// target generation at the same time, and exactly one repush task may exist.
package main

import (
	"errors"
	"fmt"
	"os"
	"sync"

	impl "gsb/batch56-go-app-catalog-10"
)

const workers = 8

func main() {
	repusher := impl.NewCatalogRepusher([]string{"web", "app", "mobile", "kiosk"})
	mustCreate(repusher, impl.Item{SKU: "A", Title: "A1", Price: 100}, impl.Item{SKU: "B", Title: "B1", Price: 100})
	mustCreate(repusher, impl.Item{SKU: "B", Title: "B2", Price: 200}, impl.Item{SKU: "C", Title: "C1", Price: 50})

	var wg sync.WaitGroup
	var mu sync.Mutex
	winners, pending, unexpected := 0, 0, 0
	var winner impl.RepushTask
	var unexpectedErrs []error

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			task, err := repusher.StartRepush(1)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				winners++
				winner = task
			case errors.Is(err, impl.ErrRepushPending):
				pending++
			default:
				unexpected++
				unexpectedErrs = append(unexpectedErrs, err)
			}
		}()
	}
	wg.Wait()

	taskCount := repusher.TaskCount()
	fmt.Printf("burst: workers=%d winners=%d pending=%d unexpected=%d taskCount=%d visible=%d\n",
		workers, winners, pending, unexpected, taskCount, repusher.VisibleGeneration())
	fmt.Printf("winner task: id=%d from=%d to=%d status=%s\n",
		winner.ID, winner.From, winner.To, winner.Status)
	for _, channel := range []string{"web", "app", "mobile", "kiosk"} {
		cursor, err := repusher.CursorOf(winner.ID, channel)
		if err != nil {
			fmt.Printf("cursor %s error: %v\n", channel, err)
			fail()
		}
		fmt.Printf("cursor %-7s pushed=%d acked=%d total=%d\n",
			cursor.Channel, cursor.Pushed, cursor.Acked, cursor.Total)
	}
	for _, err := range unexpectedErrs {
		fmt.Printf("unexpected StartRepush error: %v\n", err)
	}

	if winners != 1 || pending != workers-1 || unexpected != 0 || taskCount != 1 {
		fail()
	}

	if _, err := repusher.StartRepush(1); !errors.Is(err, impl.ErrRepushPending) {
		fmt.Printf("post-burst StartRepush error = %v, want ErrRepushPending\n", err)
		fail()
	}
	fmt.Println("gate check: second StartRepush while half-applied -> ErrRepushPending")

	aborted, err := repusher.AbortRepush(winner.ID)
	if err != nil {
		fmt.Printf("AbortRepush failed: %v\n", err)
		fail()
	}
	if aborted.Status != impl.RepushAborted || repusher.VisibleGeneration() != 2 {
		fmt.Printf("abort state wrong: task=%+v visible=%d\n", aborted, repusher.VisibleGeneration())
		fail()
	}
	fmt.Println("abort check: task status=aborted, visible stays 2")

	second, err := repusher.StartRepush(1)
	if err != nil {
		fmt.Printf("StartRepush after abort failed: %v\n", err)
		fail()
	}
	if second.ID != 2 || repusher.TaskCount() != 2 {
		fmt.Printf("post-abort task = %+v taskCount=%d, want id=2 count=2\n", second, repusher.TaskCount())
		fail()
	}
	if _, err := repusher.AbortRepush(second.ID); err != nil {
		fmt.Printf("second AbortRepush failed: %v\n", err)
		fail()
	}

	fmt.Println("RESULT: PASS - eight concurrent starts established exactly one task")
}

func mustCreate(repusher *impl.CatalogGenerationRepusher, items ...impl.Item) {
	if _, err := repusher.CreateGeneration(items); err != nil {
		fmt.Printf("CreateGeneration failed: %v\n", err)
		os.Exit(2)
	}
}

func fail() {
	fmt.Println("RESULT: FAIL")
	os.Exit(1)
}
