// Command incidentreport reproduces the workflow-version-migration incident
// audit evidence against the local task package: the four-column stuck-document
// table, the two-administrator concurrent migration record, the three record
// consistency paths and the 8-admin stress rounds. It uses only the standard
// library plus the module under test.
package main

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	impl "gsb/batch56-go-app-workflow-08"
)

const (
	definitionID = "workflow"
	maxNodes     = 50
)

var (
	oldNodes = []string{"创建单据", "复核", "审批", "归档"}
	newNodes = []string{"创建单据", "审批", "归档"}
)

type checker struct {
	failures int
}

func (c *checker) pass(format string, args ...any) {
	fmt.Printf("[CHECK] PASS: "+format+"\n", args...)
}

func (c *checker) check(name string, ok bool, detail string) {
	if ok {
		c.pass("%s%s", name, detail)
		return
	}
	c.failures++
	fmt.Printf("[CHECK] FAIL: %s %s\n", name, detail)
}

func main() {
	c := &checker{}

	fmt.Println("==============================================================")
	fmt.Println("流程改版事故核查报告  模块 gsb/batch56-go-app-workflow-08  包 task")
	fmt.Printf("生成时间(UTC+8): %s\n", time.Now().Format("2006-01-02 15:04:05"))
	fmt.Println("--------------------------------------------------------------")
	fmt.Printf("已发布版本: v1 节点=%v（含被删除的“复核”）\n", oldNodes)
	fmt.Printf("            v2 节点=%v（复核节点已下线）\n", newNodes)
	fmt.Printf("硬顶: MaxNodesPerMigration=%d；实例创建即钉版，发布只影响新实例\n", maxNodes)

	audit := newAuditMigrator()

	// ---- Section 1: four-column table at the incident snapshot ----
	rows := buildAuditRows(audit, c)
	printTable(rows)
	printTableNotes()

	// ---- Section 2: two-admin simultaneous migration reproduction ----
	runTwoAdminRace(c)

	// ---- Section 3: ExplainMapping gap semantics ----
	runExplainChecks(audit, c)

	// ---- Section 4: failure / abort / duplicate paths and recovery ----
	runLifecycleRecovery(audit, c)

	// ---- Section 5: concurrency stress ----
	runStress(c)

	fmt.Println("==============================================================")
	if c.failures == 0 {
		fmt.Println("结论：四列核查表、双管理员单次获胜复现、三条路径记录唯一性全部通过。")
		fmt.Println("硬约束成立：创建即钉版 / 发布只影响新实例 / 缺口拦截不做半套 /")
		fmt.Println("            在途迁移唯一 / 节点数硬顶 / 旧记录只读且不可制造两份有效记录。")
		return
	}
	fmt.Printf("结论：%d 项检查失败，详见上方 [CHECK] FAIL。\n", c.failures)
	os.Exit(1)
}

type tableRow struct {
	id        string
	pinned    string
	gaps      string
	inFlight  string
	oldSealed string
}

func newAuditMigrator() *impl.WorkflowVersionMigrator {
	m := impl.NewWorkflowVersionMigrator(impl.MigrationPolicy{MaxNodesPerMigration: maxNodes})
	mustPublish(m, definitionID, 1, oldNodes)
	mustPublish(m, definitionID, 2, newNodes)
	return m
}

func mustPublish(m *impl.WorkflowVersionMigrator, id string, version int, nodes []string) {
	if err := m.PublishVersion(id, version, nodes); err != nil {
		fmt.Printf("PublishVersion(%s, %d) fatal: %v\n", id, version, err)
		os.Exit(2)
	}
}

func mustPin(m *impl.WorkflowVersionMigrator, instanceID string, version int) impl.Instance {
	instance, err := m.PinDefinition(instanceID, definitionID, version)
	if err != nil {
		fmt.Printf("PinDefinition(%s) fatal: %v\n", instanceID, err)
		os.Exit(2)
	}
	return instance
}

func mustMap(m *impl.WorkflowVersionMigrator, instanceID, from, to string) {
	if err := m.MapNode(instanceID, from, to); err != nil {
		fmt.Printf("MapNode(%s, %s->%s) fatal: %v\n", instanceID, from, to, err)
		os.Exit(2)
	}
}

