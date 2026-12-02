# batch56-go-app-scheduler-10 / scheduling_backfill_snapshot

模块路径：`gsb/batch56-go-app-scheduler-10`
包名：`task`
实现文件：`scheduling_backfill_snapshot.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-scheduler-10` 导入实现）

## 题面

<!-- prompt:start -->
季度审计翻出上个月的补跑记录：同一段过去三个月的计划点位，补跑结果全部按今天的口径重算，和历史值班表上当时的口径对不上；另一个计划在月初和月中各发布过一次定义，补跑批次却把整段区间都套成了最新一版；还有一批点位因为当时没有定义被跳过，事后补发定义也没有人再补。审计要求把定义、物化与补跑三件事的版本关系重新理清。问题落在模块 `gsb/batch56-go-app-scheduler-10` 的文件 `scheduling_backfill_snapshot.go`，包名 `task`，核心类型 `SchedulingBackfillSnapshot`，负责计划定义的代际发布、点位物化时的版本钉住、历史区间补跑与快照恢复。

关键方法签名：
NewSchedulingBackfillSnapshot() *SchedulingBackfillSnapshot
PublishDefinition(planID string, effectiveAt int64, slots []string) (PlanDefinition, error)
Materialize(planID string, nominalAt int64) (PlanPoint, error)
SelectDefinition(planID string, nominalAt int64) (PlanDefinition, error)
PlanBackfill(batchID, planID string, from, to, step int64, source string, concurrency int) (BackfillBatch, error)
RunBackfill(batchID string) (BackfillBatch, error)
SkipMissing(batchID string) ([]BackfillResult, error)
Versions(planID string) ([]PlanDefinition, error)
Backfills(planID string) ([]BackfillBatch, error)
PlanStats(planID string) (PlanStats, error)
Snapshot() ([]byte, error)
Restore(data []byte) error

需要落地的行为：
1. 发布定义只追加新代际：同一计划每次发布得到比上一代大的版本号，已发布代际的口径不再改变；计划标识为空、点位口径为空或重复都返回错误。
2. 版本列表按版本号升序返回副本，调用方改动返回值不影响已发布代际。
3. 物化按名义时刻挑选当时生效的代际并钉住版本；早于首个代际返回无定义错误；同一计划同一名义时刻重复物化保留首次钉住的版本，后续发布不改写；同一名义时刻同时有两个代际时取版本号较大的一个。
4. 计划统计只累计正常物化点位数，补跑结果不得计入。
5. 补跑批次登记批次号、计划号、区间、步长、来源标记、并发上限与状态；区间倒置、步长非正、来源为空、并发小于一或超过上限都拒绝，未知计划返回未找到。
6. 执行补跑时按每个名义时刻当时生效的代际逐点重建，结果记录该点版本与点位口径，不得整批套用当前代际；区间跨过发布时刻时，边界点按它自己的名义时刻选版本。
7. 区间内没有任何代际生效的点登记为无定义跳过，跳过点可单独查询，且不进入计划统计。
8. 同一批次重复执行返回已完成错误，不重复追加结果；后续发布新代际后，已跳过的点由新批次重新补跑，不回头改写旧批次。
9. 快照包含定义链、物化点位、补跑批次与结果；恢复后版本链完整、已钉版本不变、批次结果可读。
10. 快照损坏或为空时恢复返回错误，且不破坏当前已有状态，恢复失败时原有定义链与批次不得被清空。
11. 同一实例上的发布、物化、补跑与快照可并发调用，任何一次读取只能看到完整状态，不能读到半更新的版本链或批次。

硬性约束：代际只增不改，物化后的钉住版本在重启与恢复后保持一致；补跑批次带独立来源标记与并发上限，结果与计划统计严格隔离；单批次的并发数不得超过 MaxBackfillConcurrency。

交付实现文件、可重复的测试输出，以及一页说明写清代际如何钉住、补跑批次如何与计划统计隔离。
<!-- prompt:end -->

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的用例
