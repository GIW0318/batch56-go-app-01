# batch56-go-app-scheduler-02

## 题面

值班交接记录把上周三那次回写失败按时刻排开：十四点零二分第一次超时，四十秒后重试，间隔越拉越长；排到第六次时已经越过工单承诺的十五点整，退避却把截止一起往后推，十五点二十还在排队。另一页记着相反的情况：某个任务成功一次之后，总尝试次数被清零，同一批单据又从头重跑，前面的失败次数在报表上凭空消失。值班组要求把止损线讲清楚：一条链还能试几次、什么时候必须停、停下来算哪一类结果。改动落在 gsb/batch56-go-app-scheduler-02 的 scheduling_retry_budget.go，类型 SchedulingRetryBudget，包名 task。

需要提供的入口：NewSchedulingRetryBudget(spec RetryBudgetSpec) (*SchedulingRetryBudget, error)、PlanAttempt(now int64) (Attempt, error)、RecordFailure(now int64, class string) (FailureResult, error)、RecordSuccess(class string) error、NextDelay(consecutive int) int64、CanRetry(now int64) bool、Exhaust(now int64, reason string) error、Cancel(now int64) error、BudgetState() string、Attempts() []Attempt、TotalAttempts() int、FailedCount() int、ExhaustedCount() int、ContinuousFailures(class string) int、ExhaustedReason() string、Deadline() int64、Snapshot() ([]byte, error)、Restore(data []byte) error。

行为要求：
1. 建预算时接受次数上限、绝对截止、基础退避与退避上限四项；任一非正或退避上限小于基础退避返回 ErrInvalidBudgetSpec。
2. PlanAttempt 在当前时刻排入下一次尝试，序号从 1 起递增；上一条尝试尚未结算时再排返回 ErrAttemptInFlight，排入不成功不占次数。
3. 是否停止由次数上限与绝对截止共同决定，先到者生效：已排满上限或当前时刻不早于截止，一律返回 ErrBudgetExhausted，并登记一条预算耗尽，理由记 attempts 或 deadline。
4. 预算耗尽后不再排队，耗尽登记不属于失败：FailedCount 只数结算为失败的尝试，ExhaustedCount 单独计耗尽条数，TotalAttempts 不因登记耗尽而增加；耗尽后不接受人工追加，分类连续计数保持原值。
5. NextDelay 按同一类别的连续失败次数逐次翻倍，从基础退避起算，到退避上限为止；同一输入必须给出同一间隔，不引入抖动。
6. RecordFailure 结算在途尝试为失败，返回该类别的连续次数、本次间隔、下一次最早时刻与能否重试；没有在途尝试时返回 ErrNoActiveAttempt。
7. RecordSuccess 把在途尝试结算为成功，只把该类别的连续失败计数清零；总尝试次数与历史失败条数都不回退。
8. 连续失败按错误类别分别维护，类别之间各记各的；成功清零也只作用在传入类别上，其他类别不受影响。
9. 退避算出的下一次时刻如果已经越过绝对截止，按截止收口，不再排下一次尝试；退避只推迟下一次尝试，不改动截止。
10. 同一类别连续失败中间夹了一次其他类别的失败，该类的连续计数视为中断，从 1 重新累计；报表按类别读取。
11. 已取消的实例不再接受任何尝试：Cancel 之后 PlanAttempt 返回 ErrBudgetCancelled，RecordFailure 同样返回 ErrBudgetCancelled，CanRetry 为假。
12. Snapshot 导出预算状态、尝试登记、分类连续计数与耗尽理由，Restore 在新建的同规格实例上恢复后，剩余次数、截止与分类计数与导出时一致，紧接着排入的尝试序号继续递增。

硬约束：PlanAttempt、RecordFailure、Cancel 会被多条调度通道并发调用，次数判定与尝试登记必须在同一临界区完成，不能有两个通道同时排到上限之外，也不能把耗尽登记成两条；快照与恢复要描述同一点上的预算，恢复后已登记的尝试不能重复计数；退避上限与次数上限都是硬顶，任何路径都不得越过。

验收：go test ./... 跑完 15 条检查全部通过，测试文件不得改动、不得跳过、不得按固定输入写死返回值；预算耗尽与取消的先后、快照恢复后剩余次数请自行验证，交付实现、跑测输出与一页预算口径说明，改动只留在本目录。

## 运行方式

在任务包目录执行：

```bash
go build ./...
go vet ./...
go test ./... -count=1
go test ./... -count=1 -v
```

模块路径 `gsb/batch56-go-app-scheduler-02`，包名 `task`，源文件 `scheduling_retry_budget.go`。
