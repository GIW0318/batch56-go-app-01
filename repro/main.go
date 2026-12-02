// Command repro 是 batch56-go-app-audit-02 的交付自查复现程序。
//
// 它不依赖 tests 目录里的 15 条验收测试，只用公开入口复现题面要求的
// 关键场景，并把每一步的返回值打印成可核对的记录：
//   - 快照推进后旧序号核对被作废，清单不更新；
//   - 封存与补记的先后顺序（ErrSealed / ErrInvalidBackfill / 不登记）；
//   - 重复补记首次 Applied、后续只登记；原版本发生时间不被改写；
//   - 悬空条目在版本补登记后自动转有效，条目本身不重写；
//   - 封存后新增版本不改变封存时点的覆盖口径；
//   - Snapshot/Restore 往返保持全部状态；
//   - 并发写入与核对下的计数不变量（建议用 go run -race ./repro 运行）。
//
// 运行：go run ./repro          （或 go run -race ./repro）
package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"reflect"
	"sync"

	impl "gsb/batch56-go-app-audit-02"
)

var failures int

func check(cond bool, label string) {
	if cond {
		fmt.Printf("  [PASS] %s\n", label)
		return
	}
	failures++
	fmt.Printf("  [FAIL] %s\n", label)
}

func errIs(err error, target error) bool { return errors.Is(err, target) }

func main() {
	sceneSnapshotMove()
	sceneSealBackfillOrder()
	sceneDanglingAutoResolve()
	sceneSealFreezeCoverage()
	sceneSnapshotRestore()
	sceneConcurrentInvariants()

	fmt.Println()
	if failures == 0 {
		fmt.Println("REPRO RESULT: ALL SCENARIOS PASS")
		return
	}
	fmt.Printf("REPRO RESULT: %d CHECK(S) FAILED\n", failures)
	os.Exit(1)
}

// sceneSnapshotMove 复现“快照推进后的作废核对”。
func sceneSnapshotMove() {
	fmt.Println("== 场景一：旧快照序号核对被作废，清单不更新 ==")
	r := impl.NewAuditAnchorReconciler()
	mustRegister(r, "A", 1, 100)
	mustRegister(r, "A", 2, 200)
	mustAnchor(r, "e-a1", "A", 1, 400)

	seqAtFirst := r.SnapshotSeq()
	report, err := r.Reconcile(seqAtFirst)
	check(err == nil, "首次核对成功")
	check(report.SnapshotSeq == seqAtFirst, "报告序号等于当前序号")
	check(report.Matched == 1 && len(report.Missing) == 1 &&
		report.Missing[0] == (impl.VersionRef{ObjectID: "A", Version: 2}),
		fmt.Sprintf("首次报告 Matched=1 Missing=[A:2]，实际 %+v", report.Missing))
	check(reflect.DeepEqual(r.ListMissing(), report.Missing), "ListMissing 与报告逐条一致")

	staleSeq := r.SnapshotSeq()
	mustRegister(r, "A", 3, 300) // 状态推进：seq 3 -> 4
	check(r.SnapshotSeq() == staleSeq+1, fmt.Sprintf("新增版本推进快照 %d -> %d", staleSeq, r.SnapshotSeq()))

	invalid, invalidErr := r.Reconcile(staleSeq)
	check(errIs(invalidErr, impl.ErrSnapshotMoved), "旧序号 Reconcile 返回 ErrSnapshotMoved")
	check(reflect.DeepEqual(invalid, impl.ReconcileReport{}), "作废核对返回零值报告，不留半份结论")
	check(reflect.DeepEqual(r.ListMissing(), []impl.VersionRef{{ObjectID: "A", Version: 2}}),
		fmt.Sprintf("作废后 ListMissing 仍为上次成功清单 [A:2]，实际 %+v", r.ListMissing()))
	check(len(r.ListDangling()) == 0, "作废后 ListDangling 不被污染")

	latest, err := r.Reconcile(r.SnapshotSeq())
	check(err == nil, "按最新序号核对成功")
	wantMissing := []impl.VersionRef{{ObjectID: "A", Version: 2}, {ObjectID: "A", Version: 3}}
	check(reflect.DeepEqual(latest.Missing, wantMissing),
		fmt.Sprintf("最新报告缺痕按对象/版本升序为 [A:2 A:3]，实际 %+v", latest.Missing))
	check(reflect.DeepEqual(r.ListMissing(), latest.Missing), "成功核对后 ListMissing 与新报告一致")
	fmt.Printf("  记录：staleSeq=%d 作废；当前 seq=%d；作废前清单=%+v；作废后清单=%+v\n",
		staleSeq, r.SnapshotSeq(), []impl.VersionRef{{ObjectID: "A", Version: 2}}, r.ListMissing())
}

