# 季度交接班分片审计复核材料

模块 `gsb/batch56-go-app-audit-08`，包 `task`，类型 `AuditShardMerger`。

本材料由 `go run ./review` 对真实实现现场运行生成，缺口位置、实际条数、跨片顺序、结果标识全部取自实际返回值；缺段只登记为 `Gap`，未补造任何说明条目。复现命令：`go run ./review`；测试输出见 `delivery/go-test.log`。

## 一、交接场景对齐

- 甲片 `jia`：片内第 1–40 条共 40 条，封存为段 `jia[1,40]`，本次合并包引用。
- 乙片 `yi`：片内第 1–22 条共 22 条，封存为段 `yi[1,22]`，本次合并包引用。
- 丙片 `bing`：登记 8 条并封存 `bing[1,8]`，但交接班合并包未引用其任何段，即“整片没有交”。
- 汇总表声明目标区间为全局入链 `1..60`（对应题面凑出的 1–60 完整记录）；合并排序只认全局入链序号 `IngestSeq`，不按分片号、不按时间戳。

## 二、缺口位置（清单第一列）

`ListGaps(resultID)` 与 `MergeResult.Gaps` 同源同值；缺口按片与全局入链区间成段。

| 缺口类型 | 分片 | 入链区间 | 对应片内序号 | 条数 | 缺口内真实主体（不补造） |
| --- | --- | --- | --- | --- | --- |
| 缺整片 `missing_shard` | `bing`（丙片） | 53–60 | 1–8 | 8 | B-001、B-002、B-003、B-004、B-005、B-006、B-007、B-008 |

对账要点：题面中被两条“说明”临时补上的截段，在本实现里是 `missing_shard bing 入链 53–60` 这一段 8 条缺口；合并结果只含甲、乙真实封存条目，没有任何说明类条目被造进结果。

## 三、实际条数（清单第二列）

| 分片 | 登记条目 | 封存区间 | 本次引用段数 | 进入合并结果 | 备注 |
| --- | --- | --- | --- | --- | --- |
| 甲片 `jia` | 40 | `1–40`（SegmentID `seg-00f2b3ba2b28b1…`） | 1 | 40 | 首尾摘要与条目一致 |
| 乙片 `yi` | 22 | `1–22`（SegmentID `seg-654f28bf08828a…`） | 1 | 22 | 首尾摘要与条目一致 |
| 丙片 `bing` | 8 | `1–8`（SegmentID `seg-974d7906808f08…`，已封存） | 0 | 0 | 整片未进入合并包，计为缺口 |
| **合计结果** | 70（三片登记） | 目标 `1–60` | 2 | **62** | `Complete=false` |

数量勾稽：目标槽位 60 = 目标内已覆盖 52 + 缺口 8；结果条目总数 62（甲 40 + 乙 22，全部来自封存段）。其中甲片 J-031..J-040 的全局入链序为 61–70，落在声明目标 1..60 之外，但属于被引用封存段，按“已被覆盖的条目照常进入结果”规则保留；缺口扫描严格限定在声明目标内。补造说明条目数 = **0**。

`ExplainOrder`：策略 `ingest_sequence`，条数 62，首入链序 1，尾入链序 70，跨片=true。

## 四、跨片顺序（清单第三列）

正确顺序由全局入链序号唯一决定；下表为合并结果的前 6 条（即入链序 1–6）：

| 入链序 | 分片 | 片内 Seq | 主体 | 时间戳 | 备注 |
| --- | --- | --- | --- | --- | --- |
| 1 | `yi`（乙片） | 1 | `Y-001` | 1700000100 | 跨片同刻操作对 |
| 2 | `jia`（甲片） | 1 | `J-001` | 1700000100 | 跨片同刻操作对 |
| 3 | `jia`（甲片） | 2 | `J-002` | 1700001020 |  |
| 4 | `yi`（乙片） | 2 | `Y-002` | 1700001025 |  |
| 5 | `jia`（甲片） | 3 | `J-003` | 1700001030 |  |
| 6 | `yi`（乙片） | 3 | `Y-003` | 1700001035 |  |

题面中“一条跨片同刻的操作一会儿在前一会儿在后”的复现与纠正：

| 同刻操作（时间戳均为 1700000100） | 全局入链序 | 正确排序位置（只认入链序） | 旧口径位置（时间戳+分片号 `jia<yi`） |
| --- | --- | --- | --- |
| `Y-001`（乙片） | 1 | 第 1 位 | 第 2 位 |
| `J-001`（甲片） | 2 | 第 2 位 | 第 1 位 |

结论：旧口径按分片号排序会把甲片 `J-001` 提到乙片 `Y-001` 之前；本实现以入链序为准，`Y-001` 恒在 `J-001` 之前。同一段集合以两种请求段顺序各合并一次、再 Replay，62 条主体顺序逐位相同（自检已断言）。

## 五、同段集合重放：结果标识与缺口清单

| 调用 | 请求内段顺序 | ResultID | Complete | 条目数 | 缺口指纹 |
| --- | --- | --- | --- | --- | --- |
| `Merge` 首次 | 甲→乙 | `res-38d4ee1854bdf5484b18970d2571bb79` | false | 62 | `missing_shard:bing:53-60` |
| `Merge` 段序打乱 | 乙→甲 | `res-38d4ee1854bdf5484b18970d2571bb79` | false | 62 | `missing_shard:bing:53-60` |
| `ReplayMerge` 同请求 | 甲→乙 | `res-38d4ee1854bdf5484b18970d2571bb79` | false | 62 | `missing_shard:bing:53-60` |

