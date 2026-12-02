# 交付说明：batch56-go-app-audit-05 / AuditExportBinder

模块路径 `gsb/batch56-go-app-audit-05`，包名 `task`。本次只改动模块目录内的 `audit_export_binder.go`，
公开入口签名与题面完全一致；`tests/test_audit_export_binder_test.go` 保持原样（`git diff` 为空）。

## 交付物

- `audit_export_binder.go`：`AuditExportBinder` 完整实现（冻结受理、清单分页、断点作废重导、续导校验、封存/取消、并发安全）。
- `test-run.log`：正式跑测记录（gofmt / build / vet / 15 条用例 verbose / `-race` / 并发 50 次重复 / 全量 10 次重复）。
- `verify-extra.log`：自行补充的深度自验记录（多租户冻结隔离、断点页重导链、8 worker 混合分页+作废压测，`-race -count=3`）。
- `sample_export.json`：由公开 API 真实驱动生成的“一页导出清单”样例。
- `DELIVERY.md`：本说明。

## 实现结构

- `AuditExportBinder` 持有一把 `sync.Mutex`、构造限额（`maxPages/maxEntries/pageSize`）、
  `tenants map[string]*tenantChain` 与 `exports map[string]*exportRecord`。
- 每个租户一条 append-only 链：`tenantChain.entries` 保存条目，`head` 是滚动 SHA-256 链头
  （`sha256(prevHead|tenant|entryID|payload)`），追加即推进，可被 `ChainHead` 读取并写入受理清单。
- 每个导出一个 `exportRecord`：受理时冻结的 `heads`（链头）与 `pinned`（清单区间扁平条目副本，
  按 `StartExport` 传入租户顺序、租户内按追加顺序拼接）、分页游标 `cursor`、单调页号 `nextPageNo`、
  追加式页记录 `pages []*pageRecord`（每条含 `Page` 与该页在 pinned 区间的起点 `start`）、状态 `state`。
- 所有公开方法在同一把锁内完成“存在性/状态/参数校验 → 状态与游标整体推进 → 返回副本”，
  页号分配、累计条数、游标、页清单在同一临界区内原子完成；返回的 `Manifest.TenantHeads` 与 `Page.Entries` 均为副本。

## 行为落地对照

1. 租户成链：`AppendEntry` 拒绝空租户（`ErrInvalidTenant`）与空载荷（`ErrInvalidPayload`）；
   每条返回 binder 内全局自增、非空且唯一的 `Entry.ID` 并推进该租户链头；从未追加过的租户在
   `StartExport` 时返回 `ErrUnknownTenant`。
2. 受理冻结：`StartExport` 在锁内读取每个租户当前链头写入 `Manifest.TenantHeads`，并快照受理时刻
   之前的全部条目到 `pinned`；受理后的 `AppendEntry` 只推进租户链，不进入本次导出；受理成功状态为 `paging`。
3. 受理校验顺序：空导出号 `ErrInvalidExportID` → 空租户列表 `ErrNoTenants` → 同号重复受理
   `ErrExportExists` → 列表内空租户/重复租户（`ErrInvalidTenant`/`ErrDuplicateTenant`）/未知租户
   `ErrUnknownTenant` → 冻结条目总数超过 `maxEntries` 返回 `ErrEntryLimit`；任一校验失败都不登记导出。
4. 清单区间分页：`NextPage` 只从 `pinned[cursor:]` 取数，每页至多 `pageSize` 条；页尾摘要由该页最后一条条目
   确定性计算（SHA-256），`Cumulative` 等于本页结束偏移（即已覆盖的清单条数）；区间取完返回 `ErrNoMorePages`。
5. 页数硬上限：分配新页前若已分配页记录数 `len(pages) >= maxPages`，返回 `ErrPageLimit`，
   不把剩余条目并入上一页。
6. `Resume`：导出非 `paging` 先返回 `ErrExportClosed`；随后逐租户比对入参链头与受理冻结链头，
   任一缺失或不一致返回 `ErrChainDiverged`，且不发生任何写操作（清单、页记录、游标保持不变）；
   一致时返回当前 Manifest，不重置游标与页。
