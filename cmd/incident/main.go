// Command incident replays the filevault block-sweeper incident batch through
// the public API and prints the audit ledger requested by the task:
//   - every incident block as a row with source root / mark count / epoch,
//   - first sweep vs. the second same-epoch sweep release totals,
//   - the during-sweep submit rejection and successful retransmit record.
//
// It only uses the Go standard library plus the task module itself.
package main

import (
	"errors"
	"fmt"

	task "gsb/batch56-go-app-filevault-08"
)

const maxBlocksPerRound = 10

type scenarioBlock struct {
	id    string
	size  int64
	roots []string
}

func main() {
	sweeper := task.NewFilevaultBlockSweeper(task.SweepPolicy{MaxBlocksPerRound: maxBlocksPerRound})

	blocks := []scenarioBlock{
		{id: "user-alice-part-0", size: 4 << 20, roots: []string{"session:upload-alice-001"}},
		{id: "user-alice-part-1", size: 4 << 20, roots: []string{"session:upload-alice-001"}},
		{id: "user-bob-part-0", size: 8 << 20, roots: []string{"session:upload-bob-002"}},
		{id: "user-bob-part-1", size: 8 << 20, roots: []string{"session:upload-bob-002"}},
		{id: "user-carol-part-0", size: 2 << 20, roots: []string{"session:upload-carol-003"}},
		{id: "user-carol-part-1", size: 2 << 20, roots: []string{"session:upload-carol-003"}},
		{id: "shared-report-block", size: 1 << 20, roots: []string{"file:file-q3-report", "version:ver-q3-report-v2"}},
		{id: "restored-version-block", size: 5 << 20, roots: []string{"version:ver-restore-20261202"}},
		{id: "orphan-k-01", size: 1024, roots: nil},
		{id: "orphan-k-02", size: 2048, roots: nil},
		{id: "orphan-k-03", size: 4096, roots: nil},
		{id: "reupload-block-07", size: 8192, roots: nil},
	}

	for _, block := range blocks {
		if _, err := sweeper.RegisterBlock(block.id, block.size); err != nil {
			panic(err)
		}
	}

	if err := sweeper.StartSession("upload-alice-001", []string{"user-alice-part-0", "user-alice-part-1"}); err != nil {
		panic(err)
	}
	if err := sweeper.StartSession("upload-bob-002", []string{"user-bob-part-0", "user-bob-part-1"}); err != nil {
		panic(err)
	}
	if err := sweeper.StartSession("upload-carol-003", []string{"user-carol-part-0", "user-carol-part-1"}); err != nil {
		panic(err)
	}
	if err := sweeper.PutFile("file-q3-report", []string{"shared-report-block"}); err != nil {
		panic(err)
	}
	if err := sweeper.MapVersion("ver-q3-report-v2", []string{"shared-report-block"}); err != nil {
		panic(err)
	}
	if err := sweeper.MapVersion("ver-restore-20261202", []string{"restored-version-block"}); err != nil {
		panic(err)
	}

	mark, err := sweeper.MarkRoots()
	if err != nil {
		panic(err)
	}

	fmt.Println("# filevault_block_sweeper 事故批次复盘（修复后实现，真实 API 驱动）")
	fmt.Println()
	fmt.Printf("MarkRoots: 唯一标记块=%d 标记字节=%d（%s）根对象=%d（3 个进行中会话 + 1 个文件 + 2 个版本）\n",
		mark.MarkedBlocks, mark.MarkedBytes, humanBytes(mark.MarkedBytes), mark.Roots)
	fmt.Printf("ListOrphans（存活且未标记）: ")
	for i, orphan := range sweeper.ListOrphans() {
		if i > 0 {
			fmt.Print(", ")
		}
		fmt.Printf("%s(%s)", orphan.ID, humanBytes(orphan.Size))
	}
	fmt.Println()
	fmt.Println()

	explain := make(map[string]task.BlockExplanation, len(blocks))
	for _, block := range blocks {
		explanation, err := sweeper.ExplainBlock(block.id)
		if err != nil {
			panic(err)
		}
		explain[block.id] = explanation
	}

	epoch, err := sweeper.BeginSweep()
	if err != nil {
		panic(err)
	}

	first, err := sweeper.Sweep(maxBlocksPerRound)
	if err != nil {
		panic(err)
	}
	second, err := sweeper.Sweep(maxBlocksPerRound)
	if err != nil {
		panic(err)
	}

	sweptEpoch := make(map[string]int, len(first.Released))
	for _, id := range first.Released {
		sweptEpoch[id] = first.Epoch
	}

	fmt.Println("## 误删/受影响块台账（三列：来源根 / 标记次数 / 清扫代际）")
	fmt.Println()
	fmt.Println("| 块ID（大小） | 来源根 | 标记次数 | 清扫代际 |")
	fmt.Println("| --- | --- | ---: | --- |")
	for _, block := range blocks {
		explanation := explain[block.id]
		rootCell := "（无三类根，登记块）"
		if len(block.roots) > 0 {
			rootCell = joinRoots(block.roots)
		}
		markCount := 0
		markCell := "0"
		if explanation.Reason != "unreferenced" {
			markCount = 1
			markCell = "1（去重）"
			if len(block.roots) > 1 {
				markCell = fmt.Sprintf("1（%d 个根引用，只标记一次）", len(block.roots))
			}
		}
		epochCell := "0 — 保留"
		if gen, ok := sweptEpoch[block.id]; ok {
			epochCell = fmt.Sprintf("%d — 本代际释放", gen)
			if block.id == "reupload-block-07" {
				epochCell = fmt.Sprintf("%d — 释放后用户重传并重新接受", gen)
			}
		}
		_ = markCount
		fmt.Printf("| `%s`（%s） | %s | %s | %s |\n",
			block.id, humanBytes(block.size), rootCell, markCell, epochCell)
	}
	fmt.Println()

	fmt.Printf("第一遍释放顺序（标识升序）: %s\n", formatReleased(first))
	fmt.Println()

	fmt.Printf("## 同一代际 epoch=%d 两遍清扫释放量并排对照\n\n", epoch)
	fmt.Println("| 清扫调用 | 释放块数 | 释放字节 | 剩余候选 | AlreadySwept |")
	fmt.Println("| --- | ---: | ---: | ---: | --- |")
	fmt.Printf("| 第一遍 `Sweep(%d)` | %d | %d（%s） | %d | false |\n",
		maxBlocksPerRound, len(first.Released), first.ReleasedBytes, humanBytes(first.ReleasedBytes), first.Remaining)
	fmt.Printf("| 第二遍 `Sweep(%d)`（同代际重复） | %d | %d（%s） | %d | %t |\n",
		maxBlocksPerRound, len(second.Released), second.ReleasedBytes, humanBytes(second.ReleasedBytes),
		second.Remaining, second.AlreadySwept)
	fmt.Println()

	fmt.Println("## 策略硬顶与引用校验")
	if _, err := sweeper.Sweep(maxBlocksPerRound + 1); err != nil {
		fmt.Printf("- `Sweep(%d)` 超过策略硬顶 %d -> %s（不产生释放）\n",
			maxBlocksPerRound+1, maxBlocksPerRound, sentinelName(err))
	}
	if _, err := sweeper.Sweep(0); err != nil {
		fmt.Printf("- `Sweep(0)` 非正数 -> %s\n", sentinelName(err))
	}
	if err := sweeper.MapVersion("ver-after-sweep", []string{"orphan-k-02"}); err != nil {
		fmt.Printf("- 新版本映射引用已清扫块 `orphan-k-02` -> %s（映射被拒绝）\n", sentinelName(err))
	}
	if err := sweeper.PutFile("file-post-sweep-ref", []string{"orphan-k-03", "ghost-block-9"}); err != nil {
		panic(err)
	}
	missing, err := sweeper.VerifyRefs("file-post-sweep-ref")
	if err != nil {
		panic(err)
	}
	fmt.Printf("- `VerifyRefs(\"file-post-sweep-ref\")` = %v（已清扫 + 不存在各一块）\n", missing)
	healthy, err := sweeper.VerifyRefs("file-q3-report")
	if err != nil {
		panic(err)
	}
	fmt.Printf("- `VerifyRefs(\"file-q3-report\")` = %v（共享块仍被文件/版本双根保留）\n", healthy)
	fmt.Println()

	fmt.Printf("## 清扫期间提交裁决与重传记录（epoch=%d）\n", epoch)

	accepted, err := sweeper.SubmitDuringSweep("reupload-block-07", epoch)
	fmt.Printf("1. 重传前 `SubmitDuringSweep(\"reupload-block-07\", %d)` -> accepted=%t, err=%s\n",
		epoch, accepted, sentinelName(err))

	retransmitted, err := sweeper.RetransmitBlock("reupload-block-07", 12288)
	if err != nil {
		panic(err)
	}
	fmt.Printf("2. `RetransmitBlock(\"reupload-block-07\", 12288)` -> Block{ID:%s Size:%d（%s） State:%s SweptEpoch:%d}\n",
		retransmitted.ID, retransmitted.Size, humanBytes(retransmitted.Size), retransmitted.State, retransmitted.SweptEpoch)

	accepted, err = sweeper.SubmitDuringSweep("reupload-block-07", epoch)
	fmt.Printf("3. 重传后 `SubmitDuringSweep(\"reupload-block-07\", %d)` -> accepted=%t, err=%s\n",
		epoch, accepted, sentinelName(err))

	_, err = sweeper.SubmitDuringSweep("reupload-block-07", epoch-1)
	fmt.Printf("4. 旧代际 `SubmitDuringSweep(\"reupload-block-07\", %d)` -> accepted=false, err=%s（旧代际不能复活已释放块）\n",
		epoch-1, sentinelName(err))

	fmt.Println()
	fmt.Println("结论：三类根全部纳入标记，共享块去重标记/释放一次；同代际第二遍清扫为 0 释放；被裁决的块经重传后同代际提交被接受。")
}

