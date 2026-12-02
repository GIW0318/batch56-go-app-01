# 加签状态与决定归属说明

## 状态转换

| 对象 | 操作 | 操作前 | 操作后 |
| --- | --- | --- | --- |
| 原审批节点 | 前加签 | `pending` | `waiting` |
| 前加签节点 | 完成 | `pending` | `completed`，父节点无其他在途前加签时恢复 `pending` |
| 前加签节点 | 取消 | `pending` | `cancelled`，父节点无其他在途前加签时恢复 `pending` |
| 原审批节点 | 前加签链全部完成/取消 | `waiting` | `pending`，可重新提交审批 |
| 原审批节点 | 审批通过 | `pending` | `completed` |
| 原审批节点 | 后加签 | `pending` 或 `waiting` | 状态不变 |
| 后加签节点 | 完成 | `pending` | `completed` |
| 后加签节点 | 取消 | `pending` | `cancelled` |

前加签只允许挂在原节点或另一个前加签节点下。后加签只允许挂在原节点下，后加签节点不能继续派生前加签或后加签。等待中的节点不进入待办列表；前加签完成后不需要人工点“恢复”，父节点会自动回到 `pending`。

同一“原节点 + 位置 + 加签人”视为同一签名：重复请求返回已有节点，不新建节点，也不重复计入深度。前加签深度按当前仍处于 `pending` 或 `waiting` 的前加签链计算；节点完成或取消后立即从深度中移除。超过构造器给出的 `maxBeforeDepth` 时返回 `ErrDepthExceeded`，且不写入节点、不改变父节点状态。

## 决定归属

加签节点完成时生成一条 `RoleSigner` 决定，责任人取加签节点的 `SignerID`。原节点审批通过时生成一条 `RoleApprover` 决定，责任人取登记时的原审批人。两类决定使用不同决定号独立追加，不共享或覆盖同一记录；`ExplainOwner` 按决定号返回固定的责任人、角色和节点号。

## 验收时间线示例

付款单 `pay-1` 的原审批人为 `alice`，前加签深度上限为 2：

| 步骤 | 节点 | 状态 | 当前深度 | 决定责任人 |
| --- | --- | --- | --- | --- |
| 登记并前加签 `carol` | `addsign-1` / `orig` | `pending` / `waiting` | 1 | — |
| 在 `addsign-1` 前嵌套 `dave` | `addsign-2` / `addsign-1` | `pending` / `waiting` | 2 | — |
| 尝试再嵌套 `erin` | 无新节点 | 拒绝 `ErrDepthExceeded` | 2 | — |
| 完成 `dave` | `addsign-2` / `addsign-1` | `completed` / `pending` | 1 | `dave`（signer） |
| 完成 `carol` | `addsign-1` / `orig` | `completed` / `pending` | 0 | `carol`（signer） |
| 后加签 `frank` | `addsign-3` / `orig` | `pending` / `pending` | 0 | — |
| 完成 `frank` | `addsign-3` | `completed` | 0 | `frank`（signer） |
| 审批原节点 | `orig` | `completed` | 0 | `alice`（approver） |

在上述深度超限时，待办只有 `addsign-2`（`dave`，深度 2），不存在第三条超限半节点。全部完成后待办为空，决定记录依次为 `dave`、`carol`、`frank`、`alice`。
