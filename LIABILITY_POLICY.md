# 超时订单责任判定口径（一页版）

## 判定公式

```
原始延迟 Original   = max(0, 到达时刻 - 承诺时刻)
抵扣额   Deducted   = 已确认不可控窗口并集 ∩ [承诺, 到达) 的总时长，且 ≤ Original
有效延迟 Effective  = max(0, Original - Deducted)
责任归属 Carrier    = Effective > max(0, 容差)   （严格超过才记承运方）
```

## 关键规则

- **提前到达不算负延迟**：到达早于承诺时 Original 按 0 计，提前量不沉淀为抵扣额度。
- **只有确认的窗口才抵扣**：窗口先登记（`RegisterForceWindow`），经调度台确认（`ConfirmForce`）后才进入并集；未确认窗口只留档，不参与任何计算。
- **重叠只扣一次**：多个已确认窗口先按开始时刻排序合并（重叠或相接都合成一段），同一段时间绝不重复抵扣。
- **只认履约区间**：窗口与 `[承诺, 到达)` 之外的部分（承诺之前、到达之后）一律不计入抵扣。
- **关闭即定案**：`CloseAndJudge` 只判定一次，重复关闭返回 `ErrAlreadyClosed`；承诺或到达缺一项返回 `ErrIncompleteCase`，不落结论。关闭后迟到的到达记录只更新实际时刻，不重开判定。
- **一单一结论**：每个订单只有一条结算结论（`LiabilityOf` 返回的最新版本）。申诉（`OpenReview`）只生成待复核单，不动原判定；复核改判（`ResolveReview`）追加一个新版本，原版本保留在 `VerdictHistory` 可查但不参与结算，复核期间归属与抵扣额均不变。
- **并发串行**：同一订单的登记、确认、关闭、复核全部在同一把互斥锁下串行执行，并发关闭只会有一个成功，绝不出现两条责任结论。

## 错误语义

| 错误 | 触发场景 |
| --- | --- |
| `ErrUnknownOrder` | 订单号与本案例不符 |
| `ErrIncompleteCase` | 关闭时承诺或到达缺失 |
| `ErrAlreadyClosed` | 重复关闭 |
| `ErrInvalidWindow` | 窗口开始不早于结束 |
| `ErrWindowExists` | 窗口编号重复（原窗口不覆盖） |
| `ErrWindowNotFound` | 确认不存在的窗口 |
| `ErrNotClosed` | 未关闭就开复核 |
| `ErrReviewNotFound` / `ErrReviewExists` / `ErrReviewResolved` | 复核单不存在 / 编号重复 / 重复结案 |
