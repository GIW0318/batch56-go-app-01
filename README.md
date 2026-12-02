# batch56-go-app-audit-06 / audit_dual_clock_ledger

模块路径：`gsb/batch56-go-app-audit-06`
包名：`task`
实现文件：`audit_dual_clock_ledger.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-audit-06` 导入实现）

## 题面

客服主管把两段日志并排投影：前台记录里，客服从十四点零二分开始改地址，仓库记录里同一批操作却从十四点十六分才出现，中间十几分钟的差让复盘会连“哪一版先说”都对不上；值班同学把两份导出按分钟对齐，前台的三条操作在仓库侧顺序还被打乱；补录窗口一开，旧操作像新操作一样落在链尾，水位却被一条更早的记录顶了回去；按发生时间检索同一段区间，两次结果的分界点也不一样；同一笔修改，前台说发生过，仓库说没发生，客服只能拿截图解释。问题落在模块 `gsb/batch56-go-app-audit-06` 的文件 `audit_dual_clock_ledger.go`，包名 `task`，核心类型 `AuditDualClockLedger`，负责事件时刻、入链时刻、租户水位、迟到标记与双口径检索。

关键方法签名：
NewAuditDualClockLedger(ingestEpoch int64) (*AuditDualClockLedger, error)
AppendWithEventTime(tenantID, entryID string, eventAt int64, payload string) (AuditEntry, error)
AdvanceWatermark(tenantID string, eventAt int64) (int64, error)
GetWatermark(tenantID string) (int64, error)
ListLate(tenantID string) []AuditEntry
QueryByEventRange(tenantID string, from, to int64) ([]AuditEntry, error)
QueryByIngestRange(tenantID string, fromSeq, toSeq int64) ([]AuditEntry, error)
ReclassifyLate(tenantID, entryID string, late bool) (AuditEntry, error)
ChainDigest(tenantID string) (string, error)
SnapshotWatermark(tenantID string, at int64) (WatermarkSnapshot, error)
Entries(tenantID string) []AuditEntry
Count(tenantID string) (int, error)

需要落地的行为：
1. 构造要求入链时钟起点非负，否则返回 ErrInvalidEpoch。
2. 追加同时保存来源事件时刻与入链时刻，入链序号从 1 严格递增；租户或条目为空返回 ErrInvalidEntry，事件时刻为负返回 ErrInvalidEventTime，同租户条目重复返回 ErrEntryExists。
3. 链序只按入链时刻推进，事件时刻不参与链排序；Entries 与按入链区间的查询都按入链序号返回，先到先排，后到的旧事件只能落在链尾。
4. 水位按租户维护，AdvanceWatermark 只前进不回退，传入更早的时刻是无操作并返回当前水位，不产生错误也不改链；未知租户查询返回 ErrTenantNotFound。
5. 迟到判定只在入链那一刻做一次：事件时刻严格早于当前水位标为迟到，等于水位不标；迟到条目不得回退水位，也不得插回链中。
6. ListLate 按入链顺序列出迟到条目，Count 与 CountLate 只统计本租户，租户之间互不可见。
7. QueryByEventRange 按事件时刻升序返回区间内条目，QueryByIngestRange 按入链序号升序返回；区间反向返回 ErrInvalidRange，空结果返回空列表而不是错误。
8. ReclassifyLate 只改标记，不移位、不回退水位、不改变链摘要，摘要只由入链序、时刻与内容决定。
9. 事件时刻相同而入链先后不同的两条，两次按事件区间查询的顺序必须一致，按入链序号破同。
10. SnapshotWatermark 导出水位、条目数、链摘要与导出时刻，导出后的快照内容不再随新增条目变化，之后的追加只影响新的导出。
11. 并发追加必须分配唯一且连续的入链序号，查询与追加不得看到半条链或重复序号，锁外不得暴露可变引用。

验收前先守住两条线：一是入链序号严格单调、水位只前进不回退，迟到条目只能被标记，不能重排既有链；二是链摘要与水位快照必须可对外核对，标记变化与后续入链都不能改写已导出的快照。

交付一页双时钟对照表，左列事件时刻、右列入链序号，迟到条目单独标注；表下说明同一事件区间两次查询为何顺序一致，附跑测记录。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
