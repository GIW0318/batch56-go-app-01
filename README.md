# batch56-go-app-session-06 / session_snapshot_replay

模块路径：`gsb/batch56-go-app-session-06`
包名：`task`
实现文件：`session_snapshot_replay.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-session-06` 导入实现）

## 题面

故障复盘的时间线排着三件事：重启后，一个半小时前已登出的会话又能访问后台；快照之后登录的用户集体掉线，日志里却找不到重放入口；恢复还没结束，新登录已经进来，完成时被快照整段盖掉。值班同学把快照、操作日志与准入记录并排贴在墙上，才发现恢复只做了半套。问题落在模块 `gsb/batch56-go-app-session-06` 的文件 `session_snapshot_replay.go`，包名 `task`，核心类型 `SessionSnapshotReplay`，负责快照代际、操作日志重放、登出墓碑与恢复期准入。

关键方法签名：
NewSessionSnapshotReplay(opts ReplayOptions) (*SessionSnapshotReplay, error)
Login(sessionID, userID string, expiry int64) (Operation, error)
Renew(sessionID string, expiry int64) (Operation, error)
Logout(sessionID string) (Operation, error)
RecordOperation(op Operation) (Operation, error)
SessionState(sessionID string) (SessionView, bool)
Sessions() []SessionView
TakeSnapshot() (Snapshot, error)
RestoreFromSnapshot(snap Snapshot) (RestorePlan, error)
ReplayOperations(ops []Operation) (int, error)
ApplyTombstone(sessionID string) error
VerifyGeneration(gen int64) error
RejectStale(ops []Operation) ([]Operation, error)
SealRestore() (int, error)
PendingOps() []Operation
CurrentGeneration() int64

需要落地的行为：
1. 建服务要求待接收队列上限为正，否则返回 ErrInvalidOptions。
2. 登录要求会话号与用户号非空、过期时刻为正，空值返回 ErrInvalidSession，非正过期返回 ErrInvalidExpiry；同一会话仍在有效态时重复登录返回 ErrSessionExists；序号从一递增，代际取当前值。
3. 续期只对有效会话生效：空会话号 ErrInvalidSession，未知会话 ErrSessionNotFound，已登出 ErrSessionLoggedOut，过期非正 ErrInvalidExpiry，不大于当前过期 ErrExpiryNotForward。
4. 登出写墓碑并置无效；重复登出 ErrSessionLoggedOut，未知会话 ErrSessionNotFound；墓碑是终态，之后同一会话的登录不得复活。
5. TakeSnapshot 捕获有效会话、墓碑与快照代际，代际每次递增；快照与登出同时发生时，登出只能落在快照内或快照后的日志里，恢复后都必须已登出。
6. RestoreFromSnapshot 加载有效会话与墓碑，重放起点定为快照代际并进入恢复态；空快照或负代际返回 ErrInvalidSnapshot；加载失败保留恢复前的会话与墓碑，不得清空墓碑。
7. VerifyGeneration 对小于等于重放起点的代际返回 ErrStaleGeneration；RejectStale 只保留代际大于快照代际的操作，旧代际操作一律丢弃。
8. ReplayOperations 只在恢复态可用，否则 ErrNotRestoring；按序号升序重放，只接受大于快照代际的操作，登录写会话、续期推进过期、登出写墓碑，返回实际应用条数。
9. 墓碑优先于快照：快照里的有效会话遇到日志中的同会话登出必须转为已登出；已写墓碑的会话遇到更晚的登录操作也不得复活，快照自带的墓碑同样生效。
10. 重放按序号幂等：同一批重放两次，第二次应用为零，状态与过期不变；续期重复应用不再推后过期。
11. 恢复期间的登录、续期与登出按序号进待接收队列，SealRestore 按序各应用一次并返回条数，之后的新请求直接生效，重复 SealRestore 返回 ErrRestoreSealed；超限或等待超时按同一原因拒绝，超限返回 ErrPendingQueueFull。
12. 恢复期间的并发登录必须拿到互不重复的序号并全部入队，就绪后各应用一次；快照、重放、查询与会话列表在并发读写下面向调用方只能看到完整旧状态或完整新状态。

硬约束有三类：一是快照与日志都带单调代际，重放只接受大于快照代际的日志；二是登出墓碑优先于快照与后续登录，任何恢复都不得复活已登出会话；三是恢复期请求先排队、就绪后按序各应用一次，重放按序号幂等。第 5、6、11 条按上述口径处理，不得用跳过墓碑或让排队请求直接生效来替代。

复核时把重启前后的快照代际、重放起点与墓碑清单摊成时间线，逐条核对；在模块目录跑通 go test ./...，并附一页恢复准入与队列说明。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
