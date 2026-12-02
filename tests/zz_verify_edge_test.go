package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-workflow-08"
)

func TestVerifyAlreadyLatestAndVersionGuards(t *testing.T) {
	m := impl.NewWorkflowVersionMigrator(impl.MigrationPolicy{MaxNodesPerMigration: 10})
	if err := m.PublishVersion("f", 1, []string{"a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.PinDefinition("i-latest", "f", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Migrate("i-latest"); !errors.Is(err, impl.ErrAlreadyLatest) {
		t.Fatalf("latest-only migrate err=%v want ErrAlreadyLatest", err)
	}

	if err := m.PublishVersion("f", 2, []string{"a2"}); err != nil {
		t.Fatal(err)
	}
	if err := m.PublishVersion("f", -1, []string{"a"}); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("negative version err=%v want ErrInvalidVersion", err)
	}
	if err := m.PublishVersion("", 1, []string{"a"}); !errors.Is(err, impl.ErrInvalidDefinition) {
		t.Fatalf("empty def err=%v", err)
	}
}

func TestVerifySnapshotAndRecordCopyIsolation(t *testing.T) {
	nodes := []string{"a", "b"}
	m := impl.NewWorkflowVersionMigrator(impl.MigrationPolicy{MaxNodesPerMigration: 10})
	if err := m.PublishVersion("f", 1, nodes); err != nil {
		t.Fatal(err)
	}
	nodes[0] = "MUTATED"
	inst, err := m.PinDefinition("i", "f", 1)
	if err != nil {
		t.Fatal(err)
	}
	if inst.Nodes[0] != "a" {
		t.Fatalf("pin did not snapshot publish nodes: %v", inst.Nodes)
	}
	inst.Nodes[0] = "INSTANCE-MUTATED"
	current, err := m.GetInstanceVersion("i")
	if err != nil || current.Nodes[0] != "a" {
		t.Fatalf("returned Instance aliases internal state: %+v err=%v", current, err)
	}

	records, err := m.Records("i")
	if err != nil {
		t.Fatal(err)
	}
	records[0].Nodes[0] = "RECORD-MUTATED"
	recordsAgain, err := m.Records("i")
	if err != nil || recordsAgain[0].Nodes[0] != "a" {
		t.Fatalf("Records did not return copies: %+v err=%v", recordsAgain, err)
	}
}

func TestVerifyMapLastWriteWinsAndUnknownInstance(t *testing.T) {
	m := verifySetup(t, 10)
	if _, err := m.PinDefinition("i", verifyDefID, 1); err != nil {
		t.Fatal(err)
	}
	if err := m.MapNode("i", "复核", "审批"); err != nil {
		t.Fatal(err)
	}
	if err := m.MapNode("i", "复核", "归档"); err != nil {
		t.Fatal(err)
	}
	expl, err := m.ExplainMapping("i", "复核")
	if err != nil || expl.ToNode != "归档" || expl.Status != "mapped" {
		t.Fatalf("last-write mapping = %+v err=%v", expl, err)
	}
	if _, err := m.ExplainMapping("missing", "a"); !errors.Is(err, impl.ErrInstanceNotFound) {
		t.Fatalf("explain missing instance err=%v", err)
	}
	if _, err := m.Records("missing"); !errors.Is(err, impl.ErrInstanceNotFound) {
		t.Fatalf("records missing instance err=%v", err)
	}
	if _, err := m.SealOldVersion("missing"); !errors.Is(err, impl.ErrInstanceNotFound) {
		t.Fatalf("seal missing instance err=%v", err)
	}
	if err := m.AbortMigration("missing"); !errors.Is(err, impl.ErrInstanceNotFound) {
		t.Fatalf("abort missing instance err=%v", err)
	}
	if err := m.MapNode("missing", "a", "a2"); !errors.Is(err, impl.ErrInstanceNotFound) {
		t.Fatalf("map missing instance err=%v", err)
	}
}

