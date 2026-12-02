# batch56-go-app-moderation-04

## 题面

客服回访单上列着同一条被推翻的处置：原处置压了可见性、功能权限和曝光配额三项，还发过一条对外通知；回补小组按清单逐项重放，曝光配额被发了两次，已经被下一次处置覆盖的功能权限又被重新打开，作者当天收到两条重复通知，二次投诉直接升级。复盘还发现，同一项副作用被两张恢复单同时引用，两边各回补了一次；另一张恢复单拖过了时效窗才执行，过期项仍然自动补发。运营把原处置、后续处置和恢复单按时间线排开，才发现回补顺序、引用归属和时效判定各按一套口径，谁也说不清哪一项该补、哪一项该停。问题落在模块 gsb/batch56-go-app-moderation-04 的 moderation_side_effect_restore.go，类型 ModerationSideEffectRestore，需要把恢复单的引用关系、逐项回补与时效窗重新定清。

接口：NewModerationSideEffectRestore() *ModerationSideEffectRestore；DefineEffect(effectID, kind string, appliedAt int64) error；RecordDisposition(dispositionID string, at int64, effectIDs []string) error；OpenRestoration(restorationID, dispositionID string, at int64) error；RestoreItem(restorationID, effectID string) (string, error)；MarkResidual(restorationID, effectID string) error；Expire(restorationID string, now int64) (int, error)；AssignManual(restorationID, effectID string) error；Restore([]byte) error。

1. 恢复单必须以原处置单为根，不得新建处置；同一处置单只能开一张恢复单，恢复单引用原单编号与开单时刻。
2. 恢复单开启时列出原处置的全部副作用项与当前状态；回补时效窗从原处置时刻起算 72 小时，不按恢复单开启时刻顺延。
3. 只有仍处于已施加状态、且未被后续处置覆盖的副作用项才回补；已覆盖项跳过并标记跳过，不执行任何回补动作。
4. 不可逆项指已经发出的对外通知，只登记残留，不重发、不重建通知记录；残留清单单独可查。
5. 逐项回补，已回补项再次回补被拒绝，不得重复发放曝光配额或重复开通功能权限；同一项只回补一次。
6. 时效窗过期后，未完成的副作用项转人工处理，不再自动执行回补；过期项只能由人工指派继续处理。
7. 人工指派只能针对已过期项，未过期项不得直接转人工；已回补或已登记残留的项也不能再转人工。
8. 同一副作用项只能被一张恢复单引用；第二张恢复单引用已被引用的项时，整张恢复单拒绝开启，不做部分准入。
9. 回补执行中被新的处置覆盖时，已经回补的部分不回撤，未执行的部分按已覆盖跳过；覆盖状态以最新处置为准。
10. 时效窗过期后即使人工放行，不可逆项仍只登记残留，不做补偿性登记，也不补发通知。
11. 恢复单状态只有待恢复、部分完成、全部完成和转人工四种；状态推进只向前，不回退到待恢复。
12. 快照往返后残留清单、各项状态与恢复单状态一致，恢复后重复回补仍被拒绝。

硬约束：恢复单引用原处置，不新建处置；逐项判定是否仍已施加且未被覆盖；不可逆项只登记残留，不重发；时效窗单向，过期转人工且不再自动执行；同一项只回补一次，快照恢复后残留清单一致。

最后以模块根目录的 go test ./... 为准，15 条用例需全部通过，测试与断言不改不跳；另用一页讲清覆盖判定与不可逆项的处理口径。

## 运行

模块路径 `gsb/batch56-go-app-moderation-04`，包名 `task`。在模块根目录执行：

```bash
go build ./...
go vet ./...
go test ./... -count=1
```

测试文件位于 `tests/test_moderation_side_effect_restore_test.go`。
