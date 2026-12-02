// Command verify is the delivery self-check for moderation_overturn_lineage.
// It exercises the meeting-minutes dual-case isolation scenario, concurrent
// reviews on one case with concurrent readers, and snapshot/restart pointer
// consistency. It exits non-zero if any invariant check fails.
package main

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"sync"

	impl "gsb/batch56-go-app-moderation-09"
)

const (
	storyContent       = "content-ugc-7788"
	concurrencyWriters = 64
)

var failures int

func check(condition bool, format string, args ...any) {
	if !condition {
		failures++
		fmt.Printf("  ✗ ASSERT FAIL: "+format+"\n", args...)
	}
}

func expectErr(err, target error, label string) {
	if !errors.Is(err, target) {
		failures++
		fmt.Printf("  ✗ %s: want errors.Is %v, got %v\n", label, target, err)
	}
}

func snapshotOrFail(l *impl.ModerationOverturnLineage, label string) []byte {
	payload, err := l.Snapshot()
	if err != nil {
		failures++
		fmt.Printf("  ✗ snapshot %s: %v\n", label, err)
	}
	return payload
}

// printPointerTable renders the current-pointer vs node-seq mapping as markdown.
func printPointerTable(l *impl.ModerationOverturnLineage, contentID string, caseIDs []string) {
	fmt.Println()
	fmt.Println("当前指针与节点序号对照表（markdown）:")
	fmt.Println()
	fmt.Println("| 案件 | 内容 | 节点序号 | 节点ID | 类型 | 结论 | 已推翻 | 指向当前 |")
	fmt.Println("| --- | --- | ---: | --- | --- | --- | --- | --- |")
	for _, caseID := range caseIDs {
		lineage, err := l.Lineage(caseID)
		if err != nil {
			failures++
			fmt.Printf("  ✗ lineage %s: %v\n", caseID, err)
			continue
		}
		current, err := l.CurrentDecision(caseID)
		if err != nil {
			failures++
			fmt.Printf("  ✗ current %s: %v\n", caseID, err)
			continue
		}
		for _, node := range lineage {
			marked := "否"
			if node.Overturned {
				marked = "是"
			}
			pointer := ""
			if node.Seq == current.Seq && node.NodeID == current.NodeID {
				pointer = "**是**"
			}
			fmt.Printf("| %s | %s | %d | `%s` | %s | %s | %s | %s |\n",
				caseID, contentID, node.Seq, node.NodeID, node.Kind, node.Outcome, marked, pointer)
		}
	}
	fmt.Println()
}

