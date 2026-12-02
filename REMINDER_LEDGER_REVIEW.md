# 日历提醒投递账本 · 运维复盘核对材料

模块：`gsb/batch56-go-app-calendar-09`（包 `task`，实现文件 `calendar_reminder_delivery.go`，核心类型 `CalendarReminderDeliveryLedger`）。

本材料的全部表格与核对结论由 `cmd/ledgerdemo/main.go` 调用真实账本逐笔执行后生成；在模块目录运行 `go run ./cmd/ledgerdemo` 可重新产出。时间列为北京时间（UTC+8），提醒键内嵌的发生时刻为 UTC（`Z` 结尾，北京时间 = UTC+8）。

## 一、故障对照与修复口径

| 上周故障现象 | 根因落点 | 本账本的硬口径 |
| --- | --- | --- |
| 同一场评审会一小时弹三次，分别落在发起人、审批人、会议室大屏 | 提醒没有稳定身份，重复规划与重复触发各自记账 | 键由事件号、发生时刻、提前量、接收人四部分组成，四项相同才是同一条；重复规划复用同一键，重复接收人只保留一条 |
| 会议改期后旧提醒照常响，新提醒又迟到十分钟 | 旧事件的待投递记录未批量作废；新触发时刻靠人工重算 | `RescheduleReminders` 在同一临界区内先作废该事件全部未成功投递记录，再按原接收人与原提前量在新发生时刻重算 `FireAt = Occurrence - Lead` |
| 会议取消后还有两条提醒第二天早上准时弹出，客服逐个解释 | 取消只改了会议状态，账本里的待投递键仍被 `ListDue` 捞出 | `CancelReminders` 批量作废所有 pending/delivering 键并返回条数；voided 为终态，迟到触发返回 `ErrReminderVoided` |
| 六个协程同时确认同一条提醒 | 状态迁移与成功计数非原子，可能出现半更新 | 所有入口共用一把互斥锁，状态迁移与 `DeliveryCount` 自增在同一临界区；并发 Ack 仅一次成功，其余返回 `ErrNotDelivering` |
| 重启后已成功、已作废的键回到待投递 | 账本缺少可恢复的整本快照 | `Snapshot` 导出 JSON 整本账本，`Restore` 原子替换；状态、尝试次数、重复计数、成功总数与触发时刻全部保留，voided 不得借恢复复活 |

## 二、提醒键编码

规范键形为：

```text
CR1|<eventID>|<occurrence UTC RFC3339Nano>|<lead time.Duration>|<recipient>
```

事件号与接收人字段对百分号与分隔符竖线做转义（`%` 编码为 `%25`、`|` 编码为 `%7C`），字段内容无法伪造键分隔；`ExplainKey` 可还原四项组成，未知或无法解码的键返回 `ErrReminderNotFound`。

## 三、流水样例：提醒键 / 投递状态 / 尝试次数

场景：评审会 `evt-review-20260608`，原发生时刻 2026-06-08 09:00（北京；键内 `2026-06-08T01:00:00Z`），提前 10 分钟（北京 08:50 触发），`maxAttempts=3`；接收人为发起人 `zhangwei`、审批人 `lina`、会议室大屏 `screen-r3f`。

### 3.1 操作时间线（逐笔真实调用）

| 北京时间 | 操作 | 对象 | 调用结果 |
| --- | --- | --- | --- |
| 08:40 | `PlanReminders` | evt-review-20260608 × 3 接收人 | 规划 3 条 pending，键互不相同 |
| 08:50 | `FireReminder` | zhangwei（发起人） | delivering，Attempts=1 |
| 08:51 | `AckReminder` | zhangwei | delivered，DeliveryCount=1 |
| 08:52 | `FireReminder` 重放 | zhangwei | Duplicate=true；状态仍 delivered，Attempts 仍为 1 |
| 08:50 | `FireReminder` | lina（审批人） | delivering，Attempts=1 |
| 08:51 | `FailReminder` | lina | 原因 `SMTP 535 auth failed`；Attempts=1 → pending |
| 08:55 | `FireReminder` 重试 | lina | delivering，Attempts=2 |
| 08:56 | `FailReminder` | lina | 原因 `connection timeout`；Attempts=2 < 3 → pending |
| 08:58 | `FireReminder` 重试 | lina | delivering，Attempts=3 |
| 08:59 | `AckReminder` | lina | delivered（第 3 次尝试成功），DeliveryCount=2 |
| 08:50 | `FireReminder` | screen-r3f（会议室大屏） | delivering，Attempts=1 |
| 08:51 | `FailReminder` | screen-r3f | 原因 `screen agent offline` → pending |
| 08:55 | `FireReminder` 重试 | screen-r3f | delivering，Attempts=2 |
| 09:02 | `FailReminder` | screen-r3f | 已越过发生时刻 → voided（Attempts=2），原因写入 Reason |
| 次日 08:00 | `FireReminder` 迟到触发 | screen-r3f | `ErrReminderVoided`，终态不复活 |

