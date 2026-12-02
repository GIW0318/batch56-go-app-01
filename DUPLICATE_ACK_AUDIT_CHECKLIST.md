# 围栏事件台账 · 重复回执核对清单与版本衔接说明

- 任务：`batch56-go-app-geo-09`（季度审计围栏记录修复）
- 实现文件：`geo_event_version_ledger.go`（包名 `task`，模块路径 `gsb/batch56-go-app-geo-09` 不变）
- 测试：`tests/test_geo_event_version_ledger_test.go` 原样未改，15 条用例全部通过
- 交付物：本清单 + 台账实现；下文表格中的事件标识、键、计数均由实现按确定性序号生成并经跑测核对

## 1. 台账口径一览

- 幂等键统一为四段，顺序固定：`设备ID|围栏ID|方向|状态版本`，例如 `VEH-JING-A1024|F-GATE-07|enter|1`，由 `ExplainKey(EventDraft)` 与 `EmitEvent` 内部同一函数生成，口径完全一致。
- 入参校验：设备、围栏、方向任一为空，或 `StateVersion < 1`，返回包装的 `ErrInvalidEvent`；方向不是 `enter`/`exit` 返回包装的 `ErrInvalidDirection`。
- 投递分类（全部在同一把 `sync.Mutex` 临界区内完成“查键—判定—写入”）：
  - 键已存在 → `Duplicate=true`，累计该键重复次数，返回首次有效事件，不新增记录。
  - 键为新、且版本等于当前前沿版本但方向不同 → `ErrVersionConflict`，整条拒绝，当前态不变。
  - 版本高于当前前沿（含版本跳跃）→ `Created=true`，追加事件并推进当前态；不补造中间版本，跳跃不记重复。
  - 版本低于当前前沿且键为新 → `Stale=true`，只把 `Evidence` 追加到 `FenceState.Evidence`，方向、版本、当前事件标识均不变。
  - 版本低于当前前沿但键正是某条已生效旧事件的键（缓存重放）→ 走幂等重复，返回原事件。
- 撤销只追加：`ReverseEvent` 新增一条方向相反的反向事件（`ReverseOf` 指向原事件、`Reason` 记录原因），原事件保留并置 `reversed`；不删除、不回滚、不清证据、不删回执；同一原事件重复撤销返回 `ErrAlreadyReversed`，空原因返回 `ErrInvalidReason`。
- 只读查询：`ReplayEvent` 不改变当前态与回执；`ListEvents` 按 `(StateVersion, EventID)` 稳定排序；`EventCount` 统计全部有效事件（含反向事件），不含仅挂证据的晚到记录。

## 2. 重复回执核对清单（值班同学逐项打勾）

### 2.1 核对步骤

- [ ] **C1 键口径**：对每一页围栏记录用 `ExplainKey` 复算幂等键，确认四段齐全且为 `设备|围栏|enter/exit|版本`；被 `ErrInvalidEvent`/`ErrInvalidDirection` 拒收的草稿不得进入台账。
- [ ] **C2 键-事件对上**：`ListDuplicates()` 中每条 `DuplicateRecord.Key` 都能在 `ListEvents(deviceID, fenceID)` 或 `ReplayEvent(EventID)` 中找到 `EventID`，且事件的设备、围栏、方向、版本与键四段一致。
- [ ] **C3 重复投递次数**：同一键首次 `EmitEvent` 为 `Created=true`；其后每次同键投递为 `Duplicate=true` 且返回的 `EventID` 不变；`DuplicateRecord.Count` 等于“首次之后的重复到达次数”（不含首次）。
- [ ] **C4 有效事件唯一**：同一幂等键在 `ListEvents` 中只有一条正向有效事件；并发同一键 16 路投递时 `Created` 恰为 1（见 `TestConcurrentEmitCreatesSingleEvent` 与 `-race` 自验）。
- [ ] **C5 回执按下游去重**：对每个 `EventID`，`AckEvent(id, downstream)` 的返回值是登记后的**不同下游数量**；同一下游重复回执计数不增长，`AckCount(id)` 与下游集合大小一致。
- [ ] **C6 并发回执**：8 路并发对同一事件回执同一下游后，`AckCount` 必须为 1（`TestAckEventConcurrentSameDownstream`，`-race` 通过）。
- [ ] **C7 异常回执**：空下游身份 `AckEvent(id, "")` 返回 `ErrInvalidAck`；未知事件 `AckEvent`/`AckCount`/`ReplayEvent`/`ReverseEvent` 返回 `ErrEventUnknown`。
- [ ] **C8 重放无污染**：任意次 `ReplayEvent` 后，`GetEventState` 与 `AckCount` 不变；已撤销事件重放返回 `State="reversed"`，反向事件可重放且其 `Reason` 可查。
- [ ] **C9 撤销链完整**：撤销后原事件仍在 `ListEvents` 中且 `State="reversed"`、`Evidence` 未清空、原 `AckCount` 不变；反向事件具备相反方向、`ReverseOf=原ID`、非空 `Reason`；第二次撤销返回 `ErrAlreadyReversed`。
- [ ] **C10 晚到不改态**：低版本晚到返回 `Stale=true`；`GetEventState` 的方向/版本/`EventID` 不变，仅 `Evidence` 增加；`EventCount` 不增加。
- [ ] **C11 排序与总数**：`ListEvents` 严格按版本升序、同版本按事件标识升序；`EventCount = 正向有效事件数 + 反向事件数`。
- [ ] **C12 测试闸门**：在任务包目录执行 `go build ./...`、`go vet ./...`、`gofmt -l .`（无输出）、`go test ./... -count=1`（15/15 通过）、`go test ./... -count=1 -race`（通过）；`tests/` 下测试文件与初始提交逐字一致。

