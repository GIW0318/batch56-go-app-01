# batch56-go-app-payment-02 / payment_split_refund

模块路径：`gsb/batch56-go-app-payment-02`
包名：`task`
实现文件：`payment_split_refund.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-payment-02` 导入实现）

## 题面

客服把一笔支付的退款单和三行分账明细并排摊开：退款总额对得上，三行冲减额却一正一负，其中一行被退成了负数；已经结算给收款方的那一行还被直接扣减，收款方余额与账实不符；同一张退款单重跑一次，又生成了一组冲减行。财务在旁边补了一句，上周有一笔退款关闭后占用没有释放，后续可退额莫名少了一截。问题落在模块 `gsb/batch56-go-app-payment-02` 的文件 `payment_split_refund.go`，包名 `task`，核心类型 `SplitRefundAllocator`，负责分账计划登记、退款占用、按行比例冲减、结算态追偿与快照重建。

关键方法签名：
NewSplitRefundAllocator() *SplitRefundAllocator
RegisterSplitPlan(paymentID string, lines []SplitLine) (SplitPlan, error)
RequestRefund(refundID, paymentID string, amount int64) (Refund, error)
QueryRefundable(paymentID string) (int64, error)
QueryLineRefundable(paymentID string, lineSeq int) (int64, error)
AllocateReversal(refundID string) ([]Reversal, error)
SettleLine(paymentID string, lineSeq int) (SplitLine, error)
IssueRecovery(refundID string) ([]RecoveryOrder, error)
CompleteRefund(refundID string) (Refund, error)
CloseRefund(refundID string) (Refund, error)
RebuildFromSnapshot(snapshot SplitSnapshot) error
PlanAt(paymentID string) (SplitPlan, bool)
RefundAt(refundID string) (Refund, bool)

需要落地的行为：
1. 登记分账计划要求支付单标识非空、至少一行、行序号为正且不重复、收款方非空、金额为正，违反返回 ErrInvalidPlan；同一支付单重复登记返回 ErrPlanExists。
2. QueryRefundable 返回支付单可退总额，等于各行剩余可退额之和减去尚未分摊的退款占用；QueryLineRefundable 返回单行剩余可退额，未知行返回 ErrLineNotFound；未知支付单返回 ErrPlanNotFound。
3. RequestRefund 要求退款标识唯一、金额为正，标识重复返回 ErrRefundExists，金额非正返回 ErrInvalidAmount，超过当前可退额返回 ErrRefundExceeds；受理后状态为 reserved，占用从可退额中扣除。
4. AllocateReversal 按各行剩余可退额占比分摊退款金额，单行分摊额不超过该行剩余可退额，各行分摊额之和严格等于退款金额；整除不尽的余数按分账行序号从小到大，每行补一个最小货币单位直到补完，同一输入重复计算得到同一组冲减额。
5. 分摊后未结算行直接减少可退额，已结算行不减少原分账行已退额，只把该行份额登记为待追偿；SettleLine 标记已结算，重复标记返回 ErrLineAlreadySettled。
6. IssueRecovery 为已结算行生成引用原分账行的追偿单，金额等于该行分摊份额；同一退款单与同一分账行最多生成一张追偿单，重复调用返回同一组结果。
7. 同一退款单重复执行 AllocateReversal 幂等：不重复扣减、不重复生成冲减行，返回首次结果；已关闭的退款单再分摊返回 ErrRefundClosed。
8. CloseRefund 关闭尚未分摊的退款并释放全部占用；已分摊的退款关闭后不再释放金额；重复关闭返回 ErrRefundClosed；CompleteRefund 只在已分摊后允许，未分摊返回 ErrRefundNotAllocated。
9. RebuildFromSnapshot 用分账快照重建某支付单的各行可退余额，快照行须满足金额为正、已退与已追偿非负且合计不超原额，不合法返回 ErrInvalidSnapshot；重建后该支付单的旧退款记录不再可查，可退额按快照重算。
10. 退款单状态按 reserved、allocated、completed、closed 推进，非法跃迁返回对应错误；RefundAt 与 PlanAt 只读返回当前记录。
11. 并发受理同一支付单的多笔退款时不得超额占用：可用额只够几笔就只成功几笔，其余返回 ErrRefundExceeds，事后可退额不为负。

硬约束有四类：各行分摊额之和等于退款金额且单行不超剩余可退额；余数按分账行序号固定补足、重复计算一致；已结算行只走追偿、不冲减原分账行已退额；同一退款单与分账行的冲减关系唯一、重复执行幂等。第 4、5、6、7 条按上述口径处理。

交回三行等额、退款金额除不尽的一组冲减明细，标出余数落在哪几行，再用一张表说明已结算行如何转成追偿。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
