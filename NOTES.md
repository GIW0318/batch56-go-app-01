# dispatch_decision_snapshot 交付说明

模块 `gsb/batch56-go-app-dispatch-10`，包 `task`，改动文件仅 `dispatch_decision_snapshot.go`。
测试文件 `tests/test_dispatch_decision_snapshot_test.go` 未做任何修改；`go test ./...` 十五条全部通过。

## 轮次键格式

`RoundKey(orderID string, round int) string` 的格式为 `订单标识 + "#" + 十进制轮次号`，即 `orderID + "#" + strconv.Itoa(round)`，例如 `RoundKey("o1", 2) == "o1#2"`、`RoundKey("o1", 10) == "o1#10"`。井号是订单标识与轮次号之间固定的分隔符：同一订单的不同轮次键不同（`o1#1` 与 `o1#2`），不同订单的同一轮次键也不同（`o1#2` 与 `o2#2`），因此它可以作为“订单 + 轮次”这一决策轮的全局幂等标识。存储层以 `map[订单ID]map[轮次号]*roundState` 两级索引落盘内存态，与该键一一对应；所有错误信息也携带该键（如 `dispatch: round not found: o1#9`），方便审计定位。订单为空或轮次小于 1 不在 `RoundKey` 内拒绝（该函数只有字符串返回值、无 error），而是在 `BeginRound`、`CaptureCandidates`、`CaptureCapacity`、`SealSnapshot`、`ReplayRound`、`CompareOutcome`、`SnapshotOf`、`ChainOf` 等入口统一按 `ErrInvalidArgument` 拒绝。

## 断链判定

复盘目标轮 `N` 时，`ReplayRound` 在持锁状态下只依据日志内已封存的快照判定链路：从轮次 `1` 开始沿轮次号递增扫描到 `N-1`，对每个先序轮次检查其 `roundState` 是否存在且 `Sealed == true`；第一个不满足的轮次号即为 `MissingRound`，随即置 `BrokenChain = true`、追加 `chain-broken` 备注并停止扫描。判定口径是“链上必须有封存记录”：像题面中订单只有第 1、3 轮快照、第 2 轮从未开轮的情形，扫描到 `2` 即判定首缺轮次为 `2`（与 `TestReplayMarksMissingRound` 一致）；已 `BeginRound` 但始终未封存的轮次同样视为缺口，因为 `ChainOf` 只列已封存轮次，链上并不存在它的决策快照。断链后**不用相邻轮次（第 1 或第 3 轮）的结论补齐第 2 轮**，也不静默跳过；目标轮自身的重算照常只使用它自己快照里的候选集与规则版本，胜者结果不受断链标记影响。若目标轮本身未知或未封存，`ReplayRound`/`CompareOutcome` 直接返回 `ErrRoundNotFound` 或 `ErrSnapshotIncomplete`，不产出空结论。

## 行为与边界落实

- 参数校验：空订单、轮次 `< 1`、空规则版本（`SetRuleVersion("")` 及日志内规则版本为空的防御分支）一律返回包装了 `ErrInvalidArgument` 的错误，`errors.Is` 可判。
- 重复开轮：`BeginRound` 命中已有轮次时原样返回存储快照的副本，不更新规则版本、时间戳、候选集与容量；已封存轮次重复开仍返回同一份封存快照（`TestDuplicateBeginKeepsOriginalRule`）。
- 抓取校验：候选集非空、候选 ID 非空且集合内唯一，违规返回 `ErrInvalidCandidate`；容量与外部报价必须非负，违规返回 `ErrInvalidArgument`。所有校验都在写状态之前完成，失败不留半份数据（已用临时核对程序验证“先成功后失败”时旧数据不变）。
- 封存规则：候选集与容量（含报价）都抓到才允许封存，缺一返回 `ErrSnapshotIncomplete` 且不置封存位、不入链路；胜者按 `Score` 最高选取，同分按 `Candidate.ID` 字典序升序取第一。
- 幂等与只读：重复 `SealSnapshot` 直接返回同一份封存快照副本，链路按轮次去重只保留一条；封存后 `CaptureCandidates`/`CaptureCapacity` 返回 `ErrSnapshotSealed`，任何补抓都不改写已封存内容；日志没有任何删除路径，链路只追加。
- 链路查询：`ChainOf` 对未知订单返回 `ErrOrderUnknown`，对已知订单返回全部已封存轮次并 `sort.Ints` 升序；未封存轮次不出现。
- 快照式复盘：`ReplayRound` 的重算只读取目标快照的 `RuleVersion` 与 `Candidates`，选择规则与封存完全相同；不读 `SnapshotLog.ruleVersion` 当前值，也没有任何外部运力接口调用。`ReplayResult.RuleVersion` 回显快照内版本，因此 `SetRuleVersion` 切换或回滚后，旧快照复盘结论不变；新版本只影响之后 `BeginRound` 的轮次。
- 备注事实：目标快照 `ExternalQuote == 0`（int 零值，表示该轮无有效外部报价；负数在抓取时已被拒绝）时追加 `external-quote-missing`；断链追加 `chain-broken`。备注只陈述事实，不参与胜者计算。
- 审计比对：`CompareOutcome` 在同一把锁内取封存胜者与快照重算胜者，返回 `Comparison{Matched, Recorded, Replayed}`；目标轮未知或未封存时返回明确错误。
- 副本隔离：所有对外返回的 `DecisionSnapshot` 都复制结构体并深拷贝 `Candidates` 切片，调用方改写返回值不会污染日志内部记录。

