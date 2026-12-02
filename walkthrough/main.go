package main

import (
	"fmt"
	"os"
	"sync"

	task "gsb/batch56-go-app-dispatch-09"
)

func dump(title string, r *task.MultiStopRoute) {
	fmt.Printf("【%s】state=%s lockedPrefix=%d order=%v\n", title, r.State(), r.LockedPrefix(), r.Order())
	for _, stop := range r.Stops() {
		fmt.Printf("  seq=%d id=%s window=[%d,%d] planned=%d actual=%d state=%s\n",
			stop.Seq, stop.StopID, stop.OpenMinute, stop.CloseMinute,
			stop.PlannedMinute, stop.ActualMinute, stop.State)
	}
}

func must(err error, ctx string) {
	if err != nil {
		fmt.Printf("!! %s 意外失败: %v\n", ctx, err)
		os.Exit(1)
	}
}

// walkthroughReject 推演：改道方案违反窗口被整次拒绝，原顺序、原计划时刻、原窗口全部保持；
// 同一份方案重复提交结果一致；可行方案生效后重复提交也不再改变路线。
func walkthroughReject() {
	fmt.Println("================ 推演一：改道被拒后原路线保持 ================")
	r, err := task.NewRoute("R-REJECT", 0, 10)
	must(err, "NewRoute")
	must(addStop(r, "s-1", 0, 100), "AddStop s-1")
	must(addStop(r, "s-2", 0, 25), "AddStop s-2")
	must(addStop(r, "s-3", 0, 60), "AddStop s-3")
	must(r.LockDepartedSegment(1), "LockDepartedSegment(1)")

	before := r.Stops()
	dump("提交改道前", r)

	plan := task.ReorderPlan{Order: []int{3, 2}}
	fmt.Println("\n手动推算方案 [3,2]：从 s-1 计划时刻 10 出发 -> 行进 10 分到达 s-3@20（窗 0..60 通过）")
	fmt.Println("-> 再行进 10 分到达 s-2@30，s-2 窗口 0..25，30 > 25，违反窗口，后续不再推算")

	proposed, err := r.ProposeReorder(plan.Order)
	must(err, "ProposeReorder")
	fmt.Printf("\nProposeReorder 只做排列校验，方案已受理: %+v\n", proposed)

	if err := r.ValidateRemaining(plan); err != task.ErrWindowViolation {
		fmt.Printf("!! 期望 ErrWindowViolation, 得到 %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("ValidateRemaining 返回: %v（路线未做任何改写）\n", task.ErrWindowViolation)

	for attempt := 1; attempt <= 2; attempt++ {
		if _, err := r.ApplyReorder(plan); err != task.ErrWindowViolation {
			fmt.Printf("!! 第 %d 次提交期望 ErrWindowViolation, 得到 %v\n", attempt, err)
			os.Exit(1)
		}
		fmt.Printf("ApplyReorder 第 %d 次提交返回: %v\n", attempt, task.ErrWindowViolation)
	}

	dump("两次被拒后", r)
	after := r.Stops()
	if fmt.Sprint(after) != fmt.Sprint(before) {
		fmt.Println("!! 拒绝后路线发生了变化")
		os.Exit(1)
	}
	fmt.Println("校验：拒绝前后 Stops() 完全一致，顺序/计划时刻/窗口/锁定前缀均保持，无部分调整残留")

	fmt.Println("\n--- 对照：可行方案整次生效，且重复提交结果一致 ---")
	ok, err := task.NewRoute("R-OK", 0, 10)
	must(err, "NewRoute")
	must(addStop(ok, "s-1", 0, 100), "AddStop s-1")
	must(addStop(ok, "s-2", 0, 60), "AddStop s-2")
	must(addStop(ok, "s-3", 0, 60), "AddStop s-3")
	must(ok.LockDepartedSegment(1), "LockDepartedSegment(1)")

	feasible := task.ReorderPlan{Order: []int{3, 2}}
	applied, err := ok.ApplyReorder(feasible)
	must(err, "ApplyReorder 可行方案")
	dump("可行方案首次生效后", ok)
	fmt.Printf("ApplyReorder 返回生效方案: %+v\n", applied)
	firstSnapshot := ok.Stops()

	again, err := ok.ApplyReorder(feasible)
	must(err, "ApplyReorder 重复提交")
	dump("同一份方案再次提交后", ok)
	if fmt.Sprint(ok.Stops()) != fmt.Sprint(firstSnapshot) {
		fmt.Println("!! 重复提交导致路线再次变化")
		os.Exit(1)
	}
	fmt.Printf("再次提交返回: %+v；快照对比一致：顺序/计划时刻/窗口均未再变化，调用次数不改变路线\n", again)
}

// walkthroughShift 推演：到站并入已出发段、迟到产生正偏移整体顺延、早到产生负偏移整体回移、
// 重复/并发上报不重复计数、未到站站点拒绝顺延、跳站拒绝。
func walkthroughShift() {
	fmt.Println("================ 推演二：到站后的窗口顺延 ================")
	r, err := task.NewRoute("R-SHIFT", 0, 20)
	must(err, "NewRoute")
	must(addStop(r, "s-1", 0, 100), "AddStop s-1")
	must(addStop(r, "s-2", 20, 120), "AddStop s-2")
	must(addStop(r, "s-3", 40, 140), "AddStop s-3")
	dump("到站前（计划 20/40/60）", r)

	arrived, err := r.ArriveStop(1, 45)
	must(err, "ArriveStop(1,45)")
	fmt.Printf("\nArriveStop(1,45) -> actual=%d state=%s，s-1 并入已出发段，lockedPrefix=%d\n",
		arrived.ActualMinute, arrived.State, r.LockedPrefix())

	if _, err := r.ArriveStop(3, 80); err != task.ErrOutOfOrder {
		fmt.Printf("!! 期望 ErrOutOfOrder, 得到 %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("跳站到达 s-3 返回: %v（到站按序号单调推进）\n", task.ErrOutOfOrder)

	if _, err := r.ShiftWindows(2); err != task.ErrNotArrived {
		fmt.Printf("!! 期望 ErrNotArrived, 得到 %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("对未到达的 s-2 调用 ShiftWindows 返回: %v\n", task.ErrNotArrived)

	shifted, err := r.ShiftWindows(1)
	must(err, "ShiftWindows(1)")
	fmt.Printf("\n偏移 = 实际 45 - 计划 20 = +25，被顺延站点 %d 个：\n", len(shifted))
	for _, stop := range shifted {
		fmt.Printf("  seq=%d id=%s 窗口整体平移至 [%d,%d]，计划时刻平移至 %d\n",
			stop.Seq, stop.StopID, stop.OpenMinute, stop.CloseMinute, stop.PlannedMinute)
	}
	dump("顺延后（s-1 记录不改）", r)

	first, _ := r.Stop(1)
	if first.OpenMinute != 0 || first.CloseMinute != 100 || first.PlannedMinute != 20 || first.ActualMinute != 45 {
		fmt.Println("!! 已到站站点记录被修改")
		os.Exit(1)
	}
	second, _ := r.Stop(2)
	third, _ := r.Stop(3)
	if second.OpenMinute != 45 || second.CloseMinute != 145 || second.PlannedMinute != 65 ||
		third.OpenMinute != 65 || third.CloseMinute != 165 || third.PlannedMinute != 85 {
		fmt.Println("!! 顺延结果不符合整体平移规则")
		os.Exit(1)
	}
	fmt.Println("校验：s-1 原记录保持；s-2/s-3 两个边界与计划时刻使用同一 +25 偏移，open<=close 仍成立，顺序不变")

	fmt.Println("\n--- 重复上报与并发上报：同一站点只记一次 ---")
	repeat, err := r.ArriveStop(1, 50)
	must(err, "ArriveStop(1,50) 重复上报")
	fmt.Printf("重复上报 s-1@50 -> actual 更新为 %d，state=%s；lockedPrefix 仍为 %d，下一未到站仍是 s-2\n",
		repeat.ActualMinute, repeat.State, r.LockedPrefix())

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := r.ArriveStop(1, 50); err != nil {
				fmt.Printf("!! 并发上报意外报错: %v\n", err)
				os.Exit(1)
			}
		}()
	}
	wg.Wait()
	dump("20 个并发重复上报后", r)
	pendingSecond, _ := r.Stop(2)
	if r.LockedPrefix() != 1 || pendingSecond.State != task.StopPending {
		fmt.Println("!! 并发上报导致重复计数或跳段")
		os.Exit(1)
	}
	fmt.Println("校验：lockedPrefix 仍为 1，s-2 仍 pending，同一站点未记两次、未跳段")

	fmt.Println("\n--- 负偏移：早到导致窗口整体回移 ---")
	early, err := task.NewRoute("R-EARLY", 0, 20)
	must(err, "NewRoute")
	must(addStop(early, "e-1", 10, 100), "AddStop e-1")
	must(addStop(early, "e-2", 30, 120), "AddStop e-2")
	if _, err := early.ArriveStop(1, 10); err != nil {
		fmt.Printf("!! 早到上报失败: %v\n", err)
		os.Exit(1)
	}
	back, err := early.ShiftWindows(1)
	must(err, "ShiftWindows 负偏移")
	fmt.Printf("偏移 = 实际 10 - 计划 20 = -10，回移站点 %d 个：\n", len(back))
	for _, stop := range back {
		fmt.Printf("  seq=%d id=%s 窗口回移至 [%d,%d]，计划时刻回移至 %d（open<=close 保持，顺序不变）\n",
			stop.Seq, stop.StopID, stop.OpenMinute, stop.CloseMinute, stop.PlannedMinute)
	}
}

func addStop(r *task.MultiStopRoute, stopID string, openMinute, closeMinute int) error {
	_, err := r.AddStop(stopID, openMinute, closeMinute)
	return err
}

func main() {
	if len(os.Args) != 2 {
		fmt.Println("用法: walkthrough [reject|shift]")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "reject":
		walkthroughReject()
	case "shift":
		walkthroughShift()
	default:
		fmt.Println("用法: walkthrough [reject|shift]")
		os.Exit(2)
	}
}
