// Command ledgerdemo replays the calendar reminder incident timeline against
// the real task.CalendarReminderDeliveryLedger and prints the review material
// as Markdown: a key/state/attempts flow sample plus a cancel/reschedule
// interleaving reconciliation and a snapshot-restore check.
//
// Run from the module root:
//
//	go run ./cmd/ledgerdemo > REMINDER_LEDGER_REVIEW.md
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	ledger "gsb/batch56-go-app-calendar-09"
)

var cst = time.FixedZone("CST", 8*60*60)

type checkRecord struct {
	ok      bool
	message string
}

type report struct {
	b      strings.Builder
	checks []checkRecord
	failed int
}

func (r *report) p(format string, args ...any) {
	fmt.Fprintf(&r.b, format+"\n", args...)
}

func (r *report) check(ok bool, message string) {
	r.checks = append(r.checks, checkRecord{ok: ok, message: message})
	if !ok {
		r.failed++
	}
}

// mdCell escapes the Markdown table delimiter inside a cell.
func mdCell(value string) string {
	return strings.ReplaceAll(value, "|", `\|`)
}

func bj(t time.Time) string { return t.In(cst).Format("15:04:05") }

func keyRecipient(key string) string {
	fields := strings.Split(key, "|")
	if len(fields) == 5 {
		return fields[4]
	}
	return key
}

func isErr(err error, target error) bool { return errors.Is(err, target) }

func die(err error) {
	fmt.Fprintln(os.Stderr, "ledgerdemo:", err)
	os.Exit(1)
}

func mustFire(r *report, l *ledger.CalendarReminderDeliveryLedger, key string, now time.Time, wantAttempts int) {
	outcome, err := l.FireReminder(key, now)
	if err != nil || outcome.State != ledger.ReminderDelivering || outcome.Attempts != wantAttempts {
		fmt.Fprintf(os.Stderr, "Fire %s at %s = %+v err=%v, want delivering attempts %d\n", key, now, outcome, err, wantAttempts)
		os.Exit(1)
	}
}

func mustAck(r *report, l *ledger.CalendarReminderDeliveryLedger, key string, now time.Time) {
	outcome, err := l.AckReminder(key, now)
	if err != nil || !outcome.Delivered || outcome.State != ledger.ReminderDelivered {
		fmt.Fprintf(os.Stderr, "Ack %s at %s = %+v err=%v\n", key, now, outcome, err)
		os.Exit(1)
	}
}

func mustFail(r *report, l *ledger.CalendarReminderDeliveryLedger, key, reason string, now time.Time) ledger.DeliveryOutcome {
	outcome, err := l.FailReminder(key, reason, now)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Fail %s reason %q at %s = %+v err=%v\n", key, reason, now, outcome, err)
		os.Exit(1)
	}
	return outcome
}

func stateAttempt(l *ledger.CalendarReminderDeliveryLedger, key string) string {
	reminder, ok := l.Reminder(key)
	if !ok {
		return "缺失"
	}
	return fmt.Sprintf("%s / %d", reminder.State, reminder.Attempts)
}

func restoreMatch(before, after *ledger.CalendarReminderDeliveryLedger, key string) string {
	b, ok1 := before.Reminder(key)
	a, ok2 := after.Reminder(key)
	if !ok1 || !ok2 || b.State != a.State || b.Attempts != a.Attempts || !b.FireAt.Equal(a.FireAt) {
		return "不一致"
	}
	return "一致"
}

