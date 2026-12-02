# batch56-go-app-workflow-10 / workflow_reminder_ladder

模块路径：`gsb/batch56-go-app-workflow-10`
包名：`task`
实现文件：`workflow_reminder_ladder.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-workflow-10` 导入实现）

## 题面

<!-- prompt:start -->
运行手册的审批时效页写着两步：截止前两小时发一次提醒，截止后升一级，两步都不改截止时间。上周照着执行却出了三件事：提醒在两个小时里被值班同学点了三次，审批人收到三条一样的消息；升级动作把截止时间顺手改成当天夜里，原本已经超时的单子被算成按时；另一张单子在提醒确认后又升了一级，待办还改派给了别人。值班同学把三条消息按时间线排开，才发现提醒、升级和截止判定各自读了一份不同的时间，谁都以为自己在改同一条记录。手册组要求把提醒和升级拆成两条独立计时，谁也不能改写截止与归属。问题落在模块 `gsb/batch56-go-app-workflow-10` 的文件 `workflow_reminder_ladder.go`，包名 `task`，核心类型 `WorkflowReminderLadder`，负责提醒排定、提醒确认、升级记录与按时判定。

关键方法签名：
NewWorkflowReminderLadder() *WorkflowReminderLadder
CreateInstance(instanceID, assignee string, deadline int64) (ApprovalInstance, error)
GetInstance(instanceID string) (ApprovalInstance, error)
ScheduleReminder(instanceID string, lead int64) (ReminderPlan, error)
FireReminder(instanceID string, now int64) (ReminderPlan, error)
AckReminder(instanceID string, now int64) (ReminderPlan, error)
Escalate(instanceID string, now int64) (EscalationRecord, error)
GetDeadline(instanceID string) (int64, error)
ResetLadder(instanceID string) (ApprovalInstance, error)
ListEscalations(instanceID string) ([]EscalationRecord, error)
ExplainTiming(instanceID string, kind string, level int) (TimingExplanation, error)
SentMessages() []Message
HandleApproval(instanceID string, now int64) (ApprovalResult, error)

需要落地的行为：
1. 创建审批实例要求标识与归属人非空、截止时刻为正；重复实例拒绝。
2. 提醒按相对截止的提前量排定，提前量必须为正且小于截止；每个实例只允许一条提醒，重复排定拒绝。
3. 提醒到达排定时刻才能触发，早于排定时刻触发返回过早错误。
4. 提醒只外发一次：重复触发返回首次记录，触发时刻不变，外发记录不增加，外发记录按实例与级别只记一次。
5. 提醒确认只对已触发提醒有效；未触发就确认返回状态错误。
6. 升级只在截止时刻到达后触发，早于截止返回未到期错误。
7. 升级只升一级：重复升级返回同一条一级记录，不产生二级，也不新增外发记录；升级记录只保留一条，级别字段固定为一。
8. 提醒与升级都不改写截止时刻，也不改写待办归属；升级后查询截止仍是原值，归属人从创建到处理结束都保持原值，升级不改派。
9. 确认提醒不取消升级，已确认的实例到点仍会产生唯一一条升级记录。
10. 升级后原审批人处理仍按原截止判定是否超时，处理结果只记录是否按时，不反向修改截止。
11. 重置阶梯只对尚未触发的实例有效；已触发或已升级的实例拒绝重置，已发生的升级记录不被回退。
12. 每条触发按实例与级别幂等，同一实例的重复触发与并发触发都不产生第二条外发记录；并发触发时先到的一条生效，后到的一条读取同一条记录。

硬性约束：提醒只触发一次、升级只升一级，两条计时互不重置；截止时刻与待办归属在提醒、确认、升级、处理全过程中保持不变；同一实例的触发与查询可并发调用，外发记录与升级记录在任一时刻只暴露完整状态。

交付实现、测试输出，以及一页说明提醒与升级两条计时为何互不改写截止时刻。
<!-- prompt:end -->

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的用例
