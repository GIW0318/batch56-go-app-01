# batch56-go-app-billing-09

## 题面

季度成本分摊会上，财务把三个项目的分摊表和成本池总额并排一放，合计少了三分钱；另一个项目月中关停，下个月的份额没人接，表格里直接空出一行。财务要求这批表能逐分对上，项目关闭也不能靠人工补行。请把共享成本的分摊与舍入口径落成可复算的实现，位置在 gsb/batch56-go-app-billing-09 的 billing_cost_allocation.go，类型 CostAllocation，包名 task。

需要提供的入口：NewCostPool(poolID, period string, totalCents int64) (*CostAllocation, error)、AddProject(projectID string, usageUnits int64) error、WeightByUsage() (map[string]int64, error)、Allocate() ([]ProjectShare, error)、ApplyRoundingAdjustment(shares []ProjectShare) ([]ProjectShare, error)、CloseProject(projectID, fromPeriod string) error、ReallocateRemaining(period string) ([]ProjectShare, error)、LockPeriodRule(period, ruleVersion string) error；另外提供 Shares() []ProjectShare、RuleVersion(period string) string、Seal() error、Sealed(period string) bool、State() string、Total() int64。

行为要求：
1. 建池时总额必须为正，否则返回 ErrInvalidPool；池标识与账期在建池时固定，账期按年月给出，两者都不得为空，之后的分摊只针对该账期。
2. 加项目按当期计量用量登记权重，用量必须为正否则返回 ErrInvalidUsage；同一项目重复加入返回 ErrDuplicateProject，补录的用量只影响尚未分摊的账期。
3. WeightByUsage 返回各项目当期用量权重，权重只来自当期计量，不按历史用量或加入顺序推算。
4. Allocate 按权重比例把总额拆成各项目份额，先取整数分，不允许先四舍五入再汇总；并入分币差后，各项目份额合计必须精确等于成本池总额。
5. 分币差统一并入权重最大的项目，并在结果里单列一行舍入调整行：项目标识固定为 ROUNDING_ADJUSTMENT、IsRoundingAdjustment 为真，金额等于本次分币差，只作审计记录；分币差为零时也保留该行。ApplyRoundingAdjustment 对传入的份额套用同一规则，差额并入权重最大的项目并补一行调整记录。
6. 权重相同时按项目标识的字典序稳定选择承担差额的项目，不按加入顺序决定。
7. 同一账期只允许分摊一次，重复调用返回 ErrAlreadyAllocated；已分摊账期只读，Shares 返回的份额不得再被改写。
8. CloseProject 登记项目从指定账期起关闭；关闭当月的份额仍按整月权重参与分摊，关闭次月起才把该项目份额按剩余项目权重重分摊。
9. ReallocateRemaining 只重分摊指定账期，已分摊月份不回改；关闭项目不参与该账期份额，剩余项目份额合计仍等于成本池总额，关闭项目在历史账期留下的份额记录也不受影响。
10. LockPeriodRule 把规则版本绑定到账期，同一账期换版本返回 ErrRuleLocked；换版只影响新账期，已有账期沿用原版本。
11. Seal 要求先完成分摊否则返回 ErrNotAllocated，封存后该账期不可再分摊或重分摊，重复封存返回 ErrPeriodSealed；封存动作不删除任何份额，只把账期置为不可变，也不因总额或规则变化重算。

硬约束：合计守恒是硬边界，任何一次分摊或因项目关闭触发的重分摊，各项目份额合计都必须精确等于成本池总额，合计对不上时整次分摊作废，不允许带着差额出表；已分摊与已封存账期只读，重跑和重复提交不得改写既有金额；同一账期只允许一次成功分摊，多个请求并发分摊时只能有一个生效。

验收口径：go test ./... 的 15 条检查全部通过；测试不得修改、不得跳过、不得按样例金额写死。项目关闭后的下一账期重分摊请单独演算留档，交付实现与跑测记录，只在本地改动。

## 运行方式

在任务包目录执行：

```bash
go build ./...
go vet ./...
go test ./... -count=1
go test ./... -count=1 -v
```

模块路径 `gsb/batch56-go-app-billing-09`，包名 `task`，源文件 `billing_cost_allocation.go`。
