# 围栏版本归属口径说明（geo_fence_version_rollover）

模块 `gsb/batch56-go-app-geo-10`，包 `task`，实现文件 `geo_fence_version_rollover.go`。
本说明界定三件易争议边界：**版本选择、拆段时点、超窗证据**，并配套幂等与主事件口径。

## 1. 版本选择：只看设备时刻，接收时刻不参与

- 版本有 `draft / active / retired` 三态。`CreateVersion` 只建草稿：空编号、负优先级、`effectiveAt<=0` 返回 `ErrInvalidVersion`；编号重复返回 `ErrVersionExists`。
- `ActivateVersion` 只接受草稿：目标转 `active`，同围栏其余 `active` 版本转 `retired`。`RetireVersion` 只接受 `active`；未知编号 `ErrVersionNotFound`，其余状态 `ErrVersionState`。
- 设备时刻 `t` 的命中版本 = 同围栏内 `state != draft` 且 `effectiveAt <= t` 的版本中 `effectiveAt` 最大者（并列按 `VersionID` 降序，确定可复现）。
- **退役版本继续服务历史**：切换前设备时刻的事件仍归旧版本（`TestIngestPointSelectsVersionByDeviceTime`、`TestExplainAttributionReportsVersionForDeviceTime` 锁定）。
- 围栏在 `t` 无可命中的非草稿版本时返回 `ErrFenceUnknown`，该点整条不落账（不写事件、不推进时间线）。`ReceiveTime` 只用于迟到窗口，绝不参与版本选择——这正是事故单“接收时间落在新规则生效后，整段归新版本”的修复点。

## 2. 点位推进与拆段时点

- 在内集合以 `Inside=true` 时的 `FenceIDs` 为准（去重排序）；`Inside=false` 视为不在任何围栏。`Inside=true` 无围栏编号、设备为空、`DeviceTime<=0`、`ReceiveTime<DeviceTime` 均为 `ErrInvalidPoint`。
- 实时 `IngestPoint` 维护每设备高水位 `lastTime`：设备时刻严格早于已处理时刻返回 `ErrOutOfOrder`；但三元组幂等优先，已登记的 `(deviceID, fenceID, deviceTime)` 即使更早也按 `Duplicate` 返回。
- 方向由相邻点位在同一围栏上的在内状态翻转决定：不在→在记 `enter`（首点在内即 enter，段序号 1）；在→不在对每个关闭围栏各生成一条 `exit`（版本取当前在场段版本）。
- 本点仍在、但按设备时刻命中的版本与当前在场段版本不同时，在**该点的设备时刻**补一条 `segment`，段序号加一，**不重复记 enter**。
- **拆段时点边界**：锚点是“连续在场中第一个按设备时刻落入新版本的点位的 `DeviceTime`”（观测到跨版本的那个点），既不是新版本 `effectiveAt`，也不是接收时刻。例：旧版 `effectiveAt=1000`、新版 `effectiveAt=5000`；`t=2000` 进场归旧版第 1 段，`t=6000` 在场点产生 `segment(rule-v2, seg=2, time=6000)`，`t=7000` 离场归第 2 段。段区间按事件时间闭合衔接：第 1 段 `[enterTime, segmentTime]`，第 2 段 `[segmentTime, exitTime]`，未离场右端开放。
- `BackfillPoints` 先按 `DeviceTime` 升序排序（同刻用接收时刻、内外状态、围栏集合、证据确定性兜底），再走同一状态机；乱序补传结果只取决于点位多重集，与到达顺序无关。

## 3. 主事件与旁路

- 以 `(deviceID, DeviceTime)` 分组裁定：组内按“命中版本 `Priority` 降序 → `FenceID` 升序 → `EventID` 升序”排序，首条标 `primary/confirmed`，其余标 `bypass/bypassed`。
- 单事件组唯一记录即主事件；重叠围栏同刻两候选时高优先级围栏拥有主事件，低优先级留旁路（`TestOverlappingFencesProduceSinglePrimaryEvent`）。
- `EventCount` 统计**全部**事件（含旁路与拆段）；业务到访量应只计 `kind=primary`。

## 4. 超窗证据边界

- 迟到差 `delta = ReceiveTime - DeviceTime`（校验保证 `delta>=0`）。仅当 `delta > lateWindow`（严格大于；等于窗口不超窗）判超窗。
- 超窗点**只登记 Evidence**：进入 `BackfillResult.Evidence` 与台账证据册，`OutOfWindow`（同时回填 `Late`）加一；**不产生事件、不登记幂等三元组、不推进 `lastTime`/在场、不触发拆段**。实时 `IngestPoint` 同口径返回 `IngestResult.Late=true`。
- 窗口判定在版本解析之后：引用无版本围栏仍返回 `ErrFenceUnknown`，属硬性错误而非证据。

## 5. 幂等、并发与快照

- 幂等键为 `deviceID + fenceID + deviceTime`，实时与补点共用 `eventIndex`；批次内重复三元组计入 `BackfillResult.Duplicates`。补点另有内容指纹册，保证同批点位乱序重复补传时状态机零推进、台账零增长。
- 所有公开方法共用一把 `sync.Mutex`，版本切换、点位判定、幂等登记、主事件裁定与快照导出在同一临界区完成；八路并发同一三元组只落一条事件，快照读不到半更新台账（`go test -race` 与 `cmd/verify-scenario` 验证）。
- `Snapshot` 导出带 magic/format 的确定性 JSON（版本按编号排序、事件按落账顺序、map 键 JSON 确定性排序）；`Restore` 先校验（magic、版本状态、事件/三元组唯一、事件引用版本存在）再整体替换，非法载荷返回 `ErrInvalidSnapshot` 且不改当前台账。恢复后版本、事件、在场、段序号、时间线高水位、幂等索引与证据册全部还原；同一状态两次导出逐字节一致。

## 6. 核验入口

- 15 条既有用例：`go test ./... -count=1 -v`（`tests/test_geo_fence_version_rollover_test.go` 原样未动）。
- 第二件判定标准：`go run ./cmd/verify-scenario`（两次不同乱序种子独立补传 + 八路并发同刻重复 + 同批二次补传 + 快照恢复；断言 5 条事件、3 条主事件、2 条旁路在两次运行间完全一致）。
- 一键门禁：`bash scripts/run_checks.sh`。
