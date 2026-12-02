# batch56-go-app-moderation-03 / moderation_appeal_scope

模块路径：`gsb/batch56-go-app-moderation-03`
包名：`task`
实现文件：`moderation_appeal_scope.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-moderation-03` 导入实现）

## 题面

内容治理的时间线复盘会上，值班把一条处置和一次申诉按分钟排开：处置在上午十点生效，申诉十点二十受理，十点半到十点四十之间内容被临时放开可见，十点四十复查维持原判。复盘追问三件事：申诉受理后哪些处置该停、临时放开的那十分钟怎么算进处置期、维持原判后内容为什么没有立刻收回。另一条线里，申诉通过后只恢复了曝光，推荐位和搜索索引仍旧关着，作者第二次来问。问题落在模块 gsb/batch56-go-app-moderation-03 的 moderation_appeal_scope.go，包名 task，类型 ModerationAppealScope，负责申诉范围、临时恢复窗口、驳回折抵与通过自始撤销。关键入口保持以下签名：

NewModerationAppealScope(caseID string, effectiveAt, duration int64) (*ModerationAppealScope, error)
FileAppeal(at int64) (Appeal, error)
AcceptAppeal(at int64) error
RequestTemporaryRestore(now, expiresAt int64) (RestoreWindow, error)
ExpireRestore(now int64) (int, error)
ReviewAppeal(outcome string, now int64) (ReviewResult, error)
Uphold(now int64) (ReviewResult, error)
Revoke(now int64) (ReviewResult, error)
AppealState() string
ApplyIncrement(action string) error
ContentVisible(now int64) bool
RestoreWindows() []RestoreWindow
Snapshot() AppealSnapshot

需要修好的行为：
1. 建案只接受非空案件号、非负生效时刻与正数处置时长；建案后案件处于已处置，内容不可见，曝光、推荐位、搜索索引三个副作用按 visibility、recommendation、search_index 登记并处于已移除。
2. 申诉只能在处置生效后、处置期结束前提交；提前提交或处置已结束都拒绝，提交成功后案件进入申诉已提交。
3. 受理申诉只暂停增量处置，不改变已生效处置：受理后新的增量动作返回暂停错误，内容仍不可见，副作用仍保持移除。
4. 只有已受理的申诉可以申请临时恢复；窗口起点不得早于处置生效，到期必须晚于起点，也不得晚于处置期结束，非法窗口整次拒绝。
5. 同一案件同一时刻只能有一个临时恢复窗口；窗口存在期间再次申请报冲突，窗口在起点到到期前内容可见，到期时刻起自动不可见。
6. 到期回收由到期检查完成：未到期的窗口保持活动，到期及之后的窗口转为已到期并记录关闭时刻，重复回收保持幂等。
7. 维持原判时，临时恢复期计入最终处置时长并折抵处置期，处置结束时刻不因临时恢复而延长；活动窗口在结论时刻关闭，已恢复时长写入结论。
8. 申诉通过时处置自始撤销：结束时刻归零，曝光、推荐位、搜索索引全部恢复，活动窗口转已撤销，内容立即可见，增量处置恢复。
9. 维持原判与申诉通过都只能执行一次；结论之后再次受理、再次申请临时恢复或再次给出结论都返回申诉已结束，增量处置恢复可用。
10. 快照保存案件时长、申诉状态、窗口与副作用，恢复后窗口起点、到期与内容可见性一致；时长非正或状态非法的快照不得覆盖当前案件。

硬约束：临时恢复窗口有绝对到期，到期自动收回，不依赖人工操作；窗口到期与复查结论落在同一时刻时，要给出确定口径，不能让两边各记一次。申诉通过必须恢复全部副作用并让处置自始无效；同一案件第二次申诉是否允许再次申请临时恢复，以及通过后已折抵的处置期是否补偿，都要给出确定口径。增量处置只在申诉受理到结论之间暂停，结论之后不再拦截。

tests 全部转绿后，交一段折抵口径说明：维持原判时临时恢复期怎样折抵、内容可见性看哪个字段；实现只改 moderation_appeal_scope.go。

## 运行方式

在模块目录执行：

```bash
go test ./...
```
