# batch56-go-app-survey-04 / survey_skip_graph

模块路径：`gsb/batch56-go-app-survey-04`
包名：`task`
实现文件：`survey_skip_graph.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-survey-04` 导入实现）

## 题面

客服组这周把三张问卷投诉钉在同一块白板上：一位用户在第一题选了“暂不购买”，页面却继续要求他填后面的购买渠道；另一位用户回头改了第一题，系统把他上一轮填过的隐藏题答案又算进了总分；还有一份问卷刚发布就卡在提交页，两道题互相指向，求值转不出来。运营翻出前后端联调记录才看清，跳题判定和提交校验各按一套规则走，从来没有拿同一张依赖图对过。问题落在模块 `gsb/batch56-go-app-survey-04` 的文件 `survey_skip_graph.go`，包名 `task`，核心类型 `SurveySkipGraphValidator`，负责版本发布、依赖图求值、可见性判定与答卷计分。

关键方法签名：
NewSurveySkipGraphValidator() *SurveySkipGraphValidator
AddQuestion(versionID string, q Question) error
SetEntry(versionID, questionID string) error
PublishVersion(versionID string) (SurveyVersion, error)
ValidateAnswers(versionID string, answers []Answer) (ValidationReport, error)
ResolveVisibility(versionID string, answers []Answer) ([]string, error)
SubmitAnswers(versionID, responseID string, answers []Answer) (Submission, error)
ExplainSkip(versionID, questionID string, answers []Answer) (SkipExplanation, error)
DetectCycle(versionID string) (CycleReport, error)
ListVisible(versionID string, answers []Answer) []string
GetVersionGraph(versionID string) (SkipGraph, error)
AnswerOf(responseID, questionID string) (Answer, bool)
ScoredAnswers(responseID string) []Answer
VersionState(versionID string) (string, error)
SubmissionCount(versionID string) int

需要落地的行为：
1. 建版本时题目标识不能为空，同版本题目标识重复返回 ErrDuplicateQuestion；AddQuestion 与 SetEntry 只对草稿开放，已发布版本再改返回 ErrVersionPublished。
2. PublishVersion 要求入口题已设置，未设置返回 ErrEntryNotSet；入口或依赖指向不存在的题时返回 ErrDanglingQuestion，并带出缺失的题目标识。
3. 依赖图成环时整版拒绝发布，返回 ErrGraphCycle 并给出一条闭环路径；DetectCycle 对草稿和已发布版本都返回 HasCycle、Path 与 Missing，成环与悬空都要能定位到具体题目。
4. 发布后的图只读：GetVersionGraph 返回副本，改副本不影响求值；改图只能新建版本，不能回写已发布版本。
5. 可见性从入口题按图求值：入口恒可见，其余题只有父题可见且父题答案等于 DependsValue 时才可见，不可见题连同其下游整支退出求值。
6. ResolveVisibility 按题目声明顺序返回可见题，答案里出现未声明的题目标识返回 ErrUnknownAnswer；ListVisible 对未知答案宽容，只返回可见清单。
7. ValidateAnswers 把可见题的答案记为计分项；不可见题的残留答案记入 Ignored，不报错也不计分，Visible 与 Ignored 两个清单不能互相污染。
8. 可见且 Required 的题没有答案时判为退回，Missing 列出全部缺口；SubmitAnswers 返回 ErrMissingRequired，该答卷不进入已接受状态，也不增加提交计数。
9. 全部可见必答题齐备时提交进入已接受状态，Scored 按题目声明顺序排列；AnswerOf 返回该答卷最近一次被计分的答案。
10. 同一 responseID 允许再次提交，后一次覆盖前一次，SubmissionCount 只按答卷计数不因重提翻倍；ScoredAnswers 返回最近一次计分结果。
11. 同一题在一次答卷里被可见两次（例如两条分支汇合到同一题）时，只保留最后一次可见期内的答案，更早那一段不得覆盖它。
12. 依赖条件引用了一道尚未作答的题时，按条件未满足处理，该题及其下游保持隐藏，不得把空答案当成命中值放行。

硬约束有两类：一是发布后版本不可变，任何对已发布图的增删改都必须拒绝，改图只能新版本；二是提交严格按图求值，不可见题答案一律不计分，成环或悬空引用必须整版拒绝并指出位置。第 5、7、11、12 条按上述口径处理，不得用“前端已跳题”或“后端照单全收”替代求值。

交付时附一份答卷对账说明：可见题、计分题、被忽略题三列逐行对齐，每个隐藏题标明阻断父题，并附 `go test ./...` 的完整输出。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
