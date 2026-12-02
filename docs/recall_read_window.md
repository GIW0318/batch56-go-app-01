# 取回状态与可读窗口对照表

适用类型：`FilevaultArchiveRecall`（包 `task`）。所有状态由同一把互斥锁保护，合并、完成、取消、删除并发调用时任一时刻只暴露完整一致的快照。

## 对象状态（`VaultObject.State`）

| 状态 | 含义 | 进入条件 | 可执行的下一步 |
| --- | --- | --- | --- |
| `online` | 在线对象，刚登记 | `PutObject` 成功 | `Archive` |
| `archived` | 归档层，读不可读 | `Archive`；可读窗口到期自动回收 | 提交/合并取回、无在途时删除 |
| `readable` | 取回完成，窗口内可读 | `CompleteRecall` 成功 | 窗口内读；窗口到期自动回 `archived` |
| `deleted` | 已删除，记录保留但不可访问 | 无在途取回时 `DeleteArchived` | 无；读/取回均报 `ErrObjectNotFound` |

## 取回请求状态（`RecallRequest.State`，键 = 对象 + 优先级）

| 状态 | 占在途名额 | 触发动作 | 允许的后续动作 |
| --- | --- | --- | --- |
| `queued` | 是 | 严格提交或合并提交首次创建；失败后重试回到此态 | 完成、失败、取消、再合并（计数 +1） |
| `completed` | 否（完成即释放） | `CompleteRecall`，记录 `CompletedAt` | 窗口内读；到期后同优先级可重新发起 |
| `failed` | 是（失败不释放名额） | `FailRecall`，记录保留 | 仅重试一次（`Attempts=1`）或取消 |
| `cancelled` | 否（取消即释放） | `CancelRecall`，`Count` 清零 | 同键可重新发起，生成新请求 |

## `ReadWindow` 判定对照表（按调用传入的优先级）

| 该优先级请求状态 | 时刻条件 | `State` | `Readable` | `WindowExpiresAt` |
| --- | --- | --- | --- | --- |
| 无请求 / `cancelled` / `failed` | 任意 | `archived` | false | 0 |
| `queued` | 任意 | `recalling` | false | 0 |
| `completed` | `now <= CompletedAt + ReadWindowTTL` | `readable` | true | `CompletedAt + ReadWindowTTL` |
| `completed` | `now > CompletedAt + ReadWindowTTL` | `archived`（窗口自动回收） | false | 0 |
| 对象已删除 / 不存在 | 任意 | 直接返回 `ErrObjectNotFound` | — | — |

要点：

- 到期时刻只由 `CompletedAt + ReadWindowTTL`（TTL=100）决定，窗口内重复读不刷新、不延长；回收是惰性的，在任何带 `now` 的调用或读时自动完成。
- 可读窗口只对完成取回的那个优先级生效；同对象其他优先级仍按各自请求状态处理（例如另一优先级仍是 `queued`，读返回 `recalling`）。
- 读接口只回报状态与到期时刻，永远不返回对象内容。

## 错误速查

| 场景 | 错误 |
| --- | --- |
| 创建上限 `<= 0` | `ErrInvalidLimit` |
| 登记字段为空或大小非正 / 对象重复 | `ErrInvalidObject` / `ErrObjectExists` |
| 操作未知或已删除对象 | `ErrObjectNotFound` |
| 非 `online` 调 `Archive`、非归档态发起取回、非归档/可读态删除 | `ErrObjectState` |
| 优先级 `<= 0` | `ErrInvalidPriority` |
| 严格提交命中同对象同优先级在途请求 | `ErrRecallPending` |
| 账号在途数已达上限 | `ErrRecallLimit` |
| 该优先级无请求 | `ErrNoRecall` |
| 请求不在可执行该动作的状态 | `ErrRecallState` |
| 失败请求第二次重试 | `ErrRetryExhausted` |
| 仍有在途取回时删除 | `ErrRecallPending` |

## 失败请求为何保留记录

1. 名额可审计：失败请求仍占用单账号在途名额，若失败即删记录，名额会被悄悄释放，`maxInFlight` 硬顶形同虚设，也无法解释队列容量去向。
2. 操作可收敛：保留同对象同优先级的唯一记录，重试必须回到原请求而不是新建排队项，保证“同对象同优先级永远只有一条请求”，合并次数与重试次数（`Attempts`）都有处可挂。
3. 故障可追溯：归档取回通常涉及慢介质与外部作业，记录留痕才能支撑工单对账、失败原因排查和“只允许重试一次”的熔断判断（靠 `Attempts` 字段）；取消是显式人工动作，取消后才清零计数并释放名额，与失败语义区分开。
