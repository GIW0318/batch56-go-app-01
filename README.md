# batch56-go-app-survey-03 / survey_invalid_verdict

模块路径：`gsb/batch56-go-app-survey-03`
包名：`task`
实现文件：`survey_invalid_verdict.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-survey-03` 导入实现）

## 题面

质检周会开到一半，客服把三张申诉单摊在桌上：同一位受访者的答卷先被判成废卷，复核改判之后，原来的判定从系统里消失了，审计要依据时只剩一份新结论；另一份答卷在判定之后被坐席补填了两道开放题，旧判定跟着变了分数；还有一份废卷被两位复核人各提了一次申诉，结论互相相反。问题落在模块 `gsb/batch56-go-app-survey-03` 的文件 `survey_invalid_verdict.go`，包名 `task`，核心类型 `SurveyInvalidVerdictCase`，负责废卷判定、规则版本、答卷快照、申诉与统计恢复。

关键方法签名：
NewSurveyInvalidVerdictCase() *SurveyInvalidVerdictCase
SetRuleSet(version int, rules []InvalidRule) (RuleSet, error)
SetThreshold(threshold int) error
EvaluateInvalid(snapshot AnswerSnapshot) (Verdict, error)
ReviseAnswer(answerID string, durationSec int, straightLine, trapWrong bool, openLen int) (AnswerSnapshot, error)
GetVerdict(verdictID string) (Verdict, error)
FileAppeal(verdictID, reason string) (Appeal, error)
ReviewAppeal(appealID string, overturn bool, note string) (Verdict, error)
RestoreToStats(verdictID string) (RestoreResult, error)
ListVerdicts(answerID string) []Verdict
ExplainRule(verdictID, ruleID string) (RuleHit, error)
GetVerdictHistory(verdictID string) []HistoryEntry

需要落地的行为：
1. 规则集要求版本号为正、规则标识只取最短时长、直线作答、陷阱题、开放题过短四种、每条分值大于零且不重复；不合法返回 ErrInvalidRuleSet，阈值非正返回 ErrInvalidThreshold。
2. 未配置规则集或阈值时直接判定返回 ErrRulesNotConfigured；答卷标识为空返回 ErrInvalidAnswer。
3. 判定逐条命中规则并累计分值：时长低于六十秒命中最短时长，直线作答为真命中直线作答，陷阱题答错命中陷阱题，开放题少于二十字命中开放题过短；累计达到阈值判废，否则判有效。
4. 判定结果绑定当次规则版本与答卷快照版本，GetVerdict 返回判定时的规则版本、快照版本、命中条目与总分；判定后答卷再修改不影响本次判定。
5. ReviseAnswer 把答卷版本加一并保存新的作答数据；未知答卷返回 ErrAnswerNotFound，新判定使用新版本快照。
6. 只有废卷可以申诉，有效、维持、改判状态返回 ErrVerdictNotAppealable；同一判定版本只允许一次申诉，重复申诉返回 ErrAppealExists，判定转入申诉中。
7. 复核维持原判时判定转维持并写入结论记录，不生成新判定版本，答卷不回到统计；复核改判时生成版本加一的新判定，状态为改判，原版本连同分值与规则版本保留在历史中可查。
8. 改判之后才能恢复统计，RestoreToStats 返回恢复标记与该答卷的统计计数；未改判返回 ErrVerdictNotOverturned，重复恢复返回 ErrAlreadyRestored，统计计数不重复累加。
9. 改判恢复统计时，若该答卷所属配额已被其他人补位，答卷记录回到统计但不再重复占用配额，恢复结果标记配额冲突；未被补位时正常回填。
10. 规则版本升级后，未申诉的旧废卷不会自动按新规则重判，仍按判定时绑定的规则版本解释；需要新结论只能显式重新判定。
11. ExplainRule 返回指定命中规则的条目与说明，未命中的规则返回 ErrRuleNotHit；GetVerdictHistory 按版本升序给出判定与结论记录，原版本不可修改。
12. 同一答卷的判定、申诉、复核与恢复串行执行，并发申诉同一判定版本只能成功一次；快照导出规则集、阈值、答卷、判定、申诉与统计，恢复后状态与计数一致，损坏载荷返回 ErrBadSnapshot 且不清空现有数据。

硬约束有两类：一是判定与规则版本、答卷快照一一绑定，快照之后的修改不得改变既有判定；二是同一判定版本只允许一次申诉，改判只能追加新版本，原版本与结论记录不得被覆盖或删除。第 9、10 条按上述口径处理，不得用重算旧判定或覆盖原版本来替代。

复核时把每份废卷的规则命中表、历次版本与统计计数并排对账，三列要能逐行对上；`go test ./...` 的输出附在表后，交付实现文件与对账结果。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的用例
