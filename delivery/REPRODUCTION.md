# batch56-go-app-audit-02 交付与作废核对复现记录

- 任务：月末对账双向摊平（改价单版本 ↔ 审计留痕条目 + 补记）
- 模块 / 包：`gsb/batch56-go-app-audit-02` / `task`
- 实现文件：`audit_anchor_reconciler.go`（类型 `AuditAnchorReconciler`，18 个入口全部落地）
- 验收测试：`tests/test_audit_anchor_reconciler_test.go`（15 条，未改动）
- 自查复现程序：`repro/main.go`（`package main`，仅用公开入口）
- 一键复跑：`bash delivery/run-checks.sh`（输出落盘到 `delivery/*.log`）

## 一、跑测结论

在任务包根目录 `/home/cat/feedback/uid65515` 执行（Go `go1.23.4 linux/amd64`）：

| 命令 | 结果 | 记录 |
| --- | --- | --- |
| `go build ./...` | OK | `delivery/go-build-vet.txt` |
| `go vet ./...` | OK | `delivery/go-build-vet.txt`、`delivery/go-vet.log` |
| `gofmt -l .` | 无输出 | `delivery/go-build-vet.txt` |
| `go test ./... -count=1 -v` | **15/15 PASS，0 FAIL** | `delivery/go-test-v.log` |
| `go test ./... -count=1 -race` | PASS（无数据竞争） | `delivery/go-test-race.log` |
| `go test ./... -count=20` | 20 轮全绿（并发用例无抖动） | 本轮终端复核 |
| `go run ./repro` | 64 项自查断言全 PASS | `delivery/repro.log` |
| `go run -race ./repro` | 全 PASS、无 race | `delivery/repro-race.log` |

`delivery/go-test-v.log` 中 15 条检查依次为：

```text
TestNewReconcilerStartsEmpty
TestRegisterVersionRejectsInvalidInput
TestRegisterVersionAdvancesSnapshotAndRejectsDuplicate
TestAnchorEntryRejectsInvalidEntry
TestReconcileReportsMissingAndDangling
TestReconcileRejectsMovedSnapshot
TestReconcileListsMatchReport
TestListByObjectOrdersEntries
TestBackfillNoteClearsMissing
TestBackfillKeepsOriginalVersionTime
TestBackfillRejectsSealedInterval
TestSealPeriodValidatesRange
TestGetCoverageRejectsUnknownObject
TestReconcileCountsStayConsistent
TestConcurrentAnchorKeepsCountsConsistent
```

## 二、被作废核对的复现记录（硬约束：同一快照、作废不留半份）

复现程序 `repro/main.go` 场景一，构造与题面同构的最小样本：

1. 登记 `A/v1@100`、`A/v2@200`，写入条目 `e-a1 -> A/v1@400`；此时快照序号 `seq=3`。
2. 以 `Reconcile(3)` 成功核对：`Matched=1`，缺痕 `[A:2]`，`ListMissing()` 与报告逐条一致。
3. 记下旧序号 `staleSeq=3`，再登记 `A/v3@300` —— 状态推进，`seq 3 -> 4`。
4. 用旧序号 `Reconcile(3)`：
   - 返回 `errors.Is(err, ErrSnapshotMoved) == true`；
   - 返回的报告是零值 `ReconcileReport{}`（`SnapshotSeq=0`、各切片 nil），没有半份结论；
   - `ListMissing()` 仍是上一次成功清单 `[A:2]`，**没有**被这次作废核对更新成 `[A:2,A:3]`；`ListDangling()` 同样不被污染。
5. 改用当前序号 `Reconcile(4)` 成功：缺痕按“对象号升序、版本号升序”为 `[A:2, A:3]`，`ListMissing()` 随即与新报告一致。

关键输出（摘自 `delivery/repro.log`）：

