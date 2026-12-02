# batch56-go-app-billing-01 / billing_shared_tier_pool

模块路径：`gsb/batch56-go-app-billing-01`
包名：`task`
实现文件：`billing_shared_tier_pool.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-billing-01` 导入实现）

## 题面

月结会上，财务把三个子账户的账单并排摊开：甲说自己一直按最低档，乙说月中才加入却从第一档重新累计，丙说退出后历史用量被抹掉，三张单子的合计反而比共享池总额少了一截；运营又发现同一笔结算被重放了一次，金额直接翻倍，谁也说不清哪一版才是准的。问题落在模块 `gsb/batch56-go-app-billing-01` 的文件 `billing_shared_tier_pool.go`，包名 `task`，核心类型 `SharedTierPool`，负责共享累计、阶梯档位、跨档分段计价、子账户挂载退出与账期封存。

关键方法签名：
NewTierPool(tiers []Tier) (*SharedTierPool, error)
Tiers() []Tier
AttachAccount(accountID string) (SubaccountUsage, error)
DetachAccount(accountID string) (SubaccountUsage, error)
RecordUsage(accountID string, units int64) (int64, error)
ReverseUsage(accountID string, units int64) (int64, error)
EvaluateTiers() (TierEvaluation, error)
PriceSegment(units int64) ([]SegmentPrice, error)
Settle(fingerprint string) (Settlement, error)
ClosePeriod(periodID, fingerprint string) (PeriodSettlement, error)
ReplaySettlement(periodID, fingerprint string) (PeriodSettlement, error)
Allocation(periodID string) []Allocation
PoolTotal() int64

需要落地的行为：
1. 建池要求至少一档、上界严格递增，末档上界写 -1 表示开放；上界不递增返回 ErrInvalidTierBound，单价为负返回 ErrInvalidUnitPrice。
2. 挂账户要求标识非空，重复挂载返回 ErrAccountExists；新账户在用、当期用量为零，加入序号只追加。
3. 记录用量只接受在用账户且单位为正；未知或已退出返回 ErrAccountNotActive，单位非正返回 ErrInvalidUnits；返回共享累计。
4. 档位只由共享累计决定：EvaluateTiers 返回档位序号、档位标识、共享累计与距下一档剩余量，任何单个账户的用量都不单独决定档位。
5. 分段计价从当前共享累计出发，把一批用量按跨越的档位区间切开，每段单价取所在档，段内单位之和等于入参。
6. 月中加入不重置共享累计：挂载前后 PoolTotal 与档位不变，新账户只从零开始记自己的用量。
7. 退出留量：DetachAccount 只把账户转为已退出，历史用量仍留在共享累计里抬高后续档位；未知账户返回 ErrAccountNotFound，已退出账户不再接受新用量。
8. 冲减按账户后退共享累计与账户用量，不得超过该账户已记录量，超限返回 ErrReverseExceeds；同一账期内档位只前进不后退，冲减不回拉已跨档位。
9. 结算按指纹计价并缓存首份结果，同一指纹重放返回首次金额与分段，不重复计价；空指纹返回 ErrInvalidFingerprint。
10. 封账生成只读结算，金额按共享累计沿整条曲线分段求和；封账后新用量与冲减返回 ErrPeriodSealed，重复封账返回 ErrPeriodExists；ReplaySettlement 对未知账期返回 ErrPeriodNotFound，指纹不符返回 ErrFingerprintMismatch；封账后加入的账户从下一账期参与分摊，不回补本期。
11. 分摊明细按在册账户列出用量与分摊额，明细合计加公共差额等于结算总额；退出账户的历史用量继续抬高共享累计，但不再出现在分摊明细里。
12. 同一池的挂载、用量、冲减、结算与封账串行执行，并发记录后共享累计等于逐笔之和；结算与封账读取不得看到半更新的池账。

硬约束有两类：一是跨档用量必须按区间分段、不跳档，档位只由共享累计决定且同一账期内单调不倒退；二是结算与封账按指纹幂等，封账后的账期不再接受用量、冲减与重复封账。第 7、8、10 条按上述口径处理，不得用重置累计或删除历史用量来替代。

用一页纸把共享累计、跨档分段金额、子账户分摊三栏对齐，标明公共差额来自哪个账期、由哪些退出账户留下；跑测记录附在同一页背面。

## 运行方式

在模块目录执行：

```
go test ./...
```

- `go build ./...` 构建全部包
- `go vet ./...` 静态检查
- `gofmt -l .` 应无输出
- `go test ./... -count=1` 运行 `tests/` 下的 15 条用例
