# 多币种账单的三段汇率快照

## 题面

周三下午的接口契约评审上，财务把同一笔跨境用量在三个系统里的金额并排投在屏幕上：用量系统按发生日汇率折出八百元，账单系统按账期锁定汇率折出九十六美元，退款系统又按退款当日汇率算了一遍，同一笔一百欧元的用量出现三个数字。评审纪要还记了两处：重算时把发生日汇率与账期汇率混着用，汇率缺失时随手取了相邻一天的值顶上。争议最后落在模块 gsb/batch56-go-app-billing-05 的 billing_fx_snapshot.go，核心类型 FxSnapshot 需要把发生日折算、账期锁定与退款回冲三段汇率分开管，任何重算都不能混用。

对外入口（非法输入返回对应错误码）：

func NewFxLedger(bookCurrency, billCurrency string) *FxSnapshot
func (l *FxSnapshot) PutRate(rate Rate) error
func (l *FxSnapshot) RecordUsage(id, period, date, from string, amount float64) error
func (l *FxSnapshot) ConvertAtUsageDate(id string) (float64, error)
func (l *FxSnapshot) LockPeriodRate(period string, rate Rate) error
func (l *FxSnapshot) ConvertToBillCurrency(id string) (float64, error)
func (l *FxSnapshot) ReverseRefund(id string, amount float64) (float64, error)
func (l *FxSnapshot) MarkPendingRate(id string) error
func (l *FxSnapshot) ResolvePending(id string) (float64, error)

辅助读取入口为 UsageState、RateOrigin、PendingCount、BillTotal，用量状态取值为 recorded、pending、converted、locked。

需要补齐的行为：

1. 汇率快照按日期、来源币种与目标币种录入，带来源名和版本号；同一键的低版本覆盖高版本必须拒绝，返回 ErrStageMismatch。
2. 用量按标识、账期、发生日、来源币种与金额记账，初始状态为 recorded，未折算前不参与账单合计；金额非正或标识重复返回错误。
3. 按发生日折算时只取发生日当天的汇率，把用量金额折成记账币种，状态转为 converted，并记住该段汇率的来源与版本。
4. 发生日汇率缺失时用量转入 pending 并返回 ErrRateMissing，不得借用前后任何一天的汇率顶替。
5. 待定价用量补价后重新折算，仍以原发生日为准，状态回到 converted；补价前重复解析继续返回 ErrRateMissing。
6. 账期锁定汇率只接受记账币种到账单币种的币对，币对不符返回 ErrStageMismatch；同一账期只能锁定一次，第二次锁定返回 ErrPeriodLocked。
7. 折账单币种必须在已折算且账期已锁定之后进行，状态转为 locked；用量尚未折算返回 ErrStageMismatch，账期尚未锁定返回 ErrRateMissing。
8. 三段汇率各自记录来源与版本，RateOrigin 按段读取，第一段取发生日汇率，第二段取账期锁定汇率，未发生的段返回 false。
9. 退款按原交易记录的发生日汇率回冲记账币种金额，后续新增或更新的汇率不得影响已折算金额。
10. 账期锁定汇率只作用于账单币种金额，不改变记账币种台账与已折算金额。
11. 退款跨账期时仍使用原交易汇率，锁定汇率不参与退款计算。
12. 待定价用量补价后沿用原发生日汇率，不采用补价当天的新汇率。

硬约束：汇率与金额各自带版本，重算必须整段一致，不允许混用发生日与账期汇率；账期锁定后只读，锁定汇率被后续更新覆盖视为错误；所有折算与锁定在同一临界区完成，并发折算不得看到半套来源版本，重复折算与重复锁定都要幂等。

交付 billing_fx_snapshot.go 的实现、一份三段汇率来源与版本如何核对的说明，以及本机跑通的测试输出。说明逐段列出取值来源、版本与锁定前后的读数，测试文件不得改动，第三方库一律不引入，成果只留在本地仓库。

## 模块与包

- 模块路径：gsb/batch56-go-app-billing-05
- 包名：task
- 实现文件：billing_fx_snapshot.go
- 测试目录：tests

## 运行方式

```bash
go test ./...
```
