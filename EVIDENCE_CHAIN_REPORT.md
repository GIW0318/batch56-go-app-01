# 交付报告：上架资格门禁与失效下架证据链

- 任务包：`gsb/batch56-go-app-catalog-09`（模块根目录 `/home/cat/feedback/uid65603`，包名 `task`）
- 核心实现：`catalog_listing_evidence.go`（仅依赖标准库 `errors`、`fmt`、`sync`）
- 核对工具：`cmd/evidencechain/main.go`（仅通过导出 API 驱动门禁，复现投诉、生成证据链与并发核对）
- 一键复核：`bash scripts/verify.sh`
- 原始日志：`artifacts/verification/`（`chain-run.log`、`race-concurrency.log`、`go-test-verbose.log`、`go-test-race.log`、`build-vet.log`、`verify-all.log`）

## 1. 需求到实现的映射

| 题面行为 | 实现位置与机制 |
| --- | --- |
| 三类证据与登记校验、失败不留半条 | `RegisterEvidence`（`catalog_listing_evidence.go:114`）先做全部校验再写 map；非法 kind → `ErrInvalidKind`，空 ID / `version<1` / `validUntil<=0` → `ErrInvalidEvidence` |
| 同版本唯一、改写报错、同值幂等、新版本另起 | 复合键 `evidenceKey{Kind,EvidenceID,Version}` → `evidenceRecord`；同键 `ValidUntil` 不同 → `ErrEvidenceImmutable`，相同返回 `nil`；新键新增记录，旧版本保留 |
| 单号/商品非空、单号唯一、提交即待审 | `SubmitListing`（`catalog_listing_evidence.go:148`）：空 → `ErrInvalidListing`，重复单号 → `ErrListingExists`，初始状态 `pending`，绑定表为空 map |
| 待审可补绑/换绑；上架/停售后锁绑；只认已登记版本 | `BindEvidence`（`catalog_listing_evidence.go:172`）：未知申请 → `ErrUnknownListing`；`listed/suspended` → `ErrListingLocked`；键不存在 → `ErrEvidenceUnknown`；待审按 kind 覆盖快照 |
| 三类齐全且时刻有效，逐条原因 | `EvaluateEligibility`（`catalog_listing_evidence.go:198`）+ `collectBlockReasons`（`catalog_listing_evidence.go:359`），固定 `price→compliance→channel` 顺序；缺类进 `Missing`（类别名），缺类/过期/撤销各生成一条 `Blocked` 原因；`now > ValidUntil` 判过期（`now==ValidUntil` 仍有效） |
| 通过转已上架，不通过停留待审 | 无阻塞原因且 `pending` → `listed`；有原因则状态不变，返回 `Eligible=false` 与逐条原因 |
| 证据撤销立即停售、进清单、原因可复核、不自动恢复 | `ExpireEvidence`（`catalog_listing_evidence.go:238`）在同一把锁内置撤销标记并扫描全部申请，把绑定**确切版本**的 `listed` 申请同步置 `suspended` 并写入原因；`ListBlocked`（`catalog_listing_evidence.go:303`）按提交顺序返回；`SuspensionReason`（`catalog_listing_evidence.go:345`）可复核 |
| 重上架必须新建申请 | `Relist`（`catalog_listing_evidence.go:272`）对 `suspended` 只返回 `ErrNewListingRequired`，不返回旧申请、不触碰旧绑定 |
| 快照按申请隔离、旧绑定不被新版本回写 | 每张申请独有 `Bindings map[string]EvidenceBinding`；`EvidenceSnapshot`（`catalog_listing_evidence.go:317`）返回副本；登记新版本只写新键；校验只用快照钉住的坐标回查该确切版本的撤销标记，绝不解析“最新版本” |
| 多证书/多渠道互不影响 | 绑定粒度是“每类一份确切证据版本”；`ExpireEvidence` 仅匹配 `EvidenceID+Version` 完全一致的绑定；核对工具第四节有正反对照 |
| 同一把锁、并发不见半份绑定 | 所有导出方法均 `g.mu.Lock()` 全程持有同一把 `sync.Mutex`；导出的 `Listing`/快照均复制 map |

状态机：`pending --Evaluate 全过--> listed --ExpireEvidence/SuspendListing--> suspended`；`suspended` 单向，`Evaluate`/新版本登记都不会使其恢复；`Relist(suspended)` 一律要求新建申请。

