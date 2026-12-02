# batch56-go-app-audit-05 / audit_export_binder

模块路径：`gsb/batch56-go-app-audit-05`
包名：`task`
实现文件：`audit_export_binder.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-audit-05` 导入实现）

## 题面

外部审计进场的第一天，就把上一季度的导出包退了回来：导出受理后当天链上又进了新条目，翻到第三页却混进了受理之后才发生的事件；另一份包在续导时换了个链头，前后两段口径对不上，审计要求整单重来。更麻烦的是，有一页里出现了断点标记，交付包里那页照样被当成有效页收了进去。问题落在模块 `gsb/batch56-go-app-audit-05` 的文件 `audit_export_binder.go`，包名 `task`，核心类型 `AuditExportBinder`，要求把导出受理时的链头与清单钉死，分页只读清单区间，断点页整体作废重导。

需要落实的公开入口：NewAuditExportBinder(maxPages, maxEntries, pageSize int) *AuditExportBinder；AppendEntry(tenant, payload string) (Entry, error)；ChainHead(tenant string) string；StartExport(exportID string, tenants []string) (Manifest, error)；NextPage(exportID string) (Page, error)；Resume(exportID string, heads map[string]string) (Manifest, error)；InvalidatePage(exportID string, pageNo int, reason string) (Page, error)；SealManifest(exportID string) (Manifest, error)；GetManifest(exportID string) (Manifest, error)；ListPages(exportID string) []Page；CancelExport(exportID string) error；ExportState(exportID string) string。

需要落地的行为：
1. 追加条目按租户各自成链，每条返回非空身份并推进该租户链头；空租户或空载荷拒绝，未知租户在受理时返回 ErrUnknownTenant。
2. 受理时冻结：StartExport 读取每个租户当前链头写入清单，并只把该时刻之前的条目计入清单；受理之后追加的条目不属于本次导出，受理后的清单状态为 paging。
3. 受理校验：导出号为空返回 ErrInvalidExportID，租户列表为空返回 ErrNoTenants，同一导出号重复受理返回 ErrExportExists；冻结条目总数超过总条数上限在受理时返回 ErrEntryLimit。
4. NextPage 只从清单内区间按页取数，每页最多 pageSize 条，页上记录页尾摘要与累计条数；取完返回 ErrNoMorePages，累计条数等于已交付条目数。
5. 页数受上限约束：已分配页数达到 maxPages 后，NextPage 返回 ErrPageLimit，不得把剩余条目硬塞进上一页。
6. Resume 续导必须携带与受理时一致的链头；任一租户的链头不一致返回 ErrChainDiverged，整单拒绝且原清单、已取页与游标都不变。
7. InvalidatePage 只接受最近一页：页内出现断点标记时把该页整体作废并记录原因，游标回退到该页起点，下一次 NextPage 从该页第一条重新取。
8. 作废页保留在页清单里，状态为 voided 并带原因；未被取过的页号或非最近页返回 ErrPageNotFound。
9. SealManifest 封存清单后置 Sealed，之后任何路径都不得追加页：NextPage、InvalidatePage、Resume 与再次封存一律返回 ErrExportClosed。
10. CancelExport 只终止未封存的导出，取消后 ExportState 为 cancelled，分页与续导同样返回 ErrExportClosed；封存或取消后的清单仍可经 GetManifest 回看。
11. 未知导出号的回看、分页与封存返回 ErrExportNotFound；页尾摘要由该页最后一条条目决定，空页不产生摘要。

硬约束：链头与清单在受理时冻结，分页只读清单区间，受理后新进的条目不得混入；断点页作废后必须从该页整体重导，已交付的前几页不复用；续导链头不一致整单拒绝，只能另开新导出，不能悄悄接着导；页数与总条数都是硬上限，受理或分页时拒绝而不是导到一半。分页取数与作废会被多个导出口并发调用，同一页只能被分配一次，页号、累计条数与游标必须整体推进。

验收：`go test ./...` 全部用例通过，测试文件保持原样，不跳过也不按固定输入写死返回值。并发分页与断点页重导请自行验证，把实现、跑测记录和一页导出清单样例一并交付，作用范围限定在本模块目录。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的用例
