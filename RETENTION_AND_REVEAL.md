# 留存与揭示说明（OnboardingArtifactVault）

模块：`gsb/batch56-go-app-onboarding-07`
实现：`onboarding_artifact_vault.go`（包 `task`，类型 `OnboardingArtifactVault`）
验收用例：`tests/test_onboarding_artifact_vault_test.go`（15 条，未改动）

本说明解释敏感资质在保管库中的四种形态、掩码与摘要各自的用途、一次性揭示
凭据的生命周期，以及按审核结论分档的留存与到期清理规则。所有公开方法签名
保持题面现状不变。

## 1. 数据的四种形态

同一份资质材料在库内被拆成四类数据，职责严格分离：

| 形态 | 字段/存放 | 谁能看到 | 用途 |
| --- | --- | --- | --- |
| 原值 Raw | 仅存于保管库内部密封仓 `secrets[handle]` | 仅能凭有效揭示凭据经 `Reveal` 一次性取回 | 业务核验、财务/风控逐条核对的真实内容 |
| 掩码 Masked | `Artifact.Masked`、`RetentionState.Masked` | 所有常规读取路径（`ArtifactMeta`、`MaskedView`、`RetentionState`、快照导出字段） | 客服页面、列表、默认展示，替代身份证原文等敏感内容 |
| 摘要 Digest | `Artifact.Digest`、`RetentionState.Digest` | 元数据/留存视图可读 | 原值的 SHA-256 完整性指纹，用于同源识别、去重与销毁后重传判定 |
| 句柄 Handle | `Artifact.Handle` | 元数据可读 | 指向密封仓的随机不透明引用，是访问原值的唯一键 |

### 掩码（Masked）的用途

- 掩码是**展示态**数据，由收录请求 `IngestRequest.Masked` 提供（例如
  `****3456`），保管库原样保存并在一切默认读取中返回它。
- 掩码不可逆、不参与完整性校验，也不能用来还原原值；它解决的是“客服页面
  直接显示身份证原文 / 有的只给掩码”这类处置不一致问题：业务默认永远拿到
  掩码，而不是原值。
- 掩码按**每次上传**保存：重新上传时请求里的新掩码会成为新材料的掩码，
  不会复用旧记录。

### 摘要（Digest）的用途

- 摘要是对**原值**计算的 `SHA-256` 十六进制指纹（64 位），例如
  `digestValue(raw) = hex(sha256(raw))`。它是**完整性/同源**数据，不是
  展示数据：
  - 校验材料在流转、快照、恢复前后是否被改动；
  - 识别“同一份原始材料”：相同原值得到相同摘要，因此原值销毁后再次上传
    同摘要材料时，系统能确认它是同一来源材料，但仍按**新材料**重新收录；
  - 摘要本身不等于原值，无法反推原文，可随元数据长期保留。
- 摘要与掩码相互独立：掩码面向人眼展示且由业务给定，摘要面向机器校验且由
  保管库计算；二者都不是原值，任何常规读取路径都不会返回原值。

### 句柄（Handle）与原值隔离

- 句柄形如 `hnd-<递增序号>-<随机十六进制>`，由保管库在收录时生成，
  非空、不可猜测、绝不等于原值。
- 原值只写入内部 `secrets` 映射，键为句柄；`Artifact`、`RetentionState`、
  `RevealGrant`、`RevealRecord` 以及 `VaultSnapshot` 的导出切片都不含原值
  字段。外部只能拿到句柄，不能凭句柄直接读原值——原值只能通过
  `Reveal` + 有效凭据取得。

## 2. 收录校验

`Ingest` 在写入前依次校验，任一不满足返回对应哨兵错误且不产生任何状态：

- 材料号 `ArtifactID`、申请人 `Applicant`、材料类型 `Kind`、原值 `Raw`、
  掩码 `Masked` 去空白后均非空（空/纯空白分别返回
  `ErrInvalidArtifactID`、`ErrInvalidApplicant`、`ErrInvalidKind`、
  `ErrInvalidRaw`、`ErrInvalidMask`）；