### 3.2 三栏流水（提醒键 / 投递状态 / 尝试次数）

| 提醒键 | 投递状态 | 尝试次数 |
| --- | --- | --- |
| CR1\|evt-review-20260608\|2026-06-08T01:00:00Z\|10m0s\|zhangwei | `delivered` | 1 |
| CR1\|evt-review-20260608\|2026-06-08T01:00:00Z\|10m0s\|lina | `delivered` | 3 |
| CR1\|evt-review-20260608\|2026-06-08T01:00:00Z\|10m0s\|screen-r3f | `voided` | 2 |

汇总核对：`DeliveryCount=2`（zhangwei、lina 各一次成功）；`Duplicates(zhangwei)=1`；voided 1 条（screen-r3f，重试窗口越过发生时刻）。三键四项组成均可由 `ExplainKey` 还原。

## 四、取消与改期交错核对记录

场景：`evt-review-20260610`，原发生时刻 2026-06-10 14:00（北京；键内 `2026-06-10T06:00:00Z`），提前 15 分钟（北京 13:45 触发），`maxAttempts=3`；规划入参中 `host-wang` 重复一次，去重后 3 条。顺序刻意把“投递途中”夹在取消与改期之间，固定投递途中键的唯一归属口径。

### 4.1 键别名对照

| 别名 | 提醒键 |
| --- | --- |
| K1（旧·发起人） | CR1\|evt-review-20260610\|2026-06-10T06:00:00Z\|15m0s\|host-wang |
| K2（旧·审批人，投递途中被取消） | CR1\|evt-review-20260610\|2026-06-10T06:00:00Z\|15m0s\|approver-chen |
| K3（旧·会议室大屏，待投递被取消） | CR1\|evt-review-20260610\|2026-06-10T06:00:00Z\|15m0s\|screen-b2 |

### 4.2 交错步骤核对表

| 北京时间 | 步骤 | 操作与对象 | 账本核对结果 |
| --- | --- | --- | --- |
| 13:40 | 规划 | `PlanReminders` 入参 4 个接收人（host-wang 重复） | 去重后 3 条 pending：K1/K2/K3 |
| 13:46–13:47 | 投递成功 | `Fire` K1 → `Ack` K1 | K1 delivered，DeliveryCount=1 |
| 13:48 | 进入投递中 | `Fire` K2 | K2 delivering，Attempts=1（尚未 Ack/Fail） |
| 13:49 | 第一次取消 | `CancelReminders(evt-review-20260610)` | 返回 2：K2（delivering 按“未成功投递”口径随批作废）+ K3（pending）；K1 delivered 不回滚 |
| 13:50 | 迟到确认/失败 | `Ack` K2 / `Fail` K2 | 分别返回 `ErrNotDelivering`、`ErrReminderVoided`，终态不复活 |
| 13:51 | 重复取消 | `CancelReminders` 再次调用 | 返回 0 |
| 13:52 | 改期 | `RescheduleReminders` 新时刻 15:30（北京） | 扫尾时 K2/K3 已 voided、K1 delivered，无新增作废；按原接收人+15m 规划 K4/K5/K6，FireAt=15:15 |
| 15:14 | 未到点 | `ListDue(15:14)` | 0 条 |
| 15:15 | 到点列表 | `ListDue(15:15)` | 3 条，顺序 K5、K4、K6（同 FireAt 按键字典序） |
| 15:16–15:19 | 新审批人重试成功 | K5 Fire(1)→Fail(502)→pending→Fire(2)→Ack | K5 delivered，Attempts=2，DeliveryCount=2 |
| 15:20 | 第二次取消 | `CancelReminders` | 返回 2：K4、K6 作废；K5 delivered 保留 |
| 15:21 | 再次重复取消 | `CancelReminders` | 返回 0 |

### 4.3 交错后账本终态（键 / 状态 / 尝试次数 / 归属口径）

| 别名 | 提醒键 | 投递状态 | 尝试次数 | 归属口径 |
| --- | --- | --- | --- | --- |
| K1 | CR1\|evt-review-20260610\|2026-06-10T06:00:00Z\|15m0s\|host-wang | `delivered` | 1 | 旧时刻已成功，取消与改期均不回滚，作为历史记录保留 |
| K2 | CR1\|evt-review-20260610\|2026-06-10T06:00:00Z\|15m0s\|approver-chen | `voided` | 1 | 取消时处于 delivering：唯一口径为“未成功投递即随批量作废”，迟到 Ack/Fail 被拒 |
| K3 | CR1\|evt-review-20260610\|2026-06-10T06:00:00Z\|15m0s\|screen-b2 | `voided` | 0 | 取消时 pending，批量作废 |
| K4 | CR1\|evt-review-20260610\|2026-06-10T07:30:00Z\|15m0s\|host-wang | `voided` | 0 | 改期新键，第二次取消作废 |
| K5 | CR1\|evt-review-20260610\|2026-06-10T07:30:00Z\|15m0s\|approver-chen | `delivered` | 2 | 改期后新时刻投递成功，计入累计成功 |
| K6 | CR1\|evt-review-20260610\|2026-06-10T07:30:00Z\|15m0s\|screen-b2 | `voided` | 0 | 改期新键，第二次取消作废 |

