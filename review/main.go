// Command review reproduces the quarterly handover scenario
// (甲片 1..40 / 乙片 1..22 / 丙片整段未交) against AuditShardMerger and
// generates audit_shard_merger_review.md with the three review columns
// (gap position, actual count, cross-shard order) plus replay result ids.
//
// Run from the module root: go run ./review
// It uses only the Go standard library plus the module's own task package.
package main

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	impl "gsb/batch56-go-app-audit-08"
)

const reportPath = "audit_shard_merger_review.md"

var shardCN = map[string]string{
	"jia":  "甲片",
	"yi":   "乙片",
	"bing": "丙片",
}

type scenario struct {
	m           *impl.AuditShardMerger
	byIngest    map[int]impl.AuditEntry
	segJia      impl.Segment
	segYi       impl.Segment
	segBing     impl.Segment
	req         impl.MergeRequest
	result      impl.MergeResult
	reordered   impl.MergeResult
	replayed    impl.MergeResult
	orderReport impl.OrderReport
	wrongOrder  []impl.AuditEntry
	checks      []string
	failed      bool
}

func main() {
	s := buildScenario()
	s.runChecks()

	markdown := s.renderMarkdown()
	if err := os.WriteFile(reportPath, []byte(markdown), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write %s: %v\n", reportPath, err)
		os.Exit(2)
	}

	fmt.Printf("review report written to %s\n", reportPath)
	fmt.Printf("merge result id : %s\n", s.result.ResultID)
	fmt.Printf("reordered id    : %s\n", s.reordered.ResultID)
	fmt.Printf("replay id       : %s\n", s.replayed.ResultID)
	fmt.Printf("complete=%v entries=%d gaps=%d\n", s.result.Complete, len(s.result.Entries), len(s.result.Gaps))
	for _, gap := range s.result.Gaps {
		fmt.Printf("gap: %s %s ingest %d..%d\n", gap.Kind, gap.ShardID, gap.FromIngest, gap.ToIngest)
	}
	for _, check := range s.checks {
		fmt.Println("check:", check)
	}
	if s.failed {
		os.Exit(1)
	}
}

func buildScenario() *scenario {
	m := impl.NewAuditShardMerger(impl.MergePolicy{MaxSegmentsPerMerge: 64, MaxEntriesPerMerge: 1024})
	mustRegister(m, "jia")
	mustRegister(m, "yi")
	mustRegister(m, "bing")

	byIngest := make(map[int]impl.AuditEntry)
	addEntry := func(shardID, subject string, ts int64) {
		entry, err := m.AppendEntry(shardID, subject, "handover-"+subject, ts)
		if err != nil {
			panic(err)
		}
		byIngest[entry.IngestSeq] = entry
	}

	const base int64 = 1700000000
	const tieTS int64 = base + 100
	addEntry("yi", "Y-001", tieTS)  // ingest 1: same timestamp as J-001, earlier ingest
	addEntry("jia", "J-001", tieTS) // ingest 2: cross-shard same-timestamp tie
	for k := 2; k <= 22; k++ {
		addEntry("jia", fmt.Sprintf("J-%03d", k), base+1000+int64(k)*10)
		addEntry("yi", fmt.Sprintf("Y-%03d", k), base+1005+int64(k)*10)
	}
	for k := 23; k <= 30; k++ {
		addEntry("jia", fmt.Sprintf("J-%03d", k), base+2000+int64(k)*10)
	}
	for k := 1; k <= 8; k++ {
		addEntry("bing", fmt.Sprintf("B-%03d", k), base+3000+int64(k)*10)
	}
	for k := 31; k <= 40; k++ {
		addEntry("jia", fmt.Sprintf("J-%03d", k), base+4000+int64(k)*10)
	}

	segJia := mustSeal(m, "jia", 1, 40)
	segYi := mustSeal(m, "yi", 1, 22)
	segBing := mustSeal(m, "bing", 1, 8)

	req := impl.MergeRequest{
		FromIngest: 1,
		ToIngest:   60,
		Segments:   []impl.SegmentRef{refOf(segJia), refOf(segYi)},
	}
	result, err := m.Merge(req)
	if err != nil {
		panic(err)
	}
	reorderedReq := impl.MergeRequest{
		FromIngest: 1,
		ToIngest:   60,
		Segments:   []impl.SegmentRef{refOf(segYi), refOf(segJia)},
	}
	reordered, err := m.Merge(reorderedReq)
	if err != nil {
		panic(err)
	}
	replayed, err := m.ReplayMerge(req)
	if err != nil {
		panic(err)
	}
	orderReport, err := m.ExplainOrder(result.ResultID)
	if err != nil {
		panic(err)
	}

	wrongOrder := append([]impl.AuditEntry(nil), result.Entries...)
	sort.SliceStable(wrongOrder, func(i, j int) bool {
		if wrongOrder[i].Timestamp != wrongOrder[j].Timestamp {
			return wrongOrder[i].Timestamp < wrongOrder[j].Timestamp
		}
		if wrongOrder[i].ShardID != wrongOrder[j].ShardID {
			return wrongOrder[i].ShardID < wrongOrder[j].ShardID
		}
		return wrongOrder[i].Seq < wrongOrder[j].Seq
	})

	return &scenario{
		m:           m,
		byIngest:    byIngest,
		segJia:      segJia,
		segYi:       segYi,
		segBing:     segBing,
		req:         req,
		result:      result,
		reordered:   reordered,
		replayed:    replayed,
		orderReport: orderReport,
		wrongOrder:  wrongOrder,
	}
}

