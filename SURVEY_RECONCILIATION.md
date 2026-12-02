# 问卷跳题图答卷对账说明

- 模块：`gsb/batch56-go-app-survey-04`
- 实现文件：`survey_skip_graph.go`
- 回归测试：`tests/test_survey_skip_graph_test.go`、`tests/survey_skip_graph_edge_test.go`
- 统一求值链路：`analyzeGraph` 定位悬空/环 → `buildVisibility` 按入口和父题条件求值 → `ValidateAnswers`/`SubmitAnswers` 使用同一份 `ValidationReport` 口径生成可见、忽略、缺口与计分结果。

## 1. 主对账样例

版本 `v1` 已发布，发布序号 `1`，图按声明顺序为：

| 顺序 | 题目 ID | 题目 | Required | 依赖父题 | 命中值 |
|---:|---|---|---:|---|---|
| 1 | `q1` | 是否购买 | 是 | —（入口） | — |
| 2 | `q2` | 购买渠道 | 是 | `q1` | `yes` |
| 3 | `q3` | 预算档位 | 否 | `q2` | `online` |
| 4 | `q4` | 放弃原因 | 否 | `q1` | `no` |

答卷 `r-reconciliation-01` 的输入为：

```text
q1=no
q2=store   # 上一轮选择 yes 时留下的渠道残留答案
q3=high    # 更早分支留下的预算残留答案
q4=price
```

该样例对应投诉场景：第一题已改为“暂不购买”（`no`），旧分支中的 `q2`、`q3` 不能继续进入总分。

## 2. 可见题、计分题、被忽略题逐行对齐

| 声明行 | 题目 | 可见题列 | 计分题列（最近有效答案） | 被忽略题列（残留答案） | 阻断父题 | 对账结果 |
|---:|---|---|---|---|---|---|
| 1 | `q1` 是否购买 | `q1`，答案 `no` | `q1=no` | — | — | 入口恒可见；必答已齐备 |
| 2 | `q2` 购买渠道 | — | — | `q2=store` | `q1` | `q1` 可见但答案 `no != yes`，条件不满足 |
| 3 | `q3` 预算档位 | — | — | `q3=high` | `q2` | 直接父题 `q2` 不可见，`q3` 整支退出求值 |
| 4 | `q4` 放弃原因 | `q4`，答案 `price` | `q4=price` | — | — | `q1=no` 命中 `DependsValue=no` |

三个清单的实际结果为：

```text
Visible : [q1 q4]
Scored  : [q1=no, q4=price]
Ignored : [q2, q3]
Missing : []
Rejected: false
State   : accepted
Count   : SubmissionCount(v1) = 1
```

阻断链逐题可由 `ExplainSkip` 复核：

- `q2`：`Visible=false`，`Blocker=q1`，原因是父题答案 `"no"` 不等于要求值 `"yes"`。
- `q3`：`Visible=false`，`Blocker=q2`，原因是直接父题 `q2` 已隐藏；不会因为 `q3` 自己带了 `high` 而重新放行。
- `q4`：`Visible=true`，原因是父题 `q1` 回答 `no`，命中 `DependsValue=no`。

`AnswerOf("r-reconciliation-01", "q2")` 返回 `Answer{}`、`false`，因为 `q2` 是不可见残留答案，从未进入计分存储。

## 3. 关键硬口径复核

### 3.1 未作答父题不得按空值放行

专用图：`entry`（可选入口）→ `channel`（必答，依赖 `entry=yes`）→ `mobile`（可选，依赖 `channel=online`）。

输入只包含 `channel=store`、`mobile=app`，不包含 `entry`：

```text
Visible : [entry]
Ignored : [channel, mobile]
Missing : []
Submit  : accepted，Scored=[]，Ignored=[channel mobile]，Count=1
```

解释结果：

- `channel` 被 `entry` 阻断：父题尚未作答，条件按未满足处理。
- `mobile` 被直接父题 `channel` 阻断：`channel` 不可见，下游整支隐藏。
- `channel` 虽然是 Required，但它当前不可见，因此不进入 `Missing`，也不会阻塞提交。

### 3.2 同题多次出现只保留最后一次可见期答案

重复子题样例：

```text
q1=yes, q2=store, q2=online, q3=high
```

最后一次 `q2=online` 生效，实际计分顺序和值为：

```text
q1=yes
q2=online
q3=high
```

更早的 `q2=store` 不得覆盖最后一次答案。

入口题重复改答样例：

```text
q1=no, q1=yes, q2=store, q4=price
```

最后一次 `q1=yes` 生效，因此可见 `[q1,q2]`，计分 `[q1=yes, q2=store]`；旧 `no` 分支对应的 `q4=price` 进入 `Ignored=[q4]`。

同一 `responseID` 再次提交时，接受结果整体覆盖上一次：`ScoredAnswers` 只返回最近一次计分结果，`SubmissionCount` 按答卷 ID 计数，重提不会翻倍。失败的缺答提交返回 `ErrMissingRequired` 和 `SubmissionReturned`，不写入 accepted 计数。

### 3.3 环与悬空必须定位

环样例 `q2.DependsOn=q3`、`q3.DependsOn=q2`：

```text
DetectCycle.Path   = [q2 q3 q2]
PublishVersion err = skip graph contains a cycle: ... closed path: q2 -> q3 -> q2
errors.Is(err, ErrGraphCycle) = true
```

悬空样例 `q2.DependsOn=ghost`：

```text
DetectCycle.Missing = [ghost]
PublishVersion err  = ... references missing question id(s): ghost
errors.Is(err, ErrDanglingQuestion) = true
```

`DetectCycle` 对 draft 与 published 版本都返回 `HasCycle`、`Path`、`Missing`；同一草稿同时包含环和悬空时，报告会同时给出环路径和缺失 ID，发布则按硬约束整版拒绝。

### 3.4 发布后不可变

- `AddQuestion`、`SetEntry` 对 published 版本返回 `ErrVersionPublished`。
- `PublishVersion` 校验入口、悬空引用和环；失败时版本保持 draft。
- 发布时深拷贝图，`GetVersionGraph` 每次返回独立副本；修改返回切片中的题目或追加题目不会影响内部求值。
- 修改已发布图只能通过新的 `versionID` 新建版本。

## 4. 测试与静态检查

在模块根目录执行：

```bash
gofmt -l .
go build ./...
go vet ./...
go test ./...
go test ./... -race -count=1
```

本次交付环境中的 `gofmt -l .` 无输出，`go build ./...`、`go vet ./...` 和 `-race` 测试均通过。

`go test ./...` 的完整原始输出同时保存在 `go-test-output.txt`：

```text
?   	gsb/batch56-go-app-survey-04	[no test files]
ok  	gsb/batch56-go-app-survey-04/tests	0.002s
```

详细 `-v` 输出保存在 `go-test-verbose-output.txt`；其中原有 15 条用例和新增 6 条边界回归用例全部 `PASS`，共 21 条测试函数。
