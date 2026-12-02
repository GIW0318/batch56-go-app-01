# batch56-go-app-survey-09

## 题面

质检抽样周会上，评分组把两版答卷并排投影：评分人手里那份还写着旧答案，系统里当前正文已经改过；另一位评分人发现同一份答卷在本批次出现了两次，两次的评分还都进了当天的汇总。抽样口子落在 gsb/batch56-go-app-survey-09 的 survey_sample_snapshot.go，类型 SurveySampleSnapshotDraw，包名 task。

需要提供：NewSurveySampleSnapshotDraw() *SurveySampleSnapshotDraw、FreezePool(batchID string, responses []Response) error、DrawSample(batchID string, size int) ([]Sample, error)、MarkSampled(batchID, responseID string) error、ListSample(batchID string) []Sample、ReopenForReview(batchID, responseID string) (Sample, error)、RecordScore(batchID, responseID string, score int) error、ExplainStratum(batchID, stratum string) (StratumReport, error)、GetSnapshotState(batchID, responseID string) (SnapshotState, error)、CorrectResponse(batchID, responseID, content string) error、ScoreHistory(batchID, responseID string) []int、BatchState(batchID string) (string, error)。

行为与边界：
1. 批次标识为空、答卷池为空、答卷缺少标识/分层/正文，或同一答卷标识在池里重复，冻结直接报错；同一批次只能冻结一次，重复冻结不得清空已有快照。
2. 冻结后答卷池只读，分层的样本总量以冻结时为准；ExplainStratum 返回该层总量、已抽中数与剩余数，未知分层报错，每层样本来源都要能追溯到冻结池。
3. DrawSample 只能在冻结池上执行，请求数量必须为正且不超过尚未抽中的答卷数，超出时整次拒绝且不留下半批抽样；并发抽同一批次也只能有一批成功。
4. 抽样按各层人数比例分配名额；名额不足一层一个时允许某些层本轮为空，同一批次内同一答卷只抽一次，重复调用只从未抽中的答卷里补足，名额按整层人数计算，不按提交时间排序。
5. 抽中即生成评分快照，快照正文固定为抽中时刻的答卷正文，版本从 1 起；快照只读，评分人只对快照评分，拿到的正文与版本号要能互相对上。
6. MarkSampled 用于补登记一份被外部抽中的答卷并生成快照；同一批次重复登记报错，未在池中的答卷不得登记。
7. CorrectResponse 更正答卷正文；未抽中的答卷只改冻结池里的当前正文，已抽中的答卷不改变快照正文，但把该快照标记过期，多次更正只保留一条过期标记。
8. RecordScore 只接受 0 到 100 的整数；过期快照拒绝评分，已评分快照重复评分报错，评分成功后快照进入已评状态。
9. ReopenForReview 只对过期快照生效；重新抽样按当前正文生成版本加一的新快照，原评分转入历史，不覆盖也不丢弃，批次内其他已抽中答卷不受影响。
10. 过期快照的原评分是否计入质检均分由统计口径另行决定，本模块只保证历史可查、当前分与历史分分开；某层只剩一份答卷时按该层名额保留其被抽中的机会。
11. 跨批次可重复抽中同一答卷，两批的快照、评分与历史互不影响；ListSample 按答卷标识稳定排序。

硬约束：冻结、抽样、更正、评分与重抽在同一把锁内完成，并发抽同一批次不得出现重复答卷；快照正文不可改写，答卷更正只标记过期；抽样请求要么整批成功、要么一条不落，不允许半批入库；重抽与评分并发时，评分人只能看到完整旧快照或完整新快照。

交付抽样实现与一份分层名额口径说明，附上过期重抽前后的评分历史对照和跨批次重复抽中的对照；go test ./... 的既有检查须全部通过，测试文件保持原样。

## 运行方式

在任务包目录执行：

```bash
go build ./...
go vet ./...
go test ./... -count=1
go test ./... -count=1 -v
```

模块路径 `gsb/batch56-go-app-survey-09`，包名 `task`，源文件 `survey_sample_snapshot.go`。