func (s *scenario) check(ok bool, message string) {
	if ok {
		s.checks = append(s.checks, "PASS  "+message)
		return
	}
	s.failed = true
	s.checks = append(s.checks, "FAIL  "+message)
}

func (s *scenario) runChecks() {
	s.check(!s.result.Complete, "主合并结果标记为不完整（丙片缺失）")
	s.check(len(s.result.Entries) == 62, fmt.Sprintf("实际条目数=62（甲40+乙22），实际=%d", len(s.result.Entries)))
	wantGap := impl.Gap{Kind: impl.GapMissingShard, ShardID: "bing", FromIngest: 53, ToIngest: 60}
	s.check(len(s.result.Gaps) == 1 && s.result.Gaps[0] == wantGap,
		fmt.Sprintf("唯一缺口 = %+v，期望 %+v", s.result.Gaps, wantGap))

	storedGaps, err := s.m.ListGaps(s.result.ResultID)
	s.check(err == nil && equalGaps(storedGaps, s.result.Gaps), "ListGaps 与结果内缺口一致")

	s.check(s.result.ResultID == s.reordered.ResultID && s.result.ResultID == s.replayed.ResultID,
		"原序/段序打乱/Replay 三者 ResultID 相同")
	s.check(equalSubjects(s.result.Entries, s.reordered.Entries) && equalSubjects(s.result.Entries, s.replayed.Entries),
		"两次合并与重放的条目顺序完全一致")
	s.check(equalGapSig(s.result.Gaps, s.replayed.Gaps), "重放缺口清单不漂移")

	s.check(s.result.Entries[0].Subject == "Y-001" && s.result.Entries[1].Subject == "J-001",
		"跨片同刻对按入链序：Y-001(ing1) 在 J-001(ing2) 之前")
	wrongJ := positionOf(s.wrongOrder, "J-001")
	wrongY := positionOf(s.wrongOrder, "Y-001")
	s.check(wrongJ == 1 && wrongY == 2, fmt.Sprintf("旧口径(时间+分片号)同刻对翻转：J-001 第%d位、Y-001 第%d位", wrongJ, wrongY))

	entriesCopy, _ := s.m.ResultEntries(s.result.ResultID)
	entriesCopy[0].Subject = "TAMPERED-COPY"
	gapsCopy, _ := s.m.ListGaps(s.result.ResultID)
	gapsCopy[0].Kind = "TAMPERED-COPY"
	replayAfterMutation, err := s.m.ReplayMerge(s.req)
	s.check(err == nil && replayAfterMutation.Entries[0].Subject == "Y-001" &&
		replayAfterMutation.Gaps[0].Kind == impl.GapMissingShard,
		"篡改 ResultEntries/ListGaps 副本不影响已存结果与重放")

	s.check(s.orderReport.Strategy == impl.OrderStrategyIngestSequence &&
		s.orderReport.EntryCount == 62 && s.orderReport.CrossShard,
		fmt.Sprintf("ExplainOrder = %+v", s.orderReport))

	// Four silent-pass risks are rejected explicitly, live.
	_, errUnsealed := s.m.Merge(impl.MergeRequest{
		FromIngest: 1, ToIngest: 2,
		Segments: []impl.SegmentRef{{
			ShardID: "jia", FromSeq: 1, ToSeq: 2,
			HeadDigest: s.segJia.HeadDigest, TailDigest: s.segJia.TailDigest,
		}},
	})
	// jia 1..2 IS sealed as part of 1..40? No: only 1..40 was sealed, so 1..2 is not a sealed key.
	s.check(errors.Is(errUnsealed, impl.ErrSegmentNotSealed),
		fmt.Sprintf("未封子区间被引用 -> ErrSegmentNotSealed（实际：%v）", errUnsealed))

	tampered := refOf(s.segJia)
	tampered.HeadDigest = strings.Repeat("0", 64)
	_, errDigest := s.m.Merge(impl.MergeRequest{FromIngest: 1, ToIngest: 60, Segments: []impl.SegmentRef{tampered}})
	s.check(errors.Is(errDigest, impl.ErrSegmentDigestMismatch),
		fmt.Sprintf("首尾摘要不符 -> ErrSegmentDigestMismatch（实际：%v）", errDigest))

	dup := refOf(s.segYi)
	_, errDup := s.m.Merge(impl.MergeRequest{FromIngest: 1, ToIngest: 22, Segments: []impl.SegmentRef{dup, dup}})
	s.check(errors.Is(errDup, impl.ErrDuplicateSegment),
		fmt.Sprintf("同段重复引用 -> ErrDuplicateSegment（实际：%v）", errDup))

	limited := impl.NewAuditShardMerger(impl.MergePolicy{MaxSegmentsPerMerge: 1, MaxEntriesPerMerge: 100})
	mustRegister(limited, "jia")
	mustRegister(limited, "yi")
	mustAppend(limited, "jia", "x", 1)
	mustAppend(limited, "yi", "y", 2)
	lJia := mustSeal(limited, "jia", 1, 1)
	lYi := mustSeal(limited, "yi", 1, 1)
	_, errLimit := limited.Merge(impl.MergeRequest{
		FromIngest: 1, ToIngest: 2,
		Segments: []impl.SegmentRef{refOf(lJia), refOf(lYi)},
	})
	s.check(errors.Is(errLimit, impl.ErrMergeTooLarge),
		fmt.Sprintf("段数硬顶超限 -> ErrMergeTooLarge 且不做部分合并（实际：%v）", errLimit))

	// Full handover including bing is complete and gets a distinct id.
	full, err := s.m.Merge(impl.MergeRequest{
		FromIngest: 1, ToIngest: 70,
		Segments: []impl.SegmentRef{refOf(s.segJia), refOf(s.segYi), refOf(s.segBing)},
	})
	s.check(err == nil && full.Complete && len(full.Entries) == 70 && len(full.Gaps) == 0,
		"丙片段纳入后全量合并 Complete=true、70 条、无缺口")
	s.check(full.ResultID != s.result.ResultID, "目标区间/段集合不同 -> 结果标识不同")
}