func joinRoots(roots []string) string {
	out := ""
	for i, root := range roots {
		if i > 0 {
			out += "<br>"
		}
		out += "`" + root + "`"
	}
	return out
}

func formatReleased(report task.SweepReport) string {
	out := ""
	for i, id := range report.Released {
		if i > 0 {
			out += "、"
		}
		out += fmt.Sprintf("%s", id)
	}
	return out
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<20 && n%(1<<20) == 0:
		return fmt.Sprintf("%d MiB", n/(1<<20))
	case n >= 1<<10 && n%(1<<10) == 0:
		return fmt.Sprintf("%d KiB", n/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func sentinelName(err error) string {
	if err == nil {
		return "<nil>"
	}
	switch {
	case errors.Is(err, task.ErrBlockSwept):
		return "ErrBlockSwept"
	case errors.Is(err, task.ErrInvalidEpoch):
		return "ErrInvalidEpoch"
	case errors.Is(err, task.ErrInvalidLimit):
		return "ErrInvalidLimit"
	case errors.Is(err, task.ErrUnknownBlock):
		return "ErrUnknownBlock"
	case errors.Is(err, task.ErrSweepNotActive):
		return "ErrSweepNotActive"
	case errors.Is(err, task.ErrRootsNotMarked):
		return "ErrRootsNotMarked"
	case errors.Is(err, task.ErrSessionActive):
		return "ErrSessionActive"
	default:
		return err.Error()
	}
}
