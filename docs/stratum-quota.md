# 分层抽样名额口径说明

模块 `gsb/batch56-go-app-survey-09`，实现文件 `survey_sample_snapshot.go`，类型 `SurveySampleSnapshotDraw`。

## 一、分层名额口径

1. **总体量以冻结时为准**：`FreezePool` 成功后各层人数固定，`ExplainStratum` 的
   `Population` 永远等于冻结时该层人数，`Sampled + Remaining = Population`。
2. **名额按整层人数比例分配**：第 `s` 层的精确名额为
   `size × 该层冻结人数 / 批次总人数`，不按提交时间排序、不按剩余人数缩放。
3. **最大余数法取整**：先取精确名额的整数部分，剩余名额按小数余数从大到小
   逐层补 1 个；余数相同按层名字典序，保证结果确定、可复现。
4. **剩余量封顶与再分配**：某层名额不超过该层尚未抽中的答卷数；因封顶让出的
   名额在仍有剩余的层之间按层名顺序再分配，直到分完或无层可补。因此名额不足
   一层一个时允许某些层本轮为空，而某层只剩一份答卷时仍按其名额保留被抽中的
   机会。
5. **整批成功或整批拒绝**：`DrawSample` 先校验 `0 < size <= 未抽中总数`，
   不满足直接返回 `ErrInvalidSize`，不写入任何样本；校验通过后名额必然分满，
   不存在半批入库。
6. **同层选取顺序**：层内按冻结池登记顺序选取未抽中的答卷，同批次内同一答卷
   只抽一次，重复调用只从未抽中的答卷里补足。

### 分配示例（冻结 east=5、west=3、north=2，共 10 份，连续抽 5/3/2）

```text
第1轮 抽5: e1(east) e2(east) e3(east) n1(north) w1(west)
  east: 总量=5 已抽=3 剩余=2   # 5×5/10=2.5 → 2，余数并列最大按层名补 1
  west: 总量=3 已抽=1 剩余=2   # 5×3/10=1.5 → 1
  north: 总量=2 已抽=1 剩余=1  # 5×2/10=1.0 → 1
第2轮 抽3: e4(east) n2(north) w2(west)
  east: 总量=5 已抽=4 剩余=1   # 3×5/10=1.5 → 1
  west: 总量=3 已抽=2 剩余=1   # 3×3/10=0.9 → 0，余数最大补 1
  north: 总量=2 已抽=2 剩余=0  # 3×2/10=0.6 → 0，余数次之补 1
第3轮 抽2: e5(east) w3(west)
  east: 总量=5 已抽=5 剩余=0
  west: 总量=3 已抽=3 剩余=0   # north 已抽空，名额按剩余量封顶后让给 west
  north: 总量=2 已抽=2 剩余=0
```

## 二、过期重抽前后的评分历史对照

同一批次 `batch-a`，答卷 `r1` 抽中后评分 70，随后正文被更正、快照过期，
重抽生成版本 2 新快照并重新评分 95。实际运行输出：

```text
A1 评分后:        version=1 state=scored score=70 content="answer-1" history=[]
A2 更正后(过期):  version=1 state=expired score=70 content="answer-1" history=[]
A3 过期评分:      err=snapshot expired
A4 重抽后:        version=2 state=open content="answer-1-fixed"
A5 重评后:        version=2 state=scored score=95 content="answer-1-fixed" history=[70]
```

| 时点 | 快照版本 | 快照正文 | 状态 | 当前分 | ScoreHistory |
| --- | --- | --- | --- | --- | --- |
| 评分后 | 1 | `answer-1` | scored | 70 | `[]` |
| 更正后 | 1 | `answer-1`（不改写） | expired | 70（保留待转） | `[]` |
| 过期评分 | — | — | 拒绝，`ErrSnapshotExpired` | — | — |
| 重抽后 | 2 | `answer-1-fixed`（当前正文） | open | 0 | `[70]` |
| 重评后 | 2 | `answer-1-fixed` | scored | 95 | `[70]` |

要点：快照正文从不改写，更正只把快照标记过期（多次更正仍是一条过期标记）；
重抽时原评分 70 转入历史、不覆盖不丢弃，当前分 95 与历史分 70 分开存放；
过期分是否计入质检均分由统计口径另行决定，本模块只保证历史可查。

## 三、跨批次重复抽中对照

同一答卷池分别冻结为 `batch-a`、`batch-b`，`r1` 在两批都被抽中并各自评分；
随后只在 `batch-b` 更正 `r1` 正文。实际运行输出：

```text
B1 batch-a 中 r1: version=2 state=scored score=95 content="answer-1-fixed" history=[70]
B2 batch-b 中 r1: version=1 state=scored score=60 content="answer-1" history=[]
B3 仅在 batch-b 更正后: batch-a r1 state=scored content="answer-1-fixed" | batch-b r1 state=expired content="answer-1"
```

| 答卷 | 批次 | 快照版本 | 快照正文 | 状态 | 当前分 | ScoreHistory |
| --- | --- | --- | --- | --- | --- | --- |
| r1 | batch-a | 2 | `answer-1-fixed` | scored | 95 | `[70]` |
| r1 | batch-b | 1 | `answer-1` | scored → expired | 60 | `[]` |

要点：跨批次允许重复抽中同一答卷；两批的快照、评分与历史完全隔离，
在 `batch-b` 的更正只让 `batch-b` 的快照过期，`batch-a` 的已评快照不受影响。

## 四、并发与一致性硬约束

- 冻结、抽样、更正、评分、重抽全部在 `SurveySampleSnapshotDraw` 的同一把
  `sync.Mutex` 内完成；并发抽同一批次时各批依次整体成交，不会出现重复答卷，
  也不会出现半批入库。
- 重抽与评分并发时，快照的内容、版本、状态、评分在同一把锁内整体替换，
  评分人只能看到完整的旧快照或完整的新快照。
- 以上并发路径已通过 `go test ./... -count=1 -race` 验证。
