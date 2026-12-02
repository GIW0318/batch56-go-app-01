# batch56-go-app-payment-06 / payment_split_rule_snapshot

模块路径：`gsb/batch56-go-app-payment-06`
包名：`task`
实现文件：`payment_split_rule_snapshot.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-payment-06` 导入实现）

## 题面

计费评审会摊着三张表：规则版本、分账计划、调整单。一笔已结算支付在规则改版后被重跑成新比例，到账金额跟着变；另一笔支付因回调重试生成两份计划，两个收款方各收一笔；还有一张调整单重算全量，已结算行二次入账。问题落在模块 `gsb/batch56-go-app-payment-06` 的文件 `payment_split_rule_snapshot.go`，包名 `task`，核心类型 `SplitRuleSnapshotter`，负责规则版本发布、支付成功时钉住比例、唯一分账计划与差额调整。

关键方法签名：
NewSplitRuleSnapshotter(opts SnapshotterOptions) (*SplitRuleSnapshotter, error)
DefineRuleVersion(version string, ratios []PayeeRatio) (RuleVersion, error)
PublishRuleVersion(version string) (RuleVersion, error)
FreezeRule(version string) (RuleVersion, error)
ListRuleVersions() []RuleVersion
PinAtCapture(paymentID string, amount int64) (Pin, error)
PinOf(paymentID string) (Pin, bool)
BuildSplitPlan(paymentID string) (SplitPlan, error)
SettlePlan(paymentID string) (SplitPlan, error)
RequestAdjustment(paymentID, newVersion string) (Adjustment, error)
ApplyDelta(adjustmentID string) (Adjustment, error)
RejectAdjustment(adjustmentID string) (Adjustment, error)
CompareVersions(planID, newVersion string) ([]LineDelta, error)
ExplainPlan(paymentID string) (PlanExplanation, error)
ListAdjustments(paymentID string) []Adjustment

需要落地的行为：
1. 建快照器要求收款方上限在一到二十之间，否则 ErrInvalidOptions；比例用万分数，收款方不得为空或重复、比例为正、合计等于一万，超上限返回 ErrTooManyPayees，其余返回 ErrInvalidRatios。
2. DefineRuleVersion 要求版本标识非空，新版本为草稿态；重复定义返回 ErrRuleVersionExists，空标识返回 ErrInvalidVersion；ListRuleVersions 按定义顺序返回。
3. PublishRuleVersion 把草稿转已发布并停用上一份已发布版本；重复发布当前版本返回 ErrRuleAlreadyPublished，未知版本返回 ErrRuleVersionNotFound；已停用版本可重发布形成回滚，只影响之后支付。
4. FreezeRule 只接受已发布版本，停用后不接新支付；非已发布版本返回 ErrRuleState，未知版本返回 ErrRuleVersionNotFound。
5. PinAtCapture 无已发布版本返回 ErrNoActiveRule，空支付号返回 ErrInvalidPayment，金额非正返回 ErrInvalidAmount；钉住记录复制当时版本与比例，后续改动不动副本。
6. 同一支付重复钉住返回原记录，金额版本不覆盖；钉住与规则发布撞在同一时刻时必须在同一把锁内定序，同一支付的两次钉住只能落在同一版本。
7. BuildSplitPlan 只对已钉住支付生成计划，未钉住返回 ErrPaymentNotPinned；按钉住比例把金额拆成逐收款方行，尾差计入第一个收款方，各行合计等于支付金额；ExplainPlan 返回计划引用的版本。
8. 同一支付只允许一份计划：重复生成返回原计划与原行，行数不翻倍；SettlePlan 转已结算，重复结算保持原状，无计划返回 ErrPlanNotFound。
9. 支付成功后发布新版本，原计划版本、比例与金额不变；结算后的计划同样不改写，新版本只作用于之后成功的支付。
10. RequestAdjustment 要求支付已有计划，新版本存在且已发布；同版本返回 ErrNoAdjustmentNeeded，未知版本返回 ErrRuleVersionNotFound，未发布返回 ErrRuleNotPublished，已有待审调整单返回 ErrAdjustmentPending；调整单记下原计划、新旧版本与差额。
11. CompareVersions 按收款方给出旧额、新额与差额，逐行差额等于新减旧且合计等于新总额减原总额；ApplyDelta 只应用调整单里的差额，原计划已结算行保持原样，重复应用或驳回已应用调整单返回 ErrAdjustmentState，未知调整单返回 ErrAdjustmentNotFound；原计划部分结算时，已结算行只登记追偿或冲减，不重算全量。
12. 同一支付的钉住、生成、结算与调整串行，并发生成只能得到一份计划，并发钉住只能得到一份记录；不同支付互不阻塞。

硬约束有三类：一是支付成功时钉住的版本与比例不可被后续发布、回滚或停用改写；二是同一支付同一版本的计划唯一，重复生成幂等、收款行不翻倍；三是调整单只补逐行差额，差额之和等于新计划减原计划，已结算行不被重写。停用版本不接新支付，已钉住计划不受影响；第 6、11 条按此口径处理。

复核时把已结算支付的原计划、调整单与发布时点摊一页，逐行核对差额；在模块目录跑通 go test ./...，并附版本钉住与调整对照。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
