package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch56-go-app-workflow-08"
)

const (
	verifyDefID = "wf"
	verifyV1    = "创建单据"
	verifyV2    = "审批"
)

var verifyOldNodes = []string{"创建单据", "复核", "审批", "归档"}
var verifyNewNodes = []string{"创建单据", "审批", "归档"}

func verifySetup(t *testing.T, maxNodes int) *impl.WorkflowVersionMigrator {
	t.Helper()
	m := impl.NewWorkflowVersionMigrator(impl.MigrationPolicy{MaxNodesPerMigration: maxNodes})
	if err := m.PublishVersion(verifyDefID, 1, verifyOldNodes); err != nil {
		t.Fatalf("publish v1: %v", err)
	}
	if err := m.PublishVersion(verifyDefID, 2, verifyNewNodes); err != nil {
		t.Fatalf("publish v2: %v", err)
	}
	return m
}

func verifyMapFull(t *testing.T, m *impl.WorkflowVersionMigrator, inst string, mergeReview bool) {
	t.Helper()
	mappings := map[string]string{
		"创建单据": "创建单据",
		"审批":   "审批",
		"归档":   "归档",
	}
	if mergeReview {
		mappings["复核"] = "审批"
	}
	for from, to := range mappings {
		if err := m.MapNode(inst, from, to); err != nil {
			t.Fatalf("MapNode(%s->%s): %v", from, to, err)
		}
	}
}

func TestVerifyTwoAdminsSingleWinner(t *testing.T) {
	m := verifySetup(t, 50)
	const inst = "GD-20261202-06"
	if _, err := m.PinDefinition(inst, verifyDefID, 1); err != nil {
		t.Fatalf("pin: %v", err)
	}
	verifyMapFull(t, m, inst, true)

	start := make(chan struct{})
	var wg sync.WaitGroup
	type callResult struct {
		report impl.MigrationReport
		err    error
		label  string
		took   time.Duration
	}
	results := make(chan callResult, 2)
	for _, label := range []string{"管理员A", "管理员B"} {
		wg.Add(1)
		go func(label string) {
			defer wg.Done()
			<-start
			begin := time.Now()
			report, err := m.Migrate(inst)
			results <- callResult{report: report, err: err, label: label, took: time.Since(begin)}
		}(label)
	}
	close(start)
	wg.Wait()
	close(results)

	winners, rejected := 0, 0
	for res := range results {
		if res.err == nil {
			winners++
			t.Logf("%s(获胜) Migrate 成功 report=%+v 耗时=%s", res.label, res.report, res.took)
			if !res.report.Complete || res.report.FromVersion != 1 || res.report.ToVersion != 2 ||
				res.report.MappedNodes != 4 || res.report.State != "migrating" || len(res.report.Gaps) != 0 {
				t.Fatalf("winner report unexpected: %+v", res.report)
			}
		} else if errors.Is(res.err, impl.ErrMigrationInFlight) {
			rejected++
			t.Logf("%s(被拒) Migrate 被拒 error=%v (errors.Is ErrMigrationInFlight=true) 耗时=%s",
				res.label, res.err, res.took)
		} else {
			t.Fatalf("%s unexpected error: %v", res.label, res.err)
		}
	}
	if winners != 1 || rejected != 1 {
		t.Fatalf("winners=%d rejected=%d, want 1/1", winners, rejected)
	}

	state, err := m.GetInstanceVersion(inst)
	if err != nil {
		t.Fatalf("GetInstanceVersion: %v", err)
	}
	if state.State != "migrating" || state.Version != 1 || state.TargetVersion != 2 {
		t.Fatalf("post-race state=%+v", state)
	}
	records, err := m.Records(inst)
	if err != nil {
		t.Fatalf("Records: %v", err)
	}
	if len(records) != 1 || records[0].Version != 1 || !records[0].Sealed {
		t.Fatalf("post-race records=%+v", records)
	}
	if fmt.Sprintf("%v", records[0].Nodes) != "[创建单据 复核 审批 归档]" {
		t.Fatalf("old nodes snapshot = %v", records[0].Nodes)
	}

	sealed, err := m.SealOldVersion(inst)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if sealed.Version != 2 || sealed.State != "active" || len(sealed.Nodes) != 3 ||
		sealed.Nodes[1] != "审批" {
		t.Fatalf("sealed instance=%+v", sealed)
	}
	records, _ = m.Records(inst)
	if len(records) != 2 {
		t.Fatalf("after seal records=%d", len(records))
	}
	versions := map[int]int{}
	for _, rec := range records {
		versions[rec.Version]++
	}
	if versions[1] != 1 || versions[2] != 1 {
		t.Fatalf("duplicate versions in records: %+v", versions)
	}
}

