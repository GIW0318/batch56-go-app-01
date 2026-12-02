# batch56-go-app-billing-08

- 模块路径：`gsb/batch56-go-app-billing-08`
- 包名：`task`
- 实现文件：`billing_late_fee_cap.go`
- 测试目录：`tests/test_billing_late_fee_cap_test.go`

## 题面

月结复核时，财务在同一张欠费账单上看到三个不同的滞纳金数字：客户说申诉期间金额天天在涨，客服手工抹掉了一截，复核表上的本金也跟着少了两百。再往下追，同一笔争议被两次申诉各算了一遍，已经收进账的滞纳金在豁免时又被退了一次，账单、争议与付款三本账各自为政，谁也说不清哪一天该算、哪一天不该算。请在 gsb/batch56-go-app-billing-08 的 billing_late_fee_cap.go 中实现 LateFeeCap，把按日累计、比例封顶、争议停计与区间豁免算成一套可复算的账。

需要落实的公开入口：NewLateFeeBook(billID string, principal, dailyRate int64, capRatio float64) *LateFeeCap；AccrueDaily(billID string, day time.Time) (int64, error)；CapAtRatio(billID string) (int64, error)；OpenDispute(billID, disputeID string, at time.Time) error；PauseAccrual(billID, disputeID string, day time.Time) (bool, error)；ResolveDispute(billID, disputeID string, at time.Time) error；WaiveDisputedDays(billID string) (int64, error)；DisputeUnion(billID string) ([]DisputeRange, error)；Pay(billID string, amount int64) error；CloseBillingPeriod(billID string, at time.Time) error。

行为要求：

1. 滞纳金按自然日累计，每个日期只计一次，同一天重复调用不重复加钱；日期以传入的 day 为准，只取日期部分。
2. 封顶额等于账单金额乘以比例并四舍五入到分，累计到达封顶后不再增长，之后每日累计只返回封顶值；比例必须大于零且不超过一。
3. 争议从受理日开始，到裁定日为止，受理日计入、裁定日不计入；同一天受理又裁定视为零天争议。
4. 落在争议期内的日期不新增滞纳金，争议受理前已经计过的天数原样保留，不因争议后退回。
5. 裁定后从裁定日恢复累计，恢复后的累计仍受封顶约束，恢复当天也不会补算争议期间的天数。
6. PauseAccrual 只回答某一天是否因该争议停计，不修改任何金额，也不推进争议状态。
7. 豁免只针对已实际计入、且落在争议区间并集内的天数，同一笔钱只豁免一次，未计入的日期不产生豁免额。
8. 豁免金额不超过未收余额，已收部分不返还，本金不因豁免而减少，账单到期日也不因豁免改变。
9. 同一账单的多次申诉按区间并集处理，重叠天数不重复豁免，首尾相接的区间同样合并。
10. DisputeUnion 返回按开始时刻升序的合并区间，重叠或首尾相接的区间合成一段，未裁定的争议以开放区间表示。
11. 未知争议编号的暂停查询与裁定返回 ErrUnknownDispute；已裁定的争议再次裁定返回 ErrDisputeResolved。
12. 支付只改变已收金额，不改变累计额，也不放开已经到达的封顶；支付金额必须为正，超额支付按未收余额记账，负数支付返回 ErrInvalidAmount。

硬约束：封顶一律按账单含税金额计算；豁免后已累计金额不下降，只停止新增；账期关闭与争议期重叠时，账期关闭不打断争议期的停计，也不提前结束争议；并集只影响滞纳金，不改变本金与到期日；累计、支付与豁免在并发下必须原子，累计总额不得越过封顶，豁免不得把已收金额改小。

整改完成后，模块目录下的 go test ./... 应回到 15 个用例全绿、测试文件零改动；并发累计、重复豁免与跨争议区间的对账各留一份自查记录。请交付实现、跑测输出，外加一页以内的封顶与豁免口径说明。

## 运行

在模块目录执行：

```bash
go test ./...
```
