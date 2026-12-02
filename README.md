# batch56-go-app-payment-10 / payment_fee_rounding

模块路径：`gsb/batch56-go-app-payment-10`
包名：`task`
实现文件：`payment_fee_rounding.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-payment-10` 导入实现）

## 题面

<!-- prompt:start -->
月结封账后的复核会上，审计把四张单子并排摊开：一笔支付在前一天和当天各算了一次手续费，两次金额差了一分；多行分账各自取整之后，净额之和加手续费比支付额少了一分，谁都不认这一分；还有一笔全额退款，渠道政策写明不退手续费，系统却把手续费一起退了；同一笔支付的退款记录又出现了两条。问题落在模块 `gsb/batch56-go-app-payment-10` 的文件 `payment_fee_rounding.go`，包名 `task`，核心类型 `FeeRoundingLedger`，负责费率版本、最小货币单位取整、分账余数与退费判定。

关键入口：
`NewFeeLedger() *FeeRoundingLedger`
`SetFeeRule(channel, merchant string, rateBPS int64) (FeeRule, error)`
`ResolveFeeRule(channel, merchant string) (FeeRule, error)`
`DeactivateRule(channel, merchant string) error`
`ComputeFee(amount, rateBPS int64) (int64, error)`
`BookFee(paymentID, channel, merchant string, amount int64) (FeeRecord, error)`
`SnapshotRule(paymentID string) (FeeRule, error)`
`AllocateRemainder(net int64, weights []int64) ([]SplitLine, error)`
`SplitPayment(paymentID string, weights []int64) ([]SplitLine, error)`
`RefundFee(paymentID string, refundAmount int64) (RefundResult, error)`
`SetChannelPolicy(channel string, policy RefundPolicy) error`
`ExplainRounding(paymentID string) (RoundingExplanation, error)`
`ListByPayment(paymentID string) (FeeRecord, error)`
`PaymentCount() int`

需要落地的行为：

1. 费率按渠道与商户登记，单位是万分之一，允许 0 到 10000；渠道或商户为空、费率越界返回 ErrInvalidRule，重复登记只递增版本，不改写历史记录。
2. 解析费率返回当前版本；未登记返回 ErrRuleNotFound，已停用返回 ErrRuleInactive；停用只影响之后的解析，支付成功与手续费记账之间发生的停用按已快照版本继续。
3. 手续费一律以最小货币单位整数计算，规则固定为四舍五入；金额非正返回 ErrInvalidPayment，费率越界返回 ErrInvalidRule；金额由上游折算成最小单位，零位小数币种不再做小数位换算。
4. 支付成功记账时钉住当时的费率版本与费率值，之后的费率变更不回溯、不重算已有的手续费。
5. 同一支付号重复记账按幂等处理，返回首次记录，手续费不重复扣减，台账里只保留一条记录。
6. 分账先扣手续费再按净额分配，各行净额向下取整，除不尽的余数归记账方，作为单独一行列出，账户名为 ledger。
7. 分账各行净额之和必须等于净额，净额加手续费必须等于支付金额；权重为空、全为零、出现负数或净额非正返回 ErrInvalidSplit。
8. 退款按原费率版本与渠道退费政策判定：政策未登记时手续费不退；只有政策允许时全额退款才退手续费，并在结果里给出原因。
9. 同一支付只允许退一次，重复退款返回 ErrAlreadyRefunded；退款金额超过支付金额返回 ErrRefundTooLarge，未记账的支付返回 ErrPaymentNotFound。
10. 部分退款在政策允许时按退款比例退手续费，多笔部分退款的分摊顺序由实现自定，但累计退费不得超过原手续费。
11. ExplainRounding 返回支付金额、手续费、费率版本与舍入规则名，与记账结果一致；未知支付返回 ErrPaymentNotFound。
12. ListByPayment 返回该支付的手续费、净额、已退金额、退费金额与退费状态；未记账的支付返回 ErrPaymentNotFound。

硬约束有两类：一是费率快照与记账必须原子，记账之后任何费率变更都不得改写已有记录；二是分账守恒是硬约束，净额之和加手续费必须等于支付金额，余数必须单列而不是被悄悄丢掉。第 4、7 条按上述口径处理，不得在分账时对各行先四舍五入再补差，也不得用当前费率重算历史手续费。

验收：`go test ./...` 的 15 条用例全绿，测试不得改动、不得跳过；再用临时程序对同一支付重复记账与重复退款各跑一遍，确认记录条数不变。交付实现、跑测记录与一页记账口径说明。
<!-- prompt:end -->

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
