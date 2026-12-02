# batch56-go-app-billing-03 / billing_prepaid_credit_line

模块路径：`gsb/batch56-go-app-billing-03`
包名：`task`
实现文件：`billing_prepaid_credit_line.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-billing-03` 导入实现）

## 题面

月度对账会上，财务把预付费账户的流水和客服工单并排摊开：一位客户余额刚见底就被停机，可账户里还有一整笔没用过的信用额度；另一位客户停机后充了值，三项服务恢复的先后却和欠费时间对不上，最早欠费的那项反而最后才通；还有一笔跨月账单，信用垫付的未还部分被并进了用量阶梯。问题落在模块 gsb/batch56-go-app-billing-03 的 billing_prepaid_credit_line.go，包名 task，类型 PrepaidCreditLine，负责预占估算、按实际结算、信用垫付、双结算点停机与按欠费顺序恢复。关键入口保持以下签名：

NewPrepaidAccount(accountID string, balance, creditLimit int64, billingPeriod int) (*PrepaidCreditLine, error)
ReserveEstimate(serviceID string, amount int64) (Reservation, error)
SettleActual(reservationID string, actual int64) (Settlement, error)
DrawCredit(amount int64) (CreditAdvance, error)
CheckStop(settlementPoint int) (StopDecision, error)
StopService(reason string) error
TopUp(amount int64) (TopUpResult, error)
RestoreInOrder() ([]RestoreOrder, error)
Balance() int64
CreditAvailable() int64
State() string
Snapshot() AccountSnapshot

需要修好的行为：
1. 开户只接受非空账户号、非负余额、非负信用额度与正数账期；开户后状态为正常，余额与可用信用分别可查。
2. 预占按估算金额先扣余额，余额不足再动用信用额度；预占记录服务、估算金额与持有状态，余额与可用信用同步减少。余额与信用都不足时预占仍然成立，只扣可用部分，缺口留到结算时处理。
3. 服务号为空或金额非正时预占直接拒绝；已停机的账户不接受新的预占。
4. 结算按实际金额多退少补：先释放预占，再从余额、信用依次扣实际金额，估算高于实际的部分记为退款，实际高于估算的部分继续从余额与信用补扣。
5. 实际金额超过余额与信用之和时，能扣多少扣多少，缺口记为对应服务的欠费项，账户进入欠费观察；欠费项按产生顺序编号。未知预占、重复结算与负数实际金额都返回明确错误，不得改动账户余额与欠费。
6. 动用信用必须在余额为零时进行，单笔与累计都不得超过信用上限；信用垫付记录账期与未还状态，余额未耗尽时申请信用直接拒绝。
7. 停机检查按结算点推进：只有余额与可用信用同时为零且仍有未清欠费，才记为不足；只有相邻两个结算点连续不足才给出应停机结论，间隔一个点或资金恢复都重新计数，重复或倒退的结算点报错。
8. 未取得应停机结论时调用停机返回不允许；停机后重复停机报错，停机期间的请求只返回拒绝结果，不进入排队。
9. 充值先冲抵最早产生的欠费，全部欠费清完后账户进入恢复中；恢复按欠费产生的先后顺序返回服务，不按服务编号或金额排序，恢复完成后回到正常。
10. 快照保存余额、已用信用、账期、结算点、欠费与预占，恢复时校验状态与金额；导出的欠费切片被调用方修改不得影响账户，损坏快照不得覆盖原状态。

硬约束：预占与结算分离，结算只能引用已存在的预占，结算完成后该预占不可再次使用，任何失败都不得留下半扣状态；信用垫付有上限和单账期期限，跨账期未还部分在账期关闭时单独列示，不并入用量阶梯，也不产生账期内利息；同一账户的多次充值按到账顺序冲抵最早欠费，恢复后不补做停机期间被拒绝的请求。

测试全绿后，用一段话交代停机判定落在第几个结算点、充值后按哪个字段决定恢复次序；实现保持在 billing_prepaid_credit_line.go，不动 tests。

## 运行方式

在模块目录执行：

```bash
go test ./...
```