### 2.2 三类“重复”的可复核计数位置

| 重复类型 | 记账位置 | 核对接口 | 计数含义 | 重复发生时的行为 |
| --- | --- | --- | --- | --- |
| 同键重复投递 | 台账内 `dupCount[key]` | `ListDuplicates()` | 首次有效事件之后的重复到达次数 | 返回原事件 `Duplicate=true`，`Count+1`，不新增事件 |
| 同事件同下游重复回执 | `acks[eventID]` 下游集合 | `AckEvent` 返回值、`AckCount(eventID)` | 已回执的不同下游身份数 | 集合幂等写入，计数不增 |
| 同原事件重复撤销 | `reversedBy[originalEventID]` 链接 | `ReverseEvent` 错误、`ListEvents` | 撤销链接是否已存在（0/1） | 第二次返回 `ErrAlreadyReversed`，不追加第二条反向事件 |

### 2.3 核对工作表（按审计页逐键填写）

| 幂等键 `设备\|围栏\|方向\|版本` | 台账 EventID | 重复投递次数 `ListDuplicates.Count` | 不同下游数 `AckCount` | 下游回执身份清单 | 撤销链接（原ID→反向ID/原因） | 核对结论 |
| --- | --- | --- | --- | --- | --- | --- |
| （示例）`VEH-JING-A1024\|F-GATE-07\|enter\|1` | `geo-evt-000001` | 2 | 2 | `downstream-region-stats`、`downstream-billing`（`region-stats` 重复 1 次已去重） | 无 | 台账仅 1 条有效进场；下游若计两次属下游未按键/EventID 去重，凭本表单出具凭证 |
|  |  |  |  |  |  |  |
|  |  |  |  |  |  |  |

### 2.4 已填样例：同一辆车同一次进场被下游计两次

按事故页数据在空台账上复跑（输出为实现真实返回）：

1. 首次投递 `EventDraft{DeviceID:"VEH-JING-A1024", FenceID:"F-GATE-07", Direction:"enter", StateVersion:1, Evidence:"gps-001"}`
   - `ExplainKey` → `VEH-JING-A1024|F-GATE-07|enter|1`
   - `EmitEvent` → `Created=true`，`Event.EventID=geo-evt-000001`，`State=emitted`。
2. 同一草稿再投递两次（对应同一进场的重复页面/重投）：两次均 `Duplicate=true`，`Event.EventID` 始终为 `geo-evt-000001`。
3. 回执记账：`AckEvent("geo-evt-000001","downstream-region-stats")` → `1`；`AckEvent(...,"downstream-billing")` → `2`；再次 `AckEvent(...,"downstream-region-stats")` → 仍为 `2`。
4. 核对读数：`AckCount("geo-evt-000001")=2`；`ListDuplicates()` → `[{Key:"VEH-JING-A1024|F-GATE-07|enter|1", EventID:"geo-evt-000001", Count:2}]`；`ListEvents("VEH-JING-A1024","F-GATE-07")` 仅 1 条。

结论：台账侧“一次进场、一条有效事件、两个不同下游回执”，重复页面与重复回执均被幂等层吸收；下游统计若出现两次，应以本清单的键与 EventID 为凭证去重。

## 3. 低版本晚到前后的当前态对照（事故三修复口径）

复现 `TestLowerVersionOnlyUpdatesEvidence` 的时间线（设备 `dev-1`、围栏 `fence-1`）：