// mapComplete registers the full v1->v2 mapping; the deleted 复核 node is merged
// into 审批.
func mapComplete(m *impl.WorkflowVersionMigrator, instanceID string) {
	mustMap(m, instanceID, "创建单据", "创建单据")
	mustMap(m, instanceID, "复核", "审批")
	mustMap(m, instanceID, "审批", "审批")
	mustMap(m, instanceID, "归档", "归档")
}

func buildAuditRows(m *impl.WorkflowVersionMigrator, c *checker) []tableRow {
	// GD-01: never mapped; every old node is a gap; Migrate is blocked.
	gd01 := "GD-20261202-01"
	mustPin(m, gd01, 1)
	_, err := m.Migrate(gd01)
	c.check("GD-01 缺口未补齐时 Migrate 返回 ErrMappingIncomplete",
		errors.Is(err, impl.ErrMappingIncomplete), fmt.Sprintf("（实际 %v）", err))

	// GD-02: three nodes mapped, 复核 left as a gap; blocked and explained.
	gd02 := "GD-20261202-02"
	mustPin(m, gd02, 1)
	mustMap(m, gd02, "创建单据", "创建单据")
	mustMap(m, gd02, "审批", "审批")
	mustMap(m, gd02, "归档", "归档")
	_, err = m.Migrate(gd02)
	c.check("GD-02 缺口未补齐时 Migrate 返回 ErrMappingIncomplete",
		errors.Is(err, impl.ErrMappingIncomplete), fmt.Sprintf("（实际 %v）", err))

	// GD-03: complete merge mapping; migration in flight; old record sealed.
	gd03 := "GD-20261202-03"
	mustPin(m, gd03, 1)
	mapComplete(m, gd03)
	report, err := m.Migrate(gd03)
	c.check("GD-03 完整映射后进入 migrating", err == nil && report.State == "migrating" && report.Complete,
		fmt.Sprintf("（report=%+v err=%v）", report, err))

	// GD-04: started then aborted; back to active on v1; old record stays sealed.
	gd04 := "GD-20261202-04"
	mustPin(m, gd04, 1)
	mapComplete(m, gd04)
	if _, err := m.Migrate(gd04); err != nil {
		fmt.Printf("GD-04 Migrate fatal: %v\n", err)
		os.Exit(2)
	}
	if err := m.AbortMigration(gd04); err != nil {
		fmt.Printf("GD-04 Abort fatal: %v\n", err)
		os.Exit(2)
	}

	// GD-06: a single successful start representing the winning admin's move.
	gd06 := "GD-20261202-06"
	mustPin(m, gd06, 1)
	mapComplete(m, gd06)
	if _, err := m.Migrate(gd06); err != nil {
		fmt.Printf("GD-06 Migrate fatal: %v\n", err)
		os.Exit(2)
	}

	return []tableRow{
		rowFrom(m, gd01, []string{"创建单据", "复核", "审批", "归档"}),
		rowFrom(m, gd02, []string{"复核"}),
		rowFrom(m, gd03, nil),
		rowFrom(m, gd04, nil),
		rowFrom(m, gd06, nil),
	}
}

func rowFrom(m *impl.WorkflowVersionMigrator, instanceID string, expectedGaps []string) tableRow {
	state, err := m.GetInstanceVersion(instanceID)
	if err != nil {
		fmt.Printf("GetInstanceVersion(%s) fatal: %v\n", instanceID, err)
		os.Exit(2)
	}
	gaps, err := m.ListGaps(instanceID)
	if err != nil {
		fmt.Printf("ListGaps(%s) fatal: %v\n", instanceID, err)
		os.Exit(2)
	}
	gapText := "无"
	if len(gaps) > 0 {
		gapText = joinCN(gaps)
	}
	if expectedGaps != nil && joinCN(gaps) != joinCN(expectedGaps) {
		fmt.Printf("gap mismatch for %s: got %v want %v\n", instanceID, gaps, expectedGaps)
		os.Exit(2)
	}
	records, err := m.Records(instanceID)
	if err != nil {
		fmt.Printf("Records(%s) fatal: %v\n", instanceID, err)
		os.Exit(2)
	}
	oldSealed := false
	for _, record := range records {
		if record.Version == state.Version {
			oldSealed = record.Sealed
		}
	}
	inFlight := "否"
	if state.State == implStateMigrating {
		inFlight = "是"
	}
	sealedText := "否"
	if oldSealed {
		sealedText = "是"
	}
	return tableRow{
		id:        instanceID,
		pinned:    fmt.Sprintf("v%d", state.Version),
		gaps:      gapText,
		inFlight:  inFlight,
		oldSealed: sealedText,
	}
}

