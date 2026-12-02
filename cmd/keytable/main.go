package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"time"

	task "gsb/batch56-go-app-scheduler-09"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	cst := time.FixedZone("CST", 8*60*60)
	nominal := time.Date(2026, 12, 3, 9, 0, 0, 0, cst)

	store, err := task.NewSchedulingOccurrenceKey(task.OccurrenceKeyOptions{
		Retention:      2 * time.Hour,
		MaxKeysPerPlan: 64,
	})
	if err != nil {
		return err
	}

	k1 := submit(store, "PLAN-WH-BATCH-09", nominal, map[string]string{
		"batch_size": "500",
		"warehouse":  "华南仓",
	}, "review-sheet-入口A", nominal)
	k2 := submit(store, "PLAN-WH-BATCH-09", nominal, map[string]string{
		"batch_size": "300",
		"warehouse":  "华东仓",
	}, "review-sheet-入口B", nominal.Add(5*time.Minute))
	k3 := submit(store, "PLAN-WH-BATCH-10", nominal, map[string]string{
		"batch_size": "500",
		"warehouse":  "华南仓",
	}, "cross-plan-check", nominal.Add(7*time.Minute))

	reuse := submit(store, "PLAN-WH-BATCH-09", nominal, map[string]string{
		"batch_size": "500",
		"warehouse":  "华南仓",
	}, "open-api-gateway", nominal.Add(20*time.Minute))
	beforeDeadline, err := store.ReuseOrCreate(k1.Key, nominal.Add(119*time.Minute+59*time.Second))
	if err != nil {
		return err
	}
	boundary := submit(store, "PLAN-WH-BATCH-09", nominal, map[string]string{
		"batch_size": "500",
		"warehouse":  "华南仓",
	}, "late-third-submission", nominal.Add(2*time.Hour))
	boundaryAgain, err := store.ReuseOrCreate(k1.Key, nominal.Add(2*time.Hour))
	if err != nil {
		return err
	}

	passed := true
	check := func(ok bool, label string) {
		status := "PASS"
		if !ok {
			status = "FAIL"
			passed = false
		}
		fmt.Printf("- [%s] %s\n", status, label)
	}

	fmt.Println("## 键三元组、参数摘要与派生键")
	fmt.Println()
	fmt.Println("| 键号 | PlanID | 名义时刻 N | 参数摘要输入（按键名排序） | 参数摘要 SHA-256 | 派生键 |")
	fmt.Println("| --- | --- | --- | --- | --- | --- |")
	printKeyRow("K1", k1, "batch_size=500; warehouse=华南仓")
	printKeyRow("K2", k2, "batch_size=300; warehouse=华东仓")
	printKeyRow("K3", k3, "batch_size=500; warehouse=华南仓")
	fmt.Println()
	check(k1.Key != k2.Key, "参数摘要变化派生不同键 K1≠K2")
	check(k1.Key != k3.Key, "不同计划号派生不同键 K1≠K3")
	check(k1.Digest == k3.Digest, "同参数在不同计划下摘要相同但键不同")

	fmt.Println()
	fmt.Println("## 提交、边界与保留期剩余量")
	fmt.Println()
	fmt.Println("| # | 观察时刻 (CST) | 入口 | Key 短码 | RunID | Attempt | 完成时刻 | 保留截止 | 剩余保留 | Reused | PriorExpired |")
	fmt.Println("| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |")
	printTimelineRow(1, nominal, "review-sheet-入口A", k1, store.Retention())
	printTimelineRow(2, nominal.Add(5*time.Minute), "review-sheet-入口B", k2, store.Retention())
	printTimelineRow(3, nominal.Add(7*time.Minute), "cross-plan-check", k3, store.Retention())
	printTimelineRow(4, nominal.Add(20*time.Minute), "open-api-gateway", reuse, store.Retention())
	printTimelineRow(5, nominal.Add(119*time.Minute+59*time.Second), "-", beforeDeadline, store.Retention())
	printTimelineRow(6, nominal.Add(2*time.Hour), "late-third-submission", boundary, store.Retention())
	printTimelineRow(7, nominal.Add(2*time.Hour), "-", boundaryAgain, store.Retention())
	fmt.Println()
	check(reuse.RunID == k1.RunID && reuse.Reused && reuse.Attempt == 1, "保留期内换来源复用原运行且不新增尝试")
	check(beforeDeadline.Reused && beforeDeadline.RunID == k1.RunID, "截止前 1 秒仍复用原运行")
	check(boundary.RunID != k1.RunID && boundary.Attempt == 2 && boundary.PriorExpired, "恰好截止时刻归新建并标记旧结果过期")
	check(boundaryAgain.RunID == boundary.RunID && boundaryAgain.Reused, "边界重复判定唯一，复用刚建的新运行")

	fmt.Println()
	fmt.Println("## 快照恢复前后同一键复用核对")
	fmt.Println()
	snapNominal := time.Date(2026, 12, 3, 12, 0, 0, 0, cst)
	live, err := task.NewSchedulingOccurrenceKey(task.OccurrenceKeyOptions{
		Retention:      30 * time.Minute,
		MaxKeysPerPlan: 64,
	})
	if err != nil {
		return err
	}
	snapFirst := submit(live, "PLAN-SNAP-01", snapNominal, map[string]string{"region": "cn"}, "snap-live", snapNominal)
	data, err := live.Snapshot()
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	restored, err := task.NewSchedulingOccurrenceKey(task.OccurrenceKeyOptions{
		Retention:      30 * time.Minute,
		MaxKeysPerPlan: 64,
	})
	if err != nil {
		return err
	}
	if err := restored.Restore(data); err != nil {
		return err
	}
	restoredLookup, ok := restored.LookupResult(snapFirst.Key)
	if !ok {
		return fmt.Errorf("restored lookup missed key %s", snapFirst.Key)
	}
	snapReuse := submit(restored, "PLAN-SNAP-01", snapNominal, map[string]string{"region": "cn"}, "snap-restored", snapNominal.Add(10*time.Minute))
	remaining := remainingAt(snapFirst.CompletedAt, snapNominal.Add(10*time.Minute), restored.Retention())

	fmt.Printf("快照字节数：%d；快照 SHA-256：`%s`\n\n", len(data), hex.EncodeToString(sum[:]))
	fmt.Println("| 阶段 | 存储 | 时钟 (CST) | 操作 | KeyState | RunID | Attempt | Reused | PriorExpired | 剩余保留 |")
	fmt.Println("| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |")
	fmt.Printf("| 快照前 | snap-live | `%s` | 首次提交 | `%s` | `%s` | A%d | %t | %t | `%s` |\n",
		snapNominal.Format("2006-01-02 15:04:05"), task.KeyStateComplete, snapFirst.RunID, snapFirst.Attempt,
		snapFirst.Reused, snapFirst.PriorExpired, remainingAt(snapFirst.CompletedAt, snapNominal, live.Retention()).String())
	fmt.Printf("| 恢复后 | snap-restored | `%s` | LookupResult + 同键提交 | `%s` | `%s` | A%d | %t | %t | `%s` |\n",
		snapNominal.Add(10*time.Minute).Format("2006-01-02 15:04:05"), restored.KeyState(snapFirst.Key), snapReuse.RunID, snapReuse.Attempt,
		snapReuse.Reused, snapReuse.PriorExpired, remaining.String())
	fmt.Println()
	check(restoredLookup.RunID == snapFirst.RunID && restoredLookup.CompletedAt.Equal(snapFirst.CompletedAt), "恢复后查询命中同一运行与完成时刻")
	check(snapReuse.Reused && snapReuse.RunID == snapFirst.RunID && snapReuse.Attempt == 1, "恢复后同键提交复用原运行")
	check(remaining == 20*time.Minute, "恢复后剩余保留期为 20m0s，未重置窗口")

	liveRetire, err := task.NewSchedulingOccurrenceKey(task.OccurrenceKeyOptions{
		Retention:      30 * time.Minute,
		MaxKeysPerPlan: 64,
	})
	if err != nil {
		return err
	}
	retireFirst := submit(liveRetire, "PLAN-SNAP-02", snapNominal, map[string]string{"region": "cn"}, "retire-live", snapNominal)
	if err := liveRetire.RetireKey(retireFirst.Key, snapNominal.Add(time.Minute)); err != nil {
		return err
	}
	retireData, err := liveRetire.Snapshot()
	if err != nil {
		return err
	}
	retireSum := sha256.Sum256(retireData)
	retireRestored, err := task.NewSchedulingOccurrenceKey(task.OccurrenceKeyOptions{
		Retention:      30 * time.Minute,
		MaxKeysPerPlan: 64,
	})
	if err != nil {
		return err
	}
	if err := retireRestored.Restore(retireData); err != nil {
		return err
	}
	retiredState := retireRestored.KeyState(retireFirst.Key)
	retireNext, err := retireRestored.ReuseOrCreate(retireFirst.Key, snapNominal.Add(10*time.Minute))
	if err != nil {
		return err
	}
	fmt.Println()
	fmt.Printf("过期态快照字节数：%d；快照 SHA-256：`%s`\n\n", len(retireData), hex.EncodeToString(retireSum[:]))
	fmt.Println("| 阶段 | 存储 | 时钟 (CST) | 操作 | KeyState | RunID | Attempt | Reused | PriorExpired | 说明 |")
	fmt.Println("| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |")
	fmt.Printf("| 快照前 | retire-live | `%s` | 首次提交 | `%s` | `%s` | A%d | %t | %t | 窗口截止 `%s` |\n",
		snapNominal.Format("2006-01-02 15:04:05"), task.KeyStateComplete, retireFirst.RunID, retireFirst.Attempt,
		retireFirst.Reused, retireFirst.PriorExpired, retireFirst.CompletedAt.Add(liveRetire.Retention()).Format("15:04:05"))
	fmt.Printf("| 快照前 | retire-live | `%s` | RetireKey 提前过期 | `%s` | `%s` | A%d | — | — | 过期标记入快照 |\n",
		snapNominal.Add(time.Minute).Format("2006-01-02 15:04:05"), task.KeyStateExpired, retireFirst.RunID, retireFirst.Attempt)
	fmt.Printf("| 恢复后 | retire-restored | `%s` | KeyState（提交前观察） | `%s` | `%s` | A%d | — | — | 未被重新当作有效 |\n",
		snapNominal.Add(10*time.Minute).Format("2006-01-02 15:04:05"), retiredState, retireFirst.RunID, retireFirst.Attempt)
	fmt.Printf("| 恢复后 | retire-restored | `%s` | 过期键再次提交 → 新点 | `%s` | `%s` | A%d | %t | %t | 新窗口剩余 `%s` |\n",
		snapNominal.Add(10*time.Minute).Format("2006-01-02 15:04:05"), retireRestored.KeyState(retireFirst.Key), retireNext.RunID,
		retireNext.Attempt, retireNext.Reused, retireNext.PriorExpired, remainingAt(retireNext.CompletedAt, snapNominal.Add(10*time.Minute), retireRestored.Retention()))
	fmt.Println()
	check(retiredState == task.KeyStateExpired, "恢复后人工过期状态仍为 expired")
	check(retireNext.Attempt == 2 && retireNext.PriorExpired && retireNext.RunID != retireFirst.RunID,
		"恢复后的过期键再次提交生成新尝试 A2")
	check(len(retireRestored.Occurrences("PLAN-SNAP-02")) == 2, "过期键旧尝试与新尝试均留在台账")

	fmt.Println()
	if !passed {
		return fmt.Errorf("key table verification failed")
	}
	fmt.Println("**全部核对项通过。**")
	return nil
}

