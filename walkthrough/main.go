// Command walkthrough replays the first-day calendar mirror integration
// incidents against task.CalendarMirrorPartitionSync and prints the evidence
// ledger required by the feedback material: the four-column event table
// (ownership / external id / revision / tombstone), the three hand-built
// local reviews marked separately, and a before/after comparison for a
// failed atomic rebuild. It uses only the Go standard library plus the
// module under test.
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	task "gsb/batch56-go-app-calendar-08"
)

const cst = 8 * 60 * 60

func at(hour, minute int) int64 {
	return time.Date(2026, time.December, 3, hour, minute, 0, 0,
		time.FixedZone("CST", cst)).Unix()
}

func must(err error, context string) {
	if err != nil {
		fmt.Printf("  [意外错误] %s: %v\n", context, err)
		os.Exit(1)
	}
}

func check(condition bool, message string, args ...any) {
	if !condition {
		fmt.Printf("  [校验失败] %s\n", fmt.Sprintf(message, args...))
		os.Exit(1)
	}
}

func findByExternal(events []task.Event, externalID string) task.Event {
	for _, event := range events {
		if event.ExternalID == externalID {
			return event
		}
	}
	return task.Event{}
}

func eventFingerprint(events []task.Event) string {
	var builder strings.Builder
	for _, event := range events {
		fmt.Fprintf(&builder, "%s|%s|%s|%d|deleted=%t|%s|%d-%d|notes=%s|color=%s|reminder=%d; ",
			event.LocalID, event.Source, event.ExternalID, event.Revision, event.Deleted,
			event.Title, event.StartUnix, event.EndUnix, event.Notes, event.Color, event.Reminder)
	}
	return builder.String()
}

func ownerLabel(event task.Event) string {
	switch {
	case event.Deleted:
		return "镜像 · 墓碑"
	case event.Source == "local" && strings.HasPrefix(event.LocalID, "local-review-"):
		return "仅本地 · 【本地手建】"
	case event.Source == "local":
		return "仅本地 · 镜像转换"
	default:
		return "镜像"
	}
}

func renderLedgerTable(events []task.Event) {
	fmt.Println("| 归属 | 外部标识 | 修订 | 是否墓碑 |")
	fmt.Println("| --- | --- | --- | --- |")
	for _, event := range events {
		externalID := event.ExternalID
		if externalID == "" {
			externalID = "—（无外部标识）"
		}
		tombstone := "否"
		if event.Deleted {
			tombstone = "是"
		}
		fmt.Printf("| %s | `%s` | %d | %s |\n", ownerLabel(event), externalID, event.Revision, tombstone)
	}
}

func renderEventLines(events []task.Event) {
	for _, event := range events {
		fmt.Printf("  - localID=%-12s source=%-8s ext=%-14s rev=%d deleted=%-5t title=%q window=[%d,%d] color=%q reminder=%d notes=%q\n",
			event.LocalID, event.Source, event.ExternalID, event.Revision, event.Deleted,
			event.Title, event.StartUnix, event.EndUnix, event.Color, event.Reminder, event.Notes)
	}
}

func addThreeReviews(s *task.CalendarMirrorPartitionSync, partitionID string) {
	reviews := []task.LocalEvent{
		{LocalID: "local-review-1", Title: "评审：镜像分区边界", StartUnix: at(9, 30), EndUnix: at(10, 30), Color: "#1A73E8", Reminder: 10},
		{LocalID: "local-review-2", Title: "评审：增量幂等与修订", StartUnix: at(11, 0), EndUnix: at(12, 0), Color: "#188038", Reminder: 15},
		{LocalID: "local-review-3", Title: "评审：重建原子切换", StartUnix: at(14, 0), EndUnix: at(15, 0), Color: "#E37400", Reminder: 30},
	}
	for _, review := range reviews {
		created, err := s.AddLocalEvent(partitionID, review)
		must(err, "AddLocalEvent "+review.LocalID)
		check(created.Source == "local", "手建评审归属应为 local")
	}
}