// runStory reproduces the meeting-minutes incident: one content, two cases;
// overturning case-jia must not touch case-yi; stale-node appeals are rejected.
func runStory() (*impl.ModerationOverturnLineage, []byte) {
	fmt.Println("[1] 会议纪要双案场景：同一段内容挂甲(下架)/乙(限流)两案")
	l := impl.NewModerationOverturnLineage()

	if err := l.OpenCase("case-jia", storyContent, "jia-original", "remove"); err != nil {
		failures++
		fmt.Println("  ✗ open case-jia:", err)
	}
	if err := l.OpenCase("case-yi", storyContent, "yi-original", "limit"); err != nil {
		failures++
		fmt.Println("  ✗ open case-yi:", err)
	}
	check(reflect.DeepEqual(l.Cases(storyContent), []string{"case-jia", "case-yi"}),
		"Cases(%s) open order = %v", storyContent, l.Cases(storyContent))
	check(len(l.Cases("content-other")) == 0, "unrelated content must have no cases")

	expectErr(l.OpenCase("case-jia", "content-again", "dup-node", "warn"),
		impl.ErrCaseExists, "duplicate case id")

	appealJiaBefore, err := l.FileAppeal("case-jia", "jia-original", "ap-jia-filed-before")
	check(err == nil && appealJiaBefore.Status == impl.AppealPending &&
		appealJiaBefore.NodeID == "jia-original" && appealJiaBefore.CaseID == "case-jia",
		"appeal on jia original accepted: %+v err=%v", appealJiaBefore, err)
	_, err = l.FileAppeal("case-yi", "yi-original", "ap-yi-1")
	check(err == nil, "appeal on yi original accepted: %v", err)

	// The meeting overturns case-jia only.
	overturnNode, err := l.Overturn("case-jia", "jia-overturn", "restore")
	check(err == nil, "overturn case-jia: %v", err)
	check(overturnNode.Seq == 2 && overturnNode.Kind == impl.DecisionOverturn &&
		overturnNode.NodeID == "jia-overturn" && !overturnNode.Overturned,
		"new overturn node is seq2 current-kind and not self-marked: %+v", overturnNode)

	currentJia, err := l.CurrentDecision("case-jia")
	check(err == nil && currentJia.NodeID == "jia-overturn" && currentJia.Seq == 2,
		"jia pointer now on overturn node: %+v err=%v", currentJia, err)
	lineageJia, _ := l.Lineage("case-jia")
	check(len(lineageJia) == 2, "jia lineage length = %d", len(lineageJia))
	check(lineageJia[0].NodeID == "jia-original" && lineageJia[0].Outcome == "remove" &&
		lineageJia[0].Kind == impl.DecisionOriginal && lineageJia[0].Seq == 1 &&
		lineageJia[0].Overturned, "jia original kept in place with conclusion unchanged + overturned flag: %+v", lineageJia[0])
	check(!lineageJia[1].Overturned, "jia overturn node must carry no overturned flag")

	// Multi-case isolation: case-yi chain, pointer and appeals stay untouched.
	currentYi, err := l.CurrentDecision("case-yi")
	check(err == nil && currentYi.NodeID == "yi-original" && currentYi.Seq == 1 &&
		!currentYi.Overturned && currentYi.Outcome == "limit",
		"case-yi current untouched by jia overturn: %+v", currentYi)
	lineageYi, _ := l.Lineage("case-yi")
	check(len(lineageYi) == 1 && lineageYi[0].NodeID == "yi-original",
		"case-yi lineage still only original: %+v", lineageYi)
	appealsYi := l.Appeals("case-yi")
	check(len(appealsYi) == 1 && appealsYi[0].AppealID == "ap-yi-1" &&
		appealsYi[0].NodeID == "yi-original" && appealsYi[0].Status == impl.AppealPending,
		"case-yi appeals untouched: %+v", appealsYi)
	appealsJia := l.Appeals("case-jia")
	check(len(appealsJia) == 1 && appealsJia[0].NodeID == "jia-original",
		"jia pre-overturn appeal keeps source node jia-original: %+v", appealsJia)

	// Compliance question 2: an appeal against the node overturned months ago
	// must not flow (ErrAppealStale).
	_, err = l.FileAppeal("case-jia", "jia-original", "ap-stale-three-months")
	expectErr(err, impl.ErrAppealStale, "appeal on overturned jia node")
	_, err = l.FileAppeal("case-jia", "no-such-node", "ap-unknown-node")
	expectErr(err, impl.ErrAppealStale, "appeal on unknown node id is stale")
	_, err = l.FileAppeal("case-missing", "any", "ap-unknown-case")
	expectErr(err, impl.ErrCaseUnknown, "appeal on unknown case")

	// The current overturn node is appealable and records its source node.
	appealCurrent, err := l.FileAppeal("case-jia", "jia-overturn", "ap-jia-current")
	check(err == nil && appealCurrent.Status == impl.AppealPending &&
		appealCurrent.NodeID == "jia-overturn", "appeal on jia current node: %+v %v", appealCurrent, err)
	appealsJiaAfter := l.Appeals("case-jia")
	check(len(appealsJiaAfter) == 2, "jia appeals count = %d", len(appealsJiaAfter))
	check(appealsJiaAfter[0].NodeID == "jia-original" && appealsJiaAfter[1].NodeID == "jia-overturn",
		"appeal records distinguish source nodes: %+v", appealsJiaAfter)

	// Review uphold on case-yi: append a review record; the confirmed original
	// stays the single current disposition.
	upheldNode, err := l.Review("case-yi", "yi-review-uphold", true, "limit")
	check(err == nil && upheldNode.Kind == impl.DecisionReview && upheldNode.Seq == 2 &&
		upheldNode.NodeID == "yi-review-uphold", "yi uphold review node: %+v %v", upheldNode, err)
	currentYiAfterUphold, _ := l.CurrentDecision("case-yi")
	check(currentYiAfterUphold.NodeID == "yi-original" && currentYiAfterUphold.Seq == 1,
		"uphold keeps previous effective pointer: %+v", currentYiAfterUphold)
	lineageYiAfterUphold, _ := l.Lineage("case-yi")
	check(len(lineageYiAfterUphold) == 2 && !lineageYiAfterUphold[0].Overturned &&
		lineageYiAfterUphold[1].Seq == 2 && lineageYiAfterUphold[1].Kind == impl.DecisionReview,
		"yi lineage after uphold is append-only contiguous: %+v", lineageYiAfterUphold)
	_, err = l.FileAppeal("case-yi", "yi-original", "ap-yi-2")
	check(err == nil, "appeal on still-current yi original accepted: %v", err)
	_, err = l.FileAppeal("case-yi", "yi-review-uphold", "ap-yi-review-record")
	expectErr(err, impl.ErrAppealStale, "appeal on non-current review record")

	// Returned snapshots must be isolated from caller mutation.
	currentJia.NodeID = "MUTATED-CURRENT"
	lineageJia[0].Outcome = "MUTATED-OUTCOME"
	currentJiaFresh, _ := l.CurrentDecision("case-jia")
	lineageJiaFresh, _ := l.Lineage("case-jia")
	check(currentJiaFresh.NodeID == "jia-overturn", "mutating returned CurrentDecision leaked: %+v", currentJiaFresh)
	check(lineageJiaFresh[0].Outcome == "remove", "mutating returned Lineage leaked: %+v", lineageJiaFresh[0])

	printPointerTable(l, storyContent, []string{"case-jia", "case-yi"})

	payload := snapshotOrFail(l, "story")
	return l, payload
}

