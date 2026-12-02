# batch56-go-app-moderation-07 / moderation_evidence_bundle

模块路径：`gsb/batch56-go-app-moderation-07`
包名：`task`
实现文件：`moderation_evidence_bundle.go`
用例目录：`tests/`（`package task`，经 `gsb/batch56-go-app-moderation-07` 导入实现）

## 题面

案卷抽查到了第三轮，复核同事发现同一个治理案件的证据包前后对不上：第一版封存后，运营又往里补了两张截图，补完原包内容直接变了，摘要却还是旧的；另一宗案件里，摘要和索引对不上，系统悄悄按索引重建，篡改痕迹消失；还有一宗证据缺失的申诉案，复审照样给出了与原来相同的结论，缺口一栏空着。问题落在模块 gsb/batch56-go-app-moderation-07 的 moderation_evidence_bundle.go，包名 task，类型 ModerationEvidenceBundle。请把证据包做成可封存、只追加、缺口可见的版本链，公开签名保持不变：

NewModerationEvidenceBundle() *ModerationEvidenceBundle
BuildBundle(caseID, bundleID string, items []EvidenceItem) (EvidenceBundle, error)
SealBundle(bundleID string) (EvidenceBundle, error)
AppendEvidence(bundleID string, items []EvidenceItem) (EvidenceBundle, error)
VerifyDigest(bundleID, indexDigest string) (EvidenceBundle, error)
MarkGap(bundleID, itemID, reason string) error
ReviewWithGaps(bundleID, conclusion string) (ReviewResult, error)
BundleState(bundleID string) (EvidenceBundle, error)
BundleAt(bundleID string, version int) (EvidenceBundle, bool)
Bundles(caseID string) []EvidenceBundle

需要修好的行为：
1. 建包校验案件号、包号与证据条目都非空，条目号在包内唯一，证据类型只接受举报内容、内容快照、审核记录、申诉材料；同一包号不得重复建包。
2. 封存时计算整包摘要，版本从一计，状态为已封存；封存后的包体只读，再次封存、改写条目或删除条目都拒绝。
3. 新证据只能追加为新版本，新版本引用它所基于的旧包版本，条目在旧包基础上累加，不得覆盖旧版本；版本号连续递增。
4. 追加时条目号不得与任一旧版本或本次追加的其它条目重复；空条目与未知类型拒绝。
5. 摘要校验把包内摘要与索引摘要比对，一致才通过；不一致时案件标记为异常并返回摘要不符，不得静默按索引重建或修复包体。
6. 缺口标注只对已封存版本生效，条目必须存在于当前版本，原因非空；同一版本同一条目重复标注拒绝。
7. 复审返回结论与可信度：没有缺口时可信度取高并保留传入结论；存在缺口时结论固定为证据不足、可信度降为低，并原样列出缺口清单。
8. 已封存版本的条目与版本号不因后续追加而变化；追加只产生新版本，旧版本仍可按版本号单独读取。
9. 案件下的包列表只列已封存版本，按版本号升序；未封存的构建中包不出现在列表里。
10. 旧包被新版本引用后，旧包摘要保持封存当时的值，不随新版本的索引重建而改变。
11. 缺口条目在后续版本被补齐后，早先基于缺口作出的低可信度复审结论不自动升级，仍按原记录保留。
12. 摘要不一致转异常后，已经基于旧包作出的裁决继续生效，异常只阻止继续追加与复审，不追溯撤销既有结论。

硬性约束：封存后包体只读，新证据只能追加新版本；新版本必须引用所基于的旧包版本；摘要与索引不一致时案件转异常，不得静默修复；缺证据复审必须显式列出缺口并降级可信度，不得用缺口外推原结论；追加与摘要校验要么全成要么全不成。

验收要求：go test ./... 的十五条用例全部通过，测试文件不得改动、不得跳过；自行验证同一包并发追加只产生一个连续版本、快照恢复后版本链与摘要一致。另附一页版本链与异常态说明，交代缺口清单的复审口径；签名与模块路径维持现状。

## 运行方式

在模块目录执行：

```
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1 -v
```
