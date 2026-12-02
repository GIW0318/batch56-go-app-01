# batch56-go-app-calendar-09 / calendar_reminder_delivery

模块路径：`gsb/batch56-go-app-calendar-09`
包名：`task`
实现文件：`calendar_reminder_delivery.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-calendar-09` 导入实现）

## 题面

运维复盘会上，值班同事把上周的提醒故障按时间线摆开：同一场评审会的提醒在一小时里弹了三次，分别落在发起人、审批人和会议室大屏上；会议改期之后旧提醒照常响，新提醒又迟到十分钟；会议取消后还有两条提醒在第二天早上准时弹出，客服只能逐个向参会人解释。问题落在模块 gsb/batch56-go-app-calendar-09 的 calendar_reminder_delivery.go，包名 task，核心类型 CalendarReminderDeliveryLedger，负责提醒键、投递账本、失败重试窗口与事件取消时的批量作废。

需要落实的公开入口：
NewCalendarReminderDeliveryLedger(maxAttempts int) (*CalendarReminderDeliveryLedger, error)
PlanReminders(eventID string, occurrence time.Time, lead time.Duration, recipients []string) ([]Reminder, error)
RescheduleReminders(eventID string, newOccurrence time.Time) ([]Reminder, error)
FireReminder(key string, now time.Time) (DeliveryOutcome, error)
AckReminder(key string, now time.Time) (DeliveryOutcome, error)
FailReminder(key, reason string, now time.Time) (DeliveryOutcome, error)
CancelReminders(eventID string) (int, error)
ListDue(now time.Time) []Reminder
Reminders(eventID string) []Reminder
ExplainKey(key string) (KeyParts, error)
GetDeliveryState(key string) (string, bool)
Duplicates(key string) int
DeliveryCount() int
Reminder(key string) (Reminder, bool)
Snapshot() ([]byte, error)
Restore(data []byte) error

行为要求：
1. 提醒键由事件号、发生时刻、提前量与接收人四部分组成，四项相同才是同一条提醒；重复规划不得生成第二个键。
2. PlanReminders 为每个接收人规划一条待投递提醒，触发时刻等于发生时刻减提前量；事件号为空、发生时刻为零、提前量为负、接收人为空分别返回对应错误。
3. 同一事件同一参数重复规划只返回既有提醒，不重复记账；接收人重复出现时只保留一条。
4. FireReminder 只接受到点且待投递的提醒：未到触发时刻返回 ErrNotDue，已作废返回 ErrReminderVoided，未知键返回 ErrReminderNotFound，触发后进入投递中并累加尝试次数。
5. AckReminder 只接受投递中的提醒并把键记为成功一次，同键最多一次成功投递，重复确认返回 ErrNotDelivering。
6. 已成功投递的键再次触发只登记重复，不重新投递、不增加成功次数，重复次数单独累计。
7. FailReminder 记录失败原因；尝试次数未达上限且仍在重试窗口内时回到待投递，允许再次触发。
8. 尝试次数达到上限或已越过发生时刻，失败即转为已作废并写明原因；作废是终态，迟到的重试不得复活。
9. CancelReminders 把该事件所有未投递提醒批量作废并返回条数，已投递的保留原记录不回滚；重复取消返回零。
10. RescheduleReminders 先作废该事件未投递的提醒，再按原接收人与提前量在新发生时刻重新规划；已经投递成功的保持原状，投递途中的提醒归属必须给出唯一口径。
11. ListDue 只列触发时刻不晚于给定时刻的待投递提醒，按触发时刻与键排序；ExplainKey 还原键的四项组成。
12. GetDeliveryState 返回当前状态，Duplicates 返回该键的重复触发次数，DeliveryCount 返回累计成功投递数，Reminder 按键返回整条记录；Snapshot 与 Restore 导出并恢复整本投递账本，重启后已成功与已作废的键保持原状态，不得回到待投递，待投递键的尝试次数与触发时刻一并保留。

硬约束：同一提醒键的触发、确认与失败必须串行，六个协程同时确认同一条提醒只能成功一次，其余返回 ErrNotDelivering；提醒与投递账本在同一临界区内更新，列表查询不得看到键已成功而状态仍是投递中的半更新；重试窗口与尝试上限是硬边界，超过即作废，不得把已作废的键重新放回待投递；投递账本支持快照与恢复，重启前后每个键的状态、尝试次数与成功计数必须一致，已作废的键不得借恢复复活。

材料里请带一份提醒键、投递状态与尝试次数三栏的流水样例，外加一次取消与改期交错的核对记录。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例

## 实现与交付说明

- 核心实现：`calendar_reminder_delivery.go`（包 `task`）。提醒键为 `CR1|<事件号>|<发生时刻 UTC RFC3339Nano>|<提前量 Duration>|<接收人>`，四元组确定键；事件号/接收人字段做分隔符转义，`ExplainKey` 可还原。
- 状态机：`pending → delivering → delivered`，失败可回 `pending` 重试；尝试次数达 `maxAttempts` 或失败时刻越过发生时刻即终态 `voided`，取消/改期批量作废覆盖 `pending` 与 `delivering`（投递途中按“未成功投递”唯一口径随批作废，迟到 Ack/Fail 被拒）。
- 并发与一致性：全部入口共用同一把互斥锁，状态迁移、尝试次数、`DeliveryCount`、重复计数与快照替换均在临界区内完成；读取返回值拷贝，列表不会看到半更新。
- 快照：`Snapshot`/`Restore` 使用带版本号的 JSON 整本导出（含键记录、顺序、事件计划、重复计数、成功总数与上限），恢复原子替换并校验；voided/delivered 不回退，pending 的 Attempts 与 FireAt 保留。
- 扩展契约测试：`tests/ledger_contract_extra_test.go`（9 组）覆盖校验矩阵、键四元组与转义、重试窗口边界、上限即废、快照/恢复逐键一致、取消与改期交错（含投递途中）、并发 Fire 风暴、同 FireAt 按键排序。
- 复盘材料：`REMINDER_LEDGER_REVIEW.md` 含“提醒键 / 投递状态 / 尝试次数”三栏流水样例与一次取消-改期交错核对记录（含快照重启核对与 18 项程序自检），由 `cmd/ledgerdemo` 调用真实实现生成：

```
go run ./cmd/ledgerdemo > REMINDER_LEDGER_REVIEW.md
```

- 完整校验：`go test ./... -count=1`、`go test ./tests/ -count=1 -race`、`go vet ./...`、`gofmt -l .` 均通过。