// runConcurrency hammers one case with concurrent reversal reviews while
// readers continuously scan the lineage and pointer.
func runConcurrency() (*impl.ModerationOverturnLineage, []byte) {
	fmt.Println("[2] 并发复审同一案件：64 个并发推翻 + 8 个并发读 goroutine")
	l := impl.NewModerationOverturnLineage()
	const caseID = "case-conc"
	const contentID = "content-conc"
	if err := l.OpenCase(caseID, contentID, "conc-original", "remove"); err != nil {
		failures++
		fmt.Println("  ✗ open conc case:", err)
	}

	const readers = 8
	start := make(chan struct{})
	stopReaders := make(chan struct{})

	var writerWG, readerWG sync.WaitGroup
	var errMu sync.Mutex
	var concurrentErrs []error
	report := func(err error) {
		if err != nil {
			errMu.Lock()
			concurrentErrs = append(concurrentErrs, err)
			errMu.Unlock()
		}
	}

	for i := 0; i < concurrencyWriters; i++ {
		writerWG.Add(1)
		go func(index int) {
			defer writerWG.Done()
			<-start
			_, err := l.Review(caseID, fmt.Sprintf("conc-node-%03d", index), false, "restore")
			report(err)
		}(i)
	}
	for r := 0; r < readers; r++ {
		readerWG.Add(1)
		go func() {
			defer readerWG.Done()
			<-start
			for {
				select {
				case <-stopReaders:
					return
				default:
				}
				// Current first, then lineage: append-only monotonic pointer
				// makes the cross-call check safe under interleaving writers.
				current, err := l.CurrentDecision(caseID)
				if err != nil {
					report(err)
					return
				}
				lineage, err := l.Lineage(caseID)
				if err != nil {
					report(err)
					return
				}
				for index, node := range lineage {
					if node.Seq != index+1 || node.CaseID != caseID {
						report(fmt.Errorf("reader saw broken lineage at %d: %+v", index, node))
						return
					}
				}
				if current.Seq < 1 || current.Seq > len(lineage) ||
					current.NodeID != lineage[current.Seq-1].NodeID {
					report(fmt.Errorf("reader saw pointer/lineage mismatch current=%+v lineageLen=%d", current, len(lineage)))
					return
				}
				if cases := l.Cases(contentID); !reflect.DeepEqual(cases, []string{caseID}) {
					report(fmt.Errorf("reader saw content index drift: %v", cases))
					return
				}
			}
		}()
	}

	close(start)
	writerWG.Wait()
	close(stopReaders)
	readerWG.Wait()

	check(len(concurrentErrs) == 0, "concurrent goroutine errors: %v", concurrentErrs)

	lineage, err := l.Lineage(caseID)
	check(err == nil, "conc lineage read: %v", err)
	check(len(lineage) == concurrencyWriters+1, "conc lineage length = %d, want %d", len(lineage), concurrencyWriters+1)
	seenNodeIDs := make(map[string]struct{}, len(lineage))
	for index, node := range lineage {
		check(node.Seq == index+1, "conc seq not contiguous at index %d: %+v", index, node)
		_, duplicate := seenNodeIDs[node.NodeID]
		check(!duplicate, "duplicate node id %s", node.NodeID)
		seenNodeIDs[node.NodeID] = struct{}{}
	}
	current, err := l.CurrentDecision(caseID)
	check(err == nil, "conc current read: %v", err)
	check(current.Seq == concurrencyWriters+1 && current.NodeID == lineage[len(lineage)-1].NodeID,
		"single final pointer must equal highest seq node: current=%+v last=%+v", current, lineage[len(lineage)-1])
	check(current.Kind == impl.DecisionOverturn, "final current kind = %s", current.Kind)
	for index := 0; index < len(lineage)-1; index++ {
		check(lineage[index].Overturned, "seq %d should be marked overturned by the next reversal", lineage[index].Seq)
	}
	check(!lineage[len(lineage)-1].Overturned, "latest overturn node must remain effective (not overturned)")
	fmt.Printf("  并发结果：谱系 %d 个节点，序号 1..%d 连续且唯一；唯一指针 → seq %d (`%s`)\n",
		len(lineage), len(lineage), current.Seq, current.NodeID)

	return l, snapshotOrFail(l, "concurrency")
}

