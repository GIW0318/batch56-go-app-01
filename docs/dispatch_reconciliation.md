# 批量派单 `DispatchBatch` 失败清单与转人工清单逐行核对操作记录

- 模块：`gsb/batch56-go-app-dispatch-05`（Go 1.23，仅标准库）
- 实现文件：`dispatch_batch_dispatch.go`（包 `task`）
- 既有测试：`tests/test_dispatch_batch_dispatch_test.go` 共 15 个用例，**未改动一字**
- 附加验证：`extracheck/dispatch_spec_test.go`（16 个规格/并发用例）、`cmd/reconcile_record/main.go`（本记录的实跑台账生成器）
- 原始凭证：`docs/go_test_output.txt`（`go test -v -count=1 ./...`）、`docs/go_race_output.txt`（`go test -v -race -count=1 ./...`）、`docs/reconcile_record_output.txt`（十三单台账完整输出）

复现命令（仓库根目录）：

```bash
go test ./... -v -count=1          # 31 个用例全部 PASS（既有 15 + 附加 16）
go test -race -count=1 ./...       # 竞态检测器无 DATA RACE
go vet ./... && gofmt -l .         # 无告警、无格式差异
go run ./cmd/reconcile_record      # 重放十三单故事线并打印逐行台账，结尾 ALL CHECKS PASSED
```

## 1. 状态机与三份清单的口径

行状态（`LineState`）只取五个值，迁移全部在 `DispatchBatch.mu` 同一临界区内完成：

| 行状态 | 进入条件 | 离开动作 |
| --- | --- | --- |
| `pending` | `AddLine` 成功（键/司机非空、键不重复） | `ReservePerLine(cap>0)` → `reserved`；`ReservePerLine(cap<=0)` → `failed` 并返回 `ErrNoCapacity` |
| `reserved` | 逐单预占成功，`reserved[driver]++` | `DispatchLine` → `dispatched`；`RollbackLine` 释放占用 → `failed`；`DeadlineSweep` 释放占用 → `manual`；重复 `ReservePerLine` 幂等留在 `reserved` |
| `dispatched` | `DispatchLine` 成功，或 `RetryFailed` 真正重派成功 | 终态（扫描跳过、回滚/再派返回 `ErrLineState`，不会第二次派单） |
| `failed` | 容量不足预占失败、或 reserved 被单点回滚、或重试时容量快照不足而跳过 | 仅 `RetryFailed` 可处理；重派成功 → `dispatched`（`retries++`）；截止扫描 → `manual` |
| `manual` | `DeadlineSweep(now>=deadline)` 接管所有未派单行 | `AssignManual(key,driver)` 记录人工指派，行仍为 `manual`，批次状态不重开；重复扫描不再列入 |

批次状态（`BatchState`）：

| 批次状态 | 进入条件 |
| --- | --- |
| `running` | `NewBatch` 初始；截止前扫描、无成功行的重试都不改变它 |
| `retrying` | 某一轮 `RetryFailed` 至少有一行真正重派成功 |
| `closed` | 首次 `CloseBatch` 时失败清单为空（全部 `dispatched`） |
| `partial` | 首次 `CloseBatch` 时存在 `failed` 行 |
| `manual` | 截止扫描本次至少把一行转入 `manual`（覆盖收口后的 `partial/closed`，对应总截止终局） |

三份清单的时效口径（对账时最容易错的地方）：

- `SuccessList()` / `FailedList()`：**首次 `CloseBatch` 的收口快照**，按 `order`（加入顺序）从当时 `dispatched/failed` 行生成并固化；重复 `CloseBatch()` 返回同样两份清单的副本，后续重试/扫描不改写快照。
- `ManualList()`：`DeadlineSweep` 累计的转人工行，按加入顺序；第一次到点扫描一次性接管全部未派单行，之后重复扫描返回空切片且不再追加。
- `ReservedCount(driver)`：本批占用台账，只在预占成功时 `+1`、回滚 reserved 行或扫描释放 reserved 行时 `-1`；已派单（含重试成功）行的占用保持到批次终局，与既有 `TestRollbackDispatchedLineRejected` 的断言一致。
- 所有列表读取都返回防御性副本，调用方改写返回值不影响内部台账。

