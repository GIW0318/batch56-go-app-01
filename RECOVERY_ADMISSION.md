# 恢复准入与队列说明

模块：`gsb/batch56-go-app-session-06`  
实现：`session_snapshot_replay.go`，包 `task`，核心类型 `SessionSnapshotReplay`

## 1. 时间线核对

下表使用真实 API 串联“重启前快照 → 重启加载 → 日志重放 → 恢复期排队 → Seal 放行”。序号 `Seq` 是操作幂等键，代际 `Generation` 是快照水位；两者独立单调。

| 节点 | 动作与结果 | 代际 / 起点 | 有效会话 | 墓碑清单 |
| --- | --- | --- | --- | --- |
| T0 | `Login(alice,u-alice,1000)` seq=1；`Login(bob,u-bob,2000)` seq=2；`Login(carol,u-carol,3000)` seq=3 | op gen=0 | alice,bob,carol | 无 |
| T1 | 1.5 小时前的 `Logout(alice)` seq=4，写墓碑并置无效 | op gen=0 | bob,carol | `[alice]` |
| T2 | `TakeSnapshot()`：快照只收有效会话和墓碑；返回 `Generation=0`，随后当前代际变 1 | snap G=0；floor=0；Current=1 | `[bob(exp2000,LastSeq2), carol(exp3000,LastSeq3)]` | `[alice]` |
| T3 | 快照后日志：`Login(dave)` seq=5 gen=1；`Renew(bob,2500)` seq=6；`Logout(carol)` seq=7；`Login(erin)` seq=8 | op gen=1 | 旧进程内存含 dave/erin，carol 已登出 | `[alice,carol]` |
| T4 | 重启后的新服务 `RestoreFromSnapshot(snap)`：原子加载快照并进入恢复态 | plan=`{SnapGen:0,ReplayFloor:0}` | bob=2000，carol 在快照中仍有效 | `[alice]`；快照自带墓碑立即生效 |
| T5 | `ReplayOperations` 乱序传入 T3 四条日志：先按 Seq 升序，只接受 `Gen>0`；首跑 applied=4，同批二跑 applied=0 | floor 固定 0 | bob=2500；dave、erin 生效 | 重放 `Logout(carol)` 后 `[alice,carol]` |
| T6 | 恢复期新请求入队：`Login(frank,6000)` seq=9；`Renew(bob,3000)` seq=10；`Logout(dave)` seq=11。Seal 前查询仍是旧提交态 | queue gen=1 | frank 不可见；bob 仍 2500；dave 仍有效 | 队列不提前改墓碑 |
| T7 | `SealRestore()` 按 Seq 各应用一次，返回 3，清空队列并结束恢复态 | 恢复态→ready | bob=3000；frank 有效；erin 有效 | dave 入墓碑；alice/carol 仍终态 |
| T8 | 再次 `SealRestore()` 返回 `ErrRestoreSealed`；之后 `Login(iris,7000)` seq=12 直接生效 | CurrentGeneration=1 | 新增 iris | 墓碑不变 |

实跑关键输出：

```text
SNAPSHOT before restart: generation=0 sessions=[sess-bob sess-carol] tombstones=[sess-alice] currentGeneration=1
RESTORE plan: snapshotGeneration=0 replayFloor=0 sessionCount=2 tombstoneCount=1
after restore before replay: alice valid=false bob expiry=2000 carol valid=true dave known=false erin known=false
REPLAY shuffled batch applied=4; second same batch applied=0
REJECT_STALE kept=4 ids=[sess-dave sess-bob sess-carol sess-erin]
QUEUED before seal: [frank login Seq9] [bob renew Seq10 expiry3000] [dave logout Seq11]
before seal visibility: frank known=false bobExpiry=2500 daveValid=true
SEAL applied=3 queuedSeqs=9,10,11
FINAL: alice invalid; bob valid expiry=3000 LastSeq=10; carol invalid LastSeq=7;
       dave invalid LastSeq=11; erin valid expiry=5000; frank valid expiry=6000
POST_SEAL direct iris seq=12 generation=1
```

快照与登出的竞争只有两种合法落点：登出先于快照时，ID 已在 `Snapshot.Tombstones`；登出后于快照时，操作代际为 `G+1`，由 `ReplayOperations` 以 `Gen>G` 接收。两条路径恢复后都必然登出。

## 2. 状态机与准入口径

- 构造要求 `ReplayOptions.MaxPending > 0`，否则 `NewSessionSnapshotReplay` 返回 `ErrInvalidOptions`。
- 正常态下 `Login/Renew/Logout` 校验后立即分配连续 `Seq` 和当前 `Generation` 并提交；校验失败不消耗序号。
- `TakeSnapshot` 捕获排序后的有效会话副本与墓碑副本；快照代际取当前水位，返回后水位加一。
- `RestoreFromSnapshot` 拒绝负代际和空快照（零值或会话、墓碑均空）。校验和临时装载完成后才替换状态；任何失败都保留恢复前会话与墓碑。
- 恢复态由 Restore 打开，`ReplayOperations` 仅在恢复态可用，否则 `ErrNotRestoring`。重放复制并按 `Seq` 升序排序，跳过 `Generation <= ReplayFloor` 的旧日志和已处理 `Seq`。
- `VerifyGeneration` 对 `gen <= 重放起点` 返回 `ErrStaleGeneration`；`RejectStale` 只保留严格大于快照代际的操作，不修改原切片。
- 墓碑是终态且优先级最高：快照自带墓碑、`ApplyTombstone`、重放登出、Seal 队列登出都会写入同一墓碑表；已墓碑会话的迟到登录在重放/Seal 收敛时跳过，绝不复活。
- 重放以 `Seq` 幂等：同一批第二次没有新序号可应用，返回 0；续期不会重复推进过期时间。
- 恢复期的三类写请求先经过输入和当前/队列投影校验，再按全局序号进入 `pending`；`PendingOps` 返回副本。队列长度达到 `MaxPending` 时立即返回 `ErrPendingQueueFull`。固定方法签名没有 Context 或等待超时字段，因此容量保护采用有界非阻塞拒绝；容量/等待类拒绝统一映射到 `ErrPendingQueueFull`，排队请求不会绕过 Seal 直接生效。
- `SealRestore` 排序队列并在锁内构造下一状态，逐条应用后一次性提交、清空队列、关闭恢复态；返回处理条数。重复 Seal 返回 `ErrRestoreSealed`；未进入恢复即 Seal 返回 `ErrNotRestoring`。Seal 后的新请求走正常立即提交路径。

## 3. 并发与一致性

所有状态读写都由同一个 `sync.RWMutex` 保护：写路径持写锁，查询持读锁；快照、`Sessions`、`PendingOps` 和操作批次均返回副本或先复制排序。并发登录在锁内分配序号，因此不会得到重复 `Seq`。`go test -race ./...` 下既定的 8 并发恢复登录用例通过，且未报告数据竞争。

## 4. 验证命令

```bash
cd /home/cat/feedback/uid65587
gofmt -l .
go build ./...
go vet ./...
go test ./... -count=1
go test ./... -count=1 -race
```

当前模块既定 `tests/` 下 15 条用例全部通过；`gofmt -l .` 无输出，`go build`、`go vet` 与 race 测试均通过。
