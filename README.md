# batch56-go-app-geo-06 / geo_cell_partition

模块路径：`gsb/batch56-go-app-geo-06`
包名：`task`
实现文件：`geo_cell_partition.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-geo-06` 导入实现）

## 题面

季度容量评审会上，区域看板投在大屏上：同一条城市边界两侧的点，在两个分区各统计一次，合计比原始点位多七十多个；扩容把一个大区拆成两个之后，上个月的历史曲线整段重算，与月初报表对不上；值班同学还发现，迁移刚发下去那几分钟，同一批新点在不同查询里一会儿落旧分区、一会儿落新分区。问题落在模块 `gsb/batch56-go-app-geo-06` 的文件 `geo_cell_partition.go`，包名 `task`，核心类型 `GeoCellPartitionAssigner`，负责单元格编码、前缀归属、分区扩缩容与按版本冻结的聚合。

关键方法签名：
NewGeoCellPartitionAssigner(opts AssignerOptions) (*GeoCellPartitionAssigner, error)
EncodeCell(lat, lon float64) (string, error)
AddPartition(partitionID string) (Partition, error)
ActivatePartition(partitionID string) (Partition, error)
RetirePartition(partitionID string) (Partition, error)
AssignPrefix(prefix, partitionID string) (PrefixAssignment, error)
ExpandPrefix(prefix, partitionID string) (PrefixAssignment, error)
MigratePrefix(prefix, toPartitionID string) (Migration, error)
AssignPartition(lat, lon float64) (CellAssignment, error)
RecordEvent(eventID string, lat, lon float64, at int64) (Event, error)
AggregateByPartition() ([]AggregateRow, error)
ExplainCell(lat, lon float64) (CellExplanation, error)
ListPartitions() []Partition
GetPartitionVersion(partitionID string) (int64, error)

需要落地的行为：
1. 建分配器要求单元格位数在一到十二之间、最小前缀长度不超过单元格位数、前缀容量为正，否则返回 ErrInvalidOptions；EncodeCell 同一坐标稳定且长度等于位数，纬度或经度非法返回 ErrInvalidCoordinate。
2. 分区登记为规划态、版本零；激活后转生效态、版本从一计；重复登记返回 ErrPartitionExists，未知分区返回 ErrPartitionNotFound，规划态承接前缀返回 ErrPartitionNotActive。
3. 前缀只含小写字母与数字，长度在最小前缀长度与单元格位数之间，非法前缀返回 ErrInvalidPrefix；重复分配返回 ErrPrefixAssigned，分区不存在返回 ErrPartitionNotFound，占用超过前缀容量返回 ErrPrefixCapacity；前缀归属每次变化后该分区版本加一。
4. 点按最长匹配前缀归属，结果给出前缀、分区与版本；没有任何前缀匹配返回 ErrNoPartitionMatch，坐标非法返回 ErrInvalidCoordinate。
5. 一个点只归属一个分区：AssignPartition 只返回一条归属，边界上的点不会同时记到相邻分区；ExplainCell 按从长到短列出全部命中前缀，供复核用。
6. RecordEvent 到达时把分区与版本冻结写入，同一事件标识重复登记返回 ErrEventExists；未命中任何前缀的事件不落库。
7. ExpandPrefix 在分区已占区域内细化出更长前缀，要求存在属于同一分区的更短前缀，否则返回 ErrNoParentPrefix；细化后该分区版本加一。
8. MigratePrefix 只迁移一个已分配前缀，源分区与目标分区版本各加一，记下迁移前后分区与版本；前缀未分配返回 ErrPrefixNotAssigned，迁往原分区返回 ErrSamePartition，目标非生效态返回 ErrPartitionNotActive。
9. 迁移只改新点的归属，已记录事件仍按到达时的分区与版本保留；迁移与新点同时到达时，归属必须落在迁移前或迁移后的一个确定结果上，不得同一查询前后不一致；两个等长前缀都能匹配时的破平规则也要给出确定口径。
10. AggregateByPartition 按事件冻结的分区与版本分组计数，每行携带分区版本；迁移与细化后，旧版本行原样保留，新事件进新版本行。
11. 分配、记事件、迁移与聚合串行执行，并发登记同一点位得到同一归属，聚合总数等于事件条数；退役要求名下无前缀，否则 ErrPartitionHasPrefixes。

硬约束有三类：一是一个点只能归属一个分区，边界点不复制，聚合按事件发生时的分区版本冻结并携带版本号；二是迁移只影响新点，已记录事件不重算、不迁移；三是前缀表受容量硬顶，扩容只改前缀归属，不重算历史聚合。第 5、9 条按上述口径处理，不得用边界点双写或迁移后重算历史来替代。

复核时把边界点、迁移前后的聚合行与版本号摊在一页上，逐行核对没有重复计数；在模块目录跑通 go test ./...，并附一份前缀迁移对照表。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
