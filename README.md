# batch56-go-app-catalog-04 / catalog_channel_fullsync

模块路径：`gsb/batch56-go-app-catalog-04`
包名：`task`
实现文件：`catalog_channel_fullsync.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-catalog-04` 导入实现）

## 题面

渠道对接评审会上，运营把三张截图并排投在屏幕上：全量同步跑到一半时有人在后台改了价格，同步完成后渠道价格又变回旧值；渠道侧多出的两个自建 SKU 在同步结束后被直接下架，渠道方当天就发来投诉；上一次同步还没确认，运营又点了一次全量，两个会话互相覆盖，价格在半小时里跳了四次。技术组承认现在的同步只做了整表覆盖，没有代际概念。问题落在模块 `gsb/batch56-go-app-catalog-04` 的文件 `catalog_channel_fullsync.go`，包名 `task`，核心类型 `ChannelFullSyncAligner`，负责目录代际、全量基线、增量队列、渠道游标与多余项确认。

关键方法签名：
NewChannelFullSyncAligner() *ChannelFullSyncAligner
RegisterLocalSKU(skuID string, price int64) error
BeginFullSync(channelID string) (SyncSession, error)
SnapshotGeneration(sessionID string) (int64, error)
QueueDelta(channelID, skuID string, price int64) (DeltaEntry, error)
ApplyFullResult(sessionID string, items []ChannelItem) (FullResult, error)
CompleteSync(sessionID string) (SyncSession, error)
ApplyDeltaAfter(sessionID string) ([]DeltaEntry, error)
MarkExtra(channelID, skuID string) (PendingItem, error)
ResolvePending(channelID, skuID string, keep bool) (PendingItem, error)
ListPending(channelID string) []PendingItem
AckChannel(channelID string, cursor int64) error
AbortSync(sessionID string) error
ChannelCursor(channelID string) (int64, error)
ChannelPrice(channelID, skuID string) (int64, bool)
SessionState(sessionID string) (string, error)

需要落地的行为：
1. 注册本地 SKU 要求标识非空、价格不为负，否则分别返回 ErrInvalidSKU 与 ErrInvalidDelta；同一标识重复注册以最后一次价格为准。
2. BeginFullSync 要求渠道标识非空，否则返回 ErrInvalidChannel；开始时钉住当时的目录代际，同一渠道已有进行中的会话返回 ErrSyncInProgress。
3. 全量期间本地改价只写入增量队列：QueueDelta 递增目录代际并给出递增序号，条目带代际与序号，尚未重放前不得改动渠道侧价格。
4. QueueDelta 校验渠道、SKU 与价格，非法输入分别返回 ErrInvalidChannel、ErrInvalidSKU、ErrInvalidDelta，失败不得推进代际或占用序号。
5. ApplyFullResult 只暂存渠道基线：基线包含渠道返回的在售项，本地不认识的 SKU 记为多余项候选；暂存阶段渠道价格保持不变。
6. CompleteSync 提交基线并记录多余项为待确认；未暂存基线就完成返回 ErrSyncState；完成后会话进入已完成，游标按会话序号推进。
7. 渠道多出的 SKU 只标记待确认，不自动删除：ListPending 只列待确认项，MarkExtra 重复标记幂等，ResolvePending 可确认保留或确认删除，未知待确认项返回 ErrPendingNotFound。
8. 全量完成后按序号重放增量：ApplyDeltaAfter 只应用代际晚于钉住代际且尚未应用的条目，按序号先到先应用；重复调用不得重复应用，渠道价格取序号最大的那条。
9. 重放前必须先完成全量：未完成即重放返回 ErrSyncState；全量开始前已经生效的增量不进入本次重放，渠道保持基线价格。
10. AbortSync 中止会话并保留渠道原状态：暂存基线不提交，渠道价格不变，已排队增量不重放；中止后允许重新发起全量。
11. 增量队列在全量完成前积压超过容量时，按队列容量拒绝新条目并返回错误，不得静默丢弃已排队条目；渠道确认游标落后时本地再次发起全量必须被拒绝，待确认的多余项在渠道侧被删除后应能收敛为已确认删除。

硬约束有两类：一是全量开始时钉住目录代际，期间本地变更只入队列，完成后按序号重放且重放幂等；二是同一渠道同时只有一个会话，多余项只标记不删除，游标确认后才能再开下一次全量。第 3、8、9、11 条按上述口径处理，不得用整表覆盖或自动删除渠道多余项替代。

最后交一份五段时序表，覆盖全量的开始、基线、完成、重放与确认，每段标出钉住代际、队列序号、渠道价格和待确认项，并附 `go test ./...` 输出。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
