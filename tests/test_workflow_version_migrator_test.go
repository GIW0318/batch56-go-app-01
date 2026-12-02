package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-workflow-08"
)

func newMigrator(maxNodes int) *impl.WorkflowVersionMigrator {
	return impl.NewWorkflowVersionMigrator(impl.MigrationPolicy{MaxNodesPerMigration: maxNodes})
}

func mustPublish(t *testing.T, m *impl.WorkflowVersionMigrator, definitionID string, version int, nodes []string) {
	t.Helper()
	if err := m.PublishVersion(definitionID, version, nodes); err != nil {
		t.Fatalf("PublishVersion(%q, %d, %v) failed: %v", definitionID, version, nodes, err)
	}
}

func mustPin(t *testing.T, m *impl.WorkflowVersionMigrator, instanceID, definitionID string, version int) impl.Instance {
	t.Helper()
	instance, err := m.PinDefinition(instanceID, definitionID, version)
	if err != nil {
		t.Fatalf("PinDefinition(%q, %q, %d) failed: %v", instanceID, definitionID, version, err)
	}
	return instance
}

func mustMap(t *testing.T, m *impl.WorkflowVersionMigrator, instanceID, from, to string) {
	t.Helper()
	if err := m.MapNode(instanceID, from, to); err != nil {
		t.Fatalf("MapNode(%q, %q, %q) failed: %v", instanceID, from, to, err)
	}
}

func mustMigrate(t *testing.T, m *impl.WorkflowVersionMigrator, instanceID string) impl.MigrationReport {
	t.Helper()
	report, err := m.Migrate(instanceID)
	if err != nil {
		t.Fatalf("Migrate(%q) failed: %v", instanceID, err)
	}
	return report
}

func TestPublishVersionRejectsDuplicateAndOutOfOrder(t *testing.T) {
	m := newMigrator(10)
	mustPublish(t, m, "flow", 2, []string{"start", "done"})

	if err := m.PublishVersion("flow", 2, []string{"start", "done"}); !errors.Is(err, impl.ErrVersionExists) {
		t.Fatalf("duplicate version error = %v, want ErrVersionExists", err)
	}
	if err := m.PublishVersion("flow", 1, []string{"start", "done"}); !errors.Is(err, impl.ErrVersionOrder) {
		t.Fatalf("older version error = %v, want ErrVersionOrder", err)
	}
	mustPublish(t, m, "flow", 3, []string{"start", "review", "done"})
}

func TestPublishVersionRejectsEmptyDefinition(t *testing.T) {
	m := newMigrator(10)
	if err := m.PublishVersion("", 1, []string{"a"}); !errors.Is(err, impl.ErrInvalidDefinition) {
		t.Fatalf("empty definition error = %v, want ErrInvalidDefinition", err)
	}
	if err := m.PublishVersion("flow", 0, []string{"a"}); !errors.Is(err, impl.ErrInvalidVersion) {
		t.Fatalf("zero version error = %v, want ErrInvalidVersion", err)
	}
	if err := m.PublishVersion("flow", 1, nil); !errors.Is(err, impl.ErrInvalidDefinition) {
		t.Fatalf("empty nodes error = %v, want ErrInvalidDefinition", err)
	}
	if err := m.PublishVersion("flow", 1, []string{"a", "a"}); !errors.Is(err, impl.ErrInvalidDefinition) {
		t.Fatalf("duplicate nodes error = %v, want ErrInvalidDefinition", err)
	}
}