## 2. 失败清单与转人工清单的逐行核对 SOP

值班同学拿到对账表后，以加行顺序 `b.order` 为基准行册，对每一个行键 `key` 依次做四遍核对：

1. **对行状态**：`LineState(key)` 必须是五个合法值之一；任何行都不能停留在“无人认领”的模糊态。
2. **对收口失败清单**：`CloseBatch()` 返回的 `failed` 与 `FailedList()` 必须逐键相等，且第二次调用结果不变。收口时刻 `failed` 的行，是“预占被容量拒绝”或“预占后被单点回滚”的行——它们在台账里都不持有占用。
3. **对转人工清单**：到总截止时刻后执行 `DeadlineSweep(now)`，返回值必须等于“扫描时刻所有非 `dispatched`、非 `manual` 行”的按序集合，且与 `ManualList()` 一致。核对集合关系：
   `ManualList = FailedList（收口快照中的失败行，扫描时仍未派单） ∪ 收口时仍 pending/reserved 的挂起行`。
   本记录场景中 `ManualList=[K12,K13] = FailedList=[K12] ∪ {K13}`：`K13` 预占成功但一直没派出去、收口时既不是 success 也不是 failed，**只看收口失败清单就会少记这一行**——这正是第三张事故单“少记一行”的根因；截止扫描把它强制释放容量并转人工，使清单与实际行状态逐行对上。
4. **对司机端实收**：正常派单行核对 `ReservedCount(driver)` 等于该司机在本批处于 `reserved/dispatched` 的行数（每行至多一笔占用）；人工行核对 `AssignManual` 的指派司机与司机端人工任务流水一致（本实现把指派司机记在行上，且不改动批次状态与占用台账）。任一司机的占用数与实收任务数不符，就按行键回到第 1 步追查。

幂等核对（对应第一张事故单“十单被重派一遍、每位司机收到两条”）：

- `RetryFailed` 只遍历 `state==failed` 的行；`K01..K10` 这类 `dispatched` 成功行根本不进入循环，`RetryCount` 恒为 0。
- 失败行只有在本轮容量快照 `freeCapacity[driver] > 0` 时才真正重派：`retries++` 且转 `dispatched`；容量 `<=0` 或缺键的行保持 `failed`、不计数、不排队，也不影响同轮其他行。
- 重派成功后再次 `RetryFailed` 找不到 failed 候选，返回空；对已 `dispatched` 行调用 `DispatchLine` 返回 `ErrLineState`；同一行重复 `ReservePerLine` 不重复加占用。因此任何成功行都不可能被第二次派出。

## 3. 十三单故事线本机实跑记录

场景参数（由 `cmd/reconcile_record/main.go` 自动执行，数字全部来自导出入口的真实读数）：

| 项 | 取值 |
| --- | --- |
| `batchID` | `B05-13` |
| `createdAt` | `0` |
| `deadlineSeconds` | `3600` |
| 唯一截止时刻 `deadline` | `3600 = 0 + 3600`，后续重试/收口均不改变 |
| 行/司机 | `K01..K13` 对应 `D01..D13`（十三单十三位司机，司机互不相同） |
| 关键时间点 | 首轮操作 `now` 不涉及扫描；`DeadlineSweep(3600)` 恰在截止时刻（`now >= deadline` 生效）；重复扫描 `now=3601/3700` |

### 表 A：按行列出预占前后司机占用数与状态变化

“预占前/后占用”取该行司机的 `ReservedCount` 读数；K01–K10 司机各自独立，故每笔预占都是 `0 → 1`。

