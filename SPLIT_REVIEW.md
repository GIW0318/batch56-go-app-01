# 组合拆分复核页：`gsb/batch56-go-app-catalog-06` / `catalog_bundle_split.go`

复核日期：2026-12-03（Asia/Shanghai）。实现集中在 `catalog_bundle_split.go` 的 `BundleSplitPlanner`，
所有状态在构造器内私有持有，方法级互斥锁保护；登记/查询/返回全部深拷贝（切片 + 属性表）。

## 一、子 SKU 派生与快照对照表（同一组合 `B-COMBO-06`）

时间线：2026-09-01 登记三个月前历史订单 `O-20260901-001`（`at=1788220800`）→ 首次价格快照
`Seq=1` 冻结 1000/250 → 上周 `RepriceComponent("c1",1280)`（现价漂移到 1280）→
2026-12-01 `PlanSplit(at=1796083200)` 生成唯一拆分单 `PLAN-000001`（记录 `SnapshotSeq=1`）→
规划后、上架前 `ReviseComponentAttributes("c1", {color:white,firmware:v2})` → `CommitSplit` 生成子 SKU →
提交后再次 `RepriceComponent("c1",9999)` → 第二次 `CommitSplit` 幂等返回同一套结果。

| 组件ID | 主档组件编码 | 数量 | 登记价 | 快照#1冻结价 | 改价后现价 | 新子SKU编码 | 子SKU取价 | 子SKU数量 | 子SKU属性（锁定拆分时刻） | 状态 | SupplyHold |
|---|---|---:|---:|---:|---:|---|---:|---:|---|---|---|
| `c1` | `SKU-MAIN-A` | 1 | 1000 | **1000** | 1280 | `CHILD-SKU-000001` | **1000** | 1 | `{name:主机, color:black}`（规划时刻；事后改 white 不覆盖） | `pending_listing` | false |
| `c2` | `SKU-ACC-B` | 2 | 250 | **250** | 250 | `CHILD-SKU-000002` | **250** | 2 | `{name:配件包, size:L}` | `pending_listing` | false |

逐行核对结论：

- **无价格漂移**：`c1` 现价经历 1000 → 1280（快照前改价）→ 9999（提交后改价），快照 `Seq=1` 与子 SKU 价格始终是 1000；`c2` 始终 250。
- **无对象错位**：子 SKU 编码 `CHILD-SKU-000001/000002` 是全新编码，不等于任何主档组件编码 `SKU-MAIN-A/SKU-ACC-B`，且同一组件重复派生/重复提交编码不变。
- **属性冻结**：子 SKU 属性来自 `PlanSplit` 时复制进 `SplitPlan.Components` 的快照；规划后对组件属性的修订只改主档现行值，不回写计划与子 SKU。
- **只拆一次**：第二次 `PlanSplit(at=1796947200)` 仍返回 `PLAN-000001`、`CreatedAt=1796083200`；第二次 `CommitSplit` 返回同一 `PlanID` 与同一组编码，`ListChildren` 恒为 2 条。

## 二、历史订单解析对照（`ResolveLegacyOrder("O-20260901-001")`）

`RegisterLegacyOrder` 在登记瞬间深拷贝组合组件与价格；拆分完成后解析仍走该组合快照，
`ResolvedAs = "bundle"`，行内编码是**组件编码**而非子 SKU 编码。

| 订单行组件 | 解析行编码（组件 SKU） | 组合快照单价 | 数量 | 行金额（单价×数量） |
|---|---|---:|---:|---:|
| `c1` | `SKU-MAIN-A` | 1000 | 1 | 1000 |
| `c2` | `SKU-ACC-B` | 250 | 2 | 500 |

- 解析结果中不出现 `CHILD-SKU-000001/000002`（测试逐行断言子 SKU 编码集合与订单行编码无交集）。
- **部分退款按组合快照分摊**：订单快照总额 `1500`，若部分退款 `750`，按各行快照金额权重分摊：
  - `c1`（`SKU-MAIN-A`）：`750 × 1000 / 1500 = 500`
  - `c2`（`SKU-ACC-B`）：`750 × 500 / 1500 = 250`
  - 合计 `750`（本例整除；非整除场景按最大余数法落整数分，分摊依据始终是组合快照行，不改指子 SKU）。