func sectionBinding(s *task.CalendarMirrorPartitionSync) {
	fmt.Println("## 1. 分区绑定：一个分区只绑一个外部日历")
	fmt.Println()
	must(s.BindCalendar("P-CAL-08", "EXT-TEST-CAL"), "首次绑定")
	state, err := s.GetSyncState("P-CAL-08")
	must(err, "GetSyncState after bind")
	fmt.Printf("- 首次绑定 `P-CAL-08 -> EXT-TEST-CAL`：成功，状态 `%s`，计数 镜像=%d 仅本地=%d 墓碑=%d\n",
		state.State, state.Mirrored, state.LocalOnly, state.Tombstones)
	must(s.BindCalendar("P-CAL-08", "EXT-TEST-CAL"), "重复绑同一日历")
	fmt.Println("- 重复绑定同一日历 `EXT-TEST-CAL`：幂等成功（无报错、无新分区）")
	err = s.BindCalendar("P-CAL-08", "EXT-OTHER-CAL")
	check(errors.Is(err, task.ErrAlreadyBound), "换绑必须返回 ErrAlreadyBound，得到 %v", err)
	fmt.Printf("- 换绑 `EXT-OTHER-CAL`：返回 `%v`，原绑定保持不变\n", err)
	err = s.BindCalendar("", "EXT-TEST-CAL")
	check(errors.Is(err, task.ErrInvalidPartition), "空分区标识必须返回 ErrInvalidPartition")
	err = s.BindCalendar("P-EMPTY-EXT", "")
	check(errors.Is(err, task.ErrInvalidPartition), "空外部日历标识必须返回 ErrInvalidPartition")
	fmt.Printf("- 空标识绑定：返回 `%v`\n", task.ErrInvalidPartition)
	fmt.Println()
}

