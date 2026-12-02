# 目录去重合并模块 · 口径说明（一页）

模块：`gsb/batch56-go-app-catalog-01`，实现：`catalog_duplicate_merge.go`，类型 `DuplicateMasterMerger`。

## 1. 强弱键边界

- 强键 = `Brand + Spec + Barcode` 三元组，整体逐字段相等才是 `strong`；拼接键仅用于候选记录展示。
- `Title`、`Category` 只作弱提示，**不参与**强键判定；标题相似、条码不同一律不是强键。
- `sameStrongKey` 是唯一判定谓词，`ProposeCandidate` 与 `ClassifyStrongKey` 共用，口径一致。
- 入队规则：两个编码都必须是 `active` 主档（未知 → `ErrCodeNotFound`；已墓碑/merged → `ErrCodeRetired`）。强键 → 候选 `strong/queued` 自动进合并队列；否则 → `weak/suggested` 仅登记待人工。
- `QueueManualReview` 只把弱键 `suggested → manual`；强键调用返回 `ErrNotWeakKey` 且状态不变。
- `MergeMaster` 顺序校验：候选存在（`ErrCandidateNotFound`）→ 复算强键，弱键 `ErrNotStrongKey` → 状态必须 `queued`，否则 `ErrCandidateState`。弱键永远走不到合并提交。

## 2. 三处题面留白的选定口径

- **同条码、不同品牌**：三元组中品牌不等，即非强键 → 归为 `weak`，只 `suggested` 并可转 `manual`，**绝不自动合并**。本 API 不提供弱键"人工批准后合并"入口，这类分歧按治理流程核对后**新建主档**纠错，与"纠错只能新建主档"一致。
- **副档仍有未完成渠道订单**：**合并不阻塞**。`SetPendingOrders` 记录的计数在提交时累加到主档（`PendingOrders` 相加），副档置 `merged`；订单是渠道履约义务，通过墓碑解析与已迁移的渠道映射继续路由到主档，不随主档合并丢失可见性。
- **墓碑码仍被外部渠道引用**：`ResolveCode` 是编码身份的唯一权威只读入口，沿墓碑边链（带环保护）解析到最终 `active` 主档，永不把墓碑码自身当有效码返回；优先级为**墓碑链 > 码面字面**。`AddMapping` 刻意允许写到墓碑码以吸收迟到的渠道同步，残余映射先挂在原码下，`MigrateMappings` 再整体改写 `Code` 到解析根并返回条数（对有效码调用 → `ErrNotRetired`）。

## 3. 强弱键判定与墓碑迁移的先后

判定在前、提交在后；提交内"迁移 + 墓碑"同一次完成。`MergeMaster`/`RetireCode` 在同一把互斥锁临界区内执行，且所有校验先于任何写入：

1. **判定**：登记候选时用强键谓词一次定 `Strength/State`；合并时用同一谓词复算，弱键直接拒绝。
2. **校验**：候选存在 → 强键一致 → 候选状态为 `queued` → 主副档均仍为 `active`/未墓碑；任一不满足原样返回错误，不动数据。
3. **迁移映射**：把 `mappings` 中 `Code == 副档` 的记录全部改写为 `主档`，计数 `MigratedMappings`。
4. **迁移价格**：把 `prices` 中 `Code == 副档` 的记录全部改写为 `主档`，计数 `MigratedPrices`；排序由 `ListPrices` 按 `At` 升序负责。
5. **订单结转**：副档 `PendingOrders` 累加进主档（不阻塞策略）。
6. **主副档状态**：主档保持 `active`、`MergedInto` 为空；副档置 `merged` 并记 `MergedInto=主档`。
7. **写墓碑**：`tombstones[副档] = 主档`，与迁移在同一提交单元内，不存在"字段改了、编码去向没人管"的中间态。
8. **收尾**：候选置 `merged`；追加一条 `MergeRecord`（含两个迁移条数、`at`、唯一 `MergeID`）到 `ListMerges` 提交序。

同一候选重复提交在第 2 步即被状态校验以 `ErrCandidateState` 拒绝，不产生第二份合并记录或第二份墓碑；墓碑码再登记返回 `ErrCodeRetired`，永久不可复用；`ResolveCode` 只读不改写。合并后才到达的迟到映射不在第 3 步范围内，由 `AddMapping(墓碑码, ...)` 落账后调用 `MigrateMappings` 补迁。

## 4. 快照与恢复

`Snapshot` 以 JSON 持久化 schema 版本、ID 序列、`masters`、`tombstones`、`mappings`、`prices`、`candidates`、`merges`；`Restore` 整体替换状态并重建候选索引与 ID 序列。恢复后墓碑解析（含链式）、迁移条数、候选状态与合并记录顺序均与中断前一致，且恢复后新分配 ID 不与旧 ID 冲突。