核对结论：同一事件两代键共 6 条，键因发生时刻不同而全部不同；已成功 2 条（K1、K5）互不回滚；作废 4 条终态一致；取消返回条数依次为 2 → 0 →（改期后）2 → 0。投递途中的 K2 在取消临界区内与账本一起迁移到 voided，不存在“键已成功而状态仍是投递中”的半更新，也不存在取消后又被 Ack 成功的路径。

## 五、快照与恢复核对（重启演练）

把第三节账本 `Snapshot()` 导出并恢复到全新账本（模拟重启），逐键比对状态与尝试次数：

| 接收人 | 快照前 状态 / Attempts | 恢复后 状态 / Attempts | 一致性 |
| --- | --- | --- | --- |
| zhangwei | delivered / 1 | delivered / 1 | 一致 |
| lina | delivered / 3 | delivered / 3 | 一致 |
| screen-r3f | voided / 2 | voided / 2 | 一致 |

待投递键的 Attempts 与 FireAt 同样随快照保留，并可在恢复后继续重试到上限作废；该路径由 `tests/ledger_contract_extra_test.go` 的 `TestExtraSnapshotRestorePreservesEveryKey` 覆盖。损坏快照与错误版本由 `Restore` 返回 `ErrInvalidSnapshot` 且不改动当前账本。

## 六、回归与复现

```bash
go test ./... -count=1          # 仓库自带 15 条用例 + 新增 9 组契约用例全部通过
go test ./... -count=1 -race    # 并发用例在 race 检测器下通过
go vet ./... && gofmt -l .      # 静态检查通过，格式无输出
go run ./cmd/ledgerdemo         # 重新生成本材料与自检记录
```

新增 `tests/ledger_contract_extra_test.go` 锁定：构造参数与五类规划校验、键四元组与特殊字符转义、重试窗口边界（发生时刻整点 inclusive）、尝试上限即废、快照/恢复逐键一致与损坏快照拒绝、取消与改期交错（含 delivering 唯一口径）、并发 Fire 风暴串行、同 FireAt 按键排序。

## 七、程序自检记录

1. [PASS] zhangwei 已成功键再次触发只登记重复（Duplicates=1），不重新投递、不增加成功数
2. [PASS] lina 首次失败：Attempts=1 未达上限 3，且 08:51 未越过 09:00 发生时刻，回到 pending 允许重试
3. [PASS] screen 在 Attempts=2（未达上限 3）但 09:02 已越过 09:00 发生时刻，失败即 voided，Reason 记录窗口关闭边界
4. [PASS] 次日 08:00（北京）迟到触发旧大屏键返回 ErrReminderVoided，提醒不再弹出
5. [PASS] 第一次取消批量作废 K2(delivering) 与 K3(pending)，返回 2；K1 delivered 原样保留
6. [PASS] 取消后迟到 Ack K2 被拒绝（ErrNotDelivering）
7. [PASS] 取消后迟到 Fail K2 被拒绝（ErrReminderVoided），终态不复活
8. [PASS] 重复取消返回 0
9. [PASS] 改期按原接收人与 15m 提前量规划 K4/K5/K6，新 FireAt=15:15（北京）
10. [PASS] 改期生成的 K4/K5/K6 与旧 K1/K2/K3 键全部不同（发生时刻变化）
11. [PASS] 15:14 ListDue=0，新提醒不提前触发
12. [PASS] 15:15 ListDue 按 FireAt+键排序为 K5(approver-chen)、K4(host-wang)、K6(screen-b2)
13. [PASS] 累计成功 2 次：旧 K1 与新 K5，互不影响
14. [PASS] 15:20 第二次取消作废 K4、K6 并返回 2；K5 delivered 保留
15. [PASS] 恢复后 DeliveryCount=2 与快照前一致
16. [PASS] 恢复后 Duplicates(zhangwei)=1 与快照前一致
17. [PASS] 恢复后的 screen 键再次 Fire 仍返回 ErrReminderVoided
18. [PASS] 恢复后的 zhangwei 键再次触发仍登记 Duplicate，成功总数不增加

全部自检通过：材料表格与账本实际状态一致。
