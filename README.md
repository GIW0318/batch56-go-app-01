# batch56-go-app-workflow-03

- 模块路径：`gsb/batch56-go-app-workflow-03`
- 包名：`task`
- 实现文件：`workflow_timeout_arbiter.go`
- 测试目录：`tests/test_workflow_timeout_arbiter_test.go`

## 题面

周五十六点五十九分，一条付款审批同时被系统判了超时通过，又被主管点了同意，两个结果前后脚写进单据，财务第二天看到同一笔款有两条终态。客服把两天的工单摊开，同一个审批编号下面既有系统自动通过的时刻，也有主管点同意的操作记录，谁也说不清哪条算数。往下追还有一串问题：带合规阻断的单子被自动通过了；计时按自然时间走，周末两天也算进了时限；周一上线的新策略把在途单据的超时口径也改了。

请在 gsb/batch56-go-app-workflow-03 的 workflow_timeout_arbiter.go 中实现 WorkflowTimeoutArbiter，把超时动作与人工决定收到同一个裁决点，终态只写一次。

需要落实的公开入口：NewWorkflowTimeoutArbiter() *WorkflowTimeoutArbiter；AddHoliday(day time.Time)；SetPolicy(p Policy) error；CreateInstance(id string, amount int64, blockers []string, at time.Time) (Instance, error)；Tick(id string, at time.Time) (Instance, error)；CheckBlockers(id string) ([]string, error)；AutoPass(id string, at time.Time) (Resolution, error)；AutoReject(id string, at time.Time) (Resolution, error)；Escalate(id string, at time.Time) (Resolution, error)；ResolveRace(id string, humanDecision string, at time.Time) (Resolution, error)；ExplainOutcome(id string) (Outcome, error)；GetInstance(id string) (Instance, error)。

行为要求：

1. 策略按版本登记，版本号必须严格递增；时限或动作非法、版本不递增都拒绝，未配置策略时不能建单。
2. 建单时冻结当前策略版本；之后登记的新版本只影响新单据，不改在途单据的超时口径。
3. Tick 按工作日历累计分钟数：周末与登记的节假日不计，节假日按日期登记、当天整天不计，部分工作日按实际落在工作日内的分钟计。
4. 累计分钟达到冻结策略的时限后单据标记为超时待决；继续 Tick 只增加累计，不重复触发。
5. 存在金额阻断或合规阻断时不能自动通过，只能转人工升级；金额阻断按冻结策略的金额上限判定。
6. 自动通过、自动驳回与转人工升级都要先满足时限已到，前两者还要求动作与冻结策略一致，否则返回 ErrActionNotAllowed。
7. 自动通过、自动驳回、转人工升级与人工决定共用一个裁决点，先到者写终态；已写终态的单据再次裁决返回 ErrAlreadyResolved，不出现既写结果又报错的中间态。
8. 人工决定先到则超时动作作废；超时先到则人工决定记为迟到，返回迟到标记且不改变终态，也不追加第二条终态。
9. 人工决定只接受 approve 与 reject，其他取值返回 ErrInvalidDecision。
10. ExplainOutcome 说明终态、终态来源与冻结的策略版本；来源只区分 timeout 与 human。
11. 阻断标记在超时前一刻解除时，本轮仍按转人工处理，不回头补自动通过。
12. 时间只能前进，Tick 传入早于上次的时刻返回 ErrTimeWentBackwards；并发 Tick 与人工裁决同时发生时终态仍只有一条。

硬约束一：终态唯一与并发。任何时刻允许多个裁决请求同时到达，但终态只写一次，后到者只能得到迟到或已裁决结果，不得出现两条终态或终态为空。

硬约束二：日历与版本冻结。计时只认工作日历，策略版本随单据冻结，新配置不得反向影响在途单据，在途单据也不得回读新配置的时限。

跑测输出、实现、半页的终态裁决与日历计时说明，三样一起给出，再附一条同刻竞争的时间线。

交付前把 tests 目录的 15 个检查跑成全绿，测试文件不许改动；同刻竞争与跨周末计时各自演算一遍。

## 运行

在模块目录执行：

```bash
go test ./...
```