// sceneSealBackfillOrder 复现封存与补记的先后判定。
func sceneSealBackfillOrder() {
	fmt.Println("== 场景二：封存是补记的硬边界，先后顺序可复现 ==")
	r := impl.NewAuditAnchorReconciler()
	mustRegister(r, "A", 1, 100)

	seqBeforeSeal := r.SnapshotSeq()
	check(r.SealPeriod("A", 1000, 2000) == nil, "封存 A [1000,2000] 成功")
	check(r.SnapshotSeq() == seqBeforeSeal+1, "封存推进快照序号")

	seqAfterSeal := r.SnapshotSeq()
	note, err := r.BackfillNote("A", 1, 1500)
	check(errIs(err, impl.ErrSealed), "补录时刻 1500 落在封存区间内 -> ErrSealed")
	check(note == (impl.BackfillRecord{}), "被拒补记返回零值记录")
	check(r.BackfillCount("A") == 0, "ErrSealed 的补记不登记，BackfillCount=0")
	check(r.SnapshotSeq() == seqAfterSeal, "被拒补记不推进快照序号")

	_, err = r.BackfillNote("A", 2, 1500)
	check(errIs(err, impl.ErrSealed), "即使版本不存在，时刻落在区间内仍先判 ErrSealed（硬边界）")

	_, err = r.BackfillNote("A", 9, 2500)
	check(errIs(err, impl.ErrInvalidBackfill), "区间外但版本不存在 -> ErrInvalidBackfill")
	_, err = r.BackfillNote("B", 1, 500)
	check(errIs(err, impl.ErrUnknownObject), "未登记对象 -> ErrUnknownObject")

	mustRegister(r, "A", 2, 300) // 原发生时刻 300
	first, err := r.BackfillNote("A", 2, 2500)
	check(err == nil && first.Applied && first.RecordedAt == 2500 && first.EntryID != "",
		fmt.Sprintf("区间外首次补记 Applied=true：%+v err=%v", first, err))

	versions := r.VersionsFor("A")
	check(len(versions) == 2 && versions[1].Version == 2 && versions[1].OccurredAt == 300,
		fmt.Sprintf("补记后原版本发生时间仍是 300，实际 %+v", versions))

	second, err := r.BackfillNote("A", 2, 3000)
	check(err == nil && !second.Applied, "同版本第二次补记仍登记但 Applied=false")
	check(r.BackfillCount("A") == 2, "两条补记都计数，BackfillCount(A)=2")

	_, err = r.BackfillNote("A", 2, 1000)
	check(errIs(err, impl.ErrSealed), "补录时刻等于左端点 1000 也算落在区间内 -> ErrSealed")
	_, err = r.BackfillNote("A", 2, 2000)
	check(errIs(err, impl.ErrSealed), "补录时刻等于右端点 2000 也算落在区间内 -> ErrSealed")
	check(r.BackfillCount("A") == 2, "端点拒绝同样不登记")

	report, err := r.Reconcile(r.SnapshotSeq())
	check(err == nil, "核对成功")
	check(report.Backfilled == 1, fmt.Sprintf("只有首次有效补记计入 Backfilled=1，实际 %d", report.Backfilled))
	fmt.Printf("  记录：封存区间=[1000,2000]；补记清单计数=%d；首次 Applied=%v；重复 Applied=%v\n",
		r.BackfillCount("A"), first.Applied, second.Applied)
}

