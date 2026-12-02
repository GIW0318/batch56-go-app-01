# batch56-go-app-filevault-01 / filevault_instant_hit_verifier

模块路径：`gsb/batch56-go-app-filevault-01`
包名：`task`
实现文件：`filevault_instant_hit_verifier.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-filevault-01` 导入实现）

## 题面

早上九点，发布会素材刚进素材库就出了怪事：同一份八百兆的视频被四个同事分别上传，三个人页面显示秒传成功，点开预览却只有第一个人能打开；第四个人传完发现文件大小对得上，内容摘要是另一版。值班同学把三份秒传记录摆在一起，发现它们只比对了大小和一段弱摘要，既有对象里还有一份早就被隔离的副本仍在参与命中。问题落在模块 `gsb/batch56-go-app-filevault-01` 的文件 `filevault_instant_hit_verifier.go`，包名 `task`，核心类型 `FilevaultInstantHitVerifier`，负责秒传候选、强摘要校验、碰撞记录与逻辑引用。

需要落地的公开入口：

NewFilevaultInstantHitVerifier(maxRequestsPerAccount int) *FilevaultInstantHitVerifier
RegisterObject(objectID string, size int64, weakDigest, strongDigest string) error
ProbeInstant(requestKey, accountID string, size int64, weakDigest, strongDigest string) (InstantRequest, error)
VerifyStrong(requestKey string) (bool, error)
CommitHit(requestKey string) (LogicalReference, error)
RecordCollision(requestKey string) (Collision, error)
FallbackUpload(requestKey string) (UploadSession, error)
ListProbes() []InstantRequest
GetReference(requestKey string) (LogicalReference, bool)
RejectUnreadable(objectID string) error
ReleaseQuarantine(objectID string) error
ReferenceCount(objectID string) (int, error)

行为要求：

1. 注册既有对象要求对象号非空、大小为正、弱摘要与强摘要非空；同一对象号重复注册要报错。
2. 秒传探测只用大小与弱摘要生成候选，候选不等于命中，此时不得产生逻辑引用。
3. 没有候选时请求转回落状态，不建引用，也不报既有对象相关的错误。
4. 同一请求键重复提交返回第一次的请求结果，不新建第二条请求，后到的参数不得改写原请求。
5. 强摘要校验只认候选对象的强摘要：一致转已校验，不一致转碰撞并返回未通过。
6. 只有通过强摘要校验的请求才能提交命中，提交后建立新的逻辑引用；同一请求键重复提交命中只返回同一份引用，引用计数只加一次。
7. 碰撞必须记录候选对象、请求强摘要与对象强摘要，碰撞记录不产生逻辑引用，也不占用对方对象的引用计数。
8. 碰撞请求经回落入口拿到普通上传会话；同一请求键在回落过程中重提返回同一上传会话。
9. 既有对象被隔离或不可读时不参与秒传，探测直接拒绝；隔离解除后秒传才重新可用。
10. 单账号的秒传请求数有上限，超限只拒绝该账号，其他账号照常探测。
11. 请求列表按创建顺序返回；引用可按请求键查询，引用要写明请求、账号与对象。
12. 未知请求键的校验、提交与回落都要报错，不得静默新建请求或引用。

硬约束有两类：一是同一请求键幂等，弱摘要只出候选、强摘要一致才建引用，碰撞记录与回落不得绕过强校验，并发提交同一请求键只能累加一次引用计数；二是单账号请求数有上限，隔离或不可读对象一律排除在候选之外，对象被隔离时已有引用不得被复用。第 7、8、9 条按上述口径处理，不得用弱摘要直接判定命中或复用被隔离对象的内容。

验收只看本题：用一组弱摘要相同、强摘要不同的对象走一遍命中与碰撞两条路径，列出请求状态、逻辑引用与上传会话；再验证隔离对象被拒、同一请求连提三次只有一份引用；跑 `go test ./...` 时 15 条用例全过，测试不改、不跳过；另附一页说明候选、校验、引用三步的先后与请求键的幂等范围。

## 运行方式

```bash
go build ./...
go vet ./...
go test ./... -count=1
```
