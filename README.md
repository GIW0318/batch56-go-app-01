# batch56-go-app-scheduler-01 / scheduling_missed_occurrence

模块路径：`gsb/batch56-go-app-scheduler-01`
包名：`task`
实现文件：`scheduling_missed_occurrence.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-scheduler-01` 导入实现）

## 题面

运行手册的恢复页摊在凌晨的交接桌上：调度服务因机房切换停了四十分钟，恢复后报表组说补跑了整晚的计划点，执行队列被压到第二天中午，另一组却说停摆期间该补的点一个都没跑，缺口在报表里留了一整天。同一条计划号在两个页面上还出现了名义时刻相同、状态却不同的两条记录，事后没人能解释哪些点补过、哪些点被放弃。问题落在模块 `gsb/batch56-go-app-scheduler-01` 的文件 `scheduling_missed_occurrence.go`，包名 `task`，核心类型 `SchedulingMissedOccurrence`，负责计划点身份、补偿窗口、坍缩策略与补偿车道。

需要落地的公开入口：

NewSchedulingMissedOccurrence(compensationWindow time.Duration, compensationLimit, normalLimit int) *SchedulingMissedOccurrence
RegisterSchedule(s Schedule) error
MarkDowntime(scheduleID string, from, to time.Time) error
Recover(scheduleID string, now time.Time) (RecoveryResult, error)
Materialize(scheduleID string, nominal time.Time) (Occurrence, error)
SkipOccurrence(scheduleID string, nominal time.Time, reason string) error
Collapse(scheduleID string, enabled bool) error
Occurrences(scheduleID string) []Occurrence
CompensationBatch(batchID string) (CompensationBatch, error)
ReserveCompensation(batchID string) (int, error)
ReleaseCompensation(batchID string) error
ReserveNormal(scheduleID string) (int, error)
Snapshot() ([]byte, error) 与 Restore([]byte) error

行为要求：

1. 计划点身份由计划号与名义时刻共同确定，名义时刻必须落在计划网格上，同一组合只保留一条记录。
2. 注册计划要求计划号非空、重复间隔为正；同一计划号再次登记返回错误，已登记的定义不被覆盖。
3. 停摆区间要求起点早于终点，同一计划可以分段登记多次；恢复只处理尚未落账的名义点。
4. 恢复时只物化名义时刻落在补偿窗口内的点，窗口外的点登记为跳过并写明原因，跳过记录不得丢失。
5. 开启坍缩策略后，窗口内只物化最后一个点，其余点保留名义时刻并记为跳过，原因与窗口外跳过可区分；最后一个点无论距停摆结束多久都照常补跑。
6. 物化与跳过都按计划号加名义时刻幂等；已跳过的点再物化要报错，已物化的点再跳过也要报错。
7. 补偿批次有独立并发上限，额度用尽只拒绝新的补偿占用；正常计划点走另一条车道，补偿占满不影响正常点执行。
8. 补偿批次可按批次号查询，返回批次内的物化点与上限；批次号不存在要报错。
9. 计划点列表按名义时刻升序返回，包含已物化、已跳过以及后续被领取、完成的点。
10. 快照要保住计划定义、停摆区间、点位状态、坍缩开关与车道占用，恢复后继续补跑不产生重复点。
11. 名义时刻恰好落在补偿窗口起点时仍按窗口内处理，补跑范围是闭区间。
12. 停摆期间同一计划号送来的新定义不生效，恢复仍按首次登记的定义解释名义时刻。

硬约束有两类：一是物化、跳过与批次登记必须同点完成，任何一步失败不得留下半条记录，补偿批次内的点与计划点列表读到的状态一致；二是补偿车道与正常车道的并发额度彼此独立，补偿占满不能冻结正常计划点，快照恢复后额度、占用与点位状态要一起还原。第 11、12 条按上述口径处理，不得用无限补跑或改写历史点位来替代。

验收只看本题：恢复页上要能逐条列出补跑点、窗口外跳过点与坍缩跳过点，并说明补偿批次号与车道额度；跑 `go test ./...` 时 15 条用例全过，测试不改、不跳过；另附一页恢复范围说明，写清闭区间边界与同号定义变更的处理。

## 运行方式

```bash
go build ./...
go vet ./...
go test ./... -count=1
```
