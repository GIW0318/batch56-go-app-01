# batch56-go-app-scheduler-06 / scheduling_pause_horizon

模块路径：`gsb/batch56-go-app-scheduler-06`
包名：`task`
实现文件：`scheduling_pause_horizon.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-scheduler-06` 导入实现）

## 题面

值班室的复盘白板上，某天凌晨的暂停区间和计划点被并排贴了出来：软暂停那四十分钟里计划点照常生成，恢复后却有四个点始终没跑，值班同学以为是采集丢了，翻遍日志才发现它们一直躺在积压里；另一次硬暂停结束后，系统反过来把整段空洞补了一遍，下游报表凭空多出两批数据，财务当天就找上门；还有一次暂停把正在执行的作业一起取消，结算步骤留下半截副作用，重跑时又撞上重复记账。问题落在模块 `gsb/batch56-go-app-scheduler-06` 的文件 `scheduling_pause_horizon.go`，包名 `task`，核心类型 `SchedulingPauseHorizon`，负责暂停会话、计划点物化、空洞登记、在飞运行与恢复补跑。

关键方法签名：
NewSchedulingPauseHorizon(retryBudget, burstCap int) (*SchedulingPauseHorizon, error)
PauseSoft(at int64) (PauseSession, error)
PauseHard(at int64) (PauseSession, error)
Resume(at int64) (ResumeReport, error)
Materialize(now int64, due []PlanPoint) (MaterializeReport, error)
ClaimNext(at int64) (PlanPoint, error)
RecordFailure(jobID string) (int, error)
RetryRemaining(jobID string) int
FailuresOf(jobID string) int
StartRun(runID, jobID string, at int64) error
FinishRun(runID string, failed bool) error
Holes() []Hole
InFlight() []RunRef
Snapshot() ([]byte, error)
Restore(data []byte) error

需要落地的行为：
1. 构造要求重试预算与恢复突发上限都为正，否则返回 ErrInvalidHorizonConfig；初始模式为 running，即 PauseNone。
2. 软暂停继续物化：Materialize 把到期计划点按名义时刻排入积压，但 ClaimNext 一律返回 ErrPaused，积压不因暂停而清空，Backlog 能看到这些点。
3. 硬暂停停止物化，只为每个到期点登记空洞；软暂停切到硬暂停时，之前已物化但未领取的点按同一口径处理，保留在积压或转成空洞，不得静默丢失。
4. 恢复只补软暂停留下的积压；硬暂停登记的空洞永远不进入补跑队列，Resume 报告里的积压数与空洞数必须与后台列表一致。
5. 补跑按名义时刻从旧到新，同一时刻按作业标识稳定排序，不按登记顺序或作业标识整体重排。
6. 每个恢复周期有突发上限：额度用尽后 ClaimNext 返回 ErrBurstExhausted，剩余积压顺延到下一周期，下一周期仍从最旧的剩余点继续，不丢弃也不越限。
7. 两种暂停都不取消在飞运行，InFlight 在暂停前后与恢复后都保留原运行，运行标识与开始时刻不变；硬暂停期间在飞运行失败只计失败与重试，不登记为空洞。
8. 恢复不重置重试预算与失败计数：暂停前后 FailuresOf 与 RetryRemaining 保持同一数值，暂停期间发生的失败也照常计入，RecordFailure 达到预算返回 ErrRetryExhausted 且不再累加。
9. 物化的名义时刻必须严格前进，早于或等于已物化时刻返回 ErrNominalOutOfOrder；晚于当前 tick 的点返回 ErrFuturePoint，整批不落，已排队内容不受影响。
10. 快照与恢复覆盖模式、积压、空洞、在飞运行、失败计数、重试用量与恢复周期剩余额度；恢复后继续领取仍受同一突发上限约束，不重新发放额度。

两条硬约束贯穿本题：一是补跑范围只由暂停类型决定，软暂停的点必须补、硬暂停的空洞必须永不补，在飞运行在暂停与恢复中都不许被取消；二是重试预算、失败计数与恢复周期额度必须跨暂停与重启保持，快照恢复后不得重新开始计数。

把暂停区间、物化点、空洞与补跑队列四列画在同一张时间线上，标出每个恢复周期用掉多少突发额度；跑测记录附在时间线右侧。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