- 敏感级别 `Level` 只接受 `1/2/3`，否则 `ErrInvalidLevel`；
- 审核结论 `Conclusion` 只接受 `approved` / `rejected` / `pending`，
  否则 `ErrInvalidConclusion`；
- 收录时刻 `At` 必须为正，否则 `ErrInvalidTime`；
- 材料号重复返回 `ErrArtifactExists`（即使旧材料原件已被清理，材料档仍
  保留，材料号仍不可重复使用）。

收录成功后：`Version = 1`、`RawPresent = true`、生成摘要与句柄、按当时
策略计算 `RetainUntil = At + 分档窗口`，并把窗口固化在该材料记录中。

## 3. 默认掩码读取

- `MaskedView(artifactID)` 只返回掩码；材料不存在返回 `ErrArtifactNotFound`。
- `ArtifactMeta(artifactID)` 返回 `Artifact` 元数据：掩码、摘要、句柄、
  收录时刻、留存时刻、版本、`RawPresent`，**不含原值**。
- `Handle(artifactID)` 返回与元数据一致的句柄。
- `RetentionState(artifactID)` 返回留存视图（结论、`RetainUntil`、
  `RawPresent`、掩码、摘要），同样不含原值。

## 4. 一次性揭示凭据

### 签发 `IssueRevealGrant(artifactID, purpose, applicant, expiresAt)`

凭据四要素绑定，缺一或非法即拒绝：

- 材料必须存在，否则 `ErrArtifactNotFound`；
- 用途 `purpose` 去空白非空，否则 `ErrInvalidPurpose`；
- 申请人 `applicant` 非空，否则 `ErrInvalidApplicant`；
- 绝对到期时刻 `expiresAt > 0`，否则 `ErrInvalidGrant`。

凭据编号按签发顺序递增（`grant-1`、`grant-2`……），通过
`RevealGrant.GrantID` 返回；`Grant(grantID)` 可读取凭据当前状态。

### 揭示 `Reveal(grantID, applicant, at)` 的校验顺序

所有校验在同一把互斥锁内完成，任一失败都**不消耗**凭据：

1. 凭据不存在 → `ErrGrantNotFound`；
2. 已使用 → `ErrGrantUsed`；
3. 已撤销 → `ErrGrantRevoked`；
4. 申请人与绑定时不一致 → `ErrGrantApplicant`；
5. 到达绝对到期时刻（`at >= ExpiresAt`，恰好等于到期即过期；
   `at < ExpiresAt` 才有效）→ `ErrGrantExpired`；
6. 原件已被留存清理销毁（`RawPresent=false` 或密封仓无该句柄）→
   `ErrRawDestroyed`。

全部通过后，揭示**成功一次性核销**凭据（`Used=true`），返回原值，并向该
材料的揭示日志追加一条 `RevealRecord`：`GrantID`、`ArtifactID`、
`Purpose`、`Applicant`、`At`（本次揭示时刻）、`Version`（材料当前版本）。
揭示登记是独立追加，**不改变材料版本**（材料始终为 `Version=1`，除非未来
有新的收录版本路径；本接口集合下重复材料号被拒绝，不会产生版本递增）。
同一凭据第二次揭示返回 `ErrGrantUsed`。

### 撤销 `RevokeGrant(grantID)`

- 撤销后凭据 `Revoked=true`，再揭示返回 `ErrGrantRevoked`；
- 对同一凭据重复撤销保持幂等（仍返回 `nil`）；
- 未知凭据返回 `ErrGrantNotFound`。

### 多用途互不占用

同一材料可被不同用途分别申请凭据（如 `loan_audit` 与 `finance_check`）。
每张凭据独立编号、独立绑定用途/申请人/到期、独立核销与撤销；核销其中一张
不影响另一张。

### 并发保证

