package main

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	task "gsb/batch56-go-app-moderation-08"
)

var base = time.Date(2026, 5, 4, 10, 0, 0, 0, time.UTC)

func day(n int) time.Time {
	return base.AddDate(0, 0, n)
}

func check(ok bool, format string, args ...any) {
	if !ok {
		fmt.Printf("  [FAIL] "+format+"\n", args...)
		os.Exit(1)
	}
	fmt.Printf("  [ok] "+format+"\n", args...)
}

func post(cap *task.ModerationCreditDailyCap, author, key string, delta int, at time.Time) task.LedgerEntry {
	entry, err := cap.PostEvent(author, key, delta, at)
	if err != nil {
		fmt.Printf("PostEvent(%s, %s, %d) failed: %v\n", author, key, delta, err)
		os.Exit(1)
	}
	return entry
}

func concurrency() {
	fmt.Println("=== selfcheck 1/3: concurrent PostEvent against the daily cap ===")
	cap := task.NewModerationCreditDailyCap(100, 10, 10)
	var wg sync.WaitGroup
	entries := make([]task.LedgerEntry, 200)
	for i := 0; i < len(entries); i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			entries[i] = post(cap, "author-concurrent", fmt.Sprintf("deduct-%03d", i), -1, day(0))
		}(i)
	}
	wg.Wait()

	applied := 0
	pooled := 0
	bad := 0
	for _, entry := range entries {
		if entry.Applied != 0 && entry.Applied != -1 {
			bad++
		}
		if entry.Applied+entry.Pooled != entry.Delta {
			bad++
		}
		applied += entry.Applied
		pooled += entry.Pooled
	}
	check(bad == 0, "all 200 entries conserve Delta=Applied+Pooled")
	check(applied == -10, "sum of Applied = %d, want -10", applied)
	check(pooled == -190, "sum of Pooled = %d, want -190", pooled)
	check(cap.CreditOf("author-concurrent") == 90, "Credit = %d, want 90", cap.CreditOf("author-concurrent"))
	check(cap.PendingPool("author-concurrent") == -190, "PendingPool = %d, want -190", cap.PendingPool("author-concurrent"))
	check(len(cap.Ledger("author-concurrent")) == 200, "Ledger length = %d, want 200", len(cap.Ledger("author-concurrent")))

	mixed := task.NewModerationCreditDailyCap(100, 10, 10)
	for i := 0; i < 50; i++ {
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			post(mixed, "author-mixed", fmt.Sprintf("add-%02d", i), 1, day(0))
		}(i)
		go func(i int) {
			defer wg.Done()
			post(mixed, "author-mixed", fmt.Sprintf("deduct-%02d", i), -1, day(0))
		}(i)
	}
	wg.Wait()
	check(mixed.CreditOf("author-mixed") == 100, "mixed-day Credit = %d, want 100", mixed.CreditOf("author-mixed"))
	check(mixed.PendingPool("author-mixed") == 0, "mixed-day signed PendingPool = %d, want 0", mixed.PendingPool("author-mixed"))
	check(len(mixed.Ledger("author-mixed")) == 100, "mixed-day Ledger length = %d, want 100", len(mixed.Ledger("author-mixed")))

	sameKey := task.NewModerationCreditDailyCap(100, 10, 10)
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			post(sameKey, "author-same-key", "same-key", -5, day(0))
		}()
	}
	wg.Wait()
	check(len(sameKey.Ledger("author-same-key")) == 1, "same-key Ledger length = %d, want 1", len(sameKey.Ledger("author-same-key")))
	check(sameKey.CreditOf("author-same-key") == 95, "same-key Credit = %d, want 95", sameKey.CreditOf("author-same-key"))
	fmt.Println("RESULT concurrency: PASS")
}

