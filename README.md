# batch56-go-app-session-07 / session_logout_fanout

模块路径：`gsb/batch56-go-app-session-07`
包名：`task`
实现文件：`session_logout_fanout.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-session-07` 导入实现）

## 题面

值班交接时，一台平板上已经退出的账号，在另一部手机上还能下单；全局登出广播与单会话撤销广播几乎同时到达，顺序一换，已登出的会话又被并回有效；重复广播被应用两次，本地清理跑了两遍，日志里同一会话出现两条撤销记录。问题落在模块 `gsb/batch56-go-app-session-07` 的文件 `session_logout_fanout.go`，包名 `task`，核心类型 `LogoutRevocationSets`，负责登出事件的撤销集合、设备侧并集合并、作用域校验与按代际水位补齐。

关键方法签名：
NewLogoutRevocationSets() *LogoutRevocationSets
RegisterDevice(deviceID, accountID string) error
RegisterSession(deviceID, sessionID string, createdEpoch int64) error
AppendLogout(eventID, accountID, scope, target string, epoch int64) (LogoutEvent, error)
BuildRevocationSet(eventID string) (RevocationSet, error)
MergeIntoDevice(deviceID, eventID string) (DeviceState, error)
ApplyScope(deviceID, scope string, sessions []string) error
DetectMissing(deviceID string) []string
QueryRevoked(deviceID string) []string
SealEvent(eventID string) (LogoutEvent, error)
ReconcileWatermark(deviceID string, epoch int64) (DeviceState, error)

需要落地的行为：
1. 注册设备要求设备号与账号非空，重复注册返回 ErrDeviceExists，非法入参返回 ErrInvalidDevice。
2. 注册会话要求设备已存在、会话号非空、创建代际不为负；重复会话返回 ErrSessionExists，代际为负返回 ErrInvalidSession，设备不存在返回 ErrDeviceNotFound。
3. 生成登出事件要求事件号与账号非空、作用域取自 session、device、account、代际不为负；非法作用域返回 ErrInvalidScope，未知目标返回 ErrUnknownTarget。
4. 撤销集合按作用域解析：单会话只含目标会话；设备级含该设备全部会话；账号级含账号下全部设备的会话，按会话号升序排列。
5. 同一事件号重复提交且内容一致时返回原事件与原序号；内容不同返回 ErrEventExists。
6. 封存后事件不再变更：同号异内容提交或重复封存都返回 ErrEventSealed；封存事件仍可生成撤销集合与并入设备。
7. 并入设备按集合并集处理，只增不减；重复投递同一事件不改变集合，本地清理计数只加一次。
8. 事件到达顺序不影响结果：单会话事件与设备级事件以任意顺序投递，设备最终撤销集合相同。
9. 作用域只扩不缩：提案遗漏了设备已撤销的会话时返回 ErrScopeNarrowing；单会话作用域必须恰好一个会话，否则返回 ErrInvalidScope。
10. 水位推进只接受不降的代际，降低返回 ErrEpochRegression；推进后创建代际早于新水位且未撤销的会话全部并入，水位之外的会话保持原样。
11. 缺口检测返回设备上创建代际早于当前水位、仍未被撤销的会话，按会话号排序；未知设备返回 ErrDeviceNotFound。
12. 同一设备的集合查询与并集合并并发执行时，读方只能看到合并前或合并后的完整集合，不得看到半更新；多路事件并发并入后，撤销集合等于全部事件集合的并集，清理计数逐条累加。

硬约束有两类：一是并发与原子性，同一设备的合并与查询不得暴露半更新的集合，多路事件并发并入的并集与串行并入一致；二是幂等与顺序，撤销集合按并集合并、只增不减，重复与乱序到达不改变结果，作用域只扩大不缩小，账号撤销代际单调、设备按代际水位补齐漏收会话。

同一会话被单会话事件与全局事件同时覆盖时，归属按首次并入的集合记录，不重复计数；设备离线期间代际推进后重新上线，补齐以当前水位为界，边界会话按创建代际是否更早判定；事件携带的会话集合包含尚未在本设备建立的会话时，先原样并入集合。

复核时用一台离线设备重放漏收事件，把补齐前后的撤销集合各列一版，标明水位落在哪一代，再附一组乱序与并发投递的对照；`go test ./...` 的输出附在最后一页。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