## 2. 三条投诉的复现结论

核对工具第一节对工单三条投诉逐一复现（输出见 `artifacts/verification/chain-run.log`）：

- 投诉 1（合规证书过期仍在售）：`comp-exp@v1 validUntil=100`，`now=200` 校验 → `Eligible=false`，原因 `kind=compliance blocked: evidence comp-exp version=1 expired at now=200 (validUntil=100)`，申请停在 `pending`，从未上架。
- 投诉 2（重上架沿用旧证书/旧绑定被偷改）：旧申请 `L-C2-OLD` 绑定 `comp-old@v1`，撤销后 `Relist` → `ErrNewListingRequired`；对旧申请换绑 `comp-old@v2` → `ErrListingLocked`；旧快照仍为 `comp-old@v1`。
- 投诉 3（无有效价格版本上架）：未绑 `price` 时 `Missing=[price]` 且 `ExplainBlock` 逐条点名；`price-stale@v1 validUntil=50` 在 `now=200` 被 `price` 过期原因拦截。

## 3. 失效下架证据链清单

场景：商品 `P-8801`，申请 `L-2026-0001`。证据台账：`price-main-8801@v1 validUntil=10000`、`comp-cert-8801@v1 validUntil=5000`（合规证书，后换版作废）、`channel-map-cn@v1 validUntil=10000`。刻度 `t` 为业务时刻（与测试同款整数时间戳）。以下为 `go run ./cmd/evidencechain` 实际输出整理（完整带 `[OK]` 断言的日志见 `artifacts/verification/chain-run.log`）：

| # | 时刻 t | 动作 | 证据链内容 | 申请状态 | 停售清单 |
| --- | --- | --- | --- | --- | --- |
| 1 | 0 | REGISTER | 登记三类 v1：price `price-main-8801@v1`(vu=10000)、compliance `comp-cert-8801@v1`(vu=5000)、channel `channel-map-cn@v1`(vu=10000) | - | `[]` |
| 2 | 0 | REGISTER-GUARD | 同 `comp-cert-8801@v1` 改 `validUntil=9999` 重登被 `ErrEvidenceImmutable` 拒绝；同值(5000)重复登记幂等成功 | - | `[]` |
| 3 | 0 | SUBMIT | `L-2026-0001` / `P-8801` 提交，进入待审 | `pending` | `[]` |
| 4 | 1000 | BIND | 申请私有快照绑定 price@v1、compliance@v1、channel@v1 | `pending` | `[]` |
| 5 | 1000 | EVALUATE-PASS | `now=1000` 三类均有效（1000 ≤ 5000/10000），校验通过 | `listed` | `[]` |
| 6 | 6000 | EXPIRE-EVIDENCE | 合规证书 v1 已过有效期（vu=5000）且换版作废，`ExpireEvidence(compliance, comp-cert-8801, 1)` 在同一锁内撤销并立即停售 | `suspended` | `[L-2026-0001]` |
| 6a | 6000 | 停售原因 | `evidence revoked: kind=compliance evidenceID=comp-cert-8801 version=1`（`SuspensionReason` 可复核） | `suspended` | `[L-2026-0001]` |
| 6b | 6000 | 重复撤销 | 再次 `ExpireEvidence` 同一版本 → `ErrEvidenceRevoked` | `suspended` | `[L-2026-0001]` |
| 7 | 6500 | REGISTER-NEW-VERSION | 登记 `comp-cert-8801@v2`(vu=20000)，新键新记录；v1 记录保留可查 | - | `[L-2026-0001]` |
| 8 | 6500 | SNAPSHOT-FROZEN | 新版本登记后 `EvidenceSnapshot(L-2026-0001)` 的 compliance 仍为 `v1 / validUntil=5000`，旧依据未被改写 | `suspended` | `[L-2026-0001]` |
| 9 | 6800 | RELIST-REJECTED | `Relist(L-2026-0001)` → `ErrNewListingRequired`，不复用旧申请/旧绑定 | `suspended` | `[L-2026-0001]` |
| 10 | 7000 | SUBMIT-AND-BIND | 新建申请 `L-2026-0002` / `P-8801`，绑定当时有效证据：price@v1、**compliance@v2**、channel@v1 | `pending` | `[L-2026-0001]` |
| 11 | 7000 | EVALUATE-PASS | `now=7000` 三类均有效（7000 ≤ 20000/10000），新申请通过并上架 | `listed` | `[L-2026-0001]` |
| 12 | 7000 | OLD-NO-RECOVER | 对旧申请重校验仍不合格（撤销原因 + suspended 原因共 2 条），状态保持 `suspended`，不自动恢复 | `suspended` | `[L-2026-0001]` |

