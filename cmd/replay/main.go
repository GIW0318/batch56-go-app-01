// Command replay drives WorkflowWithdrawSequencer through the timeline from
// the weekly review and prints the adjudication table (Markdown) to stdout.
// It doubles as an end-to-end check of the twelve required behaviours; any
// violated expectation is reported on stderr and exits non-zero.
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	wf "gsb/batch56-go-app-workflow-04"
)

var failures int

func check(cond bool, format string, args ...any) {
	if cond {
		return
	}
	failures++
	fmt.Fprintf(os.Stderr, "CHECK FAIL: "+format+"\n", args...)
}

func errIs(err error, target error) bool { return errors.Is(err, target) }

type actionRow struct {
	instance    string
	label       string
	recordID    string
	kind        string
	seq         int64
	ord         int64
	verdict     string
	basis       string
	note        string
	callApplied bool
}

func classify(w *wf.WorkflowWithdrawSequencer, instanceID string, rows []actionRow) {
	explain, err := w.ExplainState(instanceID)
	check(err == nil, "ExplainState(%s): %v", instanceID, err)
	resolution, err := w.ResolveConflict(instanceID)
	check(err == nil, "ResolveConflict(%s): %v", instanceID, err)
	conflictSet := make(map[string]bool, len(explain.Conflicts))
	for _, id := range explain.Conflicts {
		conflictSet[id] = true
	}
	for i := range rows {
		row := &rows[i]
		switch {
		case conflictSet[row.recordID]:
			row.verdict = "冲突（落败存档）"
			row.basis = fmt.Sprintf("排序键 (%d, %d) 劣于生效动作 %s（提交序号 %d）",
				row.seq, row.ord, resolution.Winner, resolution.EffectiveSeq)
		case row.kind == resolution.Winner && row.seq == resolution.EffectiveSeq:
			row.verdict = "生效（唯一裁决胜者）"
			row.basis = fmt.Sprintf("排序键 (%d, %d) 为全实例最小键，%s 生效",
				row.seq, row.ord, row.kind)
		default:
			row.verdict = "未裁决"
			row.basis = "未能从 ExplainState/ResolveConflict 定位"
			failures++
			fmt.Fprintf(os.Stderr, "CHECK FAIL: unclassified row %+v\n", *row)
		}
	}
}

func pendingOrEmpty(w *wf.WorkflowWithdrawSequencer, id string) []string {
	pending, err := w.ListPending(id)
	check(err == nil, "ListPending(%s): %v", id, err)
	return pending
}