func TestVerifyConcurrentStress(t *testing.T) {
	for round := 0; round < 20; round++ {
		m := verifySetup(t, 50)
		inst := fmt.Sprintf("STRESS-%02d", round)
		if _, err := m.PinDefinition(inst, verifyDefID, 1); err != nil {
			t.Fatalf("pin: %v", err)
		}
		verifyMapFull(t, m, inst, true)

		start := make(chan struct{})
		var wg sync.WaitGroup
		var mu sync.Mutex
		wins, rejects := 0, 0
		for admin := 0; admin < 8; admin++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, err := m.Migrate(inst)
				mu.Lock()
				defer mu.Unlock()
				switch {
				case err == nil:
					wins++
				case errors.Is(err, impl.ErrMigrationInFlight):
					rejects++
				default:
					t.Errorf("stress unexpected error: %v", err)
				}
			}()
		}
		close(start)
		wg.Wait()
		if wins != 1 || rejects != 7 {
			t.Fatalf("round %d: wins=%d rejects=%d, want 1/7", round, wins, rejects)
		}
		if err := m.AbortMigration(inst); err != nil {
			t.Fatalf("abort round %d: %v", round, err)
		}
	}
	t.Log("20 rounds x 8 admins: 20 migrations entered migrating, 140 ErrMigrationInFlight")
}

func TestVerifyGDLifecycleInvariants(t *testing.T) {
	m := verifySetup(t, 50)

	// GD-01: no mappings at all -> all four gaps, never started.
	gd01 := "GD-20261202-01"
	mustPinVerify(t, m, gd01)
	if gaps, err := m.ListGaps(gd01); err != nil || len(gaps) != 4 {
		t.Fatalf("GD-01 gaps=%v err=%v", gaps, err)
	}
	if _, err := m.Migrate(gd01); !errors.Is(err, impl.ErrMappingIncomplete) {
		t.Fatalf("GD-01 migrate err=%v", err)
	}
	assertRow(t, m, gd01, 1, []string{"创建单据", "复核", "审批", "归档"}, false, false)

	// GD-02: only 复核 missing; blocked; Explain gap; later merge and recover.
	gd02 := "GD-20261202-02"
	mustPinVerify(t, m, gd02)
	mustMapVerify(t, m, gd02, "创建单据", "创建单据")
	mustMapVerify(t, m, gd02, "审批", "审批")
	mustMapVerify(t, m, gd02, "归档", "归档")
	gaps, _ := m.ListGaps(gd02)
	if len(gaps) != 1 || gaps[0] != "复核" {
		t.Fatalf("GD-02 gaps=%v", gaps)
	}
	if _, err := m.Migrate(gd02); !errors.Is(err, impl.ErrMappingIncomplete) {
		t.Fatalf("GD-02 migrate err=%v", err)
	}
	expl, err := m.ExplainMapping(gd02, "复核")
	if err != nil || expl.Status != "gap" || expl.ToNode != "" {
		t.Fatalf("GD-02 explain=%+v err=%v", expl, err)
	}
	state, _ := m.GetInstanceVersion(gd02)
	if state.State != "active" || state.Version != 1 {
		t.Fatalf("GD-02 state after explain=%+v", state)
	}
	assertRow(t, m, gd02, 1, []string{"复核"}, false, false)
	mustMapVerify(t, m, gd02, "复核", "审批")
	mustMigrateVerify(t, m, gd02)
	if _, err := m.SealOldVersion(gd02); err != nil {
		t.Fatalf("GD-02 seal recovery: %v", err)
	}
	assertTwoUniqueRecords(t, m, gd02)

	// GD-03: complete with merge, in flight, old sealed; explain mapped.
	gd03 := "GD-20261202-03"
	mustPinVerify(t, m, gd03)
	verifyMapFull(t, m, gd03, true)
	mustMigrateVerify(t, m, gd03)
	expl, _ = m.ExplainMapping(gd03, "复核")
	if expl.Status != "mapped" || expl.ToNode != "审批" {
		t.Fatalf("GD-03 explain=%+v", expl)
	}
	assertRow(t, m, gd03, 1, nil, true, true)
	if _, err := m.SealOldVersion(gd03); err != nil {
		t.Fatalf("GD-03 seal: %v", err)
	}
	assertTwoUniqueRecords(t, m, gd03)

	// GD-04: abort path -> active v1, old record sealed, mappings kept; retry ok.
	gd04 := "GD-20261202-04"
	mustPinVerify(t, m, gd04)
	verifyMapFull(t, m, gd04, true)
	mustMigrateVerify(t, m, gd04)
	if err := m.AbortMigration(gd04); err != nil {
		t.Fatalf("GD-04 abort: %v", err)
	}
	assertRow(t, m, gd04, 1, nil, false, true)
	gaps, _ = m.ListGaps(gd04)
	if len(gaps) != 0 {
		t.Fatalf("GD-04 gaps after abort=%v", gaps)
	}
	if err := m.AmendRecord(gd04, 1, []string{"x"}); !errors.Is(err, impl.ErrRecordSealed) {
		t.Fatalf("GD-04 sealed amend err=%v", err)
	}
	mustMigrateVerify(t, m, gd04)
	if _, err := m.SealOldVersion(gd04); err != nil {
		t.Fatalf("GD-04 re-seal: %v", err)
	}
	assertTwoUniqueRecords(t, m, gd04)

	// GD-05: clean completed migration.
	gd05 := "GD-20261202-05"
	mustPinVerify(t, m, gd05)
	verifyMapFull(t, m, gd05, true)
	mustMigrateVerify(t, m, gd05)
	if _, err := m.SealOldVersion(gd05); err != nil {
		t.Fatalf("GD-05 seal: %v", err)
	}
	assertTwoUniqueRecords(t, m, gd05)

	// GD-06: in-flight row (single-start scenario; race itself is covered above).
	gd06 := "GD-20261202-06"
	mustPinVerify(t, m, gd06)
	verifyMapFull(t, m, gd06, true)
	mustMigrateVerify(t, m, gd06)
	assertRow(t, m, gd06, 1, nil, true, true)
	if _, err := m.SealOldVersion(gd06); err != nil {
		t.Fatalf("GD-06 seal: %v", err)
	}
	assertTwoUniqueRecords(t, m, gd06)

	// GD-01 recovery after all mappings补齐.
	for _, node := range verifyOldNodes {
		target := node
		if node == "复核" {
			target = "审批"
		}
		mustMapVerify(t, m, gd01, node, target)
	}
	mustMigrateVerify(t, m, gd01)
	if _, err := m.SealOldVersion(gd01); err != nil {
		t.Fatalf("GD-01 recovery seal: %v", err)
	}
	assertTwoUniqueRecords(t, m, gd01)
}