链路口径：失效动作与停售动作在 `ExpireEvidence` 一次加锁内同步完成——调用返回时 `ListingState` 已是 `suspended`、`ListBlocked()` 已包含该单号、停售原因已落台账，不依赖下一次 `EvaluateEligibility`。

## 4. 重新上架前后绑定版本对照

数据取自核对工具第三节实际输出（`artifacts/verification/chain-run.log`）：

| 证据类别 | 旧申请 `L-2026-0001`（`suspended`，历史依据冻结） | 新申请 `L-2026-0002`（`listed`，重新上架） |
| --- | --- | --- |
| `price` | `price-main-8801@v1` validUntil=`10000` | `price-main-8801@v1` validUntil=`10000` |
| `compliance` | `comp-cert-8801@v1` validUntil=`5000`（已撤销/过期） | `comp-cert-8801@v2` validUntil=`20000`（换版后有效） |
| `channel` | `channel-map-cn@v1` validUntil=`10000` | `channel-map-cn@v1` validUntil=`10000` |

对照结论：

- 只有合规证书随换版从 `v1` 切换到 `v2`，且该切换发生在**全新申请** `L-2026-0002` 上；旧申请快照永远停在 `comp-cert-8801@v1`，直接回应“旧申请里的绑定被悄悄改成新版本、历史依据查不到”的复核发现。
- 两张申请的快照 map 互不共享；`EvidenceSnapshot` 返回副本，调用方改写返回值不会回流台账（并发核对中专项验证）。
- 隔离性正反对照（工具第四节）：同一商品的另一份合规证书 `comp-B` 与未绑定渠道 `channel-other` 被撤销时，绑定 `comp-A`/`channel-cn` 的 `L-ISO-1` 仍校验通过并保持 `listed`、`ListBlocked` 为空；反过来绑定被撤销 `comp-B` 的 `L-ISO-2` 被逐条拦截。即结论只由本申请绑定的那一份版本决定，上架范围不随其他证书/渠道扩大或改变。

## 5. 并发绑定校验核对记录

核对程序：`cmd/evidencechain/main.go` 第五节（可重复执行）。

- 环境：`go version go1.23.4 linux/amd64`，`gcc (Ubuntu 15.2.0)`，race 运行时可用。
- 并发模型：16 张预提交申请 `LC-00..LC-15`；12 个工作协程各执行 300 次操作（共 3600 次），动作按随机比例分为绑定（三类证据，compliance 在 `comp-1@v1/@v2` 间切换）、快照+不变量检查、`EvaluateEligibility`+`ExplainBlock`+`ListingState`；另有 2 个失效协程各 40 次并发调用 `ExpireEvidence(compliance, comp-1, 1)`（首次撤销，其余预期得到 `ErrEvidenceRevoked`），并轮询 `ListBlocked`/`ListingState`。
- 核对的不变量：
  1. 绑定错误只能是 `nil` 或 `ErrListingLocked`（申请被校验上架后锁绑），其余错误计为失败；
  2. 每次快照的每个绑定 `Kind==map key`，且 `(EvidenceID,Version)` 必须落在已登记白名单并匹配 `ValidUntil`（`price-1@1=1000000`、`comp-1@1=1000000`、`comp-1@2=2000000`、`channel-1@1=1000000`）——任何“半份绑定/错版本”都会判失败；
  3. 快照返回 map 被清空后重新读取仍完整（副本隔离）；
  4. 校验不返回错误，状态只可能是 `pending/listed/suspended`；
  5. 收尾逐申请核对：快照无空 ID/非法版本；`ListBlocked` 与所有 `suspended` 状态严格互洽；每张申请再做一次 `EvaluateEligibility` 无错误。
- 普通运行（`artifacts/verification/chain-run.log` 并发段；`scripts/verify.sh` 运行记录见 `artifacts/verification/verify-all.log`）：`total=3600`、`snapshotChecks=888`，`bindOK/bindLocked` 与 `evalEligible/evalBlocked` 随调度分布，`failures=0`，结论 PASS。
- Race 核对命令 `go run -race ./cmd/evidencechain`（日志 `artifacts/verification/race-concurrency.log`，进程退出码 0）实际输出：

