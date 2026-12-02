# batch56-go-app-scheduler-08 / scheduling_timeout_cleanup

模块路径：`gsb/batch56-go-app-scheduler-08`
包名：`task`
实现文件：`scheduling_timeout_cleanup.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-scheduler-08` 导入实现）

## 题面

周一凌晨的复盘单上，三行时间并排摆着：计划点 A 在零点十分软超时，值班员按惯例以为任务已经被掐断，零点十二分同一计划的计划点 B 照常起了；A 的清理任务跑到一半，B 的写入又叠上来，两张结果单落进同一个下游目录；更糟的是 A 在强杀之后回传的结果单也被收下，下游拿两次结果覆盖了同一批数据。前一周类似的重叠出现过三次，没人说得清清理占多少预算、何时该人工放行。范围是模块 gsb/batch56-go-app-scheduler-08 的 scheduling_timeout_cleanup.go，包名 task，类型 SchedulingTimeoutCleanup，负责运行状态、软硬两段超时、独立清理步骤与下一计划点的放行。

公开入口：
NewSchedulingTimeoutCleanup(policy Policy) *SchedulingTimeoutCleanup
StartRun(planID, runID string) error
SoftTimeout(runID string) (RunState, error)
HardTimeout(runID string) (RunState, error)
Tick(ticks int) []string
Complete(runID string) (RunState, error)
Cleanup(runID string) (CleanupReport, error)
AwaitCleanup(runID string) (CleanupReport, error)
ReleaseNext(planID string) error
SubmitResult(runID string, payload []byte) (bool, error)
Snapshot() ([]byte, error) 与 Restore(data []byte) error

要落地的行为：
1. 同一计划同时只跑一个点；已有运行、软超时或清理未了结时再开新点返回 ErrPlanBlocked，完成或清理完才放行下一个。
2. 软超时只发一次协作中止并记一次，运行转入 soft_timed_out；重复对同一次运行发软超时返回 ErrInvalidState，不得因为重复调用多记中止次数。
3. 宽限按固定刻数计，Tick 推进逻辑时钟；宽限未到不得强杀，到期由 Tick 把运行转成 hard_timed_out，并返回本轮被强杀的运行标识，顺序稳定。
4. HardTimeout 可直接强制终止运行，进入 hard_timed_out 并立即挂上一笔清理任务，清理预算按策略独立给足，不占运行本身的配额。
5. 软超时后运行在宽限内正常收尾的，按正常完成结束，不再挂清理；宽限到期与正常完成落在同一刻时按先落地的终态收尾，不得两边都记。
6. 运行中或协作宽限内提交的结果被采纳；硬超时之后到达的结果一律丢弃并按计划累计，重复提交继续累计，迟到结果不得写进下游。
7. 清理是独立步骤：每次 Cleanup 耗一单位预算做一单位工作，没做完停在 pending_cleanup，已耗预算与剩余工作项可查。
8. 清理预算耗尽而工作仍未完成时返回 ErrCleanupBudgetExhausted，运行保持 pending_cleanup，不得把清理记成完成，也不得自动加大预算。
9. 清理完成后运行转 cleaned，再次调用 Cleanup 返回同一份已完成报告，不重复消耗预算；AwaitCleanup 对已清理运行返回完成态。
10. hard_timed_out 或 pending_cleanup 且清理未完成的运行阻塞同一计划的下一计划点，Cleanups 按运行标识列出未了结清理，顺序稳定。
11. ReleaseNext 人工放行下一计划点，只解除清理阻塞，不改变未完成清理的记录；没有未了结清理返回 ErrNoPendingCleanup，放行后新点带脏标记。
12. 快照导出状态、清理进度、丢弃计数与放行标记，恢复后阻塞关系与计数一致；坏快照返回 ErrBadSnapshot，查询返回副本。

硬约束：一是超时与清理的顺序，软超时先给固定宽限、宽限到期才强杀，迟到结果不得被采纳，清理必须有独立预算并单独推进；二是资源上限，预算用尽就停在待清理，不得无限占用执行资源，也不得靠重复清扫绕过预算；三是状态一致，超时、清理、放行与快照恢复在同一点更新，恢复前后的阻塞关系与丢弃计数逐项对得上。

最后交一份时间线处置表：每次超时发了什么信号、清理花了几单位预算、下一点何时放行、迟到结果丢了几条，四列逐行对得上；快照恢复前后的阻塞状态另起一列对照。go test ./... 的输出附在表后，实现只用标准库。

## 运行方式

```bash
go test ./...
```

也可在包目录执行 `go build ./...`、`go vet ./...`、`gofmt -l .` 做静态核对。