func (s *scenario) renderMarkdown() string {
	var b strings.Builder
	b.WriteString("# 季度交接班分片审计复核材料\n\n")
	b.WriteString("模块 `gsb/batch56-go-app-audit-08`，包 `task`，类型 `AuditShardMerger`。\n\n")
	b.WriteString("本材料由 `go run ./review` 对真实实现现场运行生成，缺口位置、实际条数、跨片顺序、")
	b.WriteString("结果标识全部取自实际返回值；缺段只登记为 `Gap`，未补造任何说明条目。复现命令：`go run ./review`；")
	b.WriteString("测试输出见 `delivery/go-test.log`。\n\n")

	b.WriteString("## 一、交接场景对齐\n\n")
	b.WriteString("- 甲片 `jia`：片内第 1–40 条共 40 条，封存为段 `jia[1,40]`，本次合并包引用。\n")
	b.WriteString("- 乙片 `yi`：片内第 1–22 条共 22 条，封存为段 `yi[1,22]`，本次合并包引用。\n")
	b.WriteString("- 丙片 `bing`：登记 8 条并封存 `bing[1,8]`，但交接班合并包未引用其任何段，即“整片没有交”。\n")
	b.WriteString("- 汇总表声明目标区间为全局入链 `1..60`（对应题面凑出的 1–60 完整记录）；")
	b.WriteString("合并排序只认全局入链序号 `IngestSeq`，不按分片号、不按时间戳。\n\n")

	s.renderGapTable(&b)
	s.renderCountTable(&b)
	s.renderOrderTable(&b)
	s.renderReplayTable(&b)
	s.renderRiskTable(&b)
	s.renderChecklist(&b)

	b.WriteString("## 八、自检结论\n\n")
	if s.failed {
		b.WriteString("**存在未通过的自检项，见下方运行检查清单。**\n\n")
	} else {
		b.WriteString("全部自检项通过：缺口显式成段、条数真实、跨片同刻顺序由入链序唯一确定、")
		b.WriteString("同段集合重放/换序结果标识与缺口清单完全一致、副本篡改不外泄。\n\n")
	}
	b.WriteString("```\n")
	for _, line := range s.checks {
		b.WriteString(line + "\n")
	}
	b.WriteString("```\n")
	return b.String()
}

