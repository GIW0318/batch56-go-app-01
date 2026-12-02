# batch56-go-app-scheduler-07 / scheduling_shard_reassign

模块路径：`gsb/batch56-go-app-scheduler-07`
包名：`task`
实现文件：`scheduling_shard_reassign.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-scheduler-07` 导入实现）

## 题面

周三凌晨的批处理交接班上，值班员发现分片作业的进度条一直显示 87%，可实际只剩一个分片在跑；把失联执行者名下的分片重新分出去以后，那几片又从零开始跑，已经处理过的数据被重复计费，迟到回报的结果还把新执行者刚提交的进度覆盖掉了。跨机器重试与人工补跑同时进行时，账面进度看着快满了，真正落地的区间却缺了一截，第二天对账只能靠人肉翻日志。范围是模块 gsb/batch56-go-app-scheduler-07 的 scheduling_shard_reassign.go，包名 task，类型 SchedulingShardReassign，负责分片划分、执行者分配、检查点提交与失联重分配。

公开入口：
NewSchedulingShardReassign(maxReassigns int) *SchedulingShardReassign
PlanShards(total int64, shardCount int) ([]Shard, error)
AssignWorker(shardID int, workerID string) (Assignment, error)
CommitCheckpoint(shardID int, workerID string, generation int, offset int64) error
HandleLost(workerID string) []int
Reassign(shardID int, workerID string) (Assignment, error)
RejectLate(shardID int, generation int, offset int64) error
Progress() (float64, error)
Shards() []Shard
Snapshot() ([]byte, error)
Restore([]byte) error

要修好的行为：
1. 分片按总量与分片数切成连续左闭右开区间，首片从 0 起、相邻片首尾相接、总量必须被完整覆盖；总量非正、分片数非正或分片数大于总量返回 ErrInvalidShardPlan。
2. 分片初始为 pending，分配后进入 assigned，返回本次分配代际、续跑起点与分片右端，首次分配代际为 1；空执行者标识返回 ErrEmptyWorker，分片号越界返回 ErrShardNotFound。
3. 检查点只能由当前分配的执行者按当前代际提交，其他执行者提交返回 ErrNotAssigned，代际不符返回 ErrStaleGeneration。
4. 检查点只能前进，回退返回 ErrCheckpointRegression 且不改变已提交值；越过分片右端返回 ErrCheckpointOutOfRange；提交到右端时分片进入 done，再提交返回 ErrShardFinished。
5. 重分配打开新代际并让代际加一，返回的续跑起点是本分片已提交的检查点而不是零；对仍在执行中的分片也允许直接接管，接管后旧代际的执行者再提交一律按迟到拒绝。
6. 执行者失联时只列出该执行者名下尚未完成的分片，已完成分片不回到待分配；其他执行者的分片不受影响。
7. 迟到结果按分配代际裁决：代际落后返回 ErrStaleGeneration 且不推进进度；代际仍是当前时按其偏移推进，行为与检查点一致。
8. 总进度按各分片进度的最小值报告，不求和、不取平均；所有分片完成时进度为 1。
9. 分片重分配次数有上限，达到上限后再分配返回 ErrReassignLimit，分片不会被悄悄分给第三个执行者。
10. 快照要保存分片区间、检查点、执行者与代际，恢复后可以按原代际继续提交检查点，不能把代际重置为 1。
11. 重分配次数用尽仍未完成的分片如何收尾、检查点已提交的执行者失联后该检查点是否仍可被新执行者信任，这两处要在交付说明里给出明确取舍；总进度遇到尚未分配的分片时按零还是按未知报告也要写清。

硬约束：分配、检查点提交与重分配在并发下必须原子，多个执行者同时争用同一分片时只能有一个代际胜出，快照不能拍到半次分配；检查点以已提交值为界，任何路径都不得让进度倒退；每个分片的分配代际只增不减，旧代际的回调不得作用于新分配。

收尾标准是 go test ./... 的 15 条用例全部通过，测试不得改动或跳过，也不能按固定输入写死；并发提交与快照恢复由你自行验证。交付源码、跑测记录，以及一页分片代际与进度口径说明，所有实现只用标准库。
## 运行方式

```bash
go test ./...
```

也可在包目录执行 `go build ./...`、`go vet ./...`、`gofmt -l .` 做静态核对。
