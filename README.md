# batch56-go-app-billing-06 / billing_allowance_overage_split

模块路径：`gsb/batch56-go-app-billing-06`
包名：`task`
实现文件：`billing_allowance_overage_split.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-billing-06` 导入实现）

## 题面

月末对账时，财务把同一账户的两张账单并排摊开：十一月还剩一大截套餐额度没用完，十二月第一笔用量却已经按超额计了价；另一张单子里，客户在账期中途升级套餐，系统直接按整月补了一大块额度，还把升级前已经计过的超额金额抵掉了一截。价目表在月中切换过一次版本，整月超额又被统一按新价重算。客服按老口径解释了两遍，客户仍不认可，要求逐笔给出计价依据。问题落在模块 gsb/batch56-go-app-billing-06 的 billing_allowance_overage_split.go，包名 task，类型 AllowanceOverageSplit。

公开入口：
NewAllowanceBook() *AllowanceOverageSplit
OpenMonthlyPool(accountID, period string, gift, paid int64) error
ConsumeAllowance(accountID, period string, units int64, at time.Time) (ConsumptionResult, error)
PriceOverage(accountID, period string, units int64, at time.Time) (int64, error)
SetPriceVersion(versionID string, effectiveAt time.Time, unitPrice int64) error
UpgradeProrate(accountID, period string, additionalPaid int64, at time.Time) (int64, error)
DowngradeNextPeriod(accountID, fromPeriod, toPeriod string, nextPaid int64) error
ExpireUnused(accountID, period string) (int64, error)
RemainingBySource(accountID, period string) (int64, int64, error)
OverageTotal(accountID, period string) (int64, error)
Pool(accountID, period string) (MonthlyPool, bool)

要修好的行为：
1. 开月池时账期按 YYYY-MM 校验，赠送与付费额度都不许为负，同账户同账期重复开池返回 ErrPoolExists，两个来源分开记账。
2. 每笔用量先扣赠送再扣付费，两段分别累计；返回本笔扣池数量、超额数量、超额金额与所用价目版本。
3. 超额按使用时刻生效的价目版本计价，取生效时刻不晚于用量时刻的最近一版；同一账期跨版本产生的超额各自保留当时价，不按账期末价整单重算。
4. 月池额度只在当月有效，未用不结转；新账期必须重新开池，开池后只含本期登记的额度；跨月补录的用量按发生时刻所属账期处理，不得挤进当前月池。
5. 升级在账期中途按剩余自然日占当月天数的比例折算新增付费额度，剩余自然日含当日，结果向下取整；折算只增加新池，不补回此前已作废的额度。
6. 升级前已经发生的超额不因升级追溯抵扣，超额累计在升级前后保持不变。
7. 降级登记写明目标账期与目标付费额度，目标账期开池时按登记额度生效；当期仍按原套餐池扣减，不提前收紧也不返还。
8. 月末作废把未用的赠送与付费额度一次性清零并关闭池，返回作废总量；重复作废返回零，不重复扣减。
9. 按来源查余额分别返回赠送与付费的剩余量，已关闭的池返回零，账期不存在返回 ErrPoolNotFound；PriceOverage 只按给定时刻返回报价，不改变池余量与超额累计。
10. 单笔用量必须落在所属账期内，时间越界返回 ErrPeriodMismatch；未知账户或账期同样返回 ErrPoolNotFound，账期格式非法返回 ErrInvalidPeriod。
11. 并发扣减同一月池时额度不能被超卖，池内部分按实际剩余分配，超出部分只记超额，任何路径都不得出现负余额。
12. 价目版本标识唯一，重复登记返回 ErrPriceVersionExists，单价为非负整数。

硬约束：扣减与超额计价必须在同一临界区内完成，并发下赠送与付费两段都不能透支；月池额度是硬上限且当月作废，不允许跨月结余；先赠送后付费的扣减顺序不能颠倒；价目版本切换只影响切换之后的用量，不回头改写已经入账的金额。

把跨月与升级两种账期情形各跑一遍并留下记录，再写清月池、超额与价目版本三者的口径；账期归属和价目选择都由公开入口完成。

## 运行方式

```bash
go test ./...
```

也可在包目录执行 `go build ./...`、`go vet ./...`、`gofmt -l .` 做静态核对。
