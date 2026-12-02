# batch56-go-app-session-10 / session_sso_ticket

模块路径：`gsb/batch56-go-app-session-10`
包名：`task`
实现文件：`session_sso_ticket.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-session-10` 导入实现）

## 题面

<!-- prompt:start -->
接口契约评审开到一半，身份中心与两个业务应用的负责人把兑换记录投在屏幕上：同一张登录票据被两个应用各兑换了一次，两个会话都在正常使用；同一个应用重复兑换，每次都新建会话，在线设备数直接翻倍；某应用登出时误用了全局入口，把其他应用的会话一起踢掉；还有人把票据拿去换另一个受众的会话，居然也换到了。评审现场临时约定了几条口径，却没人能指出现有记录里哪一条已经真正落地。问题落在模块 `gsb/batch56-go-app-session-10` 的文件 `session_sso_ticket.go`，包名 `task`，核心类型 `SSOTicketExchange`，负责票据签发、受众绑定、一次性兑换、幂等窗口与登出范围。

关键入口：
`NewTicketExchange(idempotencyWindow int64) *SSOTicketExchange`
`IssueTicket(id, userID, audience string, issuedAt, expiresAt int64) (Ticket, error)`
`BindAudience(ticketID, appID string) error`
`ExchangeTicket(ticketID, appID string, at int64) (ExchangeResult, error)`
`RejectReplay(ticketID string, at int64) error`
`ExpireTicket(ticketID string) error`
`RevokeTicket(ticketID string) error`
`LogoutApp(appID string) (int, error)`
`LogoutAll(ticketID string) (int, error)`
`ListSessions(ticketID string) []Session`
`GetTicket(ticketID string) (Ticket, error)`
`SessionState(sessionID string) (Session, error)`
`ActiveSessionCount(appID string) int`

需要落地的行为：

1. 票据包含编号、用户、受众、签发时刻与过期时刻；编号、用户、受众为空或过期时刻不晚于签发时刻返回 ErrInvalidTicket，重复编号不覆盖原票据。
2. 票据只能由受众应用兑换；应用标识为空返回 ErrInvalidApp，应用与受众不一致返回 ErrAudienceMismatch，且票据保持已签发，不产生会话。
3. 兑换成功时票据转为已兑换并记录兑换应用与兑换时刻，同时建立一个有效会话；会话编号由票据编号与序号拼成。
4. 票据一次性：同一票据在同一应用重复兑换，在幂等窗口内返回同一个会话并标记为重放；窗口外的重复兑换返回 ErrReplayWindowExpired，不得新建会话。
5. 幂等窗口由构造时给定，按秒计；窗口边界按兑换时刻之差不超过窗口判定，窗口为负按零处理；窗口内重放不刷新兑换时刻。
6. 票据到达过期时刻后兑换返回 ErrTicketExpired，并把票据置为已过期；手工过期同样拦截兑换。
7. 已撤销的票据不能再兑换，返回 ErrTicketRevoked；撤销不影响撤销前已经建立的会话。
8. 应用登出只撤销该应用名下的有效会话，返回撤销条数；其他应用的会话不受影响。
9. 全局登出按票据撤销该票据派生的全部会话，返回撤销条数；同一应用下由其他票据派生的会话不受影响。
10. 会话状态可查：SessionState 返回会话，未知编号返回 ErrSessionNotFound；ListSessions 按创建时刻、再按编号返回某票据派生的会话。
11. ActiveSessionCount 返回某应用当前有效会话数，登出与撤销之后随之减少。
12. GetTicket 返回票据当前状态；未知票据返回 ErrTicketNotFound，RejectReplay 对未知票据同样返回该错误。

硬约束有两类：一是并发兑换同一票据只能产生一个会话，重放请求返回同一个会话号而不是新建；二是登出范围不得越界，单应用登出不能波及其他应用，按票据全局登出不能波及同应用下其他票据的会话。第 4、9 条按上述口径处理，不得靠每次兑换新建会话再删旧会话做出一次性效果。

验收：`go test ./...` 的 15 条用例全绿，测试不得改动、不得跳过；再用临时程序让八路并发兑换同一票据，确认只产生一个会话。交付实现、跑测记录与一页兑换与登出范围说明，写清窗口起算、受众匹配与两类登出的边界。
<!-- prompt:end -->

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