func mustPinVerify(t *testing.T, m *impl.WorkflowVersionMigrator, id string) {
	t.Helper()
	if _, err := m.PinDefinition(id, verifyDefID, 1); err != nil {
		t.Fatalf("pin %s: %v", id, err)
	}
}

func mustMapVerify(t *testing.T, m *impl.WorkflowVersionMigrator, id, from, to string) {
	t.Helper()
	if err := m.MapNode(id, from, to); err != nil {
		t.Fatalf("map %s %s->%s: %v", id, from, to, err)
	}
}

func mustMigrateVerify(t *testing.T, m *impl.WorkflowVersionMigrator, id string) {
	t.Helper()
	if _, err := m.Migrate(id); err != nil {
		t.Fatalf("migrate %s: %v", id, err)
	}
}

func assertRow(t *testing.T, m *impl.WorkflowVersionMigrator, id string, pinned int, wantGaps []string, inFlight, oldSealed bool) {
	t.Helper()
	state, err := m.GetInstanceVersion(id)
	if err != nil {
		t.Fatalf("state %s: %v", id, err)
	}
	if state.Version != pinned {
		t.Fatalf("%s pinned version=%d want %d", id, state.Version, pinned)
	}
	gaps, err := m.ListGaps(id)
	if err != nil {
		t.Fatalf("gaps %s: %v", id, err)
	}
	if wantGaps != nil && fmt.Sprintf("%v", gaps) != fmt.Sprintf("%v", wantGaps) {
		t.Fatalf("%s gaps=%v want %v", id, gaps, wantGaps)
	}
	if (state.State == "migrating") != inFlight {
		t.Fatalf("%s inFlight state=%q want %v", id, state.State, inFlight)
	}
	records, err := m.Records(id)
	if err != nil {
		t.Fatalf("records %s: %v", id, err)
	}
	var oldRec *impl.VersionRecord
	for i := range records {
		if records[i].Version == pinned {
			oldRec = &records[i]
		}
	}
	if oldRec == nil {
		t.Fatalf("%s missing v%d record: %+v", id, pinned, records)
	}
	if oldRec.Sealed != oldSealed {
		t.Fatalf("%s old record sealed=%v want %v", id, oldRec.Sealed, oldSealed)
	}
}

func assertTwoUniqueRecords(t *testing.T, m *impl.WorkflowVersionMigrator, id string) {
	t.Helper()
	records, err := m.Records(id)
	if err != nil {
		t.Fatalf("records %s: %v", id, err)
	}
	if len(records) != 2 {
		t.Fatalf("%s records=%+v want 2", id, records)
	}
	seen := map[int]int{}
	for _, rec := range records {
		seen[rec.Version]++
	}
	for version, count := range seen {
		if count != 1 {
			t.Fatalf("%s version %d appears %d times", id, version, count)
		}
	}
}