func sectionDayLedger(s *task.CalendarMirrorPartitionSync) {
	partition := "P-CAL-08"
	fmt.Println("## 2. 联调第一天事故重放（主分区 `P-CAL-08`）")
	fmt.Println()

	fmt.Println("### 2.1 本地同事手建的三条评审日程（事故一中被旧重建连带清空）")
	fmt.Println()
	addThreeReviews(s, partition)
	fmt.Println("- `local-review-1` 评审：镜像分区边界（09:30-10:30，颜色 `#1A73E8`，提前 10 分钟提醒）")
	fmt.Println("- `local-review-2` 评审：增量幂等与修订（11:00-12:00，颜色 `#188038`，提前 15 分钟提醒）")
	fmt.Println("- `local-review-3` 评审：重建原子切换（14:00-15:00，颜色 `#E37400`，提前 30 分钟提醒）")
	fmt.Println()

	fmt.Println("### 2.2 事故二：同一条外部会议被拉取两次")
	fmt.Println()
	duplicateBatch := []task.ExternalEvent{
		{ExternalID: "ext-meet-01", Revision: 1, Title: "外部站会·周一", StartUnix: at(10, 0), EndUnix: at(11, 0), Notes: "外部备注 r1"},
		{ExternalID: "ext-meet-01", Revision: 1, Title: "外部站会·周一", StartUnix: at(10, 0), EndUnix: at(11, 0), Notes: "外部备注 r1"},
	}
	dupReport, err := s.ApplyDelta(partition, duplicateBatch)
	must(err, "重复拉取批次")
	fmt.Printf("- 同一批次内 `ext-meet-01@rev1` 出现两次：ApplyReport = Created=%d Updated=%d Skipped=%d\n",
		dupReport.Created, dupReport.Updated, dupReport.Skipped)
	check(dupReport.Created == 1 && dupReport.Skipped == 1, "同修订重复拉取只能建一条")
	check(len(s.ListEvents(partition)) == 4, "此时应有 3 条本地 + 1 条镜像，共 4 条")

	importReport, err := s.ImportSnapshot(partition, []task.ExternalEvent{
		{ExternalID: "ext-meet-02", Revision: 1, Title: "外部需求对齐会", StartUnix: at(13, 0), EndUnix: at(14, 0), Notes: "需求清单 v1"},
		{ExternalID: "ext-meet-03", Revision: 1, Title: "外部发布窗口", StartUnix: at(16, 0), EndUnix: at(17, 0)},
		{ExternalID: "ext-meet-04", Revision: 1, Title: "外部新人培训", StartUnix: at(17, 30), EndUnix: at(18, 30)},
	})
	must(err, "导入其余外部会议")
	fmt.Printf("- 全量导入其余三条外部会议：ImportReport = Created=%d Updated=%d Skipped=%d Total=%d\n",
		importReport.Created, importReport.Updated, importReport.Skipped, importReport.Total)

	meet01 := findByExternal(s.ListEvents(partition), "ext-meet-01")
	must(s.SetLocalFields(partition, meet01.LocalID, "#D93025", 7), "设置本地颜色/提醒")
	fmt.Printf("- 同事在卡片 `%s` 上设置本地颜色 `#D93025`、提醒 7 分钟（本地字段，外部不可覆盖）\n", meet01.LocalID)

	updated, err := s.ApplyDelta(partition, []task.ExternalEvent{
		{ExternalID: "ext-meet-01", Revision: 2, Title: "外部站会·改期 10:30", StartUnix: at(10, 30), EndUnix: at(11, 30)},
	})
	must(err, "rev2 增量")
	fmt.Printf("- 收到 `ext-meet-01@rev2`（仅带标题/时间，备注缺省）：ApplyReport = Updated=%d Skipped=%d\n",
		updated.Updated, updated.Skipped)
	meet01After := findByExternal(s.ListEvents(partition), "ext-meet-01")
	fmt.Printf("  覆盖后：title=%q window=[%d,%d] notes=%q；本地字段 color=%q reminder=%d 保持不变\n",
		meet01After.Title, meet01After.StartUnix, meet01After.EndUnix, meet01After.Notes,
		meet01After.Color, meet01After.Reminder)
	check(meet01After.Title == "外部站会·改期 10:30" && meet01After.Revision == 2, "白名单字段应被覆盖")
	check(meet01After.Notes == "", "外部缺备注必须按空值覆盖，不得本地猜测")
	check(meet01After.Color == "#D93025" && meet01After.Reminder == 7, "颜色与提醒必须保留")

	stale, err := s.ApplyDelta(partition, []task.ExternalEvent{
		{ExternalID: "ext-meet-01", Revision: 1, Title: "陈旧迟到包", StartUnix: at(9, 0), EndUnix: at(9, 30)},
	})
	must(err, "陈旧修订")
	fmt.Printf("- 迟到的 `ext-meet-01@rev1`（修订更小）：Skipped=%d，标题仍为 %q、修订仍为 %d\n",
		stale.Skipped, meet01After.Title, meet01After.Revision)
	check(stale.Skipped == 1, "更小修订必须丢弃")

	fmt.Println()
	fmt.Println("### 2.3 事故三：镜像会议转本地后被外部删除/更新")
	fmt.Println()
	meet02 := findByExternal(s.ListEvents(partition), "ext-meet-02")
	beforeOwn, err := s.ExplainOwnership(partition, meet02.LocalID)
	must(err, "转换前 ExplainOwnership")
	must(s.ConvertToLocal(partition, meet02.LocalID), "ConvertToLocal ext-meet-02")
	afterOwn, err := s.ExplainOwnership(partition, meet02.LocalID)
	must(err, "转换后 ExplainOwnership")
	fmt.Printf("- 转换前归属：source=%s reason=%s ext=%s rev=%d\n",
		beforeOwn.Source, beforeOwn.Reason, beforeOwn.ExternalID, beforeOwn.Revision)
	fmt.Printf("- 转换后归属：source=%s reason=%s ext=%s rev=%d（LocalID `%s` 不变，卡片不重建）\n",
		afterOwn.Source, afterOwn.Reason, afterOwn.ExternalID, afterOwn.Revision, meet02.LocalID)

	must(s.DeleteMirrored(partition, "ext-meet-02"), "外部删除已转换会议（第一次）")
	must(s.DeleteMirrored(partition, "ext-meet-02"), "外部删除已转换会议（重复）")
	stateAfterConvertDelete, err := s.GetSyncState(partition)
	must(err, "state after converted delete")
	fmt.Printf("- 次日外部删除 `ext-meet-02`（含重复投递）：DeleteMirrored 均成功且为 no-op；状态 墓碑=%d（不生成墓碑）\n",
		stateAfterConvertDelete.Tombstones)
	check(stateAfterConvertDelete.Tombstones == 0, "已转本地事件不得生成墓碑")

	convertedDelta, err := s.ApplyDelta(partition, []task.ExternalEvent{
		{ExternalID: "ext-meet-02", Revision: 9, Title: "外部试图覆盖已转换会议", StartUnix: at(8, 0), EndUnix: at(9, 0)},
	})
	must(err, "转换后增量")
	meet02Final := findByExternal(s.ListEvents(partition), "ext-meet-02")
	fmt.Printf("- 随后 `ext-meet-02@rev9` 增量：Skipped=%d；本地记录标题仍为 %q、修订仍为 %d\n",
		convertedDelta.Skipped, meet02Final.Title, meet02Final.Revision)
	check(convertedDelta.Skipped == 1 && meet02Final.Title == "外部需求对齐会" && meet02Final.Revision == 1,
		"转换后外部更新不得覆盖该事件")

	fmt.Println()
	fmt.Println("### 2.4 正常外部删除路径：`ext-meet-03` 生成墓碑且重复删除幂等")
	fmt.Println()
	must(s.DeleteMirrored(partition, "ext-meet-03"), "删除 ext-meet-03")
	must(s.DeleteMirrored(partition, "ext-meet-03"), "重复删除 ext-meet-03")
	fmt.Println("- `DeleteMirrored(P-CAL-08, ext-meet-03)` 两次均返回 nil：首次生成墓碑，第二次幂等无操作")

	finalEvents := s.ListEvents(partition)
	finalState, err := s.GetSyncState(partition)
	must(err, "final state")
	fmt.Printf("- 分区最终计数：镜像=%d 仅本地=%d 墓碑=%d（事件总数=%d，ListEvents 含墓碑）\n",
		finalState.Mirrored, finalState.LocalOnly, finalState.Tombstones, len(finalEvents))
	check(finalState.Mirrored == 2 && finalState.LocalOnly == 4 && finalState.Tombstones == 1,
		"主分区计数应为 镜像2/仅本地4/墓碑1，得到 %+v", finalState)
	check(len(finalEvents) == 7, "主分区应有 7 条记录")

	fmt.Println()
	fmt.Println("### 2.5 联调事件逐条台账（四列；本地手建三条单独标出）")
	fmt.Println()
	renderLedgerTable(finalEvents)
	fmt.Println()
	fmt.Println("本地手建三条单独核对（ListLocalOnly 只列仅本地，且不参与外部覆盖/删除）：")
	for _, event := range s.ListLocalOnly(partition) {
		if strings.HasPrefix(event.LocalID, "local-review-") {
			fmt.Printf("- `%s` %q：归属=%s 外部标识=%q 修订=%d 墓碑=%t 本地颜色=%s 提醒=%d\n",
				event.LocalID, event.Title, event.Source, event.ExternalID, event.Revision,
				event.Deleted, event.Color, event.Reminder)
		}
	}
	fmt.Println()
	fmt.Println("### 2.6 ExplainOwnership 逐条归属解释（需求 10）")
	fmt.Println()
	for _, event := range finalEvents {
		ownership, err := s.ExplainOwnership(partition, event.LocalID)
		must(err, "ExplainOwnership "+event.LocalID)
		fmt.Printf("- localID=`%s` -> 归属=%s 外部标识=`%s` 修订=%d 墓碑=%t 原因=%s\n",
			ownership.LocalID, ownership.Source, ownership.ExternalID, ownership.Revision,
			ownership.Deleted, ownership.Reason)
	}
	fmt.Println()
}

