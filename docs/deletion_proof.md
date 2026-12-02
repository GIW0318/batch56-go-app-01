# 删除证明条目与链式校验口径

模块：`gsb/batch56-go-app-audit-10`(`audit_expiry_prover.go`，包 `task`)

## 证明条目字段

`ProofEntry` 在 `AppendProof` 时写入，先于任何条目删除（先证明、后删除，顺序不可颠倒）:

| 字段 | 含义 | 取值口径 |
| --- | --- | --- |
| `ProofID` | 证明唯一标识 | `proof-<序号>-<区间ID>`，全链单调递增，每区间至多一条 |
| `RangeID` | 被删除的留存区间 | 登记时的区间标识 |
| `Category` | 留存类别 | 登记时的类别，决定留存期 |
| `Count` | 删除时区间原条数 | 登记条数（≤ `MaxPurgeEntries`)，删除后仍保留 |
| `Digest` | 条目内容摘要 | 删除前由条目内容计算，删除后口径不变 |
| `DeletedAt` | 删除时刻 | `AppendProof` 的 `at` 参数，必须 ≥ 原到期时刻 |
| `PrevDigest` | 前一条证明的链摘要 | 首条为空串，其余为上一条的 `ChainDigest` |
| `ChainDigest` | 本条链摘要 | 见下方链式口径 |

## 摘要口径（内容摘要）

- 对区间内条目按 `ID` 排序后，依次写入 `ID \0 Payload \0`，取 SHA-256 十六进制。
- 同一内容重复计算结果相同；内容不同则摘要不同。
- 摘要在登记时算好并固化，删除条目后 `ComputeDigest` 仍返回同一摘要与条数，复核不受删除影响。

## 链式口径（链摘要）

- `ChainDigest = SHA256(PrevDigest \0 ProofID \0 RangeID \0 Category \0 Count \0 Digest \0 DeletedAt)` 的十六进制。
- 首条证明 `PrevDigest` 为空；之后每条携带前一条的 `ChainDigest`，形成单向链。
- 追加证明持有全局互斥锁，并发删除不同区间时各自只追加一条证明，不会出现两条证明引用同一前链。

## 复核口径（VerifyProof)

1. 按 `ProofID` 定位证明，不存在返回 `ErrProofNotFound`。
2. 用证明自身字段重算 `ChainDigest`，与存储值一致。
3. 校验链位置：首条 `PrevDigest` 必须为空；其余必须等于链中前一条的 `ChainDigest`。
4. 三项全部通过则 `ChainValid = true`；`Count`、`Digest` 随结果一并返回，供与删除前登记值比对。原条目删除后复核仍然通过，因为摘要与条数在删除前已固化进证明。

## 删除与幂等

- `PurgeRange` 仅在「已有证明 + 无占用 + 已到期」时执行；缺证明返回 `ErrNoProof`，被占用返回 `ErrRangeHeld`，条目一条不少。
- 同一区间重复删除返回 `AlreadyPurged = true` 与原有 `ProofID`，不新增证明条目，证明链每区间至多一条。

## 延后区间如何退出占用（不改到期时刻）

- 到期时刻只在 `Ingest` 时计算一次：`ExpiresAt = 登记时刻 + 类别留存期`，之后任何操作都不重写它。
- `HoldRange` 只是在区间上登记一个占用标记（`holdID → until`)，使可执行清单 `PlanExpiry` 暂时跳过该区间、`ListExpired` 将其标为 `delayed`；它不改 `ExpiresAt`。
- `ReleaseHold` 只移除该占用标记。占用全部解除后，区间恢复为「已到期、可删除」，`PlanExpiry` 按原 `ExpiresAt` 判定，删除日期与上季度通知单上的原到期日对齐，不存在按解除当天重新计时的问题。
- 占用期间条目与条数原样保留，可继续查询；只有证明写入且占用解除后，`PurgeRange` 才会真正删除。
