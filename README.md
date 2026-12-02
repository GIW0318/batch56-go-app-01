# batch56-go-app-survey-07 / survey_stats_snapshot

模块路径：`gsb/batch56-go-app-survey-07`
包名：`task`
实现文件：`survey_stats_snapshot.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-survey-07` 导入实现）

## 题面

财务在月结对账时把两份导出并排摊开，同一张问卷统计表的合计差了整整一截：一份是月初导的，一份是昨天导的，各自声称按当时口径算，却谁也说不清哪份算数。再翻下去更麻烦：上周调整过题目权重，旧报表按新权重重算后数字全变了；废卷规则升级后，一批历史答卷被悄悄改判，前台的满意度曲线跟着抖了一下。审计只问一句：这个数字按哪套口径算出来，还能不能原样再算一遍。问题落在模块 `gsb/batch56-go-app-survey-07` 的文件 `survey_stats_snapshot.go`，包名 `task`，核心类型 `SurveyStatsSnapshotRegistry`，负责口径快照、逐题统计、两份快照的差异与带快照标识的导出。

关键方法签名：
NewSurveyStatsSnapshotRegistry() *SurveyStatsSnapshotRegistry
RegisterWeightVersion(version string, weights []QuestionWeight) error
RecordResponse(seq int64, respondentID, questionID string, score float64) error
TakeSnapshot(watermark int64, weightVersion, voidRuleVersion string) (Snapshot, error)
ComputeStats(snapshotID string) (StatsResult, error)
Reproduce(snapshotID string) (StatsResult, error)
CompareSnapshots(fromID, toID string) (SnapshotDiff, error)
ExplainDelta(fromID, toID, questionID string) (DeltaExplanation, error)
ExportWithSnapshot(snapshotID string) (ExportBundle, error)
RetireSnapshot(snapshotID string) (Snapshot, error)
ListSnapshots() []Snapshot

需要落地的行为：
1. 登记权重版本要求版本标识非空、至少一道题、权重不为负、同版本内题目不得重复；重复登记返回 ErrWeightVersionExists，空版本返回 ErrInvalidWeightVersion，非法权重返回 ErrInvalidWeight。
2. 记录答卷要求序号为正、受访者与题目标识非空、分值落在 0 到 100；同一序号重复登记返回 ErrInvalidResponse。
3. 取快照要求权重版本已登记、废卷规则版本取自 keep-all 或 drop-nonpositive、水位不为负；未知权重版本返回 ErrUnknownWeightVersion，未知废卷规则返回 ErrUnknownVoidRule，负水位返回 ErrInvalidWatermark。
4. 三要素完全相同的取快照复用已有快照，不新建；任一要素变化才生成新快照，快照按创建顺序编号为 snap-1、snap-2，此前已发布的快照转为已替代，仍可查询。
5. 统计只计入序号不超过快照水位的答卷，高于水位的答卷不参与该快照的任何数字。
6. 废卷规则按快照记录的版本解释：keep-all 全部计入，drop-nonpositive 把分值不大于零的答卷判废；逐题给出有效条数、平均分与权重。
7. 总分等于各题平均分按权重加权后除以参与题目的权重之和，只统计有有效答卷的题目。
8. 同一快照重复计算必须逐题一致；Reproduce 按快照记录的三要素重算，结果与首次计算一致，不依赖缓存。
9. 导出逐项携带快照标识：每题一个数字加一个总分，名字为题目标识与 total，每条都带 SnapshotID；未知快照返回 ErrSnapshotNotFound。
10. 两份快照对比给出三类差异：进入（后者有前者无）、移出（前者有后者无）、数值变化（同一题平均分不同），并给出两边的有效条数。
11. 单题解释返回变化类型与前后条数、分数，进入、移出、变化、未变四类都要能说清；两边都没有该题返回 ErrQuestionNotFound。
12. 退役只对已存在的快照执行，退役后状态为 retired，重复退役返回 ErrSnapshotRetired；退役快照不再接受新的计算，但仍可复算与导出。

硬约束有两类：一是同一快照的重复计算与复算必须逐题一致，已发布快照只读、口径变更只能新快照；二是取快照并发调用时，同一三要素只能落一份快照，不得出现两份编号不同的同口径快照。

快照生成之后答卷才被改判废卷的，已发布数字不追溯改写，快照口径以生成时刻的废卷版本为准；权重版本不变而题目集合扩了，按新登记版本处理，不视为同一口径。

复核时把被质疑的两份导出按进入、移出、数值变化三列摊开，每个数字旁标出所属快照标识，再附上同一快照复算一遍的逐题对照；`go test ./...` 的输出附在最后。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
