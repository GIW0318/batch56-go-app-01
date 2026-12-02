# 候补队列状态转移说明

实现文件：`booking_waitlist_priority.go`

## 1. 候补项（WaitlistEntry）

| 当前状态 | 事件 | 条件 | 下一状态 |
| --- | --- | --- | --- |
| 不存在 | `Join` | 候选人与层级合法、绝对过期时刻为正、该候选人没有排队或待响应资格、队列未满 | `queued`，分配新的递增序号并排到本层队尾 |
| `queued` | `OfferNext` | 该层未被配额阻断，且该候选人是本层最早加入的合格者 | `offered` |
| `queued` | `ExpireEntries` | `now >= ExpiresAt` | `expired`，移出队列并释放队列名额 |
| `queued` | `OfferNext` 内部清理 | `now >= ExpiresAt` | `expired`，不会被发出资格 |
| `offered` | `AcceptOffer` | `now < offer.ExpiresAt` | `converted` |
| `offered` | `AcceptOffer` | `now >= offer.ExpiresAt` | `expired`，席位退回批次 |
| `offered` | `DeclineOffer` | 资格仍为 `pending` | `declined`，席位退回批次 |

`converted`、`declined`、`expired` 都是终态。候选人之后可以再次 `Join`，但会获得新的序号并排到队尾，不恢复原顺位。

`ExpireEntries` 只扫描 `queued` 状态。已经进入 `offered` 的候补项不按原 `ExpiresAt` 清理，只由资格自己的响应截止时刻决定接受结果。

## 2. 资格（Offer）

| 当前状态 | 事件 | 条件 | 下一状态 |
| --- | --- | --- | --- |
| 不存在 | `OfferNext` | 批次未关闭、仍有剩余席位、存在合格候补 | `pending`，写入响应截止时刻 `now + responseWindow` |
| `pending` | `AcceptOffer` | `now < ExpiresAt` | `accepted` |
| `pending` | `AcceptOffer` | `now >= ExpiresAt` | `expired`，对应候补项转为 `expired`，席位退回批次 |
| `pending` | `DeclineOffer` | 无 | `declined`，对应候补项转为 `declined`，席位退回批次 |

只有 `pending` 可以接受或放弃。同一份资格再次接受或放弃都返回 `ErrOfferNotPending`，不会重复退席。

## 3. 释放批次（ReleaseBatch）

| 当前状态 | 事件 | 条件 | 下一状态 |
| --- | --- | --- | --- |
| 不存在 | `ReleaseSeat` | 批次号非空、席位数合法且累计不超过 `MaxBatchSeats` | `pending`，登记席位与剩余席位 |
| `pending` | `ReleaseSeat` | 追加后累计席位数不超过 `MaxBatchSeats` | 保持 `pending`，`Seats` 与 `Remaining` 同步增加 |
| `pending` | `CloseBatch` | 批次存在 | `closed`，让位计数清零 |
| `closed` | `ReleaseSeat` | 无 | 保持 `closed`，返回 `ErrBatchClosed` |
| `closed` | `CloseBatch` | 无 | 幂等保持 `closed` |

批次关闭后不能再发资格或追加席位。关闭批次不会改写已经发出的待响应资格；这些资格仍按自己的响应截止时刻和接受/放弃操作收尾。

## 4. 配额、让位与过期

- 每层配额限制该层当前处于 `pending` 的资格数量。`UnlimitedQuota` 表示不限量，未设置的层也按不限量处理；配额为 `0` 时该层不会获得新资格。
- 配额是硬上限。达到配额时优先队列直接跳过该层，继续寻找更低层；不会空发或超额发出资格。
- 让位计数属于单个批次，记录该批次最后一次发资格的层与连续次数。达到阈值后，下一次优先发给该层下方仍有合格候补且未达配额的一层；让位一次后该层重新参与竞争。
- 批次关闭时将让位计数归零；不同批次之间不共享计数。
- 队列上限统计仍占用候补名额的 `queued` 与 `offered` 项。转正、放弃或过期后释放名额。

## 5. 席位守恒与并发

- `ReleaseSeat` 增加 `Seats` 与 `Remaining`；`OfferNext` 仅在 `Remaining > 0` 时扣减一个席位；成功接受保留已扣席位；放弃或接受时发现资格过期会把席位退回。
- 同一批次上的发资格、接受、放弃、过期清理与关闭操作由同一把互斥锁串行化。所有校验都在扣席位或移出候补之前完成，失败路径不改变批次余量、候补队列或让位计数。
- 并发发资格与关闭批次时，每次发资格都必须先观察到未关闭且 `Remaining > 0`，因此成功发出的资格数不会超过已释放席位数。
