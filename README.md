# batch56-go-app-survey-05 / survey_backfill_window

模块路径：`gsb/batch56-go-app-survey-05`
包名：`task`
实现文件：`survey_backfill_window.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-survey-05` 导入实现）

运行方式：在题目目录执行 `go test ./...`。

## 题面

季度满意度问卷的复盘会上，运营把两版报表并排投在屏幕上：同一个调查，上周导出的版本写着回收一千二百份，本周再导出成了一千三百一十份，多出来的是截止后补录；补录记录又混在正常提交里，谁也说不清哪几条是后面补的。要求把补录、统计冻结与报表发布拆开，并给出每一笔补录的归属说明。改动落在模块 `gsb/batch56-go-app-survey-05` 的文件 `survey_backfill_window.go`，包名 `task`，核心类型 `SurveyBackfillWindowLedger`，负责问卷生命周期、补录窗口、统计版本与发布。

关键方法签名：
NewSurveyBackfillWindowLedger() *SurveyBackfillWindowLedger
OpenSurvey(surveyID string) (SurveyWindow, error)
SubmitResponse(surveyID, responseID string, at int64) (Response, error)
CloseIntake(surveyID string, at int64) (SurveyWindow, error)
OpenBackfill(surveyID string, limit int, until int64) (SurveyWindow, error)
BackfillResponse(surveyID, responseID, operatorRole string, originalAt, at int64) (BackfillRecord, error)
FreezeStats(surveyID string, at int64) (StatsVersion, error)
PublishStats(surveyID string, version int) (StatsVersion, error)
ListBackfills(surveyID string) []BackfillRecord
RejectedBackfills(surveyID string) []BackfillApplication
GetWindow(surveyID string) (SurveyWindow, error)
ExplainPlacement(surveyID, responseID string) (Placement, error)
StatsVersionOf(surveyID string, version int) (StatsVersion, error)

需要落地的行为：
1. 创建问卷要求标识非空；空白标识返回 ErrInvalidSurveyID，重复标识返回 ErrSurveyExists；新问卷处于接收中。
2. 正常提交只在接收中可用，记录问卷、答卷号与提交时刻；答卷号空白返回 ErrInvalidResponse，同问卷内答卷号重复返回 ErrDuplicateResponse；停止接收后再提交返回 ErrIntakeClosed。
3. CloseIntake 只允许从接收中执行一次，记录停止接收时刻并转入已停止接收；重复调用返回 ErrWindowState；停止接收本身不打开补录。
4. OpenBackfill 只允许在停止接收之后调用，上限必须为正，截止时刻必须晚于停止接收时刻；不满足返回 ErrWindowState、ErrInvalidLimit 或 ErrInvalidTime；补录窗口只开一次。
5. BackfillResponse 只允许在补录窗口内且登记时刻不晚于截止时刻，超出返回 ErrBackfillWindowClosed；登记角色只认运营与主管两种，其他角色返回 ErrInvalidRole；原提交时刻必须为正且不晚于登记时刻。
6. 每条补录记录必须带原提交时刻、登记时刻、补录标记与登记角色；冻结前登记的补录归属当前统计，标记为 current，版本号记零。
7. 同一问卷内同一答卷号重复补录按幂等处理，返回第一次的记录，不新增记录、不增加已用额度。
8. 补录数量受上限硬顶：达到上限后再登记返回 ErrBackfillLimitReached，被拒申请保留答卷号、角色、原提交时刻、请求时刻与原因，已用额度不变。
9. FreezeStats 只允许在停止接收之后执行一次，生成第一版统计，记录冻结时刻、正常提交数与已计入的补录数；问卷转入已冻结统计，并给出下一版待汇总版本号。
10. PublishStats 只能发布已冻结的版本，版本不存在返回 ErrVersionNotFound；发布后再次发布同一版本返回 ErrVersionImmutable；发布版本里的两个计数不得再被任何补录改写。
11. 冻结之后登记的补录只进下一统计版本，记录标记为 next 且版本号为下一版；冻结前登记的记录保持 current 与零版本；ExplainPlacement 对未知答卷返回 ErrResponseNotFound。
12. ListBackfills 按登记顺序返回已接受记录，RejectedBackfills 返回被拒申请，两者都返回副本，调用方改动不得影响内部账目；GetWindow 给出窗口状态、上限、已用额度与待汇总补录数。

硬约束分两类。其一是版本快照不可变：发布出去的统计版本计数固定，后到的补录只能累积到下一版，任何查询都不得看到已发布版本被动过。其二是补录的幂等与额度硬顶：同一答卷号只入账一次，并发登记时接受数与拒绝数之和必须等于请求数，已用额度不得超过上限，被拒申请不得丢失。

交接时把补录账摊开：每条记录的原提交时刻、登记时刻、补录标记与归属版本四列逐行对上，被拒申请单独一列说明原因；`go test ./...` 的实际输出附在账后一并交回。
