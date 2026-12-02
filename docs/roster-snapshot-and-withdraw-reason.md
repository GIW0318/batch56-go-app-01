# 名册快照与撤回原因说明

任务：`gsb/batch56-go-app-moderation-10` · `moderation_reminder_coalesce.go` · 包 `task`

本页单独说明两件事：提醒的投递名册如何在首次生成时定格（解决“换班改投”），以及撤回原因如何登记与生效（解决“投递前已处理仍发过时催办”）。

## 1. 一条案件只有一条提醒

- 每个案件至多存在一条 `Reminder`，它是跨阈值合并后的唯一提醒；去重键是“案件 + 阈值”，内部用 `crossed map[int]struct{}` 记录已并入的阈值。
- `Tick(caseID, ageMinutes, now)` 遍历案件当前阈值，凡 `ageMinutes >= threshold` 且尚未并入的阈值，按升序合并；对外的 `Thresholds` 每次都由去重集合重新排序生成，因此始终严格升序、只追加不删减。
- `GeneratedAt` 只在提醒首次创建时写入；同一阈值重复越线、后续阈值合并、换班、投递都不会改变首次生成时刻。
- 生成、合并、撤回、投递、查询、快照与恢复全部在同一把 `sync.Mutex` 内完成；所有返回的 `Reminder`/`CaseView` 都携带独立切片副本，调用方改不到内部状态，读方也看不到写了一半的阈值列表。

## 2. 名册快照：生成时刻定格，换班不改投

1. **抓拍时点**：第一个阈值越线、在锁内创建提醒时，把当时 `SetRoster` 安装的名册复制进提醒的 `RosterID` 与 `RosterMembers`（深拷贝，与调用方传入切片、与当前名册均脱钩）。未设置名册时首次触发返回 `ErrRosterUnset`，不会生成无投递对象的提醒。
2. **后续合并沿用**：首个阈值生成后组长调用 `SetRoster("r-night", ...)` 换班，只更新 coalescer 的“当前名册”；已存在提醒的快照字段不变。之后 60、90 分钟阈值并入同一条提醒时，沿用同一份 `r1` 名册，阈值列表只增不减。
3. **投递只读快照**：`Dispatch` 把状态从 `pending` 置为 `dispatched` 并盖 `DispatchedAt`，投递对象始终是提醒自带的名册快照，不回读当前名册，所以第二天换班后提醒仍投给首次生成时的值班组。
4. **两处查询一致**：`ReminderState` 与 `CaseState` 在提醒存在时都从同一条 `reminderState` 取名册（`RosterID` + `RosterMembers`），两处读到的名册必然一致；`RosterSnapshot()` 返回的是“当前名册”的副本，用于查询/快照，不参与已生成提醒的投递对象。
5. **持久化保住名册**：`Snapshot()` 把当前名册、案件状态/阈值/处理结果、提醒（含 `roster_id` 与 `roster_members`）一起序列化为带版本号的 JSON；`Restore()` 先完整解析并校验（标识非空、成员非空不重复、阈值正且严格升序、状态合法等），再整体替换在线状态，坏数据返回 `ErrInvalidSnapshot` 且不破坏现状。恢复后提醒仍携带生成时的名册，查询结果与快照前 `reflect.DeepEqual` 一致。

状态对照（提醒状态只有四种）：

| 业务状态 | 线值/常量 | 出现位置 |
| --- | --- | --- |
| 未触发 | `not-triggered`（`ReminderNotTriggered`，无提醒记录） | `CaseView.ReminderStatus`，此时 `ReminderState` 返回 `ErrReminderNotFound` |
| 已生成 | `pending`（`ReminderPending`，沿用测试既定线值） | 首次越线后、投递/撤回前 |
| 已投递 | `dispatched`（`ReminderDispatched`） | `Dispatch` 成功，记录 `DispatchedAt` |
| 已撤回 | `withdrawn`（`ReminderWithdrawn`） | `Withdraw` 或 `HandleCase` 自动撤回，记录 `Reason` |

## 3. 撤回原因：自动 `case-handled` 与人工原因

| 入口 | 触发条件 | 状态迁移与原因 |
| --- | --- | --- |
| `HandleCase(caseID, now)` | 案件仍为 `open`，提醒为 `pending` | 同一临界区内把案件置 `handled`，提醒置 `withdrawn` 且 `Reason = "case-handled"`；`WithdrawResult.Withdrawn=true`、`Reason="case-handled"`，返回撤回后的提醒 |
| `Withdraw(caseID, reason)` | 提醒为 `pending` | 提醒置 `withdrawn`，原样登记调用方原因（如 `false-positive`） |
| `HandleCase` | 提醒已 `dispatched` | **不回撤、不写原因、不补发撤回告知**；只在案件上保留 `handled` 结果，避免二次打扰值班组；`WithdrawResult.Withdrawn=false` |
| `HandleCase` | 案件已是 `handled` | 返回 `ErrCaseHandled`，不重复处理 |

终态与错误矩阵：

- 撤回后 `Dispatch` 返回 `ErrReminderWithdrawn`；再次 `Withdraw` 返回 `ErrReminderWithdrawn`；后续 `Tick`/`GenerateReminder` 对该提醒只返回冻结视图，不追加阈值、不改状态，不能被后续触发重新拉起（案件已 `handled` 时 `Tick`/`HandleCase` 返回 `ErrCaseHandled`）。
- 已投递后 `Withdraw` 返回 `ErrReminderDispatched`；重复 `Dispatch` 返回 `ErrReminderDispatched`。
- 案件已注册但尚无提醒时，`Dispatch`/`Withdraw`/`ReminderState` 返回 `ErrReminderNotFound`。
- 未知案件的查询、触发、处理、投递、撤回一律 `ErrCaseNotFound`，不会自动建案；重复注册返回 `ErrCaseExists`。

## 4. 提醒不改变案件状态

生成、合并、投递、撤回（`Withdraw`）都只操作提醒记录，不写 `caseState.handled`；案件只有 `HandleCase` 这一个处置动作会把 `open` 改为 `handled`。因此 `Tick`/`Dispatch` 之后 `CaseState.Status` 仍为 `open`，与 15 条验收中的 `TestReminderDoesNotChangeCaseState` 一致。

## 5. 阈值调整的历史边界

`AdjustThresholds` 只替换后续判定使用的当前阈值配置，不重算历史、不作废已生成提醒、不缩减其阈值列表。下调后新出现的、尚未并入的低阈值会在之后的 `Tick` 中按“并集 + 升序”追加；已并入的旧阈值保留。非法调整（空、非正、非严格升序）返回 `ErrInvalidArgument`，未知案件返回 `ErrCaseNotFound`。

## 6. 并发验证结论

- 官方套件 `go test ./... -race -count=10` 全绿，含 `TestConcurrentTickSingleReminder`（8 goroutine 同案同阈值）。
- 仓库内可选补验：`go test -tags concurrencyverify -race ./tests/ -count=1`（默认不带标签时不编译该文件，`go test ./...` 仍为原样 15 条）。其中 32 goroutine barrier × 25 轮同案四阈值并发触发，每个调用方都恰好得到一条 `[10,30,60,120]`、`GeneratedAt=42`、名册为 `r/[alice bob]` 的提醒；12 案 × 12 worker × 1500 次混合操作并伴名册切换与快照/恢复循环，race 检测器无报告，事后不变量全部成立。
- 原始日志见 `docs/records/`（`go-test-v.log`、`go-test-race.log`、`concurrency-tagged-race-v.log` 等）。
