# batch56-go-app-workflow-06 / workflow_branch_snapshotter

模块路径：`gsb/batch56-go-app-workflow-06`
包名：`task`
实现文件：`workflow_branch_snapshotter.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-workflow-06` 导入实现）

## 题面

财务共享中心收到一张报销单：提交时金额是八千，按规则进了总经理审批；半小时后提交人把金额改成八百，页面上的审批分支却仍停在总经理，谁也不敢往下点。同一天还有两张单子，一张因为同时命中两条规则被随手丢进了默认分支，审批人名单上出现两个部门；另一张在换分支时把原单的审批记录直接改掉，事后审计找不到旧版本，也说不清当时用的是哪一版规则；共享中心把三张单子并排放在复核台上，一致意见是分支一旦落定，页面与审批记录必须对得上。问题落在模块 `gsb/batch56-go-app-workflow-06` 的文件 `workflow_branch_snapshotter.go`，包名 `task`，核心类型 `WorkflowBranchSnapshotter`，负责条件求值、分支冻结、输入摘要、显式换分支与快照封存。

关键方法签名：
NewWorkflowBranchSnapshotter() *WorkflowBranchSnapshotter
RegisterBranch(id, name string, level int) error
RegisterCondition(c BranchCondition) error
ListCandidates(version int, form FormData) ([]string, error)
EvaluateBranch(instanceID string, form FormData, version int) (Evaluation, error)
FreezeBranch(instanceID string, at int64) (FrozenBranch, error)
Submit(instanceID string, form FormData, version int, at int64) (SubmitResult, error)
GetFrozen(instanceID string) (FrozenBranch, error)
AmendForm(instanceID string, form FormData) (FrozenBranch, error)
ChangeBranch(instanceID, newBranchID string, at int64) (FrozenBranch, error)
ExplainEval(instanceID string) (EvalExplanation, error)
RejectAmbiguous(instanceID string) (RejectReport, error)
SealBranch(instanceID string, at int64) (FrozenBranch, error)

需要落地的行为：
1. 分支标识非空且不可重复，否则返回 ErrInvalidBranch 或 ErrBranchExists；条件版本必须为正、字段非空、操作符只允许 >=、>、<=、<、==，否则返回 ErrInvalidCondition；未知分支返回 ErrUnknownBranch。
2. ListCandidates 只按指定版本与表单列出命中的分支，候选去重并按标识排序；该版本没有任何规则返回 ErrVersionNotFound。
3. EvaluateBranch 求值后保留待冻结结果：无命中返回 ErrNoMatch，命中多条返回 ErrAmbiguous，整单拒绝，绝不落默认分支。
4. Submit 把求值与冻结作为一步完成，冻结条件版本、输入摘要、冻结时刻与修订号；求值失败时实例转为拒绝态，不留下冻结结果。
5. 冻结后修改表单不改变已选分支，AmendForm 返回原冻结结果，摘要保持不变。
6. 重复求值只返回首次冻结的分支，不覆盖、不重算，同一实例任一时刻只有一个已冻结分支集合。
7. 命中多条时给出的候选清单只用于拒绝说明，不参与后续求值，也不作为换分支的默认输入。
8. 换分支必须显式调用 ChangeBranch 并生成新实例，原实例的分支快照保持只读；新实例沿用原条件版本与输入摘要，修订号递增。
9. 换到同一分支返回 ErrSameBranch，换到未注册分支返回 ErrUnknownBranch；封存后的快照再换分支返回 ErrSealed。
10. ExplainEval 给出命中字段、操作符、阈值、条件版本与输入摘要；SealBranch 之后状态为 sealed，重复封存不改变结果。
11. 输入摘要对相同的键值不随表单遍历顺序变化；冻结的条件版本不被之后注册的新版本覆盖，新版本只影响新提交。
12. 同一实例的求值、冻结、换分支与封存串行执行，两个并发提交只能留下一个冻结分支，另一个返回既有结果。

两条底线必须同时成立：一是求值与冻结原子完成，冻结结果只读，换分支只能生成新实例而不能原地改写；二是条件版本与输入摘要随实例冻结，后续发布的规则版本只影响新提交，不得回溯修改在途单据。

交一份分支快照说明：列出首次冻结的分支、条件版本、输入摘要与命中规则，再列出换分支后新实例的修订号；同一页附跑测记录。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
