# 跑测记录：batch56-go-app-moderation-10

- 交付文件：`moderation_reminder_coalesce.go`（`ModerationReminderCoalesce` 生成 / 合并 / 撤回 / 投递 / 查询 / 快照恢复补齐）
- 原始测试文件 `tests/test_moderation_reminder_coalesce_test.go` 保持原样，未改动
- 记录时间：2026-12-03（Asia/Shanghai）
- 环境：`go version go1.23.4 linux/amd64`，gcc 15.2.0（race 检测器），16 核

## 1. 官方验收：`go test ./...` 十五条全绿

命令（README 指定运行方式）：

```bash
cd /home/cat/feedback/uid65508   # 即 module gsb/batch56-go-app-moderation-10 根目录
go test ./... -count=1
```

结果：

```text
?   	gsb/batch56-go-app-moderation-10	[no test files]
ok  	gsb/batch56-go-app-moderation-10/tests	0.002s
```

`go test ./... -count=1 -v` 中 15 条用例全部 `--- PASS`（原始日志：`docs/records/go-test-v.log`）：

| # | 用例 | 结果 | 覆盖行为 |
| --- | --- | --- | --- |
| 1 | `TestSetRosterValidates` | PASS | 名册标识/成员非空、不重复、快照读取 |
| 2 | `TestRegisterCaseValidates` | PASS | 案件标识非空、阈值正/升序/不重复、重复建案拒绝 |
| 3 | `TestTickBelowThresholdProducesNothing` | PASS | 未越线不生成、无提醒报不存在 |
| 4 | `TestTickGeneratesSingleReminder` | PASS | 首次生成状态/阈值/名册/时刻 |
| 5 | `TestRepeatedTickDoesNotDuplicate` | PASS | 同阈值重复越线不新增、不改首次时刻 |
| 6 | `TestCoalesceAcrossThresholds` | PASS | 跨阈值合并、升序、只追加、时刻不变 |
| 7 | `TestReminderDoesNotChangeCaseState` | PASS | 生成/投递不改案件 `open` 状态 |
| 8 | `TestWithdrawBeforeDispatch` | PASS | 自定义原因撤回、撤回后不可投递 |
| 9 | `TestHandleCaseWithdrawsPendingReminder` | PASS | 处理案件自动撤回并登记 `case-handled` |
| 10 | `TestDispatchUsesGenerationRoster` | PASS | 换班后投递仍用生成时名册快照 |
| 11 | `TestDispatchTwiceRejected` | PASS | 已投递重复投递报 `ErrReminderDispatched` |
| 12 | `TestSnapshotRestoreKeepsReminders` | PASS | 快照/恢复保住提醒状态与名册 |
| 13 | `TestConcurrentTickSingleReminder` | PASS | 8 goroutine 并发触发同案只产一条 |
| 14 | `TestDispatchWithoutReminderFails` | PASS | 无提醒投递/撤回报 `ErrReminderNotFound` |
| 15 | `TestUnknownCaseErrors` | PASS | 未知案件触发/查询/处理报 `ErrCaseNotFound` |

计数核对：`grep -c "^--- PASS" docs/records/go-test-v.log` 输出 `15`。

## 2. 静态检查与竞态

```bash
gofmt -l .        # 无输出（格式干净；日志 docs/records/toolchain.log）
go vet ./...       # 退出码 0（日志 docs/records/go-vet.log，空）
go test ./... -race -count=1
# ?   	gsb/batch56-go-app-moderation-10	[no test files]
# ok  	gsb/batch56-go-app-moderation-10/tests	1.013s
go test ./... -race -count=10
# ok  	gsb/batch56-go-app-moderation-10/tests	1.029s（重复 10 轮，含并发用例，无 DATA RACE）
```

原始日志：`docs/records/go-test-race.log`；10 轮 race 复跑在同一命令输出中退出码 0。

## 3. 并发触发自补验