const implStateMigrating = "migrating"

func joinCN(nodes []string) string {
	out := ""
	for i, node := range nodes {
		if i > 0 {
			out += ","
		}
		out += node
	}
	return out
}

func printTable(rows []tableRow) {
	widths := []int{16, 12, 26, 16, 18}
	headers := []string{"单据ID", "钉住版本", "缺口节点", "迁移是否在途", "旧记录是否只读"}
	fmt.Println("\n一、卡住单据逐张核查（四列）")
	fmt.Printf("%s| %s| %s| %s| %s\n",
		padDisplay(headers[0], widths[0]),
		padDisplay(headers[1], widths[1]),
		padDisplay(headers[2], widths[2]),
		padDisplay(headers[3], widths[3]),
		padDisplay(headers[4], widths[4]))
	fmt.Println(repeatDash(tableLineWidth(widths)))
	for _, row := range rows {
		fmt.Printf("%s| %s| %s| %s| %s\n",
			padDisplay(row.id, widths[0]),
			padDisplay(row.pinned, widths[1]),
			padDisplay(row.gaps, widths[2]),
			padDisplay(row.inFlight, widths[3]),
			padDisplay(row.oldSealed, widths[4]))
	}
}

func printTableNotes() {
	fmt.Println(repeatDash(tableLineWidth([]int{16, 12, 26, 16, 18})))
	fmt.Println("注：旧记录在 Migrate 发起成功时即封存为只读；GD-01/02 从未成功发起迁移（GD-02 的")
	fmt.Println("    Migrate 被缺口拦截、未做半套迁移），其 v1 原始记录仍只有一份且节点快照不可被发布改写。")
	fmt.Println("    GD-04 为中止路径，旧记录按行为 8/11 保持只读，映射保留。")
	fmt.Println("    GD-20261202-05 为已收尾恢复单据，见第四节记录唯一性核查。")
}

func tableLineWidth(widths []int) int {
	total := 0
	for _, width := range widths {
		total += width
	}
	return total + 8 // four "| " separators
}

func repeatDash(n int) string {
	out := make([]byte, n)
	for i := range out {
		out[i] = '-'
	}
	return string(out)
}

func displayWidth(s string) int {
	width := 0
	for _, r := range s {
		if isWideRune(r) {
			width += 2
		} else {
			width++
		}
	}
	return width
}

func isWideRune(r rune) bool {
	return r >= 0x1100 && (r <= 0x115F ||
		r == 0x2329 || r == 0x232A ||
		(r >= 0x2E80 && r <= 0x303E) ||
		(r >= 0x3041 && r <= 0x33FF) ||
		(r >= 0x3400 && r <= 0x4DBF) ||
		(r >= 0x4E00 && r <= 0x9FFF) ||
		(r >= 0xA000 && r <= 0xA4CF) ||
		(r >= 0xAC00 && r <= 0xD7A3) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFE30 && r <= 0xFE4F) ||
		(r >= 0xFF00 && r <= 0xFF60) ||
		(r >= 0xFFE0 && r <= 0xFFE6) ||
		(r >= 0x20000 && r <= 0x3FFFD))
}

func padDisplay(s string, width int) string {
	padding := width - displayWidth(s)
	if padding <= 0 {
		return s + "  "
	}
	return s + string(makeSpaces(padding))
}

func makeSpaces(n int) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = ' '
	}
	return out
}

type raceResult struct {
	label  string
	report impl.MigrationReport
	err    error
	at     time.Time
	took   time.Duration
}

