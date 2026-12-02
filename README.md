# 开户审核的分阶段时钟与超时升级

## 题面

开户审核页的时限条上周连着报了三次异常：一个案件在等待补件的两天里时钟照走，补件还没到就先升了一级席位；另一个案件在超时后直接被标成通过，审核员根本没提交结论；还有一个案件补件回来后，之前累计的升级记录被清零，席位又从头叠了一遍。要改的是模块 gsb/batch56-go-app-onboarding-05 的 onboarding_review_escalation.go，核心类型 OnboardingReviewEscalation，需要把分阶段计时、补件暂停、超时升级与裁决权限补齐。

对外入口（非法输入返回对应错误码）：

func NewOnboardingReviewEscalation(caseID string, stages []StageSpec) *OnboardingReviewEscalation
func (r *OnboardingReviewEscalation) ClaimReview(reviewer string, at int64) error
func (r *OnboardingReviewEscalation) SubmitSupplement(by string, at int64) error
func (r *OnboardingReviewEscalation) PauseClock(reason string, at int64) error
func (r *OnboardingReviewEscalation) ResumeClock(at int64) error
func (r *OnboardingReviewEscalation) Escalate(at int64) error
func (r *OnboardingReviewEscalation) TakeSeat(reviewer string, at int64) error
func (r *OnboardingReviewEscalation) Decide(reviewer string, approve bool, at int64) error
func (r *OnboardingReviewEscalation) AdvanceStage(reviewer string, at int64) error

辅助读取入口为 StageClock、Escalations、StageEscalations、EscalationTimes、Seats、SupervisorQueue、Owner、State、CurrentStage、Snapshot、Restore，案件状态取值为 waiting、reviewing、supplement、approved、rejected。

需要补齐的行为：

1. 领取案件时记录归属人与领取时刻并启动当前阶段时钟，案件状态为 reviewing；同一人重复领取不改时钟，其他人领取返回 ErrAlreadyClaimed。
2. 每个阶段按自己的时限独立计时，阶段切换后从切换时刻重新起算，上一阶段的剩余时间不带入下一阶段；时钟读数给出已用秒数与剩余秒数，剩余秒数允许为负。
3. 暂停只接受等待补件这一种原因，其他原因返回 ErrPauseReason；暂停期间时钟完全停住，恢复后从恢复时刻接着累计。
4. 补件到达只把当前阶段的已用时钟清零，已累计的升级次数原样保留，案件回到 reviewing。
5. 只有当前阶段已用时间严格超过时限才允许升级；未超时调用返回 ErrNotTimedOut，升级只增加一个席位并记录升级时刻，不改变案件归属，也不构成裁决。
6. 同一案件同一阶段最多升级两次，第三次返回 ErrStageLimit，案件进入主管队列。
7. 补件提交与超时落在同一时刻时，以先提交的那一步状态为准，后续步骤看到的是已提交结果而不是重新判定。
8. 升级席位接手后，原归属人是否还能提交裁决以归属人与席位的最终结论唯一为准，两个结论冲突时只保留先落库的一条。
9. 案件的裁决只能由当前归属人或已接手席位的审核人提交，其他人提交返回 ErrNotAuthorized；裁决成功后案件状态为 approved 或 rejected。
10. 进入主管队列后再次超时是否继续增加席位按当前阶段上限判断，不因队列状态而突破两次上限。
11. 时钟推进、升级记录与裁决在同一提交点完成，快照导出后恢复，已用时钟、累计升级次数、席位与状态必须一致。
12. 案件裁决后再次提交返回 ErrStageClosed，不允许改判。

硬约束：只有等待补件可以暂停当前阶段时钟；升级只增加席位，不改变归属也不构成通过；同一案件同一阶段升级上限为两次；时钟推进与升级记录在同一临界区完成，并发领取与并发裁决只能有一个结果；快照与恢复要能重放出相同的时钟读数。

交付 onboarding_review_escalation.go 的实现、一份说明补件暂停与两次升级上限如何复核的操作记录，以及本机跑通的测试输出。操作记录按阶段列出领取时刻、暂停区间、升级时刻与最终裁决，测试文件不得改动，只依赖标准库，改动不出本仓库。

## 模块与包

- 模块路径：gsb/batch56-go-app-onboarding-05
- 包名：task
- 实现文件：onboarding_review_escalation.go
- 测试目录：tests

## 运行方式

```bash
go test ./...
```