| 行键 | 司机 | 预占容量入参 | 预占前占用 | 预占后占用 | 预占后行状态 | 当时批次状态 | 后续变化与占用终值 |
| --- | --- | --- | ---: | ---: | --- | --- | --- |
| K01 | D01 | `freeCapacity=1` | 0 | 1 | reserved | running | 随即 `DispatchLine` → dispatched，占用保持 1；终值 1 |
| K02 | D02 | `freeCapacity=1` | 0 | 1 | reserved | running | 派单成功；终值 1 |
| K03 | D03 | `freeCapacity=1` | 0 | 1 | reserved | running | 派单成功；终值 1 |
| K04 | D04 | `freeCapacity=1` | 0 | 1 | reserved | running | 派单成功；终值 1 |
| K05 | D05 | `freeCapacity=1` | 0 | 1 | reserved | running | 派单成功；终值 1 |
| K06 | D06 | `freeCapacity=1` | 0 | 1 | reserved | running | 派单成功；终值 1 |
| K07 | D07 | `freeCapacity=1` | 0 | 1 | reserved | running | 派单成功；终值 1 |
| K08 | D08 | `freeCapacity=1` | 0 | 1 | reserved | running | 派单成功；终值 1 |
| K09 | D09 | `freeCapacity=1` | 0 | 1 | reserved | running | 派单成功；终值 1 |
| K10 | D10 | `freeCapacity=1` | 0 | 1 | reserved | running | 派单成功；终值 1 |
| K11 | D11 | `freeCapacity=0` | 0 | 0 | failed（返回 `ErrNoCapacity`） | running | 首轮重试 `cap[D11]=1` 真正重派：占用 `0 → 1`、`retries=1`、行 → dispatched、批次 → retrying；收口入 SuccessList；扫描跳过；终值 1 |
| K12 | D12 | `freeCapacity=1` | 0 | 1 | reserved | running | `RollbackLine` 回滚：占用 `1 → 0`、行 → failed；首轮重试 `cap[D12]=0` 跳过（保持 failed、`retries=0`）；收口入 FailedList `[K12]`；到点扫描 → manual（占用仍 0）；`AssignManual(K12,D12)`；终值 0 |
| K13 | D13 | `freeCapacity=1` | 0 | 1 | reserved | running | 一直未派单；收口时状态 reserved，**不进成功/失败清单**；`DeadlineSweep(3600)` 释放占用 `1 → 0` 并转 manual；`AssignManual(K13,D19)` 改派人工司机 D19；终值（原司机 D13）0 |

### 表 B：批次状态时间线

| 序号 | 动作 | 批次状态 | 清单/占用结果 |
| --- | --- | --- | --- |
| 1 | `NewBatch("B05-13",0,3600)` | `running` | deadline=3600；行册空、占用台账空 |
| 2 | `AddLine` ×13 | `running` | `order=[K01..K13]`，各行 pending |
| 3 | K01–K10 预占+派单 | `running` | D01–D10 占用各 1；10 行 dispatched |
| 4 | K11 预占 cap=0 | `running` | `ErrNoCapacity`，K11 failed，D11=0 |
| 5 | K12 预占后回滚 | `running` | D12：1→0，K12 failed |
| 6 | K13 预占挂起 | `running` | D13=1，K13 reserved |
| 7 | `RetryFailed({D11:1,D12:0})` | `retrying` | 返回 `[K11]`；K11 dispatched/retries=1/D11=1；K12 保持 failed |
| 8 | 首次 `CloseBatch` | `partial` | Success=`[K01..K11]`（11），Failed=`[K12]`（1） |
| 9 | 第二次 `CloseBatch` | `partial` | 返回与第 8 步完全相同的两份清单 |
| 10 | `DeadlineSweep(3599)` | `partial`（不变） | 返回空；无任何状态/占用变更 |
| 11 | `DeadlineSweep(3600)`（截止时刻） | `manual` | 返回 `[K12,K13]`；K12 failed→manual、K13 reserved→manual 且 D13 释放为 0；`ManualList=[K12,K13]` |
| 12 | `DeadlineSweep(3601)` 重复扫描 | `manual` | 返回空；`ManualList` 仍为 `[K12,K13]` |
| 13 | `AssignManual(K12,D12)`、`AssignManual(K13,D19)` | `manual`（不重开） | 两行仍为 manual；批次状态保持 `manual` |