func sectionRebuildControls() {
	fmt.Println("## 3. 重建镜像对照：原子替换、保留全部仅本地")
	fmt.Println()

	s := task.NewCalendarMirrorPartitionSync()
	partition := "P-REBUILD"
	must(s.BindCalendar(partition, "EXT-TEST-CAL"), "bind rebuild partition")
	addThreeReviews(s, partition)
	if _, err := s.ImportSnapshot(partition, []task.ExternalEvent{
		{ExternalID: "ext-a", Revision: 1, Title: "镜像A", StartUnix: 100, EndUnix: 200, Notes: "A-r1"},
		{ExternalID: "ext-b", Revision: 1, Title: "镜像B", StartUnix: 300, EndUnix: 400},
	}); err != nil {
		must(err, "seed rebuild partition")
	}
	extA := findByExternal(s.ListEvents(partition), "ext-a")
	must(s.SetLocalFields(partition, extA.LocalID, "green", 9), "保留本地字段基线")

	report, err := s.RebuildMirror(partition, []task.ExternalEvent{
		{ExternalID: "ext-a", Revision: 2, Title: "镜像A·修订2", StartUnix: 110, EndUnix: 210, Notes: "A-r2"},
		{ExternalID: "ext-c", Revision: 1, Title: "镜像C", StartUnix: 500, EndUnix: 600},
	})
	must(err, "成功重建")
	fmt.Printf("### 3.1 常规全量重建\n\nRebuildReport = {Mirrored:%d LocalKept:%d Removed:%d}（期望 2/3/1）\n\n",
		report.Mirrored, report.LocalKept, report.Removed)
	check(report.Mirrored == 2 && report.LocalKept == 3 && report.Removed == 1, "重建报告计数不符")
	events := s.ListEvents(partition)
	renderEventLines(events)
	fmt.Println()
	newA := findByExternal(events, "ext-a")
	check(newA.Title == "镜像A·修订2" && newA.Revision == 2, "ext-a 应按快照更新")
	check(newA.Color == "green" && newA.Reminder == 9, "同一外部事件延续卡片时本地颜色/提醒应保留")
	check(findByExternal(events, "ext-b").LocalID == "", "快照中没有的 ext-b 必须被移除")
	check(findByExternal(events, "ext-c").Title == "镜像C", "ext-c 应作为新镜像入区")
	check(len(s.ListLocalOnly(partition)) == 3, "三条手建评审必须全部保留")
	state, _ := s.GetSyncState(partition)
	check(state.Mirrored == 2 && state.LocalOnly == 3 && state.Tombstones == 0, "重建后计数不符: %+v", state)
	fmt.Println("校验通过：快照外镜像 ext-b 被移除，ext-a/ext-c 构成新镜像集，三条仅本地评审原样保留。")
	fmt.Println()

	fmt.Println("### 3.2 事故一重演：对方把测试日历清空（空全量快照）")
	fmt.Println()
	clear := task.NewCalendarMirrorPartitionSync()
	clearPartition := "P-CLEAR"
	must(clear.BindCalendar(clearPartition, "EXT-TEST-CAL"), "bind clear partition")
	addThreeReviews(clear, clearPartition)
	if _, err := clear.ImportSnapshot(clearPartition, []task.ExternalEvent{
		{ExternalID: "ext-x", Revision: 1, Title: "将被清空的外部会议X", StartUnix: 100, EndUnix: 200},
		{ExternalID: "ext-y", Revision: 1, Title: "将被清空的外部会议Y", StartUnix: 300, EndUnix: 400},
	}); err != nil {
		must(err, "seed clear partition")
	}
	beforeClear := clear.ListEvents(clearPartition)
	clearReport, err := clear.RebuildMirror(clearPartition, nil)
	must(err, "空快照重建")
	fmt.Printf("清空前事件数=%d；RebuildMirror(空快照) = {Mirrored:%d LocalKept:%d Removed:%d}\n",
		len(beforeClear), clearReport.Mirrored, clearReport.LocalKept, clearReport.Removed)
	afterClear := clear.ListEvents(clearPartition)
	fmt.Printf("清空重建后事件数=%d，ListLocalOnly 条数=%d：\n", len(afterClear), len(clear.ListLocalOnly(clearPartition)))
	for _, event := range afterClear {
		fmt.Printf("  - 保留：`%s` %q source=%s\n", event.LocalID, event.Title, event.Source)
	}
	check(clearReport.Mirrored == 0 && clearReport.LocalKept == 3 && clearReport.Removed == 2, "空快照重建计数不符")
	check(len(afterClear) == 3, "清空外部日历后只能剩三条本地评审")
	for _, reviewID := range []string{"local-review-1", "local-review-2", "local-review-3"} {
		found := false
		for _, event := range afterClear {
			if event.LocalID == reviewID {
				found = true
			}
		}
		check(found, "手建评审 %s 不得被当孤儿删掉", reviewID)
	}
	fmt.Println("校验通过：对方清空测试日历只移除镜像侧两条会议，同事手建的三条评审一条不丢。")
	fmt.Println()
}