func submit(store *task.SchedulingOccurrenceKey, planID string, nominal time.Time, params map[string]string, source string, now time.Time) task.OccurrenceResult {
	result, err := store.SubmitOccurrence(planID, nominal, params, source, now)
	if err != nil {
		panic(err)
	}
	return result
}

func printKeyRow(label string, result task.OccurrenceResult, digestInput string) {
	fmt.Printf("| %s | `%s` | `%s` | `%s` | `%s` | `%s` |\n",
		label, result.PlanID, result.Nominal.Format("2006-01-02 15:04:05 MST"),
		digestInput, result.Digest, result.Key)
}

func printTimelineRow(index int, observed time.Time, source string, result task.OccurrenceResult, retention time.Duration) {
	fmt.Printf("| %d | `%s` | `%s` | `%s` | `%s` | A%d | `%s` | `%s` | `%s` | %t | %t |\n",
		index, observed.Format("2006-01-02 15:04:05"), source, shortKey(result.Key), result.RunID,
		result.Attempt, result.CompletedAt.Format("2006-01-02 15:04:05"),
		result.CompletedAt.Add(retention).Format("2006-01-02 15:04:05"),
		remainingAt(result.CompletedAt, observed, retention), result.Reused, result.PriorExpired)
}

func remainingAt(completedAt, observed time.Time, retention time.Duration) time.Duration {
	remaining := completedAt.Add(retention).Sub(observed)
	if remaining < 0 {
		return 0
	}
	return remaining
}

func shortKey(key string) string {
	if len(key) <= 18 {
		return key
	}
	return key[:10] + "…" + key[len(key)-8:]
}