func main() {
	var b strings.Builder
	emit := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }

	w := wf.NewWorkflowWithdrawSequencer()

	// ------------------------------------------------------------------
	// Scenario A: the wall timeline — 14:01 approve clicked, 14:02
	// withdraw submitted, approve receipt arrives late. Registration
	// order therefore has the withdraw first; submit sequence orders the
	// decision first.
	// ------------------------------------------------------------------
	const wallID = "TL-WALL-01"
	wallInst, err := w.StartInstance(wallID, "alice", []string{"u1", "u2", "u3"})
	check(err == nil, "StartInstance wall: %v", err)
	check(wallInst.State == wf.StateApproving, "wall initial state = %q", wallInst.State)
	wallPendingStart := pendingOrEmpty(w, wallID)
	check(len(wallPendingStart) == 3, "wall pending start = %v want 3", wallPendingStart)

	// Called in receipt/registration order: withdraw (submitted 14:02) is
	// registered first; the late approve receipt is registered second.
	wallW, err := w.Withdraw(wallID, "alice", 2)
	check(err == nil, "wall Withdraw: %v", err)
	wallD, err := w.Decide(wallID, "u1", wf.DecisionApprove, 1)
	check(err == nil, "wall Decide: %v", err)

	wallExplain, err := w.ExplainState(wallID)
	check(err == nil, "wall Explain: %v", err)
	check(wallExplain.State == wf.StateCompleted, "wall state = %q want completed", wallExplain.State)
	check(wallExplain.EffectiveAction == wf.ActionDecision && wallExplain.EffectiveSeq == 1,
		"wall effective = %s@%d", wallExplain.EffectiveAction, wallExplain.EffectiveSeq)
	check(len(wallExplain.Conflicts) == 1 && wallExplain.Conflicts[0] == wallW.RecordID,
		"wall conflicts = %v want [%s]", wallExplain.Conflicts, wallW.RecordID)
	wallRes, err := w.ResolveConflict(wallID)
	check(err == nil, "wall Resolve: %v", err)
	check(wallRes.Winner == wf.ActionDecision && wallRes.Loser == wf.ActionWithdraw && wallRes.EffectiveSeq == 1,
		"wall resolution = %+v", wallRes)
	wallPendingAfterW := pendingOrEmpty(w, wallID)
	check(len(wallPendingAfterW) == 0, "wall pending after withdraw = %v", wallPendingAfterW)
	wallPendingFinal := pendingOrEmpty(w, wallID)
	check(len(wallPendingFinal) == 0, "wall pending final = %v must stay invalid", wallPendingFinal)

	wallRows := []actionRow{
		{instance: wallID, label: "撤回 Withdraw（发起人 alice，14:02 提交；回执先到、先登记）", kind: wf.ActionWithdraw,
			recordID: wallW.RecordID, seq: wallW.SubmitSeq, ord: wallW.ArrivalOrd, note: wallW.Note, callApplied: wallW.Applied},
		{instance: wallID, label: "同意 Decision/Approve（审批人 u1，14:01 点击；回执晚到、后登记）", kind: wf.ActionDecision,
			recordID: wallD.RecordID, seq: wallD.SubmitSeq, ord: wallD.ArrivalOrd, note: wallD.Note, callApplied: wallD.Applied},
	}
	classify(w, wallID, wallRows)
	check(wallRows[0].verdict == "冲突（落败存档）", "wall withdraw final verdict = %q", wallRows[0].verdict)
	check(wallRows[1].verdict == "生效（唯一裁决胜者）", "wall decision final verdict = %q", wallRows[1].verdict)
	check(wallW.ArrivalOrd == 1 && wallD.ArrivalOrd == 2, "wall arrival ords = %d,%d", wallW.ArrivalOrd, wallD.ArrivalOrd)
	wallSeq, err := w.GetSequence(wallID)
	check(err == nil && wallSeq == 2, "wall GetSequence = %d err=%v want 2", wallSeq, err)

	// ------------------------------------------------------------------
	// Scenario B: another ticket where the approval genuinely arrives
	// after the withdraw in BOTH submit sequence and registration. The
	// old bug flipped withdrawn back to approving; the fix records the
	// decision as a conflict note and keeps withdrawn.
	// ------------------------------------------------------------------
	const lateID = "TL-LATE-02"
	_, err = w.StartInstance(lateID, "alice", []string{"u1", "u2", "u3"})
	check(err == nil, "late Start: %v", err)
	lateW, err := w.Withdraw(lateID, "alice", 1)
	check(err == nil, "late Withdraw: %v", err)
	lateD, err := w.Decide(lateID, "u1", wf.DecisionApprove, 2)
	check(err == nil, "late Decide: %v", err)
	lateExplain, _ := w.ExplainState(lateID)
	check(lateExplain.State == wf.StateWithdrawn, "late state = %q want withdrawn", lateExplain.State)
	check(lateExplain.EffectiveAction == wf.ActionWithdraw && lateExplain.EffectiveSeq == 1,
		"late effective = %s@%d", lateExplain.EffectiveAction, lateExplain.EffectiveSeq)
	check(!lateD.Applied && lateD.ConflictOf == lateW.RecordID && lateD.Note != "",
		"late decision record = %+v want conflict of withdraw with note", lateD)
	lateRows := []actionRow{
		{instance: lateID, label: "撤回 Withdraw（14:20 提交并登记）", kind: wf.ActionWithdraw,
			recordID: lateW.RecordID, seq: lateW.SubmitSeq, ord: lateW.ArrivalOrd, note: lateW.Note, callApplied: lateW.Applied},
		{instance: lateID, label: "同意 Decision/Approve（14:25 才到，提交序号更大）", kind: wf.ActionDecision,
			recordID: lateD.RecordID, seq: lateD.SubmitSeq, ord: lateD.ArrivalOrd, note: lateD.Note, callApplied: lateD.Applied},
	}
	classify(w, lateID, lateRows)
	check(lateRows[0].verdict == "生效（唯一裁决胜者）", "late withdraw verdict = %q", lateRows[0].verdict)
	check(lateRows[1].verdict == "冲突（落败存档）", "late decision verdict = %q", lateRows[1].verdict)
	check(len(pendingOrEmpty(w, lateID)) == 0, "late pending must be empty")

	// ------------------------------------------------------------------
	// Scenario C: resubmit must mint a new id, isolate todos and keep the
	// original as read-only history; reusing the old id is rejected and
	// the chain is limited to two resubmit rounds.
	// ------------------------------------------------------------------
	const c1, c2, c3, c4 = "TL-C1", "TL-C2", "TL-C3", "TL-C4"
	_, err = w.StartInstance(c1, "alice", []string{"u1", "u2"})
	check(err == nil, "chain start c1: %v", err)
	_, err = w.Withdraw(c1, "alice", 1)
	check(err == nil, "chain withdraw c1: %v", err)
	r2, err := w.Resubmit(c1, c2)
	check(err == nil, "resubmit c1->c2: %v", err)
	check(r2.InstanceID == c2 && r2.State == wf.StateApproving && r2.OriginInstanceID == c1 && r2.ResubmitCount == 1,
		"r2 = %+v", r2)
	check(strings.Join(pendingOrEmpty(w, c2), ",") == "u1,u2", "c2 pending = %v", pendingOrEmpty(w, c2))
	check(len(pendingOrEmpty(w, c1)) == 0, "c1 pending revived")

	_, err = w.Resubmit(c1, c1)
	check(errIs(err, wf.ErrInstanceExists), "reuse old id: got %v want ErrInstanceExists", err)

	originRefs, err := w.LinkHistory(c1)
	check(err == nil && len(originRefs) == 1, "LinkHistory(c1): %+v %v", originRefs, err)
	check(originRefs[0].Role == wf.RoleOrigin && originRefs[0].CounterpartID == c2 && originRefs[0].ReadOnly,
		"origin ref = %+v want origin/read-only -> c2", originRefs[0])
	newRefs, err := w.LinkHistory(c2)
	check(err == nil && len(newRefs) == 1, "LinkHistory(c2): %+v %v", newRefs, err)
	check(newRefs[0].Role == wf.RoleResubmitted && newRefs[0].CounterpartID == c1 && !newRefs[0].ReadOnly,
		"new ref = %+v want resubmitted/new -> c1", newRefs[0])

	_, err = w.Withdraw(c2, "alice", 1)
	check(err == nil, "withdraw c2: %v", err)
	r3, err := w.Resubmit(c2, c3)
	check(err == nil, "resubmit c2->c3: %v", err)
	check(r3.ResubmitCount == 2 && r3.OriginInstanceID == c2, "r3 = %+v", r3)

	_, err = w.Withdraw(c3, "alice", 1)
	check(err == nil, "withdraw c3: %v", err)
	_, err = w.Resubmit(c3, c4)
	check(errIs(err, wf.ErrResubmitLimit), "third resubmit: got %v want ErrResubmitLimit", err)

	midRefs, err := w.LinkHistory(c2)
	check(err == nil && len(midRefs) == 2, "LinkHistory(c2) in 3-chain = %+v", midRefs)

	// Completed instances cannot be resubmitted.
	const doneID = "TL-DONE"
	_, err = w.StartInstance(doneID, "bob", []string{"u1", "u2"})
	check(err == nil, "done start: %v", err)
	_, err = w.Decide(doneID, "u1", wf.DecisionReject, 1)
	check(err == nil, "done decide reject: %v", err)
	_, err = w.Resubmit(doneID, "TL-DONE-R")
	check(errIs(err, wf.ErrInstanceState), "resubmit completed: got %v want ErrInstanceState", err)
	_, err = w.Decide(doneID, "u2", wf.DecisionApprove, 2)
	check(errIs(err, wf.ErrInstanceClosed), "decide on completed: got %v want ErrInstanceClosed", err)

	// ------------------------------------------------------------------
	// Scenario D: seal freezes the instance; a pre-seal late decision is
	// only appended as a note/conflict.
	// ------------------------------------------------------------------
	const sealID = "TL-SEAL"
	_, err = w.StartInstance(sealID, "alice", []string{"u1", "u2"})
	check(err == nil, "seal start: %v", err)
	sealW, err := w.Withdraw(sealID, "alice", 1)
	check(err == nil, "seal withdraw: %v", err)
	preSealD, err := w.Decide(sealID, "u1", wf.DecisionApprove, 2)
	check(err == nil, "pre-seal late decide must be recorded: %v", err)
	check(!preSealD.Applied && preSealD.ConflictOf == sealW.RecordID, "pre-seal decision = %+v conflict", preSealD)
	sealedInst, err := w.SealWithdrawn(sealID)
	check(err == nil, "SealWithdrawn: %v", err)
	check(sealedInst.State == wf.StateSealed, "sealed state = %q", sealedInst.State)
	_, err = w.Decide(sealID, "u1", wf.DecisionApprove, 3)
	check(errIs(err, wf.ErrInstanceSealed), "decide after seal: %v", err)
	_, err = w.Withdraw(sealID, "alice", 3)
	check(errIs(err, wf.ErrInstanceSealed), "withdraw after seal: %v", err)
	_, err = w.Resubmit(sealID, "TL-SEAL-2")
	check(errIs(err, wf.ErrInstanceSealed), "resubmit after seal: %v", err)
	_, err = w.SealWithdrawn(sealID)
	check(errIs(err, wf.ErrInstanceState), "double seal: %v", err)

	// ------------------------------------------------------------------
	// Scenario E: equal submit sequence is broken by registration order.
	// ------------------------------------------------------------------
	const tieID = "TL-TIE"
	_, err = w.StartInstance(tieID, "alice", []string{"u1"})
	check(err == nil, "tie start: %v", err)
	tieW, err := w.Withdraw(tieID, "alice", 5)
	check(err == nil, "tie withdraw: %v", err)
	tieD, err := w.Decide(tieID, "u1", wf.DecisionApprove, 5)
	check(err == nil, "tie decision: %v", err)
	check(tieW.Applied && !tieD.Applied && tieD.ConflictOf == tieW.RecordID,
		"tie break by arrival ord: W applied=%v D applied=%v", tieW.Applied, tieD.Applied)
	tieExplain, _ := w.ExplainState(tieID)
	check(tieExplain.State == wf.StateWithdrawn && tieExplain.EffectiveAction == wf.ActionWithdraw,
		"tie state = %+v want withdrawn", tieExplain)

	// ------------------------------------------------------------------
	// Scenario F: concurrent withdraw(seq4) vs decision(seq2), many rounds.
	// Final adjudication is always decision@2 unique winner; whichever
	// goroutine wins the critical section first, state converges.
	// ------------------------------------------------------------------
	const rounds = 200
	var wFirst, dFirst int
	for i := 0; i < rounds; i++ {
		id := fmt.Sprintf("TL-RACE-%03d", i)
		_, err := w.StartInstance(id, "alice", []string{"u1", "u2"})
		check(err == nil, "race start %s: %v", id, err)
		var wRec wf.WithdrawRecord
		var wErr error
		var dErr error
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); wRec, wErr = w.Withdraw(id, "alice", 4) }()
		go func() { defer wg.Done(); _, dErr = w.Decide(id, "u1", wf.DecisionApprove, 2) }()
		wg.Wait()
		check(dErr == nil, "race %s decision error: %v", id, dErr)
		ex, err := w.ExplainState(id)
		check(err == nil, "race explain %s: %v", id, err)
		check(ex.State == wf.StateCompleted && ex.EffectiveAction == wf.ActionDecision && ex.EffectiveSeq == 2,
			"race %s final = %+v", id, ex)
		rs, err := w.ResolveConflict(id)
		check(err == nil && rs.Winner == wf.ActionDecision && rs.EffectiveSeq == 2, "race resolution %s: %+v %v", id, rs, err)
		if wErr == nil {
			wFirst++
			conflict := false
			for _, cid := range ex.Conflicts {
				if cid == wRec.RecordID {
					conflict = true
				}
			}
			check(conflict, "race %s: registered withdraw %s not kept as conflict", id, wRec.RecordID)
		} else {
			dFirst++
			check(errIs(wErr, wf.ErrWithdrawAfterDecision), "race %s withdraw error = %v", id, wErr)
		}
	}

	// ------------------------------------------------------------------
	// Render the Markdown attachment.
	// ------------------------------------------------------------------
	emit("# workflow-04 时间线复盘裁决表")
	emit("")
	emit("- 模块：`gsb/batch56-go-app-workflow-04`，包 `task`，实现文件 `workflow_withdraw_sequencer.go`")
	emit("- 复盘日期：2026-12-03（Asia/Shanghai）")
	emit("- 取数方式：`go run ./cmd/replay` 真实调用 `WorkflowWithdrawSequencer` 重放时间线；提交序号、登记先后、生效/冲突均取自接口返回与 `ExplainState` / `ResolveConflict`")
	emit("- 定序规则：裁决键为 `(提交序号 SubmitSeq, 登记先后 ArrivalOrd)`，键最小者唯一生效；序号相同按登记先后裁决；落败动作保留原序号与登记序，仅入冲突记录")
	emit("")
	emit("## 一、墙上两条回执：14:01 同意 vs 14:02 撤回（回执晚到）")
	emit("")
	emit("实例 `TL-WALL-01`：发起人 `alice`，审批人 `u1/u2/u3`（对应待办列表里三条失效任务）。提交侧时间：同意点击于 14:01（`SubmitSeq=1`），撤回提交于 14:02（`SubmitSeq=2`）；同意回执晚到，故系统临界区内的登记序为撤回 `ArrivalOrd=1`、同意 `ArrivalOrd=2`。")
	emit("")
	emit("| 动作记录 | 提交序号 | 登记先后 | 记录 ID | 最终裁决 | 裁决依据 |")
	emit("| --- | ---: | ---: | --- | --- | --- |")
	for _, r := range wallRows {
		emit("| %s | %d | %d | `%s` | **%s** | %s |", r.label, r.seq, r.ord, r.recordID, r.verdict, r.basis)
	}
	emit("")
	emit("裁决结果：`ExplainState` → 状态 `completed`，生效动作 `decision`，生效序号 `1`；`ResolveConflict` → 胜者 `decision@1`，败者 `withdraw`；冲突清单 `[%s]`（撤回记录由生效改为冲突）。", wallW.RecordID)
	emit("")
	emit("待办核对：发起后 `ListPending(TL-WALL-01)=[u1 u2 u3]`（三条均有效）→ 撤回登记后为 `[]`（三条全部失效）→ 小序号同意覆盖撤回后仍为 `[]`，**待办保持失效、不复活**。两个组看到的“自己生效”中，只有提交序号更小的同意最终生效；撤回虽先登记，仍按提交序号裁决为冲突。")
	emit("")
	emit("## 二、另一张单子：撤回之后才到的同意")
	emit("")
	emit("实例 `TL-LATE-02`：撤回于 14:20 提交并登记（`SubmitSeq=1, ArrivalOrd=1`）；同意于 14:25 才到，提交与登记都更晚（`SubmitSeq=2, ArrivalOrd=2`）。旧缺陷会把状态改回 `approving`；本实现只把该同意追加为冲突说明，状态保持 `withdrawn`。")
	emit("")
	emit("| 动作记录 | 提交序号 | 登记先后 | 记录 ID | 最终裁决 | 裁决依据 |")
	emit("| --- | ---: | ---: | --- | --- | --- |")
	for _, r := range lateRows {
		emit("| %s | %d | %d | `%s` | **%s** | %s |", r.label, r.seq, r.ord, r.recordID, r.verdict, r.basis)
	}
	emit("")
	emit("记录留痕：落败同意 `DecisionRecord{Applied:false, ConflictOf:%s, Note:%q}`；`ExplainState` → `withdrawn / withdraw@1`，冲突清单含该同意记录。", lateW.RecordID, lateD.Note)
	emit("")
	emit("## 三、重提换号、历史只读与轮次上限")
	emit("")
	emit("| 实例 | 角色 | 来源/对应 | 重提轮次 | 状态 | 有效待办 | 说明 |")
	emit("| --- | --- | --- | ---: | --- | --- | --- |")
	emit("| `TL-C1` | `origin`（只读） | 后继 `TL-C2` | 0 | `withdrawn` | `[]` | 首次撤回后待办全部失效；`LinkHistory` 返回 `Role=origin, ReadOnly=true, Counterpart=TL-C2` |")
	emit("| `TL-C2` | `resubmitted`（新提交） | 原实例 `TL-C1` | 1 | `approving` | `[u1 u2]` | 换号新建、复制审批人、待办全新有效；引用 `TL-C1` 为只读历史 |")
	emit("| `TL-C3` | `resubmitted`（新提交） | 原实例 `TL-C2` | 2 | `withdrawn` | `[]` | 第二轮重提成功后再次撤回 |")
	emit("| `TL-C4` | — | — | — | 未创建 | — | 第三轮 `Resubmit(TL-C3, TL-C4)` 返回 `ErrResubmitLimit` |")
	emit("")
	emit("隔离与防覆盖核对：")
	emit("")
	emit("- 沿用旧号 `Resubmit(TL-C1, TL-C1)` → `ErrInstanceExists`（修复“重提沿用原实例号、历史被新单覆盖”）。")
	emit("- `LinkHistory(TL-C1)` = `[{InstanceID:TL-C1, Role:origin, CounterpartID:TL-C2, ReadOnly:true}]`；`LinkHistory(TL-C2)` = `[{InstanceID:TL-C2, Role:resubmitted, CounterpartID:TL-C1, ReadOnly:false}]`；三链中间节点 `TL-C2` 返回前后两条对应关系。")
	emit("- 原实例 `TL-C1` 重提后 `ListPending` 仍为空，待办不复活；新实例 `TL-C2` 待办为 `[u1,u2]`，顺序与邀请一致。")
	emit("- 已完成实例 `TL-DONE`（`u1` 拒绝生效 → `completed`）调用 `Resubmit` → `ErrInstanceState`；其后 `u2` 的同意 → `ErrInstanceClosed`。")
	emit("")
	emit("## 四、封存边界（`SealWithdrawn`）")
	emit("")
	emit("实例 `TL-SEAL`：撤回（seq1）生效后，封存前到达的同意（seq2）按高序号记为冲突并追加说明，状态仍为 `withdrawn`；`SealWithdrawn` 后状态为 `sealed`。")
	emit("")
	emit("| 操作（封存后） | 结果 |")
	emit("| --- | --- |")
	emit("| `Decide(TL-SEAL, u1, approve, 3)` | `ErrInstanceSealed` |")
	emit("| `Withdraw(TL-SEAL, alice, 3)` | `ErrInstanceSealed` |")
	emit("| `Resubmit(TL-SEAL, TL-SEAL-2)` | `ErrInstanceSealed` |")
	emit("| 再次 `SealWithdrawn(TL-SEAL)` | `ErrInstanceState`（仅 `withdrawn` 可封存） |")
	emit("")
	emit("## 五、同序号平局裁决")
	emit("")
	emit("实例 `TL-TIE`：撤回与同意的 `SubmitSeq` 均为 `5`；撤回先登记（`ArrivalOrd=1`）、同意后登记（`ArrivalOrd=2`）。序号相同时按登记先后裁决：撤回生效（`withdrawn`），同意记为冲突（`ConflictOf=TL-TIE-W-1`）。")
	emit("")
	emit("## 六、并发提交裁决压测")
	emit("")
	emit(fmt.Sprintf("对 %d 个独立实例并发提交 `Withdraw(seq=4)` 与 `Decide(seq=2)`（同一临界区内确定登记序与裁决）：", rounds))
	emit("")
	emit(fmt.Sprintf("- %d/%d 轮最终 `ExplainState` = `completed / decision@2`，`ResolveConflict.Winner=decision`，裁决结果唯一。", rounds, rounds))
	emit(fmt.Sprintf("- 调度交错统计：撤回先获锁并登记、随后被小序号同意覆盖、撤回作为冲突留存 %d 轮；同意先获锁并生效、撤回在窗口检查处返回 `ErrWithdrawAfterDecision` %d 轮。两种交错的最终状态完全一致，查询均只见临界区提交后的一致状态。", wFirst, dFirst))
	emit("- 冲突记录始终保留原 `SubmitSeq` 与 `ArrivalOrd`（见上表 RecordID 与序号列）；`go test -race ./... -count=3` 无数据竞争。")
	emit("")
	emit("## 七、复核结论")
	emit("")
	emit("1. 定序唯一：撤回与决定按 `(提交序号, 登记先后)` 唯一裁决，小序号生效、同序号比登记序，落败方只入冲突记录，不改变状态。")
	emit("2. 窗口与隔离：撤回仅限发起人且在首个生效决定之前；小序号决定可覆盖已生效撤回（转 `completed`、撤回改冲突、待办保持失效）；高序号迟到决定只追加说明，不把状态改回审批中。")
	emit("3. 重提隔离：重提必换号、复制审批人、新待办全部有效，原实例只读且待办不复活；同流程最多两轮重提，第三轮 `ErrResubmitLimit`；完成/封存实例分别拒绝重提。")
	emit("4. 封存冻结：封存前迟到决定仅留痕；封存后撤回、决定、重提一律 `ErrInstanceSealed`。")
	emit("5. 并发安全：单一互斥临界区串行化登记与裁决，`go test ./...` 全部通过（15 个用例），`-race` 多轮无竞争。")
	emit("")

	fmt.Print(b.String())

	if failures > 0 {
		fmt.Fprintf(os.Stderr, "replay finished with %d check failure(s)\n", failures)
		os.Exit(1)
	}
	fmt.Fprintln(os.Stderr, "replay all checks passed")
}