// sceneDanglingAutoResolve 复现悬空条目在版本补登记后自动转有效。
func sceneDanglingAutoResolve() {
	fmt.Println("== 场景三：悬空条目随版本登记自动转正，条目本身不重写 ==")
	r := impl.NewAuditAnchorReconciler()
	mustRegister(r, "B", 1, 100)
	entry, err := r.AnchorEntry("e-dangle", "B", 9, 500)
	check(err == nil && entry.EntryID == "e-dangle" && entry.Version == 9 && entry.EntryAt == 500,
		"条目允许先于版本写入，返回值即原始留痕")

	report, err := r.Reconcile(r.SnapshotSeq())
	check(err == nil, "核对成功")
	check(len(report.Dangling) == 1 && report.Dangling[0] == (impl.EntryRef{EntryID: "e-dangle", ObjectID: "B", Version: 9}),
		fmt.Sprintf("v9 不存在时 e-dangle 悬空：%+v", report.Dangling))

	mustRegister(r, "B", 9, 900) // 补登记被指向的版本
	report2, err := r.Reconcile(r.SnapshotSeq())
	check(err == nil, "补登记后重新核对成功")
	check(len(report2.Dangling) == 0, fmt.Sprintf("版本补登记后悬空清零：%+v", report2.Dangling))
	check(report2.Matched == 1, "B/v9 由 e-dangle 锚定，Matched 至少包含它")

	listed := r.ListByObject("B")
	var found *impl.AuditEntry
	for i := range listed {
		if listed[i].EntryID == "e-dangle" {
			found = &listed[i]
		}
	}
	check(found != nil && found.Version == 9 && found.EntryAt == 500,
		fmt.Sprintf("原条目未被重写：%+v", found))
}

// sceneSealFreezeCoverage 复现规则 10：封存后新版本不改变覆盖口径。
func sceneSealFreezeCoverage() {
	fmt.Println("== 场景四：封存冻结覆盖口径，后续新版本不扩张区间 ==")
	r := impl.NewAuditAnchorReconciler()
	mustRegister(r, "C", 1, 100)
	mustAnchor(r, "e-c1", "C", 1, 200)
	check(r.SealPeriod("C", 1, 10000) == nil, "封存 C")

	atSeal, err := r.GetCoverage("C")
	check(err == nil, "封存时点 Coverage 可取")
	check(atSeal == (impl.Coverage{ObjectID: "C", From: 100, To: 100, Anchored: 1, Missing: 0, Sealed: true}),
		fmt.Sprintf("封存时点口径 %+v", atSeal))

	mustRegister(r, "C", 2, 5000)
	mustAnchor(r, "e-c2", "C", 2, 5001)

	after, err := r.GetCoverage("C")
	check(err == nil, "封存后 Coverage 可取")
	check(after == atSeal, fmt.Sprintf("封存后新增版本，Coverage 保持封存口径 %+v（封存时 %+v）", after, atSeal))

	report, err := r.Reconcile(r.SnapshotSeq())
	check(err == nil, "当前快照核对仍实时计算")
	check(report.Matched == 2 && len(report.Missing) == 0 && len(report.Dangling) == 0,
		fmt.Sprintf("实时差集仍看到两个已锚定版本：%+v", report))
	fmt.Printf("  记录：封存口径 From=%d To=%d Anchored=%d；实时核对 Matched=%d（两者口径不同但各自自洽）\n",
		atSeal.From, atSeal.To, atSeal.Anchored, report.Matched)
}

