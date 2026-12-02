# SSO 票据兑换与登出范围说明（batch56-go-app-session-10）

实现文件：`session_sso_ticket.go`（包 `task`，核心类型 `SSOTicketExchange`）。
配套验收：`tests/test_session_sso_ticket_test.go` 15 条用例全部通过，测试未改动。

## 1. 票据与会话模型

- `Ticket`：`ID / UserID / Audience / IssuedAt / ExpiresAt / Status / ConsumedBy / ConsumedAt`，状态机 `issued → consumed`，旁路终态 `expired`、`revoked`。
- `Session`：`ID / TicketID / AppID / UserID / CreatedAt / Active`。一张票据在本实现中**至多派生一个会话**；会话编号为 `{票据编号}-{序号}`，序号取该票据已有会话数 + 1（首张即 `t1-1`）。
- 所有 map 与状态迁移由同一个 `sync.Mutex` 保护，`ExchangeTicket` 的“校验 → 判状态 → 建会话/返回重放”在同一临界区内完成，并发兑换被串行化。

## 2. 受众匹配（堵住“换另一个受众的会话”）

- 受众在 `IssueTicket` 时固化为 `Ticket.Audience`。签发校验：编号/用户/受众任一为空，或 `ExpiresAt <= IssuedAt`，返回 `ErrInvalidTicket`；重复编号返回 `ErrTicketExists` 且**不覆盖**原票据。
- `ExchangeTicket` 按固定顺序校验，任一失败都不产生任何副作用：
  1. 票据不存在 → `ErrTicketNotFound`；
  2. `appID == ""` → `ErrInvalidApp`；
  3. `appID != Ticket.Audience` → `ErrAudienceMismatch`，票据保持 `issued`，`ConsumedBy/ConsumedAt` 为空，不建会话，`ActiveSessionCount` 不变；
  4. 再进入过期/撤销/一次性窗口判定。
- `BindAudience(ticketID, appID)` 是同一套只读匹配检查（未知票据 `ErrTicketNotFound`，空应用 `ErrInvalidApp`，不匹配 `ErrAudienceMismatch`，匹配返回 nil）。因此评审现场“同一张票据被两个应用各兑换一次”在第 3 步即被拒绝，只有受众应用 `app-a` 能兑换 `app-a` 的票据。

## 3. 幂等窗口起算（堵住“重复兑换翻倍建会话”）

- 窗口在构造时给定，单位秒：`NewTicketExchange(window)`；`window < 0` 归一为 `0`（仅同一时刻的重复算窗口内）。
- **窗口锚点是第一次成功兑换的时刻** `at`，写入 `Ticket.ConsumedAt`。窗口判定为闭区间：
  `at - ConsumedAt <= window` → 窗口内，返回原会话且 `Replayed=true`；
  `at - ConsumedAt > window` → `ErrReplayWindowExpired`，**不新建会话**，票据与锚点均不变。
- 边界与测试口径一致（window=10，首兑 at=200）：at=210 时差为 10，放行并返回同一会话；at=211 时差为 11，拒绝。
- **窗口内重放不刷新 `ConsumedAt`**，也不改写 `ConsumedBy`，窗口不会被重复请求滑动延长；这是 210 的边界重放后 211 仍被拒的原因。
- `RejectReplay(ticketID, at)` 是同一判定的只读预检：未知票据返回 `ErrTicketNotFound`；已消费票据按上述锚点判定（窗口内 nil，窗口外 `ErrReplayWindowExpired`）；尚未消费的票据没有锚点，返回 nil。
- 一次性效果不靠“新建再删旧”：窗口外路径直接返回错误，插入会话的代码只存在于 `issued` 首次兑换分支。

## 4. 并发一次性（硬约束）

8 个 goroutine 以同一时刻 `at=200` 兑换同一票据 `cc-t1`：锁内只有一个调用完成 `issued → consumed` 并创建 `cc-t1-1`（`FRESH=1`），其余 7 个调用读到 `consumed` 且差值为 0，全部返回同一 `Session.ID`（`REPLAY=7`），无错误；`ActiveSessionCount("app-a")=1`、`ListSessions("cc-t1")=1`。同程序另跑 20 组“每轮新票据 + 八路”压力轮与负窗口轮，结果一致；`go run -race` 与 `go test -race` 均无 data race。

## 5. 过期与撤销

- 时间过期：兑换时刻 `at >= ExpiresAt`（**到期那一刻即过期**，闭边界）返回 `ErrTicketExpired` 并把票据置为 `expired`；`ExpireTicket(id)` 手工置 `expired` 后，兑换同样返回 `ErrTicketExpired`。
- 撤销：`RevokeTicket(id)` 对存在的票据置 `revoked`（已签发、已消费均可）；兑换时撤销状态优先于窗口重放判定，返回 `ErrTicketRevoked`。撤销**不触碰**已建立的会话，会话仍 `Active=true`，`SessionState` 可查——撤销拦的是“后续兑换”，不是“既有会话”。
- `GetTicket` / `ExpireTicket` / `RevokeTicket` / `RejectReplay` / `LogoutAll` 对未知票据统一返回 `ErrTicketNotFound`；`SessionState` 对未知会话返回 `ErrSessionNotFound`。

## 6. 两类登出的边界（堵住“误登出全局入口踢掉别人”）

| 入口 | 作用域匹配键 | 行为 | 返回值 | 边界保证 |
| --- | --- | --- | --- | --- |
| `LogoutApp(appID)` | `Session.AppID == appID && Session.Active` | 命中会话置 `Active=false` | 本次撤销条数 | 只动该应用名下会话；其他应用会话不受影响；不改任何票据状态；`appID==""` 返回 `ErrInvalidApp` |
| `LogoutAll(ticketID)` | `Session.TicketID == ticketID && Session.Active` | 命中会话置 `Active=false` | 本次撤销条数 | 只动该票据派生的会话；同一应用下其他票据派生的会话不受影响；不修改票据状态；未知票据返回 `ErrTicketNotFound` |
| `RevokeTicket(ticketID)` | `Ticket.ID == ticketID` | 票据置 `revoked` | nil / `ErrTicketNotFound` | 仅阻止后续兑换；撤销前已建立的会话保持有效（与登出语义不同） |

- 登出/撤销只把会话标记为失活，`ActiveSessionCount(appID)` 每次实时统计 `AppID` 匹配且 `Active=true` 的会话，因此登出后计数立即减少。
- `ListSessions(ticketID)` 返回该票据派生会话的副本，按 `CreatedAt` 升序、再按 `ID` 升序排序；未知票据返回空切片（长度 0）。

## 7. 验证与复现

```bash
cd /home/cat/feedback/uid65607
gofmt -l .                 # 无输出
go vet ./...               # 通过
go build ./...             # 通过
go test ./... -count=1 -v  # 15/15 PASS，记录见 artifacts/go-test-record.log
go test -race ./... -count=1
```

八路并发临时程序位于 `/tmp/sso-concurrent-check`（模块外，用 `replace` 指向本模块；源码存档 `artifacts/concurrent_check_main.go.txt`）：

```bash
cd /tmp/sso-concurrent-check && go run .        # CONCURRENT_CHECK_RESULT=PASS
cd /tmp/sso-concurrent-check && go run -race .  # 无 race，PASS
```

原始跑测记录：`artifacts/go-test-record.log`、`artifacts/go-test-race-record.log`、`artifacts/concurrent-check.log`、`artifacts/concurrent-check-race.log`。
