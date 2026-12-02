# batch56-go-app-onboarding-04

## 题面

法务转来一张问询单：集团更名材料里，旧主体名下三类资质被并排列出，法务逐条追问哪些能随新主体存续、哪些必须由新主体重新核验、哪些直接作废；同一张单子上还附着两张在途申请，审核结论已经出来，却仍挂在旧主体名下。运营补充说，上一次类似变更做完之后，新旧主体各留了一张有效档案，窗口期内同一自然键查出了两条有效记录，被合规记了一次问题；还有一张重新核验过的资质在变更撤销后被打回旧版本，业务方不得不重跑一遍核验。问题落在模块 gsb/batch56-go-app-onboarding-04 的 onboarding_subject_succession.go，类型 OnboardingSubjectSuccession，需要把资质继承、单点切换与在途改绑重新定清。

接口：NewOnboardingSubjectSuccession() *OnboardingSubjectSuccession；AddSubjectFile(subjectID, naturalKey string) error；DraftChange(changeID, fromSubject, toSubject string) error；ClassifyQualification(changeID, qualID, class string) error；SubmitChange(changeID string) error；VerifyInherited(changeID, qualID string) error；TakeEffect(changeID string, at int64) (int, error)；RebindPending(changeID string) (int, error)；AbortChange(changeID string) error；CanWrite(subjectID string) (bool, error)；Snapshot() ([]byte, error)；Restore([]byte) error。

1. 资质分三类处理：随主体存续直接继承、须由新主体重新核验、不可继承必须作废；提交变更前每一张资质都必须归类，缺一张就拒绝提交。
2. 变更单提交后进入待生效，旧主体立即冻结为只读，新主体在生效前不可写；冻结期间两边的档案都不新增、不改名。
3. 重新核验类资质未全部核验通过时，生效被拒绝，变更单转为挂起；挂起期间旧主体仍保持只读，不能借挂起恢复写入。
4. 生效是一次性单点切换：继承类按原版本转到新主体，重新核验类版本加一后转到新主体，不可继承类在旧主体上标作废且不转移。
5. 生效后旧主体不再可写，新主体承接写入；撤销后旧主体恢复可写，新主体回到未承接状态，已完成的核验不回退。
6. 同一自然键在同一时刻只允许一张有效档案，旧档失效与新档生效必须在同一步完成，窗口期内不得出现两张有效档案。
7. 在途申请按原提交时刻升序改绑到新主体，保留原审核结论；提交时刻相同时按申请编号升序裁决，不按改绑处理顺序。
8. 引用重新核验类或不可继承类资质的申请，改绑后标记为需要重新核验；引用继承类且版本未变的申请保持原结论，不重复审核。
9. 不可继承资质作废后，引用它的历史审核结论仍按原资质版本保留可查，不因作废而删除或改写。
10. 撤销后已重新核验过的资质保留核验后的版本，不回退到旧主体的旧版本；旧主体恢复的是写入权限，不是资质版本。
11. 改绑动作幂等，已改绑的申请再次触发不重复处理；同一申请不能同时挂在两个主体名下。
12. 快照往返后变更状态、档案归属、资质版本与申请绑定一致，恢复后继续改绑不产生第二张有效档案。

硬约束：变更在生效时刻单点切换，旧主体先只读后失效；三类继承规则不可混用，不可继承项必须作废；切换窗口内同一自然键只有一张有效档案；快照恢复后新旧归属一致，在途申请不丢结论、不重复审核。

onboarding_subject_succession.go 完成后跑 go test ./...，15 条用例应全部通过，测试文件保持原样、不跳用例；交付时补一页三类资质的处置说明。

## 运行

模块路径 `gsb/batch56-go-app-onboarding-04`，包名 `task`。在模块根目录执行：

```bash
go build ./...
go vet ./...
go test ./... -count=1
```

测试文件位于 `tests/test_onboarding_subject_succession_test.go`。
