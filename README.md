# batch56-go-app-session-01 / session_device_slots

模块路径：`gsb/batch56-go-app-session-01`
包名：`task`
实现文件：`session_device_slots.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-session-01` 导入实现）

## 题面

季度账号安全审计翻到一条记录：某位运营在会议室的新平板上登录后，家里每天都要用的手机被踢下线；同一台手机当晚重登三次，在线设备数却一路涨到上限，第二天又踢掉另一台设备；更奇怪的是管理员给自己留的保留会话，在一次常规清理里也被踢掉了。审计同学把登录时间线和设备清单并排铺开，发现槽位从没被当成固定配额来管。问题落在模块 `gsb/batch56-go-app-session-01` 的文件 `session_device_slots.go`，包名 `task`，核心类型 `DeviceSlotEvictor`，负责设备登记、槽位占用、淘汰顺序与保留槽位。

关键方法签名：
NewDeviceSlotEvictor() *DeviceSlotEvictor
SetSlotLimit(accountID string, limit int) error
RegisterDevice(accountID, deviceID, fingerprint string, trusted bool, at int64) (Device, error)
SetTrusted(accountID, deviceID string, trusted bool) error
OccupySlot(accountID, deviceID string, at int64) (Session, error)
ReuseSlot(accountID, deviceID string, at int64) (Session, error)
EvictByPolicy(accountID string, at int64) (Eviction, error)
RenewSession(sessionID string, at int64) (Session, error)
ReleaseSlot(sessionID string, at int64) error
ReserveSlot(accountID, deviceID string, at int64) (Session, error)
ExplainEviction(accountID string) (Eviction, bool)
ListActive(accountID string) []Session
SlotState(accountID string) (SlotView, error)
Snapshot() ([]byte, error) 与 Restore([]byte) error

需要落地的行为：
1. 账号默认持有三个普通槽位，SetSlotLimit 可按账号调整；账号标识为空返回 ErrInvalidAccount，上限非正返回 ErrInvalidLimit。
2. RegisterDevice 登记设备并给出稳定标识，账号、设备与指纹都不能为空；同一设备重复登记返回首次登记那条，首次见面时刻不变；指纹冲突返回 ErrDeviceConflict。
3. OccupySlot 只为新设备占用槽位：已达上限时先按固定顺序选出一台淘汰，再在同一原子步骤里建立新会话，不出现先建后踢的中间态。
4. 淘汰顺序固定为未信任优先、最近活跃升序、登录创建时刻升序；三条都比不出结果时按会话标识升序，同一份账每次算出结果一致。
5. 被淘汰会话立即转 revoked，撤销代际加一；活动槽位数回到上限内，ExplainEviction 返回被淘汰的会话、设备、原因、时刻与代际。
6. 同一设备重复登录复用原槽位：ReuseSlot 返回原会话标识、刷新活跃时刻，不新增槽位；无活动会话返回 ErrNoActiveSession，设备未登记返回 ErrDeviceNotFound。
7. 已淘汰或已释放的会话不能再续期，返回 ErrSessionNotActive；不存在返回 ErrSessionNotFound；续期只改活跃时刻。
8. ReleaseSlot 释放活动会话或保留会话并腾出槽位，重复释放返回 ErrSessionNotActive；释放后新设备登录直接占空位，不再触发淘汰。
9. 保留槽位由 ReserveSlot 建立，状态为 reserved，不计入普通上限也不参与淘汰；普通槽位占满时即便只有保留会话在场也不能淘汰它，没有可淘汰对象返回 ErrNoEvictionCandidate。
10. ListActive 按创建时刻升序列出仍在占位的全部会话，含保留会话；SlotState 给出上限、已占普通槽位、保留槽位与会话清单。
11. 设备信任标记可由 SetTrusted 调整，调整后下一次淘汰按新标记重算；列表与槽位状态只反映本账号数据。
12. 快照恢复要保住设备、信任标记、各账号上限、会话状态、活跃时刻与撤销代际，以及最近一次淘汰记录；恢复后继续登录，淘汰结果不变。

硬约束有两类。一是原子与唯一：槽位占用与淘汰须在同一临界区内完成，同一设备同一时刻只能有一个活动会话，并发登录不能把同一槽位发给两台设备。二是顺序与边界：淘汰顺序固定可复算，保留槽位不参与淘汰也不占普通上限；被淘汰设备同秒重登、设备标识相同但系统版本不同、保留槽位超过普通上限时的准入顺序，这三处口径题面不给定论，按选定做法实现并在一页说明里写清，前后自洽即可。

验收只看本题：一次三台设备争两个槽位的淘汰清单，标明被淘汰会话、原因与撤销代际；一次同设备连续登录三次后的槽位账，要求槽位数不变、活跃时刻已刷新。`go test ./...` 的 15 条用例要全过，测试不改、不跳过。淘汰顺序与保留槽位怎么配合，请在交付文字里交代。

## 运行方式

```bash
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1 -v
```