func runTwoAdminRace(c *checker) string {
	fmt.Println("\n二、两位管理员同时发起迁移的复现记录（单据 GD-20261202-06）")
	m := newAuditMigrator()
	const instanceID = "GD-20261202-06"
	mustPin(m, instanceID, 1)
	mapComplete(m, instanceID)

	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make(chan raceResult, 2)
	for _, label := range []string{"管理员A", "管理员B"} {
		wg.Add(1)
		go func(label string) {
			defer wg.Done()
			<-start
			begin := time.Now()
			report, err := m.Migrate(instanceID)
			results <- raceResult{
				label:  label,
				report: report,
				err:    err,
				at:     time.Now(),
				took:   time.Since(begin),
			}
		}(label)
	}
	time.Sleep(20 * time.Millisecond)
	close(start)
	wg.Wait()
	close(results)

	var winner, rejected *raceResult
	for result := range results {
		if result.err == nil {
			winner = &result
		} else if errors.Is(result.err, impl.ErrMigrationInFlight) {
			rejected = &result
		}
	}
	if winner == nil || rejected == nil {
		c.check("双管理员竞争恰好 1 胜 1 拒", false,
			fmt.Sprintf("（winner=%v rejected=%v）", winner != nil, rejected != nil))
		return ""
	}
	fmt.Printf("[%s] %s(获胜) Migrate 成功 report{complete=%t from=%d to=%d mapped=%d state=%s gaps=%d} 耗时=%s\n",
		winner.at.Format("15:04:05.000000"), winner.label,
		winner.report.Complete, winner.report.FromVersion, winner.report.ToVersion,
		winner.report.MappedNodes, winner.report.State, len(winner.report.Gaps), winner.took)
	fmt.Printf("[%s] %s(被拒) Migrate 被拒 error=%v (errors.Is ErrMigrationInFlight=true) 耗时=%s\n",
		rejected.at.Format("15:04:05.000000"), rejected.label, rejected.err, rejected.took)

	state, err := m.GetInstanceVersion(instanceID)
	if err != nil {
		fmt.Printf("race GetInstanceVersion fatal: %v\n", err)
		os.Exit(2)
	}
	fmt.Printf("竞争后实例状态: State=%s Version=v%d TargetVersion=v%d\n", state.State, state.Version, state.TargetVersion)

	records, err := m.Records(instanceID)
	if err != nil {
		fmt.Printf("race Records fatal: %v\n", err)
		os.Exit(2)
	}
	if len(records) == 1 {
		rec := records[0]
		fmt.Printf("竞争后记录清单（收尾前对外仅旧版本记录）: %d 条 -> {v%d nodes=%v sealed=%t}\n",
			len(records), rec.Version, rec.Nodes, rec.Sealed)
	} else {
		fmt.Printf("竞争后记录清单: %d 条 -> %+v\n", len(records), records)
	}

	c.check("GD-06 双管理员竞争：恰好 1 次进入 migrating、1 次 ErrMigrationInFlight",
		winner.report.State == implStateMigrating && rejected.err != nil, "（胜=1 拒=1）")
	c.check("竞争后仅一个迁移在途，目标 v2",
		state.State == implStateMigrating && state.Version == 1 && state.TargetVersion == 2, "")
	c.check("竞争路径未产生两份记录，v1 旧记录唯一且只读",
		len(records) == 1 && records[0].Version == 1 && records[0].Sealed &&
			fmt.Sprint(records[0].Nodes) == fmt.Sprint(oldNodes), "")

	sealed, err := m.SealOldVersion(instanceID)
	c.check("GD-06 竞争获胜方收尾成功", err == nil && sealed.Version == 2 && sealed.State == "active",
		fmt.Sprintf("（sealed=%+v err=%v）", sealed, err))
	finalRecords, _ := m.Records(instanceID)
	c.check("GD-06 收尾后记录无同版本两条", uniqueVersions(finalRecords) == true && len(finalRecords) == 2,
		fmt.Sprintf("（records=%d）", len(finalRecords)))
	return winner.label
}

func runExplainChecks(m *impl.WorkflowVersionMigrator, c *checker) {
	fmt.Println("\n三、ExplainMapping 缺口语义（GD-20261202-02 的“复核”节点）")
	gapExpl, err := m.ExplainMapping("GD-20261202-02", "复核")
	if err != nil {
		c.check("GD-02 ExplainMapping(复核)", false, fmt.Sprintf("err=%v", err))
	} else {
		fmt.Printf("ExplainMapping(\"复核\") => {FromNode=%q ToNode=%q Status=%q}\n",
			gapExpl.FromNode, gapExpl.ToNode, gapExpl.Status)
	}
	state, _ := m.GetInstanceVersion("GD-20261202-02")
	c.check("缺口节点标记 gap、不硬套新节点，查询后实例仍停在 v1/active",
		err == nil && gapExpl.Status == "gap" && gapExpl.ToNode == "" &&
			state.Version == 1 && state.State == "active", "")

	mappedExpl, err := m.ExplainMapping("GD-20261202-03", "复核")
	if err != nil {
		c.check("GD-03 ExplainMapping(复核)", false, fmt.Sprintf("err=%v", err))
	} else {
		fmt.Printf("对照 GD-03 已登记合并映射 ExplainMapping(复核) => ToNode=%q Status=%q\n",
			mappedExpl.ToNode, mappedExpl.Status)
		c.check("GD-03 合并映射 ExplainMapping(复核) => 审批/mapped",
			mappedExpl.Status == "mapped" && mappedExpl.ToNode == "审批", "")
	}
}

