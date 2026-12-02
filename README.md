# batch56-go-app-billing-04

## 题面

一笔退还让整张阶梯账单从头重算，上半月已经结算过的档位也被翻出来重新计价，客户看到的应退金额比实际多出一大截；另一笔部分退款按用量行数平均摊，金额最大的那条用量行反而少冲，分摊结果与原始计费对不上。两笔退款单被客服主管推到财务面前，谁也说不清应退多少。更麻烦的是，原账单在退款后直接被改写，下一版账单里既找不到调整行，也说不出差额从哪来。财务重新按关账快照复算，发现两笔退款的回冲口径根本不同：一笔用当前价、一笔用快照价；重算范围也没有边界，已结算的档位被重新打开，未结算的档位反而漏算。问题落在模块 gsb/batch56-go-app-billing-04 的 billing_refund_tier_recalc.go，类型 RefundTierRecalc，需要按原计费快照回冲，并只重算尚未结算的档位段。

接口：NewReversalBook() *RefundTierRecalc；OpenBill(billID string, version int) error；AddUsageLine(billID, lineID string, units int, amountCents int64) error；CloseBill(billID string) (Bill, error)；SubmitRefund(billID, refundID string, units int, amountCents int64) (Refund, error)；AllocateByLine(refundID string) (map[string]int64, error)；RecalcOpenTiers(billID string) (int64, error)；FreezeSettledTiers(billID string, tiers []int) error；PostAdjustment(billID string) (Adjustment, error)；LinkBillVersion(adjustmentID string, version int) error；AuditDelta(billID string) (int64, error)；Snapshot() ([]byte, error)；Restore([]byte) error。

1. 阶梯按共享累计用量分段：前 100 单位每单位 100 分，100 到 500 单位每单位 80 分，500 以上每单位 60 分；分段金额只由累计用量与该段单价决定。
2. 账单关账后生成计费快照，退款一律按该快照的用量行金额与档位单价回冲，退款受理之后的调价不参与计价。
3. 部分退款按原用量行金额比例分摊，不按行数平均；某一行的退款金额不得超过该行原金额。
4. 分摊产生分币差时，把余额统一补给原金额最大的行；差额只补一次，重复分摊返回同一结果，不二次扣减。
5. 退款使共享累计用量下降、原账期档位下移时，只重算尚未结算的档位段，已结算段保持原金额。
6. 已结算档位段不回溯：即使档位下移后该段单价高于新档，也保留结算时的金额，不生成冲销。
7. 重算差额独立成调整行，不改写原账单金额；调整行必须绑定原账单版本，版本不符时拒绝绑定。
8. 全额退款时，未结算档位段的差额合计等于这些段落的原金额合计，调整行金额与差额一致。
9. 未关账的账单不得受理退款；退款金额或退款用量超过剩余可退部分时拒绝，剩余额度按累计已退金额与累计已退用量分别计算，不互相抵扣。
10. 同一账单的重算可以重复触发，第二次及以后差额为零；重复分摊不改变已登记的分摊结果。
11. 原账单仍显示原金额，调整行只在下一版账单出现，不在原单上直接改写金额或档位。
12. 快照往返后账单版本、退款分摊、已绑定调整行与审计差额保持一致，恢复后继续退款不重复扣减。

硬约束：回冲只认原计费快照，已结算段不回溯；差额单列并绑定原版本，不改写原单；同一退款重复分摊与同一账单重复重算都必须幂等；快照恢复后账单、分摊与调整行一致，审计差额可以逐笔复核。

收尾时交付 billing_refund_tier_recalc.go，在模块根目录执行 go test ./...，15 条用例全过且测试文件不动、不跳；随交付附上未结算段与分币差的处理说明。

## 运行

模块路径 `gsb/batch56-go-app-billing-04`，包名 `task`。在模块根目录执行：

```bash
go build ./...
go vet ./...
go test ./... -count=1
```

测试文件位于 `tests/test_billing_refund_tier_recalc_test.go`。
