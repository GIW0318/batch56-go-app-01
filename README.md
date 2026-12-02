# batch56-go-app-calendar-08 / calendar_mirror_partition

模块路径：`gsb/batch56-go-app-calendar-08`
包名：`task`
实现文件：`calendar_mirror_partition.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-calendar-08` 导入实现）

## 题面

外部日历集成联调第一天就出了两个事故：对方把测试日历清空，本地同事手建的三个评审日程跟着消失；同一条外部会议被拉取两次，本地出现两张一模一样的卡片，改一张另一张不动。联调同学还发现，重建镜像时对方推来的增量被直接丢弃，事后没人说得清哪些字段归外部、哪些归本地；有同事把一条镜像会议改成本地日程，第二天外部删除该会议，本地记录又被墓碑覆盖。范围是模块 gsb/batch56-go-app-calendar-08 的 calendar_mirror_partition.go，包名 task，类型 CalendarMirrorPartitionSync，负责外部绑定、镜像分区、增量应用与镜像重建。

公开入口：
NewCalendarMirrorPartitionSync() *CalendarMirrorPartitionSync
BindCalendar(partitionID, externalCalendarID string) error
AddLocalEvent(partitionID string, event LocalEvent) (Event, error)
ImportSnapshot(partitionID string, events []ExternalEvent) (ImportReport, error)
ApplyDelta(partitionID string, deltas []ExternalEvent) (ApplyReport, error)
DeleteMirrored(partitionID, externalID string) error
RebuildMirror(partitionID string, snapshot []ExternalEvent) (RebuildReport, error)
ExplainOwnership(partitionID, localID string) (OwnershipReport, error)
GetSyncState(partitionID string) (SyncState, error)

要落地的行为：
1. 分区先绑定外部日历，一个分区只绑一个，重复绑同一日历幂等，换绑返回 ErrAlreadyBound，空标识返回 ErrInvalidPartition。
2. 事件分镜像与仅本地两类，仅本地事件不参与外部覆盖与删除；ListLocalOnly 只列仅本地，ListEvents 连墓碑一起列，顺序按本地标识稳定排列。
3. 外部标识加来源修订唯一确定一条镜像事件：同修订重复拉取只留一条，修订更大才覆盖，修订更小丢弃，不得生成第二条本地记录。
4. 覆盖只动标题、开始、结束、备注四个白名单字段，本地颜色与提醒保持不变；外部事件缺字段时按空值覆盖，不做本地猜测。
5. 外部删除只作用于镜像事件并生成墓碑，重复删除幂等，仅本地事件不受影响；已转成本地的事件，外部再删同一外部标识不生成墓碑。
6. 镜像事件可转成本地事件，转换后归属变为仅本地；转换后再同步，外部更新不得覆盖该事件。
7. 重建镜像按外部全量快照在分区内原子替换，保留全部仅本地事件，快照里没有的镜像事件被移除，不得把仅本地事件当孤儿删掉。
8. 重建前先整体校验快照，事件缺标识或结束早于开始返回 ErrInvalidSnapshot，校验失败时原分区一条不动；重建未完成前不得暴露半成品分区。
9. 增量在重建期间不得写进半成品分区，要么在重建完成后应用、要么按可重试错误拒绝，由调用方重放。
10. ExplainOwnership 给出归属、外部标识、修订、是否墓碑与原因；GetSyncState 给出镜像、仅本地、墓碑三类计数与分区状态。
11. 查询返回副本，读取不得看到半步更新；同一分区连续两次查询结果一致，来源修订与外部标识的组合在任何路径下都只能对应一条镜像事件。

硬约束：外部标识加来源修订唯一确定镜像事件，重复拉取幂等；仅本地事件不参与外部覆盖与删除；重建按分区原子替换，失败保留原分区；重建期间的增量不得写进半成品。

联调事件逐条列四列：归属、外部标识、修订、是否墓碑，本地手建的三条单独标出；再附一次失败重建后原分区未动的对照。go test ./... 的输出随材料一起交，实现只用标准库。

## 运行方式

```bash
go test ./...
```

也可在包目录执行 `go build ./...`、`go vet ./...`、`gofmt -l .` 做静态核对。

## 修复落地与联调材料

`calendar_mirror_partition.go` 为完整实现：`sync.RWMutex` 保护分区表；镜像事件以
`(ExternalID, Revision)` 做修订规则（同修订幂等、大修订白名单覆盖、小修订丢弃），
`mirrorByID` 只索引活跃镜像；转换为仅本地或手建带外部标识的事件会脱离镜像索引并
阻断后续外部写入/删除；`RebuildMirror` 先整体校验快照，再在私有 map 中组装新分区后
单次切换，仅本地事件原样保留。

事故重放与四列台账由 `walkthrough/main.go` 生成（仅标准库 + 本模块）：

```bash
go run ./walkthrough            # 输出四列台账、失败重建对照、并发校验
go test ./...                   # tests/ 15 个可见用例 + 根包 9 个补充用例
go test -race ./...             # 并发重建/增量路径竞态检测
```

随材料交付的输出位于 `artifacts/`：

- `artifacts/incident_material.md`：联调事件四列台账（三条本地手建评审单独标出）、
  失败重建前后指纹对照、清空日历重演与并发串行化校验。
- `artifacts/go_test_output.txt`：`go test ./...` 原始输出。
- `artifacts/go_test_verbose.txt` / `artifacts/go_test_race.txt`：全量用例明细与竞态结果。
- `artifacts/static_check.txt`：`gofmt -l .` 与 `go vet ./...` 结果。