结果标识由目标区间 `1..60` 与各段首尾摘要共同哈希决定，段排列顺序不参与；同一内容键在 `results` 中只有一份存储，重复合并与重放返回同一标识、同一缺口清单。对 `ResultEntries` 与 `ListGaps` 返回副本的篡改均被隔离，随后 `ReplayMerge` 输出不变。

附：`ListGaps` 原始输出（首次结果）：

```json
{
  "kind": "missing_shard",
  "shard_id": "bing",
  "from_ingest": 53,
  "to_ingest": 60
}
```

## 六、四类静默通过风险的处置

| 风险 | 处置 | 现场/测试证据 |
| --- | --- | --- |
| 未封段被提前消费 | 合并按 `(分片,From,To)` 查封存记录并核对首尾摘要；缺失即拒绝 | 现场调用返回 `ErrSegmentNotSealed`；`TestMergeRejectsUnsealedSegment` |
| 缺口被补造条目 | 结果条目只来自封存段；未覆盖槽位只生成 `Gap`，不生成任何 `AuditEntry` | `TestMergeMarksMissingShard`、`TestMergeMarksMissingSegment`；本材料 §2 |
| 结果按分片号排序 | 排序键唯一为 `IngestSeq`；时间戳/分片号仅作展示 | `TestMergeCompleteResultOrdersByIngest`；本材料 §4 |
| 同段集合产出两份结果 | 内容寻址 ResultID（目标区间+排序段摘要），重复合并/重放命中同一存储 | `TestEdgeResultIDContentAddressedAndOrderIndependent`；本材料 §5 |
| 单次合并超硬顶 | 段数/条目数超限直接 `ErrMergeTooLarge`，校验全部通过后才计算，不做部分合并 | `TestMergeEnforcesSegmentLimit`、`TestMergeEnforcesEntryLimit`、`TestEdgeLimitsBoundaryAndHardStop` |

## 七、行为与测试对照

- 行为 1 登记非空/去重、片内 Seq 递增、全局 IngestSeq、内容摘要：`TestRegisterShardRejectsDuplicate`、`TestAppendEntryAssignsSequences`
- 行为 2 封段区间/首尾摘要/重复同区间/交叠/越界：`TestSealSegmentCapturesHeadTail`、`TestEdgeSealLifecycleAndCoverage`
- 行为 3 仅封存段可合并、摘要不符、未知分片：`TestMergeRejectsUnsealedSegment`、`TestMergeRejectsTamperedDigest`、`TestMergeRejectsUnknownShardRef`、`TestEdgeReferenceValidation`
- 行为 4 重复引用与段数/条目硬顶、原子拒绝：`TestMergeEnforcesSegmentLimit`、`TestMergeEnforcesEntryLimit`、`TestEdgeReferenceValidation`、`TestEdgeLimitsBoundaryAndHardStop`
- 行为 5 先校验后合并、不补造、不完整仍保留已覆盖条目：`TestMergeMarksMissingShard`、`TestMergeMarksMissingSegment`
- 行为 6 `missing_shard`/`missing_segment` 成段、ListGaps 一致、重放不漂移：`TestEdgeGapRunsGroupByIngestInterval`、`TestEdgeHandoverJiaYiBingScenario`
- 行为 7 按入链序排序、同刻定序、换序同序：`TestMergeCompleteResultOrdersByIngest`、`TestEdgeHandoverJiaYiBingScenario`
- 行为 8 内容寻址幂等 ResultID、与段排列无关：`TestReplayMergeReturnsCompleteCoverage`、`TestEdgeResultIDContentAddressedAndOrderIndependent`
- 行为 9 只读副本隔离：`TestMergeCompleteResultOrdersByIngest`、`TestEdgeReturnedSlicesAreCopies`
- 行为 10 GetCoverage 相邻合并/断开分段、ExplainOrder 字段：`TestGetCoverageMergesSealedRanges`、`TestExplainOrderReportsIngestSequence`、`TestEdgeExplainOrderSingleShard`
- 行为 11 四类风险拒绝或显式暴露：上述全部用例 + 本程序自检清单

## 八、自检结论

全部自检项通过：缺口显式成段、条数真实、跨片同刻顺序由入链序唯一确定、同段集合重放/换序结果标识与缺口清单完全一致、副本篡改不外泄。

```
PASS  主合并结果标记为不完整（丙片缺失）
PASS  实际条目数=62（甲40+乙22），实际=62
PASS  唯一缺口 = [{Kind:missing_shard ShardID:bing FromIngest:53 ToIngest:60}]，期望 {Kind:missing_shard ShardID:bing FromIngest:53 ToIngest:60}
PASS  ListGaps 与结果内缺口一致
PASS  原序/段序打乱/Replay 三者 ResultID 相同
PASS  两次合并与重放的条目顺序完全一致
PASS  重放缺口清单不漂移
PASS  跨片同刻对按入链序：Y-001(ing1) 在 J-001(ing2) 之前
PASS  旧口径(时间+分片号)同刻对翻转：J-001 第1位、Y-001 第2位
PASS  篡改 ResultEntries/ListGaps 副本不影响已存结果与重放
PASS  ExplainOrder = {Strategy:ingest_sequence EntryCount:62 FirstIngest:1 LastIngest:70 CrossShard:true}
PASS  未封子区间被引用 -> ErrSegmentNotSealed（实际：segment is not sealed）
PASS  首尾摘要不符 -> ErrSegmentDigestMismatch（实际：segment digest mismatch）
PASS  同段重复引用 -> ErrDuplicateSegment（实际：duplicate segment reference）
PASS  段数硬顶超限 -> ErrMergeTooLarge 且不做部分合并（实际：merge exceeds its limit）
PASS  丙片段纳入后全量合并 Complete=true、70 条、无缺口
PASS  目标区间/段集合不同 -> 结果标识不同
```
