# 缺陷补件轮次：评审范围与轮次回退口径

模块 `gsb/batch56-go-app-onboarding-03`，实现文件 `onboarding_deficiency_rounds.go`。

## 补件评审的范围

- 评审只作用于该补件 `Items` 中、评审时仍未关闭（`open`）的条目；已锁定条目视为不在补件条目内，对它下结论整次拒绝（`ErrItemNotInSupplement`），不做部分生效。
- 决策为空（`ErrNoDecisions`）、同一条目重复下结论（`ErrDuplicateDecision`）同样整次拒绝；全部校验通过后才逐条落结论。
- 接受的条目立即锁定并记录关闭轮次（`ClosedRound = 补件所在轮次`），未接受及未下结论的条目保持未关闭；`ReviewResult` 的 `Accepted`/`Open`/`Locked` 均按条目号升序，`Open`/`Locked` 反映全案当前状态。
- 评审后全部条目关闭则案件回到 `reviewing`，否则回到 `rejected`；轮次随之结束，可开下一轮。
- 同一轮内同一缺陷项出现多份补件版本时，以**最新提交**为唯一重审对象：旧补件仍覆盖未关闭条目时评审整次拒绝（`ErrInvalidSupplement`），不会两份都算通过。
- 补件只能在其所属轮次仍打开时评审；跨轮或轮次已结束的补件评审报 `ErrRoundNotOpen`。

## 截止与延长的口径

- 截止时刻为**闭区间**：提交时刻等于截止时刻算本轮有效，严格大于截止才算逾期（`ErrDeadlinePassed`）；逾期提交不消耗轮次、不改变状态，当前轮次可继续提交。
- 延长后的截止必须严格晚于当前截止（落在原截止同一秒视为未延长，报 `ErrInvalidDeadline`）；每轮只延长一次（`ErrDeadlineAlreadyExtended`），延长不重置、不影响已用轮次，二者相互独立。

## 轮次回退（AmendItem）后的状态

- 仅允许改动已锁定条目（未知条目 `ErrItemNotFound`，未锁定条目 `ErrItemNotLocked`）；改动本身校验空材料类型、非正证据版本（`ErrInvalidDeficiency`）。
- 回退是整案级的：已用轮次清零、全部缺陷项重新打开、`ClosedRound` 全部清零、延长记录复位，案件回到 `rejected`，下一次 `OpenRound` 从第一轮重新开始。
- 条目**不重新编号**，条目号、材料类型与证据版本保持原标识（被改条目更新为新版本）；旧的接受/锁定结论随重开**作废**，不保留任何豁免，所有条目都重新进入补件与评审范围。
- 回退前提交的补件记录保留在快照中作为历史，但全部作废，评审它们报 `ErrInvalidSupplement`。

## 终审关闭与快照

- `CloseFinal` 仅在：轮次用尽且当前无打开的轮次、或截止已过、或全部条目已关闭（至少存在一条缺陷）时允许；关闭单向不可逆，之后提交补件、重新驳回、开启轮次、变更条目与再次关闭均报 `ErrCaseClosed`。
- `Snapshot` 深拷贝轮次、截止、延长轮次、缺陷状态与补件记录；`Restore` 先整体校验（`ErrBadSnapshot`），校验失败不触碰原案状态。