```text
  [PASS] 首次报告 Matched=1 Missing=[A:2]，实际 [{ObjectID:A Version:2}]
  [PASS] ListMissing 与报告逐条一致
  [PASS] 新增版本推进快照 3 -> 4
  [PASS] 旧序号 Reconcile 返回 ErrSnapshotMoved
  [PASS] 作废核对返回零值报告，不留半份结论
  [PASS] 作废后 ListMissing 仍为上次成功清单 [A:2]，实际 [{ObjectID:A Version:2}]
  [PASS] 作废后 ListDangling 不被污染
  [PASS] 最新报告缺痕按对象/版本升序为 [A:2 A:3]，实际 [{ObjectID:A Version:2} {ObjectID:A Version:3}]
  记录：staleSeq=3 作废；当前 seq=4；作废前清单=[{A:2}]；作废后清单=[{A:2} {A:3}]
```

实现侧的保证：`AuditAnchorReconciler` 内部一把 `sync.Mutex` 保护全部状态；`Reconcile` 进入后先校验 `snapshotSeq == r.seq`，随后在**同一把锁、同一份内存状态**里完成“版本方向差集 → 条目方向差集”两次扫描，扫描结束才整体替换 `lastMissing/lastDangling`。因此扫描期间不可能有新版本/新条目插入（写入路径都要争同一把锁），传入旧序号则在任何计算与清单落盘之前直接返回 `ErrSnapshotMoved`。`tests` 中的 `TestReconcileRejectsMovedSnapshot` 与 8 写 + 2 核对 goroutine 的 `TestConcurrentAnchorKeepsCountsConsistent`（`-race` 下）覆盖同一不变量。

## 三、封存与补记先后的复现记录（硬边界只准追加）

场景二按验收测试 `TestBackfillRejectsSealedInterval` / `TestSealPeriodValidatesRange` 的时间数据复现并加严：

1. 登记 `A/v1@100`；`SealPeriod("A", 1000, 2000)` 成功且 `seq +1`；重复封存返回 `ErrAlreadySealed`；`(0,100)`、`(300,200)` 返回 `ErrInvalidSeal`；未登记对象 `B` 返回 `ErrUnknownObject`。
2. 封存后 `BackfillNote("A",1,1500)`：补录时刻 `1500 ∈ [1000,2000]` → `ErrSealed`；返回零值记录；`BackfillCount("A")==0`；快照序号不变（拒绝路径不登记、不推进）。
3. `BackfillNote("A",2,1500)`（版本尚不存在且时刻在区间内）同样先判 `ErrSealed`——封存是硬边界，优先于版本校验。
4. `BackfillNote("A",9,2500)`（时刻在区间外、版本不存在）→ `ErrInvalidBackfill`；`BackfillNote("B",1,500)` → `ErrUnknownObject`。
5. 登记 `A/v2@300` 后，`BackfillNote("A",2,2500)`（区间外）成功：`Applied=true`、生成非空 `EntryID=backfill-1`、`RecordedAt=2500`；`VersionsFor("A")` 中 `v2.OccurredAt` 仍是 **300**——补录时刻与原发生时间分字段保存，任何路径不改写原时间。
6. 对 `A/v2` 再补一条 `recordedAt=3000`：调用成功但 `Applied=false`，仍追加登记，`BackfillCount("A")==2`；核对报告 `Backfilled==1`（覆盖/缺口以首次有效补记为准）。
7. 端点 `recordedAt=1000` 与 `2000` 均判 `ErrSealed`（闭区间），且不计数。

关键输出：

```text
  [PASS] 补录时刻 1500 落在封存区间内 -> ErrSealed
  [PASS] ErrSealed 的补记不登记，BackfillCount=0
  [PASS] 被拒补记不推进快照序号
  [PASS] 区间外但版本不存在 -> ErrInvalidBackfill
  [PASS] 区间外首次补记 Applied=true：{EntryID:backfill-1 ObjectID:A Version:2 RecordedAt:2500 Applied:true}
  [PASS] 补记后原版本发生时间仍是 300 ... {A v1 OccurredAt:100} {A v2 OccurredAt:300}
  [PASS] 同版本第二次补记仍登记但 Applied=false
  [PASS] 只有首次有效补记计入 Backfilled=1，实际 1
```

