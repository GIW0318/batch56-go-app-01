# batch56-go-app-survey-02 / survey_identity_dedup

模块路径：`gsb/batch56-go-app-survey-02`
包名：`task`
实现文件：`survey_identity_dedup.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-survey-02` 导入实现）

## 题面

审计组在季度抽查里翻到同一名受访者的两份问卷：他用两个账号各填了一次，统计报表把两行都当成有效样本，样本量凭空多了一份；另一边，客服在待合并区里看到后补的内容被直接并进原答卷，原始答案被改得面目全非。问卷运营还抱怨，匿名问卷靠账号去重，同一台手机换了账号再填反而没被拦住。问题落在模块 `gsb/batch56-go-app-survey-02` 的文件 `survey_identity_dedup.go`，包名 `task`，核心类型 `SurveyIdentityDedupIndex`，负责问卷声明、身份键绑定、重复提交的待合并区、显式采纳修订与唯一计数。

关键方法签名：
NewSurveyIdentityDedupIndex() *SurveyIdentityDedupIndex
DeclareSurvey(surveyID string, anonymous bool, identityFields []string) (SurveySpec, error)
BindIdentity(surveyID, accountID string, values map[string]string) (string, error)
Submit(submissionID, surveyID, accountID, token string, answers map[string]string) (Submission, error)
DetectDuplicate(submissionID string) (DuplicateRecord, error)
MergePending(submissionID string) (MergePreview, error)
AdoptRevision(submissionID string) (Submission, error)
DiscardPending(submissionID string) (Submission, error)
ListDuplicates(surveyID string) []Submission
ExplainIdentity(submissionID string) (IdentityExplanation, error)
CountUnique(surveyID string) int
SubmissionAt(submissionID string) (Submission, bool)

需要落地的行为：
1. 声明问卷时，标识不能为空，重复声明返回 ErrSurveyExists；实名问卷必须按顺序声明至少一个身份字段，字段名不得重复或为空，否则返回 ErrInvalidSurvey；匿名问卷不接受身份字段。
2. 绑定身份按问卷声明的字段顺序取值，缺字段或值为空返回 ErrIncompleteIdentity；绑定结果返回由字段名与值拼成的身份键，同一账号重复绑定时新值覆盖旧值；匿名问卷绑定返回 ErrAnonymousIdentity，未知问卷返回 ErrSurveyNotFound。
3. 提交要求问卷已声明（未知问卷返回 ErrSurveyNotFound）、提交标识唯一；实名问卷必须先有绑定，否则 ErrIdentityNotBound；匿名问卷不建身份键，提交令牌为空返回 ErrInvalidSubmission。
4. 同一身份键的第一份完整提交记为有效，修订号为 0；有效提交里同一身份键只能出现一次。
5. 后续命中同一身份键的提交进入待合并区，状态为 pending 并记录原提交标识；待合并内容不进入唯一计数，也不出现在有效提交的修订列表里。
6. 匿名问卷按提交令牌去重：同一令牌再次提交返回 ErrDuplicateToken，不生成第二份记录；不同令牌各算一份。
7. DetectDuplicate 对待合并或已采纳的提交返回其原提交标识与身份键；对有效原提交返回 ErrNotDuplicate；ExplainIdentity 按声明顺序返回身份字段与值，并标明是否原提交。
8. MergePending 只生成字段级差异预览，把原值与待合并值并列列出，字段名升序；预览不修改原提交，也不关闭待合并区。
9. AdoptRevision 与 DiscardPending 都只对待合并提交生效：前者生成原提交的新修订，修订号递增，原提交的答案、状态与修订号保持不变；后者把提交标记为已丢弃，丢弃后不能再采纳；对非待合并状态的操作统一返回 ErrPendingNotOpen，未知提交返回 ErrSubmissionNotFound。
10. CountUnique 只统计有效原提交：实名问卷按身份键唯一，匿名问卷按令牌唯一，已被采纳的修订与待合并、已丢弃的提交都不增加计数；同一身份键的并发提交必须串行裁决，多路同时提交时只有一份进入有效集合，其余全部进入待合并区。

硬约束有三类：同一身份键在有效提交里唯一，待合并区内容不进入任何统计口径，采纳修订只生成新版本、原提交只读保留。第 5、8、9 条按上述口径处理，不得用覆盖原答案或删除原记录来代替。

核对表要能让审计逐份指认重复提交的去向：落在哪个原提交、是采纳还是丢弃，字段差异样例随表提交。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
