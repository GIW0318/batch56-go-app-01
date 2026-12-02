# 可见粒度与转授收窄字段对照（`gsb/batch56-go-app-calendar-10` / `task`）

核心类型 `CalendarShareVisibilityGuard`。三条审计线索在**授权（Grant）、视图（View）、转授（Subshare）**三处共用同一套粒度/角色等级与版本边界：字段集合只由“视图绑定的那条授权版本的粒度”决定，任何调用方都不能临时放宽。

## 1. 三页报告 → 三处收口

| 审计页 | 越权路径 | 根因 | 收口实现 |
| --- | --- | --- | --- |
| 第 1 页：仅忙闲读到议程正文 | `busy` 共享经会议详情接口拿到 `Title/Details` | 裁剪没有把粒度当硬边界 | `QueryWithVisibility` 只按视图签发时固定的 `Fields` 投影；`fixedFieldsForGranularity` 定义三级固定字段集 |
| 第 2 页：撤销次日刷新旧页面正文仍出现 | 旧 View 不绑定授权版本，撤销不级联失效 | 授权与视图各算各的版本 | View 绑定 `GrantID+Version`；`RevokeShare/ExpireShare` 立即把相关视图置 `invalidated`；查询做版本/选中态校验，失效即 `ErrViewInvalidated` |
| 第 3 页：只读合作方转授外包，粒度 busy→details 放大 | 转授不比较来源等级 | 转授与授权粒度脱节 | `RegrantSubshare` 同时比较粒度秩与角色秩，目标超过来源即 `ErrSubshareAmplified`（错误中记录 `source`），不写授权记录 |

## 2. 可见粒度 × 字段对照（硬边界）

等级秩：`busy=1 < title=2 < details=3`。`EventID` 是事件记录键，始终返回；受保护的是标题与正文。

| 粒度常量（秩） | `View.Fields`（签发即固定、顺序固定） | `VisibleEvent` 实际投影 | 可见字段 | 强制置空字段 |
| --- | --- | --- | --- | --- |
| `GranularityBusy` / `busy` (1) | `["busy"]` | `EventID`；`Busy=event.Busy`；`Title=""`；`Details=""` | `event_id`、`busy`（占用/状态位） | `title`、`details` |
| `GranularityTitle` / `title` (2) | `["busy","title"]` | 上一行全部 + `Title=event.Title`；`Details=""` | `event_id`、`busy`、`title`（标题级） | `details`（议程正文） |
| `GranularityDetails` / `details` (3) | `["busy","title","details"]` | `EventID`、`Busy`、`Title`、`Details` 全给 | `event_id`、`busy`、`title`、`details`（详情级全字段） | 无 |

同一事件 `{EventID:"ev-1", Title:"roadmap", Details:"secret", Busy:true}` 的三种查询结果：

| 视图粒度 | 返回 `VisibleEvent` |
| --- | --- |
| busy | `{EventID:"ev-1", Title:"", Details:"", Busy:true}` |
| title | `{EventID:"ev-1", Title:"roadmap", Details:"", Busy:true}` |
| details | `{EventID:"ev-1", Title:"roadmap", Details:"secret", Busy:true}` |

关键不变量：`Fields` 在 `IssueView` 时从授权粒度拷贝固化；`QueryWithVisibility` 只遍历 `view.Fields` 决定投影，**不**读取调用方参数，也**不**因当前存在更宽授权而放大旧视图。刷新（重复 Query）只能返回同一绑定版本的同一字段集，或在版本失配时直接失效。

## 3. 角色与转授收窄对照

角色秩：`RoleViewer=1`（只读）< `RoleEditor=2`（可编辑）。角色不改变字段裁剪集合——可见字段只由粒度决定；角色秩仅用于转授收窄与同粒度时的选中 tie-break。

收窄规则（`RegrantSubshare`）：以**来源 grantee 当前最宽的生效授权**为上限，必须同时满足
`rank(targetGranularity) ≤ rank(sourceGranularity)` 且 `rank(targetRole) ≤ rank(sourceRole)`；持平允许（收窄包含等权）。任一超出即拒绝并记录来源（包裹 `ErrSubshareAmplified`，文本含 `source=<fromGrantee>`、`sourceGrant`、`sourceRole`、`sourceGranularity`、`version` 与 target）。

