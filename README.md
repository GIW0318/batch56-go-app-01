# batch56-go-app-audit-07 / audit_replay_inspector

模块路径：`gsb/batch56-go-app-audit-07`
包名：`task`
实现文件：`audit_replay_inspector.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-audit-07` 导入实现）

## 题面

季度安全复盘的会议室里，风控把一段时间的操作按原顺序重演，结果连出三件事：回放脚本直接改写了业务链上的状态，越权的审批被当成正常步骤执行，中途中断后没有留下任何结算记录，第二天的复盘材料和台账对不上号；更麻烦的是，有人拿员工现在的角色去判定三个月前的操作，本该合规的历史步骤被误标成越权。范围是模块 gsb/batch56-go-app-audit-07 的 audit_replay_inspector.go，包名 task，类型 AuditReplayInspector，负责回放会话受理、逐条推进、授权快照比对与结束结算。

公开入口：
NewAuditReplayInspector(entries []AuditEntry) *AuditReplayInspector
RolesDigest(roles []string) string
OpenReplay(from, to int64, mode, operator string) (*ReplaySession, error)
StepReplay(sessionID string) (StepResult, error)
RunStrict(sessionID string) (StrictReport, error)
ListViolations(sessionID string) []Violation
ListTimeline(sessionID string) []TimelineItem
CloseReplay(sessionID string) (Settlement, error)
AbortReplay(sessionID string) (Settlement, error)
GetSession(sessionID string) (ReplaySession, bool)
SetRoles(operator string, roles []string)
BusinessChain() []AuditEntry

要修好的行为：
1. 受理回放时校验区间、操作者与模式：起止倒置返回 ErrInvalidInterval，操作者为空返回 ErrEmptyOperator，模式只认 strict 与 loose，其他值返回 ErrInvalidMode；受理后会话为 accepted，并记录区间、模式、操作者与区间内条目总数。
2. 区间按条目发生时刻闭区间筛选，回放按时刻升序进行，同一时刻按条目标识稳定排序；区间条目数超过上限 500 返回 ErrIntervalTooLarge，要求分段回放而不是悄悄截断。
3. StepReplay 每次只推进一条，返回条目标识与是否执行；区间回放完再推进返回 ErrReplayComplete，已结束的会话再推进返回 ErrSessionClosed；RunStrict 在全部条目已推进后再次调用返回零增量报告，不重复执行也不报错。
4. 严格模式逐条比对条目内记录的授权摘要与条目自身角色集合重建出的摘要，不一致的条目不执行并列入越权清单，其余条目照常推进。
5. 授权判定只认条目里的历史快照，角色后来怎么调整都不影响历史判定；当前角色集合只用于展示，不能拿来替代条目内快照。
6. 宽松模式不做授权比对，但同样保持只读、按顺序推进，并且不产生越权记录。
7. 越权条目只跳过，不执行业务动作，也不从业务链上删改原条目；越权清单按回放顺序给出条目标识、操作者与原因。
8. 回放全程不写业务链，业务链的条目数量与内容在回放前后保持一致；只有会话结束时追加一条回放结算条目，动作固定记为 replay_settlement，目标字段写会话标识，并记录区间、条目总数、执行条数与异常条数。
9. 会话结束必须结算且只结算一次；重复结束返回首次结算结果，不追加第二条结算条目。
10. 中止会话同样要结算，结算模式记为中止，之后该会话不能再推进。
11. 存在越权条目时，结算里的执行条数与区间总数不再相等，这个差额要如实体现，不能拿区间总数顶替执行条数。
12. 时间线按回放顺序给出区间内每一条的状态：已执行、已跳过或待回放，未推进到的条目保持待回放。

硬约束：回放只读，业务链在回放期间不可写，任何一步都不得改动原始条目；授权比对使用条目内快照而不是当前角色；会话结束只结算一次，中止也走结算；单次回放区间条数有上限，超限要求分段而不是截断。

以 go test ./... 的 15 条用例全绿为准，不得改测试、跳过或按固定输入写死；严格与宽松两种模式各跑一遍并留下记录。交付回放器源码与跑测记录，另附一页说明：授权摘要怎么取、结算条目写什么、区间超限怎么提示分段；只读这条必须在代码里体现，不能只在说明里承诺。

## 运行方式

```bash
go test ./...
```

也可在包目录执行 `go build ./...`、`go vet ./...`、`gofmt -l .` 做静态核对。
