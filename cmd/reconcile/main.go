// Command reconcile replays the organizer complaint scenario against the
// delivered CalendarInviteReplyTally and prints the row-by-row review:
// every attendee's current reply and winner reason, the tally cross-check,
// and every losing record with the record that covers it.
package main

import (
	"fmt"
	"os"
	"strings"

	impl "gsb/batch56-go-app-calendar-04"
)

type person struct {
	id   string
	name string
}

func main() {
	failures := 0
	check := func(cond bool, format string, args ...any) {
		if cond {
			fmt.Printf("  [CHECK OK] "+format+"\n", args...)
			return
		}
		failures++
		fmt.Printf("  [CHECK FAIL] "+format+"\n", args...)
	}

	v := impl.NewCalendarInviteReplyTally()

	// ---- Event 1: the weekly meeting from the complaint -------------------
	const weekly = "weekly-sync-2026W49"
	people := []person{
		{"u-chenjie", "陈杰"},
		{"u-liuyang", "刘洋(原身份)"},
		{"u-liuyang-colleague", "王珂(转交后)"},
		{"u-lina", "李娜"},
		{"u-sunli", "孙丽"},
		{"u-zhangwei", "张伟"},
		{"u-zhaoqiang", "赵强"},
		{"u-zhoumin", "周敏"},
	}
	for _, p := range people {
		// The hand-over target is created by TransferAttendee itself and must
		// not be pre-invited.
		if p.id == "u-liuyang-colleague" {
			continue
		}
		if _, err := v.Invite(weekly, p.id); err != nil {
			fatal(err)
		}
	}

	respond := func(attendee, reply string, seq, at int64, key string) {
		if _, err := v.Respond(weekly, attendee, reply, seq, at, key); err != nil {
			fatal(err)
		}
	}

	// Headline case: accept first, then decline with a larger seq.
	respond("u-zhangwei", impl.ReplyAccepted, 1, 1733000000, "zw-accept")
	respond("u-zhangwei", impl.ReplyDeclined, 2, 1733000300, "zw-decline")
	// Plain accept.
	respond("u-lina", impl.ReplyAccepted, 1, 1733000100, "ln-accept")
	// Same seq: earlier time wins (later registration carries the earlier time).
	respond("u-zhaoqiang", impl.ReplyTentative, 3, 1733000200, "zq-key-b")
	respond("u-zhaoqiang", impl.ReplyAccepted, 3, 1733000150, "zq-key-a")
	// Same seq and time: lexicographically smaller stable key wins.
	respond("u-sunli", impl.ReplyDeclined, 3, 1733000200, "sun-kb")
	respond("u-sunli", impl.ReplyTentative, 3, 1733000200, "sun-ka")
	// High-seq incumbent stays; a later lower-seq reply loses.
	respond("u-zhoumin", impl.ReplyAccepted, 5, 1733000050, "zm-high")
	respond("u-zhoumin", impl.ReplyDeclined, 3, 1733000090, "zm-low")
	// Identity hand-over: old identity's accept moves to history.
	respond("u-liuyang", impl.ReplyAccepted, 1, 1733000120, "ly-old-accept")
	transfer, err := v.TransferAttendee(weekly, "u-liuyang", "u-liuyang-colleague")
	if err != nil {
		fatal(err)
	}

	fmt.Println("==============================================================")
	fmt.Println("活动复核 1：周会 weekly-sync-2026W49（接受后又拒绝 / 转交）")
	fmt.Println("==============================================================")
	event, err := v.EventState(weekly)
	if err != nil {
		fatal(err)
	}
	fmt.Printf("事件状态: %s | 登记身份数: %d | 转交历史记录数: %d | 新身份初始状态: %s\n",
		event.Status, event.Attendees, transfer.HistoricalRecords, transfer.NewState.Reply)

	states, err := v.ListAttendees(weekly)
	if err != nil {
		fatal(err)
	}
	nameOf := map[string]string{}
	for _, p := range people {
		nameOf[p.id] = p.name
	}

	fmt.Println()
	fmt.Println("--- 逐行：参会人 / 当前回复 / 胜出依据 ---")
	fmt.Printf("%-22s %-12s %-12s %-22s %-28s %s\n", "参会人", "当前状态", "seq", "at", "stableKey", "胜出原因(ExplainWinner)")
	for _, st := range states {
		reason := ""
		ex, err := v.ExplainWinner(weekly, st.AttendeeID)
		switch {
		case err == nil:
			reason = reasonText(ex.Reason)
		case strings.Contains(err.Error(), "no reply"):
			if st.Reply == impl.ReplyHistorical {
				reason = "原身份回复已转历史，无当前胜出"
			} else {
				reason = "待回复（尚无回复）"
			}
		default:
			reason = "ERR:" + err.Error()
		}
		fmt.Printf("%-22s %-12s %-12d %-22d %-28s %s\n",
			displayID(st.AttendeeID, nameOf), st.Reply, st.Seq, st.At, dash(st.StableKey), reason)
	}

	tally, err := v.TallyResponses(weekly)
	if err != nil {
		fatal(err)
	}
	fmt.Println()
	fmt.Println("--- 汇总 TallyResponses ---")
	fmt.Printf("接受=%d 拒绝=%d 暂定=%d 待回复=%d 已失效=%d 转历史=%d\n",
		tally.Accepted, tally.Declined, tally.Tentative, tally.Pending, tally.Invalidated, tally.Historical)
	sum := tally.Accepted + tally.Declined + tally.Tentative + tally.Pending + tally.Invalidated + tally.Historical
	check(sum == len(states), "六个分类之和 %d == ListAttendees 行数 %d", sum, len(states))
	check(tally.Accepted == 3, "接受数=3（李娜、赵强(早时刻)、周敏(高序号)），实际 %d", tally.Accepted)
	check(tally.Declined == 1, "拒绝数=1（张伟以 seq2 盖掉 seq1 接受），实际 %d", tally.Declined)
	check(tally.Tentative == 1, "暂定数=1（孙丽以稳定键 ka 胜出），实际 %d", tally.Tentative)
	check(tally.Pending == 2, "待回复=2（陈杰、转交后的王珂），实际 %d", tally.Pending)
	check(tally.Historical == 1, "转历史=1（刘洋旧身份），实际 %d", tally.Historical)
	check(tally.Invalidated == 0, "已失效=0（本活动未取消），实际 %d", tally.Invalidated)

	records, err := v.ReplayResponses(weekly)
	if err != nil {
		fatal(err)
	}
	fmt.Println()
	fmt.Println("--- ReplayResponses：全部回复记录（登记先后）与落败覆盖关系 ---")
	winnerByAttendee := recomputeWinners(records)
	runnerOf := coverageMap(records, winnerByAttendee)
	fmt.Printf("%-3s %-20s %-10s %-4s %-12s %-12s %-8s %-10s %s\n",
		"#", "参会人", "回复", "seq", "at", "stableKey", "Applied", "Cause", "裁决/被谁盖掉")
	for i, rec := range records {
		verdict := "当前胜出"
		if cover, ok := runnerOf[recordKey(rec)]; ok {
			verdict = fmt.Sprintf("落败 → 被 %s 盖掉（%s）", cover, coverageReason(rec, winnerByAttendee[rec.AttendeeID]))
		}
		fmt.Printf("%-3d %-20s %-10s %-4d %-12d %-12s %-8v %-10s %s\n",
			i+1, displayID(rec.AttendeeID, nameOf), rec.Reply, rec.Seq, rec.At, rec.StableKey,
			rec.Applied, dash(rec.Cause), verdict)
	}

	// Headline assertions for the original complaint.
	zhang, _ := v.GetAttendeeState(weekly, "u-zhangwei")
	check(zhang.Reply == impl.ReplyDeclined && zhang.Seq == 2,
		"张伟当前状态唯一为 declined@seq2（页面不再接受/拒绝双亮、接受不多算），实际 %s@seq%d", zhang.Reply, zhang.Seq)
	zhangEx, err := v.ExplainWinner(weekly, "u-zhangwei")
	check(err == nil && zhangEx.Reason == impl.ReasonHigherSeq && zhangEx.StableKey == "zw-decline",
		"张伟胜出原因为 higher_seq 且胜出键 zw-decline，实际 %+v err=%v", zhangEx, err)

	// ---- Event 2: cancelled event with a late accept ---------------------
	const canceled = "canceled-standup-2026W49"
	if _, err := v.Invite(canceled, "u-hejun"); err != nil {
		fatal(err)
	}
	if _, err := v.Respond(canceled, "u-hejun", impl.ReplyDeclined, 1, 1733000400, "hj-decline"); err != nil {
		fatal(err)
	}
	cancelState, err := v.CancelEvent(canceled)
	if err != nil {
		fatal(err)
	}
	lateState, err := v.Respond(canceled, "u-hejun", impl.ReplyAccepted, 2, 1733000500, "hj-late-accept")
	if err != nil {
		fatal(err)
	}

	fmt.Println()
	fmt.Println("==============================================================")
	fmt.Println("活动复核 2：canceled-standup-2026W49（取消后补发接受）")
	fmt.Println("==============================================================")
	fmt.Printf("取消返回状态: %s\n", cancelState.Status)
	fmt.Printf("迟到回复返回的当前状态: Reply=%s Seq=%d（必须仍是冻结的 invalidated）\n", lateState.Reply, lateState.Seq)
	c2, _ := v.TallyResponses(canceled)
	fmt.Printf("汇总: 接受=%d 拒绝=%d 暂定=%d 待回复=%d 已失效=%d 转历史=%d\n",
		c2.Accepted, c2.Declined, c2.Tentative, c2.Pending, c2.Invalidated, c2.Historical)
	recs2, _ := v.ReplayResponses(canceled)
	for i, rec := range recs2 {
		fmt.Printf("  记录#%d %s %s seq=%d at=%d key=%s Applied=%v Cause=%s\n",
			i+1, rec.AttendeeID, rec.Reply, rec.Seq, rec.At, rec.StableKey, rec.Applied, rec.Cause)
	}
	check(cancelState.Status == impl.EventCancelled, "活动状态为 cancelled")
	check(lateState.Reply == impl.ReplyInvalidated, "迟到接受没有把活动拉回已确认，当前状态仍为 invalidated")
	check(c2.Invalidated == 1 && c2.Accepted == 0 && c2.Declined == 0,
		"取消后汇总只计 1 个 invalidated，接受/拒绝均为 0，实际 %+v", c2)
	check(len(recs2) == 2 && !recs2[1].Applied && recs2[1].Cause == impl.ReasonLate,
		"补发的接受只登记为 late 记录（Applied=false, Cause=late），实际 %+v", recs2[1])
	if _, err := v.CancelEvent(canceled); !strings.Contains(err.Error(), "cancelled") {
		check(false, "重复取消应返回 ErrEventCancelled，实际 %v", err)
	} else {
		check(true, "重复取消返回 ErrEventCancelled")
	}

	// ---- Event 3: rebuild same id after cancel ----------------------------
	const rebuilt = "rebuilt-weekly-2026W49"
	if _, err := v.Invite(rebuilt, "u-r1"); err != nil {
		fatal(err)
	}
	if _, err := v.Respond(rebuilt, "u-r1", impl.ReplyAccepted, 1, 10, "r1-k"); err != nil {
		fatal(err)
	}
	if _, err := v.CancelEvent(rebuilt); err != nil {
		fatal(err)
	}
	rebuiltState, err := v.Invite(rebuilt, "u-r1")
	if err != nil {
		fatal(err)
	}
	recs3, _ := v.ReplayResponses(rebuilt)
	t3, _ := v.TallyResponses(rebuilt)
	fmt.Println()
	fmt.Println("==============================================================")
	fmt.Println("活动复核 3：rebuilt-weekly-2026W49（取消后同名重建）")
	fmt.Println("==============================================================")
	fmt.Printf("重建后参会人状态: %s seq=%d | 旧记录条数: %d | 汇总: pending=%d accepted=%d invalidated=%d\n",
		rebuiltState.Reply, rebuiltState.Seq, len(recs3), t3.Pending, t3.Accepted, t3.Invalidated)
	check(rebuiltState.Reply == impl.ReplyPending && len(recs3) == 0 && t3.Pending == 1,
		"同名事件重建后旧回复不继承，新事件从待回复开始")

	fmt.Println()
	if failures == 0 {
		fmt.Println("ALL RECONCILIATION CHECKS PASSED")
		return
	}
	fmt.Printf("RECONCILIATION FAILED: %d check(s)\n", failures)
	os.Exit(1)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "reconcile fatal:", err)
	os.Exit(2)
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func displayID(id string, names map[string]string) string {
	if name, ok := names[id]; ok {
		return id + "(" + name + ")"
	}
	return id
}

