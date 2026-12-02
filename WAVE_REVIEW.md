# 波次顺序与中止边界复核记录

复核日期：2026-12-03（Asia/Shanghai）

## 复核场景

测试批次固定四个成员，按风险等级分为三波：

- 波次 1：`a`（remove）、`b`（remove）
- 波次 2：`c`（limit）
- 波次 3：`d`（ban）

冻结时刻使用逻辑时间 `100`。复核时直接读取 `Snapshot()` 中的
`wave_state`、`confirmed_at` 与 `results`，并交叉核对读取入口返回值。

## 波次顺序与确认

| 波次 | 成员 | 确认时刻 | 执行结果 | 执行后波次状态 |
| --- | --- | --- | --- | --- |
| 1 | a、b | 不需要 | `{a 1 remove}`、`{b 1 remove}` | `executed` |
| 2 | c | 不需要 | `{c 2 limit}` | `executed` |
| 3 | d | `2026-12-03 01:16:13.221318700 CST`（`confirmed_at[3] = 1796231773221318700` UnixNano） | `{d 3 ban}` | `executed` |

复核结果：

- 在波次 1 执行前调用 `RunWave(3)` 返回 `ErrWaveOrder`，且结果集仍为空。
- 波次 1、2 直接执行；执行后批次状态为 `running`。
- 波次 3 未确认时调用 `RunWave(3)` 返回 `ErrWaveNotConfirmed`，不追加结果。
- `ConfirmWave(1)` 返回 `ErrInvalidBatch`；`ConfirmWave(3)` 重复调用保持幂等，只记录一次确认时刻。
- 确认后执行波次 3，结果按成员加入顺序追加为 `a、b、c、d`，每对象仅一条。

## 中止边界

另建批次 `mb-review-002`，仅执行波次 1 后中止，核对如下：

| 时点 | 批次状态 | 波次状态 | 处置结果 | 下一批清单 | 成员数 |
| --- | --- | --- | --- | --- | --- |
| 中止前 | `running` | 1=`executed`，2=`pending`，3=`pending` | `{a 1 remove}`、`{b 1 remove}` | 空 | 4 |
| 中止后 | `aborted` | 1=`executed`，2=`pending`，3=`pending` | `{a 1 remove}`、`{b 1 remove}` | `c、d` | 4 |

复核结果：

- 中止只把未执行的波次 2、3 成员移入下一批，冻结成员清单不变。
- 已执行波次 1 的两条结果保留，未执行波次没有新增结果。
- 中止后 `RunWave(2)`、`RollbackWave(1)`、`ConfirmWave(3)`、`ApplyItem` 均返回 `ErrBatchAborted`。
- 重复调用 `AbortBatch` 幂等，`NextBatchKeys()` 不会重复追加 `c`、`d`。
- 对中止前后快照执行 `Restore` 两次，成员、波次状态、确认信息、结果与下一批清单一致。

## 补充校验

- 波次 1 单独回退后仅移除波次 1 的结果，波次状态为 `rolledback`；后续波次仍按风险等级顺序推进。
- 同一对象重复 `ApplyItem` 只更新动作，不新增第二条结果；波次归属保持成员风险等级。
- 冻结后新对象只进入下一批，`MemberCount()` 保持不变。
- 并发调用 `ConfirmWave(3)` 与 `RunWave(3)` 由同一互斥临界区串行化：若执行先拿到状态则返回 `ErrWaveNotConfirmed`，确认后再次执行成功；若确认先拿到状态则本次执行成功。

结论：波次顺序、风险三的二次确认、低风险单独回退、中止保留已执行结果、冻结后下一批隔离与快照恢复均符合预期。
