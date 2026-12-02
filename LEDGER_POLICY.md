# 手续费台账记账口径说明（FeeRoundingLedger）

适用文件：`payment_fee_rounding.go`，包 `task`。所有金额均为上游折算后的最小货币单位整数，台账内不做任何小数位换算。

## 1. 费率登记与版本

- 费率单位为万分之一（BPS），合法区间 `[0, 10000]`；渠道、商户为空或费率越界返回 `ErrInvalidRule`。
- 同一渠道+商户重复登记只递增版本号，当前版本被新版本整体替换；已记账支付持有的版本号与费率值在记账时钉死，任何后续登记、停用都不回溯、不重算。
- 未登记解析返回 `ErrRuleNotFound`；停用后解析返回 `ErrRuleInactive`。停用只影响之后的解析与新记账，不影响已快照的支付。

## 2. 手续费计算（固定四舍五入）

- 公式：`fee = floor(amount * rateBPS / 10000 + 0.5)`，即最小货币单位上的 half-up；金额非正返回 `ErrInvalidPayment`。
- 示例：10000 × 1.00% = 100；100 × 1.25% = 1（1.25 四舍五入）；3 × 50% = 2。
- 记账时一次算定：`Net = Amount - Fee`，台账只保留这一条记录。

## 3. 幂等记账

- 同一 `paymentID` 重复记账直接返回首次 `FeeRecord`，不二次扣手续费、不新增台账行，`PaymentCount()` 不变。
- 记账与费率快照在同一把写锁内原子完成：快照版本、费率值与记录同时落账，中间不存在可被费率变更插入的窗口。

## 4. 分账守恒

- 顺序固定：先扣手续费，再对净额 `Net` 按权重分配。
- 各行净额一律向下取整：`share_i = floor(net * weight_i / Σweight)`，禁止先四舍五入再补差。
- 除不尽的余数 `net - Σshare_i`（>0 时）单列为账户名 `ledger` 的一行，余数为 0 则不生成该行；因此恒有 `Σ分账净额 = 净额`、`净额 + 手续费 = 支付金额`。
- 权重为空、全为零、含负数或净额非正，返回 `ErrInvalidSplit`。

## 5. 退费判定

- 未记账支付退款返回 `ErrPaymentNotFound`；退款金额超过支付金额返回 `ErrRefundTooLarge`，且记录保持原状。
- 同一支付只允许退一次：成功退款后状态置 `refunded`，再次退款（含部分金额）返回 `ErrAlreadyRefunded`，不产生第二条退款记录。
- 渠道未登记政策：手续费一律不退，`RefundResult.Reason` 注明原因。
- 全额退款：仅当政策 `FullRefundReturnsFee=true` 才退原手续费，否则不退。
- 部分退款：仅当政策 `PartialRefundReturnsFee=true` 时按比例 `halfUp(fee * refundAmount / amount)` 退，并以原手续费为上限；累计（本实现为单次退款模型）不得超过原手续费。
- 所有判定基于记账时钉住的费率版本与支付所属渠道的当前政策，不使用现行费率重算。

## 6. 查询口径

- `ExplainRounding`：返回支付金额、手续费、快照版本号与固定规则名 `half-up`，与记账结果一致。
- `ListByPayment`：返回手续费、净额、已退本金 `Refunded`、已退手续费 `FeeRefunded` 与状态（`booked` / `refunded`）。

## 7. 跑测记录

```
$ gofmt -l .            # 无输出
$ go vet ./...          # 通过
$ go build ./...        # 通过
$ go test ./... -count=1
ok  gsb/batch56-go-app-payment-10/tests   15/15 PASS
$ go test ./... -count=1 -race
ok  gsb/batch56-go-app-payment-10/tests   PASS
```

另以临时程序（仓库外，未入库）验证：同一支付重复记账 3 次后 `PaymentCount()=1` 且返回首次记录；费率升版后历史手续费与版本不变；全额退款后再发起两次退款均返回 `ErrAlreadyRefunded`，记录条数仍为 1，已退本金/手续费不被重复累加。