| 来源授权（grantee / role / granularity） | 转授目标（to / role / granularity） | 判定 | 结果 |
| --- | --- | --- | --- |
| alice / viewer / `title` (1,2) | bob / viewer / `details` (1,3) | 粒度放大 | 拒绝 `ErrSubshareAmplified`，记录 `source=alice`（审计第 3 页原型） |
| alice / viewer / `title` (1,2) | bob / viewer / `busy` (1,1) | 双秩均不超 | 通过；新记录 `DelegatedFrom="alice"`，bob 视图仅 `busy` |
| alice / viewer / `details` (1,3) | bob / `editor` / `details` (2,3) | 角色放大 | 拒绝 `ErrSubshareAmplified` |
| alice / editor / `details` (2,3) | partner / viewer / `title` (1,2) | 收窄 | 通过 |
| partner / viewer / `title` | vendor / viewer / `details` | 链上粒度放大 | 拒绝并记录 `source=partner` |
| partner / viewer / `title` | vendor / viewer / `busy` | 继续收窄 | 通过；vendor 视图只给占用位 |
| 来源无任何记录 | 任意 | 来源不存在 | 拒绝 `ErrNoGrant` |
| 来源授权已被 `RevokeShare` | 任意 | 来源已撤销 | 拒绝 `ErrGrantRevoked` |
| 来源授权已被 `ExpireShare` | 任意 | 来源已过期 | 拒绝 `ErrGrantExpired` |

## 4. 版本绑定、失效与时序边界

- **授权版本**：每次 `GrantShare` 或成功的 `RegrantSubshare` 追加一条不可变 `ShareGrant`（唯一 `GrantID`，`Version` 为该日历授权记录修订号）。同一 `(日历, 被授权人, 角色, 粒度)` 三元组再次授权得到更高 `Version` 的新记录；同一用户在同一日历可并存多条不同角色/粒度的生效授权，每条独立记版本。
- **视图绑定**：`IssueView` 按 `粒度秩 → 角色秩 → Version` 选出最宽生效授权，视图固化 `GrantID/Version/Granularity/Fields`。
- **查询校验**（全部满足才返回）：视图存在且 `State=active`；绑定 grant 存在、`State=active`、`Version` 一致；该 grant 仍是该 grantee 当前选中的最宽版本。否则视图置 `invalidated` 并返回 `ErrViewInvalidated`。
- **撤销**：`RevokeShare` 立即把该 grantee 全部 active 授权置 `revoked` 并级联刷新视图；旧视图查询立即失效；之后 `IssueView` 返回 `ErrGrantRevoked`、`ReissueView` 返回 `ErrGrantRevoked`；返回值为本次被撤销的记录；其他 grantee 的授权与视图不受影响。
- **过期**：`ExpireShare` 与撤销完全对称（状态 `expired`、`ErrGrantExpired`、`DenialExpired`）；旧视图按版本失效，新视图必须在重新授权后申请；`ReissueView` 会以旧视图的 `(calendar, grantee)` 绑定当前最宽生效授权签发新视图（撤销后重新授权场景可成功）。
- **多授权取最宽**：同一 grantee 两条不同粒度生效授权时，`CheckVisibility`/`IssueView` 取最宽一条，视图绑定被选中那条的版本；之后新增更窄授权不影响该宽视图；新增更宽（或同粒度更强角色）授权会使旧视图版本失配而失效。
- **导出快照**：`QueryWithVisibility` 返回的是全新切片/值拷贝快照；授权过期不改变已开始导出任务持有的快照数据，而任何**新查询**都按最新授权版本重新校验。
- **硬上限与并发**：单日历授权记录数 `len(grants[cal]) ≤ MaxGrantsPerCalendar=64`（含转授记录及历史 revoked/expired 记录），超限新增返回 `ErrGrantLimit`。所有状态与查询由同一把互斥锁串行化，查询只看到变更前或变更后的完整授权；并发变更后签发的视图必然绑定变更后的完整版本。`go test -race` 通过。

## 5. 错误码与解释码速查

| 场景 | 哨兵错误（`errors.Is` 可用） | `ExplainDenial.Code` |
| --- | --- | --- |
| 日历 ID/所有者为空 | `ErrInvalidCalendar` | — |
| 重复创建日历 / 重复事件 | `ErrCalendarExists` / `ErrEventExists` | — |
| 日历或事件归属不存在 | `ErrCalendarNotFound` | `no_grant`（诊断接口对未知日历亦归类） |
| 事件 ID 或标题为空 | `ErrInvalidEvent` | — |
| grantee 为空、角色/粒度取值受限 | `ErrInvalidGrant` | — |
| 无任何授权记录 | `ErrNoGrant` | `no_grant` |
| 授权已撤销 | `ErrGrantRevoked` | `revoked` |
| 授权已过期 | `ErrGrantExpired`（本次补齐的对称哨兵） | `expired` |
| 视图版本失配/被级联失效 | `ErrViewInvalidated` | — |
| 视图 ID 不存在 | `ErrViewNotFound` | — |
| 单日历授权记录超 64 | `ErrGrantLimit` | — |
| 转授粒度或角色放大 | `ErrSubshareAmplified`（错误文本记录来源） | — |
| 当前存在生效授权 | 无错误 | `allowed` |

验证命令与原始跑测日志见 `records/test-report.md` 与 `records/` 下日志文件。
