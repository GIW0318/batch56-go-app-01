# batch56-go-app-scheduler-05 / scheduling_trigger_dedup

模块路径：`gsb/batch56-go-app-scheduler-05`
包名：`task`
实现文件：`scheduling_trigger_dedup.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-scheduler-05` 导入实现）

## 题面

周一凌晨的调度交接本上记着两笔互相打架的执行：运维在零点十分手动点了一次日报补跑，定时器又在同一名义时刻拉起同一个计划，报表里同一批数据被算了两遍；下午更离谱，运维对着一个早就跑完的时刻再点一次，结果把原来那次的成功记录整条替换掉，统计面板上的计划执行数还多了一条。问题落在模块 `gsb/batch56-go-app-scheduler-05` 的文件 `scheduling_trigger_dedup.go`，包名 `task`，核心类型 `SchedulingTriggerDedup`，要求把手动触发与计划触发收敛到同一套点位与请求键上，既不允许双跑，也不允许把人工意图悄悄丢掉。

需要落实的公开入口：NewSchedulingTriggerDedup() *SchedulingTriggerDedup；RegisterPlan(planID string, nominalAts []int64) error；ManualTrigger(planID string, nominalAt int64, requestKey string) (TriggerOutcome, error)；AttachManual(pointID, requestKey string) (Point, error)；OpenManualPoint(planID string, nominalAt int64, requestKey string) (Point, error)；Claim(pointID string) (Point, error)；Complete(pointID, result string) (Point, error)；RequestKey(planID string, nominalAt int64) string；Points() []Point；Stats() TriggerStats；Snapshot() ([]byte, error)；Restore(data []byte) error。

需要落地的行为：
1. 建计划要求计划号非空、名义时刻列表非空且不重复；重复计划号返回 ErrPlanExists，时刻列表不合法返回 ErrInvalidNominalTime，点位按时刻升序生成，身份与排队序在创建时固定。
2. 手动触发必须同时给出计划号、目标名义时刻与请求键；计划号未登记返回 ErrPlanNotFound，请求键为空返回 ErrInvalidRequestKey，非法调用不得留下点位。
3. 目标名义时刻已有未领取计划点时，手动触发只在该点打人工标记并写入请求键，把它提升到待领取队列最前，不新建点，点位身份与计划归属不变。
4. 已被领取但未完成的点不接受人工标记，返回 ErrPointInFlight；已完成点不再打标记，对已完成点直接调用 AttachManual 返回 ErrPointDone，手动触发则新建一个带独立身份的手动点，原点的状态与结果一律不动。
5. 同一请求键再次触发返回第一次的那一次：不新建点、不重复提升排队序，结果里 Reused 为真且点位身份相同；不同请求键各自独立。
6. 手动点不计入计划统计：计划点数与计划完成数只数计划点，手动点单独计数，手动执行完成不得抬高计划完成数。
7. Claim 只对未领取点生效，重复领取返回 ErrPointInFlight，已完成点返回 ErrPointDone；领取不改变人工标记与请求键。
8. Complete 只对已领取点生效，未领取就完成返回 ErrPointNotClaimed；完成后记录结果，再次完成返回 ErrPointDone。
9. RequestKey 对同一计划号与名义时刻给出稳定且非空的键，不同计划号或不同名义时刻必须得到不同的键。
10. Snapshot 保存点位身份、类型、状态、人工标记、请求键与排队序；Restore 恢复后 Points、Stats 与按请求键的去重结果必须与中断前一致，坏快照返回 ErrSnapshotInvalid。
11. 同一计划号与名义时刻在任意路径下只允许一次执行：未领取时只加标记，领取后只跑一次，完成后的手动触发另开手动点，不得覆盖原点结果。

硬约束有三类：同一计划号与名义时刻只允许一次执行；未领取计划点只加人工标记并提升排队序，不新建点；已完成点之后的手动触发必须新建独立身份手动点，手动点不计入计划统计。手动触发会被多个入口并发调用，同一请求键在并发下也只能落成一个点；标记、领取、完成与快照恢复在同一临界区内完成，读取不得看到半更新的点位。

验收：`go test ./...` 全部用例通过，不改测试、不跳过、不按固定输入写死返回值。并发同键触发与快照恢复请自行验证，交付实现与跑测输出；所有改动只保留在本模块目录内，不外溢。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的用例