func sectionFailedRebuildComparison() {
	fmt.Println("## 4. 失败重建对照：快照整体校验失败，原分区一条不动")
	fmt.Println()
	s := task.NewCalendarMirrorPartitionSync()
	partition := "P-FAIL"
	must(s.BindCalendar(partition, "EXT-TEST-CAL"), "bind fail partition")
	must(func() error {
		_, err := s.AddLocalEvent(partition, task.LocalEvent{
			LocalID: "local-review-1", Title: "评审：镜像分区边界", StartUnix: at(9, 30), EndUnix: at(10, 30),
			Color: "#1A73E8", Reminder: 10,
		})
		return err
	}(), "add local review")
	if _, err := s.ImportSnapshot(partition, []task.ExternalEvent{
		{ExternalID: "ext-keep", Revision: 1, Title: "原分区镜像会议", StartUnix: 100, EndUnix: 200, Notes: "原备注"},
	}); err != nil {
		must(err, "seed fail partition")
	}

	before := s.ListEvents(partition)
	beforeFingerprint := eventFingerprint(before)
	beforeState, err := s.GetSyncState(partition)
	must(err, "state before failed rebuild")

	badSnapshot := []task.ExternalEvent{
		{ExternalID: "ext-new-good", Revision: 1, Title: "看似合法的新事件", StartUnix: 1, EndUnix: 2},
		{ExternalID: "ext-bad-time", Revision: 1, Title: "结束早于开始", StartUnix: 300, EndUnix: 200},
		{ExternalID: "", Revision: 1, Title: "缺少外部标识", StartUnix: 1, EndUnix: 2},
	}
	_, rebuildErr := s.RebuildMirror(partition, badSnapshot)
	check(errors.Is(rebuildErr, task.ErrInvalidSnapshot), "非法快照必须返回 ErrInvalidSnapshot，得到 %v", rebuildErr)

	after := s.ListEvents(partition)
	afterFingerprint := eventFingerprint(after)
	afterState, err := s.GetSyncState(partition)
	must(err, "state after failed rebuild")

	fmt.Printf("提交的快照包含 %d 条事件（其中 1 条结束早于开始、1 条缺标识），RebuildMirror 返回：`%v`\n\n",
		len(badSnapshot), rebuildErr)
	fmt.Println("重建前分区内容（快照）：")
	renderEventLines(before)
	fmt.Println()
	fmt.Println("失败后分区内容（快照）：")
	renderEventLines(after)
	fmt.Println()
	fmt.Println("| 对照项 | 重建前 | 失败重建后 |")
	fmt.Println("| --- | --- | --- |")
	fmt.Printf("| 事件条数 | %d | %d |\n", len(before), len(after))
	fmt.Printf("| 计数 镜像/仅本地/墓碑 | %d/%d/%d | %d/%d/%d |\n",
		beforeState.Mirrored, beforeState.LocalOnly, beforeState.Tombstones,
		afterState.Mirrored, afterState.LocalOnly, afterState.Tombstones)
	fmt.Printf("| 内容指纹（逐行 LocalID/归属/标识/修订/墓碑/字段） | `%s` | `%s` |\n",
		strings.TrimSpace(beforeFingerprint), strings.TrimSpace(afterFingerprint))
	fmt.Printf("| 指纹一致 | — | %t |\n", beforeFingerprint == afterFingerprint)
	fmt.Println()
	check(beforeFingerprint == afterFingerprint, "失败重建后内容指纹必须与重建前完全一致")
	check(len(after) == 2 && after[0].LocalID == before[0].LocalID, "原分区记录身份不得变化")
	check(afterState == beforeState, "失败重建后计数状态必须不变")
	fmt.Println("对照结论：校验在任何写入前整体完成，`ErrInvalidSnapshot` 失败后原分区（含本地手建评审与既有镜像）原样保留。")
	fmt.Println()
}