func (s *scenario) renderGapTable(b *strings.Builder) {
	b.WriteString("## 二、缺口位置（清单第一列）\n\n")
	b.WriteString("`ListGaps(resultID)` 与 `MergeResult.Gaps` 同源同值；缺口按片与全局入链区间成段。\n\n")
	b.WriteString("| 缺口类型 | 分片 | 入链区间 | 对应片内序号 | 条数 | 缺口内真实主体（不补造） |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- |\n")
	for _, gap := range s.result.Gaps {
		seqFrom, seqTo, subjects := 0, 0, []string{}
		for ingest := gap.FromIngest; ingest <= gap.ToIngest; ingest++ {
			entry := s.byIngest[ingest]
			if seqFrom == 0 || entry.Seq < seqFrom {
				seqFrom = entry.Seq
			}
			if entry.Seq > seqTo {
				seqTo = entry.Seq
			}
			subjects = append(subjects, entry.Subject)
		}
		kindCN := "片内缺段"
		if gap.Kind == impl.GapMissingShard {
			kindCN = "缺整片 `missing_shard`"
		} else {
			kindCN = "片内缺段 `missing_segment`"
		}
		b.WriteString(fmt.Sprintf("| %s | `%s`（%s） | %d–%d | %d–%d | %d | %s |\n",
			kindCN, gap.ShardID, shardCN[gap.ShardID], gap.FromIngest, gap.ToIngest,
			seqFrom, seqTo, len(subjects), strings.Join(subjects, "、")))
	}
	b.WriteString("\n对账要点：题面中被两条“说明”临时补上的截段，在本实现里是 ")
	b.WriteString("`missing_shard bing 入链 53–60` 这一段 8 条缺口；合并结果只含甲、乙真实封存条目，")
	b.WriteString("没有任何说明类条目被造进结果。\n\n")
}

