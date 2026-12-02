# 问卷匿名盐环 `survey_anonymity_salt` 合规复核与轮换导出对齐记录

- 模块：`gsb/batch56-go-app-survey-06`（包名 `task`，Go 1.23，仅依赖标准库）
- 实现文件：`survey_anonymity_salt.go`（全量落地，替换原 `errNotImplemented` 桩；核心类型 `SurveyAnonymitySaltRing`）
- 给定用例：`tests/test_survey_anonymity_salt_test.go`（15 条，**未改动**；相对基线提交 `aab336e` 执行 `git diff -- tests/` 为空）
- 补充自查：`survey_anonymity_salt_selfcheck_test.go`（6 条，覆盖分桶长度边界、碰撞登记、解释/轮换口径、重复原记录、零身份导出四字段、混合并发）
- 本机留痕：`test_output.txt`（21/21 PASS、`go test -race` 无 DATA RACE、`-count=5` 稳定、`gofmt -l .` 无输出、`go vet`/`go build` 干净）；`replay_verification_output.txt`（独立回放 37 项断言全部 OK，普通运行与 `go run -race` 各一次）
- 复核时间：2026-12-03（Asia/Shanghai），工具链 `go version go1.23.4 linux/amd64`

## 一、现场问题 → 根因 → 落地口径

| 现场异常 | 根因 | 本次实现口径 |
| --- | --- | --- |
| 匿名导出表能按提交时间、手机号后四位、地区拼回具体的人 | 导出/流水夹带了可关联字段（时间、联系方式后缀、地区），且分桶若用固定盐则跨表可关联 | 环内**不保存受访者引用、不记录时间/地区**（`Submission`/`AnonymizedRow` 均无时间与身份字段）；引用只在 `SubmitAnonymous` 调用栈内参与一次摘要；导出只有 `Seq/Version/Bucket/Answers` 四字段且答卷返回副本；`PurgeIdentity` 把调用方身份缓冲就地清零 |
| 当事人问“明明匿名，运营为什么能说出我填过哪一版” | 存在 `分桶 → 受访者` 的反查映射，或身份被落库/进错误信息/日志 | 全部持久化类型无受访者字段；`bucketToSeq` 只做桶→序号；没有任何反查 API；`ExplainBucket` 只回版本/分桶/代际/盐状态；错误文本只含分桶与记录 ID；实现内无任何日志调用 |
| 改版后同一批受访者被当成新样本重计，两版名单被并到一起 | 版本标识未进入分桶域、跨版本共用盐/映射，导致跨版可比较、可串判重 | 每个版本发布即生成独立的 256-bit 随机首盐，版本名与域分隔串进入摘要；跨版本同引用分桶必不同；v1 的提交不会在 v2 判重；导出、计数、碰撞台账全部按版本隔离；`ListSaltVersions` 按发布序返回 |
| 分桶碰撞把不同受访者误判为重复 | 截断摘要空间有限（最短 8 个十六进制字符=32 bit） | 去重仍严格按桶在锁内原子完成；碰撞不补录身份，而是 `RegisterCollision(version,bucket,note)` 单独登记说明文本；对外解释只引用碰撞记录与分桶 |

## 二、核心机制与唯一口径

### 1. 分桶构造（行为 3、7）

```
bucket = version + "/" + hex( SHA-256( domain ‖ 0x00 ‖ version ‖ 0x00 ‖ salt[32] ‖ 0x00 ‖ respondent ) )[:BucketHexLen]
```

- `BucketHexLen` 严格限定 8–32 个十六进制字符；`0/7/33/负数` 一律 `NewSaltRing` 返回 `ErrInvalidRingOptions`。
- 盐由 `crypto/rand` 生成 32 字节，保存在私有 `saltGeneration.material`，**不随 `SaltVersion`/`BucketExplanation`/导出暴露**；每发布版本第一代盐、每次轮换新一代盐。
- 同一版本同一代盐内引用 → 确定性同分桶（测试断言两次 `DeriveBucket` 相等、长度恰为 `len(version)+1+BucketHexLen`）；版本名、域分隔与代盐全部入摘要，跨版本/跨代际桶不可比较，且不存在桶→引用的反查路径。

### 2. 串行临界区与去重（行为 5、6、11）

