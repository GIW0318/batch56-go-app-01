# batch56-go-app-onboarding-06 / onboarding_decision_arbiter

模块路径：`gsb/batch56-go-app-onboarding-06`
包名：`task`
实现文件：`onboarding_decision_arbiter.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-onboarding-06` 导入实现）

## 题面

季度审计翻出一起开户案：初审在身份尚未核验时先提交了通过结论，风控入口随后提交了拒绝结论，两个入口的记录并排躺在同一张表里，谁也说不清哪条算数；复审同事看到拒绝结论后直接把它改成当前结论，初审记录被覆盖，原来的签字和理由再也查不到。另一件案子里，前置条件根本没满足的裁决也被算进了竞争，最后生效的偏偏是它。问题落在模块 gsb/batch56-go-app-onboarding-06 的 onboarding_decision_arbiter.go，包名 task，类型 OnboardingDecisionArbiter。

公开入口：
NewOnboardingDecisionArbiter() *OnboardingDecisionArbiter
OpenCase(caseID string, version int, identityVerified, riskReport bool) error
Precheck(caseID, entry string) (bool, error)
SubmitDecision(caseID, entry, outcome string, expectedVersion int) (Decision, error)
EffectiveDecision(caseID string) (Decision, bool)
RaiseObjection(caseID, decisionID, reason string) (string, error)
ReviewObjection(objectionID string) (Objection, error)
Uphold(objectionID string) error
Overturn(objectionID string) error
Decisions(caseID string) []Decision
Objections(caseID string) []Objection
Snapshot() ([]byte, error)
Restore(data []byte) error

要修好的行为：
1. 建案登记案件标识、版本与两项事实：身份核验、风险报告；版本必须为正，重复建案返回 ErrCaseExists，非法入参返回 ErrInvalidCase。
2. 三个入口的前置固定：初审要求身份已核验，复审要求案件中已经存在至少一条初审裁决，风控要求风险报告已归档；未知入口返回 ErrUnknownEntry。
3. 前置不满足的裁决只进入待定，不参与竞争，也不改变当前生效裁决。
4. 首个满足前置的已提交裁决成为唯一生效裁决；同一案件任何时刻最多一条生效裁决，后到的同向裁决只追加记录，不替换当前。
5. 同一时刻多个入口都满足前置时，按入口固定优先级定序，初审高于复审、复审高于风控，同一入口再按提交序号；结果必须稳定。
6. 后到的相反裁决不覆盖当前生效裁决，而是追加一条只读引用当前裁决的异议复核单，异议单不改写被引用裁决的任何字段。
7. 提交裁决必须携带案件版本，版本不符返回 ErrVersionConflict，裁决写入与版本校验在同一提交点完成。
8. 主动提出异议要求裁决确实属于该案件且处于生效状态，理由不能为空；异议只追加，不修改原裁决。
9. 异议复核期间原裁决继续对外生效；复核维持时异议转为已维持，当前生效裁决保持不变。
10. 复核推翻时异议转为已推翻，原裁决保留并标记为已推翻，同时生成一条带推翻标记的新裁决并成为当前裁决；新裁决记录它替换的原裁决标识，结论取原裁决的反向。
11. 推翻之后针对原裁决再次提交同向异议不予受理，返回 ErrNotEffective，原裁决与当前裁决都不再变化。
12. 快照保存案件、裁决、异议与当前指针，恢复后当前裁决唯一、异议引用关系不变，可继续提交新裁决。

硬约束：裁决提交与案件版本校验必须在同一提交点完成，同一案件并发提交只允许一条成为生效裁决；裁决记录只追加不覆盖，异议只引用不改写；快照与恢复必须保证当前指针唯一，恢复后不得出现两条生效记录。

请交一页裁决收敛说明，讲清当前裁决、异议单与推翻后新裁决三者的指向关系，并把并发提交与快照恢复各跑一遍留痕；案件事实只从公开入口登记。

## 运行方式

```bash
go test ./...
```

也可在包目录执行 `go build ./...`、`go vet ./...`、`gofmt -l .` 做静态核对。