| 序 | 到达草稿 | 分类 | 台账动作 |
| --- | --- | --- | --- |
| 1 | `{dev-1, fence-1, enter, v1, "gps-a"}` | `Created` | 事件 `geo-evt-000001`，前沿推进到 `enter/v1` |
| 2 | `{dev-1, fence-1, exit, v2, "gps-b"}` | `Created` | 事件 `geo-evt-000002`，前沿推进到 `exit/v2` |
| 3 | `{dev-1, fence-1, exit, v1, "gps-late"}`（离线点位补报，低版本、键 `dev-1\|fence-1\|exit\|1` 此前未成为有效事件） | `Stale` | 仅把 `gps-late` 挂到当前状态证据桶 |

**晚到前 `GetEventState("dev-1","fence-1")`：**

| 字段 | 值 |
| --- | --- |
| `Direction` | `exit` |
| `StateVersion` | `2` |
| `EventID` | `geo-evt-000002` |
| `Evidence` | `[]` |

**晚到投递返回 `EmitResult`：** `{Event: geo-evt-000002, Created:false, Duplicate:false, Stale:true}`。

**晚到后 `GetEventState("dev-1","fence-1")`：**

| 字段 | 晚到前 | 晚到后 |
| --- | --- | --- |
| `Direction` | `exit` | `exit`（不变，不会被旧版本改回 `enter`） |
| `StateVersion` | `2` | `2`（不变，不回退到 1） |
| `EventID` | `geo-evt-000002` | `geo-evt-000002`（不变） |
| `Evidence` | `[]` | `["gps-late"]`（晚到证据按到达顺序追加） |

同期台账：`EventCount()=2`（晚到记录不是有效事件，不计数）；`ListEvents` 仍为两条且顺序为 `geo-evt-000001`（v1/enter/gps-a）、`geo-evt-000002`（v2/exit/gps-b）。若继续到达第二条低版本补报 `exit/v1 "gps-late-2"`，证据桶变为 `["gps-late","gps-late-2"]`，前沿依旧 `exit/v2/geo-evt-000002`。

补充边界：若晚到的不是“新的低版本键”，而是已生效旧事件本身的缓存重放（例如 `{dev-1,fence-1,enter,v1,"gps-a"}`，键 `...|enter|1` 已绑定 `geo-evt-000001`），则走幂等重复路径：`Duplicate=true`、返回 `geo-evt-000001`、该键重复次数加一，同样不触碰当前态。两条路径共同保证“离线补报和缓存重放都不能改写当前方向与版本”，区域统计只需按有效前进事件与反向事件重算，不会被旧版本回拉。

## 4. 设备重装后的版本衔接说明

`EventDraft` 没有设备安装纪元（epoch）字段，幂等身份只有四段键；因此台账对“重装后版本从零开始”的衔接口径是：**存储按键与事件标识只追加、不覆盖；当前前沿始终以同一设备围栏上的最高状态版本为准；历史事件永远按其原始版本可查。** 校验层拒绝 `StateVersion<1`，所以重装后计数器的第一个合法版本是 `1`（题面“从零”对应计数原点，落账版本从 1 起）。

时间线样例（设备 `DEV-REINSTALL-9`、围栏 `F-GATE-1`，空台账起算，ID 为确定性序号）：

| 阶段 | 投递草稿 | 结果 | 台账/当前态变化 |
| --- | --- | --- | --- |
| 旧安装链 | `enter v1 "old-gps-1"` | `Created` → `geo-evt-000001` | 前沿 `enter/v1/000001` |
| 旧安装链 | `exit v2 "old-gps-2"` | `Created` → `geo-evt-000002` | 前沿 `exit/v2/000002`，历史高水位 2 |
| 重装后新链 | `enter v1 "new-gps-1"` | `Duplicate`，返回 `geo-evt-000001` | 四段键与旧 v1 完全相同 → 幂等合并，旧记录不被覆盖；该键 `Count=1` |
| 重装后新链 | `exit v2 "new-gps-2"` | `Duplicate`，返回 `geo-evt-000002` | 同上，旧 v2 保留；该键 `Count=1` |
| 重装后新链 | `enter v3 "new-gps-3"` | `Created` → `geo-evt-000003` | 版本 3 高于高水位 2，直接推进（允许跳跃，不补造中间事件） |
| 新链低版本异键补报 | `exit v1 "reinstall-low-diff"` | `Stale` | 仅追加证据；当前态仍为 `enter/v3/geo-evt-000003` |

衔接结果核对：

