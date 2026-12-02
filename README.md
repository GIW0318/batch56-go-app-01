# batch56-go-app-audit-10 / audit_expiry_prover

模块路径：`gsb/batch56-go-app-audit-10`
包名：`task`
实现文件：`audit_expiry_prover.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-audit-10` 导入实现）

## 题面

<!-- prompt:start -->
合规部门在一张到期清理通知单上圈出两件事：上季度有一批操作记录到了留存期，夜间任务直接删掉，事后要出证明时只剩下任务日志；同一区间因为一次法律保留被延后了一个月，解除后系统又按解除当天重新计时，删除日期和原到期日对不上。这两件事在同一张通知单上互相矛盾，清理组既拿不出删除清单，也说不清哪些区间只是延后、哪些已经真正删除。审计要求这类删除必须留下可复核的证明，而不是只把数据抹掉。问题落在模块 `gsb/batch56-go-app-audit-10` 的文件 `audit_expiry_prover.go`，包名 `task`，核心类型 `AuditExpiryProver`，负责留存区间登记、到期清单、保留占用与删除证明链。

关键方法签名：
NewAuditExpiryProver(retention map[string]int64) *AuditExpiryProver
Ingest(rangeID, category string, at int64, entries []AuditEntry) (RetentionRange, error)
PlanExpiry(now int64) ([]RetentionRange, error)
ListExpired(now int64) ([]RetentionRange, error)
HoldRange(rangeID, holdID string, until int64) (RetentionRange, error)
ReleaseHold(rangeID, holdID string) (RetentionRange, error)
ComputeDigest(rangeID string) (DigestInfo, error)
AppendProof(rangeID string, at int64) (ProofEntry, error)
PurgeRange(rangeID string, at int64) (PurgeResult, error)
VerifyProof(proofID string) (VerifyResult, error)
Proofs() []ProofEntry

需要落地的行为：
1. 留存期按类别配置；登记区间时用登记时刻加该类别留存期得到到期时刻，未知类别拒绝，重复区间、空条目、重复条目标识都拒绝。
2. 单个区间一次登记的条数不得超过 MaxPurgeEntries，超限返回范围过大错误，且不登记任何条目。
3. 可执行到期清单只列已达到期时刻、尚未删除、且没有保留或导出占用的区间；未到期区间不出现。
4. 到期总清单列出所有已到期区间，包括被占用的（标为延后）和已删除的（标为已删除），并保留原条数；延后区间仍可继续查询原条目，已删除区间不再返回条目内容。
5. 保留或导出占用期间禁止删除，删除请求返回占用错误，原条目与条数保持不变。
6. 删除必须先有证明：没有证明直接删除返回缺少证明错误，条目一条都不能少。
7. 证明只能在区间到期后写入；写入时记录区间、类别、条数、摘要与删除时刻，摘要由条目内容决定。
8. 同一内容重复计算得到相同摘要与条数，不同内容得到不同摘要；证明条目的摘要必须与写入前计算一致，摘要口径在删除前后保持不变。
9. 证明条目进入链：首条前链为空，后一条携带前一条的链摘要；原条目删除后按证明复核，条数、摘要与链位置仍要通过。
10. 删除成功后原条目不可再读，到期总清单显示已删除；同一区间的重复删除只对应一条证明，返回已删除结果，不新增证明条目。
11. 解除占用后删除仍按原到期判定，不重新计算留存期；延后只改变可删除时刻，不改变到期时刻本身。
12. 不同区间的并发删除只追加各自证明，证明链保持完整，不出现两条证明引用同一前链。

硬性约束：先写证明再删除，两步顺序不可颠倒；同一区间删除幂等，证明条目只留一条；保留或导出占用阻断删除；单区间条数受上限硬顶。

交付源码、测试记录，另附一页删除证明条目的字段与链式校验口径，并说明延后区间如何在不改到期时刻的前提下退出占用。
<!-- prompt:end -->

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的用例
