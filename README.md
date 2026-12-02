# batch56-go-app-audit-09 / audit_tamper_alarm_merger

模块路径：`gsb/batch56-go-app-audit-09`
包名：`task`
实现文件：`audit_tamper_alarm_merger.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-audit-09` 导入实现）

## 题面

凌晨两点的告警群里，同一条摘要校验异常被四个巡检进程轮流上报，十分钟里刷出十几条一模一样的消息，值班同事把群消息折叠之后反而漏掉了另外两个区间的异常；早上复盘时升级记录写着按触发次数升级，可真正独立的异常只有三条，前一夜的处置全被无效告警淹没。问题落在模块 gsb/batch56-go-app-audit-09 的 audit_tamper_alarm_merger.go，包名 task，核心类型 AuditTamperAlarmMerger，负责异常指纹、冷却窗口内的告警合并、确认与按独立指纹升级。

需要落实的公开入口：
NewAuditTamperAlarmMerger(cooldown time.Duration, escalateAt int) (*AuditTamperAlarmMerger, error)
Fingerprint(tenant, object, alarmRange, checkKind string) string
Raise(tenant, object, alarmRange, checkKind string, now time.Time) (Alarm, error)
MergeInto(alarmID string, now time.Time) (Alarm, bool, error)
Ack(alarmID string, now time.Time) error
Escalate(tenant string, now time.Time) (EscalationResult, error)
ListActive(tenant string) []Alarm
ActiveCount(tenant string) int
GetWindow(tenant string) (AlarmWindow, bool)
Silence(tenant, object, alarmRange, checkKind string, now time.Time) error
Alarm(alarmID string) (Alarm, bool)

行为要求：
1. 指纹由租户、对象、区间与校验类型四部分组成，相同四元组必须得到相同指纹，任一字段变化即得到不同指纹，不得包含随机量。
2. Raise 提交一条告警；当前租户窗口内已有同指纹告警时并入该条并累加次数、刷新最后出现时刻，不新增告警。
3. 同指纹在冷却窗口内只保留一条告警，窗口结束前不得重复外发，窗口内的触发只体现在次数与最后出现时刻上。
4. 冷却窗口按租户维护，首次告警开启窗口，窗口长度固定；GetWindow 返回窗口标识、起止时刻、独立指纹数与总触发次数。
5. MergeInto 对既有告警追加一次触发，告警不存在返回 ErrAlarmNotFound；已确认的告警不接受追加。
6. 升级只看当前窗口内的独立指纹数，达到阈值即升级；单条告警被反复触发不改变独立指纹数，也不触发升级。
7. 同一窗口内重复调用 Escalate 不得重复升级，第二次返回已升级标记，独立指纹数保持一致。
8. Ack 只把指定告警标记为已确认并从活跃清单移除，已记录的次数、首末时刻与内容保持原样。
9. Silence 按指纹静默；被静默的指纹再提交返回 ErrFingerprintSilenced，不产生告警也不占用窗口计数。
10. 确认只抑制之后的同指纹触发，已经发生的告警与计数不回写、不删除，确认时刻之后的新触发另作处理。
11. 跨租户的同指纹不得合并，各租户的告警、窗口与升级判断互相独立，指纹与列表都按租户隔离。
12. 窗口结束后同指纹再次提交重新开条，旧条保留原有次数与内容；每个租户窗口内的独立告警条数设有上限，达到上限后新指纹提交返回 ErrAlarmLimitReached，同指纹合并与确认不受影响。

硬约束：同一租户的提交、合并、确认与升级必须串行，十个协程同时提交同一指纹只能得到一条告警且次数等于提交数；告警与窗口计数在同一临界区内更新，列表查询不得看到只加了次数没换最后时刻的半更新；窗口与独立指纹的统计按租户隔离，不得把别的租户的指纹算进本租户的升级判断；窗口内独立告警条数是硬性容量上限，达到上限后不得淘汰旧告警来接纳新指纹，只能拒绝新指纹并保证既有告警仍可查询。

最后把同指纹合并前后、独立指纹升级阈值与确认前后的三栏账对齐，随材料附一份窗口内触发次数与独立指纹数的核对清单。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