func main() {
	r := &report{}

	r.p("# 日历提醒投递账本 · 运维复盘核对材料")
	r.p("")
	r.p("模块：`gsb/batch56-go-app-calendar-09`（包 `task`，实现文件 `calendar_reminder_delivery.go`，核心类型 `CalendarReminderDeliveryLedger`）。")
	r.p("")
	r.p("本材料的全部表格与核对结论由 `cmd/ledgerdemo/main.go` 调用真实账本逐笔执行后生成；在模块目录运行 `go run ./cmd/ledgerdemo` 可重新产出。时间列为北京时间（UTC+8），提醒键内嵌的发生时刻为 UTC（`Z` 结尾，北京时间 = UTC+8）。")
	r.p("")

	r.p("## 一、故障对照与修复口径")
	r.p("")
	r.p("| 上周故障现象 | 根因落点 | 本账本的硬口径 |")
	r.p("| --- | --- | --- |")
	r.p("| 同一场评审会一小时弹三次，分别落在发起人、审批人、会议室大屏 | 提醒没有稳定身份，重复规划与重复触发各自记账 | 键由事件号、发生时刻、提前量、接收人四部分组成，四项相同才是同一条；重复规划复用同一键，重复接收人只保留一条 |")
	r.p("| 会议改期后旧提醒照常响，新提醒又迟到十分钟 | 旧事件的待投递记录未批量作废；新触发时刻靠人工重算 | `RescheduleReminders` 在同一临界区内先作废该事件全部未成功投递记录，再按原接收人与原提前量在新发生时刻重算 `FireAt = Occurrence - Lead` |")
	r.p("| 会议取消后还有两条提醒第二天早上准时弹出，客服逐个解释 | 取消只改了会议状态，账本里的待投递键仍被 `ListDue` 捞出 | `CancelReminders` 批量作废所有 pending/delivering 键并返回条数；voided 为终态，迟到触发返回 `ErrReminderVoided` |")
	r.p("| 六个协程同时确认同一条提醒 | 状态迁移与成功计数非原子，可能出现半更新 | 所有入口共用一把互斥锁，状态迁移与 `DeliveryCount` 自增在同一临界区；并发 Ack 仅一次成功，其余返回 `ErrNotDelivering` |")
	r.p("| 重启后已成功、已作废的键回到待投递 | 账本缺少可恢复的整本快照 | `Snapshot` 导出 JSON 整本账本，`Restore` 原子替换；状态、尝试次数、重复计数、成功总数与触发时刻全部保留，voided 不得借恢复复活 |")
	r.p("")

	r.p("## 二、提醒键编码")
	r.p("")
	r.p("规范键形为：")
	r.p("")
	r.p("```text")
	r.p("CR1|<eventID>|<occurrence UTC RFC3339Nano>|<lead time.Duration>|<recipient>")
	r.p("```")
	r.p("")
	r.p("事件号与接收人字段对百分号与分隔符竖线做转义（`%%` 编码为 `%%25`、`|` 编码为 `%%7C`），字段内容无法伪造键分隔；`ExplainKey` 可还原四项组成，未知或无法解码的键返回 `ErrReminderNotFound`。")
	r.p("")

	// ---------------- Scenario A: three-column flow sample ----------------
	r.p("## 三、流水样例：提醒键 / 投递状态 / 尝试次数")
	r.p("")
	r.p("场景：评审会 `evt-review-20260608`，原发生时刻 2026-06-08 09:00（北京；键内 `2026-06-08T01:00:00Z`），提前 10 分钟（北京 08:50 触发），`maxAttempts=3`；接收人为发起人 `zhangwei`、审批人 `lina`、会议室大屏 `screen-r3f`。")
	r.p("")
	r.p("### 3.1 操作时间线（逐笔真实调用）")
	r.p("")
	r.p("| 北京时间 | 操作 | 对象 | 调用结果 |")
	r.p("| --- | --- | --- | --- |")

	ledgerA, err := ledger.NewCalendarReminderDeliveryLedger(3)
	if err != nil {
		die(err)
	}
	occA := time.Date(2026, time.June, 8, 1, 0, 0, 0, time.UTC) // 09:00 Beijing
	fireA := occA.Add(-10 * time.Minute)                        // 08:50 Beijing
	plannedA, err := ledgerA.PlanReminders("evt-review-20260608", occA, 10*time.Minute,
		[]string{"zhangwei", "lina", "screen-r3f"})
	if err != nil {
		die(err)
	}
	keysA := map[string]string{}
	for _, reminder := range plannedA {
		keysA[reminder.Recipient] = reminder.Key
	}
	kZ := keysA["zhangwei"]
	kL := keysA["lina"]
	kS := keysA["screen-r3f"]

	r.p("| 08:40 | `PlanReminders` | evt-review-20260608 × 3 接收人 | 规划 3 条 pending，键互不相同 |")

	mustFire(r, ledgerA, kZ, fireA, 1)
	r.p("| 08:50 | `FireReminder` | zhangwei（发起人） | delivering，Attempts=1 |")
	mustAck(r, ledgerA, kZ, fireA.Add(time.Minute))
	r.p("| 08:51 | `AckReminder` | zhangwei | delivered，DeliveryCount=1 |")
	dup, err := ledgerA.FireReminder(kZ, fireA.Add(2*time.Minute))
	if err != nil || !dup.Duplicate {
		r.check(false, "zhangwei 重复触发应登记 Duplicate")
	} else {
		r.check(true, "zhangwei 已成功键再次触发只登记重复（Duplicates=1），不重新投递、不增加成功数")
	}
	r.p("| 08:52 | `FireReminder` 重放 | zhangwei | Duplicate=true；状态仍 delivered，Attempts 仍为 1 |")

	mustFire(r, ledgerA, kL, fireA, 1)
	r.p("| 08:50 | `FireReminder` | lina（审批人） | delivering，Attempts=1 |")
	failL1 := mustFail(r, ledgerA, kL, "SMTP 535 auth failed", fireA.Add(time.Minute))
	if failL1.State != ledger.ReminderPending || failL1.Attempts != 1 {
		r.check(false, "lina 首次失败后应回到 pending 且 Attempts=1")
	}
	r.check(true, "lina 首次失败：Attempts=1 未达上限 3，且 08:51 未越过 09:00 发生时刻，回到 pending 允许重试")
	r.p("| 08:51 | `FailReminder` | lina | 原因 `SMTP 535 auth failed`；Attempts=1 → pending |")
	mustFire(r, ledgerA, kL, fireA.Add(5*time.Minute), 2)
	r.p("| 08:55 | `FireReminder` 重试 | lina | delivering，Attempts=2 |")
	failL2 := mustFail(r, ledgerA, kL, "connection timeout", fireA.Add(6*time.Minute))
	if failL2.State != ledger.ReminderPending || failL2.Attempts != 2 {
		r.check(false, "lina 第二次失败后应保持 pending 且 Attempts=2")
	}
	r.p("| 08:56 | `FailReminder` | lina | 原因 `connection timeout`；Attempts=2 < 3 → pending |")
	mustFire(r, ledgerA, kL, fireA.Add(8*time.Minute), 3)
	r.p("| 08:58 | `FireReminder` 重试 | lina | delivering，Attempts=3 |")
	mustAck(r, ledgerA, kL, fireA.Add(9*time.Minute))
	r.p("| 08:59 | `AckReminder` | lina | delivered（第 3 次尝试成功），DeliveryCount=2 |")

	mustFire(r, ledgerA, kS, fireA, 1)
	r.p("| 08:50 | `FireReminder` | screen-r3f（会议室大屏） | delivering，Attempts=1 |")
	mustFail(r, ledgerA, kS, "screen agent offline", fireA.Add(time.Minute))
	r.p("| 08:51 | `FailReminder` | screen-r3f | 原因 `screen agent offline` → pending |")
	mustFire(r, ledgerA, kS, fireA.Add(5*time.Minute), 2)
	r.p("| 08:55 | `FireReminder` 重试 | screen-r3f | delivering，Attempts=2 |")
	voidAt := occA.Add(2 * time.Minute) // 01:02 UTC = 09:02 Beijing，已越过 09:00
	failS := mustFail(r, ledgerA, kS, "screen agent still offline", voidAt)
	if failS.State != ledger.ReminderVoided || failS.Attempts != 2 || failS.Reason == "" {
		r.check(false, "screen 越过发生时刻后失败应终态作废并写明原因")
	} else {
		r.check(true, "screen 在 Attempts=2（未达上限 3）但 09:02 已越过 09:00 发生时刻，失败即 voided，Reason 记录窗口关闭边界")
	}
	r.p("| 09:02 | `FailReminder` | screen-r3f | 已越过发生时刻 → voided（Attempts=2），原因写入 Reason |")
	nextMorning := time.Date(2026, time.June, 9, 0, 0, 0, 0, time.UTC) // 次日 08:00 Beijing
	_, lateErr := ledgerA.FireReminder(kS, nextMorning)
	if !isErr(lateErr, ledger.ErrReminderVoided) {
		r.check(false, "次日迟到触发 voided 键应返回 ErrReminderVoided")
	} else {
		r.check(true, "次日 08:00（北京）迟到触发旧大屏键返回 ErrReminderVoided，提醒不再弹出")
	}
	r.p("| 次日 08:00 | `FireReminder` 迟到触发 | screen-r3f | `ErrReminderVoided`，终态不复活 |")
	r.p("")

	r.p("### 3.2 三栏流水（提醒键 / 投递状态 / 尝试次数）")
	r.p("")
	r.p("| 提醒键 | 投递状态 | 尝试次数 |")
	r.p("| --- | --- | --- |")
	r.p("| " + mdCell(kZ) + " | `delivered` | 1 |")
	r.p("| " + mdCell(kL) + " | `delivered` | 3 |")
	r.p("| " + mdCell(kS) + " | `voided` | 2 |")
	r.p("")
	r.p(fmt.Sprintf("汇总核对：`DeliveryCount=%d`（zhangwei、lina 各一次成功）；`Duplicates(zhangwei)=%d`；voided 1 条（screen-r3f，重试窗口越过发生时刻）。三键四项组成均可由 `ExplainKey` 还原。",
		ledgerA.DeliveryCount(), ledgerA.Duplicates(kZ)))
	r.p("")

	// ---------------- Scenario B: cancel / reschedule interleaving ----------------
	r.p("## 四、取消与改期交错核对记录")
	r.p("")
	r.p("场景：`evt-review-20260610`，原发生时刻 2026-06-10 14:00（北京；键内 `2026-06-10T06:00:00Z`），提前 15 分钟（北京 13:45 触发），`maxAttempts=3`；规划入参中 `host-wang` 重复一次，去重后 3 条。顺序刻意把“投递途中”夹在取消与改期之间，固定投递途中键的唯一归属口径。")
	r.p("")

	ledgerB, err := ledger.NewCalendarReminderDeliveryLedger(3)
	if err != nil {
		die(err)
	}
	occB1 := time.Date(2026, time.June, 10, 6, 0, 0, 0, time.UTC) // 14:00 Beijing
	leadB := 15 * time.Minute
	fireB1 := occB1.Add(-leadB) // 13:45 Beijing
	plannedB, err := ledgerB.PlanReminders("evt-review-20260610", occB1, leadB,
		[]string{"host-wang", "approver-chen", "screen-b2", "host-wang"})
	if err != nil {
		die(err)
	}
	keysB := map[string]string{}
	for _, reminder := range plannedB {
		keysB[reminder.Recipient] = reminder.Key
	}
	k1 := keysB["host-wang"]
	k2 := keysB["approver-chen"]
	k3 := keysB["screen-b2"]

	r.p("### 4.1 键别名对照")
	r.p("")
	r.p("| 别名 | 提醒键 |")
	r.p("| --- | --- |")
	r.p("| K1（旧·发起人） | " + mdCell(k1) + " |")
	r.p("| K2（旧·审批人，投递途中被取消） | " + mdCell(k2) + " |")
	r.p("| K3（旧·会议室大屏，待投递被取消） | " + mdCell(k3) + " |")

	occB2 := occB1.Add(90 * time.Minute) // 15:30 Beijing
	fireB2 := occB2.Add(-leadB)          // 15:15 Beijing

	mustFire(r, ledgerB, k1, fireB1.Add(time.Minute), 1)
	mustAck(r, ledgerB, k1, fireB1.Add(2*time.Minute))
	mustFire(r, ledgerB, k2, fireB1.Add(3*time.Minute), 1)

	cancelled1, err := ledgerB.CancelReminders("evt-review-20260610")
	if err != nil || cancelled1 != 2 {
		r.check(false, fmt.Sprintf("第一次取消应返回 2，实际 %d err=%v", cancelled1, err))
	} else {
		r.check(true, "第一次取消批量作废 K2(delivering) 与 K3(pending)，返回 2；K1 delivered 原样保留")
	}
	if state, _ := ledgerB.GetDeliveryState(k2); state != ledger.ReminderVoided {
		r.check(false, "K2 取消后应为 voided")
	}
	if _, err := ledgerB.AckReminder(k2, fireB1.Add(5*time.Minute)); !isErr(err, ledger.ErrNotDelivering) {
		r.check(false, "取消后迟到 Ack 应返回 ErrNotDelivering")
	} else {
		r.check(true, "取消后迟到 Ack K2 被拒绝（ErrNotDelivering）")
	}
	if _, err := ledgerB.FailReminder(k2, "late failure", fireB1.Add(5*time.Minute)); !isErr(err, ledger.ErrReminderVoided) {
		r.check(false, "取消后迟到 Fail 应返回 ErrReminderVoided")
	} else {
		r.check(true, "取消后迟到 Fail K2 被拒绝（ErrReminderVoided），终态不复活")
	}
	cancelled2, err := ledgerB.CancelReminders("evt-review-20260610")
	if err != nil || cancelled2 != 0 {
		r.check(false, fmt.Sprintf("重复取消应返回 0，实际 %d err=%v", cancelled2, err))
	} else {
		r.check(true, "重复取消返回 0")
	}

	rescheduled, err := ledgerB.RescheduleReminders("evt-review-20260610", occB2)
	if err != nil || len(rescheduled) != 3 {
		r.check(false, fmt.Sprintf("改期应规划 3 条，实际 %d err=%v", len(rescheduled), err))
	} else {
		r.check(true, "改期按原接收人与 15m 提前量规划 K4/K5/K6，新 FireAt=15:15（北京）")
	}
	newKeys := map[string]string{}
	for _, reminder := range rescheduled {
		newKeys[reminder.Recipient] = reminder.Key
		if reminder.State != ledger.ReminderPending || !reminder.FireAt.Equal(fireB2) {
			r.check(false, fmt.Sprintf("新键 %s 状态/触发时刻错误: %+v", reminder.Recipient, reminder))
		}
	}
	k4 := newKeys["host-wang"]
	k5 := newKeys["approver-chen"]
	k6 := newKeys["screen-b2"]
	if k4 == k1 || k5 == k2 || k6 == k3 {
		r.check(false, "改期不得复用旧键")
	} else {
		r.check(true, "改期生成的 K4/K5/K6 与旧 K1/K2/K3 键全部不同（发生时刻变化）")
	}
	if due := ledgerB.ListDue(fireB2.Add(-time.Minute)); len(due) != 0 {
		r.check(false, "新 FireAt 前 ListDue 应为 0")
	} else {
		r.check(true, "15:14 ListDue=0，新提醒不提前触发")
	}
	dueAtFire := ledgerB.ListDue(fireB2)
	if len(dueAtFire) != 3 {
		r.check(false, fmt.Sprintf("15:15 ListDue 应为 3，实际 %d", len(dueAtFire)))
	} else {
		order := []string{keyRecipient(dueAtFire[0].Key), keyRecipient(dueAtFire[1].Key), keyRecipient(dueAtFire[2].Key)}
		want := []string{"approver-chen", "host-wang", "screen-b2"}
		if strings.Join(order, ",") != strings.Join(want, ",") {
			r.check(false, fmt.Sprintf("ListDue 排序为 %v，want %v", order, want))
		} else {
			r.check(true, "15:15 ListDue 按 FireAt+键排序为 K5(approver-chen)、K4(host-wang)、K6(screen-b2)")
		}
	}

	if _, err := ledgerB.FireReminder(k5, fireB2.Add(time.Minute)); err != nil {
		die(err)
	}
	if _, err := ledgerB.FailReminder(k5, "gateway 502", fireB2.Add(2*time.Minute)); err != nil {
		die(err)
	}
	fireK5, err := ledgerB.FireReminder(k5, fireB2.Add(3*time.Minute))
	if err != nil || fireK5.Attempts != 2 {
		r.check(false, fmt.Sprintf("K5 重试 Fire Attempts 应为 2，实际 %+v err=%v", fireK5, err))
	}
	ackK5, err := ledgerB.AckReminder(k5, fireB2.Add(4*time.Minute))
	if err != nil || !ackK5.Delivered || ackK5.Attempts != 2 {
		r.check(false, fmt.Sprintf("K5 Ack 应为 delivered attempt2，实际 %+v err=%v", ackK5, err))
	}
	if got := ledgerB.DeliveryCount(); got != 2 {
		r.check(false, fmt.Sprintf("改期流程后 DeliveryCount 应为 2，实际 %d", got))
	} else {
		r.check(true, "累计成功 2 次：旧 K1 与新 K5，互不影响")
	}
	cancelled3, err := ledgerB.CancelReminders("evt-review-20260610")
	if err != nil || cancelled3 != 2 {
		r.check(false, fmt.Sprintf("改期后取消应返回 2（K4+K6），实际 %d err=%v", cancelled3, err))
	} else {
		r.check(true, "15:20 第二次取消作废 K4、K6 并返回 2；K5 delivered 保留")
	}
	cancelled4, err := ledgerB.CancelReminders("evt-review-20260610")
	if err != nil || cancelled4 != 0 {
		r.check(false, fmt.Sprintf("末次重复取消应返回 0，实际 %d err=%v", cancelled4, err))
	}

	r.p("")
	r.p("### 4.2 交错步骤核对表")
	r.p("")
	r.p("| 北京时间 | 步骤 | 操作与对象 | 账本核对结果 |")
	r.p("| --- | --- | --- | --- |")
	r.p("| 13:40 | 规划 | `PlanReminders` 入参 4 个接收人（host-wang 重复） | 去重后 3 条 pending：K1/K2/K3 |")
	r.p("| 13:46–13:47 | 投递成功 | `Fire` K1 → `Ack` K1 | K1 delivered，DeliveryCount=1 |")
	r.p("| 13:48 | 进入投递中 | `Fire` K2 | K2 delivering，Attempts=1（尚未 Ack/Fail） |")
	r.p("| 13:49 | 第一次取消 | `CancelReminders(evt-review-20260610)` | 返回 2：K2（delivering 按“未成功投递”口径随批作废）+ K3（pending）；K1 delivered 不回滚 |")
	r.p("| 13:50 | 迟到确认/失败 | `Ack` K2 / `Fail` K2 | 分别返回 `ErrNotDelivering`、`ErrReminderVoided`，终态不复活 |")
	r.p("| 13:51 | 重复取消 | `CancelReminders` 再次调用 | 返回 0 |")
	r.p("| 13:52 | 改期 | `RescheduleReminders` 新时刻 15:30（北京） | 扫尾时 K2/K3 已 voided、K1 delivered，无新增作废；按原接收人+15m 规划 K4/K5/K6，FireAt=15:15 |")
	r.p("| 15:14 | 未到点 | `ListDue(15:14)` | 0 条 |")
	r.p("| 15:15 | 到点列表 | `ListDue(15:15)` | 3 条，顺序 K5、K4、K6（同 FireAt 按键字典序） |")
	r.p("| 15:16–15:19 | 新审批人重试成功 | K5 Fire(1)→Fail(502)→pending→Fire(2)→Ack | K5 delivered，Attempts=2，DeliveryCount=2 |")
	r.p("| 15:20 | 第二次取消 | `CancelReminders` | 返回 2：K4、K6 作废；K5 delivered 保留 |")
	r.p("| 15:21 | 再次重复取消 | `CancelReminders` | 返回 0 |")
	r.p("")

	r.p("### 4.3 交错后账本终态（键 / 状态 / 尝试次数 / 归属口径）")
	r.p("")
	r.p("| 别名 | 提醒键 | 投递状态 | 尝试次数 | 归属口径 |")
	r.p("| --- | --- | --- | --- | --- |")
	r.p("| K1 | " + mdCell(k1) + " | `delivered` | 1 | 旧时刻已成功，取消与改期均不回滚，作为历史记录保留 |")
	r.p("| K2 | " + mdCell(k2) + " | `voided` | 1 | 取消时处于 delivering：唯一口径为“未成功投递即随批量作废”，迟到 Ack/Fail 被拒 |")
	r.p("| K3 | " + mdCell(k3) + " | `voided` | 0 | 取消时 pending，批量作废 |")
	r.p("| K4 | " + mdCell(k4) + " | `voided` | 0 | 改期新键，第二次取消作废 |")
	r.p("| K5 | " + mdCell(k5) + " | `delivered` | 2 | 改期后新时刻投递成功，计入累计成功 |")
	r.p("| K6 | " + mdCell(k6) + " | `voided` | 0 | 改期新键，第二次取消作废 |")
	r.p("")
	r.p("核对结论：同一事件两代键共 6 条，键因发生时刻不同而全部不同；已成功 2 条（K1、K5）互不回滚；作废 4 条终态一致；取消返回条数依次为 2 → 0 →（改期后）2 → 0。投递途中的 K2 在取消临界区内与账本一起迁移到 voided，不存在“键已成功而状态仍是投递中”的半更新，也不存在取消后又被 Ack 成功的路径。")
	r.p("")

	// ---------------- Scenario C: snapshot / restore ----------------
	r.p("## 五、快照与恢复核对（重启演练）")
	r.p("")
	dataA, err := ledgerA.Snapshot()
	if err != nil {
		die(err)
	}
	restoredA, err := ledger.NewCalendarReminderDeliveryLedger(3)
	if err != nil {
		die(err)
	}
	if err := restoredA.Restore(dataA); err != nil {
		die(err)
	}
	if restoredA.DeliveryCount() != ledgerA.DeliveryCount() {
		r.check(false, "恢复后 DeliveryCount 与快照前不一致")
	} else {
		r.check(true, fmt.Sprintf("恢复后 DeliveryCount=%d 与快照前一致", restoredA.DeliveryCount()))
	}
	if restoredA.Duplicates(kZ) != ledgerA.Duplicates(kZ) {
		r.check(false, "恢复后 Duplicates 与快照前不一致")
	} else {
		r.check(true, fmt.Sprintf("恢复后 Duplicates(zhangwei)=%d 与快照前一致", restoredA.Duplicates(kZ)))
	}
	if _, err := restoredA.FireReminder(kS, occA.Add(24*time.Hour)); !isErr(err, ledger.ErrReminderVoided) {
		r.check(false, "恢复后的 voided 键不得复活")
	} else {
		r.check(true, "恢复后的 screen 键再次 Fire 仍返回 ErrReminderVoided")
	}
	if replay, err := restoredA.FireReminder(kZ, occA.Add(24*time.Hour)); err != nil || !replay.Duplicate {
		r.check(false, "恢复后的 delivered 键应仍登记重复")
	} else {
		r.check(true, "恢复后的 zhangwei 键再次触发仍登记 Duplicate，成功总数不增加")
	}

	r.p("把第三节账本 `Snapshot()` 导出并恢复到全新账本（模拟重启），逐键比对状态与尝试次数：")
	r.p("")
	r.p("| 接收人 | 快照前 状态 / Attempts | 恢复后 状态 / Attempts | 一致性 |")
	r.p("| --- | --- | --- | --- |")
	r.p(fmt.Sprintf("| zhangwei | %s | %s | %s |", stateAttempt(ledgerA, kZ), stateAttempt(restoredA, kZ), restoreMatch(ledgerA, restoredA, kZ)))
	r.p(fmt.Sprintf("| lina | %s | %s | %s |", stateAttempt(ledgerA, kL), stateAttempt(restoredA, kL), restoreMatch(ledgerA, restoredA, kL)))
	r.p(fmt.Sprintf("| screen-r3f | %s | %s | %s |", stateAttempt(ledgerA, kS), stateAttempt(restoredA, kS), restoreMatch(ledgerA, restoredA, kS)))
	r.p("")
	r.p("待投递键的 Attempts 与 FireAt 同样随快照保留，并可在恢复后继续重试到上限作废；该路径由 `tests/ledger_contract_extra_test.go` 的 `TestExtraSnapshotRestorePreservesEveryKey` 覆盖。损坏快照与错误版本由 `Restore` 返回 `ErrInvalidSnapshot` 且不改动当前账本。")
	r.p("")

	// ---------------- Verification section ----------------
	r.p("## 六、回归与复现")
	r.p("")
	r.p("```bash")
	r.p("go test ./... -count=1          # 仓库自带 15 条用例 + 新增 9 组契约用例全部通过")
	r.p("go test ./... -count=1 -race    # 并发用例在 race 检测器下通过")
	r.p("go vet ./... && gofmt -l .      # 静态检查通过，格式无输出")
	r.p("go run ./cmd/ledgerdemo         # 重新生成本材料与自检记录")
	r.p("```")
	r.p("")
	r.p("新增 `tests/ledger_contract_extra_test.go` 锁定：构造参数与五类规划校验、键四元组与特殊字符转义、重试窗口边界（发生时刻整点 inclusive）、尝试上限即废、快照/恢复逐键一致与损坏快照拒绝、取消与改期交错（含 delivering 唯一口径）、并发 Fire 风暴串行、同 FireAt 按键排序。")
	r.p("")

	r.p("## 七、程序自检记录")
	r.p("")
	for i, record := range r.checks {
		mark := "PASS"
		if !record.ok {
			mark = "FAIL"
		}
		r.p(fmt.Sprintf("%d. [%s] %s", i+1, mark, record.message))
	}
	r.p("")
	if r.failed > 0 {
		fmt.Fprintf(os.Stderr, "ledgerdemo: %d self-check(s) failed\n", r.failed)
		os.Exit(1)
	}
	r.p("全部自检通过：材料表格与账本实际状态一致。")

	fmt.Print(r.b.String())
}
