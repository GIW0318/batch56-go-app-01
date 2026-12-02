# batch56-go-app-audit-04 / audit_mask_vault

模块路径：`gsb/batch56-go-app-audit-04`
包名：`task`
实现文件：`audit_mask_vault.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-audit-04` 导入实现）

## 题面

法务同事拿着一封调证函来到客服支持组，要求查看某个账户资料里的手机号与银行卡号。值班同学把工单记录翻出来才发现：这两个字段平时在页面上是掩码，可当初写入时明文也跟着条目落进了库；临时开出去的查看凭据没有绑定用途，同一个凭据被两位同事在两条记录上各用了一次；还有一次凭据已经核销，字段却没有解开，留下半截状态，事后谁也说不清谁看过明文。问题落在模块 `gsb/batch56-go-app-audit-04` 的文件 `audit_mask_vault.go`，包名 `task`，核心类型 `AuditMaskVault`，负责掩码留存、租户指纹、调证申请、一次性凭据核销与访问留痕。

关键方法签名：
NewAuditMaskVault(tenantSalt string) (*AuditMaskVault, error)
MaskFields(entryID string, fields map[string]string) (MaskedEntry, error)
FingerprintField(tenantID, fieldName, plaintext string) (string, error)
RequestUnmask(entryID string, fields []string, purposeCode string) (UnmaskRequest, error)
ApproveUnmask(requestID string, issuedAt, ttlSeconds int64) (Credential, error)
Unmask(credentialID, entryID string, at int64) (UnmaskResult, error)
Remask(entryID string) (MaskedEntry, error)
ListMasked(entryID string) ([]MaskedField, error)
AuditAccess(entryID string) ([]AccessRecord, error)
RevokeUnmask(credentialID string, at int64) error
CredentialState(credentialID string, at int64) (string, error)

需要落地的行为：
1. 建库要求租户盐非空，否则返回 ErrInvalidSalt；条目号为空返回 ErrInvalidEntry，字段名为空返回 ErrInvalidField。
2. 写入即掩码：长度不少于八的字段保留前三后四、中间以星号补齐，不足八位的整体替换为等长星号；掩码条目只带掩码与指纹，任何读取路径都不出现明文。
3. 指纹按租户隔离：同一租户、同一字段、同一明文得到相同指纹，换租户即不同；指纹为固定长度的小写十六进制串。
4. 调证申请要求条目已存在、用途码非空、字段集合非空（为空返回 ErrNoFields）且都能在条目里找到，未知字段返回 ErrUnknownField，重复字段去重后按字典序排列。
5. 签发凭据只接受待批申请（申请不在待批状态返回 ErrRequestState），有效期按秒计且必须大于零、不超过六百秒上限，超出返回 ErrInvalidTTL；凭据绑定目标条目、字段集合、用途码与绝对到期时刻。
6. 核销与解密一次完成：凭据只能成功使用一次，第二次返回 ErrCredentialUsed；条目不符返回 ErrCredentialEntryMismatch，且不得消耗凭据。
7. 凭据到期不续期，到期时刻及以后调用返回 ErrCredentialExpired，被撤销的凭据返回 ErrCredentialRevoked；CredentialState 按传入时刻给出已签发、已核销、已过期或已撤销。
8. 每次成功还原追加一条访问记录，只记条目号、字段名集合与用途码，访问序号在条目内从一递增；失败路径不产生访问记录。
9. Remask 在查看结束后恢复掩码集合；ListMasked 始终只返回掩码与指纹，顺序按字段名排列。
10. 同一凭据被多路并发核销时只有一个成功，其余返回已核销，访问记录只追加一条；即使并发请求指向不同条目，也只允许一个成功。
11. 凭据核销成功但解密环节出错时，条目保持掩码且不产生访问记录，凭据也不得回退为可再用。
12. 每次还原后再掩码，指纹保持不变，访问记录按实际发生次数追加。

硬约束有两类：一是一次性凭据与原子核销，核销与解密不能被拆成两个可见状态；二是掩码留存与访问留痕，明文不进入任何读取结构，并发还原不能出现双成功或半态。

复核时把这次调证涉及的条目、签发的凭据和访问记录摊成三列：哪条记录被哪个用途看过几次、凭据最后停在哪个状态，逐行对齐；跑一遍 `go test ./...`，把结果和这份台账一起交上来。

## 运行方式

在模块根目录执行：

```
go test ./...
```
