# batch56-go-app-filevault-07 / filevault_envelope_rewrap

模块路径：`gsb/batch56-go-app-filevault-07`
包名：`task`
实现文件：`filevault_envelope_rewrap.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-filevault-07` 导入实现）

## 题面

季度主密钥轮换的变更窗口刚开，文件服务就出了两件相反的事：新上传的文件已经用新主密钥包裹，三个月前的合同却打不开了，因为旧版本被提前禁用；运维把同一份对象重包了两次，密钥台账里多出一个包裹，退役检查看到计数一直归不了零，旧版本只能无限期挂着。归档同事又追问，回收站里那批对象到底算不算占用旧版本，没人能给出统一口径。范围是模块 gsb/batch56-go-app-filevault-07 的 filevault_envelope_rewrap.go，包名 task，类型 FilevaultEnvelopeRewrap，负责数据密钥包裹、主密钥版本推进、惰性重包与主密钥退役。

公开入口：
NewFilevaultEnvelopeRewrap() *FilevaultEnvelopeRewrap
CurrentMaster() int
WrapKey(objectID string, dataKey []byte) (Envelope, error)
Unwrap(env Envelope) ([]byte, error)
RotateMaster(newVersion int) error
RewrapObject(objectID string, expectedVersion int) (Envelope, error)
RetireMaster(version int) error
CountWrapped(version int) int
ListStale() []string
VerifyEnvelope(env Envelope) error
RewrapBatch(limit int) (int, error)
RecycleObject(objectID string) error
PurgeObject(objectID string) error

要修好的行为：
1. WrapKey 用当前主密钥版本包裹数据密钥，包裹里记录对象标识、主密钥版本、对象版本与包裹材料；对象标识为空返回 ErrEmptyObjectID，数据密钥为空返回 ErrEmptyDataKey，同一对象重复包裹返回 ErrObjectExists。
2. Unwrap 按包裹里记录的主密钥版本解包并还原原始数据密钥；版本不存在返回 ErrMasterNotFound，版本已退役返回 ErrMasterRetired。
3. 初始主密钥版本为 1；RotateMaster 只能推进到比当前更大的版本，同版或回退返回 ErrInvalidMasterVersion；轮换完成后新写入一律使用最新版本包裹。
4. 轮换期间旧对象仍然可读，读取按各自包裹记录的版本走，不能为了统一版本而阻塞写入或强制全量重包。
5. RetireMaster 只能退役非当前版本：版本不存在返回 ErrMasterNotFound，版本仍是当前版本返回 ErrMasterActive，仍被它包裹的对象数大于零返回 ErrMasterInUse。
6. CountWrapped 按主密钥版本统计仍被它包裹的对象数；ListStale 列出包裹版本不是最新的对象标识，按标识升序。
7. RewrapObject 按对象版本幂等：期望版本与对象当前版本一致时重包一次并推进对象版本；同一期望版本重复提交返回同一个包裹，不产生第二个包裹。
8. 期望版本落后或超前于对象当前版本返回 ErrObjectVersionConflict，对象不存在返回 ErrObjectNotFound；重包失败不得改动原包裹。
9. RewrapBatch 单轮最多重包指定数量的待重包对象，超出的留到下一轮，limit 非正返回 ErrInvalidBatchLimit；返回值是本轮实际重包数。
10. VerifyEnvelope 校验包裹链：主密钥版本不存在返回 ErrMasterNotFound，包裹材料被篡改或摘要不符返回 ErrEnvelopeInvalid。
11. 重包只更换外层包裹，对象的内容摘要与数据密钥本身不因重包改变；这一点要在交付说明里写清。
12. 回收站里的对象仍按其包裹版本计入 CountWrapped 与 ListStale，只有彻底清除后才从计数里消失；退役判断要与此口径一致。

硬约束：新写入只认最新主密钥版本，任何路径都不得用旧版本包裹新对象；退役前该版本的包裹计数必须为零，计数不为零只能拒绝退役；重包按对象版本幂等，同一对象任何时刻只保留一个有效包裹；单轮重包对象数有上限，超出的留到下一轮，不能把整批拖死。

验收看 go test ./... 的 15 条用例是否全部通过，测试文件不得改动、跳过或写死输入；轮换与退役各跑一遍并留下记录。交付源码和跑测记录，另附一页说明：包裹版本怎么记、重包何时推进对象版本、回收站对象如何计入退役检查；旧版本在主密钥退役前仍要能解包，交付前用一次真实轮换复核。

## 运行方式

```bash
go test ./...
```

也可在包目录执行 `go build ./...`、`go vet ./...`、`gofmt -l .` 做静态核对。
