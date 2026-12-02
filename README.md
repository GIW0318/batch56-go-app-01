# batch56-go-app-geo-10 / geo_fence_version_rollover

模块路径：`gsb/batch56-go-app-geo-10`
包名：`task`
实现文件：`geo_fence_version_rollover.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-geo-10` 导入实现）

## 题面

围栏切换事故单上贴着四行记录：同一台车在旧规则下进场，接收时间落在新规则生效后，整段被归到新版本；离线补点未按设备时刻排序，跨版本的一进一出压成一条；重叠围栏在同一时刻各发主事件，到访量翻倍；重复补点让同一时刻计了两次。

问题落在模块 `gsb/batch56-go-app-geo-10` 的文件 `geo_fence_version_rollover.go`，包名 `task`，核心类型 `GeoFenceVersionRollover`，负责规则版本、点位归属、进出事件与补点合并。

关键入口：
`NewGeoFenceVersionRollover(lateWindow int64) *GeoFenceVersionRollover`
`CreateVersion(versionID, fenceID string, priority int, effectiveAt int64) (FenceRuleVersion, error)`
`ActivateVersion(versionID string) (FenceRuleVersion, error)`
`RetireVersion(versionID string) (FenceRuleVersion, error)`
`IngestPoint(p Point) (IngestResult, error)`
`BackfillPoints(deviceID string, points []Point) (BackfillResult, error)`
`EvaluateCrossing(deviceID, fenceID string, from, to int64) ([]FenceEvent, error)`
`ExplainAttribution(deviceID, fenceID string, deviceTime int64) (AttributionExplanation, error)`
`ListEvents(deviceID string) []FenceEvent`
`ListVersions(fenceID string) []FenceRuleVersion`
`EventCount() int`
`Snapshot() ([]byte, error)` 与 `Restore(data []byte) error`

需要落地的行为：

1. 版本：CreateVersion 建草稿，标识为空、优先级为负、生效时刻非正返回 ErrInvalidVersion，重复编号返回 ErrVersionExists；ActivateVersion 只收草稿并退役同围栏旧版本；RetireVersion 只收生效中版本，未知编号返回 ErrVersionNotFound，其余状态返回 ErrVersionState。
2. 选择：按设备时刻取不晚于它的最新非草稿版本，退役版本仍服务历史；无版本返回 ErrFenceUnknown 且整点不落账，接收时刻不参与。
3. 迟到：设备为空、时刻非正、接收早于设备、在内却无围栏编号返回 ErrInvalidPoint；接收差超窗只留证据，不产生事件也不推进时间线。
4. 推进：IngestPoint 早于该设备已处理时刻返回 ErrOutOfOrder；同一时刻落在多个围栏时分别产生候选。
5. 幂等：设备、围栏、设备时刻相同的重复上报只留一条事件并返回 Duplicate，不计数，即使该时刻早于设备最新处理时刻也按幂等返回；并发重复同样只产生一条。
6. 主事件：同一时刻多围栏都有事件时只留当前版本优先级最高的一条，其余为旁路；同优先级按围栏编号排序，主事件 confirmed，旁路 bypassed。
7. 方向：相邻点位在内状态翻转决定 enter 或 exit；首点在内记 enter；移出全部围栏时关闭此前在内的每个围栏。
8. 拆段：连续在场跨版本时按版本拆段，段间补一条 segment 记录，不重复记 enter，段序号从一递增。
9. 补点：BackfillPoints 先按设备时刻升序再逐点判定，结果带回排序时刻；批次内重复三元组计入 Duplicates，不二次生成。
10. 超窗：接收与设备时刻差超窗的补点只登记 Evidence，计入 OutOfWindow，不产生事件、不推进在场。
11. 解释：ExplainAttribution 返回命中版本、状态、优先级、包含该时刻的归属段与原因，无版本返回 ErrFenceUnknown；EvaluateCrossing 按时刻与编号排序，起止倒置返回 ErrInvalidPoint。
12. 快照：Snapshot 导出，Restore 校验后整体替换，非法载荷返回 ErrInvalidSnapshot；两次导出逐字节一致，恢复后版本、事件、在场与幂等索引都要还原；ListVersions 按生效时刻与编号排序，EventCount 统计全部事件含旁路与拆段。

硬约束三处：版本切换、点位判定、幂等登记与快照导出在同一临界区完成，并发重复上报只留一条事件，快照不得读到半更新台账；三元组无论实时还是补点重复到达都只算一次，补点排序后结果与到达顺序无关；恢复后的版本、事件、在场与幂等索引必须与导出时一致，两次导出逐字节相同。

判定标准落在两件事上：一是既有 15 条用例逐条通过且测试文件原样不动；二是同一批点位乱序补传两遍、再八路并发重复上报同一时刻，两次得到的事件条数与主事件归属完全一致。实现之外附跑测记录与一页口径说明，写清版本选择、拆段时点与超窗证据的边界。

## 运行方式

在任务包目录执行：

```bash
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1
go test ./... -count=1 -v
```

模块路径 `gsb/batch56-go-app-geo-10`，包名 `task`，源文件 `geo_fence_version_rollover.go`。