7. 断点作废：`InvalidatePage` 只接受页清单中最后一条记录且其页号等于入参 `pageNo`；
   命中后该页置 `voided` 并记录 `reason`，游标回退到该页起点 `start`；下一次 `NextPage` 以新页号
   从该页第一条重新取数，整页重导。
8. 作废留痕：作废页保留在 `ListPages` 结果中，状态 `voided` 且带原因；从未取过的页号、非最近页号、
   无页可作废均返回 `ErrPageNotFound`；空原因返回 `ErrInvalidReason`。
9. 封存：`SealManifest` 把状态置为 `sealed` 并返回封存 Manifest；此后 `NextPage`、`InvalidatePage`、
   `Resume`、再次 `SealManifest` 一律 `ErrExportClosed`。
10. 取消：`CancelExport` 仅把 `paging` 导出置为 `cancelled`（重复取消幂等；对 `sealed` 返回 `ErrExportClosed`，
    未知号返回 `ErrExportNotFound`）；取消后 `NextPage`/`Resume`/`SealManifest` 返回 `ErrExportClosed`；
    `GetManifest`、`ListPages`、`ExportState` 在封存/取消后仍可回看。
11. 未知导出：`GetManifest`、`NextPage`、`SealManifest`（以及 `InvalidatePage`/`Resume`/`CancelExport`）
    对未知号返回 `ErrExportNotFound`；`ExportState` 返回空串、`ListPages` 返回 nil；空页不产生摘要
    （分页只在至少取到一条时构造页与 `TailDigest`）。

## 关键语义取舍

- 跨租户分页顺序：题面未规定跨租户交错方式，实现按 `StartExport` 入参租户顺序拼接各自冻结区间，
  租户内按追加顺序，保证确定性与可复现。
- 作废重导产生新的页记录与单调新页号（验收用例期望 `ListPages` 长度由 2 变 3、
  `pages[1]` 为 `voided`、`pages[2]` 为 `taken`）；重导页的 `Cumulative` 与作废页相同、
  `TailDigest` 相同（同一起点、同一末条），体现“整页重导、口径不变”。
- 错误边界优先级：清单区间已取完时返回 `ErrNoMorePages`；仍有剩余条目但已分配页数达到 `maxPages`
  时返回 `ErrPageLimit`。页数上限按已分配页记录数计数（含作废留痕页，因为重导是一次新的页分配）。

## 验证记录摘要

完整输出见 `test-run.log` 与 `verify-extra.log`：

- `gofmt -l .` 无输出；`go build ./...` 通过；`go vet ./...` 通过。
- `go test ./... -count=1 -v`：`tests/` 下 15 个用例全部 `PASS`（含并发唯一页用例）。
- `go test -race ./... -count=1`：无数据竞争。
- `go test -race -count=50 -run TestConcurrentNextPageAssignsUniquePages ./tests/`：通过，
  并发下页号、累计条数、条目 ID 均唯一。
- 补充自验（临时测试，记录在 `verify-extra.log`，验证后已删除，未触碰原测试文件）：
  多租户冻结与受理后条目隔离、9 条/页大小 3 的“作废第 2 页 → 重导 → 续页 → 取完”全链、
  8 worker × 50 轮混合 `NextPage`/`InvalidatePage` 压测，`-race -count=3` 全部通过。

## 样例

`sample_export.json`（由临时驱动调用公开 API 生成，驱动验证后已删除）：导出 `EXP-2026Q3-AUDIT-05`
受理时冻结 `tenant-billing`、`tenant-audit` 两条链头，5 条受理前条目在 `pageSize=10` 下组成唯一一页，
含 `tail_digest` 与 `cumulative_entries=5`；受理后追加的 `audit-entry-6` 仅出现在样例的
`entry_appended_after_acceptance_excluded` 字段，证明未混入交付页。

## 复现命令

```bash
cd /home/cat/feedback/uid65530
go test ./... -count=1
go test -race ./...
gofmt -l .
go vet ./...
```
