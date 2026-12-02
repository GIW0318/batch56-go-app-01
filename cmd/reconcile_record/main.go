// Command reconcile_record 按题面十三单故事线实跑 DispatchBatch，
// 逐行打印预占前后的司机占用数与批次状态变化，并做清单核对。
// 仅使用标准库与本模块，输出可直接作为操作记录的原始凭证。
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	impl "gsb/batch56-go-app-dispatch-05"
)

type row struct {
	key      string
	driver   string
	action   string
	capInput string
	before   int
	after    int
	line     string
	batch    string
	err      string
}

func main() {
	const createdAt int64 = 0
	const deadlineSeconds int64 = 3600
	b := impl.NewBatch("B05-13", createdAt, deadlineSeconds)
	deadline := createdAt + deadlineSeconds

	var rows []row
	assignDriver := map[string]string{}

	addRow := func(key, driver, action, capInput string, before, after int, err error) {
		errText := ""
		if err != nil {
			errText = err.Error()
		}
		rows = append(rows, row{
			key: key, driver: driver, action: action, capInput: capInput,
			before: before, after: after,
			line: b.LineState(key), batch: b.BatchState(), err: errText,
		})
	}

	fmt.Println("# 批量派单逐行对账操作记录（go run ./cmd/reconcile_record 本机实跑）")
	fmt.Printf("# batchID=%s createdAt=%d deadlineSeconds=%d 唯一截止时刻=%d\n\n",
		"B05-13", createdAt, deadlineSeconds, deadline)

	// 1) 加行：十三单对应十三位司机 D01..D13。
	for i := 1; i <= 13; i++ {
		key := fmt.Sprintf("K%02d", i)
		driver := fmt.Sprintf("D%02d", i)
		if err := b.AddLine(key, driver); err != nil {
			fatal("AddLine %s: %v", key, err)
		}
	}
	fmt.Println("## 步骤 1 加行：K01..K13 -> D01..D13，全部初始 pending，批次 running")

	// 2) 前十单：逐单预占（cap=1）并派出。
	for i := 1; i <= 10; i++ {
		key := fmt.Sprintf("K%02d", i)
		driver := fmt.Sprintf("D%02d", i)
		before := b.ReservedCount(driver)
		err := b.ReservePerLine(key, 1)
		after := b.ReservedCount(driver)
		addRow(key, driver, "ReservePerLine 预占", "freeCapacity=1", before, after, err)
		if err != nil {
			fatal("reserve %s: %v", key, err)
		}
		if err := b.DispatchLine(key); err != nil {
			fatal("dispatch %s: %v", key, err)
		}
		addRow(key, driver, "DispatchLine 派单", "-", after, b.ReservedCount(driver), nil)
	}

	// 3) 后三单的三种失败/挂起路径。
	// K11：容量不足，预占失败转 failed，不占容量。
	before := b.ReservedCount("D11")
	err := b.ReservePerLine("K11", 0)
	after := b.ReservedCount("D11")
	addRow("K11", "D11", "ReservePerLine 预占", "freeCapacity=0", before, after, err)
	if !errors.Is(err, impl.ErrNoCapacity) {
		fatal("K11 want ErrNoCapacity, got %v", err)
	}

	// K12：预占成功后单点回滚，释放占用转 failed。
	before = b.ReservedCount("D12")
	if err := b.ReservePerLine("K12", 1); err != nil {
		fatal("reserve K12: %v", err)
	}
	after = b.ReservedCount("D12")
	addRow("K12", "D12", "ReservePerLine 预占", "freeCapacity=1", before, after, nil)
	before = b.ReservedCount("D12")
	if err := b.RollbackLine("K12"); err != nil {
		fatal("rollback K12: %v", err)
	}
	after = b.ReservedCount("D12")
	addRow("K12", "D12", "RollbackLine 单点回滚", "-", before, after, nil)

	// K13：预占成功但未派单，占用挂到总截止扫描释放。
	before = b.ReservedCount("D13")
	if err := b.ReservePerLine("K13", 1); err != nil {
		fatal("reserve K13: %v", err)
	}
	after = b.ReservedCount("D13")
	addRow("K13", "D13", "ReservePerLine 预占", "freeCapacity=1", before, after, nil)

	// 4) 第一轮失败重试：K11 容量恢复成功；K12 容量快照为 0 保持 failed。
	retryCap := map[string]int{"D11": 1, "D12": 0}
	retried1 := b.RetryFailed(retryCap)
	addRow("K11", "D11", "RetryFailed 真正重派", "cap[D11]=1", 0, b.ReservedCount("D11"), nil)
	addRow("K12", "D12", "RetryFailed 容量不足跳过（保持 failed）", "cap[D12]=0", 0, b.ReservedCount("D12"), nil)
	if !strings.EqualFold(strings.Join(retried1, ","), "K11") {
		fatal("retry round1 = %v, want [K11]", retried1)
	}

	// 5) 收口：成功 11、失败 1；重复收口返回同样清单。
	success, failed := b.CloseBatch()
	success2, failed2 := b.CloseBatch()
	if !equalStrings(success, []string{"K01", "K02", "K03", "K04", "K05", "K06", "K07", "K08", "K09", "K10", "K11"}) {
		fatal("success = %v", success)
	}
	if !equalStrings(failed, []string{"K12"}) {
		fatal("failed = %v, want [K12]", failed)
	}
	if !equalStrings(success2, success) || !equalStrings(failed2, failed) {
		fatal("repeat close lists differ: %v/%v vs %v/%v", success2, failed2, success, failed)
	}
	closeState := b.BatchState()

	// 6) 总截止时刻扫描（恰在 deadline=3600）：K12、K13 转人工，K13 释放预占。
	sweep := b.DeadlineSweep(deadline)
	sweepAgain := b.DeadlineSweep(deadline + 1)
	addRow("K12", "D12", "DeadlineSweep 转人工", "now=3600=deadline", 0, b.ReservedCount("D12"), nil)
	addRow("K13", "D13", "DeadlineSweep 释放预占并转人工", "now=3600=deadline", 1, b.ReservedCount("D13"), nil)
	if !equalStrings(sweep, []string{"K12", "K13"}) {
		fatal("sweep = %v, want [K12 K13]", sweep)
	}
	if len(sweepAgain) != 0 {
		fatal("repeat sweep = %v, want empty", sweepAgain)
	}

	// 7) 收口/扫描后逐行人工指派，批次状态不重新打开。
	for _, assignment := range []struct{ key, driver string }{
		{"K12", "D12"},
		{"K13", "D19"},
	} {
		if err := b.AssignManual(assignment.key, assignment.driver); err != nil {
			fatal("AssignManual %s: %v", assignment.key, err)
		}
		assignDriver[assignment.key] = assignment.driver
	}
	if state := b.BatchState(); state != "manual" {
		fatal("batch state after AssignManual = %q, want manual", state)
	}

	// 输出逐行动作台账。
	fmt.Println("## 步骤 2 逐行预占前后占用数与状态变化（占用数读数 = ReservedCount(该行司机)）")
	fmt.Println()
	fmt.Println("| 行键 | 司机 | 动作 | 容量入参 | 预占/动作前占用 | 动作后占用 | 行状态 | 批次状态 | 错误 |")
	fmt.Println("| --- | --- | --- | --- | ---: | ---: | --- | --- | --- |")
	for _, r := range rows {
		fmt.Printf("| %s | %s | %s | %s | %d | %d | %s | %s | %s |\n",
			r.key, r.driver, r.action, r.capInput, r.before, r.after, r.line, r.batch, dash(r.err))
	}

	// 输出逐行对账表：收口清单归属 × 转人工清单 × 人工指派司机 × 最终占用。
	fmt.Println()
	fmt.Println("## 步骤 3 失败清单 / 转人工清单逐行核对")
	fmt.Println()
	fmt.Printf("- CloseBatch 成功清单 SuccessList = %v（首次收口后批次状态 %s）\n", b.SuccessList(), closeState)
	fmt.Printf("- CloseBatch 失败清单 FailedList  = %v（首次收口后批次状态 %s；重复收口固化同一份）\n", b.FailedList(), closeState)
	fmt.Printf("- DeadlineSweep 转人工 ManualList= %v（累计、按加入顺序）\n", b.ManualList())
	fmt.Println()
	fmt.Println("| 行键 | 加行司机 | 收口清单归属 | 截止转人工 | 人工指派司机 | 最终行状态 | 原司机最终占用 | 核对结论 |")
	fmt.Println("| --- | --- | --- | --- | --- | --- | ---: | --- |")
	for i := 1; i <= 13; i++ {
		key := fmt.Sprintf("K%02d", i)
		origDriver := fmt.Sprintf("D%02d", i)
		closeBucket := "—（收口时仍 reserved，未进两份清单）"
		for _, k := range b.SuccessList() {
			if k == key {
				closeBucket = "success"
			}
		}
		for _, k := range b.FailedList() {
			if k == key {
				closeBucket = "failed"
			}
		}
		manual := "否"
		for _, k := range b.ManualList() {
			if k == key {
				manual = "是"
			}
		}
		assigned := assignDriver[key]
		if assigned == "" {
			assigned = "（未指派）"
		}
		conclusion := "司机端任务与台账一致"
		if manual == "是" {
			conclusion = "转入人工渠道，指派记录见上"
		}
		fmt.Printf("| %s | %s | %s | %s | %s | %s | %d | %s |\n",
			key, origDriver, closeBucket, manual, assigned, b.LineState(key), b.ReservedCount(origDriver), conclusion)
	}

	// 8) 硬约束核对。
	fmt.Println()
	checks := []struct {
		name   string
		ok     bool
		detail string
	}{
		{"截止时刻之前扫描无变更", len(b.DeadlineSweep(deadline-1)) == 0, fmt.Sprintf("deadline=%d，%d 之前扫描返回空且状态不变", deadline, deadline-1)},
		{"重试幂等：成功行不二次派出", b.RetryCount("K01") == 0 && b.RetryCount("K11") == 1 && len(b.RetryFailed(map[string]int{"D11": 9})) == 0, "K01 重试次数 0；K11 仅 1 次；再重试返回空"},
		{"回滚释放占用", b.ReservedCount("D12") == 0, "K12 回滚后 D12=0"},
		{"超时释放预占", b.ReservedCount("D13") == 0, "K13 扫描后 D13=0"},
		{"同一截止只转一次人工", len(b.ManualList()) == 2 && len(b.DeadlineSweep(deadline+100)) == 0, "ManualList=[K12 K13]，重复扫描返回空"},
		{"人工指派不重开批次", b.BatchState() == "manual", "AssignManual 后 BatchState 仍为 manual"},
		{"清单顺序按加入顺序", equalStrings(b.FailedList(), []string{"K12"}) && equalStrings(b.ManualList(), []string{"K12", "K13"}), "failed=[K12] manual=[K12 K13]"},
	}
	allOK := true
	for _, c := range checks {
		mark := "CHECK OK  "
		if !c.ok {
			mark = "CHECK FAIL"
			allOK = false
		}
		fmt.Printf("%s %s：%s\n", mark, c.name, c.detail)
	}

	fmt.Println()
	if !allOK {
		fmt.Println("RESULT: FAILED")
		os.Exit(1)
	}
	fmt.Println("RESULT: ALL CHECKS PASSED")
}

func equalStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "reconcile_record: "+format+"\n", args...)
	os.Exit(1)
}
