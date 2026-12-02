# filevault_version_compactor — 实现与验证说明

模块 `gsb/batch56-go-app-filevault-05`，包 `task`，核心类型 `FilevaultVersionCompactor`。
实现集中在 `filevault_version_compactor.go`；未改动 `tests/` 下任何验收用例。

## 设计要点

- 单一 `sync.RWMutex` 保护全部状态：写操作（`AddVersion`/`AddReference`/`PinVersion`/`Unpin`/`PlanCompaction`/`Compact`/`AbortCompaction`）持写锁并在同一临界区提交；读操作（`ResolveOldVersion`/`ListCompacted`/`DiffSummary`/`Versions`）持读锁。并发读取与收敛因此只能观察到收敛前或收敛后的完整版本表，`-race` 干净。
- 版本按 `key=value` 原始行逐字保存，`content` 一经写入不可变；收敛只新增基线版本与映射/摘要，从不删除或改写旧内容。旧号读取对已收敛版本返回其**自身原始内容** + `View=compacted` + `BaselineID`，保证与原版本等价，绝不返回最新基线。
- `PlanCompaction` 先按库内密集序号校验输入是连续段（含被保护条目），再静默剔除钉住/有外部引用的版本，候选按序号升序冻结进 `CompactionPlan` 与计划登记表；基线身份在计划期生成（`baseline-N`），基线内容取候选中序号最大者。
- `Compact` 只执行计划内冻结的候选 ID：校验计划存在且处于 open、候选未收敛；随后一次性创建基线、把候选逐个置为 `Compacted` 并写入 `BaselineID` 与排序后的 `DiffSummary`，最后把计划置为 executed。重复执行/中止后执行均返回 `ErrPlanClosed`；未知计划返回 `ErrPlanNotFound`。
- 差异方向为“旧版本 → 基线”：`ChangedKeys` 为同键异值，`AddedKeys` 为基线有而旧版无，`RemovedKeys` 为旧版有而基线无；三类均 `sort.Strings` 稳定返回，且返回切片为独立拷贝。
- 收敛期间并发 `AddVersion` 在锁外排队、锁内获得独立序号与 ID，不进入本次候选、不被覆盖；`ListCompacted` 按 `order`（即序号升序）输出映射。

## 行为对照

| 题面条目 | 落实位置 |
| --- | --- |
| 1 内容/唯一/非空校验与错误 | `AddVersion` + `parseKeyValueContent` |
| 2 外部引用与排除 | `AddReference`、`planRecord` 候选过滤 `len(refs)>0` |
| 3 连续段/未知/已收敛/保护排除 | `PlanCompaction` 序号区间校验 + 过滤 |
| 4 少于两个/超上限/基线身份与内容 | `PlanCompaction` 计数与 `nextPlanNum` |
| 5 执行计划、基线、标记、差异 | `Compact` + `buildDiffSummary` |
| 6 不可逆、计划不可重复执行 | `versionRecord.compacted`、`planStatus` 状态机 |
| 7 旧号等价读取与视图标注 | `ResolveOldVersion` |
| 8 仅已收敛可摘要、字典序 | `DiffSummary` + `sort.Strings` |
| 9 钉住/解钉及已收敛拒绝 | `PinVersion`/`Unpin` |
| 10 中止语义与错误 | `AbortCompaction` |
| 11 期间新写入独立身份、列表升序 | 锁内追加 `order`、`ListCompacted` |
| 12 未知号错误与并发完整状态 | 各入口 lookup + RWMutex |

## 复现命令与产物

```bash
go test ./... -count=1          # 验收：tests/ 15 例 + extracheck/ 9 例，全部通过
go test ./... -race -count=1   # 竞态检测通过
go vet ./... && gofmt -l .      # 无输出、无告警
go run ./cmd/diffsample         # 生成一页差异摘要样例
```

- `docs/go_test_output.txt`：`go test ./... -count=1 -v` 全量 verbose 输出（24 PASS / 0 FAIL）。
- `docs/go_race_output.txt`：全量 `-race`、可见并发用例 `-count=100 -race`、补充并发用例 `-count=30 -race` 输出。
- `docs/quality_checks.txt`：`gofmt`/`go vet`/`go build`/`go test` 检查记录。
- `docs/diff_summary_sample.txt`：`cmd/diffsample` 的真实运行输出（一页差异摘要样例）。
- `extracheck/`：自行补充的验证用例（内容校验、引用/钉住生命周期、差异方向与排序、上限边界、计划生命周期、两轮收敛链、计划句柄防篡改、并发读+写+收敛不变量、多轮并发读）。
