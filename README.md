# batch56-go-app-dispatch-08

- 模块路径：`gsb/batch56-go-app-dispatch-08`
- 包名：`task`
- 实现文件：`dispatch_delay_liability.go`
- 测试目录：`tests/test_dispatch_delay_liability_test.go`

## 题面

季度复盘会上，运营把同一批超时订单的截图排成一列：司机说堵在高架，客户说全程没人通知，责任栏空着，财务按全额扣了承运方。再翻明细，同一段堵车被两个不可控事件各抵了一次，承诺时间之前的那半小时也被算进了抵扣，最终同一条路线的三张单子给出了三种归属；复盘表末尾还有一行备注，说同一名司机在三条线上都被扣了全责，申诉入口却只有一个。请在 gsb/batch56-go-app-dispatch-08 的 dispatch_delay_liability.go 中实现 DelayLiability，让承诺、到达与不可控窗口三者算出一份能复核的责任结论。

需要落实的公开入口：NewDelayCase(orderID string, tolerance time.Duration) *DelayLiability；RecordPromise(orderID string, at time.Time) error；RecordArrival(orderID string, at time.Time) error；RegisterForceWindow(orderID, windowID string, start, end time.Time) error；ConfirmForce(orderID, windowID string) error；CloseAndJudge(orderID string) (Verdict, error)；OpenReview(orderID, reviewID, reason string) error；ResolveReview(orderID, reviewID string, carrier bool) (Verdict, error)；UnionWindows(orderID string) ([]Window, error)；LiabilityOf(orderID string) (Verdict, bool)。

行为要求：

1. 承诺与到达都记录后，DelayOf 返回两者之差；到达早于承诺按零延迟处理，不产生负的延迟，也不把提前到达算成抵扣额度。
2. 承诺或到达缺一项时，关闭判定返回 ErrIncompleteCase，不产生责任结论，也不改动已记录的时刻。
3. 责任只在关闭时判定一次，重复关闭返回 ErrAlreadyClosed，原结论保持不变。
4. 用扣除不可控时间后的有效延迟与容差比较：严格超过容差记承运方责任，未超过记免责，有效延迟最小为零，容差为负时按零处理。
5. 未确认的不可控窗口不参与任何抵扣，只在登记表中保留，确认后才进入并集。
6. 已确认窗口只抵扣与承诺到到达这段履约区间重叠的部分，承诺之前与到达之后的部分都不计入。
7. 多个重叠的已确认窗口按并集抵扣，同一段时间只扣一次，抵扣总额不超过原始延迟。
8. UnionWindows 返回已确认窗口的并集，按开始时刻升序，重叠或相接的区间合成一段，未确认窗口不出现。
9. 登记窗口要求开始早于结束，否则返回 ErrInvalidWindow；编号重复返回 ErrWindowExists，原窗口不被覆盖，也不自动合并。
10. 确认不存在的窗口返回 ErrWindowNotFound；重复确认保持幂等，不改变并集。
11. 司机申诉只生成待复核单，原责任判定保持不变，复核单可按编号查询，状态为待复核，复核单本身不改变任何抵扣额；同一订单可以开多张复核单，编号不重复。
12. 订单关闭后到达的迟到记录只更新实际时刻，不重开责任判定；复核改判生成新的责任版本，原判定保留可查但不参与结算，复核期间原判定的责任归属与抵扣额都不变。

硬约束：只有已登记且经调度台确认的窗口才可抵扣；重叠窗口取并集，不重复抵扣；责任在订单关闭时一次性判定，关闭后不再产生第二种归属；同一订单的登记、确认、关闭与复核在并发下必须串行，不能出现两条责任结论。

验收时在模块目录执行 go test ./...，15 个用例须全部通过且测试不动；并发关闭、窗口并集、复核版本各补一个自查场景，确认为每个订单只落一条结算结论。交付实现、跑测记录和一页以内的责任判定口径。

## 运行

在模块目录执行：

```bash
go test ./...
```
