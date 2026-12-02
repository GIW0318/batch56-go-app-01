# 滞纳金封顶与豁免口径说明（一页版）

适用模块：`gsb/batch56-go-app-billing-08`，实现 `billing_late_fee_cap.go`（包 `task`，类型 `LateFeeCap`）。金额单位均为分（int64），日期一律取传入时刻的日历日（归一为 UTC 零点），与时刻/时区无关。

## 计算公式

```
日费           dailyRate                         （分/自然日）
封顶 Cap       = round_half_up( principal × capRatio )   （principal 为账单含税金额）
当日入账 add   = 0，若该自然日已记账 / 落在任一争议区间内 / 比例非法
               = min(dailyRate, Cap − accrued)，否则      （封顶夹断，允许最后一日只记零头）
累计毛额 G     = Σ 各日实际入账 add               （只增不减，豁免不冲减 G）
未收余额 R     = G − paid − waived               （恒 ≥ 0；paid 为已收，waived 为累计豁免）
本次豁免 W     = Σ_d min( day.charged − day.waived, 剩余 R )
               仅遍历“已实际入账且日 d ∈ 争议区间并集”的日期，按日期升序逐日分配
勾稽关系       G = paid + waived + R
```

## 封顶口径

- 封顶基数固定为账单含税金额 `principal`，不随付款、豁免、争议变化；`capRatio` 必须 `> 0 且 ≤ 1`（`NaN`/`+Inf` 同样拒绝），非法比例下 `CapAtRatio`/`AccrueDaily` 返回 `ErrInvalidCapRatio`。
- 封顶额按四舍五入到分（`math.Round`，正数即四舍五入），如 `999 × 0.2 = 199.8 → 200`、`1000 × 0.001 = 1 → 1`。
- 累计到达 Cap 后不再增长：新日期入账为 0，重复调用同日只返回当前累计；支付与豁免都不放开封顶。
- 并发下“读累计→算夹断额→写台账”在同一把 `mutex` 临界区内完成，`G` 永不越过 Cap。

## 争议停计口径

- 争议区间为半开 `[受理日, 裁定日)`：受理日计入、裁定日不计入；同日受理又裁定是空区间（零天争议）。
- 区间内的自然日不新增滞纳金；受理前（或争议开立前）已计入的天数原样保留，不因争议事后退回。
- 裁定日起恢复累计，恢复当日按正常规则计费并受同一 Cap 约束，不补算争议期间任何天数。
- `PauseAccrual` 是纯查询：只判断指定争议区间是否覆盖该日，不改金额、不推进状态。
- 同一账单多笔申诉按区间并集处理：重叠与首尾相接（`end == next.start`）合并为一段，按 Start 升序输出；未裁定争议输出 `End` 零值的开放段。并集只影响滞纳金，不改本金、不改到期日。
- `CloseBillingPeriod` 仅记录关账时刻，与争议状态解耦：关账不打断停计、不提前结束开放争议。

## 豁免口径

- 豁免对象仅限“已实际计入（`day.charged > 0`）且落在争议并集内”的日期；未记账日期、停计零额日期不产生豁免。开放区间只遍历有限的已记账日台账，不会无限枚举。
- 每个自然日有独立 `waived` 台账，同一分钱只免一次；重叠申诉合并后同一日期只进入一次豁免池。重复调用 `WaiveDisputedDays` 在无剩余候选或余额头额为 0 时返回 0；若之后新增了覆盖已计日的争议，再次调用只免新覆盖部分。
- 豁免总额受未收余额 `R = G − paid − waived` 约束：按日期升序逐日分配，头额耗尽即止（如 `G=100, paid=70` 时并集池 40 只免 30）。
- 已收部分不返还：`Pay` 只增 `paid`，豁免绝不改小 `paid` 或 `G`；超额支付按当时未收余额记账（`paid ≤ G`），`amount ≤ 0` 返回 `ErrInvalidAmount`。
- 豁免只增 `waived`：`G` 毛累计不下降，本金与到期日无任何写路径。

## 错误语义

| 错误 | 触发场景 |
| --- | --- |
| `ErrUnknownBill` | 方法传入的 billID 与 `NewLateFeeBook` 绑定的账单不一致 |
| `ErrUnknownDispute` | `PauseAccrual`/`ResolveDispute` 引用不存在的争议编号 |
| `ErrDisputeResolved` | 对已裁定争议再次 `ResolveDispute` |
| `ErrDisputeAlreadyOpen` | 同一 disputeID 重复 `OpenDispute` |
| `ErrInvalidAmount` | `Pay` 金额为零或负数 |
| `ErrInvalidCapRatio` | 封顶比例不在 `(0,1]`（含 NaN/Inf） |

## 验证

- 官方套件 `tests/test_billing_late_fee_cap_test.go` 15 个用例零改动全绿；根包 `billing_late_fee_cap_selfcheck_test.go` 4 个自查用例覆盖并发原子封顶、重复豁免三场景勾稽、跨五争议并集对账与关账不打断争议。
- `go test ./... -count=1`、`go test ./... -race -count=1 -v`、`go test ./... -race -count=20` 均通过；边界复算程序见 `artifacts/selfcheck/edge-cases-output.txt`，自查记录见 `artifacts/selfcheck/01..03-*.md`。
