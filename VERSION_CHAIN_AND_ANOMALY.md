# 证据包版本链与异常态说明（batch56-go-app-moderation-07）

实现文件：`moderation_evidence_bundle.go`（包名 `task`，模块路径 `gsb/batch56-go-app-moderation-07` 不变）。

## 1. 版本链模型：可封存、只追加

- `BuildBundle(caseID, bundleID, items)` 只创建 **版本 0 / `building`** 的构建中包，不产生摘要；案件号、包号、条目非空，条目号包内唯一，类型仅限 `report`（举报内容）、`snapshot`（内容快照）、`review_record`（审核记录）、`appeal`（申诉材料）；同一 `bundleID` 第二次建包返回 `ErrBundleExists`。
- `SealBundle(bundleID)` 把构建中包冻结为 **版本 1 / `sealed`**，对「包号+案件号+版本号+基线版本+全部条目」的规范化 JSON 计算 SHA-256 整包摘要（`Digest`）。封存后包体只读：重复封存返回 `ErrBundleSealed`，改写/删除条目在 API 层无入口。
- `AppendEvidence(bundleID, items)` 不修改任何旧版本，而是在链尾追加 **新版本**：`Version = 当前版本 + 1`，`BaseVersion = 所基于的旧版本号`，条目为旧包全量累加后接新条目，同样计算摘要并直接置为 `sealed`。版本号严格连续（1,2,3…），`BundleAt(bundleID, v)` 可单独读取任意历史版本，旧版本的条目、版本号、摘要永久保持封存当时的值。
- 追加前在锁内校验：包存在、未异常、已封存；新条目自身合法且批次内不重复；条目号不得出现在**任一旧版本**或本批次中，否则 `ErrDuplicateItem`。所有校验通过后才提交，因此一次追加要么完整产生新版本，要么链上毫无变化（全成或全不成）。
- 存储由 `sync.Mutex` 保护，所有读出均返回深拷贝；并发追加串行化，同一包的并发追加只产生连续版本号，不会出现跳号或互相覆盖。

## 2. 摘要校验与异常态

- `VerifyDigest(bundleID, indexDigest)` 只做一件事：把**当前最新版本包内记录的摘要**与传入的索引摘要逐字比对。一致才通过并返回该版本；不一致则：
  1. 将该包/案件链标记为 `anomalous`（`BundleState` 投影为 `BundleStateAnomalous`）；
  2. 返回 `ErrDigestMismatch`；
  3. **不按索引重建、不重算、不修复、不覆盖任何版本体或旧摘要**，篡改与不一致痕迹原样保留。
- 异常态是粘性审计标记（快照会携带并在 `Restore` 后恢复）。异常只阻止两类后续动作：`AppendEvidence` 与 `ReviewWithGaps`，二者返回新增哨兵错误 `ErrBundleAnomalous`；读取（`BundleState`/`BundleAt`/`Bundles`/`Gaps`/`Reviews`）、`VerifyDigest` 与 `MarkGap` 仍可用。
- 异常不追溯：异常发生前已写入的复审裁决（含结论、可信度、缺口清单）继续有效并保留在复审日志中。

## 3. 缺口清单与复审口径

- 缺口是**版本绑定**的记录 `GapItem{BundleID, Version, ItemID, Reason}`：`MarkGap` 只对已封存的当前版本生效（构建中返回 `ErrBundleNotSealed`）；`itemID` 必须存在于**当前版本**条目内（否则 `ErrItemNotFound`）；原因去空白后非空（否则 `ErrInvalidReason`）；同一版本同一条目重复标注返回 `ErrGapExists`。同一条目在不同版本上可分别标注。
- `ReviewWithGaps(bundleID, conclusion)` 只评估**当前最新版本**上的缺口：
  - 当前版本无缺口：`Confidence = high`，`Conclusion` 原样保留传入结论（空白结论返回 `ErrInvalidConclusion`），`Gaps` 为空；
  - 当前版本有缺口：结论**固定**为 `inconclusive`（证据不足），可信度**降为 `low`**，并把该版本缺口清单（条目号+原因）原样放入 `ReviewResult.Gaps`，绝不依据缺口外推传入的原始结论。
- 复审记录只追加、不改写：每次复审（无论高/低可信度）都进入 `Reviews(bundleID)` 日志。后续版本把缺口材料补齐（以新条目追加进链）后，对新版本的复审按新版本自己的缺口集合重新判定；**早先基于缺口作出的 `low/inconclusive` 结论不会自动升级或被覆盖**，仍按原记录保留；旧版本的缺口记录也仍在 `Snapshot().Gaps` 历史中可查。`Gaps(bundleID)` 按接口约定只返回最新版本的缺口。

## 4. 列表、快照恢复与验证

- `Bundles(caseID)` 只收集该案件下各链的**已封存版本**（构建中版本 0 不出现），按版本号升序（同版本号按包号确定性排序）。
- `Snapshot()` 返回全店深拷贝（版本条目、缺口、复审均独立复制）；`Restore` 先校验快照：包号/案件号非空、版本从 1 连续、`BaseVersion` 链接正确、封存摘要非空、缺口与复审引用的包/版本/条目存在，非法快照返回 `ErrBadSnapshot` 且不影响现店；校验通过后整体替换。恢复后版本链、各版本摘要、缺口与复审记录与快照前一致，且可在恢复后的链上继续追加。
- 已执行的自验证（含 `-race`）：32 个 goroutine 并发向同一包追加 32 个不同条目，结果恰为 v1..v33 连续链、每版条目数累加、各版摘要可由内容复算且 v1 摘要不变；20 个 goroutine 并发追加同一条目仅 1 次成功、其余 `ErrDuplicateItem`，无跳版；快照→恢复后逐版本摘要相等、缺口/低可信度复审保留、恢复后追加链接正确；缺口补齐后旧 `low/inconclusive` 复审原样保留、新复审为 `high` 并采用新结论；摘要不一致转异常后追加/复审被阻、既有裁决仍在、异常经快照恢复仍生效；失败追加不留半成品版本。

## 5. 验收命令

```
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1 -v
```

`tests/test_moderation_evidence_bundle_test.go` 未改动、未跳过，十五条用例全部通过。
