# batch56-go-app-geo-09

## 题面

季度审计翻出两页围栏记录：同一辆车的同一次进场，下游计了两次；另一页里误判撤销后原事件被整条删掉，审计链断在撤销那天。值班同学还发现一段离线点位补报后，旧版本事件把当前方向改了回去，区域统计跟着重算了一遍。事件台账落在 gsb/batch56-go-app-geo-09 的 geo_event_version_ledger.go，类型 GeoEventVersionLedger，包名 task。

需要提供：NewGeoEventVersionLedger() *GeoEventVersionLedger、ExplainKey(d EventDraft) (string, error)、EmitEvent(d EventDraft) (EmitResult, error)、DedupeEvent(d EventDraft) (bool, error)、AckEvent(eventID, downstream string) (int, error)、ReplayEvent(eventID string) (GeoEvent, error)、GetEventState(deviceID, fenceID string) (FenceState, error)、ListDuplicates() []DuplicateRecord、ReverseEvent(eventID, reason string) (GeoEvent, error)、ListEvents(deviceID, fenceID string) []GeoEvent、AckCount(eventID string) (int, error)、EventCount() int。

行为与边界：
1. 幂等键由设备、围栏、方向与状态版本四段组成，任一为空或方向不是 enter/exit、版本小于 1 时拒绝；ExplainKey 返回同一口径的键，四段缺一不可。
2. 只有状态版本大于当前版本才生成新事件并推进当前态；同版本同方向重复到达只登记重复，返回原有事件，不新增记录。
3. 同版本不同方向视为冲突，整条拒绝且不改当前态；版本跳跃按新版本直接推进，不补造中间事件，也不把跳跃记成重复。
4. 低于当前版本的事件晚到时只把证据挂到当前状态上，不新增有效事件，也不回退方向与版本；离线补报和缓存重放都走这条路径。
5. DedupeEvent 只查询幂等键是否已存在，不生成事件、不推进版本；ListDuplicates 按重复次数累计同一键，键与事件标识要能对上。
6. 下游回执按事件键记账，同一下游重复回执不重复计数；AckEvent 返回当前不同下游数量，未知事件报错，空下游身份同样报错。
7. ReplayEvent 只读重放历史事件供审计核对，不改变当前态、不增加回执；已撤销事件同样可重放，重放次数不计入回执。
8. 误判撤销只追加反向事件：原事件保留并标记已撤销，反向事件记录被撤销的事件标识与撤销原因，两条都可查，原事件编号不变。
9. 反向事件不删除原回执记录；同一事件重复撤销报错，撤销原因不得为空，撤销不能把原事件的证据清空。
10. 设备重装后状态版本从零重新开始时，旧版本事件与新版本事件不得互相覆盖，当前态以较高版本为准，历史事件仍按原版本可查。
11. 反向事件是否占用状态版本、是否参与下一次方向判定按同一版本链处理，不得与后续正向事件撞键，也不得让下一次进门被误判成重复。
12. ListEvents 按状态版本与事件标识稳定排序；EventCount 统计全部有效事件，含反向事件，不含仅补证据的晚到记录。

硬约束：事件生成、重复登记、回执与撤销在同一把锁内完成，并发投递同一幂等键只能产出一条有效事件；低版本晚到不得改写当前态；撤销只追加、不删除、不回滚；重复回执与重复撤销的计数必须可复核。

交付事件台账实现与一份重复回执核对清单，附上低版本晚到前后的当前态对照和设备重装后的版本衔接说明；go test ./... 的既有检查须全部通过，测试文件保持原样。

## 运行方式

在任务包目录执行：

```bash
go build ./...
go vet ./...
go test ./... -count=1
go test ./... -count=1 -v
```

模块路径 `gsb/batch56-go-app-geo-09`，包名 `task`，源文件 `geo_event_version_ledger.go`。