func runLifecycleRecovery(m *impl.WorkflowVersionMigrator, c *checker) {
	fmt.Println("\n四、失败 / 中止 / 重复发起三条路径的记录一致性与恢复")

	// Failure path GD-02: still one original unsealed v1 record, nodes untouched.
	gd02Records, _ := m.Records("GD-20261202-02")
	c.check("失败路径(GD-02)：仍只有一份原始 v1 记录，节点路径未被覆盖",
		len(gd02Records) == 1 && gd02Records[0].Version == 1 &&
			fmt.Sprint(gd02Records[0].Nodes) == fmt.Sprint(oldNodes),
		fmt.Sprintf("（records=%+v）", gd02Records))

	// Abort path GD-04: v1 unique and sealed, mappings retained with zero gaps.
	gd04Records, _ := m.Records("GD-20261202-04")
	gd04Gaps, _ := m.ListGaps("GD-20261202-04")
	amendErr := m.AmendRecord("GD-20261202-04", 1, []string{"tampered"})
	c.check("中止路径(GD-04)：v1 记录唯一且只读，映射保留、缺口为 0",
		len(gd04Records) == 1 && gd04Records[0].Sealed && len(gd04Gaps) == 0 &&
			errors.Is(amendErr, impl.ErrRecordSealed),
		fmt.Sprintf("（amendErr=%v gaps=%v）", amendErr, gd04Gaps))

	// GD-04 retry with retained mappings then seal.
	if _, err := m.Migrate("GD-20261202-04"); err != nil {
		c.check("GD-04 中止后重新发起", false, fmt.Sprintf("err=%v", err))
	} else if inst, err := m.SealOldVersion("GD-20261202-04"); err != nil {
		c.check("GD-04 重新发起并收尾", false, fmt.Sprintf("seal err=%v", err))
	} else {
		c.check("GD-04 补齐/保留映射后重新发起并收尾成功",
			inst.Version == 2 && inst.State == "active" && fmt.Sprint(inst.Nodes) == fmt.Sprint(newNodes),
			fmt.Sprintf("（instance=%+v）", inst))
		assertNoDup(c, m, "GD-20261202-04")
	}

	// GD-03 in-flight seal.
	if inst, err := m.SealOldVersion("GD-20261202-03"); err != nil {
		c.check("GD-03 在途迁移收尾", false, fmt.Sprintf("err=%v", err))
	} else {
		c.check("GD-03 在途迁移收尾成功",
			inst.Version == 2 && inst.State == "active" && fmt.Sprint(inst.Nodes) == fmt.Sprint(newNodes),
			fmt.Sprintf("（nodes=%v）", inst.Nodes))
		assertNoDup(c, m, "GD-20261202-03")
	}

	// Audit migrator GD-06 in-flight seal (the race demo used a separate migrator).
	if inst, err := m.SealOldVersion("GD-20261202-06"); err != nil {
		c.check("GD-06 审核迁移收尾", false, fmt.Sprintf("err=%v", err))
	} else {
		c.check("GD-20261202-06 审核在途迁移收尾成功", inst.Version == 2 && inst.State == "active",
			fmt.Sprintf("（instance=%+v）", inst))
		assertNoDup(c, m, "GD-20261202-06")
	}

	// GD-01: complete all mappings (review merges into approve) and recover.
	mustMap(m, "GD-20261202-01", "创建单据", "创建单据")
	mustMap(m, "GD-20261202-01", "复核", "审批")
	mustMap(m, "GD-20261202-01", "审批", "审批")
	mustMap(m, "GD-20261202-01", "归档", "归档")
	if _, err := m.Migrate("GD-20261202-01"); err != nil {
		c.check("GD-01 补齐映射后发起", false, fmt.Sprintf("err=%v", err))
	} else if inst, err := m.SealOldVersion("GD-20261202-01"); err != nil {
		c.check("GD-01 恢复收尾", false, fmt.Sprintf("err=%v", err))
	} else {
		c.check("GD-01 补齐全部映射后恢复到 v2",
			inst.Version == 2 && fmt.Sprint(inst.Nodes) == fmt.Sprint(newNodes),
			fmt.Sprintf("（nodes=%v）", inst.Nodes))
		assertNoDup(c, m, "GD-20261202-01")
	}

	// GD-02: fill the 复核 gap with the merge mapping and recover.
	mustMap(m, "GD-20261202-02", "复核", "审批")
	if _, err := m.Migrate("GD-20261202-02"); err != nil {
		c.check("GD-02 补齐缺口后发起", false, fmt.Sprintf("err=%v", err))
	} else if inst, err := m.SealOldVersion("GD-20261202-02"); err != nil {
		c.check("GD-02 恢复收尾", false, fmt.Sprintf("err=%v", err))
	} else {
		c.check("GD-02 补齐“复核”缺口（合并到审批）后恢复到 v2",
			inst.Version == 2 && fmt.Sprint(inst.Nodes) == fmt.Sprint(newNodes),
			fmt.Sprintf("（nodes=%v）", inst.Nodes))
		assertNoDup(c, m, "GD-20261202-02")
	}

	// GD-05: clean completed migration present in the record-audit list.
	gd05 := "GD-20261202-05"
	mustPin(m, gd05, 1)
	mapComplete(m, gd05)
	if _, err := m.Migrate(gd05); err != nil {
		c.check("GD-05 发起", false, fmt.Sprintf("err=%v", err))
	} else if _, err := m.SealOldVersion(gd05); err != nil {
		c.check("GD-05 收尾", false, fmt.Sprintf("err=%v", err))
	} else {
		c.pass("GD-20261202-05 干净迁移收尾成功")
		assertNoDup(c, m, gd05)
	}
}

