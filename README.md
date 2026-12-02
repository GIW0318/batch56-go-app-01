# batch56-go-app-onboarding-07 / onboarding_artifact_vault

模块路径：`gsb/batch56-go-app-onboarding-07`
包名：`task`
实现文件：`onboarding_artifact_vault.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-onboarding-07` 导入实现）

## 题面

合规抽查清单发下来那天，风控发现同一批资质材料的处置各不相同：有的客服页面直接显示身份证原文，有的只给掩码；财务拿着一条揭示凭据连续看了三份材料，凭据却一直没过期；到了留存期，驳回案的原件被整条删掉，连掩码和摘要都查不到，事后回访无法追溯。问题落在模块 gsb/batch56-go-app-onboarding-07 的 onboarding_artifact_vault.go，包名 task，类型 OnboardingArtifactVault。请把敏感资质改成原值句柄化、默认掩码、一次性揭示，并按审核结论分档留存，公开签名保持不变：

NewOnboardingArtifactVault() *OnboardingArtifactVault
Ingest(req IngestRequest) (Artifact, error)
ArtifactMeta(artifactID string) (Artifact, error)
MaskedView(artifactID string) (string, error)
IssueRevealGrant(artifactID, purpose, applicant string, expiresAt int64) (RevealGrant, error)
Reveal(grantID, applicant string, at int64) (string, error)
RevokeGrant(grantID string) error
RetentionState(artifactID string) (RetentionState, error)
PurgeExpired(now int64) int
SetRetentionPolicy(policy RetentionPolicy) error
RevealLog(artifactID string) []RevealRecord
Snapshot() (VaultSnapshot, error)
Restore(snapshot VaultSnapshot) error

需要修好的行为：
1. 收录材料校验材料号、申请人、材料类型、原值、掩码都非空，敏感级别只接受一到三级，审核结论只接受通过、驳回、待定，收录时刻为正；重复材料号拒绝。
2. 原始值只存保管库并以不可读句柄引用，元数据与默认读取只返回掩码、摘要、句柄和留存时刻，任何常规读取路径都不返回原值。
3. 揭示凭据绑定材料、用途、申请人与绝对到期时刻，四者缺一或到期时刻非正都拒绝签发；凭据编号按签发顺序递增。
4. 揭示必须同时校验凭据未使用、未撤销、申请人一致、未到绝对到期；任一不满足按对应原因拒绝，且不消耗凭据。
5. 揭示成功一次性核销凭据并追加一条揭示记录，记录用途、申请人、时刻与材料版本；同一凭据第二次揭示拒绝。
6. 撤销凭据可重复调用保持幂等，撤销后的凭据不再可用于揭示；未知凭据返回明确错误。
7. 留存期按审核结论分档：通过案最长，驳回案短于通过案，待定案单独一档；留存时刻在收录时确定，策略调整只影响之后收录的材料。
8. 到期清理只销毁原始值，掩码、摘要、句柄与揭示记录继续可查；到达留存时刻即算到期，同一时刻重复清理返回零，未到期材料不受影响。
9. 同一材料被两个用途分别申请揭示时，凭据按用途各自签发，互不占用额度，任一凭据的核销不影响另一用途。
10. 留存到期时仍有未过期揭示凭据的，清理只销毁原始值，凭据随后揭示按原值已销毁拒绝，不因销毁动作改写凭据到期时刻。
11. 原始值销毁后再次上传同摘要材料，按新材料重新收录，版本从一开始，摘要与掩码按本次上传重新计算。
12. 快照恢复后材料、凭据状态、揭示记录与留存档一致，恢复后已核销的凭据仍然不可再次揭示。

硬性约束：原始值只能经保管库句柄访问，业务读取默认掩码；揭示凭据一次性且绑定用途、申请人与绝对到期；留存期按结论分档，到期只销毁原始值；揭示登记独立追加，不改变材料版本；快照与恢复要么全成要么全不成。

验收要求：go test ./... 的十五条用例全部通过，测试文件不得改动、不得跳过；自行验证同一凭据并发揭示只成功一次、快照恢复后留存档与凭据状态一致。源码之外补一份留存与揭示说明，讲清掩码、摘要各自的用途；接口签名沿用现状。

## 运行方式

在模块目录执行：

```
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1 -v
```
