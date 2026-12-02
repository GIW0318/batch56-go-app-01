# calendar_invite_reply_tally 复核记录

模块：`gsb/batch56-go-app-calendar-04`，包 `task`，核心类型 `CalendarInviteReplyTally`。

复核场景由 `cmd/reconcile/main.go` 用产品公开 API 复现，输出保存在
`artifacts/reconciliation_report.txt`；所有一致性断言通过（`ALL RECONCILIATION CHECKS PASSED`）。

## 活动一：周会 `weekly-sync-2026W49`（接受后又拒绝、身份转交、三种裁决）

`ListAttendees` 按参会人号排序，逐行当前状态与 `ExplainWinner` 胜出原因：

| 参会人 | 当前状态 | seq | at | stableKey | 胜出原因 |
| --- | --- | ---: | ---: | --- | --- |
| `u-chenjie`（陈杰） | `pending` | 0 | 0 | - | 待回复 |
| `u-lina`（李娜） | `accepted` | 1 | 1733000100 | `ln-accept` | 唯一回复 |
| `u-liuyang`（刘洋原身份） | `historical` | 1 | 1733000120 | `ly-old-accept` | 转交后原回复转历史 |
| `u-liuyang-colleague`（王珂） | `pending` | 0 | 0 | - | 转交目标，从待回复开始 |
| `u-sunli`（孙丽） | `tentative` | 3 | 1733000200 | `sun-ka` | `stable_key`（同 seq 同 at，`ka`<`kb`） |
| `u-zhangwei`（张伟） | `declined` | 2 | 1733000300 | `zw-decline` | `higher_seq`（seq2 盖掉 seq1 的接受） |
| `u-zhaoqiang`（赵强） | `accepted` | 3 | 1733000150 | `zq-key-a` | `earlier_at`（同 seq，at 150 早于 200） |
| `u-zhoumin`（周敏） | `accepted` | 5 | 1733000050 | `zm-high` | `higher_seq`（seq5 盖掉 seq3 的拒绝） |

汇总 `TallyResponses`：

```
接受=3 拒绝=1 暂定=1 待回复=2 已失效=0 转历史=1   合计=8 == ListAttendees 行数=8
```

- 接受 3：李娜、赵强（早时刻胜出）、周敏（高序号胜出）。
- 拒绝 1：张伟。投诉中的“先接受后拒绝、两个标记同亮、接受多算一个”已消除：张伟只有一条当前回复 `declined@seq2`，seq1 的接受成为落败记录。
- 转历史 1：刘洋旧身份；转交目标王珂为待回复，不计入前三类。

落败回复与覆盖关系（`ReplayResponses` 按登记先后，共 10 条记录）：

| 登记# | 记录 | 裁决 |
| --- | --- | --- |
| 1 | 张伟 accepted seq1 at…000 key `zw-accept` | 落败，被 #2 `declined seq2 key zw-decline` 以 `higher_seq` 盖掉 |
| 2 | 张伟 declined seq2 key `zw-decline` | 当前胜出 |
| 3 | 李娜 accepted `ln-accept` | 当前胜出 |
| 4 | 赵强 tentative seq3 at…200 key `zq-key-b` | 落败，被 #5 `accepted at…150 key zq-key-a` 以 `earlier_at` 盖掉 |
| 5 | 赵强 accepted `zq-key-a` | 当前胜出 |
| 6 | 孙丽 declined seq3 at…200 key `sun-kb` | 落败，被 #7 `tentative key sun-ka` 以 `stable_key` 盖掉 |
| 7 | 孙丽 tentative `sun-ka` | 当前胜出 |
| 8 | 周敏 accepted seq5 `zm-high` | 当前胜出 |
| 9 | 周敏 declined seq3 at…090 `zm-low` | 落败，被 #8 `accepted seq5 zm-high` 以 `higher_seq` 盖掉（原 seq/at 保留） |
| 10 | 刘洋 accepted `ly-old-accept` | 转交后转历史 |

## 活动二：`canceled-standup-2026W49`（取消后补发接受）

- 何军先 `declined seq1`，`CancelEvent` 后事件为 `cancelled`，其状态冻结为 `invalidated`。
- 补发 `accepted seq2 key hj-late-accept` 不报错，只登记为迟到记录：`Applied=false, Cause=late`；当前状态仍是 `invalidated`，汇总 `Invalidated=1`，接受/拒绝均为 0，事件未被拉回已确认。
- 重复取消返回 `ErrEventCancelled`。

## 活动三：`rebuilt-weekly-2026W49`（取消后同名重建）

- 取消后再次 `Invite` 同一事件号即重建为全新 active 台账：参会人回到 `pending seq0`，`ReplayResponses` 旧记录为 0，汇总只有 `Pending=1`；新回复正常计数，再次取消成功。

## 并发与终态

- 单一 `sync.Mutex` 保护全部事件/参会人/记录；序号与时刻裁决在同一临界区内完成，`Respond` 串行化同一参会人的并发登记，只有一个胜出，计数每人一次。
- `calendar_invite_reply_tally_verify_test.go` 覆盖：128 并发同人参选（唯一最高 seq 胜出、128 条记录坐标全保留）、64 并发同 seq/at 稳定键裁决（`k-000` 胜出）、24 人 ×16 并发（每人计一次、480 条记录）、重复邀请、转交后再邀请旧身份、取消后重建、取消后转交拒绝、`ErrNoReply`、落败坐标与原因。

## 验证命令与结果

```
go test ./... -count=1        # 全部包 ok：tests 包 15 个题面用例 + 根包 9 个复核用例，共 24 个 PASS
go test -race ./... -count=3  # 无数据竞争，全部 ok
go vet ./...                  # 无告警
gofmt -l .                    # 无输出
go run ./cmd/reconcile        # ALL RECONCILIATION CHECKS PASSED（退出码 0）
```

原始日志：`artifacts/go_test_output.txt`、`artifacts/go_test_final.txt`、
`artifacts/go_race_output.txt`、`artifacts/reconciliation_report.txt`。