func TestPinDefinitionBindsRequestedVersion(t *testing.T) {
	m := newMigrator(10)
	mustPublish(t, m, "flow", 1, []string{"start", "review", "done"})
	mustPublish(t, m, "flow", 2, []string{"start", "approve", "done"})

	instance := mustPin(t, m, "inst-1", "flow", 1)
	if instance.ID != "inst-1" || instance.DefinitionID != "flow" || instance.Version != 1 ||
		instance.State != "active" || len(instance.Nodes) != 3 {
		t.Fatalf("instance = %+v", instance)
	}
	if instance.Nodes[1] != "review" {
		t.Fatalf("pinned nodes = %v, want start/review/done", instance.Nodes)
	}
	current, err := m.GetInstanceVersion("inst-1")
	if err != nil {
		t.Fatalf("GetInstanceVersion failed: %v", err)
	}
	if current.Version != 1 || current.State != "active" {
		t.Fatalf("current instance = %+v", current)
	}
	if _, err := m.GetInstanceVersion("inst-missing"); !errors.Is(err, impl.ErrInstanceNotFound) {
		t.Fatalf("unknown instance error = %v, want ErrInstanceNotFound", err)
	}
}

func TestPinDefinitionRejectsUnpublishedAndDuplicate(t *testing.T) {
	m := newMigrator(10)
	mustPublish(t, m, "flow", 1, []string{"start", "done"})

	if _, err := m.PinDefinition("inst-1", "flow", 2); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("unpublished version error = %v, want ErrVersionNotFound", err)
	}
	if _, err := m.PinDefinition("inst-1", "ghost", 1); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("unknown definition error = %v, want ErrVersionNotFound", err)
	}
	mustPin(t, m, "inst-1", "flow", 1)
	if _, err := m.PinDefinition("inst-1", "flow", 1); !errors.Is(err, impl.ErrInstanceExists) {
		t.Fatalf("duplicate instance error = %v, want ErrInstanceExists", err)
	}
}

func TestNewVersionServesNewInstancesOnly(t *testing.T) {
	m := newMigrator(10)
	mustPublish(t, m, "flow", 1, []string{"draft", "done"})
	mustPin(t, m, "inst-old", "flow", 1)

	mustPublish(t, m, "flow", 2, []string{"draft", "approve", "done"})
	instance := mustPin(t, m, "inst-new", "flow", 2)
	if instance.Version != 2 || len(instance.Nodes) != 3 || instance.Nodes[1] != "approve" {
		t.Fatalf("new instance = %+v", instance)
	}
}

func TestMapNodeRejectsUnknownNodes(t *testing.T) {
	m := newMigrator(10)
	mustPublish(t, m, "flow", 1, []string{"a", "b"})
	mustPublish(t, m, "flow", 2, []string{"a2", "b2"})
	mustPin(t, m, "inst-1", "flow", 1)

	if err := m.MapNode("inst-1", "zzz", "a2"); !errors.Is(err, impl.ErrUnknownNode) {
		t.Fatalf("unknown source node error = %v, want ErrUnknownNode", err)
	}
	if err := m.MapNode("inst-1", "a", "zzz"); !errors.Is(err, impl.ErrUnknownNode) {
		t.Fatalf("unknown target node error = %v, want ErrUnknownNode", err)
	}
	mustMap(t, m, "inst-1", "a", "a2")
	if err := m.MapNode("inst-missing", "a", "a2"); !errors.Is(err, impl.ErrInstanceNotFound) {
		t.Fatalf("unknown instance error = %v, want ErrInstanceNotFound", err)
	}
}

func TestListGapsListsMissingMappings(t *testing.T) {
	m := newMigrator(10)
	mustPublish(t, m, "flow", 1, []string{"a", "b", "c"})
	mustPublish(t, m, "flow", 2, []string{"a2", "b2", "c2"})
	mustPin(t, m, "inst-1", "flow", 1)
	mustMap(t, m, "inst-1", "a", "a2")

	gaps, err := m.ListGaps("inst-1")
	if err != nil {
		t.Fatalf("ListGaps failed: %v", err)
	}
	if len(gaps) != 2 || gaps[0] != "b" || gaps[1] != "c" {
		t.Fatalf("gaps = %v, want [b c]", gaps)
	}
}

