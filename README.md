# batch56-go-app-workflow-04 / workflow_withdraw_sequencer

模块路径：`gsb/batch56-go-app-workflow-04`
包名：`task`
实现文件：`workflow_withdraw_sequencer.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-workflow-04` 导入实现）

## 题面

周会的时间线复盘上，两条记录被并排贴在墙上：发起人在十四点零二分提交了撤回，审批人在十四点零一分已经点了同意，只是回执晚到；两边都显示自己生效，待办列表里还挂着三条已经失效的任务。运营又发现，重新提交后系统沿用了原来的实例号，历史记录被新单覆盖；另一张单子上，撤回之后才到的同意意见把状态改回了审批中。两张回执上的时间只差一分钟，责任却落到了两个组。问题落在模块 `gsb/batch56-go-app-workflow-04` 的文件 `workflow_withdraw_sequencer.go`，包名 `task`，核心类型 `WorkflowWithdrawSequencer`，负责实例发起、撤回、决定登记、按提交序号裁决与重提隔离。

关键方法签名：
NewWorkflowWithdrawSequencer() *WorkflowWithdrawSequencer
StartInstance(instanceID, initiatorID string, approvers []string) (Instance, error)
Withdraw(instanceID, initiatorID string, submitSeq int64) (WithdrawRecord, error)
Decide(instanceID, approverID, decision string, submitSeq int64) (DecisionRecord, error)
Resubmit(instanceID, newInstanceID string) (Instance, error)
LinkHistory(instanceID string) ([]InstanceRef, error)
ListPending(instanceID string) ([]string, error)
ResolveConflict(instanceID string) (ConflictResolution, error)
GetSequence(instanceID string) (int64, error)
ExplainState(instanceID string) (StateExplanation, error)
SealWithdrawn(instanceID string) (Instance, error)

需要落地的行为：
1. 发起实例要求实例号、发起人与至少一名审批人齐备，审批人不得重复，审批人缺失或重复返回 ErrInvalidApprovers，重复实例号返回 ErrInstanceExists；新实例为审批中，待办全部有效。
2. 撤回只允许发起人本人、且发生在首个已生效决定之前；非发起人返回 ErrNotInitiator，决定已生效返回 ErrWithdrawAfterDecision。
3. 撤回成功让该实例全部待办失效并追加撤回记录；提交序号非正返回 ErrInvalidSeq，实例不存在返回 ErrUnknownInstance，重复撤回返回 ErrInstanceState。
4. 决定只接受受邀审批人与同意、拒绝两种取值，未知审批人返回 ErrUnknownApprover，非法取值返回 ErrInvalidDecision，已完成实例再收到决定返回 ErrInstanceClosed。
5. 决定与撤回按实例内提交序号定序，序号小者生效，另一个只作为冲突记录，不改变状态；序号相同时按实例内登记先后裁决。
6. 决定序号更小的情形要覆盖已生效的撤回：实例转为已完成，撤回记录改为冲突，待办保持失效，不复活。
7. 重提生成新的实例号并引用原实例作为只读历史，原实例的待办不复活；新实例号重复返回 ErrInstanceExists。
8. 同一流程连续撤回重提最多两轮，第三轮返回 ErrResubmitLimit；已完成实例不允许重提。
9. 已撤回实例在封存前收到的决定只追加说明，不改状态；封存后撤回、决定与重提一律返回 ErrInstanceSealed。
10. LinkHistory 给出实例与前后任的对应关系，原实例标为只读角色，重提实例标为新提交角色。
11. ExplainState 给出当前状态、生效动作与生效序号，并列出所有冲突记录；ResolveConflict 返回唯一的胜者与败者。
12. 并发提交撤回与决定时只有一个裁决结果，序号与登记序在同一临界区内确定，查询不到半更新状态；冲突记录保留原提交序号与登记先后，便于复盘。

硬约束有两类：一是撤回窗口与实例隔离，撤回只在首个决定生效前成立，重提必须换号且不复活待办；二是定序与幂等，撤回与决定按提交序号唯一裁决，同一实例的重复动作不能各自生效。

复核时把这次时间线里的实例、动作记录与生效裁决列成三列：每个动作的提交序号、登记先后、最终是生效还是冲突；跑通 `go test ./...` 后把这份裁决表作为附件交回。

## 运行方式

在模块根目录执行：

```
go test ./...
```