## 三、停售组件场景（独立规划器 `B-HOLD-07`，验证行为 7）

| 组件ID | 主档组件编码 | 登记 `Discontinued` | 新子SKU编码 | 子SKU价格 | 状态 | `SupplyHold`（停售待处理） |
|---|---|---|---|---:|---|---|
| `d1` | `SKU-D1` | false | `CHILD-SKU-000001` | 80 | `pending_listing` | `false` |
| `d2` | `SKU-D2` | **true** | `CHILD-SKU-000002` | 60 | `pending_listing` | **`true`** |

停售组件 `d2` 仍生成全新子 SKU（价格取快照 60），并打 `SupplyHold=true` 标记停售待处理；
同组合正常组件 `d1` 照常生成，未被跳过；提交结果恰为 2 条子 SKU。

## 四、幂等、只读与并发核对

- `NewBundleSplitPlanner(MaxComponents<=0)` → `ErrInvalidOptions`。
- 登记校验：空组合号 → `ErrInvalidBundle`；空清单/空组件号/空组件编码/数量≤0/价格<0/组件号重复/组件编码重复 → `ErrInvalidComponent`；
  组件数超 `MaxComponents` → `ErrTooManyComponents`；重复组合号 → `ErrBundleExists`。登记后 `State=active`、`SplitSeq=0`。
- 副本隔离：传入切片与属性表后续改写不影响已存组合；返回的 `Bundle/ChildSKU/Snapshot/Plan/Order` 及其属性表改写不回写内部状态（有测试覆盖）。
- 状态机：`active → planning`（首次 `PlanSplit`）→ `retired`（`CommitSplit` 或 `RetireBundle`）。
  退役后 `PlanSplit/CommitSplit` → `ErrBundleRetired`；`RetireBundle` 未知组合 → `ErrBundleNotFound`；重复退役保持 `retired` 且无错误。
- 并发：8 个 goroutine 同时 `CommitSplit`，全部成功且无错误，`PlanID` 去重后仅 1 个，最终 `ListChildren` 恒为 2 条；`go test -race` 无数据竞争。
- 其它边界：`RepriceComponent` 负价 → `ErrInvalidPrice`、未知组件 → `ErrComponentNotFound`；
  未快照就规划 → `ErrPriceNotSnapshotted`；无计划派生 → `ErrPlanNotFound`；未知订单 → `ErrOrderNotFound`；重复订单 → `ErrOrderExists`；订单挂未知组合 → `ErrBundleNotFound`。

## 五、验证命令与结果（模块目录 `/home/cat/feedback/uid65588`）

```bash
go test ./... -count=1      # 15/15 PASS（tests 包），根包无测试文件
go test ./... -count=3 -race # 重复 3 轮 + 竞态检测：ok
go build ./...              # ok
go vet ./...                # ok
gofmt -l .                  # 无输出
```

15 条用例：`TestRegisterBundleValidation`、`TestRegisterBundleCopiesComponents`、
`TestSnapshotComponentPriceFreezesPrices`、`TestSnapshotPriceIgnoresLaterReprice`、
`TestPlanSplitRequiresSnapshot`、`TestPlanSplitIsSingle`、`TestDeriveChildSKUUsesNewCodeAndAttributes`、
`TestDeriveChildSKUPriceFromSnapshot`、`TestDeriveChildSKUIsIdempotent`、`TestCommitSplitRetiresBundle`、
`TestCommitSplitTwiceReturnsSameResult`、`TestChildPriceSurvivesLaterReprice`、
`TestLegacyOrderKeepsBundleSnapshot`、`TestLegacyOrderAndRetireValidation`、
`TestConcurrentCommitSplitCreatesOneChildSet`，全部 PASS。

上表中的编码与数值由临时复核测试 `TestReviewPageTable` 实跑输出生成（该临时核对脚本不留在交付物中）。
