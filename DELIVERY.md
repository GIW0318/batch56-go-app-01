# 交付说明：filevault_envelope_rewrap（batch56-go-app-filevault-07）

实现文件：`filevault_envelope_rewrap.go`（包 `task`，类型 `FilevaultEnvelopeRewrap`）。
验收：`go test ./...` 的 15 条用例全部通过（记录见 `records/go-test-record.txt`）；
真实轮换 + 退役复核见 `records/e2e-rotation-retirement-record.txt`（程序 `verify/e2e/main.go`，脚本 `records/run_checks.sh` 可一键复跑）。
测试文件 `tests/test_filevault_envelope_rewrap_test.go` 未做任何改动。

## 1. 包裹版本怎么记

每个 `Envelope` 同时记录两个版本（`filevault_envelope_rewrap.go:32`）：

- `MasterVersion`：包裹外层所用主密钥版本。`NewFilevaultEnvelopeRewrap` 初始为 1；`RotateMaster(v)` 只接受 `v > current`，并为新版本生成独立主密钥材料加入密钥环，随后推进 `current`。
- `ObjectVersion`：对象自身的乐观版本。首次 `WrapKey` 落为 1。
- `WrappedKey`：`nonce(12B) || AES-256-GCM(数据密钥)`；AES 密钥由主密钥材料经 `SHA-256(域分隔符 || 版本号 || 主密钥材料)` 派生，版本号绑定进派生过程，跨版本不可混用（`sealWithMaster`/`openWithMaster`，`filevault_envelope_rewrap.go:399`、`filevault_envelope_rewrap.go:422`）。
- `KeyDigest`：`hex(SHA-256(数据密钥))`，用于摘要校验。

`Unwrap`/`VerifyEnvelope` 只按信封里记录的 `MasterVersion` 查密钥环：版本不存在 → `ErrMasterNotFound`；版本已标记退役 → `ErrMasterRetired`（仅 `Unwrap` 拦截）；GCM 认证失败或摘要不符 → `ErrEnvelopeInvalid`。轮换不搬迁任何旧信封，旧对象永远按各自记录的版本读取，写入与读取互不阻塞。

新写入只有一条路径：`WrapKey` 与 `RewrapObject` 都密封在 `v.current` 上；代码中不存在用旧版本为新对象包裹的分支，硬约束“新写入只认最新主密钥”由结构保证。

## 2. 重包何时推进对象版本（幂等口径）

- 对象状态只有**一个有效信封** `obj.envelope`；`RewrapObject(id, expected)` 先查对象，不存在 → `ErrObjectNotFound`。
- 若该 `expectedVersion` 已有成功重包记录（`obj.rewrapResult`），直接返回**同一份信封的副本**——同一期望版本重复提交不产生第二个包裹（对应“台账多出一个包裹”的故障）。
- 否则要求 `expected == obj.version`：一致才执行一次重包，用当前主密钥重新密封**同一数据密钥**，成功提交后 `obj.version += 1`，新信封的 `ObjectVersion` 记录推进后的版本；`expected` 落后或超前 → `ErrObjectVersionConflict`，且密封成功前不替换 `obj.envelope`、不推进版本，失败不改原包裹。
- `RewrapBatch(limit)` 先校验 `limit > 0`（否则 `ErrInvalidBatchLimit`），再按对象标识升序取 `MasterVersion != current` 的待重包对象，单轮最多处理 `limit` 个，余量留到下一轮；返回本轮实际重包数。批次复用同一套带版本检查与幂等记录的重包逻辑。

## 3. 回收站对象如何计入退役检查（统一口径）

- `RecycleObject` 只置 `recycled=true`，**不删除对象、不动信封**；回收站对象仍在 `objects` 表中，其 `obj.envelope.MasterVersion` 原样保留。
- `CountWrapped(version)` 与 `ListStale()` 遍历全部对象（含 `recycled`），所以回收站对象继续按其包裹版本占用计数与陈旧列表；`ListStale` 始终按标识升序。
- `PurgeObject` 才从 `objects` 删除对象，此后计数与陈旧列表立即消失；重复 Purge → `ErrObjectNotFound`。
- `RetireMaster(version)` 的判定顺序与上述口径完全一致：版本不存在 → `ErrMasterNotFound`；仍是当前版本 → `ErrMasterActive`；`CountWrapped(version) > 0`（**含回收站对象**）→ `ErrMasterInUse` 并拒绝退役；计数为零才标记退役，之后旧信封解包得到 `ErrMasterRetired`。

## 4. 重包不改数据密钥与内容摘要（行为 11）

重包只更换外层包裹：`performRewrapLocked` 始终用 `obj.dataKey`（首次包裹时复制保存的原始数据密钥）重新密封，不重新生成数据密钥。因此重包前后 `Envelope.KeyDigest`（数据密钥摘要）完全相同，`Unwrap` 还原出的字节与原密钥逐字节一致；对象内容由该数据密钥保护，内容摘要/访问能力不因重包改变。复核记录第 6 步断言了 `KeyDigest` 不变、两次幂等返回 `reflect.DeepEqual` 相同信封、重包后解包密钥一致。

## 5. 验证与复现

```bash
go test ./...                 # 15/15 PASS（tests 包），根包与 verify/e2e 无测试文件但参与编译
go vet ./... && gofmt -l .    # 干净
bash records/run_checks.sh    # 重跑全部静态检查、15 条用例与真实轮换/退役复核并刷新 records/
go run ./verify/e2e           # 仅跑端到端复核（退出码 0 = 全部断言通过）
```

真实复核（2026-12-02 UTC 记录）：v1 包裹三个月合同与两个回收站发票 → 轮换 1→2 → 新上传落在 v2 → 轮换后 v1 合同/回收站对象均仍可解包 → 合同按期望版本 1 重包两次返回同一信封且摘要不变 → 退役 v1 因 2 个回收站对象计数为 2 被拒 → Purge 两个回收站对象后 `CountWrapped(1)=0` → `RetireMaster(1)` 成功 → 原 v1 信封解包返回 `ErrMasterRetired`，v2 对象与重包合同仍正常解包；批次上限三轮（2/2/2 余量）亦在同一记录中验证。