// runSnapshotRestart verifies pointer/lineage/flags/appeals survive restart
// and corrupt payloads never produce a half-restored store.
func runSnapshotRestart(story *impl.ModerationOverturnLineage, storyPayload []byte,
	conc *impl.ModerationOverturnLineage, concPayload []byte) {
	fmt.Println("[3] 快照/重启：故事双案库恢复后指针与谱系一致")
	restored := impl.NewModerationOverturnLineage()
	if err := restored.Restore(storyPayload); err != nil {
		failures++
		fmt.Println("  ✗ restore story snapshot:", err)
		return
	}
	check(reflect.DeepEqual(restored.Cases(storyContent), []string{"case-jia", "case-yi"}),
		"restored content case order = %v", restored.Cases(storyContent))
	for _, caseID := range []string{"case-jia", "case-yi"} {
		oldLineage, _ := story.Lineage(caseID)
		newLineage, err := restored.Lineage(caseID)
		check(err == nil && reflect.DeepEqual(oldLineage, newLineage),
			"restored lineage mismatch for %s: old=%+v new=%+v err=%v", caseID, oldLineage, newLineage, err)
		oldCurrent, _ := story.CurrentDecision(caseID)
		newCurrent, err := restored.CurrentDecision(caseID)
		check(err == nil && reflect.DeepEqual(oldCurrent, newCurrent),
			"restored current mismatch for %s: old=%+v new=%+v", caseID, oldCurrent, newCurrent)
		oldAppeals := story.Appeals(caseID)
		newAppeals := restored.Appeals(caseID)
		check(reflect.DeepEqual(oldAppeals, newAppeals),
			"restored appeals mismatch for %s: old=%+v new=%+v", caseID, oldAppeals, newAppeals)
	}
	currentJia, _ := restored.CurrentDecision("case-jia")
	check(currentJia.NodeID == "jia-overturn" && currentJia.Seq == 2,
		"restored jia pointer = %+v", currentJia)
	currentYi, _ := restored.CurrentDecision("case-yi")
	check(currentYi.NodeID == "yi-original" && currentYi.Seq == 1,
		"restored yi pointer = %+v", currentYi)
	lineageJia, _ := restored.Lineage("case-jia")
	check(lineageJia[0].Overturned, "restored jia original overturned flag lost")
	printPointerTable(restored, storyContent, []string{"case-jia", "case-yi"})

	fmt.Println("[4] 损坏/不一致载荷 → ErrInvalidSnapshot，且不恢复出半条谱系")
	badPayloads := [][]byte{
		[]byte("not-a-lineage"),
		[]byte("{not-json"),
		[]byte(`{"version":2,"cases":[],"contents":{}}`),
		[]byte(`{"version":1,"cases":[{"caseId":"ghost","contentId":"c","currentSeq":1,"nodes":[{"NodeID":"n","CaseID":"ghost","Kind":"original","Outcome":"x","Seq":1}]}],"contents":{}}`),
		[]byte(`{"version":1,"cases":[],"contents":{"c":["ghost"]}}`),
		[]byte(`{"version":1,"cases":[{"caseId":"c1","contentId":"c","currentSeq":3,"nodes":[{"NodeID":"n1","CaseID":"c1","Kind":"original","Outcome":"x","Seq":1}]}],"contents":{"c":["c1"]}}`),
	}
	for index, bad := range badPayloads {
		expectErr(restored.Restore(bad), impl.ErrInvalidSnapshot,
			fmt.Sprintf("corrupt payload #%d (%s)", index+1, string(bad)))
	}
	afterBad, err := restored.CurrentDecision("case-jia")
	check(err == nil && afterBad.NodeID == "jia-overturn",
		"state after failed restores must remain intact: %+v err=%v", afterBad, err)
	lineageAfterBad, _ := restored.Lineage("case-jia")
	check(len(lineageAfterBad) == 2 && lineageAfterBad[0].Overturned,
		"failed restore must not leave half lineage: %+v", lineageAfterBad)

	fresh := impl.NewModerationOverturnLineage()
	expectErr(fresh.Restore([]byte("not-a-lineage")), impl.ErrInvalidSnapshot, "fresh store rejects garbage")
	check(len(fresh.Cases(storyContent)) == 0, "fresh store stays empty after failed restore")

	fmt.Println("[5] 并发库快照重启后的指针/序号一致性")
	restoredConc := impl.NewModerationOverturnLineage()
	if err := restoredConc.Restore(concPayload); err != nil {
		failures++
		fmt.Println("  ✗ restore conc snapshot:", err)
		return
	}
	check(reflect.DeepEqual(restoredConc.Cases("content-conc"), []string{"case-conc"}),
		"restored conc content index = %v", restoredConc.Cases("content-conc"))
	concLineage, err := restoredConc.Lineage("case-conc")
	check(err == nil && len(concLineage) == concurrencyWriters+1,
		"restored conc lineage len = %d err=%v", len(concLineage), err)
	concCurrent, err := restoredConc.CurrentDecision("case-conc")
	check(err == nil && concCurrent.Seq == concurrencyWriters+1 &&
		concCurrent.NodeID == concLineage[len(concLineage)-1].NodeID,
		"restored conc pointer = %+v", concCurrent)
	for index, node := range concLineage {
		check(node.Seq == index+1, "restored conc seq gap at %d", index)
	}
	for index := 0; index < len(concLineage)-1; index++ {
		check(concLineage[index].Overturned, "restored conc seq %d overturned flag", concLineage[index].Seq)
	}
	check(!concLineage[len(concLineage)-1].Overturned, "restored conc latest node effective")
	fmt.Printf("  重启后并发库：唯一指针 → seq %d (`%s`)，谱系长度 %d，已推翻节点 %d 个，标记全部一致\n",
		concCurrent.Seq, concCurrent.NodeID, len(concLineage), concurrencyWriters)

	// Restored store is usable: a new overturn after restart keeps chain contiguous.
	next, err := restoredConc.Overturn("case-conc", "post-restart-node", "keep")
	check(err == nil && next.Seq == concurrencyWriters+2, "post-restart append continues seq: %+v %v", next, err)
	postCurrent, _ := restoredConc.CurrentDecision("case-conc")
	check(postCurrent.NodeID == "post-restart-node" && postCurrent.Seq == concurrencyWriters+2,
		"post-restart pointer advances: %+v", postCurrent)
}

func main() {
	story, storyPayload := runStory()
	conc, concPayload := runConcurrency()
	runSnapshotRestart(story, storyPayload, conc, concPayload)

	fmt.Println()
	fmt.Println("合规两问结论：")
	fmt.Println("  Q1 推翻改了哪条链：仅 case-jia 的谱系（jia-original#1[remove,已推翻] → jia-overturn#2[restore,当前]）；")
	fmt.Println("     case-yi 同内容挂案但链与指针完全未动（yi-original#1[limit,当前]，维持复审记录 #2 不移动指针）。")
	fmt.Println("  Q2 旧节点能否申诉：不能。FileAppeal 仅受理当前指针节点，对 jia-original 等旧节点返回 ErrAppealStale；")
	fmt.Println("     重启后指针、序号、已推翻标记与申诉来源节点全部一致，损坏快照返回 ErrInvalidSnapshot 且无半条谱系。")

	if failures == 0 {
		fmt.Println("\n==== VERIFY RESULT: ALL SELF-CHECKS PASSED ====")
		os.Exit(0)
	}
	fmt.Printf("\n==== VERIFY RESULT: %d CHECK(S) FAILED ====\n", failures)
	os.Exit(1)
}
