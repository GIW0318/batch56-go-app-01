# batch56-go-app-moderation-02

## 题面

季审抽到一位作者，处置记录像台阶一样从零跳到三档，中间没有一次冷却，复核人翻遍窗口计数也对不上；另一边，运营手工加了一档，第二天系统又自动加一档，把作者直接推到顶格。运营坚持自己只点过一次加档，系统却把冷却前的自动升级也算进了同一笔审批。申诉组还发现，同一条处置在冷却期内被执行了两次，作者的历史案件被按创建时间而不是生效时间归档。请在模块 `gsb/batch56-go-app-moderation-02` 的文件 `moderation_enforcement_ladder.go` 里补齐包 `task` 的核心类型 `ModerationEnforcementLadder`，让处置档位随作者历史案件有序升降。

关键方法签名：

NewModerationEnforcementLadder(cfg LadderConfig) (*ModerationEnforcementLadder, error)
RegisterCase(c ModerationCase) error
EffectiveAt(caseID string, at time.Time) (LevelChange, error)
CurrentLevel(authorID string) int
Escalate(authorID string, at time.Time) (LevelChange, error)
CooldownUntil(authorID string) (time.Time, bool)
ManualAdjust(authorID string, delta int, approver string, at time.Time) (LevelChange, error)
EvaluateDowngrade(authorID string, at time.Time) (LevelChange, error)
WindowCounts(authorID string, at time.Time) (int, error)
Levels(authorID string) []LevelChange
Adjustments(authorID string) []ManualAdjustment

需要落地的行为：

1. 配置要求窗口为正、升级门槛为正、冷却非负、最高档大于零；不合法返回 ErrInvalidConfig，档位从零开始。
2. 登记案件要求标识、作者、创建时刻与生效时刻齐全；重复标识返回 ErrInvalidCase，未生效案件不进入任何计数。
3. 滚动窗口以当前案件的生效时刻为锚点向前推一个窗口长度，只统计已生效案件，创建时刻不参与归属。
4. 窗口内生效案件数达到门槛时升一档并记录冷却截止时刻；达到最高档后不再升级。
5. 升级后进入固定冷却，冷却内新案按当前档位执行，档位与冷却截止时刻都不变。
6. 冷却结束后新案可再次触发升级，每次只升一档，不因积压案件一次跳两档；升级判定在同一窗口内只落一次，后续案件只累计计数。
7. 降档要求连续两个完整窗口没有新增生效案件，且一次只降一档；任一窗口出现生效案件则重新计数。
8. 人工加档一次最多一档，必须带审批人；超过一档返回 ErrManualStepTooLarge，缺审批人返回 ErrApproverRequired，审批人写入调档记录。
9. 人工减档不改变窗口计数，档位最低为零；减档后窗口内案件仍参与后续升级判定，人工减档只改变当前档位，不重置冷却。
10. 冷却结束与窗口边界同刻时，新案按升级后的档位执行，不回到升级前的计数口径。
11. 人工加档后紧接自然升级允许继续升一档，但一次判定只升一档，不叠加跨档。
12. 同一作者两个案件在同一天生效时，各自计一次窗口案件，不合并为一条；档位变更与冷却记录同点提交，快照恢复后计数与档位一致。

硬约束：滚动窗口以当前案件生效时刻为锚点向前推，只计已生效案件；升级后固定冷却，冷却内不升级；降档需连续两个完整窗口无新增生效案件且一次一档；人工加档最多一档并记录审批人，人工减档不改计数。同一作者的登记、生效与调档串行处理，并发生效不能把同一条案件计两次；同一窗口内的案件按生效时刻归档，不按登记顺序改写历史。

交付源码、一张窗口计数与档位变化的对照表，以及一次人工加档被拒的审批记录。

## 运行方式

```bash
cd batch56-go-app-moderation-02
go test ./...
```

模块路径为 `gsb/batch56-go-app-moderation-02`，包名为 `task`，实现文件为 `moderation_enforcement_ladder.go`。
