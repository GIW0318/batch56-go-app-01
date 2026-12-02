# batch56-go-app-session-08 / session_expiry_clocks

模块路径：`gsb/batch56-go-app-session-08`
包名：`task`
实现文件：`session_expiry_clocks.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-session-08` 导入实现）

## 题面

运维巡检表上并排躺着两条记录：一个会话五天没有用户操作，点刷新还能续期；另一个客服坐席每小时都在回复工单，却在第九小时整被踢下线。更奇怪的是后台每几分钟自动刷新令牌的定时任务，把本该过期的空闲会话一直续着。巡检员翻了半天日志才确认：系统只有一把空闲时钟，没有绝对上限，刷新也被算成了用户活动。问题落在模块 `gsb/batch56-go-app-session-08` 的文件 `session_expiry_clocks.go`，包名 `task`，核心类型 `SessionExpiryClocks`，负责会话双时钟、活动记录、批量扫描与过期收口。

关键方法签名：
NewSessionExpiryClocks(idleTTL, absoluteTTL int64) (*SessionExpiryClocks, error)
OpenSession(sessionID, accountID string, at int64) (Session, error)
TouchActivity(sessionID string, at int64) (Session, error)
RefreshToken(sessionID string, at int64) (Session, error)
ComputeDeadline(sessionID string) (Deadline, error)
ExtendIdle(sessionID string, by int64, at int64) (Session, error)
CapAbsolute(sessionID string, requested int64) (int64, error)
SweepExpired(now int64) (SweepResult, error)
RestoreExpired(sessionID string) (Session, error)
ListExpiring(now int64, within int64) []Session
Logout(sessionID string, at int64) (Session, error)

需要落地的行为：
1. 建会话：NewSessionExpiryClocks 要求空闲时长与绝对时长都为正，且绝对不短于空闲，否则 ErrInvalidConfig；OpenSession 要求两个标识非空，重复会话返回 ErrSessionExists。
2. 双时钟：登录时一次固定绝对到期，空闲到期按登录时刻加空闲时长；两把时钟都写进会话，绝对到期此后不再变化。
3. 活动：TouchActivity 只滑动空闲到期，新空闲到期取活动时刻加空闲时长，并封顶在绝对到期；最后活动时刻同步更新，活动只影响本会话，不同步改写其他会话的时钟。
4. 刷新不算活动：RefreshToken 只累加刷新次数，空闲到期与最后活动时刻都不变；刷新次数用于审计，不参与时钟计算。
5. 生效到期：ComputeDeadline 返回空闲到期、绝对到期与两者较早者；任何到期判定都以较早者为准。
6. 延长：ExtendIdle 把空闲到期延长指定时长，结果不得超过绝对到期；非正时长返回 ErrInvalidDuration。
7. 封顶：CapAbsolute 把请求的到期时刻夹到绝对到期以内，请求非正返回 ErrInvalidDuration。
8. 过期即死：活动或刷新到达生效到期时，会话立即转已过期并记下过期时刻，返回 ErrSessionExpired；过期会话不可恢复，RestoreExpired 返回 ErrSessionExpired。
9. 扫描：SweepExpired 批量把生效到期不晚于当前时刻的活跃会话转已过期，返回按标识升序的清单；重复扫描不重复处理。
10. 到期前最后一次活动与扫描并发时，以会话版本为准，只有一方生效：要么按活动续期，要么按到期置过期，不出现既续期又过期。
11. 维护窗口内延迟到达的活动记录不补算空闲时钟，按到达时刻是否已过生效到期判定，过期的照常拒绝。
12. 同一账号的多个会话各自独立计时，一个会话过期或登出不影响其他会话；登出只对活跃会话生效，登出后活动返回 ErrSessionState；登出与过期都只改本会话的状态与版本号。

硬约束有两类：绝对到期在登录时固定且不可被任何活动或刷新延长；扫描按会话版本幂等，已续期的会话不会被旧快照误杀。第 10 至 12 条是本次判定边界，重置绝对到期或复活过期会话都视为未通过。

巡检结论按会话逐条写清登录时刻、最后活动、空闲到期、绝对到期与最终状态，并注明被哪一次判定收口，附上每条会话的版本号；`go test ./...` 的记录随结论附上。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
