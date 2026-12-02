# batch56-go-app-onboarding-02

## 题面

入驻开通演练做到第三步时被叫停，第二天的记录里出现三种说法：有人说从头再跑一遍最稳，有人说已开通的能力会凭空多出一套，还有人说回滚就该把能力删干净，结果上游引用全断了。运营翻出中断那一刻的凭证，发现它已经签发却没人消费，谁也不确定这张纸还算不算数。演练档案里还夹着一张没有消费记录的凭证复印件，编号和已消费的那张只差一位。请在模块 `gsb/batch56-go-app-onboarding-02` 的文件 `onboarding_stage_passport.go` 里补齐包 `task` 的核心类型 `OnboardingStagePassport`，把开通拆成可中断、可从断点继续的固定阶段链。

关键方法签名：

NewOnboardingStagePassport(onboardingID string) *OnboardingStagePassport
PlanStages(stages []StageSpec) error
StartStage(no int, at time.Time) (StageView, error)
IssuePassport(no int, materialVersion, artifact string, at time.Time) (Passport, error)
ConsumePassport(passportID string, at time.Time) (Capability, error)
Interrupt(at time.Time) error
Resume(at time.Time) (ResumePoint, error)
Rollback(stageNo int, reason string, at time.Time) (RollbackResult, error)
StageState(no int) (StageView, error)
Passports() []Passport
Capabilities() []Capability
Residues() []Residue

需要落地的行为：

1. 阶段计划要求非空、阶段号从 1 起连续递增、名称与能力包名不重复；不合法返回 ErrInvalidPlan，计划确定后阶段顺序不可改。
2. 开始阶段只能在上一阶段凭证已消费之后；跳阶段或越级开始返回 ErrStageState，缺失前置凭证时停在等待而不是把整单判失败，也不生成失败记录。
3. 阶段处于执行中才能签发凭证，凭证绑定阶段号、材料快照版本与产出物，字段缺一返回 ErrStageNotIssued。
4. 凭证签发与阶段推进在同一提交点完成，签发后阶段进入已签发，未消费前不能重复签发第二张。
5. 下一阶段只认上一阶段已消费的凭证；凭证不存在返回 ErrPassportNotFound，未消费返回 ErrPassportVoid。
6. 凭证只能消费一次，消费后阶段转已消费并开通对应能力包；第二次消费返回 ErrPassportConsumed，能力包不重复开通。
7. 中断时未消费的凭证全部作废，阶段回到待重入；重入从最后一个已消费凭证之后继续，已消费阶段不重跑。
8. 中断恰好发生在凭证已签发但尚未消费的瞬间时，重入按作废处理，不补发同名凭证；该阶段需要重新走签发。
9. 回滚不删除已生效能力，而是把对应能力包转为只读并登记残留；只读能力仍可被上游引用读取，Residues 能按阶段列出原因。
10. 回滚后重新发起同一阶段时，允许签发新凭证覆盖只读残留，旧残留保留在清单里；覆盖关系必须能从阶段状态看出。
11. 阶段计划变更后，已签发但未消费的旧阶段凭证不能被下一阶段接受，调用方需要按新计划重新签发。
12. 并发开始同一阶段只有一个调用能进入执行中，其余返回 ErrStageState；凭证与阶段状态能随快照恢复一致。

硬约束：阶段顺序固定，凭证只能消费一次；重入只能从最后一个已消费凭证之后继续，已消费阶段的能力包不得出现第二份实例；回滚后能力包转只读并登记残留，不删除；凭证签发与阶段状态推进在同一临界区完成。快照保存阶段、凭证、能力包与残留，恢复后不允许出现半张凭证或半个阶段。

交付源码、一份中断后重入的阶段记录，以及一次回滚后的只读残留清单。

## 运行方式

```bash
cd batch56-go-app-onboarding-02
go test ./...
```

模块路径为 `gsb/batch56-go-app-onboarding-02`，包名为 `task`，实现文件为 `onboarding_stage_passport.go`。
