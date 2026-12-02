# batch56-go-app-onboarding-03 / onboarding_deficiency_rounds

模块路径：`gsb/batch56-go-app-onboarding-03`
包名：`task`
实现文件：`onboarding_deficiency_rounds.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-onboarding-03` 导入实现）

## 题面

季度抽查的底稿摊在会议桌上：同一份入驻材料被驳回了两次，第一次列了三条缺陷，补件时审核员把已经接受的两条又重审了一遍，结论跟着材料顺序来回变；第二次延长截止时间，已用轮次却被一起清零；更麻烦的是，客户改了一份已锁定的材料，系统只重审改动项，其余缺陷沿用旧结论。问题落在模块 gsb/batch56-go-app-onboarding-03 的 onboarding_deficiency_rounds.go，包名 task，类型 OnboardingDeficiencyRounds，负责缺陷条目化、补件轮次、截止延长与终审关闭。关键入口保持以下签名：

NewOnboardingDeficiencyRounds(caseID string, maxRounds int, deadline int64) (*OnboardingDeficiencyRounds, error)
RejectWithDeficiencies(items []DeficiencyInput) error
OpenRound(at int64) (int, error)
SubmitSupplement(materialType string, evidenceVersion int, at int64) (Supplement, error)
ReviewSupplement(supplementID string, decisions []ItemDecision) (ReviewResult, error)
CloseItem(itemNo int) error
LockAccepted() int
AmendItem(itemNo int, materialType string, evidenceVersion int, at int64) (AmendResult, error)
ExtendDeadline(newDeadline int64) error
CloseFinal(at int64) error
Snapshot() OnboardingSnapshot

需要修好的行为：
1. 建案只接受非空案件号、正数最大轮次与正数截止时刻；建案后处于审核中，轮次为零，缺陷清单为空，此时开启轮次应报错。
2. 驳回必须逐条列出缺陷项，每条带条目号、材料类型与被审证据版本；空清单、重复条目号、空材料类型或非正证据版本都整次拒绝。
3. 驳回成功后案件进入已驳回，缺陷项全部为未关闭；读取缺陷清单返回副本，调用方改写不得影响案件。
4. 开启补件轮次会占用一轮，轮次从一递增；轮次已打开或案件已关闭时报错。
5. 补件按材料类型匹配仍未关闭的缺陷项，返回轮次、材料类型、证据版本与命中条目；无匹配、材料为空或版本非正都拒绝。同一轮内同一缺陷项出现多份补件版本时，要给出重审对象的确定口径，不能两份都算通过。
6. 截止已过时提交补件被拒，轮次不增加，当前轮次仍可继续提交；截止已过也不能开新一轮。
7. 补件评审只处理该补件携带的未关闭条目；已锁定条目不在补件条目里，对它下结论整次拒绝，重复条目或空决策也拒绝。
8. 评审接受某条后该条锁定并记录关闭轮次，未接受的条目保持未关闭；评审结果按条目号升序返回。全部条目关闭后案件回到审核中，仍有未关闭条目则回到已驳回。
9. 接受过的条目可以单独关闭并锁定；重复关闭、对未锁定条目做变更、未知条目都报错。
10. 改动已锁定条目会把整案退回第一轮：已用轮次清零、全部缺陷项重新打开、关闭轮次清零，案件回到已驳回，下一轮从第一轮重新开始；原已关闭条目是否重新编号、旧结论如何保留，要给出确定口径。
11. 截止延长每轮只允许一次，延长后的时刻必须晚于当前截止；延长不改变已用轮次。延长恰好落在原截止同一秒时，补件算本轮还是下一轮要给出确定口径。
12. 终审关闭只在轮次用尽且当前没有打开的轮次、截止已过或全部条目关闭时允许；关闭是单向的，之后提交补件、重新驳回、开启轮次、变更条目与再次关闭都报案件已关闭。

硬约束：已接受条目锁定，后续补件不得改写其结论，也不得把它重新放进重审范围，补齐与轮次计数在同一提交点完成；轮次计数与截止延长相互独立，延长不重置轮次；快照保存轮次、截止、缺陷状态与补件记录，损坏快照不得覆盖原案。

用例转绿后，写清补件评审的范围和轮次回退后的状态，连同 onboarding_deficiency_rounds.go 一起交付；tests 保持原样。

## 运行方式

在模块目录执行：

```bash
go test ./...
```