保管库用单一 `sync.Mutex` 保护全部状态；`Reveal` 的“校验→核销→登记→取
原值”是临界区原子操作。因此同一凭据被多个 goroutine 同时揭示时，恰好一个
成功，其余得到 `ErrGrantUsed`，不会重复返回原值或重复写日志。

## 5. 按审核结论分档留存

默认窗口（时间单位与 `IngestRequest.At` 一致，1 天 = 86400）：

| 审核结论 | 常量 | 默认窗口 | 含义 |
| --- | --- | --- | --- |
| 通过 `approved` | `DefaultApprovedRetention` | 90 天 | 最长档，合规通过材料保留最久 |
| 驳回 `rejected` | `DefaultRejectedRetention` | 30 天 | 短于通过档，满足回访追溯的最短必要期 |
| 待定 `pending` | `DefaultPendingRetention` | 15 天 | 独立第三档，按待决材料单独管理 |

`SetRetentionPolicy(RetentionPolicy{Approved, Rejected, Pending})` 调整三档
窗口。策略校验规则：三个窗口都必须为正，且 `Rejected < Approved`（驳回档
严格短于通过档；相等或反序返回 `ErrInvalidPolicy`）。校验失败时现策略保持
不变。

**留存时刻在收录时确定**：`RetainUntil = At + 收录时策略对应的窗口`，并把
窗口固化进材料记录。之后调用 `SetRetentionPolicy` 只影响此后新收录的材料，
不回溯修改已有材料的 `RetainUntil` 与清理阈值。`Policy()` 返回当前策略。

## 6. 到期清理 `PurgeExpired(now)`

- 扫描所有仍持有原件（`RawPresent=true`）的材料，当扫描时刻 `now` 达到该
  材料收录时固化的留存窗口阈值（边界 `now >= window`，恰好到达即到期）时，
  销毁其原始值：从密封仓 `secrets` 删除句柄对应的原值，并置
  `RawPresent=false`。
- 清理**只销毁原始值**：掩码、摘要、句柄、材料元数据、留存状态与全部揭示
  记录继续可查（事后回访仍能看到掩码/摘要/谁在何时为何用途揭示过）。
- 已销毁原件的材料在后续扫描中跳过，因此**同一时刻重复清理返回 0**；未到
  阈值的材料不受影响。返回值为本轮实际销毁的原件份数。
- 留存到期时若仍有未过期、未使用的揭示凭据：清理动作只删原值，**不改写
  凭据的 `ExpiresAt` 或状态**；该凭据随后揭示时，凭据本身的四项校验仍通过，
  但因原值已销毁返回 `ErrRawDestroyed`，且该次失败不核销凭据。

## 7. 原件销毁后的重新上传

原件清理后，旧材料档（含掩码、摘要、句柄、日志）仍保留，旧材料号仍不可
重复收录。若业务上重新上传同一原始材料：

- 使用**新的材料号**调用 `Ingest`，按一份**新材料**处理，`Version` 从 1
  开始；
- 摘要按本次原值重新计算（相同原值 → 与旧摘要一致，可据此确认同源）；
- 掩码按本次请求提供的值保存（可与旧掩码不同）；
- 生成全新句柄与密封原值，新材料可正常签发与揭示凭据。

## 8. 快照与恢复

- `Snapshot()` 返回深拷贝：`Artifacts`、`Grants`、`Reveals`、`Policy`、
  `NextGrantID` 均为值拷贝/新切片，另在快照内部携带按句柄索引的密封原值仓
  （不进入任何导出字段）。调用方篡改返回快照（如修改 `Artifacts[i].Masked`）
  不会影响保管库活状态。
- `Restore(snapshot)` 遵循**全成或全不成**：先对快照做完整一致性校验
  （策略合法；材料号/凭据号非空且无重复；级别、结论、时刻、版本合法；凭据
  引用的材料存在；揭示记录引用的材料存在；句柄非空），任一不满足返回
  `ErrBadSnapshot` 且当前保管库状态原样保留；校验通过后才整体替换材料、
  凭据、揭示日志、密封仓、策略与凭据序号。