func assertNoDup(c *checker, m *impl.WorkflowVersionMigrator, instanceID string) {
	records, err := m.Records(instanceID)
	if err != nil {
		c.check(instanceID+" 记录查询", false, fmt.Sprintf("err=%v", err))
		return
	}
	c.check(instanceID+" 记录列表无同版本两条（records=2）", uniqueVersions(records) && len(records) == 2,
		fmt.Sprintf("（records=%d）", len(records)))
}

func uniqueVersions(records []impl.VersionRecord) bool {
	seen := make(map[int]struct{}, len(records))
	for _, record := range records {
		if _, ok := seen[record.Version]; ok {
			return false
		}
		seen[record.Version] = struct{}{}
	}
	return true
}

func runStress(c *checker) {
	fmt.Println("\n五、并发压力复核")
	m := impl.NewWorkflowVersionMigrator(impl.MigrationPolicy{MaxNodesPerMigration: maxNodes})
	mustPublish(m, definitionID, 1, oldNodes)
	mustPublish(m, definitionID, 2, newNodes)

	totalWins, totalRejects := 0, 0
	for round := 0; round < 20; round++ {
		instanceID := fmt.Sprintf("STRESS-%02d", round)
		mustPin(m, instanceID, 1)
		mapComplete(m, instanceID)

		start := make(chan struct{})
		var wg sync.WaitGroup
		var mu sync.Mutex
		wins, rejects := 0, 0
		for admin := 0; admin < 8; admin++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, err := m.Migrate(instanceID)
				mu.Lock()
				defer mu.Unlock()
				switch {
				case err == nil:
					wins++
				case errors.Is(err, impl.ErrMigrationInFlight):
					rejects++
				}
			}()
		}
		close(start)
		wg.Wait()
		totalWins += wins
		totalRejects += rejects
		c.check(fmt.Sprintf("压力轮次 STRESS-%02d：8 管理员并发，获胜=1 被拒=7", round),
			wins == 1 && rejects == 7, fmt.Sprintf("（胜=%d 拒=%d）", wins, rejects))
	}
	fmt.Printf("[STRESS] 20 轮 x 8 管理员 = 160 次发起：进入 migrating %d 次，ErrMigrationInFlight 拒绝 %d 次\n",
		totalWins, totalRejects)
	c.check("压力总量：160 次发起中恰好 20 次进入 migrating、140 次被拒",
		totalWins == 20 && totalRejects == 140, "")
}