- 环内一把 `sync.Mutex` 覆盖所有读-判-写路径；`SubmitAnonymous` 的“派生桶 → 查 `bucketToSeq` → 插入流水/映射/序号”在同一临界区完成；`RegisterCollision` 与受理共用同一把锁串行。
- 桶命中：返回**原记录的副本**（含原 `ID/Seq/Bucket/Answers`）并返回包装了 `ErrDuplicateBucket` 的错误（`errors.Is` 成立）；答卷不覆盖、`nextSeq` 不增、计数不变。
- 桶未命中：序号按版本从 1 递增，记录 ID 形如 `<version>/sub-000001`；导出按追加序（即受理序号升序）返回。
- 并发同一引用：8/12/16 worker 压测均只有 1 条成功、其余全部 `ErrDuplicateBucket`，`SubmissionCount == len(ExportAnonymized)`，`-race` 干净。

### 3. 身份卫生（硬约束一）

- 受访者字符串仅在 `deriveBucketLocked` 中以 `[]byte` 形式被哈希读取，不写入任何结构体、不进入错误字符串、不写日志；方法返回的 `Submission` 序列化结果不含引用（给定用例 `TestSubmitAnonymousStoresOnlyBucket` 直接断言）。
- `PurgeIdentity(buf)` 对传入缓冲逐字节置 0；`nil` 与长度 0 的缓冲返回 `ErrEmptyIdentityBuffer`。
- `ExportAnonymized`、`SubmitAnonymous` 返回的 `Answers` 均为深拷贝 map；`Collisions` 返回切片副本；调用方改写返回值不影响已存记录（给定用例与回放阶段 H 双重验证）。

### 4. 第 8 条：盐代轮换的唯一口径（说明要求）

- `RotateSalt(version)` 在**同一个互斥临界区**内原子完成：旧代盐状态置 `retired` → `Rotations++` → `Generation++` → 生成新随机盐并置新代 `active`，然后返回该版本的 `SaltVersion` 快照。
- 由于受理与轮换共用同一把锁，**不存在“轮换进行中”的可观测中间态**。唯一口径：
  > 一次提交使用哪一代盐，取决于它的受理临界区获得锁时该版本的当前生效代：先于轮换获锁的提交用旧代盐、落旧代桶；轮换释放锁之后的提交用新代盐、落新代桶。两种顺序都完整、互斥、可复现。
- 每次提交只做一次锁内 check-then-insert，桶存在即拒绝，因此**同一提交不可能被受理两次**；轮换本身绝不改写或重算任何已受理记录的桶与导出。
- 去重键是“版本 + 当前生效代盐”派生出的分桶；已受理行永久保留其落库代的桶。轮换后 `DeriveBucket/ExplainBucket` 对同一引用返回 `Generation=2/State=active` 与不同的新桶；环内不保存引用，因而不做跨代身份关联——这正是盐轮换切断代际可关联性的口径，也满足“不得用重新加盐覆盖旧记录或补录身份替代”的硬约束。
- 实测证据：轮换返回 `Generation=2, Rotations=1, State=active`；轮换前后导出 `reflect.DeepEqual` 为真、JSON 逐字节相同（见第四节）；轮换后新受访者以 seq=4 落新代桶而前 3 行不变；连续第二次轮换到 `Generation=3/Rotations=2` 后导出仍不变（自查 `TestSelfCheckExplainAndRotationPolicy`）。

### 5. 第 10 条：碰撞登记口径

- `RegisterCollision(version, bucket, note)`：版本未知 → `ErrUnknownVersion`；`bucket` 或 `note` 为空 → `ErrInvalidCollision`；登记号 `ID=<version>/col-00000N`、`Seq` 为版本内碰撞序号；记录只含 `ID/Version/Bucket/Note/Seq`，**没有任何受访者字段，也不接受引用参数**。
- `Collisions(version)` 按登记序返回副本，未知版本同样 `ErrUnknownVersion`。
- 对外解释面（`ExplainBucket`）与碰撞台账都只引用分桶和碰撞记录；运营可据台账处理误判，但代码路径上无法借登记表反查个人，也没有“按人补录/解封”的入口。

## 三、复核：`audit-v1` 受理流水与导出表逐行对齐（本次实跑）