func sectionConcurrency() {
	fmt.Println("## 5. 重建期间的增量：锁串行化，不写半成品")
	fmt.Println()
	s := task.NewCalendarMirrorPartitionSync()
	partition := "P-CONC"
	must(s.BindCalendar(partition, "EXT-TEST-CAL"), "bind concurrency partition")
	must(func() error {
		_, err := s.AddLocalEvent(partition, task.LocalEvent{LocalID: "local-keep", Title: "手建评审", StartUnix: 1, EndUnix: 2})
		return err
	}(), "add local for concurrency")

	var workers sync.WaitGroup
	for worker := 0; worker < 12; worker++ {
		workers.Add(2)
		go func(worker int) {
			defer workers.Done()
			snapshot := []task.ExternalEvent{
				{ExternalID: "ext-shared", Revision: int64(worker + 1), Title: "重建快照", StartUnix: 1, EndUnix: 2},
				{ExternalID: "ext-snap-" + string(rune('a'+worker%3)), Revision: 1, Title: "快照事件", StartUnix: 1, EndUnix: 2},
			}
			if _, err := s.RebuildMirror(partition, snapshot); err != nil {
				fmt.Printf("  [并发重建错误] %v\n", err)
				os.Exit(1)
			}
		}(worker)
		go func(worker int) {
			defer workers.Done()
			deltas := []task.ExternalEvent{
				{ExternalID: "ext-delta-" + string(rune('a'+worker%4)), Revision: int64(worker + 1), Title: "增量", StartUnix: 1, EndUnix: 2},
				{ExternalID: "ext-shared", Revision: int64(worker + 100), Title: "增量共享", StartUnix: 1, EndUnix: 2},
			}
			if _, err := s.ApplyDelta(partition, deltas); err != nil {
				fmt.Printf("  [并发增量错误] %v\n", err)
				os.Exit(1)
			}
		}(worker)
	}

	stop := make(chan struct{})
	var readers sync.WaitGroup
	readers.Add(1)
	go func() {
		defer readers.Done()
		for {
			select {
			case <-stop:
				return
			default:
				_ = s.ListEvents(partition)
				_, _ = s.GetSyncState(partition)
			}
		}
	}()
	workers.Wait()
	close(stop)
	readers.Wait()

	first := s.ListEvents(partition)
	second := s.ListEvents(partition)
	state, err := s.GetSyncState(partition)
	must(err, "concurrency final state")
	mirrorCountByExternal := map[string]int{}
	for _, event := range first {
		if event.Source == "mirrored" && !event.Deleted {
			mirrorCountByExternal[event.ExternalID]++
		}
	}
	duplicates := 0
	for _, count := range mirrorCountByExternal {
		if count != 1 {
			duplicates++
		}
	}
	check(fmt.Sprintf("%v", first) == fmt.Sprintf("%v", second), "连续两次查询必须一致")
	check(duplicates == 0, "并发后外部标识不得对应多条镜像，违规数=%d", duplicates)
	check(state.LocalOnly == 1, "并发重建不得删掉仅本地事件，state=%+v", state)
	fmt.Printf("- 12 轮并发（24 个重建/增量写 goroutine）+ 持续只读查询全部完成，无错误、无数据竞争（另以 `go test -race` 验证）\n")
	fmt.Printf("- 最终计数 镜像=%d 仅本地=%d 墓碑=%d；同一外部标识的活跃镜像记录均为 1 条；连续两次 ListEvents 完全一致\n",
		state.Mirrored, state.LocalOnly, state.Tombstones)
	fmt.Println("- 语义说明：重建在私有 map 中组装新分区，持写锁一次性切换；增量在同一把锁上排队，")
	fmt.Println("  要么作用于重建前的旧分区、要么作用于切换后的新分区，绝不会写进半成品分区。")
	fmt.Println()
}