func TestMigrateRejectsIncompleteMapping(t *testing.T) {
	m := newMigrator(10)
	mustPublish(t, m, "flow", 1, []string{"a", "b", "c"})
	mustPublish(t, m, "flow", 2, []string{"a2", "b2", "c2"})
	mustPin(t, m, "inst-1", "flow", 1)
	mustMap(t, m, "inst-1", "a", "a2")

	report, err := m.Migrate("inst-1")
	if !errors.Is(err, impl.ErrMappingIncomplete) {
		t.Fatalf("Migrate error = %v, want ErrMappingIncomplete", err)
	}
	if report.Complete || report.MappedNodes != 1 || len(report.Gaps) != 2 {
		t.Fatalf("report = %+v", report)
	}
	if report.Gaps[0] != "b" || report.Gaps[1] != "c" {
		t.Fatalf("report gaps = %v, want [b c]", report.Gaps)
	}
}

func TestMigrateInFlightRejected(t *testing.T) {
	m := newMigrator(10)
	mustPublish(t, m, "flow", 1, []string{"a"})
	mustPublish(t, m, "flow", 2, []string{"a2"})
	mustPin(t, m, "inst-1", "flow", 1)
	mustMap(t, m, "inst-1", "a", "a2")

	report := mustMigrate(t, m, "inst-1")
	if !report.Complete || report.FromVersion != 1 || report.ToVersion != 2 || report.State != "migrating" {
		t.Fatalf("report = %+v", report)
	}
	if _, err := m.Migrate("inst-1"); !errors.Is(err, impl.ErrMigrationInFlight) {
		t.Fatalf("second Migrate error = %v, want ErrMigrationInFlight", err)
	}
}