回放程序：`/home/cat/tmp/survey06-replay`（独立 module，`replace` 到本模块；37 项断言见 `replay_verification_output.txt`）。场景取 `RingOptions{BucketHexLen:12}`（与现场附表同为 12 位十六进制），发布 `audit-v1`，三条答卷与预置现场记录 `artifacts/audit-export-before.json` 同题面。下表桶值取自本次规范运行写出的 `artifacts/replay-audit-export-before.json`（盐为进程内 `crypto/rand`，故每次运行桶值不同；稳定性、长度、前缀、跨版不等性质由测试保证；给定测试使用 16 位长度）。

| 序号 Seq | 受理流水记录 ID | 版本 | 导出分桶 Bucket | 导出答卷 Answers | 引用是否落库/进导出 |
| --- | --- | --- | --- | --- | --- |
| 1 | `audit-v1/sub-000001` | `audit-v1` | `audit-v1/6a14beee9537` | `channel=web, q1=yes, q2=score-1` | 否，仅调用栈派生 |
| 2 | `audit-v1/sub-000002` | `audit-v1` | `audit-v1/b56a270eaa0e` | `channel=phone, q1=no, q2=score-2` | 否，仅调用栈派生 |
| 3 | `audit-v1/sub-000003` | `audit-v1` | `audit-v1/0cd7dde501df` | `channel=store, q1=yes, q2=score-3` | 否，仅调用栈派生 |

逐行对齐断言（回放阶段 C，全部 ASSERT OK）：

- 导出第 `i` 行的 `Seq/Version/Bucket/Answers` 与受理返回的第 `i` 条 `Submission` 完全一致；每行 JSON 顶层键恰为 `Seq`、`Version`、`Bucket`、`Answers` 四个。
- `SubmissionCount("audit-v1") = 3` 与 `len(ExportAnonymized("audit-v1")) = 3` 一致。
- 对导出 JSON 与受理返回 JSON 做受访者引用子串扫描，3 个合成引用均不出现；重复提交被拒后原行答卷未被覆盖。
- 与预置证据 `artifacts/audit-export-before.json`（桶 `7d28de84b725 / ac03580bf2fd / 00b1b9370fd4`，为环境侧作者盐生成）在字段顺序、字段集合、答卷内容、桶形制上完全同构；本实现盐值随机且不外露，故具体桶值不同属预期，不影响任何合规性质。

## 四、轮换前后导出差异（附于本页）

规范运行顺序：发布 `audit-v1`（gen 1）→ 受理 3 条 → 导出写 `artifacts/replay-audit-export-before.json` → `RotateSalt("audit-v1")` 返回 `Generation=2/Rotations=1/State=active` → 再次导出写 `artifacts/replay-audit-export-after.json`。

```diff
--- artifacts/replay-audit-export-before.json   (轮换前, gen-1 桶)
+++ artifacts/replay-audit-export-after.json    (轮换后, 旧记录仍为 gen-1 桶)
@@
（无任何 hunk：两份导出逐字节相同，rotation-export.diff 为 0 字节空补丁）
```

- `cmp replay-audit-export-before.json replay-audit-export-after.json` → `IDENTICAL_BYTES`
- `sha256` 两份均为 `8d2144d16865ab88cddff6f2ed548cc4a996d81c1835308c7c2413b708411378`
- 补丁文件：`artifacts/rotation-export.diff`（`diff -u` 输出，空；与环境预置的同名空补丁一致）
- 预置现场证据 `artifacts/audit-export-before.json` 与 `artifacts/audit-export-after.json` 同样逐字节相同（sha256 均为 `141fdaeddaecb663a23265da508cf80432313395ea15537bc2beedbf3c9786ae`），未改动。

轮换“确有发生”的旁证（回放阶段 D/E 与自查测试）：同一引用轮换后 `ExplainBucket` 为 `Generation=2/State=active` 且新桶 ≠ 第 1 行旧桶；轮换后新受理的第 4 行使用新代桶，而前三行与轮换前 `DeepEqual`；第二次轮换后代际为 3、轮换次数 2，导出依旧不变。即：**轮换改变的是今后派生所用的盐代，不改动已落库的任何一行。**

轮换后导出全文（与轮换前相同）：

```json
[
  {
    "Seq": 1,
    "Version": "audit-v1",
    "Bucket": "audit-v1/6a14beee9537",
    "Answers": { "channel": "web", "q1": "yes", "q2": "score-1" }
  },
  {
    "Seq": 2,
    "Version": "audit-v1",
    "Bucket": "audit-v1/b56a270eaa0e",
    "Answers": { "channel": "phone", "q1": "no", "q2": "score-2" }
  },
  {
    "Seq": 3,
    "Version": "audit-v1",
    "Bucket": "audit-v1/0cd7dde501df",
    "Answers": { "channel": "store", "q1": "yes", "q2": "score-3" }
  }
]
```