func (s *scenario) renderCountTable(b *strings.Builder) {
	b.WriteString("## 三、实际条数（清单第二列）\n\n")
	inTarget := 0
	for _, entry := range s.result.Entries {
		if entry.IngestSeq >= s.result.FromIngest && entry.IngestSeq <= s.result.ToIngest {
			inTarget++
		}
	}
	gapSlots := 0
	for _, gap := range s.result.Gaps {
		gapSlots += gap.ToIngest - gap.FromIngest + 1
	}
	b.WriteString("| 分片 | 登记条目 | 封存区间 | 本次引用段数 | 进入合并结果 | 备注 |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- |\n")
	b.WriteString(fmt.Sprintf("| 甲片 `jia` | 40 | `%d–%d`（SegmentID `%s`） | 1 | 40 | 首尾摘要与条目一致 |\n",
		s.segJia.FromSeq, s.segJia.ToSeq, shortID(s.segJia.SegmentID)))
	b.WriteString(fmt.Sprintf("| 乙片 `yi` | 22 | `%d–%d`（SegmentID `%s`） | 1 | 22 | 首尾摘要与条目一致 |\n",
		s.segYi.FromSeq, s.segYi.ToSeq, shortID(s.segYi.SegmentID)))
	b.WriteString(fmt.Sprintf("| 丙片 `bing` | 8 | `%d–%d`（SegmentID `%s`，已封存） | 0 | 0 | 整片未进入合并包，计为缺口 |\n",
		s.segBing.FromSeq, s.segBing.ToSeq, shortID(s.segBing.SegmentID)))
	b.WriteString(fmt.Sprintf("| **合计结果** | 70（三片登记） | 目标 `%d–%d` | 2 | **%d** | `Complete=%v` |\n",
		s.result.FromIngest, s.result.ToIngest, len(s.result.Entries), s.result.Complete))
	b.WriteString("\n数量勾稽：目标槽位 60 = 目标内已覆盖 ")
	b.WriteString(fmt.Sprintf("%d + 缺口 %d；结果条目总数 %d（甲 40 + 乙 22，全部来自封存段）。",
		inTarget, gapSlots, len(s.result.Entries)))
	b.WriteString("其中甲片 J-031..J-040 的全局入链序为 61–70，落在声明目标 1..60 之外，但属于被引用封存段，")
	b.WriteString("按“已被覆盖的条目照常进入结果”规则保留；缺口扫描严格限定在声明目标内。补造说明条目数 = **0**。\n\n")

	report := s.orderReport
	b.WriteString(fmt.Sprintf("`ExplainOrder`：策略 `%s`，条数 %d，首入链序 %d，尾入链序 %d，跨片=%v。\n\n",
		report.Strategy, report.EntryCount, report.FirstIngest, report.LastIngest, report.CrossShard))
}

func (s *scenario) renderOrderTable(b *strings.Builder) {
	b.WriteString("## 四、跨片顺序（清单第三列）\n\n")
	b.WriteString("正确顺序由全局入链序号唯一决定；下表为合并结果的前 6 条（即入链序 1–6）：\n\n")
	b.WriteString("| 入链序 | 分片 | 片内 Seq | 主体 | 时间戳 | 备注 |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- |\n")
	for i := 0; i < 6 && i < len(s.result.Entries); i++ {
		e := s.result.Entries[i]
		note := ""
		if e.Subject == "Y-001" || e.Subject == "J-001" {
			note = "跨片同刻操作对"
		}
		b.WriteString(fmt.Sprintf("| %d | `%s`（%s） | %d | `%s` | %d | %s |\n",
			e.IngestSeq, e.ShardID, shardCN[e.ShardID], e.Seq, e.Subject, e.Timestamp, note))
	}

	wrongJ := positionOf(s.wrongOrder, "J-001")
	wrongY := positionOf(s.wrongOrder, "Y-001")
	correctJ := positionOf(s.result.Entries, "J-001")
	correctY := positionOf(s.result.Entries, "Y-001")
	b.WriteString("\n题面中“一条跨片同刻的操作一会儿在前一会儿在后”的复现与纠正：\n\n")
	b.WriteString("| 同刻操作（时间戳均为 1700000100） | 全局入链序 | 正确排序位置（只认入链序） | 旧口径位置（时间戳+分片号 `jia<yi`） |\n")
	b.WriteString("| --- | --- | --- | --- |\n")
	b.WriteString(fmt.Sprintf("| `Y-001`（乙片） | 1 | 第 %d 位 | 第 %d 位 |\n", correctY, wrongY))
	b.WriteString(fmt.Sprintf("| `J-001`（甲片） | 2 | 第 %d 位 | 第 %d 位 |\n", correctJ, wrongJ))
	b.WriteString("\n结论：旧口径按分片号排序会把甲片 `J-001` 提到乙片 `Y-001` 之前；本实现以入链序为准，")
	b.WriteString("`Y-001` 恒在 `J-001` 之前。同一段集合以两种请求段顺序各合并一次、再 Replay，")
	b.WriteString("62 条主体顺序逐位相同（自检已断言）。\n\n")
}