func crossday() {
	fmt.Println("=== selfcheck 2/3: cross-day FIFO pool release ===")
	cap := task.NewModerationCreditDailyCap(100, 10, 10)
	first := post(cap, "author-carry", "carry", -35, day(0))
	check(first.Applied == -10 && first.Pooled == -25, "day0 split = %d/%d, want -10/-25", first.Applied, first.Pooled)
	settled, err := cap.SettleDay("author-carry", day(0))
	check(err == nil && settled == -10, "SettleDay day0 = %d, %v, want -10, nil", settled, err)
	for i, want := range []int{-10, -10, -5} {
		released, err := cap.ReleasePool("author-carry", day(i+1))
		check(err == nil && released == want, "day%d ReleasePool = %d, %v, want %d, nil", i+1, released, err, want)
	}
	check(cap.CreditOf("author-carry") == 65, "final Credit = %d, want 65", cap.CreditOf("author-carry"))
	check(cap.PendingPool("author-carry") == 0, "final PendingPool = %d, want 0", cap.PendingPool("author-carry"))
	check(cap.TierOf("author-carry") == task.TierNormal, "final tier = %q, want normal", cap.TierOf("author-carry"))
	check(len(cap.Ledger("author-carry")) == 1, "releases created no ledger entries")

	incident := task.NewModerationCreditDailyCap(92, 10, 10)
	mondayNet := 0
	for i := 0; i < 7; i++ {
		entry := post(incident, "author-incident", fmt.Sprintf("monday-%d", i), -5, day(0))
		mondayNet += entry.Applied
	}
	check(mondayNet == -10, "Monday applied net = %d, want -10 (seven -5 events)", mondayNet)
	check(incident.CreditOf("author-incident") == 82, "Monday Credit = %d, want 82", incident.CreditOf("author-incident"))
	check(incident.PendingPool("author-incident") == -25, "Monday PendingPool = %d, want -25", incident.PendingPool("author-incident"))
	settled, err = incident.SettleDay("author-incident", day(0))
	check(err == nil && settled == -10, "Monday SettleDay = %d, %v, want -10, nil", settled, err)

	supplement := post(incident, "author-incident", "tuesday-supplement", -4, day(1))
	check(supplement.Applied == -4 && supplement.Pooled == 0, "Tuesday supplement split = %d/%d, want -4/0", supplement.Applied, supplement.Pooled)
	released, err := incident.ReleasePool("author-incident", day(1))
	check(err == nil && released == -6, "Tuesday release shares remaining quota = %d, %v, want -6, nil", released, err)
	again, err := incident.ReleasePool("author-incident", day(1))
	check(err == nil && again == 0, "same-day exhausted release = %d, %v, want 0, nil", again, err)
	released, err = incident.ReleasePool("author-incident", day(2))
	check(err == nil && released == -10, "Wednesday release = %d, %v, want -10, nil", released, err)
	released, err = incident.ReleasePool("author-incident", day(3))
	check(err == nil && released == -9, "Thursday release = %d, %v, want -9, nil", released, err)
	check(incident.CreditOf("author-incident") == 53, "incident final Credit = %d, want 53", incident.CreditOf("author-incident"))
	check(incident.PendingPool("author-incident") == 0, "incident final PendingPool = %d, want 0", incident.PendingPool("author-incident"))
	check(incident.TierOf("author-incident") == task.TierNormal, "incident final tier = %q, want normal", incident.TierOf("author-incident"))

	fifo := task.NewModerationCreditDailyCap(100, 10, 10)
	post(fifo, "author-fifo", "add", 15, day(0))
	post(fifo, "author-fifo", "deduct", -15, day(0))
	released, err = fifo.ReleasePool("author-fifo", day(1))
	check(err == nil && released == 0, "FIFO day1 net release = %d, %v, want 0, nil", released, err)
	check(fifo.PendingPool("author-fifo") == 0, "FIFO pool cleared = %d, want 0", fifo.PendingPool("author-fifo"))
	fmt.Println("RESULT crossday: PASS")
}

