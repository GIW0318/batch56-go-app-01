# 告警合并三栏账与窗口核对清单

模块：`gsb/batch56-go-app-audit-09`，包 `task`，核心类型 `AuditTamperAlarmMerger`
实现文件：`audit_tamper_alarm_merger.go`

## 一、同指纹合并前后

以四元组 `(tenant-a, object-1, 0-1024, digest)` 在同一冷却窗口内连续提交 20 次为例。

| 阶段 | 告警条数（活跃清单） | 该指纹告警 Count | 窗口 Distinct | 窗口 TriggerCount | LastSeen |
| --- | --- | --- | --- | --- | --- |
| 首次 Raise 前 | 0 | - | 0 | 0 | - |
| 第 1 次 Raise 后 | 1 | 1 | 1 | 1 | 首次提交时刻 |
| 第 2..20 次 Raise 后 | 1（不新增） | 逐次累加到 20 | 1（不变） | 逐次累加到 20 | 每次刷新为当次提交时刻 |

要点：窗口内同指纹只保留一条告警，重复触发只体现为 `Count` 累加与 `LastSeen` 刷新；
`Count`、`LastSeen` 与窗口 `TriggerCount` 在同一把互斥锁、同一段临界区内更新，
列表查询不可能看到“次数已加、最后时刻未刷新”的半更新。

## 二、独立指纹升级阈值

构造参数 `escalateAt = 3`，冷却 10 分钟。

| 提交序列 | 窗口 Distinct | 窗口 TriggerCount | Escalate 结果 |
| --- | --- | --- | --- |
| 同一指纹重复 10 次 | 1 | 10 | `Escalated=false`，Distinct=1，不升级 |
| 再提交第 2 个独立指纹 | 2 | 11 | 未达阈值，不升级 |
| 再提交第 3 个独立指纹 | 3 | 12 | 第 1 次 `Escalate`：`Escalated=true, Already=false`，窗口内告警标记 escalated |
| 再次调用 `Escalate` | 3（保持一致） | 12 | 第 2 次：`Escalated=true, Already=true`，不重复升级 |

要点：升级口径只有“当前窗口独立指纹数”，单条告警反复触发不推高 Distinct；
升级状态挂在窗口上，同窗口重复调用幂等；窗口滚动后新窗口重新独立判断，
且只统计本租户、本窗口的指纹，其他租户数据不进入判断。

## 三、确认（Ack）前后

| 阶段 | 活跃清单 | 已存储告警内容 | 窗口计数 | 之后同指纹 Raise 的处理 |
| --- | --- | --- | --- | --- |
| Ack 前 | 该告警在列，`Acked=false` | Count、FirstSeen、LastSeen、四元组内容原样 | Distinct/TriggerCount 已发生值不回写 | 继续并入该条，Count+1、LastSeen 刷新 |
| Ack 后 | 立即从活跃清单移除，`ActiveCount` 减一 | 记录保留可经 `Alarm(id)` 查询，仅 `Acked=true`，次数与首末时刻不变 | 不回写、不删除 | 旧条不再接受追加（`MergeInto` 返回 `ok=false`）；新触发另开一条新告警，旧条内容与次数封存 |

要点：确认只抑制确认之后的同指纹触发，历史数据不回写、不删除；
确认后新触发另作处理，新告警不额外占用独立指纹容量（同一指纹在该窗口已占过一个独立名额）。

## 四、窗口内触发次数与独立指纹数核对清单

- [ ] 首次告警开启窗口：`Start=首次 Raise 时刻`，`End=Start+cooldown`，窗口 ID 非空且按租户独立。
- [ ] 同指纹 N 次提交：活跃告警始终 1 条，`Count=N`，`TriggerCount=N`，`Distinct=1`。
- [ ] 不同四元组（租户/对象/区间/校验类型任一变化）产生不同指纹，各自独立成条，`Distinct` 等于独立指纹数。
- [ ] `TriggerCount` 恒等于窗口内全部告警 `Count` 之和（含 `MergeInto` 对当前窗口告警的追加）。
- [ ] 窗口结束（`now >= End`）后同指纹再提交：新开窗口、新开告警，旧告警保留原 `Count` 与内容，旧窗口计数不再变化。
- [ ] 静默指纹提交返回 `ErrFingerprintSilenced`：不产生告警、不开启窗口、不增加 Distinct/TriggerCount。
- [ ] 容量上限（每租户每窗口 64 条独立告警）：满后新指纹返回 `ErrAlarmLimitReached`，不淘汰旧告警；同指纹合并与 Ack 不受影响，既有告警仍可经 `Alarm(id)` 查询。
- [ ] 跨租户隔离：相同四元组在不同租户得到不同指纹；窗口、活跃清单、升级判断互不串扰。
- [ ] 升级核对：`Distinct < escalateAt` 不升级；达到阈值升级一次，再次 `Escalate` 返回 `Already=true` 且 Distinct 不变。
- [ ] 并发核对：10 个协程同时提交同一指纹，最终仅 1 条告警、`Count=10`；`go test -race` 无数据竞争。
- [ ] 串行核对：Raise / MergeInto / Ack / Escalate / ListActive / GetWindow 全部经同一把互斥锁串行，读取到的计数与时刻始终一致。