### 表 C：收口清单 × 转人工清单 × 司机实收 逐行对账（实跑输出原样）

```text
- CloseBatch 成功清单 SuccessList = [K01 K02 K03 K04 K05 K06 K07 K08 K09 K10 K11]（首次收口后批次状态 partial）
- CloseBatch 失败清单 FailedList  = [K12]（首次收口后批次状态 partial；重复收口固化同一份）
- DeadlineSweep 转人工 ManualList= [K12 K13]（累计、按加入顺序）
```

| 行键 | 加行司机 | 收口清单归属 | 截止转人工 | 人工指派司机 | 最终行状态 | 原司机最终占用 | 核对结论 |
| --- | --- | --- | --- | --- | --- | ---: | --- |
| K01 | D01 | success | 否 | （未指派） | dispatched | 1 | 司机端任务与台账一致 |
| K02 | D02 | success | 否 | （未指派） | dispatched | 1 | 司机端任务与台账一致 |
| K03 | D03 | success | 否 | （未指派） | dispatched | 1 | 司机端任务与台账一致 |
| K04 | D04 | success | 否 | （未指派） | dispatched | 1 | 司机端任务与台账一致 |
| K05 | D05 | success | 否 | （未指派） | dispatched | 1 | 司机端任务与台账一致 |
| K06 | D06 | success | 否 | （未指派） | dispatched | 1 | 司机端任务与台账一致 |
| K07 | D07 | success | 否 | （未指派） | dispatched | 1 | 司机端任务与台账一致 |
| K08 | D08 | success | 否 | （未指派） | dispatched | 1 | 司机端任务与台账一致 |
| K09 | D09 | success | 否 | （未指派） | dispatched | 1 | 司机端任务与台账一致 |
| K10 | D10 | success | 否 | （未指派） | dispatched | 1 | 司机端任务与台账一致 |
| K11 | D11 | success | 否 | （未指派） | dispatched | 1 | 重试成功仅派一次，台账一致 |
| K12 | D12 | failed | 是 | D12 | manual | 0 | 失败→截止转人工→人工指派，链路完整 |
| K13 | D13 | —（收口时仍 reserved，未进两份清单） | 是 | D19 | manual | 0 | 挂起预占被扫描释放并转人工，补记该行 |

台账生成器末尾的七项自检全部 `CHECK OK` / `RESULT: ALL CHECKS PASSED`，包括：截止前扫描无变更、重试幂等、回滚释放、超时释放、同一截止只转一次人工、人工指派不重开批次、清单顺序正确。完整 28 行动作流水见 `docs/reconcile_record_output.txt`。

## 4. 三起事故与补齐行为的对应

| 事故现象 | 缺失/错误的行为 | 本实现的保证 | 覆盖用例 |
| --- | --- | --- | --- |
| 三单容量失败后点重试，已成功十单被重派，十三位司机各收两条 | 重试未按行状态过滤、缺少幂等 | `RetryFailed` 只处理 `failed` 行；成功行不进入；重派才 `retries++`；重复重试空返回；`DispatchLine` 拒绝非 reserved；重复预占不重复占用 | `TestRetryOnlyFailedLines`、`TestSpecRetryCapacityAndOrder`（含第二轮顺序与第三轮幂等）、`TestSpecThirteenLineReconciliation` |
| 总截止后仍往司机端推单，预占容量不释放 | 没有截止扫描与释放 | `DeadlineSweep` 以不可延长的唯一 `deadline=createdAt+deadlineSeconds` 为界；`now<deadline` 空操作；到点在同一临界区释放全部未派单行占用并转 manual、批次转 manual；重复扫描不重复列入 | `TestDeadlineSweepReleasesAndEscalates`、`TestDeadlineSweepBeforeDeadlineNoop`、`TestSpecDeadlineBoundaryAndImmutable`、`TestSpecSweepReleasesAndIdempotent` |
| 收口失败清单与司机端实收对不上、少记一行 | 清单来源与行状态脱节、挂起行无人接管 | 清单全部由 `order`+行状态在锁内派生；收口快照幂等；扫描产出完整 manual 集合（含 reserved 挂起行）；`AssignManual` 逐行记录且不重开批次；列表返回副本 | `TestSingleLineFailureKeepsOthers`、`TestCloseBatchReturnsLists`、`TestSpecCloseListsOrderRepeatAndCopies`、`TestSpecAssignManualRules`、`TestSpecThirteenLineReconciliation` |

