// Command diffsample prints a one-page, real run of the FilevaultVersionCompactor
// on a realistic compliance configuration chain: a legal team reads an old
// version number after the small versions were collapsed into a baseline.
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	impl "gsb/batch56-go-app-filevault-05"
)

func main() {
	c := impl.NewFilevaultVersionCompactor(10)

	chain := []struct {
		id      string
		content string
		note    string
	}{
		{
			id:      "cfg-2026-05",
			note:    "三个月前法务调阅的旧号（仍含已废弃的 legacy_wipe）",
			content: "retention_days=90\naudit_log=off\nstorage_class=standard\nlegacy_wipe=enabled\n",
		},
		{
			id:      "cfg-2026-06",
			note:    "合规收紧：留存 180 天、开启审计、移除 legacy_wipe",
			content: "retention_days=180\naudit_log=on\nstorage_class=standard\n",
		},
		{
			id:      "cfg-2026-07",
			note:    "迁移冰川存储并开启指标",
			content: "retention_days=365\naudit_log=on\nstorage_class=glacier\nmetrics=on\n",
		},
		{
			id:      "cfg-2026-08",
			note:    "最新小版本：基线内容取序号最大的候选",
			content: "retention_days=365\naudit_log=on\nstorage_class=glacier\nmetrics=on\nlegal_hold=false\nregion=cn-east\n",
		},
	}

	fmt.Println("==================================================================")
	fmt.Println(" FilevaultVersionCompactor 差异摘要样例（真实 API 运行输出）")
	fmt.Println("==================================================================")
	fmt.Println("\n[1] 写入连续小版本（内容均为 key=value 行）")
	for _, v := range chain {
		returned, err := c.AddVersion(v.id, v.content)
		if err != nil {
			fatalf("AddVersion %s: %v", v.id, err)
		}
		fmt.Printf("  - %-12s seq=%-2d %s\n", returned.ID, returned.Seq, v.note)
		for _, line := range strings.Split(strings.TrimRight(v.content, "\n"), "\n") {
			fmt.Printf("        %s\n", line)
		}
	}

	ids := make([]string, 0, len(chain))
	for _, v := range chain {
		ids = append(ids, v.id)
	}
	plan, err := c.PlanCompaction(ids)
	if err != nil {
		fatalf("PlanCompaction: %v", err)
	}
	fmt.Println("\n[2] 生成收敛计划（连续段，候选按序号升序）")
	fmt.Printf("  plan.ID       = %s\n", plan.ID)
	fmt.Printf("  baseline.ID   = %s (基线内容 = 序号最大候选 %s 的内容)\n", plan.BaselineID, chain[len(chain)-1].id)
	fmt.Printf("  plan.Versions = %v\n", plan.Versions)

	result, err := c.Compact(plan)
	if err != nil {
		fatalf("Compact: %v", err)
	}
	fmt.Println("\n[3] 执行收敛（不可逆；计划随即关闭）")
	fmt.Printf("  result.PlanID     = %s\n", result.PlanID)
	fmt.Printf("  result.BaselineID = %s\n", result.BaselineID)
	fmt.Printf("  result.Compacted  = %v (Total=%d)\n", result.Compacted, result.Total)

	fmt.Println("\n[4] ListCompacted：旧号 -> 基线身份（按版本序号升序）")
	for _, m := range c.ListCompacted() {
		fmt.Printf("  seq=%-2d  %-12s -> %s\n", m.Seq, m.OldVersionID, m.BaselineID)
	}

	fmt.Println("\n[5] DiffSummary：每个旧版本相对基线的键差异（字典序稳定）")
	for _, id := range ids {
		diff, derr := c.DiffSummary(id)
		if derr != nil {
			fatalf("DiffSummary %s: %v", id, derr)
		}
		fmt.Printf("  -- %s  vs  baseline %s\n", diff.OldVersionID, diff.BaselineID)
		fmt.Printf("       changed(同键异值): %v\n", orEmpty(diff.ChangedKeys))
		fmt.Printf("       added  (基线有/旧版无): %v\n", orEmpty(diff.AddedKeys))
		fmt.Printf("       removed(旧版有/基线无): %v\n", orEmpty(diff.RemovedKeys))
	}

	fmt.Println("\n[6] 法务按三个月前旧号 cfg-2026-05 调阅：旧号等价读取")
	old, err := c.ResolveOldVersion("cfg-2026-05")
	if err != nil {
		fatalf("ResolveOldVersion: %v", err)
	}
	fmt.Printf("  ResolveResult{VersionID: %q, View: %q, BaselineID: %q}\n", old.VersionID, old.View, old.BaselineID)
	fmt.Println("  返回内容（与当初写入逐字等价，不是最新基线）：")
	for _, line := range strings.Split(strings.TrimRight(old.Content, "\n"), "\n") {
		fmt.Printf("        %s\n", line)
	}
	if !strings.Contains(old.Content, "retention_days=90") || !strings.Contains(old.Content, "legacy_wipe=enabled") {
		fatalf("旧号读取未保留原始值: %q", old.Content)
	}
	if old.View != impl.ViewCompacted || old.BaselineID != plan.BaselineID {
		fatalf("旧号视图标注错误: %+v", old)
	}

	fmt.Println("\n[7] 护栏自检：钉住/外部引用不参与收敛；中止不改状态")
	guard := impl.NewFilevaultVersionCompactor(10)
	mustAddSample(guard, "g1", "a=1")
	mustAddSample(guard, "g2", "a=2")
	mustAddSample(guard, "g3", "a=3")
	mustAddSample(guard, "g4", "a=4")
	if err := guard.PinVersion("g2"); err != nil {
		fatalf("pin g2: %v", err)
	}
	if err := guard.AddReference("g3", "legal-hold"); err != nil {
		fatalf("ref g3: %v", err)
	}
	guardPlan := mustPlanSample(guard, "g1", "g2", "g3", "g4")
	fmt.Printf("  输入 [g1 g2 g3 g4]，g2 已钉住、g3 有外部引用 -> 候选 %v（保护版本静默排除）\n", guardPlan.Versions)
	if len(guardPlan.Versions) != 2 || guardPlan.Versions[0] != "g1" || guardPlan.Versions[1] != "g4" {
		fatalf("guard candidates = %v, want [g1 g4]", guardPlan.Versions)
	}
	if err := guard.AbortCompaction(guardPlan.ID); err != nil {
		fatalf("abort: %v", err)
	}
	if _, err := guard.Compact(guardPlan); !errors.Is(err, impl.ErrPlanClosed) {
		fatalf("aborted plan compact err = %v, want ErrPlanClosed", err)
	}
	for _, id := range []string{"g1", "g2", "g3", "g4"} {
		resolved, rerr := guard.ResolveOldVersion(id)
		if rerr != nil || resolved.View != impl.ViewOriginal {
			fatalf("中止后 %s 状态异常: %+v err=%v", id, resolved, rerr)
		}
	}
	fmt.Printf("  计划 %s 已中止 -> 再次 Compact 返回 ErrPlanClosed；钉住的 g2 与被引用的 g3 仍为 %s 视图、原内容可读\n", guardPlan.ID, impl.ViewOriginal)

	fmt.Println("\n==================================================================")
	fmt.Println(" SAMPLE_OK: 收敛可解释、不可逆，旧号可等价读取，护栏生效")
	fmt.Println("==================================================================")
}

func mustAddSample(c *impl.FilevaultVersionCompactor, id, content string) {
	if _, err := c.AddVersion(id, content); err != nil {
		fatalf("AddVersion %s: %v", id, err)
	}
}

func mustPlanSample(c *impl.FilevaultVersionCompactor, ids ...string) impl.CompactionPlan {
	plan, err := c.PlanCompaction(ids)
	if err != nil {
		fatalf("PlanCompaction(%v): %v", ids, err)
	}
	return plan
}

func orEmpty(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	return fmt.Sprintf("%v", items)
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "diffsample: "+format+"\n", args...)
	os.Exit(1)
}