## 四、其余题面行为的自查场景

- 场景三（要求 12）：先写悬空条目 `e-dangle -> B/v9@500`，核对得 `Dangling=[e-dangle]`；随后 `RegisterVersion("B",9,900)` 补登记被指向版本，下一次核对 `Dangling` 清零、`Matched` 增加，而 `ListByObject("B")` 取回的 `e-dangle` 仍是 `Version=9, EntryAt=500`——条目不重写。
- 场景四（要求 10）：`C/v1@100` 被 `e-c1` 锚定后封存 `[1,10000]`，`GetCoverage("C")` 为 `{From:100 To:100 Anchored:1 Missing:0 Sealed:true}`；之后登记 `C/v2@5000` 并锚定 `e-c2`，`GetCoverage("C")` 仍返回封存时点的冻结口径（区间不扩张）；同期实时 `Reconcile` 仍给出 `Matched=2` 的当前差集。
- 场景五（`Snapshot/Restore`）：含版本、条目、首次+重复补记、封存、最近清单的状态导出为 1299 字节 JSON，两次导出字节一致；`Restore` 到全新对账器后序号、计数、`VersionsFor`（含原发生时间）、`ListByObject`、`ListMissing/ListDangling`、封存冻结口径全部一致；损坏字节返回错误；恢复后补记序列与“首次 Applied”判定继续正确。
- 场景六（并发不变量）：4 worker 写 20 个版本对应的 20 条条目、2 worker 各做 30 次核对，Wait 后 `VersionCount=20`、`EntryCount=20`、最终报告 `Matched=20/Missing=0/Dangling=0`，且 `Matched+Missing=VersionCount`、`Matched+Dangling=EntryCount`；`go run -race ./repro` 与 `go test -race ./...` 均无告警。

## 五、实现对照（`audit_anchor_reconciler.go`）

- 状态：`versions map[objectID]map[version]ObjectVersion`（原时间不可变）、`entries map[entryID]AuditEntry`（全局唯一）、`backfills []BackfillRecord` 全量追加、`appliedBackfills` 首次有效标记、`backfillCounts`、`seals`（区间 + 封存时冻结的 `Coverage`）、`lastMissing/lastDangling` 最近成功清单、单调 `seq` 与补记 ID 计数器。
- 序号：`RegisterVersion` / `AnchorEntry` / 成功的 `BackfillNote`（含 `Applied=false` 的重复登记，因为它确实追加了记录）/ `SealPeriod` 成功才 `seq++`；所有校验失败、重复、封存拒绝均不推进。`Reconcile` 本身不推进序号。
- 差集：版本方向扫描用“条目引用集合 ∪ 首次有效补记集合”判定锚定；条目方向扫描用版本表存在性判定悬空；缺痕按 `(ObjectID, Version)` 升序、悬空按 `EntryID`（再以对象/版本兜底）升序；报告与缓存清单由同一切片复制得到，`List*` 再返回副本。
- 覆盖：未封存对象实时聚合“已锚定版本”的 `OccurredAt` 最小/最大值与计数；已封存对象返回封存瞬间冻结的 `Coverage`（`Sealed=true`），落实要求 10。
- 快照：JSON DTO 带 `format_version=1`，导出前对版本/条目/封存排序保证字节确定；`Restore` 整体替换状态并重建首次有效标记。
- 并发：所有公开方法经同一把 `sync.Mutex`；返回的结构体与切片均为值/副本，内部状态不外泄。

## 六、复现命令

```bash
cd /home/cat/feedback/uid65515
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1 -v          # 15 条检查
go test ./... -count=1 -race       # 竞态检测
go run ./repro                     # 作废核对 + 封存先后等 6 个场景
go run -race ./repro
bash delivery/run-checks.sh        # 一键执行上述全部并刷新 delivery/*.log
```

所有改动均在 `/home/cat/feedback/uid65515` 目录内：核心改动仅 `audit_anchor_reconciler.go`；新增 `repro/main.go` 与 `delivery/` 记录；`tests/` 下验收文件未改动。
