# batch56-go-app-payment-07 / payment_timeout_close

模块路径：`gsb/batch56-go-app-payment-07`
包名：`task`
实现文件：`payment_timeout_close.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-payment-07` 导入实现）

## 题面

值班复盘的时间线从二十三点五十九分开始：支付单到期，系统按点关单，渠道十分钟后才回成功，用户被扣了款订单却是关闭状态；同一晚另一单在关单之后还能发起补单，生成第二笔支付；还有一单查询超时被当成失败，宽限一次都没用上就关掉了。三条线并排看，问题不在渠道，而在关单没有把查询结论、宽限和版本竞争串起来。问题落在模块 `gsb/batch56-go-app-payment-07` 的文件 `payment_timeout_close.go`，包名 `task`，核心类型 `TimeoutCloseScheduler`，负责到期关单、渠道查询、宽限顺延、补单与迟到成功的挂账。

关键方法签名：
NewTimeoutCloseScheduler(graceMillis int64, maxSupplements int) (*TimeoutCloseScheduler, error)
OpenOrder(orderID, businessOrder string, amount int64) (PaymentOrder, error)
ScheduleDeadline(orderID string, deadline int64) (CloseTask, error)
SweepExpired(now int64) []string
QueryChannel(orderID, verdict string) (PaymentOrder, error)
EnterGrace(orderID string) (PaymentOrder, error)
CloseIfUnpaid(orderID string, expectedVersion int) (PaymentOrder, error)
CancelClose(orderID string) (PaymentOrder, error)
ConfirmSuccess(orderID string, expectedVersion int) (PaymentOrder, error)
ConfirmLateSuccess(orderID, notifyID string) (RefundEntry, error)
ReopenForSupplement(orderID, requestID string) (PaymentAttempt, error)
ExplainClose(orderID string) (CloseExplanation, error)

需要落地的行为：
1. 建调度器要求宽限时长为正、补单上限不为负，否则返回 ErrInvalidConfig。
2. 开单要求单号与业务单号非空、金额为正；重复开单返回 ErrOrderExists，非法入参返回 ErrInvalidOrder。
3. 排期接受正的截止时刻并返回关单任务，宽限时刻等于截止加宽限时长；未排期或排期被清空的单子不参与扫描。
4. 扫描只挑截止时刻不晚于入参且仍待支付的单子，把它们转入查询中并返回单号；未到期的不动。
5. 渠道查询结论分三态：受理成功转已支付并记录结论，不受理记录结论但仍停在查询中，查询超时转入宽限待定。
6. 宽限只在查询超时后开放一次；进入后标记已用，再次进入返回 ErrGraceExhausted；扫描时刻超过宽限时刻时从宽限态转宽限耗尽。
7. 关单前置：没有不受理结论、也没有宽限耗尽时，关单返回 ErrQueryRequired；两种情况都允许关单，理由分别为 not-accepted 与 grace-exhausted。
8. 关单与支付成功都按期望版本比较，版本不符返回 ErrVersionConflict；同一单只允许一个终态，已支付的关单返回 ErrOrderPaid，已关单的成功确认返回 ErrOrderClosed。
9. 撤销关单只对查询中的单子生效，撤销后回到待支付并清空结论；已关单返回 ErrOrderClosed，没有待撤销的关单返回 ErrNoClosePending。
10. 关单后的成功通知只生成挂账退款记录，支付单保持已关单；同一通知标识重复投递只保留一条记录；未关单的单子返回 ErrOrderNotClosed。
11. 补单只在关单前开放，复用原业务单号并生成新的尝试序号；同一请求标识重复调用返回同一次尝试，超过上限返回 ErrSupplementLimit，关单后返回 ErrOrderClosed。
12. 关单解释返回关单理由、当前版本与终态标记；已支付返回 ErrOrderPaid，未关单返回 ErrOrderNotClosed。

硬约束有四类：关单前必须有一次渠道查询结论或宽限耗尽；关单与支付成功的状态写入要比较版本后原子完成，并发下只有一个终态成功；关单后的成功通知只进挂账、不复活支付单；补单有次数上限且按请求标识幂等。

连续两次查询超时后宽限用尽的单子，不再接受人工延长，只能按宽限耗尽的理由关单；关单后到达的成功通知，即使业务侧已取消订单，也先落挂账退款记录，取消流程留给后续核销；补单与原尝试在同一渠道同一秒到达时的去重键，以请求标识为准，不以时间为准。

复核时把一单从到期、扫描、查询、宽限到关单或支付的时刻与版本号排成时间线，每一步旁标决定依据，另附一单迟到成功转挂账的对照；`go test ./...` 的输出贴在时间线后面。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