按题面“并发触发自己补验”，在不改原测试文件的前提下做了两层补验。

### 3.1 仓库内带标签压测（可复跑）

新增 `tests/concurrency_verify_tagged_test.go`，构建标签 `concurrencyverify`；默认 `go test ./...` 不编译它，验收仍是原样 15 条。复跑：

```bash
go test -tags concurrencyverify -race -count=1 -v ./tests/
go test -tags concurrencyverify -race -count=10 ./tests/
```

结果（日志 `docs/records/concurrency-tagged-race-v.log`、`docs/records/concurrency-tagged-race-count10.log`）：

- `TestConcurrencyVerifySingleCaseBarrier` PASS：32 个 goroutine 经 barrier 同时 `Tick("c", 120, 42)`（阈值 `[10,30,60,120]` 全部越线），另有 6 个读 goroutine 轮询 `ReminderState/CaseState`；25 轮中每个 worker 都恰好收到 1 条提醒，阈值均为 `[10,30,60,120]`，`GeneratedAt=42`、名册固定 `r/[alice bob]`，两视图名册一致。
- `TestConcurrencyVerifyMixedStress` PASS：12 个案件 × 12 worker × 每 worker 1500 次混合操作（Tick 多龄阈值 / 两类查询 / Dispatch / HandleCase / Withdraw），后台持续切换 5 组名册并循环 `Snapshot→Restore→CaseState`；结束后逐案校验阈值严格升序且属于配置集、提醒唯一、名册两视图一致、状态与时间戳/原因合法。
- `-race -count=1` 与 `-race -count=10` 均 `ok`，无数据竞争。

### 3.2 十二项行为逐条断言的独立校验模块

在 `/tmp/reminder_check` 建独立 module（`replace gsb/batch56-go-app-moderation-10 => /home/cat/feedback/uid65508`，仅用标准库），用 `go test -race -v` 对题面 12 条边界逐条断言，覆盖：非法输入矩阵、防御性拷贝、同阈值幂等与首次时刻、跨阈值合并升序追加、换班后名册快照不变、`case-handled` 自动撤回与冻结、已投递后处理不回撤、提醒不改案件状态、阈值下调/再调整的历史边界、错误矩阵（不存在/已撤回/已投递/重复处理）、两查询名册一致、快照恢复 `DeepEqual` 与坏快照 `ErrInvalidSnapshot`。

结果（日志 `docs/records/concurrency-check-race-v.log`、`docs/records/concurrency-check-race-count10.log`）：

```text
--- PASS: TestSpecBehaviors (0.00s)        # ALL SPEC BEHAVIOR CHECKS PASSED
--- PASS: TestConcurrentSingleCaseUniqueness (0.04s)  # 25 rounds x 32 workers
--- PASS: TestConcurrentMixedStress (0.09s)           # 12 cases x 12 workers x 1500 ops
PASS
ok  	remindercheck	1.141s
# go test -race -count=10: ok  remindercheck  2.227s
```

## 4. 交付物清单

- `moderation_reminder_coalesce.go`：补齐全部接口实现与内部状态机、单锁并发、JSON 快照恢复；导出接口签名与题面完全一致，并为 `Reminder`/`CaseView` 增补只读名册快照字段（`RosterMembers`、`CaseView.RosterID/RosterMembers`）以便第 11 条“两处名册一致”可被直接观测。
- `docs/roster-snapshot-and-withdraw-reason.md`：名册快照与撤回原因单独说明页。
- `docs/test-run-record.md`：本记录。
- `docs/records/`：上述命令的原始日志。
- `tests/concurrency_verify_tagged_test.go`：可选的并发补验（标签启用，默认不参与 `go test ./...`）；原 15 条测试文件未改动。

## 5. 最终复验命令

```bash
go test ./... -count=1 -v   # 期望 15/15 PASS
go test ./... -race -count=1
go vet ./... && gofmt -l .
```
