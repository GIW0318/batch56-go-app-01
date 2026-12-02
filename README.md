# batch56-go-app-filevault-03

- 模块路径：`gsb/batch56-go-app-filevault-03`
- 包名：`task`
- 实现文件：`filevault_resume_ticket.go`
- 测试目录：`tests/test_filevault_resume_ticket_test.go`

## 题面

跨城同步的任务中断了三天，这条链路跨了两个可用区，中断期间的进度只能靠服务端记录还原。恢复时运维发现两件事：一是客户端报的偏移比服务端实际进度靠前，照着接会把已经传过的块再传一遍，还会跳过缺块；二是这三天里分块规则改过一版，旧会话按新规则恢复后进度对不上。更糟的是两个恢复进程同时拿着同一张凭证写进度，最后落了两份互不相同的记录。

请在 gsb/batch56-go-app-filevault-03 的 filevault_resume_ticket.go 中实现 FilevaultResumeTicket，把续传凭证、分块规则版本与服务端块位图绑在一起，恢复只认服务端位图。

需要落实的公开入口：NewFilevaultResumeTicket(chunkSize, totalChunks int, ticketTTLMillis int64) *FilevaultResumeTicket；CreateSession(sessionID string) (Session, error)；IssueTicket(sessionID string, now int64) (Ticket, error)；Resume(ticketID string, clientOffset int64, now int64) (ResumeResult, error)；ApplyChunkRule(ruleVersion int) error；GetBitmap(sessionID string) (Bitmap, error)；ConfirmChunk(sessionID string, chunk int) error；InvalidateTicket(ticketID, reason string) error；ReleaseTicket(ticketID string) error；ListConfirmed(sessionID string) []int；RestartSession(sessionID string) (Session, error)；TicketState(ticketID string) (Ticket, error)。

行为要求：

1. 新建会话绑定当前分块规则版本；凭证绑定会话、规则版本与服务端位图摘要，签发时写入签发时刻、到期时刻与 active 状态。
2. 恢复起点只看服务端位图：从第一个未确认块开始，StartOffset 按块大小对齐到该块，结果里带上已确认块数；客户端声明的偏移只作提示，不参与计算，指向已确认块中间时也一样。
3. 确认新块后服务端位图摘要更新，同一会话尚未使用的凭证同步刷新摘要，不因进度推进而失效。
4. 同一会话同时只允许一张有效凭证，重复签发返回 ErrTicketActive。
5. 同一凭证并发恢复只有一个成功，其余返回 ErrTicketOccupied；ReleaseTicket 把占用中的凭证放回 active，可以再次恢复，占用不因连接断开自动释放。
6. 分块规则版本前进后，绑定旧版本的凭证立即失效，恢复返回 ErrRuleVersionChanged；规则版本只能前进，回退返回 ErrRuleVersionNotAdvancing。
7. 已确认块在重开会话后可继承；RestartSession 把会话重绑到当前规则版本并作废旧凭证，之后可以签发新凭证继续恢复。
8. 凭证有效期有上限，构造传入的超长有效期按七天截断；超过到期时刻恢复返回 ErrTicketExpired，凭证状态转为 expired，过期凭证不会因重新签发而复活。
9. 块下标越界返回 ErrChunkOutOfRange，负数同样拒绝，位图保持不变；ListConfirmed 按升序返回。
10. 作废凭证后再恢复返回 ErrTicketInvalid，作废原因留在凭证状态里。
11. 凭证的位图摘要与服务端不一致时拒绝恢复，不允许拿别的会话或旧位图的凭证顶替。
12. 并发确认与恢复同时发生时，位图、摘要与凭证状态要么是变更前的一致状态，要么是变更后的一致状态，不出现半更新。

硬约束一：互斥与并发。同一凭证只允许一个恢复获得执行权，位图摘要与凭证状态的更新在同一把锁内完成。

硬约束二：资源上限。凭证有效期有七天硬顶，构造传入更长一律截断；规则版本变化、显式作废与过期三条路径都要让凭证不可用，上限不能绕过。

实现与跑测输出之外，用半页把凭证失效与恢复起点的判定写清楚，再附一张凭证从签发到释放的状态变化小表。

go test ./... 的 15 个检查全部通过，测试与断言保持原样；并发恢复与规则切换各做一次自查。

## 运行

在模块目录执行：

```bash
go test ./...
```
