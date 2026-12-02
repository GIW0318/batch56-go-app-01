# batch56-go-app-catalog-09

## 题面

客服工单上连着三条投诉：一款商品的合规证书过期后仍在售；重新上架时沿用了旧证书；另一款商品没有有效价格版本也上了架。运营复核时还发现，证书换版后旧申请里的绑定被悄悄改成新版本，历史上架依据再也查不到。上架资格门禁落在 gsb/batch56-go-app-catalog-09 的 catalog_listing_evidence.go，类型 ListingEvidenceGate，包名 task，包内只依赖标准库。

需要提供：NewListingEvidenceGate() *ListingEvidenceGate、RegisterEvidence(kind, evidenceID string, version int, validUntil int64) error、SubmitListing(listingID, productID string) (Listing, error)、BindEvidence(listingID, kind, evidenceID string, version int) error、EvaluateEligibility(listingID string, now int64) (Eligibility, error)、SuspendListing(listingID, reason string) error、ExpireEvidence(kind, evidenceID string, version int) error、Relist(listingID string) (Listing, error)、ExplainBlock(listingID string, now int64) []string、ListBlocked() []string、EvidenceSnapshot(listingID string) (map[string]EvidenceBinding, error)、ListingState(listingID string) (string, error)。

行为与边界：
1. 证据分为价格、合规、渠道三类；类别不在三类内、版本小于 1、有效期非正时登记失败，证据标识为空同样拒绝，登记失败不得留下半条记录。
2. 同一证据同一版本只能登记一次，有效期不同即视为改写并报错；同值重复登记幂等，新版本另起记录，旧版本继续可查。
3. 上架申请的单号与商品标识不得为空，同一单号只能提交一次；申请提交后进入待审，待审期间允许补绑或换绑证据。
4. BindEvidence 只认已登记的证据版本；申请已上架或已停售后不再接受绑定变更，未知证据标识或未知版本要明确报错。
5. EvaluateEligibility 要求价格、合规、渠道三类证据都已绑定且在给定时刻均有效；缺类、过期或已撤销都要拒绝并逐条给出原因。
6. 校验通过后申请转为已上架；校验不通过时停在待审，缺哪类、哪份证据失效都要能逐条说明，不能只回一个布尔值。
7. 任一已绑定证据被撤销时，绑定它的已上架商品立即停售，不等待下一次校验，也不自动恢复；停售动作要同步反映到被停售清单，停售原因可复核。
8. 重新上架必须新建申请并绑定当时有效的证据；Relist 对已停售申请只返回需要新建申请的错误，不偷偷复用旧申请或旧绑定。
9. 已上架申请绑定的证据版本不可改写，新版本登记不改变旧申请的 EvidenceSnapshot；每张申请保留自己的绑定快照，历史依据按申请隔离。
10. 同一商品存在多份合规证书时，只按本申请绑定的那一份判定；渠道映射版本只在部分渠道有效时，上架范围不扩大到未绑定渠道，也不因其他证书或渠道的状态改变本次结论。

硬约束：证据登记、绑定、资格校验与失效停售在同一把锁内完成，并发校验不得看到半份绑定；证据版本只增不改，失效停售是单向的，已停售申请不会因新版本登记自行恢复在售；上架结论只依据申请自己绑定的证据快照，不读取登记表里的最新版本。

交付资格门禁实现与一份失效下架的证据链清单，附上重新上架前后的绑定版本对照和并发绑定校验的核对记录；go test ./... 的既有检查须全部通过，测试文件保持原样。

## 运行方式

在任务包目录执行：

```bash
go build ./...
go vet ./...
go test ./... -count=1
go test ./... -count=1 -v
```

模块路径 `gsb/batch56-go-app-catalog-09`，包名 `task`，源文件 `catalog_listing_evidence.go`。