```text
  并发规模: listings=16 workers=12 iters/worker=300 (+2 失效协程 x40)
  操作计数: total=3600 bindOK=177 bindLocked=1584 snapshotChecks=888 evalEligible=856 evalBlocked=95
  收尾: ListBlocked=[]
  并发核对结论: PASS —— 同一把锁内串行化全部变更/校验, 未观察到半份绑定或数据竞争断言失败
```

  该日志中 `DATA RACE` 计数为 `0`，末尾输出“总体核对结论: 全部断言通过”。计数随调度变化属正常（哪些申请先被校验上架决定绑定命中 `bindOK` 还是 `ErrListingLocked`），断言与 race 检测是确定性核对项。
- 既有测试的 race 核对：`go test -race ./... -count=1` → 根包 `[no test files]`、`gsb/batch56-go-app-catalog-09/tests ok 1.010s`（日志 `artifacts/verification/go-test-race.log`），同样无数据竞争。

## 6. 既有检查结果（测试文件保持原样）

在任务包目录执行（完整输出见 `artifacts/verification/`）：

```bash
gofmt -l .                 # 无输出（全部格式化）
go build ./...             # BUILD OK
go vet ./...               # VET OK
go test ./... -count=1     # ok gsb/batch56-go-app-catalog-09/tests
go test ./... -count=1 -v  # 15/15 PASS
go test -race ./... -count=1   # ok（race 干净）
bash scripts/verify.sh     # ALL VERIFICATION STEPS PASSED（含普通+race 核对工具）
```

`go test ./... -count=1 -v` 中既有 15 个测试全部 `--- PASS`：

`TestRegisterEvidenceRejectsUnknownKind`、`TestRegisterEvidenceRejectsInvalidVersion`、`TestRegisterEvidenceVersionImmutable`、`TestSubmitListingRejectsDuplicateAndEmpty`、`TestBindEvidenceRejectsUnknownEvidence`、`TestEvaluateRequiresAllThreeEvidenceKinds`、`TestEvaluateListsWhenAllEvidenceValid`、`TestEvaluateBlocksExpiredCompliance`、`TestEvaluateBlocksRevokedPrice`、`TestExpireEvidenceSuspendsListedListing`、`TestSuspendedListingDoesNotAutoRecover`、`TestRelistRequiresNewListing`、`TestNewListingBindsCurrentEvidence`、`TestEvidenceSnapshotKeepsBoundVersion`、`TestBindEvidenceLockedAfterListing`。

测试文件 `tests/test_catalog_listing_evidence_test.go` 未做任何修改：`git diff -- tests/test_catalog_listing_evidence_test.go` 输出为空；工作区相对初始提交仅改动 `catalog_listing_evidence.go`，并新增 `cmd/`、`scripts/`、`EVIDENCE_CHAIN_REPORT.md` 与 `artifacts/verification/` 日志。

## 7. 复现方式

```bash
cd /home/cat/feedback/uid65603
go test ./... -count=1 -v          # 既有 15 项检查
go run ./cmd/evidencechain         # 证据链清单 + 版本对照 + 并发核对（带 [OK] 断言）
go run -race ./cmd/evidencechain   # 同上并启用数据竞争检测
bash scripts/verify.sh             # 一次性执行全部构建 / vet / 测试 / 核对并落盘日志
```

## 8. 边界口径备注

- 有效期判定为 `now > ValidUntil` 即过期，`now == ValidUntil` 视为有效（“有效期至”当日仍有效）。
- 待审申请允许绑定已被撤销的版本，交由 `EvaluateEligibility` 逐条拦截——这是既有 `TestEvaluateBlocksRevokedPrice` 所要求的顺序（先撤销、后绑定、再校验）。
- `EvaluateEligibility` 对 `listed/suspended` 申请是只读结论计算，不承担停售状态迁移；停售的联动入口是 `ExpireEvidence` 与手工 `SuspendListing`，保证失效停售单向、即时、可复核。
- 额外导出 `SuspensionReason(listingID) (string, error)` 仅用于停售原因复核，不改变题面要求的 API 集合与既有行为。