## 并发与原子性

- `SnapshotLog` 内单个 `sync.Mutex` 串行化全部读写；`SealSnapshot` 从完整性检查、胜者计算到置 `Sealed=true` 全程持锁，`ReplayRound`/`CompareOutcome` 的重算与断链扫描也在同一锁内完成。
- 封存发布顺序保证复盘方只能看到两种状态：轮次未封存（复盘返回明确的未封存错误）或快照完整封存（候选集、容量、胜者、版本齐全），不存在半份候选集。
- 多路并发封存同一轮时，第一个持锁者完成封存，其余 goroutine 进入幂等分支拿到同一份快照；链路 map 按轮次键去重，只可能有一条记录。

### 并发自核对记录（测试文件未动）

- 官方并发用例：`go test ./tests/ -run TestConcurrentSealSingleResult -count=100 -race` → `ok ... 1.039s`，100 轮重复无失败、无 data race（记录 `artifacts/go-test-concurrent100.log`）。
- 全量竞态：`go test ./... -count=3 -race` → 两个包均通过，无 race 报告（记录 `artifacts/go-test-race.log`）。
- 额外临时核对程序（位于仓库外 `/tmp/dispatch-verify`，用 `replace` 指向本仓库；不在仓库内新增 Go 源码，不触碰 `tests/`）：`GOWORK=off go run -race .` 共 48 项断言全部 `PASS`（记录 `artifacts/scratch-verify.log`）。其中并发压测执行 200 次迭代，每次新建日志并预置完整轮次后，同时启动 32 个 `SealSnapshot` 与 32 个 `ReplayRound` goroutine；每次迭代断言：
  - 32 个封存调用全部 `nil` 错误且胜者均为 `B`（分数 30 最高）；
  - `ChainOf("cc")` 恒为 `[1]`；
  - 成功的复盘结果胜者恒为 `B`、规则版本恒为 `r1`；并发窗口内读到未封存状态的复盘只返回包装 `ErrSnapshotIncomplete` 的明确错误，从不返回空结论或半份数据；
  - 全部 goroutine 结束后最终复盘与 `CompareOutcome` 一致。

## 跑测记录

运行命令（README 指定）：

```bash
cd /home/cat/feedback/uid65506
go test ./... -count=1
```

结果：根包 `gsb/batch56-go-app-dispatch-10` 无测试文件（编译通过），测试包 `gsb/batch56-go-app-dispatch-10/tests` 十五条全部 `PASS`：

1. `TestRoundKeyFormat`
2. `TestBeginRoundCapturesCurrentRule`
3. `TestSealRequiresCandidates`
4. `TestSealRequiresCapacity`
5. `TestSealSelectsHighestScore`
6. `TestSealTieBreaksByCandidateID`
7. `TestSealIsIdempotent`
8. `TestSealedSnapshotRejectsLateCapture`
9. `TestDuplicateBeginKeepsOriginalRule`
10. `TestReplayUsesSnapshotOutcome`
11. `TestReplayMarksMissingRound`
12. `TestChainOfListsSealedRoundsAscending`
13. `TestCompareOutcomeMatched`
14. `TestSnapshotUnknownRoundFails`
15. `TestConcurrentSealSingleResult`

原始输出见 `artifacts/go-test-record.log`（`go test ./... -count=1 -v`，含 15 行 `--- PASS`）与 `artifacts/go-test-plain.log`（默认输出）。另已执行 `gofmt -l`（无输出）与 `go vet ./...`（通过）。

## 交付物

- `dispatch_decision_snapshot.go`：唯一改动的源码文件，实现全部接口与 12 条行为边界。
- `NOTES.md`：本说明（轮次键格式、断链判定各一段，附核对方法）。
- `artifacts/go-test-record.log`：十五条全绿的 verbose 跑测记录。
- `artifacts/go-test-plain.log`：`go test ./... -count=1` 原始记录。
- `artifacts/go-test-race.log`：`-race -count=3` 全量记录。
- `artifacts/go-test-concurrent100.log`：并发封存用例 `-count=100 -race` 记录。
- `artifacts/scratch-verify.log`：48 项额外行为/并发核对（含 200 轮压测）记录。
