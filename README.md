# batch56-go-app-billing-02

## 题面

月初对账，财务在客户投诉里看到同一笔延迟上报的流量被补扣了两次，另一家客户因为一次补扣金额超过当月账单而被财务叫停；还有一位已经付清上期账单的客户，又被开出一张新应收单。客服一天之内收到三张互相矛盾的补扣解释，补扣金额一多，销售就拿着原账单来问是不是把已经出账的金额重新算了一遍。请在模块 `gsb/batch56-go-app-billing-02` 的文件 `billing_late_charge_installment.go` 里补齐包 `task` 的核心类型 `LateChargeInstallment`，关账后的迟到用量只生成补扣单，原账单金额保持只读。

关键方法签名：

NewLateChargeBook(cfg LateChargeConfig) *LateChargeBook
RegisterBill(bill Bill) error
SubmitLateUsage(usage LateUsage) (LateCharge, error)
FingerprintUsage(usage LateUsage) string
CapForPeriod(billID string) (int64, error)
SplitInstallments(chargeID string) ([]Installment, error)
ConfirmCharge(chargeID string, at time.Time) (LateCharge, error)
IssueCreditNote(chargeID string, at time.Time) (CreditNote, error)
ExpirePending(now time.Time) ([]string, error)
ChargeOf(chargeID string) (LateCharge, bool)
ChargesForBill(billID string) []LateCharge
Receivables(accountID string) []Receivable

需要落地的行为：

1. 登记账单要求标识、客户、账期、含税金额齐全且金额非负；重复登记返回 ErrBillExists，非法输入返回 ErrInvalidBill。
2. 迟到用量必须关联已登记账单，计量键、计量版本、起止时刻与数量单价缺一不可；不合法返回 ErrInvalidUsage。
3. 计量指纹由计量键、计量版本与计量区间共同确定，同一用量重复提交指纹相同，不同计量键或版本的指纹不同。
4. 同一指纹只允许生成一笔补扣；再次提交返回首笔补扣并标 Duplicate，不新增第二笔，也不重复计入应收。
5. 单账期补扣按原账单含税金额与配置比例封顶，CapForPeriod 返回该账单本期的补扣上限；比例不在零到一之间返回 ErrInvalidConfig。
6. 补扣金额未超上限时生成单期分期；超过上限时本期只入上限金额，超出部分自动拆到后续连续账期，各期金额合计等于补扣总额。
7. 补扣单初始为待确认，未确认前不计入应收；确认后才生成应收条目，重复确认返回 ErrChargeState 且应收不增加。
8. 原账单金额只读：提交迟到用量、确认补扣与开红字都不得改写已出账金额与付款状态；每笔补扣都要能回指原账单账期与计量指纹。
9. 客户已付款时走红字调整而不是新应收；红字金额等于本笔补扣金额，红字不占用后续封顶额度。
10. 同一指纹的用量若在原账期已部分计费，只补差额；差额为零时不生成补扣单。
11. 待确认补扣超过配置的滞留时长后作废，ExpirePending 返回本次作废的单号；已确认补扣不受影响，作废单不能再确认。
12. 客户中途销户时，拆到后续账期的未入账部分一次性结清，不因销户豁免；快照保存账单、补扣、指纹与分期，恢复后重复提交仍只认一笔。

硬约束：原账单金额只读，一个计量指纹最多补扣一次；单账期补扣按原账单含税金额比例封顶，超出封顶部分拆到后续账期，各期合计守恒；确认与开红字在同一临界区完成，同一补扣并发确认只能生成一份应收。补扣封顶按含税金额计算，红字调整不占封顶额度，销户结清不改变已入账分期。

交付源码、同一指纹重复提交前后的补扣清单，以及一张超额补扣的分期明细，标注每期是否计入应收。

## 运行方式

```bash
cd batch56-go-app-billing-02
go test ./...
```

模块路径为 `gsb/batch56-go-app-billing-02`，包名为 `task`，实现文件为 `billing_late_charge_installment.go`。
