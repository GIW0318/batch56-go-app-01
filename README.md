# batch56-go-app-booking-07 / booking_waitlist_priority

模块路径：`gsb/batch56-go-app-booking-07`
包名：`task`
实现文件：`booking_waitlist_priority.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-booking-07` 导入实现）

## 题面

候补窗口交接班后的第一个上午，客服队列里积了十几张投诉：同一批释放的席位几乎全被高等级候补拿走，普通候补一直等到过期也没收到转正通知；另一边，有人已经过期却还收到可接受资格，还有人同时握着两个待转正资格，放弃后再回来却排到了队首。问题落在模块 gsb/batch56-go-app-booking-07 的 booking_waitlist_priority.go，包名 task，类型 WaitlistPriority。请补齐候补队列的分层配额、连续让位与绝对过期处理，公开签名保持不变：

NewWaitlist() *WaitlistPriority
Join(candidate string, tier int, expiresAt int64) (WaitlistEntry, error)
SetTierQuota(tier, quota int) error
SetRotationThreshold(threshold int) error
SetQueueLimit(limit int) error
SetResponseWindow(window int64) error
ReleaseSeat(batchID string, seats int) (ReleaseBatch, error)
OfferNext(batchID string, now int64) (Offer, error)
AcceptOffer(offerID int64, now int64) (Offer, error)
DeclineOffer(offerID int64) (Offer, error)
ExpireEntries(now int64) int
CloseBatch(batchID string) error
TierRotation(batchID string) (int, error)

需要修好的行为：
1. 加入候补时校验候选人为非空、层级从一算起、绝对过期时刻为正；序号严格递增并进入排队态；同一候补者已有排队或待响应资格时再次加入要被拒绝；队列总量达到上限时拒绝新加入。
2. 层级配额按层独立设置，配额为零表示该层不得再获资格，重置为不限量后恢复；非法层级与非法配额返回错误；未设置的层按不限量处理。
3. 连续让位阈值必须为正；同一层连续获得资格达到阈值后，下一次资格必须让给仍有合格候补的下一层一次，之后该层可以重新参与竞争。
4. 释放席位按批次登记，批次号非空、席位数为正且不超过单批上限；同一批次再次释放按追加处理，已关闭批次拒绝追加。
5. 发资格时先看最高层，同层按序号先来先得；达到配额的层直接跳过，继续向下找；没有合格候补时返回明确错误，不得空发。
6. 每发出一份资格就从释放批次里扣掉一个剩余席位；剩余席位为零时再发资格返回批次耗尽错误；批次关闭后不得再发。
7. 接受资格只对待响应状态生效；到达或超过响应截止时刻的资格按过期处理，席位退回批次、候补移出队列；成功接受后候补转为已转正。
8. 放弃资格记入放弃态并退回席位，同一份资格不得二次放弃。
9. 过期清理按绝对过期时刻扫描排队中的候补，过期的移出队列并返回条数；同一时刻重复清理返回零。
10. 让位计数只属于一个释放批次，批次关闭即清零，不跨批次累计；新开的批次从零开始。
11. 候补者放弃资格后重新加入，按新序号排到队尾，原顺位不恢复。
12. 过期清理只处理排队中的候补，已经发出的待响应资格不因这次清理失效，仍然只按自己的响应截止时刻判定。

硬性约束：单批席位数、队列总量与每层配额都是硬上限，先到先得，不允许静默截断；同一候补者同时只能持有一个待响应资格；发资格、接受、放弃、过期清理与批次关闭对同一批次必须串行生效，任何一步失败都不得扣掉席位或移出候补；让位计数按批次隔离，批次关闭后归零。

验收要求：go test ./... 的十五条用例全部通过，测试文件不得改动、不得跳过；另外自行验证并发发资格与批次关闭不会超发席位。交付 booking_waitlist_priority.go 和一份状态转移说明；模块路径与公开签名保持原样。

## 运行方式

在模块目录执行：

```
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1 -v
```