- `GetEventState("DEV-REINSTALL-9","F-GATE-1")` → `{Direction:"enter", StateVersion:3, EventID:"geo-evt-000003", Evidence:["reinstall-low-diff"]}`，即“当前态以较高版本为准”。
- `ListEvents` 稳定排序为 `geo-evt-000001`(v1/enter/old-gps-1)、`geo-evt-000002`(v2/exit/old-gps-2)、`geo-evt-000003`(v3/enter/new-gps-3)；旧安装链事件按原版本完整可查，`EventCount=3`（两次重装起点重放是重复、一条低版本异键是补证据，均不产生新事件）。
- 若重装后的新链一路跑到超过旧高水位的版本，后续元组按正常前进规则建事件；若新链低版本元组与旧键同四段，幂等层判定为同一业务事件的重放并累计重复，绝不出现“新 v1 覆盖旧 v1”或“当前态被拉回 v1”。

## 5. 误判撤销的审计链修复（事故二口径）

样例（设备 `VEH-JING-B2048`、围栏 `F-GATE-09`）：

1. 原事件 `enter v1 "gps-misjudged"` → `geo-evt-000001`；下游 `downstream-audit` 回执后 `AckCount=1`，重放 `State=acked`。
2. `ReverseEvent("geo-evt-000001", "GPS 漂移误判进门，季度审计复核撤销")` → 反向事件 `geo-evt-000002`：`Direction=exit`（与原方向相反）、`StateVersion=1`（挂在同一版本链位置）、`ReverseOf=geo-evt-000001`、`Reason` 为撤销原因、`Evidence` 沿用原 GPS 依据。
3. 撤销后：原事件 `ReplayEvent` 返回 `State=reversed`、`Evidence="gps-misjudged"` 未清空、`EventID` 不变；`AckCount("geo-evt-000001")` 仍为 1（原回执记录保留）。
4. 保护：再次 `ReverseEvent` 同一原事件 → `ErrAlreadyReversed`；空/空白原因 → `ErrInvalidReason`；未知事件 → `ErrEventUnknown`。
5. `ListEvents` 按 `(版本, 标识)` 返回 `geo-evt-000001`(v1/enter/reversed) 与 `geo-evt-000002`(v1/exit/emitted/ReverseOf=000001)，审计链在撤销当天不断点。

反向事件的版本链口径（对应行为边界 11）：反向事件携带被撤销链接的状态版本参与 `ListEvents` 排序与历史链，但它不是 `EventDraft` 投递，**不写入四段幂等键索引、不推进版本前沿、不参与同版本冲突判定**；其唯一身份是 `EventID` 加 `ReverseOf` 链接。因此反向事件不会与后续正向事件撞四段键，也不会让下一次进门被误判成重复：例如 `enter v1`→`exit v2` 后撤销 v1 产生 `exit v1` 反向事件，随后真正的下一次进门 `enter v3` 仍返回 `Created=true` 与全新 `EventID`，且 `DedupeEvent(enter/v3)=false`。该序列已在临时同包 harness 中以 `-race` 跑通（harness 验证后已删除）。

## 6. 并发与复核保障

- 台账仅含一把 `sync.Mutex`，`EmitEvent` 的键查询/重复登记/事件写入/前沿推进、`AckEvent` 的集合写入、`ReverseEvent` 的链接追加与原事件标记、各查询的快照读取均在该锁内；并发投递同一幂等键由“查键+建事件”原子临界区保证只产出一条有效事件。
- 所有读出返回值拷贝（`GeoEvent` 为值拷贝，`FenceState.Evidence` 与 `ListEvents`/`ListDuplicates` 为新切片），调用方无法反向改写台账内部状态。
- 已执行验证：`go build ./...`、`go vet ./...`、`gofmt -l .`（无输出）、`go test ./... -count=1` 全部通过；`go test ./... -count=1 -v` 15 条用例逐条 `PASS`；`go test ./... -count=1 -race` 通过；官方并发用例以 `-count=20 -race` 重复运行稳定。另用临时同包 harness 跑通本文第 2–5 节全部叙事场景（含 16 路并发同键仅 1 条 Created、重装衔接、反向链衔接），验证后已删除，交付树只保留原始 `tests/` 测试文件。

## 7. 验收命令

```bash
cd /home/cat/feedback/uid65600
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1
go test ./... -count=1 -v
go test ./... -count=1 -race
```

实测结果：`gofmt -l .` 无输出；`go build`/`go vet` 无告警；`go test ./... -count=1` 输出 `ok gsb/batch56-go-app-geo-09/tests`（根包无测试文件）；15 条既有用例全部 `--- PASS`；`-race` 下 `ok`。`tests/test_geo_event_version_ledger_test.go` 未做任何修改。