func (s *scenario) renderReplayTable(b *strings.Builder) {
	b.WriteString("## 五、同段集合重放：结果标识与缺口清单\n\n")
	gapSig := func(r impl.MergeResult) string { return strings.Join(gapSignature(r.Gaps), ", ") }
	b.WriteString("| 调用 | 请求内段顺序 | ResultID | Complete | 条目数 | 缺口指纹 |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- |\n")
	b.WriteString(fmt.Sprintf("| `Merge` 首次 | 甲→乙 | `%s` | %v | %d | `%s` |\n",
		s.result.ResultID, s.result.Complete, len(s.result.Entries), gapSig(s.result)))
	b.WriteString(fmt.Sprintf("| `Merge` 段序打乱 | 乙→甲 | `%s` | %v | %d | `%s` |\n",
		s.reordered.ResultID, s.reordered.Complete, len(s.reordered.Entries), gapSig(s.reordered)))
	b.WriteString(fmt.Sprintf("| `ReplayMerge` 同请求 | 甲→乙 | `%s` | %v | %d | `%s` |\n",
		s.replayed.ResultID, s.replayed.Complete, len(s.replayed.Entries), gapSig(s.replayed)))
	b.WriteString("\n结果标识由目标区间 `1..60` 与各段首尾摘要共同哈希决定，段排列顺序不参与；")
	b.WriteString("同一内容键在 `results` 中只有一份存储，重复合并与重放返回同一标识、同一缺口清单。")
	b.WriteString("对 `ResultEntries` 与 `ListGaps` 返回副本的篡改均被隔离，随后 `ReplayMerge` 输出不变。\n\n")

	b.WriteString("附：`ListGaps` 原始输出（首次结果）：\n\n```json\n")
	for _, gap := range s.result.Gaps {
		b.WriteString(fmt.Sprintf("{\n  \"kind\": %q,\n  \"shard_id\": %q,\n  \"from_ingest\": %d,\n  \"to_ingest\": %d\n}\n",
			gap.Kind, gap.ShardID, gap.FromIngest, gap.ToIngest))
	}
	b.WriteString("```\n\n")
}

func (s *scenario) renderRiskTable(b *strings.Builder) {
	b.WriteString("## 六、四类静默通过风险的处置\n\n")
	b.WriteString("| 风险 | 处置 | 现场/测试证据 |\n")
	b.WriteString("| --- | --- | --- |\n")
	b.WriteString("| 未封段被提前消费 | 合并按 `(分片,From,To)` 查封存记录并核对首尾摘要；缺失即拒绝 | 现场调用返回 `ErrSegmentNotSealed`；`TestMergeRejectsUnsealedSegment` |\n")
	b.WriteString("| 缺口被补造条目 | 结果条目只来自封存段；未覆盖槽位只生成 `Gap`，不生成任何 `AuditEntry` | `TestMergeMarksMissingShard`、`TestMergeMarksMissingSegment`；本材料 §2 |\n")
	b.WriteString("| 结果按分片号排序 | 排序键唯一为 `IngestSeq`；时间戳/分片号仅作展示 | `TestMergeCompleteResultOrdersByIngest`；本材料 §4 |\n")
	b.WriteString("| 同段集合产出两份结果 | 内容寻址 ResultID（目标区间+排序段摘要），重复合并/重放命中同一存储 | `TestEdgeResultIDContentAddressedAndOrderIndependent`；本材料 §5 |\n")
	b.WriteString("| 单次合并超硬顶 | 段数/条目数超限直接 `ErrMergeTooLarge`，校验全部通过后才计算，不做部分合并 | `TestMergeEnforcesSegmentLimit`、`TestMergeEnforcesEntryLimit`、`TestEdgeLimitsBoundaryAndHardStop` |\n\n")
}