// sceneSnapshotRestore 复现 Snapshot/Restore 往返。
func sceneSnapshotRestore() {
	fmt.Println("== 场景五：Snapshot/Restore 完整往返 ==")
	r := impl.NewAuditAnchorReconciler()
	mustRegister(r, "A", 1, 100)
	mustRegister(r, "A", 2, 300)
	mustRegister(r, "B", 1, 150)
	mustAnchor(r, "e-a1", "A", 1, 400)
	mustAnchor(r, "e-b9", "B", 9, 430)
	if _, err := r.BackfillNote("A", 2, 500); err != nil {
		fmt.Printf("  [FAIL] 首次补记：%v\n", err)
		failures++
	}
	if _, err := r.BackfillNote("A", 2, 600); err != nil {
		fmt.Printf("  [FAIL] 重复补记：%v\n", err)
		failures++
	}
	if err := r.SealPeriod("B", 100, 200); err != nil {
		fmt.Printf("  [FAIL] 封存 B：%v\n", err)
		failures++
	}
	report, err := r.Reconcile(r.SnapshotSeq())
	check(err == nil, "往返前核对成功")

	data, err := r.Snapshot()
	check(err == nil && len(data) > 0, fmt.Sprintf("Snapshot 产出 %d 字节", len(data)))
	dataAgain, err := r.Snapshot()
	check(err == nil && bytes.Equal(data, dataAgain), "两次 Snapshot 输出字节一致（序列化确定）")

	restored := impl.NewAuditAnchorReconciler()
	check(restored.Restore(data) == nil, "Restore 成功")
	check(restored.SnapshotSeq() == r.SnapshotSeq(), "恢复后快照序号一致")
	check(restored.VersionCount() == r.VersionCount(), "恢复后版本总数一致")
	check(restored.EntryCount() == r.EntryCount(), "恢复后条目总数一致")
	check(restored.BackfillCount("A") == r.BackfillCount("A"), "恢复后补记条数一致")
	check(reflect.DeepEqual(restored.VersionsFor("A"), r.VersionsFor("A")), "恢复后版本列表一致（含原发生时间）")
	check(reflect.DeepEqual(restored.ListByObject("A"), r.ListByObject("A")), "恢复后按对象条目一致")
	check(reflect.DeepEqual(restored.ListMissing(), r.ListMissing()) &&
		reflect.DeepEqual(restored.ListDangling(), r.ListDangling()), "恢复后最近核对清单一致")
	covOrig, _ := r.GetCoverage("B")
	covRest, err := restored.GetCoverage("B")
	check(err == nil && covRest == covOrig, fmt.Sprintf("恢复后封存状态与冻结口径一致：%+v vs %+v", covRest, covOrig))

	var garbage impl.AuditAnchorReconciler
	check(garbage.Restore([]byte("{not-json")) != nil, "损坏快照 Restore 返回错误")

	newNote, err := restored.BackfillNote("A", 1, 700)
	check(err == nil && newNote.EntryID != "" && newNote.Applied, "恢复后补记序列继续可用且首次有效判定正确")
	_ = report
	fmt.Printf("  记录：快照 %d 字节；恢复后 seq=%d versions=%d entries=%d backfills(A)=%d\n",
		len(data), restored.SnapshotSeq(), restored.VersionCount(), restored.EntryCount(), restored.BackfillCount("A"))
}

// sceneConcurrentInvariants 在并发写入与核对下检查计数不变量。
func sceneConcurrentInvariants() {
	fmt.Println("== 场景六：并发写入/核对下计数不变量（建议 -race 运行）==")
	r := impl.NewAuditAnchorReconciler()
	const versions = 20
	for i := 1; i <= versions; i++ {
		mustRegister(r, "bulk", i, int64(1000+i))
	}
	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < 5; i++ {
				version := w*5 + i + 1
				_, _ = r.AnchorEntry(fmt.Sprintf("e-%d-%d", w, i), "bulk", version, int64(5000+w*10+i))
			}
		}(w)
	}
	for w := 0; w < 2; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 30; i++ {
				_, _ = r.Reconcile(r.SnapshotSeq())
			}
		}()
	}
	wg.Wait()

	check(r.VersionCount() == versions, fmt.Sprintf("版本数=%d", r.VersionCount()))
	check(r.EntryCount() == 20, fmt.Sprintf("条目数=%d", r.EntryCount()))
	report, err := r.Reconcile(r.SnapshotSeq())
	check(err == nil, "并发结束后核对成功")
	check(report.Matched == 20 && len(report.Missing) == 0 && len(report.Dangling) == 0,
		fmt.Sprintf("20 个版本各被一条条目锚定：Matched=%d Missing=%d Dangling=%d",
			report.Matched, len(report.Missing), len(report.Dangling)))
	check(report.Matched+len(report.Missing) == r.VersionCount(), "Matched+Missing=VersionCount")
	check(report.Matched+len(report.Dangling) == r.EntryCount(), "Matched+Dangling=EntryCount")
}

func mustRegister(r *impl.AuditAnchorReconciler, objectID string, version int, at int64) {
	if _, err := r.RegisterVersion(objectID, version, at); err != nil {
		fmt.Printf("  [FATAL] register %s v%d: %v\n", objectID, version, err)
		failures++
	}
}

func mustAnchor(r *impl.AuditAnchorReconciler, entryID, objectID string, version int, at int64) {
	if _, err := r.AnchorEntry(entryID, objectID, version, at); err != nil {
		fmt.Printf("  [FATAL] anchor %s: %v\n", entryID, err)
		failures++
	}
}