func reasonText(reason string) string {
	switch reason {
	case impl.ReasonHigherSeq:
		return "序号更大者胜 higher_seq"
	case impl.ReasonEarlierAt:
		return "同序号时刻更早者胜 earlier_at"
	case impl.ReasonStableKey:
		return "同序号同时刻稳定键更小者胜 stable_key"
	case "":
		return "唯一回复（无对手裁决维度）"
	default:
		return reason
	}
}

func recordKey(r impl.ReplyRecord) string {
	return fmt.Sprintf("%s|%s|%d|%d|%s", r.EventID, r.AttendeeID, r.Seq, r.At, r.StableKey)
}

func better(a, b impl.ReplyRecord) bool {
	if a.Seq != b.Seq {
		return a.Seq > b.Seq
	}
	if a.At != b.At {
		return a.At < b.At
	}
	return a.StableKey < b.StableKey
}

// recomputeWinners applies the fixed order over each attendee's records.
func recomputeWinners(records []impl.ReplyRecord) map[string]impl.ReplyRecord {
	winners := map[string]impl.ReplyRecord{}
	for _, rec := range records {
		cur, ok := winners[rec.AttendeeID]
		if !ok || better(rec, cur) {
			winners[rec.AttendeeID] = rec
		}
	}
	return winners
}

// coverageMap marks every non-winning record with the key of the winner that
// covers it.
func coverageMap(records []impl.ReplyRecord, winners map[string]impl.ReplyRecord) map[string]string {
	covered := map[string]string{}
	for _, rec := range records {
		w := winners[rec.AttendeeID]
		if recordKey(w) == recordKey(rec) {
			continue
		}
		covered[recordKey(rec)] = fmt.Sprintf("%s seq=%d at=%d key=%s(%s)",
			w.Reply, w.Seq, w.At, w.StableKey, w.AttendeeID)
	}
	return covered
}

func coverageReason(loser impl.ReplyRecord, winner impl.ReplyRecord) string {
	switch {
	case winner.Seq != loser.Seq:
		return impl.ReasonHigherSeq
	case winner.At != loser.At:
		return impl.ReasonEarlierAt
	default:
		return impl.ReasonStableKey
	}
}
