# batch56-go-app-moderation-06 / moderation_region_rules

模块路径：`gsb/batch56-go-app-moderation-06`
包名：`task`
实现文件：`moderation_region_rules.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-moderation-06` 导入实现）

## 题面

接口契约评审会上，同一段短视频被分发到三个地区，评审把三个规则包的命中结果投影在同一页：第一个命中的规则包给二级，另一个给四级，系统却按遍历顺序取了第一条；两个严重度相同的规则包因为优先级序号没写清，换一次登记顺序结论就跟着变。运营还追问：举报受理后规则包升级了，在办案件会不会被重判？内容新增一个分发地区，已经受理的案件要不要把新地区算进来？问题落在模块 gsb/batch56-go-app-moderation-06 的 moderation_region_rules.go，包名 task，类型 ModerationRegionRules。

公开入口：
NewModerationRegionRules() *ModerationRegionRules
RegisterRulePack(pack RulePack) error
RetireRulePack(packID string, version int) error
RegisterContent(contentID string, regions []string) error
MatchRegions(regions []string) []RulePack
PinRules(reportID, contentID string) ([]PinnedRule, error)
Arbitrate(packs []RulePack) (Verdict, error)
Decide(reportID string) (Verdict, error)
ChangeRegions(contentID string, regions []string) error
CaseRules(reportID string) []PinnedRule
Precedence(a, b RulePack) int
Snapshot() ([]byte, error)
Restore(data []byte) error

要修好的行为：
1. 规则包按标识与版本登记，地区列表不能为空、严重度取一到五、优先级为非负序号、版本为正；同一标识同一版本重复登记返回 ErrRulePackExists，非法字段返回 ErrInvalidRulePack。
2. 同一规则包可以登记多个版本，匹配时每个包只取未下架的最高版本，下架版本不再参与新举报的匹配。
3. 内容登记分发地区，重复登记返回 ErrContentExists，未知内容返回 ErrContentNotFound；改地区只改内容本身，不回溯案件。
4. 匹配按地区去重合并：一个包只要命中任一地区就进入候选，同一包不重复出现，结果按包标识稳定排序。
5. 裁决取最严档位而不是最先匹配，严重度数值越大越严，返回选中包的标识、版本与档位。
6. 严重度相同时比较优先级序号，序号小者优先；再相同时比较版本号，版本大者优先；仍相同时按包标识字典序，保证同版复制也有稳定结论；Precedence 用同一顺序比较，返回正数表示前者优先、负数表示后者优先。
7. 举报受理时把当时匹配到的规则包版本钉住，案件后续裁决只读钉住的版本，受理后规则包再升级不影响在办案件。
8. 规则包下架只影响此后受理的举报，已经受理的案件仍按钉住的版本裁决，不因下架改判。
9. 内容改分发地区只影响此后受理的举报；已经受理但未结案的案件不纳入新增地区，也不重新钉版本。
10. 案件裁决只能做一次，重复裁决返回 ErrReportDecided；没有钉住任何规则包时返回 ErrNoRulePacks，未知举报返回 ErrReportNotFound。
11. 匹配、定序与裁决在同一提交点完成，快照恢复后钉住的规则版本与案件结论保持不变。
12. 规则包版本号只增不减，登记低版本不会顶掉已登记的高版本，匹配始终以最高未下架版本为准。

硬约束：同一举报并发裁决只成功一次，匹配、定序与写入必须在同一提交点完成，不得出现半套候选或两次结论；受理时钉住的版本是只读快照，规则包更新与下架都不能穿透到在办案件；快照恢复后案件、钉住版本与结论三者必须一致。

最后给出匹配、定序与钉版本三段各自的可核对输出，并说明下架与改地区为何不影响在办案件；规则包数据只经公开入口登记，不写死任何地区结论。

## 运行方式

```bash
go test ./...
```

也可在包目录执行 `go build ./...`、`go vet ./...`、`gofmt -l .` 做静态核对。