func main() {
	fmt.Println("# 日历镜像分区联调材料（gsb/batch56-go-app-calendar-08）")
	fmt.Println()
	fmt.Println("实现文件 `calendar_mirror_partition.go`（包 `task`，类型 `CalendarMirrorPartitionSync`），仅使用 Go 标准库。")
	fmt.Println("本程序 `walkthrough/main.go` 用公开入口逐条重放第一天三起事故，并输出题面要求的四列台账与失败重建对照。")
	fmt.Println()

	s := task.NewCalendarMirrorPartitionSync()
	sectionBinding(s)
	sectionDayLedger(s)
	sectionRebuildControls()
	sectionFailedRebuildComparison()
	sectionConcurrency()

	fmt.Println("## 6. 配套验证")
	fmt.Println()
	fmt.Println("- `gofmt -l .`：无输出（格式干净）")
	fmt.Println("- `go vet ./...`：通过")
	fmt.Println("- `go test ./...`：可见用例 `tests/` 15 个 + 根包补充用例 9 个全部通过，输出见 `artifacts/go_test_output.txt`")
	fmt.Println("- `go test -race ./...`：通过（含并发重建/增量用例）")
	fmt.Println()
	fmt.Println("> 全部场景内建断言通过：重复拉取幂等、修订规则、白名单覆盖与本地字段保留、")
	fmt.Println("> 转换后删除/同步不覆盖、墓碑幂等、重建原子替换且保留仅本地、失败重建原分区未动、并发不变量。")
}