- 恢复后与快照时刻一致：留存档（结论、`RetainUntil`、`RawPresent`、掩码、
  摘要）、凭据状态（`Used`/`Revoked`/绑定四要素/到期时刻）、揭示记录、
  策略与下一个凭据编号全部一致；**恢复前已核销的凭据恢复后仍返回
  `ErrGrantUsed`**，已撤销凭据仍被拒绝；恢复后新签发的凭据编号接续
  `NextGrantID`，不会与已恢复编号冲突。
- 若快照取自清理之后（对应句柄的原值已删除、`RawPresent=false`），恢复后
  该材料仍无原值，未使用凭据揭示时返回 `ErrRawDestroyed`。

## 9. 错误对照

| 场景 | 错误哨兵 |
| --- | --- |
| 材料号为空/空白 | `ErrInvalidArtifactID` |
| 申请人为空 | `ErrInvalidApplicant` |
| 材料类型为空 | `ErrInvalidKind` |
| 敏感级别非 1–3 | `ErrInvalidLevel` |
| 结论非三档之一 | `ErrInvalidConclusion` |
| 原值为空 | `ErrInvalidRaw` |
| 掩码为空 | `ErrInvalidMask` |
| 收录时刻非正 | `ErrInvalidTime` |
| 重复材料号 | `ErrArtifactExists` |
| 材料不存在（读取/签发/留存） | `ErrArtifactNotFound` |
| 策略窗口非法或档序错误 | `ErrInvalidPolicy` |
| 揭示用途空白 | `ErrInvalidPurpose` |
| 凭据到期时刻非正/凭据参数非法 | `ErrInvalidGrant` |
| 凭据不存在（揭示/撤销） | `ErrGrantNotFound` |
| 凭据已使用 | `ErrGrantUsed` |
| 凭据已撤销 | `ErrGrantRevoked` |
| 揭示申请人与绑定不一致 | `ErrGrantApplicant` |
| 揭示时刻到达/超过绝对到期 | `ErrGrantExpired` |
| 原件已被清理销毁 | `ErrRawDestroyed` |
| 快照结构/引用不一致 | `ErrBadSnapshot` |

所有错误均以哨兵变量直接返回，可用 `errors.Is` 判定。

## 10. 验证

在模块目录执行（与 README 一致）：

```bash
gofmt -l .        # 无输出
go vet ./...      # 通过
go build ./...    # 通过
go test ./... -count=1 -v
```

结果：`tests` 包 15 条用例全部 `PASS`（含
`TestPurgeExpiredDestroysRawKeepsMaskAndDigest`、
`TestSnapshotRestorePreservesVault` 等）；`go test ./... -race` 通过。

另外用临时在包内测试（验证后已删除，未改动 `tests/` 下任何文件）自行验证：

- 同一凭据 64 个 goroutine 并发揭示，恰好 1 次成功、其余全部
  `ErrGrantUsed`，`-race` 与 `-count=30` 重复压测通过；
- 同一材料两个用途各自签发凭据、分别核销互不影响，凭据编号严格递增；
- 留存到期清理时存在未过期凭据：清理只删原值，之后揭示返回
  `ErrRawDestroyed`，凭据仍未核销且到期时刻不变；
- 原值销毁后以新材料号重传相同原值：新版本为 1、摘要与旧摘要一致、掩码与
  句柄按本次重新生成，旧材料档的掩码/摘要/句柄保留；
- 快照恢复后三档留存状态、凭据 Used/Revoked/到期、揭示记录、策略与凭据序号
  完全一致，已核销凭据仍不可再揭示，未核销凭据在恢复后仍可取回原值；
  清理后快照恢复则按 `ErrRawDestroyed` 拒绝；
- 非法快照（策略非法、凭据引用不存在材料、材料号重复）`Restore` 返回
  `ErrBadSnapshot` 且不改变当前库；
- 所有公开视图与快照导出切片均不含原值，原值仅存在于句柄对应的密封仓。