func closed() {
	fmt.Println("=== selfcheck 3/3: backfill after SettleDay closes the day ===")
	cap := task.NewModerationCreditDailyCap(100, 10, 10)
	orig := post(cap, "author-closed", "evt-open", -5, day(0))
	first, err := cap.SettleDay("author-closed", day(0))
	check(err == nil && first == -5, "first SettleDay = %d, %v, want -5, nil", first, err)
	second, err := cap.SettleDay("author-closed", day(0))
	check(err == nil && second == -5, "repeat SettleDay = %d, %v, want cached -5, nil", second, err)
	check(cap.CreditOf("author-closed") == 95, "settlement does not move Credit = %d, want 95", cap.CreditOf("author-closed"))

	_, err = cap.PostEvent("author-closed", "evt-late", -1, day(0))
	check(errors.Is(err, task.ErrDayClosed), "late backfill error = %v, want ErrDayClosed", err)
	check(cap.CreditOf("author-closed") == 95, "rejected backfill Credit = %d, want 95", cap.CreditOf("author-closed"))
	check(len(cap.Ledger("author-closed")) == 1, "rejected backfill added no ledger row")

	_, err = cap.PostEvent("author-closed", "", -1, day(0))
	check(errors.Is(err, task.ErrEmptyEventKey), "empty event key error = %v, want ErrEmptyEventKey", err)
	replay, err := cap.PostEvent("author-closed", "evt-open", -99, day(2))
	check(err == nil && replay == orig, "closed-day duplicate returned original entry")

	post(cap, "author-closed", "evt-day1", -2, day(1))
	day1, err := cap.SettleDay("author-closed", day(1))
	check(err == nil && day1 == -2, "day1 SettleDay = %d, %v, want -2, nil", day1, err)
	check(cap.CreditOf("author-closed") == 93, "Credit after day1 = %d, want 93", cap.CreditOf("author-closed"))

	data, err := cap.Snapshot()
	check(err == nil && len(data) > 0, "Snapshot produced %d bytes, err=%v", len(data), err)
	restored := task.NewModerationCreditDailyCap(0, 10, 10)
	check(restored.Restore(data) == nil, "Restore loaded %d-byte snapshot", len(data))
	check(restored.CreditOf("author-closed") == 93, "restored Credit = %d, want 93", restored.CreditOf("author-closed"))
	check(len(restored.Ledger("author-closed")) == 2, "restored Ledger length = %d, want 2", len(restored.Ledger("author-closed")))
	check(restored.Ledger("author-closed")[0] == cap.Ledger("author-closed")[0], "restored ledger entry is identical")
	_, err = restored.PostEvent("author-closed", "evt-late", -1, day(0))
	check(errors.Is(err, task.ErrDayClosed), "restored day0 still closed: %v", err)

	check(cap.AdjustManual("author-closed", -7, day(2)) == nil, "AdjustManual(-7) accepted")
	check(cap.CreditOf("author-closed") == 86, "after manual -7 Credit = %d, want 86", cap.CreditOf("author-closed"))
	check(cap.TierOf("author-closed") == task.TierTrusted, "tier at 86 = %q, want trusted", cap.TierOf("author-closed"))
	check(len(cap.Ledger("author-closed")) == 2, "manual adjustment did not enter event ledger")

	unseen := task.NewModerationCreditDailyCap(100, 10, 10)
	_, err = unseen.SettleDay("author-unseen", day(0))
	check(err == nil, "SettleDay on a new author succeeds")
	_, err = unseen.PostEvent("author-unseen", "late", -1, day(0))
	check(errors.Is(err, task.ErrDayClosed), "new author day is closed too: %v", err)
	fmt.Println("RESULT closed-backfill: PASS")
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: go run ./selfcheck concurrency|crossday|closed")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "concurrency":
		concurrency()
	case "crossday":
		crossday()
	case "closed":
		closed()
	default:
		fmt.Fprintf(os.Stderr, "unknown scenario %q\n", os.Args[1])
		os.Exit(2)
	}
	fmt.Println("SELFCHECK PASS")
}
