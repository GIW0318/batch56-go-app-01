# FilevaultSessionTakeover 接管时序说明（一页版）

## 1. 要解决的三类事故

- 双客户端并发续传同一文件键：两个活跃会话并行写块，后写覆盖先写，落盘校验失败。
- 接管时整份复制旧位图：脏摘要块被当成已完成，新会话永远补传不到该块。
- 同一文件键反复易手：没有代际与硬顶，最终哪份位图算数无法确定。

## 2. 关键数据模型

- 管理器内以 `fileKey -> fileKeyState` 索引，每个文件键独立持有：会话谱系 `sessions`（按代际 1,2,3… 顺序追加）、当前 `activeID`、`takeoverCount`。
- 每个会话 `sessionRecord` 自带整块位图 `chunks []ChunkState`，块状态只有 `pending` / `confirmed` / `inherited`，并保存各自摘要；不与其他会话共享底层数组。
- 管理器只有一把互斥锁 `mu`：开会、接管、提交、继承、关闭、放弃以及位图/计数读取全部在同一临界区内完成，位图与接管计数不可能被并发写坏。

## 3. 会话状态机

```
OpenSession -> active
active --TakeOver------> taken_over（冻结，交出候选块）   新会话进入 active（代际 +1）
active --CloseSession--> closed（要求全部块非 pending，让出文件键）
active --AbortSession--> aborted（位图清空，让出文件键）
```

终态会话拒绝再提交：`taken_over -> ErrSessionTakenOver`、`closed -> ErrSessionClosed`、`aborted -> ErrSessionAborted`，按会话代际（记录自身状态）拒绝，与当前活跃会话是谁无关。

## 4. 正常接管时序（同一把锁内串行完成）

1. 客户端 B 调 `TakeOver(fileKey, owner)`。
2. 临界区内先查硬顶：`takeoverCount >= MaxTakeovers` 直接返回 `ErrTakeoverLimit`，当前会话不冻结、不产生新会话。
3. 取出活跃会话 G(n)，统计候选块数 = `confirmed + inherited` 的块数（`Candidates`）。
4. G(n) 状态置为 `taken_over` 并从 `activeID` 退位；新建 G(n+1)，位图全部为 `pending`，记录 `predecessor` 指向 G(n)，`takeoverCount++`，G(n+1) 成为唯一活跃会话。
5. B 调 `InheritBlocks(G(n+1), verify)`：逐块遍历 G(n) 的非 pending 块，每块单独调用 `verify(index, digest)`——
   - 通过：G(n+1) 同序号块标记 `inherited` 并保留原摘要；
   - 不通过：该块保持 `pending` 并进入 `Rejected`，必须由新会话重新 `SubmitChunk`，计数从零开始。禁止整份复制位图。
6. B 补齐剩余块后 `CloseSession`：全部块非 pending 才允许关闭，返回已完成块数并让出文件键。

## 5. 迟到提交与并发护栏

- 被接管方 G(n) 的迟到 `SubmitChunk` 命中 `taken_over` 分支返回 `ErrSessionTakenOver`，不写盘、不触碰 G(n+1) 的位图，因此无法覆盖新会话已确认的块。
- 并发 `OpenSession`：临界区内检查 `activeID`，同一文件键只有第一个调用成功，其余全部 `ErrActiveSession`（场景测试 32 goroutine 仅 1 个成功）。
- 并发 `TakeOver`：同样在临界区内串行，每次成功代际加一、计数加一；到达硬顶后所有后续调用一律 `ErrTakeoverLimit`，无任何旁路可以绕过。
- 并发提交同一块：首个提交写入并计位图，其余得到 `ErrChunkAlreadyConfirmed`，位图只计一次、摘要唯一。
- 接管上限按文件键独立计数；新文件键从空位图、代际 1、计数 0 重新开始。

## 6. 不变量

- 任一时刻每个文件键至多一个 `active` 会话。
- 活跃会话位图 = 其自身 `confirmed` ∪ `inherited` 块，按序号升序返回。
- 代际只增不减，`ListSessions` 顺序即最终位图权威谱系；最后一个活跃会话的位图是唯一算数的位图。