func TestVerifyNodeLimitBoundary(t *testing.T) {
	// Exactly at the cap is allowed; one over is rejected.
	m := impl.NewWorkflowVersionMigrator(impl.MigrationPolicy{MaxNodesPerMigration: 2})
	if err := m.PublishVersion("f", 1, []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	if err := m.PublishVersion("f", 2, []string{"a2", "b2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.PinDefinition("ok", "f", 1); err != nil {
		t.Fatal(err)
	}
	if err := m.MapNode("ok", "a", "a2"); err != nil {
		t.Fatal(err)
	}
	if err := m.MapNode("ok", "b", "b2"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Migrate("ok"); err != nil {
		t.Fatalf("exactly-at-cap migration should succeed: %v", err)
	}
}

func TestVerifyMultiGenerationChain(t *testing.T) {
	m := impl.NewWorkflowVersionMigrator(impl.MigrationPolicy{MaxNodesPerMigration: 50})
	if err := m.PublishVersion("f", 1, []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	if err := m.PublishVersion("f", 2, []string{"a2", "b2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.PinDefinition("i", "f", 1); err != nil {
		t.Fatal(err)
	}
	if err := m.MapNode("i", "a", "a2"); err != nil {
		t.Fatal(err)
	}
	if err := m.MapNode("i", "b", "b2"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Migrate("i"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SealOldVersion("i"); err != nil {
		t.Fatal(err)
	}
	state, _ := m.GetInstanceVersion("i")
	if state.Version != 2 || len(state.Nodes) != 2 {
		t.Fatalf("after first seal = %+v", state)
	}
	if err := m.PublishVersion("f", 3, []string{"a3", "b3", "c3"}); err != nil {
		t.Fatal(err)
	}
	// v2 -> v3: mappings are keyed by the current v2 node names.
	if gaps, err := m.ListGaps("i"); err != nil || len(gaps) != 2 {
		t.Fatalf("v2 gaps before mapping = %v err=%v", gaps, err)
	}
	if err := m.MapNode("i", "a2", "a3"); err != nil {
		t.Fatal(err)
	}
	if err := m.MapNode("i", "b2", "b3"); err != nil {
		t.Fatal(err)
	}
	// v3 has an extra node c3 that has no old counterpart; completeness only
	// requires every CURRENT (v2) old node to be mapped.
	if _, err := m.Migrate("i"); err != nil {
		t.Fatal(err)
	}
	inst, err := m.SealOldVersion("i")
	if err != nil {
		t.Fatal(err)
	}
	if inst.Version != 3 || len(inst.Nodes) != 3 || inst.Nodes[2] != "c3" {
		t.Fatalf("after second seal = %+v", inst)
	}
	records, err := m.Records("i")
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 3 {
		t.Fatalf("records = %+v want 3", records)
	}
}

func TestVerifyIncompleteMigrateLeavesActiveAndUnsealed(t *testing.T) {
	m := verifySetup(t, 10)
	mustPinVerify(t, m, "i")
	mustMapVerify(t, m, "i", "创建单据", "创建单据")
	report, err := m.Migrate("i")
	if !errors.Is(err, impl.ErrMappingIncomplete) {
		t.Fatalf("err=%v", err)
	}
	if report.State != "active" || report.Complete || report.MappedNodes != 1 || len(report.Gaps) != 3 {
		t.Fatalf("report=%+v", report)
	}
	state, _ := m.GetInstanceVersion("i")
	if state.State != "active" || state.Version != 1 {
		t.Fatalf("state=%+v", state)
	}
	records, _ := m.Records("i")
	if len(records) != 1 || records[0].Sealed {
		t.Fatalf("records after blocked migrate = %+v", records)
	}
	// A second blocked attempt still reports the same full gap list.
	_, err = m.Migrate("i")
	if !errors.Is(err, impl.ErrMappingIncomplete) {
		t.Fatalf("second blocked err=%v", err)
	}
}
