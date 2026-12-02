# 计划代际、物化与补跑版本关系

## 代际只增不改

每次 `PublishDefinition` 都在该计划的定义链末尾追加一代，版本号为当前链长度加一。
已发布代的 `EffectiveAt` 与 `Slots` 都保存为独立副本，`Versions`、`SelectDefinition`
以及发布返回值也都返回副本，因此调用方无法改写历史代。

选择某名义时刻生效的定义时，只考虑 `EffectiveAt <= NominalAt` 的代；其中取
`EffectiveAt` 最大的一代。若多个代在同一时刻生效，取版本号较大的代。这保证了
补跑跨过发布边界时，每个边界点仍按自己的名义时刻选版本。

## 物化如何钉住版本

`Materialize(planID, nominalAt)` 以 `(planID, nominalAt)` 为唯一键。第一次物化时，
按上述规则选代并把 `Version` 写入 `PlanPoint.PinnedVersion`；之后同一键再次物化
直接返回已有点。即使随后发布了生效时刻更早或相同的新代，旧点也不会被改写。
该钉住值随快照序列化和恢复保留。

`PlanStats` 只统计数据源中已有的物化点，即物化映射的键数量。补跑结果只存在于
`BackfillBatch.Results`，从不写入物化点映射，因此补跑、跳过点和新批次重放都不会
改变计划统计。

## 补跑如何隔离

`PlanBackfill` 为每批保存独立的 `BatchID`、计划、闭区间、步长、`Source`、
`Concurrency` 和状态，并在发布前校验区间、来源及 `1..MaxBackfillConcurrency`。
`RunBackfill` 在批次自己的名义时刻序列上逐点调用代选择，结果同时记录该点的
`Version` 与 `Slots`；没有可用代的点标记为 `Skipped`，原因固定为
`no_definition`。执行完成的批次不可再次执行。

旧批次是历史事实，不随后续发布回写；新批次会重新按最新定义链选择，因此曾因缺定义
跳过的名义时刻可以由新批次补跑。跳过清单通过 `SkipMissing` 单独读取，且不参与
`PlanStats`。

## 快照与并发

快照包含完整定义链、物化点和补跑批次结果，并带格式版本及 SHA-256 校验和。
`Restore` 先完整解析、校验并构建新状态，全部成功后才在锁内一次性替换；任何空快照、
校验失败或语义损坏都返回 `ErrSnapshotCorrupt`，原状态保持不变。

实例使用读写锁保护三张状态表。写操作持写锁完成整次更新，读取操作持读锁返回深拷贝，
因此发布、物化、补跑、读取与快照只能观察到更新前或更新后的完整状态。`RunBackfill`
整批持锁计算并提交，重复并发执行时仅一次成功，其余得到 `ErrBackfillCompleted`。

验证命令：

```text
go test ./... -count=1 -v
go test ./... -race -count=1
go vet ./...
gofmt -l .
```