## 五、11 条行为落地对照

| 条款 | 落地位置与口径 | 覆盖验证 |
| --- | --- | --- |
| 1 建环/发布校验 | `NewSaltRing` 校验 8≤len≤32 → `ErrInvalidRingOptions`；`PublishVersion` 空串 `ErrEmptyVersion`、重复 `ErrVersionExists`、新代 gen1/rot0/active | 给定 Test 1/2/14；自查长度边界 |
| 2 提交入参校验 | 锁内顺序：版本未知 `ErrUnknownVersion` → 空引用 `ErrEmptyRespondent` → 空答卷 `ErrEmptyAnswers` | 给定 Test 6/10；回放 |
| 3 分桶形制与稳定性 | 版本前缀 + 定长 hex 截断；同代确定性 | 给定 Test 3；自查长度/hex |
| 4 身份栈内使用与清零 | 引用不入结构体/日志/导出；`PurgeIdentity` 就地清零、空缓冲报错 | 给定 Test 5/6；自查零身份导出；回放 B |
| 5 桶去重与原记录标识 | 桶命中返回原 `Submission` 副本 + `ErrDuplicateBucket` 包装；不覆盖、不增序 | 给定 Test 7；自查 DuplicateKeepsOriginal；回放 A |
| 6 异引用异桶与序号导出 | 哈希加盐区分；序号递增；导出升序全量 | 给定 Test 8/11 |
| 7 跨版本不可比较 | 每版独立随机盐 + 版本入摘要；版本间存储/映射隔离 | 给定 Test 4/9；回放 G |
| 8 轮换口径 | 锁内原子换代；唯一“获锁时代”口径；旧行不变；无两次受理 | 给定 Test 13/15；自查轮换策略；回放 D/E/I |
| 9 导出四字段副本与未知版本 | 深拷贝 answers；未知版本 `ErrUnknownVersion` | 给定 Test 12；自查四字段；回放 H |
| 10 碰撞登记 | 版本+桶+说明单独登记，无引用字段；`Collisions` 未知版本报错；解释不反查个人 | 自查 CollisionRegistry；回放 F |
| 11 串行与并发唯一 | 单把 mutex 覆盖受理与登记；并发同引用仅 1 成功；计数=导出条数 | 给定 Test 15；自查 MixedConcurrent；回放 I（含 `-race`） |

## 六、验证命令与结果（模块目录 `/home/cat/feedback/uid65584`）

```bash
go vet ./...          # OK
go build ./...        # OK
gofmt -l .            # 无输出
go test ./... -count=1        # 根包 6 条自查 PASS；tests 包 15 条给定用例 PASS（共 21/21）
go test -race ./... -count=1  # 两个包均 ok，无 DATA RACE
go test ./... -count=5        # 稳定通过
```

完整逐用例输出见 `test_output.txt`；独立审计回放（含逐行对齐表、37 项断言、并发压测、碰撞/轮换/跨版/副本场景）见 `replay_verification_output.txt`。回放程序在模块外 `/home/cat/tmp/survey06-replay`，复现产物生成：

```bash
cd /home/cat/tmp/survey06-replay && REPLAY_WRITE_ARTIFACTS=1 go run .
cd /home/cat/feedback/uid65584/artifacts && \
  diff -u --label replay-audit-export-before.json --label replay-audit-export-after.json \
    replay-audit-export-before.json replay-audit-export-after.json > rotation-export.diff
```

## 七、交付物清单

- `survey_anonymity_salt.go`：盐环全部行为实现（唯一改动的产品文件）。
- `survey_anonymity_salt_selfcheck_test.go`：补充自查测试（新增，不触碰给定用例）。
- `test_output.txt`、`replay_verification_output.txt`：本机实跑留痕。
- `artifacts/replay-audit-export-before.json`、`artifacts/replay-audit-export-after.json`：本次复核轮换前后导出；`artifacts/rotation-export.diff`：轮换差异补丁（空，证明旧行不变）。
- `artifacts/audit-export-before.json`、`artifacts/audit-export-after.json`、`artifacts/workspace.json`：环境预置现场记录，保持原样未改。
