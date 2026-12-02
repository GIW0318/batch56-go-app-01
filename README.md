# batch56-go-app-workflow-07 / workflow_join_gate

模块路径：`gsb/batch56-go-app-workflow-07`
包名：`task`
实现文件：`workflow_join_gate.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-workflow-07` 导入实现）

## 题面

月底的合同会签台上摆着一张已经过审的付款单，流程记录却显示三路并行会签只回来了两路，第三路既没到达也没人声明跳过，单据还是被推进到了下一节点；另一张单子里，分支已经开始处理，发起人回头补了一条跳过声明，系统也照收；同一路会签的重复回调被算成了两票，审批责任怎么都说不清。范围是模块 gsb/batch56-go-app-workflow-07 的 workflow_join_gate.go，包名 task，类型 WorkflowJoinGate，负责并行分支开启、到达登记、跳过声明、合流判定与失败策略。

公开入口：
NewWorkflowJoinGate() *WorkflowJoinGate
Fork(joinID, successor string, branches []BranchSpec) (ForkState, error)
StartBranch(joinID, branchID string) error
Arrive(joinID, branchID string) (BranchState, error)
SkipBranch(joinID, branchID, initiator string) error
Join(joinID string) (JoinResult, error)
GetBranchStates(joinID string) []BranchState
FailBranch(joinID, branchID, policy string) (string, error)
ExplainJoin(joinID string) (JoinExplanation, error)
SealFork(joinID string) error
JoinState(joinID string) (string, bool)

要修好的行为：
1. Fork 至少两个、最多八个并行分支，分支标识与发起人都不能为空、标识不能重复；分支太少返回 ErrTooFewBranches，太多返回 ErrTooManyBranches，字段缺失返回 ErrInvalidBranch，标识重复返回 ErrDuplicateBranch，同一合流点重复开启返回 ErrJoinExists。
2. 合流点只允许一个后继；合流点标识为空返回 ErrEmptyJoinID，后继为空返回 ErrEmptySuccessor，任何情况下都不能让后继提前推进。
3. 分支初始为 waiting，StartBranch 后进入 running；已开始的分支再次开始返回 ErrBranchStarted。
4. Arrive 登记分支到达；重复到达同一分支按分支号幂等，只计一次，重复调用返回当前状态而不报错。
5. SkipBranch 只能由该分支的发起人在分支未开始时声明；非发起人返回 ErrNotInitiator，分支已经开始返回 ErrBranchStarted。
6. 合流要求全部分支到达或显式跳过，缺任何一路时 Join 返回 ErrJoinNotReady，后继不推进。
7. 全部到达或到达加跳过齐备时，Join 推进唯一后继，并返回到达数、跳过数与后继标识；同一合流点再次 Join 返回 ErrAlreadyJoined。
8. 分支失败按策略处理：abort 让整个合流失败，manual 转人工；未知策略返回 ErrInvalidPolicy，失败分支不得被计入到达数。
9. 合流失败或转人工后，Join 分别返回 ErrJoinFailed 与 ErrJoinManual，不能静默放行。
10. ExplainJoin 给出到达、跳过、待定与失败四类计数以及后继；GetBranchStates 按声明顺序返回分支状态；JoinState 查询合流点当前状态。
11. SealFork 封存分支集合，重复封存返回 ErrForkSealed；封存后不再接受新的分支定义，迟到的到达要被拒绝，不能因为集合已封就当作已到达。
12. 合流完成后，被跳过分支的声明记录仍保留在分支表里供事后追责；失败转人工时其他分支保持原状态，不能顺手重置或清空。

硬约束：合流是硬门槛，只有全部分支到达或显式跳过才允许推进，缺一路都不行；跳过只能发生在分支开始之前，开始之后不可补录；重复到达按分支号幂等，同一分支任何时刻只计一票；并行分支数有上限，超过上限的开启请求直接拒绝而不是截断分支集合。

交付前跑 go test ./...，15 条用例必须全过，测试不得改动、跳过或按固定输入写死；两到达一未到、开始后补跳过这两种情形各跑一遍并留下记录。交付源码与跑测记录，另附一页说明：合流判定按什么顺序收集状态、跳过声明的有效窗口到哪里、失败策略如何影响后继；分支表在合流之后仍要可追溯。

## 运行方式

```bash
go test ./...
```

也可在包目录执行 `go build ./...`、`go vet ./...`、`gofmt -l .` 做静态核对。
