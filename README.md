# batch56-go-app-filevault-06 / filevault_trash_ledger

模块路径：`gsb/batch56-go-app-filevault-06`
包名：`task`
实现文件：`filevault_trash_ledger.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-filevault-06` 导入实现）

## 题面

客服中心误删了一批客户资料，事件从一张工单开始：操作员把整个目录拖进回收站，页面显示“已释放空间”，可用配额却一字节没变，第二天又因为“空间不足”拒绝新上传；两小时后客户要求恢复，原目录已被另一位同事删掉，恢复直接报错；同批资料被重复执行彻底删除，配额被扣了两次，账单上出现一笔凭空消失的容量；到期扫描又把两个不同批次的资料合在一起处理，释放记录只剩一行，账目彻底对不上。问题落在模块 `gsb/batch56-go-app-filevault-06` 的文件 `filevault_trash_ledger.go`，包名 `task`，核心类型 `FilevaultTrashLedger`，负责回收站对象、删除批次、配额占用、父路径重建与到期清理。

关键方法签名：
NewFilevaultTrashLedger(totalQuota, retention int64, maxBatch int) (*FilevaultTrashLedger, error)
CreateDir(path string) error
DeleteDir(path string) error
AddObject(id, parentPath string, size int64) error
MoveToTrash(batchID string, objectIDs []string, at int64) (TrashReceipt, error)
Restore(objectID string) (RestoreResult, error)
RebuildParent(objectID string) (string, error)
Purge(objectID string) (PurgeResult, error)
PurgeBatch(batchID string) (PurgeReport, error)
ExpireBatch(now int64) (ExpireReport, error)
ListTrash() []TrashEntry
GetQuota() QuotaState

需要落地的行为：
1. 构造要求配额、保留期与单批对象上限都为正，否则返回 ErrInvalidConfig；建目录要求路径非空且不重复，删目录时仍有活跃对象返回 ErrDirNotEmpty。
2. 加对象要求父目录存在，缺失返回 ErrParentNotFound；对象标识重复返回 ErrObjectExists，尺寸非正返回 ErrInvalidObjectArg，超出总配额返回 ErrQuotaExceed，被拒后余额不变。
3. 移入回收站按整批处理：批次标识必须新建、对象数不得超过单批上限，否则返回 ErrBatchExists 或 ErrBatchTooLarge；任一对象不在活跃态则整批不动，返回 ErrObjectState 或 ErrObjectNotFound。
4. 同一批删除共享批次号与同一个到期时刻，到期时刻等于删除时刻加保留期，批次内的对象不允许各自计算到期日。
5. 回收站对象继续占配额，删除前后 Used 不变，ActiveUsed 与 TrashUsed 分栏统计；恢复沿用原占用，不新增配额。
6. 恢复前校验父路径：父路径在则原地恢复；父路径缺失则先在影子路径重建父目录再恢复，结果报告 RebuiltParent 与 ShadowPath。
7. 影子路径重建出的目录在对象彻底删除后仍然保留，不随对象清理而消失，也不从目录表中删除。
8. 彻底删除单个对象只释放一次配额；重复删除返回 AlreadyReleased 且释放字节为零，不二次冲账，余额保持不变。
9. PurgeBatch 按批次幂等释放，重复调用返回已释放；批次内已有对象被恢复时只清理剩余对象，恢复过的对象不再扣减。
10. ExpireBatch 只处理已到期且仍开放的批次，不提前、不跨批次合并，报告按批次分列对象数与释放字节，未到期批次原样保留。
11. 已过期批次中的对象不能再恢复，返回 ErrBatchExpired；ListTrash 只列当前仍在回收站的对象，按批次号与对象标识排序。

不可让步的口径有两条：一是配额账实一致，回收站期间只占不释放，彻底删除按对象与批次各释放一次，任何重复调用都不能把同一份空间扣两次；二是批次边界不可穿透，单批对象数、保留期与总配额都是硬顶，到期扫描不得把不同批次揉成一条记录。

交一张配额流水：每次删除、恢复、彻底删除、到期清理各记一行，写明批次号、对象数、释放字节与当时余额；流水末尾附跑测记录。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
