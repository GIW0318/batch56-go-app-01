# 三类资质处置说明（OnboardingSubjectSuccession）

模块：`gsb/batch56-go-app-onboarding-04` ｜ 实现：`onboarding_subject_succession.go` ｜ 验收：`go test ./... -count=1`（15 条用例）

本说明对应法务问询单的三类资质，并固化“单点切换、自然键唯一、在途改绑不丢结论、撤销不回退核验版本、快照一致”五条硬约束。

## 一、三类资质处置矩阵

| 归类常量 | 业务定性 | 提交前要求 | 生效门槛 | 版本处理（`InheritItem`） | 档案与归属 | 引用它的在途申请 | 撤销（`AbortChange`）后 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `QualClassInherit = "inherit"`<br>随主体存续直接继承 | 资质与主体同一，更名不改变资质实质 | 必须在变更单上归类，缺一张即 `ErrClassificationIncomplete`，提交被拒且停留 `draft` | 无需核验 | 原版本平移：`OldVersion == NewVersion`，状态 `inherited` | 资质记录随旧主体转到新主体，状态仍 `active`；同自然键档案在同一步由旧主体失效、新主体生效 | 改绑到新主体；引用继承类且 `QualVersion` 未变的申请保留原审核结论，`NeedsReverify=false`，不重复审核 | 撤销发生在生效前，转移未发生；资质与有效档案仍在旧主体，版本不变 |
| `QualClassReverify = "reverify"`<br>须由新主体重新核验 | 更名后须由新主体重新核验/换发 | 必须归类 | 该类下每张资质都要 `VerifyInherited` 通过；任一未过，`TakeEffect` 返回 `ErrVerificationPending` 并把变更单置 `hung`；挂起期旧主体仍只读，补齐核验后可再次生效 | 核验时版本先 +1 并持久化；生效条目 `NewVersion = OldVersion + 1`，状态 `reverified` | 以核验后的新版本转到新主体，状态 `active` | 改绑后一律 `NeedsReverify=true`（需重新核验），但原 `Conclusion` 与原 `QualVersion` 原样保留、可查 | **已核验产生的新版本保留在旧主体资质上，不回退旧版本**；旧主体恢复的只是写入权限 |
| `QualClassNonInherit = "noninherit"`<br>不可继承必须作废 | 资质专属于旧主体，不能随更名存续 | 必须归类 | 无需核验 | 不产生新版本：`NewVersion=0`，状态 `voided` | 资质留在旧主体并置 `voided`，**不转移**；旧主体自然键档案随单点切换失效，新主体同键档案生效 | 改绑后 `NeedsReverify=true`；历史审核结论仍按原资质版本保留，不因作废删除或改写（规则 9） | 作废只在生效切换时执行；生效前撤销则资质保持 `active`、不作废 |

## 二、变更单状态机与写权限

- `draft`：`DraftChange` 建单（旧主体须已有有效档案；新主体不得已持有效档案，否则 `ErrTargetActive`），可逐张 `ClassifyQualification`（类别非法 → `ErrInvalidClass`；重复归类 → `ErrAlreadyClassified`）。
- `pending`：`SubmitChange` 校验旧主体名下**每一张**资质均已归类后进入；此刻旧主体立即冻结只读（`CanWrite(from)=false`），新主体生效前不可写（`CanWrite(to)=false`）；冻结期双方均不能 `AddSubjectFile`，自然键一经登记不可改名（无改名入口）。
- `hung`：核验未齐时 `TakeEffect` 拒绝并转入；旧主体继续只读，不能借挂起恢复写入；`VerifyInherited` 可在 `pending/hung` 继续补验，全部通过后 `TakeEffect` 成功。
- `effective`：`TakeEffect(at)` 在同一把锁、同一步内完成三件事——① 按三类规则迁移/版本+1/作废资质；② 旧自然键档案 `Valid=false` 与新主体同键档案 `Valid=true` 同时落账；③ 按序改绑在途申请并返回改绑数。此后旧主体永久只读，新主体可写。
- `aborted`：`AbortChange` 仅允许 `draft/pending/hung → aborted`；旧主体恢复可写、新主体回到未承接（`CanWrite(to)=false`），`ValidSubjects(自然键)` 仍只有旧主体；不触碰资质版本。已 `effective` 的单点切换不可由本接口撤销。

## 三、自然键单点切换（杜绝两条有效档案）

- 不变量：同一 `naturalKey` 在任意观测时刻至多一张 `Valid=true` 的主体档案；`ValidSubjects(key)` 在提交前为 `[旧主体]`、生效后为 `[新主体]`。
- 切换在单次 `TakeEffect` 临界区内顺序完成“旧档失效 → 新档生效”，中间不返回、不释放锁，窗口期不可能被其他调用观测到两张有效档案；重复以同键 `AddSubjectFile` 会得到 `ErrNaturalKeyTaken`。
- 每个主体只登记一张档案：同一 `subjectID` 重复登记（即使换键）返回 `ErrSubjectExists`；空白主体返回 `ErrInvalidSubject`。

## 四、在途申请改绑规则

- 排序：按 `SubmittedAt` 升序；提交时刻相同按申请编号 `ID` 升序裁决，与 Map 遍历/调用顺序无关；`ApplicationsOf(subject)` 同样按 `(SubmittedAt, ID)` 返回。
- 移动语义：申请记录的 `SubjectID` 由旧主体整体改挂新主体（非复制），`ApplicationsOf(旧主体)` 清空，同一申请不会同时挂两个主体。
- 结论保留：`Conclusion`、`QualVersion`（申请提交时的资质版本快照）不改写；仅按引用资质类别刷新 `NeedsReverify`：继承且版本未变 → `false`；重新核验类 / 不可继承类 → `true`。
- 幂等：`TakeEffect` 内置改绑与独立的 `RebindPending(changeID)` 共用同一逻辑；只处理仍挂旧主体的申请，重复触发返回 `0`，不重复处理、不产生重复绑定。

## 五、快照与恢复

- `Snapshot()` 导出全部主体档案（含 `Valid` 标志）、资质（归属/版本/状态）、申请（绑定/版本/结论/重验标记）、变更单（状态、分类行、核验标记、基线版本、生效条目、生效时刻），带 `kind` 与 `format_version`。
- `Restore(data)` 全量替换账册并校验快照标识；非法 JSON 或标识不符返回 `ErrBadSnapshot`。往返后变更状态、档案归属、资质版本、申请绑定与快照前一致；恢复为 `effective` 的单子再调 `RebindPending` 为 no-op，不会产生第二张有效档案，也不会重复审核。

## 六、交付验证

```bash
go build ./...
go vet ./...
go test ./... -count=1
```

预期根包 `gsb/batch56-go-app-onboarding-04` 构建/vet 通过，`tests` 包 15 条用例全部 `PASS`（测试文件保持原样、未跳过任何用例）；另已用 `-race` 与 `-count=3` 重复运行验证无数据竞争、无顺序抖动。