func (s *scenario) renderChecklist(b *strings.Builder) {
	b.WriteString("## 七、行为与测试对照\n\n")
	b.WriteString("- 行为 1 登记非空/去重、片内 Seq 递增、全局 IngestSeq、内容摘要：`TestRegisterShardRejectsDuplicate`、`TestAppendEntryAssignsSequences`\n")
	b.WriteString("- 行为 2 封段区间/首尾摘要/重复同区间/交叠/越界：`TestSealSegmentCapturesHeadTail`、`TestEdgeSealLifecycleAndCoverage`\n")
	b.WriteString("- 行为 3 仅封存段可合并、摘要不符、未知分片：`TestMergeRejectsUnsealedSegment`、`TestMergeRejectsTamperedDigest`、`TestMergeRejectsUnknownShardRef`、`TestEdgeReferenceValidation`\n")
	b.WriteString("- 行为 4 重复引用与段数/条目硬顶、原子拒绝：`TestMergeEnforcesSegmentLimit`、`TestMergeEnforcesEntryLimit`、`TestEdgeReferenceValidation`、`TestEdgeLimitsBoundaryAndHardStop`\n")
	b.WriteString("- 行为 5 先校验后合并、不补造、不完整仍保留已覆盖条目：`TestMergeMarksMissingShard`、`TestMergeMarksMissingSegment`\n")
	b.WriteString("- 行为 6 `missing_shard`/`missing_segment` 成段、ListGaps 一致、重放不漂移：`TestEdgeGapRunsGroupByIngestInterval`、`TestEdgeHandoverJiaYiBingScenario`\n")
	b.WriteString("- 行为 7 按入链序排序、同刻定序、换序同序：`TestMergeCompleteResultOrdersByIngest`、`TestEdgeHandoverJiaYiBingScenario`\n")
	b.WriteString("- 行为 8 内容寻址幂等 ResultID、与段排列无关：`TestReplayMergeReturnsCompleteCoverage`、`TestEdgeResultIDContentAddressedAndOrderIndependent`\n")
	b.WriteString("- 行为 9 只读副本隔离：`TestMergeCompleteResultOrdersByIngest`、`TestEdgeReturnedSlicesAreCopies`\n")
	b.WriteString("- 行为 10 GetCoverage 相邻合并/断开分段、ExplainOrder 字段：`TestGetCoverageMergesSealedRanges`、`TestExplainOrderReportsIngestSequence`、`TestEdgeExplainOrderSingleShard`\n")
	b.WriteString("- 行为 11 四类风险拒绝或显式暴露：上述全部用例 + 本程序自检清单\n\n")
}

func mustRegister(m *impl.AuditShardMerger, id string) {
	if err := m.RegisterShard(id); err != nil {
		panic(err)
	}
}

func mustAppend(m *impl.AuditShardMerger, shardID, subject string, ts int64) {
	if _, err := m.AppendEntry(shardID, subject, "p", ts); err != nil {
		panic(err)
	}
}

func mustSeal(m *impl.AuditShardMerger, shardID string, from, to int) impl.Segment {
	segment, err := m.SealSegment(shardID, from, to)
	if err != nil {
		panic(err)
	}
	return segment
}

func refOf(segment impl.Segment) impl.SegmentRef {
	return impl.SegmentRef{
		ShardID:    segment.ShardID,
		FromSeq:    segment.FromSeq,
		ToSeq:      segment.ToSeq,
		HeadDigest: segment.HeadDigest,
		TailDigest: segment.TailDigest,
	}
}

func shortID(id string) string {
	if len(id) <= 18 {
		return id
	}
	return id[:18] + "…"
}

func positionOf(entries []impl.AuditEntry, subject string) int {
	for i, entry := range entries {
		if entry.Subject == subject {
			return i + 1
		}
	}
	return -1
}

func equalSubjects(a, b []impl.AuditEntry) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Subject != b[i].Subject || a[i].IngestSeq != b[i].IngestSeq {
			return false
		}
	}
	return true
}

func equalGaps(a, b []impl.Gap) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func equalGapSig(a, b []impl.Gap) bool {
	return strings.Join(gapSignature(a), "|") == strings.Join(gapSignature(b), "|")
}

func gapSignature(gaps []impl.Gap) []string {
	out := make([]string, 0, len(gaps))
	for _, gap := range gaps {
		out = append(out, fmt.Sprintf("%s:%s:%d-%d", gap.Kind, gap.ShardID, gap.FromIngest, gap.ToIngest))
	}
	return out
}