## 5. 并发与临界区

- `DispatchBatch` 持有一把 `sync.Mutex`，所有导出方法（含只读入口）都在锁内完成“读状态→判定→改状态→改台账→出清单”的复合操作；`DeadlineSweep` 的整轮扫描、释放、转人工在一次加锁内完成，与 `ReservePerLine` 完全串行。
- 因此并发预占不会丢失 `reserved[driver]` 自增，同一行并发重复预占只计一次；预占与截止扫描并发时，容量要么被预占后由同一轮扫描释放，要么行先转 manual 后预占被 `ErrLineState` 拒绝，不会出现同一容量重复占用或占用泄漏。
- 验证：`go test -race -count=1 ./...` 31 个用例全部 PASS 且无 `DATA RACE`；`go test -race -count=2 ./...` 同样通过。压力用例 `TestSpecConcurrentReserveSameKey`（64 goroutine 抢同一行，占用恒为 1）、`TestSpecConcurrentReserveDistinctLines`（200 行同司机并发预占，占用恰为 200）、`TestSpecConcurrentReserveAndSweep`（100 行并发预占 × 25 轮扫描，终态全部 manual、占用归零、ManualList 恰 100 键）。

## 6. 错误码对照

| 错误码 | 触发入口与条件 |
| --- | --- |
| `ErrInvalidLine` | `AddLine` 行键为空、司机为空或行键重复；`AssignManual` 司机为空（行键为空同样返回） |
| `ErrUnknownLine` | 对不存在的行键调用 `ReservePerLine/DispatchLine/RollbackLine/AssignManual` |
| `ErrNoCapacity` | `ReservePerLine(key, freeCapacity)` 的 `freeCapacity <= 0`；该行同时转 `failed`，不记账、不影响其他行 |
| `ErrLineState` | `DispatchLine` 非 reserved；`RollbackLine` 非 reserved（已派单回滚时占用不变）；`ReservePerLine` 对 failed/dispatched/manual 行；`AssignManual` 对非 manual 行 |
| `ErrBatchFinished` | 脚手架保留的“批次已收口/转人工”哨兵；终局约束由行状态机与幂等清单落实，且按题面第 12 条 `AssignManual` 对 manual 行始终放行、不改变批次状态 |

## 7. 本机测试输出摘要

- `go test ./... -count=1`（平台校验命令同型 `go test ./... -v -count=1`）：根包与 `cmd/reconcile_record` 无测试文件；`tests` 包 15/15 PASS；`extracheck` 包 16/16 PASS；退出码 0。完整逐用例输出见 `docs/go_test_output.txt`。
- `go test -v -race -count=1 ./...`：31 个 `--- PASS`，两个测试包均 `ok`，无竞态告警；见 `docs/go_race_output.txt`。
- `go vet ./...`：无输出；`gofmt -l .`：无输出（全部 Go 文件格式合规）。
- `go run ./cmd/reconcile_record`：退出码 0，输出 `RESULT: ALL CHECKS PASSED`；见 `docs/reconcile_record_output.txt`。
- 既有测试文件 `tests/test_dispatch_batch_dispatch_test.go` 相对基线提交 `d48f813` 无改动（`git diff --stat -- tests/` 为空）；依赖仅标准库 `errors`、`sync`。
