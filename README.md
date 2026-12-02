# batch56-go-app-payment-08 / payment_refund_retry

模块路径：`gsb/batch56-go-app-payment-08`
包名：`task`
实现文件：`payment_refund_retry.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-payment-08` 导入实现）

## 题面

退款时间线摊在值班桌上：一笔退款第一次调用超时，系统当成失败立刻重试，渠道其实已经退成功，用户收到两笔；另一笔因为收款账户注销永久失败，却按可重试阶梯一直重试到深夜；还有同一尝试的两个回报，各自生成一条新尝试，次数统计直接翻倍。问题落在模块 `gsb/batch56-go-app-payment-08` 的文件 `payment_refund_retry.go`，包名 `task`，核心类型 `RefundRetryReconciler`，负责退款单、退款尝试、失败分类与渠道终态对账。

关键方法签名：
NewRefundRetryReconciler(maxAttempts int, backoff []int64) (*RefundRetryReconciler, error)
SubmitRefund(refundID, orderID, channel string, amount int64, at int64) (RefundOrder, error)
ReportOutcome(refundID, attemptID string, success bool, code string, at int64) (RefundAttempt, error)
ClassifyFailure(code string) (string, error)
QueryChannelResult(refundID, attemptID, terminal string, at int64) (RefundOrder, error)
ScheduleRetry(refundID, attemptID string, at int64) (RetryPlan, error)
CapAttempts(refundID string) (AttemptCap, error)
ManualTakeover(refundID, reason string) (RefundOrder, error)
ReconcileTerminal(refundID string) (ReconcileResult, error)
ListExhausted() []RefundOrder

需要落地的行为：
1. 建单：SubmitRefund 要求退款标识非空、金额为正，重复退款标识返回 ErrRefundExists；建单即生成第一个尝试，退款单为执行中，尝试序号从一递增。
2. 分类：ClassifyFailure 把渠道码分成可重试、永久失败、结果未知三组，未知渠道码返回 ErrUnknownChannelCode；分类结果同时记在尝试上。
3. 超时即未知：回报为超时时尝试转结果未知，退款单保持执行中；结果未知的尝试不得直接排重试，ScheduleRetry 返回 ErrUnknownResultMustQuery。
4. 未知先查：QueryChannelResult 记录渠道终态，成功则退款单转成功、尝试转已确认成功；此后任何重试返回 ErrRefundSettled。
5. 终态优先：渠道终态优先于本地重试记录，本地已排出的下一次尝试不得再执行；ReconcileTerminal 返回渠道终态与差异清单，逐条写明本地状态与渠道状态。
6. 可重试阶梯：只有可重试失败的尝试能排下一次；第 n 次重试的等待取固定阶梯第 n 档，档位按已生成尝试数取，不因人工干预跳档；新尝试序号严格递增，返回计划里带延迟与计划时刻。
7. 次数上限：尝试总数达到上限后不再生成新尝试，退款单转人工并记原因，ScheduleRetry 返回 ErrAttemptsExhausted；ListExhausted 列出这些退款单。
8. 永久失败：永久失败直接转人工，ScheduleRetry 返回 ErrManualRequired，不再消耗重试次数。
9. 金额约束：同一退款单跨渠道的尝试合计不得超过原单金额；部分退款失败后原单可退余额不在失败当刻恢复，必须等渠道终态确认后才回补。
10. 查询边界：渠道查询本身没有结论且尝试次数已经到上限时，不再发起新尝试，转人工并把该尝试留作未知待核。
11. 回报幂等：同一尝试的重复回报只更新该尝试，不生成新尝试；回报只按尝试标识归属，跨尝试的回报不互相覆盖；已确认成功或已确认失败的尝试收到不同结论返回 ErrAttemptSettled。
12. 人工接手：ManualTakeover 要求原因非空，把退款单转人工并停止后续重试；CapAttempts 返回已用次数、上限与是否耗尽，AttemptsOf 与 GetRefund 返回副本。

硬约束有两类：一是结果未知必须先查渠道终态，未查询不得发起新尝试，渠道终态压过本地记录并留下差异；二是重试次数与退避阶梯固定，超过上限一律转人工，同一尝试的重复回报不新增尝试。

复盘文档按退款单分节，每节列出尝试序号、渠道码、分类、计划时刻与最终状态，超时与永久失败各写一行原因，并注明该单最终停在成功、失败还是人工；`go test ./...` 的记录随文档归档。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