func TestSealOldVersionCompletesMigration(t *testing.T) {
	m := newMigrator(10)
	mustPublish(t, m, "flow", 1, []string{"a", "b"})
	mustPublish(t, m, "flow", 2, []string{"a2", "b2"})
	mustPin(t, m, "inst-1", "flow", 1)
	mustMap(t, m, "inst-1", "a", "a2")
	mustMap(t, m, "inst-1", "b", "b2")
	mustMigrate(t, m, "inst-1")

	instance, err := m.SealOldVersion("inst-1")
	if err != nil {
		t.Fatalf("SealOldVersion failed: %v", err)
	}
	if instance.Version != 2 || instance.State != "active" || len(instance.Nodes) != 2 ||
		instance.Nodes[0] != "a2" || instance.Nodes[1] != "b2" {
		t.Fatalf("sealed instance = %+v", instance)
	}
	records, err := m.Records("inst-1")
	if err != nil {
		t.Fatalf("Records failed: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("records = %+v, want 2", records)
	}
	if records[0].Version != 1 || !records[0].Sealed {
		t.Fatalf("old record = %+v, want sealed version 1", records[0])
	}
	if records[1].Version != 2 || records[1].Sealed {
		t.Fatalf("new record = %+v, want open version 2", records[1])
	}
	if len(records[1].Nodes) != 2 || records[1].Nodes[0] != "a2" {
		t.Fatalf("new record nodes = %v", records[1].Nodes)
	}
}

func TestAmendSealedRecordRejected(t *testing.T) {
	m := newMigrator(10)
	mustPublish(t, m, "flow", 1, []string{"a"})
	mustPublish(t, m, "flow", 2, []string{"a2"})
	mustPin(t, m, "inst-1", "flow", 1)
	mustMap(t, m, "inst-1", "a", "a2")
	mustMigrate(t, m, "inst-1")
	if _, err := m.SealOldVersion("inst-1"); err != nil {
		t.Fatalf("SealOldVersion failed: %v", err)
	}

	if err := m.AmendRecord("inst-1", 1, []string{"tampered"}); !errors.Is(err, impl.ErrRecordSealed) {
		t.Fatalf("amend sealed record error = %v, want ErrRecordSealed", err)
	}
	if err := m.AmendRecord("inst-1", 2, []string{"a9"}); err != nil {
		t.Fatalf("amend open record failed: %v", err)
	}
	records, err := m.Records("inst-1")
	if err != nil {
		t.Fatalf("Records failed: %v", err)
	}
	if len(records[1].Nodes) != 1 || records[1].Nodes[0] != "a9" {
		t.Fatalf("amended record = %+v", records[1])
	}
	if err := m.AmendRecord("inst-1", 9, []string{"x"}); !errors.Is(err, impl.ErrRecordNotFound) {
		t.Fatalf("missing record error = %v, want ErrRecordNotFound", err)
	}
}

func TestAbortMigrationClearsInFlight(t *testing.T) {
	m := newMigrator(10)
	mustPublish(t, m, "flow", 1, []string{"a"})
	mustPublish(t, m, "flow", 2, []string{"a2"})
	mustPin(t, m, "inst-1", "flow", 1)
	mustMap(t, m, "inst-1", "a", "a2")
	mustMigrate(t, m, "inst-1")

	if err := m.AbortMigration("inst-1"); err != nil {
		t.Fatalf("AbortMigration failed: %v", err)
	}
	instance, err := m.GetInstanceVersion("inst-1")
	if err != nil {
		t.Fatalf("GetInstanceVersion failed: %v", err)
	}
	if instance.State != "active" || instance.Version != 1 {
		t.Fatalf("instance after abort = %+v", instance)
	}
	if _, err := m.Migrate("inst-1"); err != nil {
		t.Fatalf("Migrate after abort failed: %v", err)
	}
}

func TestMigrateEnforcesNodeLimit(t *testing.T) {
	m := newMigrator(2)
	mustPublish(t, m, "flow", 1, []string{"a", "b", "c"})
	mustPublish(t, m, "flow", 2, []string{"a2", "b2", "c2"})
	mustPin(t, m, "inst-1", "flow", 1)
	mustMap(t, m, "inst-1", "a", "a2")
	mustMap(t, m, "inst-1", "b", "b2")
	mustMap(t, m, "inst-1", "c", "c2")

	if _, err := m.Migrate("inst-1"); !errors.Is(err, impl.ErrTooManyNodes) {
		t.Fatalf("Migrate node limit error = %v, want ErrTooManyNodes", err)
	}
}

func TestExplainMappingReportsMappedAndGap(t *testing.T) {
	m := newMigrator(10)
	mustPublish(t, m, "flow", 1, []string{"a", "b"})
	mustPublish(t, m, "flow", 2, []string{"a2", "b2"})
	mustPin(t, m, "inst-1", "flow", 1)
	mustMap(t, m, "inst-1", "a", "a2")

	mapped, err := m.ExplainMapping("inst-1", "a")
	if err != nil {
		t.Fatalf("ExplainMapping(a) failed: %v", err)
	}
	if mapped.Status != "mapped" || mapped.ToNode != "a2" || mapped.FromNode != "a" {
		t.Fatalf("mapped explanation = %+v", mapped)
	}
	gap, err := m.ExplainMapping("inst-1", "b")
	if err != nil {
		t.Fatalf("ExplainMapping(b) failed: %v", err)
	}
	if gap.Status != "gap" || gap.ToNode != "" {
		t.Fatalf("gap explanation = %+v", gap)
	}
	if _, err := m.ExplainMapping("inst-1", "ghost"); !errors.Is(err, impl.ErrUnknownNode) {
		t.Fatalf("unknown node error = %v, want ErrUnknownNode", err)
	}
}

func TestSealOldVersionRequiresInFlight(t *testing.T) {
	m := newMigrator(10)
	mustPublish(t, m, "flow", 1, []string{"a"})
	mustPin(t, m, "inst-1", "flow", 1)

	if _, err := m.SealOldVersion("inst-1"); !errors.Is(err, impl.ErrNoMigrationInFlight) {
		t.Fatalf("SealOldVersion error = %v, want ErrNoMigrationInFlight", err)
	}
	if err := m.AbortMigration("inst-1"); !errors.Is(err, impl.ErrNoMigrationInFlight) {
		t.Fatalf("AbortMigration error = %v, want ErrNoMigrationInFlight", err)
	}
}
