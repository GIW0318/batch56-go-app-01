# batch56-go-app-audit-02

## 题面

月末对账摊开两摞东西：一摞是改价单，五个版本按时间排着；另一摞是审计留痕，三条记录各写了对象和版本。财务一对就发现两边各缺一块：有两个版本从头到尾没有任何留痕引用，另一条留痕指向的版本在改价单里根本不存在。更麻烦的是上次补记：补录人把补录时间写成了业务发生时间，原版本的时间线被整段盖掉，报告再算一遍结论又变了。这次要求把两个方向都摊平，缺口和悬空分列，补记只准追加、不准改写历史。改动落在 gsb/batch56-go-app-audit-02 的 audit_anchor_reconciler.go，类型 AuditAnchorReconciler，包名 task。

需要提供的入口：NewAuditAnchorReconciler() *AuditAnchorReconciler、RegisterVersion(objectID string, version int, occurredAt int64) (ObjectVersion, error)、AnchorEntry(entryID, objectID string, version int, entryAt int64) (AuditEntry, error)、Reconcile(snapshotSeq int64) (ReconcileReport, error)、ListMissing() []VersionRef、ListDangling() []EntryRef、BackfillNote(objectID string, version int, recordedAt int64) (BackfillRecord, error)、GetCoverage(objectID string) (Coverage, error)、SealPeriod(objectID string, from, to int64) error、ListByObject(objectID string) []AuditEntry、VersionsFor(objectID string) []ObjectVersion、SnapshotSeq() int64、VersionCount() int、EntryCount() int、BackfillCount(objectID string) int、Snapshot() ([]byte, error)、Restore(data []byte) error。

行为要求：
1. 登记版本要求对象号非空、版本号从 1 起、发生时刻为正，否则返回 ErrInvalidVersion；同一对象的同一版本重复登记返回 ErrDuplicateVersion，且不推进快照。
2. 条目要求条目号与对象号非空、版本号从 1 起、写入时刻为正，否则返回 ErrInvalidEntry；条目号全局唯一，重复返回 ErrDuplicateEntry。
3. 条目允许指向尚未登记的版本，写入本身不报错，这类条目在核对时归入悬空，不进入任何对象的覆盖统计。
4. 每次登记版本、写入条目、有效补记与封存都会推进快照序号；Reconcile 只接受当前序号，传入旧序号返回 ErrSnapshotMoved，整次作废，不留半份结论。
5. Reconcile 在同一快照上做双向差集：没有任何条目或有效补记引用的版本记为缺痕，指向不存在版本的条目记为悬空；Matched 记已锚定的版本数，缺痕按对象号与版本号升序、悬空按条目号升序返回。
6. ListMissing 与 ListDangling 返回最近一次成功核对的清单，核对作废时不更新；清单须与报告逐条一致。
7. BackfillNote 只能补已登记版本的缺痕，对象未登记返回 ErrUnknownObject，版本不存在返回 ErrInvalidBackfill；补记自带补录时刻，原版本的发生时间一律不改。
8. 同一对象的同一版本只认首次有效补记：先到的记 Applied 为真，后到的仍登记但 Applied 为假，覆盖清单与缺口数量以首次为准。
9. 封存按对象记账：区间非法、对象未登记、重复封存分别返回 ErrInvalidSeal、ErrUnknownObject、ErrAlreadySealed；封存后落在区间内的补记一律返回 ErrSealed，且不登记。
10. 封存之后同一天再出现新版本，覆盖结论保持封存时的口径，不因为后来的版本回退或扩张区间。
11. GetCoverage 汇总已锚定版本数、缺痕数与覆盖起止时刻，只看已锚定版本的发生时间；封存状态单独给出。
12. 悬空条目在对象补登记对应版本后自动转为有效，条目本身不重写，下一次核对按新状态计算。

硬约束：双向差集的两次扫描必须落在同一快照上，核对期间有新版本或新条目就让整次核对作废；同一对象版本的补记只允许一次有效，后续补记只登记不覆盖；补记的补录时刻与原版本发生时间分开保存，任何路径都不得改写原时间；封存区间是对补记的硬边界，绕过封存的写入一律拒绝。

验收：go test ./... 的 15 条检查全部通过；核对记录与补记清单以返回值为准，不得为迎合固定样本写死；封存与补记的先后、快照推进后的作废请自行复现，交付实现、跑测输出与被作废核对的复现记录，改动不出本目录。

## 运行方式

在任务包目录执行：

```bash
go build ./...
go vet ./...
go test ./... -count=1
go test ./... -count=1 -v
```

模块路径 `gsb/batch56-go-app-audit-02`，包名 `task`，源文件 `audit_anchor_reconciler.go`。
