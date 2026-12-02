# batch56-go-app-moderation-01 / moderation_report_merge

模块路径：`gsb/batch56-go-app-moderation-01`
包名：`task`
实现文件：`moderation_report_merge.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-moderation-01` 导入实现）

## 题面

内容治理值班手册这周补了三页：同一篇被修改过的帖子，四个用户先后举报，系统开出四个案件，处置组挨个点开才发现说的是同一段内容；另一篇帖子在结案后的第二天又收到同一条理由的举报，系统直接把它当成已处理丢掉，复发信号没人看到；还有一条举报因为窗口从最后一条举报重新计时，两个月前的旧帖被反复激活。值班同学把三页手册按时间顺序重排，才发现每一页都指向同一件事：系统没有把重复举报当成一笔账来记。问题落在模块 `gsb/batch56-go-app-moderation-01` 的文件 `moderation_report_merge.go`，包名 `task`，核心类型 `ModerationReportMerge`，负责举报去重、合并受理、窗口锚定与复发案。

关键方法签名：
NewModerationReportMerge(window int64) *ModerationReportMerge
SubmitReport(reportID, contentID string, revision int64, reasonFamily, reporterID string, receivedAt int64) (SubmitOutcome, error)
MergeReport(reportID string) (Case, error)
AcceptCase(caseID string) (Case, error)
CloseCase(caseID, conclusion string) (Case, error)
OpenRecurrenceCase(reportID string) (Case, error)
CaseReports(caseID string) []Report
ReporterRoster(caseID string) []string
WindowState(contentID string, revision int64, reasonFamily string) (WindowState, bool)
Cases() []Case
Snapshot() ([]byte, error)
Restore(data []byte) error

需要落地的行为：
1. 建账要求受理窗口为正，否则提交返回 ErrInvalidWindow；初始没有案件、举报与窗口。
2. 提交举报要求举报标识、内容标识、理由族、举报人非空，修订号为正；非法分别返回 ErrInvalidReport 或 ErrInvalidRevision。
3. 去重键为修订号、理由族与举报人三元组，同键只登记一次；重复提交返回原记录并标记 Duplicate，不新增举报。
4. 合并按内容、修订号、理由族定位案件；同一修订同一理由族在受理窗口内的举报并入同一案，举报条数累加。
5. 举报人名单按举报人累加去重，同一举报人只出现一次；名单人数与举报条数分开统计，合并只建立案件与举报归属，受理由 AcceptCase 单独记账，同一案件只计一次受理。
6. 受理窗口锚定该内容修订理由族的首次受理时刻，结束时刻为锚点加窗口时长，后续举报不滑动锚点。
7. 跨修订不合并：不同修订号另开新案并引用前案标识，原案保持不变。
8. 不同理由族各自成案，互不合并；同一修订下每个理由族最多一个在办案件。
9. AcceptCase 把案件转为已受理并记录一次受理；重复受理保持幂等，不重复计数。
10. 结案只接受已受理案件，CloseCase 写入结论并转 closed；未受理结案返回 ErrCaseState，重复结案返回 ErrCaseClosed。
11. 结案后同一修订的新举报不再并入原案，OpenRecurrenceCase 开复发案并引用前案标识与结论；非结案场景开复发案返回 ErrNotRecurrence。
12. 快照保存案件、举报、名单与窗口锚点，恢复后归属与计数一致；同一去重键的并发提交只落一条，合并与结案串行执行，结案与合并同点提交只产生一个终态。

硬约束有两类：一是去重与合并的顺序，去重键固定为修订号、理由族与举报人，同一案件只计一次受理，跨修订必须另开案件；二是窗口与结案，窗口锚定首次受理时刻不随新举报滑动，结案后只能走复发案。第 3、6、7、11 条按上述口径处理，不得用滑动窗口或静默丢弃复发举报来替代。

案件台账导出固定六列：案件、修订、理由族、举报条数、举报人数、前案，值班同学按它复核哪些举报被并、哪些另立；跑测记录同样要留档。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 21 条用例

值班台账与跑测留档：

```
go run ./cmd/case-ledger
```

命令按固定六列（案件、修订、理由族、举报条数、举报人数、前案）生成
`artifacts/case-ledger.tsv`；最近一次构建、静态检查、单测与竞态测试记录见
`artifacts/test-run.log`。
