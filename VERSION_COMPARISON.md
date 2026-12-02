# 登记快照版本对照说明

`OnboardingRegistrySnapshot` 把入驻登记做成“只追加的快照版本链 + 字段级差异单”，
`SnapshotHistory` 返回的每个版本都可逐版本对照，任何时刻每个主体只有一个当前快照。

## 版本是怎么产生的

1. `FreezeSnapshot` 审核通过时冻结申请版本，固定为版本 1，`ReadOnly=true`；
   同一主体重复冻结返回 `ErrSnapshotExists`，旧数据不被覆盖。
2. `UpdateField` 页面直改对已冻结主体一律返回 `ErrSnapshotImmutable`，
   只拒绝、不落任何数据，版本链不增长。
3. 字段变更只能走差异单：`OpenChangeOrder` 记录开单时的当前快照号
   （`BaseSnapshotID`）与允许修改的字段集合。
4. `ApplyChange` 只能更新差异单中已列出的字段；未列字段返回
   `ErrFieldNotListed`，差异单离开待批态后返回 `ErrOrderState`。
5. `ApproveChange` 以 `BaseSnapshotID` 对应快照为底，先整体继承其字段，
   再只覆盖差异单列出的键：
   - 列出的键：写入差异单的最新值；
   - 未列出的键：原样继承，绝不会被当成空值清空；
   - 新版本号 = 版本链长度 + 1，不跳号、不复用；
   - 版本链追加与当前指针切换在同一把锁内一次完成，读方不会看到两个当前版本或缺号。
6. `RejectChange` 只把差异单置为 `rejected`，当前快照与版本链均不变；
   差异单只能批准一次，重复批准、驳回后批准都返回 `ErrOrderState`。
7. `ReopenApplication` 只在结果里记录当前快照号（`SnapshotID`）与草稿态，
   不复制快照内容、不改写任何快照、不移动当前指针。

## 逐版本对照示例

以主体 `S-8`（字段 `name/addr/contact`）为例：

| 版本 | SnapshotID | 产生方式 | 生效时刻 | name | addr | contact | 当前指针 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | `S-8#v1` | `FreezeSnapshot` 冻结审核通过版本 | 2026-01-01T00:00:00Z | alpha | A | c | 批准前指向 v1 |
| 2 | `S-8#v2` | 差异单 `O-1`（只列 `addr=B`）批准 | 2026-02-01T00:00:00Z | alpha（继承） | B（覆盖） | c（继承） | 批准后切到 v2 |

对照要点：

- v1 全程只读，`SnapshotHistory` 中 v1 的字段与 `SnapshotID` 永不变化；
- v2 只在 `addr` 这一个列出的键上发生覆盖，`name/contact` 从 v1 原值继承，字段数不变；
- `EffectiveSnapshot(at)` 按 `EffectiveAt` 选择当时生效的版本：
  `at=2026-01-15` 返回 v1，`at=2026-03-01` 返回 v2；
  `CurrentSnapshot` 永远返回链上最后一个版本（示例中为 v2）；
- 若再开一张只列 `contact` 的差异单并批准，则生成 v3：`name/addr` 继承 v2，
  仅 `contact` 被覆盖，版本链为 v1 → v2 → v3，连续无缺号。

## 恢复后的一致性

- `Snapshot` 导出全部主体的版本链、当前指针、重开引用与全部差异单（含状态）；
- `Restore` 先在临时结构上完整解码并校验（版本连续、当前指针落在链上、
  差异单引用的基底快照存在、状态合法），全部通过后才整体替换仓储；
  任何损坏都返回 `ErrInvalidPayload`，不会恢复出半套数据，也不会残留上一份仓储的主体。

## 并发与封装

- 仓储内所有读写都在同一把 `sync.Mutex` 下完成，指针切换与版本链追加原子可见；
- 对外返回的 `Fields/Changes` 均为防御性拷贝，调用方无法绕过只读语义改写历史快照。
