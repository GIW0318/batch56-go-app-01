# batch56-go-app-catalog-05 / catalog_sku_lifecycle

模块路径：`gsb/batch56-go-app-catalog-05`
包名：`task`
实现文件：`catalog_sku_lifecycle.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-catalog-05` 导入实现）

运行方式：在题目目录执行 `go test ./...`。

## 题面

审计组把一个已归档的 SKU 拉出来复核，发现它名下还挂着两张未结订单和一条仍在生效的渠道映射，渠道端继续在卖，退货地址也指错了仓库；更糟的是这个 SKU 的编码后来被新商品重新申请，历史订单按编码回查时解析到了新商品，客服解释不清到底发的是哪一批货。审计意见要求把状态推进、归档前置检查和编码墓碑一次补齐。改动落在模块 `gsb/batch56-go-app-catalog-05` 的文件 `catalog_sku_lifecycle.go`，包名 `task`，核心类型 `SKULifecycleArchive`，负责 SKU 生命周期、归档前置与编码墓碑。

关键方法签名：
NewSKULifecycleArchive() *SKULifecycleArchive
RegisterSKU(skuID, code string) (SKU, error)
GetSKU(skuID string) (SKU, error)
Transition(skuID, to, operator string) (SKU, error)
BlockTransition(skuID, to string) (TransitionCheck, error)
Suspend(skuID, reason string) (SKU, error)
Resume(skuID string) (SKU, error)
SetArchiveInputs(skuID string, openOrders, activeChannels, pendingChannels int, sellableStock int64) (SKU, error)
PrecheckArchive(skuID string) (ArchiveCheck, error)
Archive(skuID, operator string, at int64) (ArchiveRecord, error)
ResolveCode(code string) (CodeResolution, error)
ListArchived() []ArchiveRecord

需要落地的行为：
1. RegisterSKU 要求 SKU 标识与编码非空，否则返回 ErrInvalidSKU 或 ErrInvalidCode；标识重复返回 ErrSKUExists，编码已被占用返回 ErrCodeInUse，编码已是墓碑返回 ErrCodeTombstoned。
2. 新建 SKU 处于草稿态，三个归档输入为零；GetSKU 返回记录副本，未知 SKU 返回 ErrSKUNotFound。
3. Transition 只允许草稿到待审、待审到在售这两步；其余跃迁返回 ErrIllegalTransition 且不改变状态，归档只能走 Archive 入口，试图直接推进到归档同样拒绝。
4. BlockTransition 只做判定不落状态：允许时返回 Allowed 为真，不允许时返回 ErrIllegalTransition 并给出非空原因；未知 SKU 返回 ErrSKUNotFound。
5. Suspend 只对在售 SKU 生效并转停售，Resume 只对停售 SKU 生效并回到在售，编码保持不变；其他状态调用返回 ErrIllegalTransition。
6. SetArchiveInputs 接收未结订单数、有效渠道映射数与可售库存，三个输入都不得为负，否则返回 ErrInvalidInput；更新后 GetSKU 能读到最新值。
7. PrecheckArchive 一次汇总三项阻塞：未结订单、有效渠道映射、可售库存大于零；任一存在即 Blocked 为真，Blockers 必须完整列出全部命中项与数量，不得只报第一个，数量与阻塞类型一一对应。
8. Archive 只允许从停售态提交，其他状态返回 ErrIllegalTransition；前置检查有任一阻塞时返回 ErrArchiveBlocked，SKU 状态保持不变，补齐输入后重新提交按最新数据再检查一次。
9. 归档成功生成归档记录，带 SKU、编码、操作人、归档时刻与墓碑标记，SKU 转入归档；归档记录写清操作人便于追责，归档是终态，再推进、恢复或重复归档都返回 ErrIllegalTransition。
10. 归档后编码进入墓碑：ResolveCode 对墓碑返回 Found 为真、Tombstone 为真与原 SKU 标识；对在册编码返回 Found 为真、Tombstone 为假；未知编码返回 Found 为假且不报错。
11. 墓碑编码永久不可复用：任何新 SKU 申请同一编码都返回 ErrCodeTombstoned，也不能通过改状态或重新注册绕开。
12. ListArchived 按归档顺序返回记录副本，调用方修改返回值不得影响内部归档账；归档清单只包含已归档 SKU，在售与停售都不得混入。

硬约束分两类。其一是状态阶梯不可跳步：草稿只能进待审、待审只能进在售、在售与停售互转、只有停售能归档，归档不可逆，编码墓碑永久生效。其二是归档判定的完整与原子：三项前置全部满足才允许提交，阻塞项必须一次列全，任何一项不满足整单拒绝，不得先归档一部分再补检查。

交付时把每个归档单的三项前置、阻塞清单与编码解析结果摊成三列，历史订单回查编码时能直接看到墓碑指向，`go test ./...` 结果另附一页。
