package task

import (
	"errors"
	"strings"
	"testing"

	impl "gsb/batch56-go-app-geo-06"
)

const (
	baseLat = 31.25
	baseLon = 121.5
)

func standardAssigner(t *testing.T) *impl.GeoCellPartitionAssigner {
	t.Helper()
	assigner, err := impl.NewGeoCellPartitionAssigner(impl.AssignerOptions{
		CellDigits:   6,
		MinPrefixLen: 2,
		MaxPrefixes:  100,
	})
	if err != nil {
		t.Fatalf("NewGeoCellPartitionAssigner failed: %v", err)
	}
	return assigner
}

func mustPartition(t *testing.T, assigner *impl.GeoCellPartitionAssigner, partitionID string) impl.Partition {
	t.Helper()
	if _, err := assigner.AddPartition(partitionID); err != nil {
		t.Fatalf("AddPartition(%q) failed: %v", partitionID, err)
	}
	partition, err := assigner.ActivatePartition(partitionID)
	if err != nil {
		t.Fatalf("ActivatePartition(%q) failed: %v", partitionID, err)
	}
	return partition
}

func mustPrefix(t *testing.T, assigner *impl.GeoCellPartitionAssigner, prefix, partitionID string) impl.PrefixAssignment {
	t.Helper()
	assignment, err := assigner.AssignPrefix(prefix, partitionID)
	if err != nil {
		t.Fatalf("AssignPrefix(%q, %q) failed: %v", prefix, partitionID, err)
	}
	return assignment
}

func baseCell(t *testing.T, assigner *impl.GeoCellPartitionAssigner) string {
	t.Helper()
	cell, err := assigner.EncodeCell(baseLat, baseLon)
	if err != nil {
		t.Fatalf("EncodeCell failed: %v", err)
	}
	return cell
}

// findCell returns one coordinate whose cell starts with wantPrefix and does
// not start with avoidPrefix. The scan is fixed, so the result is stable.
func findCell(t *testing.T, assigner *impl.GeoCellPartitionAssigner, wantPrefix, avoidPrefix string) (string, float64, float64) {
	t.Helper()
	for lat := 20.0; lat <= 50.0; lat += 0.25 {
		for lon := 100.0; lon <= 140.0; lon += 0.25 {
			cell, err := assigner.EncodeCell(lat, lon)
			if err != nil {
				t.Fatalf("EncodeCell(%v, %v) failed: %v", lat, lon, err)
			}
			if !strings.HasPrefix(cell, wantPrefix) {
				continue
			}
			if avoidPrefix != "" && strings.HasPrefix(cell, avoidPrefix) {
				continue
			}
			return cell, lat, lon
		}
	}
	t.Fatalf("no cell with prefix %q avoiding %q", wantPrefix, avoidPrefix)
	return "", 0, 0
}

// findForeignCell returns one coordinate whose cell does not start with the
// avoided prefix.
func findForeignCell(t *testing.T, assigner *impl.GeoCellPartitionAssigner, avoidPrefix string) (string, float64, float64) {
	t.Helper()
	for lat := 20.0; lat <= 50.0; lat += 0.25 {
		for lon := 100.0; lon <= 140.0; lon += 0.25 {
			cell, err := assigner.EncodeCell(lat, lon)
			if err != nil {
				t.Fatalf("EncodeCell(%v, %v) failed: %v", lat, lon, err)
			}
			if !strings.HasPrefix(cell, avoidPrefix) {
				return cell, lat, lon
			}
		}
	}
	t.Fatalf("no cell outside prefix %q", avoidPrefix)
	return "", 0, 0
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func TestNewAssignerRejectsInvalidOptions(t *testing.T) {
	cases := []impl.AssignerOptions{
		{CellDigits: 0, MinPrefixLen: 2, MaxPrefixes: 10},
		{CellDigits: 13, MinPrefixLen: 2, MaxPrefixes: 10},
		{CellDigits: 6, MinPrefixLen: 0, MaxPrefixes: 10},
		{CellDigits: 6, MinPrefixLen: 7, MaxPrefixes: 10},
		{CellDigits: 6, MinPrefixLen: 2, MaxPrefixes: 0},
	}
	for _, opts := range cases {
		if _, err := impl.NewGeoCellPartitionAssigner(opts); !errors.Is(err, impl.ErrInvalidOptions) {
			t.Fatalf("options %+v error = %v, want ErrInvalidOptions", opts, err)
		}
	}
}

func TestEncodeCellIsDeterministicAndSized(t *testing.T) {
	assigner := standardAssigner(t)
	first, err := assigner.EncodeCell(baseLat, baseLon)
	if err != nil {
		t.Fatalf("EncodeCell failed: %v", err)
	}
	second, err := assigner.EncodeCell(baseLat, baseLon)
	if err != nil {
		t.Fatalf("second EncodeCell failed: %v", err)
	}
	if first != second {
		t.Fatalf("cell drifted for one coordinate: %q != %q", first, second)
	}
	if len(first) != 6 {
		t.Fatalf("cell length = %d, want 6", len(first))
	}
	if _, err := assigner.EncodeCell(91, baseLon); !errors.Is(err, impl.ErrInvalidCoordinate) {
		t.Fatalf("latitude 91 error = %v, want ErrInvalidCoordinate", err)
	}
	if _, err := assigner.EncodeCell(baseLat, -181); !errors.Is(err, impl.ErrInvalidCoordinate) {
		t.Fatalf("longitude -181 error = %v, want ErrInvalidCoordinate", err)
	}
}

func TestEncodeCellDistinguishesDistantPoints(t *testing.T) {
	assigner := standardAssigner(t)
	beijing, err := assigner.EncodeCell(39.9, 116.4)
	if err != nil {
		t.Fatalf("EncodeCell beijing failed: %v", err)
	}
	shanghai, err := assigner.EncodeCell(31.2, 121.5)
	if err != nil {
		t.Fatalf("EncodeCell shanghai failed: %v", err)
	}
	if beijing == shanghai {
		t.Fatalf("distant points share cell %q", beijing)
	}
}

func TestAddAndActivatePartitionValidation(t *testing.T) {
	assigner := standardAssigner(t)
	planned, err := assigner.AddPartition("p1")
	if err != nil {
		t.Fatalf("AddPartition failed: %v", err)
	}
	if planned.State != impl.PartitionPlanned || planned.Version != 0 {
		t.Fatalf("planned partition = %+v, want planned version 0", planned)
	}
	if _, err := assigner.AddPartition("p1"); !errors.Is(err, impl.ErrPartitionExists) {
		t.Fatalf("duplicate partition error = %v, want ErrPartitionExists", err)
	}
	if _, err := assigner.ActivatePartition("p-missing"); !errors.Is(err, impl.ErrPartitionNotFound) {
		t.Fatalf("activate unknown error = %v, want ErrPartitionNotFound", err)
	}
	if _, err := assigner.AssignPrefix("aa", "p1"); !errors.Is(err, impl.ErrPartitionNotActive) {
		t.Fatalf("prefix on planned partition error = %v, want ErrPartitionNotActive", err)
	}
	active, err := assigner.ActivatePartition("p1")
	if err != nil {
		t.Fatalf("ActivatePartition failed: %v", err)
	}
	if active.State != impl.PartitionActive || active.Version != 1 {
		t.Fatalf("active partition = %+v, want active version 1", active)
	}
	version, err := assigner.GetPartitionVersion("p1")
	if err != nil || version != 1 {
		t.Fatalf("GetPartitionVersion = %d, %v, want 1, nil", version, err)
	}
	if partitions := assigner.ListPartitions(); len(partitions) != 1 {
		t.Fatalf("partition count = %d, want 1", len(partitions))
	}
}

func TestAssignPrefixValidation(t *testing.T) {
	assigner := standardAssigner(t)
	mustPartition(t, assigner, "p1")
	if _, err := assigner.AssignPrefix("", "p1"); !errors.Is(err, impl.ErrInvalidPrefix) {
		t.Fatalf("empty prefix error = %v, want ErrInvalidPrefix", err)
	}
	if _, err := assigner.AssignPrefix("a#", "p1"); !errors.Is(err, impl.ErrInvalidPrefix) {
		t.Fatalf("bad character error = %v, want ErrInvalidPrefix", err)
	}
	if _, err := assigner.AssignPrefix("abcdefg", "p1"); !errors.Is(err, impl.ErrInvalidPrefix) {
		t.Fatalf("over long prefix error = %v, want ErrInvalidPrefix", err)
	}
	if _, err := assigner.AssignPrefix("aa", "p-missing"); !errors.Is(err, impl.ErrPartitionNotFound) {
		t.Fatalf("unknown partition error = %v, want ErrPartitionNotFound", err)
	}
	mustPrefix(t, assigner, "aa", "p1")
	if _, err := assigner.AssignPrefix("aa", "p1"); !errors.Is(err, impl.ErrPrefixAssigned) {
		t.Fatalf("duplicate prefix error = %v, want ErrPrefixAssigned", err)
	}
}

func TestPrefixCapacityIsEnforced(t *testing.T) {
	assigner, err := impl.NewGeoCellPartitionAssigner(impl.AssignerOptions{
		CellDigits:   6,
		MinPrefixLen: 2,
		MaxPrefixes:  2,
	})
	if err != nil {
		t.Fatalf("NewGeoCellPartitionAssigner failed: %v", err)
	}
	mustPartition(t, assigner, "p1")
	mustPrefix(t, assigner, "aa", "p1")
	mustPrefix(t, assigner, "bb", "p1")
	if _, err := assigner.AssignPrefix("cc", "p1"); !errors.Is(err, impl.ErrPrefixCapacity) {
		t.Fatalf("third prefix error = %v, want ErrPrefixCapacity", err)
	}
}

func TestAssignPartitionWithoutMatchFails(t *testing.T) {
	assigner := standardAssigner(t)
	if _, err := assigner.AssignPartition(baseLat, baseLon); !errors.Is(err, impl.ErrNoPartitionMatch) {
		t.Fatalf("empty assigner error = %v, want ErrNoPartitionMatch", err)
	}
	if _, err := assigner.AssignPartition(95, baseLon); !errors.Is(err, impl.ErrInvalidCoordinate) {
		t.Fatalf("invalid coordinate error = %v, want ErrInvalidCoordinate", err)
	}
}

func TestAssignPartitionUsesLongestPrefix(t *testing.T) {
	assigner := standardAssigner(t)
	mustPartition(t, assigner, "pA")
	mustPartition(t, assigner, "pB")
	cell := baseCell(t, assigner)
	short := cell[:2]
	long := cell[:4]
	mustPrefix(t, assigner, short, "pA")
	mustPrefix(t, assigner, long, "pB")
	assignment, err := assigner.AssignPartition(baseLat, baseLon)
	if err != nil {
		t.Fatalf("AssignPartition failed: %v", err)
	}
	if assignment.PartitionID != "pB" || assignment.Prefix != long || assignment.Cell != cell {
		t.Fatalf("assignment = %+v, want pB via %q on %q", assignment, long, cell)
	}
	otherCell, otherLat, otherLon := findCell(t, assigner, short, long)
	other, err := assigner.AssignPartition(otherLat, otherLon)
	if err != nil {
		t.Fatalf("AssignPartition other cell failed: %v", err)
	}
	if other.PartitionID != "pA" || other.Cell != otherCell {
		t.Fatalf("other assignment = %+v, want pA on %q", other, otherCell)
	}
	explanation, err := assigner.ExplainCell(baseLat, baseLon)
	if err != nil {
		t.Fatalf("ExplainCell failed: %v", err)
	}
	if explanation.Prefix != long || explanation.PartitionID != "pB" {
		t.Fatalf("explanation = %+v, want prefix %q on pB", explanation, long)
	}
	if !containsString(explanation.MatchedPrefixes, short) || !containsString(explanation.MatchedPrefixes, long) {
		t.Fatalf("matched prefixes = %v, want both %q and %q", explanation.MatchedPrefixes, short, long)
	}
}

func TestAssignmentVersionFollowsPartition(t *testing.T) {
	assigner := standardAssigner(t)
	mustPartition(t, assigner, "pA")
	mustPartition(t, assigner, "pB")
	cell := baseCell(t, assigner)
	mustPrefix(t, assigner, cell[:2], "pA")
	mustPrefix(t, assigner, cell[:4], "pB")
	first, err := assigner.AssignPartition(baseLat, baseLon)
	if err != nil {
		t.Fatalf("AssignPartition failed: %v", err)
	}
	version, err := assigner.GetPartitionVersion("pB")
	if err != nil {
		t.Fatalf("GetPartitionVersion failed: %v", err)
	}
	if first.PartitionVersion != version || version != 2 {
		t.Fatalf("assignment version = %d, partition version = %d, want both 2", first.PartitionVersion, version)
	}
	foreign, _, _ := findForeignCell(t, assigner, cell[:2])
	mustPrefix(t, assigner, foreign[:2], "pA")
	second, err := assigner.AssignPartition(baseLat, baseLon)
	if err != nil {
		t.Fatalf("second AssignPartition failed: %v", err)
	}
	if second.PartitionVersion != first.PartitionVersion {
		t.Fatalf("unrelated partition bump changed pB version: %d -> %d", first.PartitionVersion, second.PartitionVersion)
	}
	other, err := assigner.AssignPartition(baseLat, baseLon)
	if err != nil {
		t.Fatalf("third AssignPartition failed: %v", err)
	}
	if other.PartitionID != "pB" {
		t.Fatalf("partition after unrelated assign = %q, want pB", other.PartitionID)
	}
}

func TestRecordEventFreezesVersion(t *testing.T) {
	assigner := standardAssigner(t)
	mustPartition(t, assigner, "pA")
	cell := baseCell(t, assigner)
	mustPrefix(t, assigner, cell[:2], "pA")
	event, err := assigner.RecordEvent("e1", baseLat, baseLon, 1000)
	if err != nil {
		t.Fatalf("RecordEvent failed: %v", err)
	}
	if event.PartitionID != "pA" || event.PartitionVersion != 2 || event.Cell != cell || event.At != 1000 {
		t.Fatalf("event = %+v, want pA version 2 cell %q at 1000", event, cell)
	}
	if _, err := assigner.RecordEvent("e1", baseLat, baseLon, 1001); !errors.Is(err, impl.ErrEventExists) {
		t.Fatalf("duplicate event error = %v, want ErrEventExists", err)
	}
	_, foreignLat, foreignLon := findForeignCell(t, assigner, cell[:2])
	if _, err := assigner.RecordEvent("e2", foreignLat, foreignLon, 1000); !errors.Is(err, impl.ErrNoPartitionMatch) {
		t.Fatalf("unmatched event error = %v, want ErrNoPartitionMatch", err)
	}
}

func TestExpandPrefixBumpsVersion(t *testing.T) {
	assigner := standardAssigner(t)
	mustPartition(t, assigner, "pA")
	cell := baseCell(t, assigner)
	mustPrefix(t, assigner, cell[:2], "pA")
	expanded, err := assigner.ExpandPrefix(cell[:4], "pA")
	if err != nil {
		t.Fatalf("ExpandPrefix failed: %v", err)
	}
	if expanded.Prefix != cell[:4] || expanded.PartitionID != "pA" || expanded.Version != 3 {
		t.Fatalf("expanded prefix = %+v, want %q on pA version 3", expanded, cell[:4])
	}
	assignment, err := assigner.AssignPartition(baseLat, baseLon)
	if err != nil {
		t.Fatalf("AssignPartition failed: %v", err)
	}
	if assignment.Prefix != cell[:4] || assignment.PartitionVersion != 3 {
		t.Fatalf("assignment after expand = %+v, want prefix %q version 3", assignment, cell[:4])
	}
	foreign, _, _ := findForeignCell(t, assigner, cell[:2])
	if _, err := assigner.ExpandPrefix(foreign[:4], "pA"); !errors.Is(err, impl.ErrNoParentPrefix) {
		t.Fatalf("expand without parent error = %v, want ErrNoParentPrefix", err)
	}
}

func TestMigratePrefixMovesNewPoints(t *testing.T) {
	assigner := standardAssigner(t)
	mustPartition(t, assigner, "pA")
	mustPartition(t, assigner, "pB")
	mustPartition(t, assigner, "pC")
	cell := baseCell(t, assigner)
	mustPrefix(t, assigner, cell[:2], "pA")
	mustPrefix(t, assigner, cell[:4], "pB")
	migration, err := assigner.MigratePrefix(cell[:4], "pC")
	if err != nil {
		t.Fatalf("MigratePrefix failed: %v", err)
	}
	if migration.FromPartition != "pB" || migration.ToPartition != "pC" || migration.ToVersion != 2 {
		t.Fatalf("migration = %+v, want pB -> pC version 2", migration)
	}
	assignment, err := assigner.AssignPartition(baseLat, baseLon)
	if err != nil {
		t.Fatalf("AssignPartition after migration failed: %v", err)
	}
	if assignment.PartitionID != "pC" || assignment.PartitionVersion != 2 {
		t.Fatalf("assignment after migration = %+v, want pC version 2", assignment)
	}
	_, otherLat, otherLon := findCell(t, assigner, cell[:2], cell[:4])
	other, err := assigner.AssignPartition(otherLat, otherLon)
	if err != nil {
		t.Fatalf("AssignPartition other failed: %v", err)
	}
	if other.PartitionID != "pA" {
		t.Fatalf("other assignment = %+v, want pA", other)
	}
	if _, err := assigner.MigratePrefix("zz", "pC"); !errors.Is(err, impl.ErrPrefixNotAssigned) {
		t.Fatalf("unassigned migration error = %v, want ErrPrefixNotAssigned", err)
	}
	if _, err := assigner.MigratePrefix(cell[:2], "pA"); !errors.Is(err, impl.ErrSamePartition) {
		t.Fatalf("migration to same partition error = %v, want ErrSamePartition", err)
	}
}

func TestMigrationKeepsHistoryAggregate(t *testing.T) {
	assigner := standardAssigner(t)
	mustPartition(t, assigner, "pA")
	mustPartition(t, assigner, "pB")
	mustPartition(t, assigner, "pC")
	cell := baseCell(t, assigner)
	mustPrefix(t, assigner, cell[:2], "pA")
	mustPrefix(t, assigner, cell[:4], "pB")
	if _, err := assigner.RecordEvent("e1", baseLat, baseLon, 1000); err != nil {
		t.Fatalf("RecordEvent e1 failed: %v", err)
	}
	before, err := assigner.AggregateByPartition()
	if err != nil {
		t.Fatalf("AggregateByPartition before migration failed: %v", err)
	}
	if _, err := assigner.MigratePrefix(cell[:4], "pC"); err != nil {
		t.Fatalf("MigratePrefix failed: %v", err)
	}
	after, err := assigner.AggregateByPartition()
	if err != nil {
		t.Fatalf("AggregateByPartition after migration failed: %v", err)
	}
	if len(before) != 1 || len(after) != 1 {
		t.Fatalf("aggregate rows before=%+v after=%+v, want one frozen row each", before, after)
	}
	if before[0] != after[0] {
		t.Fatalf("historical aggregate changed: before %+v after %+v", before[0], after[0])
	}
	if after[0].PartitionID != "pB" || after[0].PartitionVersion != 2 || after[0].Count != 1 {
		t.Fatalf("frozen row = %+v, want pB version 2 count 1", after[0])
	}
}

func TestAggregateCarriesFrozenVersionRows(t *testing.T) {
	assigner := standardAssigner(t)
	mustPartition(t, assigner, "pA")
	cell := baseCell(t, assigner)
	mustPrefix(t, assigner, cell[:2], "pA")
	if _, err := assigner.RecordEvent("e1", baseLat, baseLon, 1000); err != nil {
		t.Fatalf("RecordEvent e1 failed: %v", err)
	}
	if _, err := assigner.ExpandPrefix(cell[:4], "pA"); err != nil {
		t.Fatalf("ExpandPrefix failed: %v", err)
	}
	if _, err := assigner.RecordEvent("e2", baseLat, baseLon, 1001); err != nil {
		t.Fatalf("RecordEvent e2 failed: %v", err)
	}
	rows, err := assigner.AggregateByPartition()
	if err != nil {
		t.Fatalf("AggregateByPartition failed: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("aggregate rows = %+v, want two version buckets", rows)
	}
	seen := map[int64]int64{}
	for _, row := range rows {
		if row.PartitionID != "pA" {
			t.Fatalf("row %+v landed outside pA", row)
		}
		seen[row.PartitionVersion] = row.Count
	}
	if seen[2] != 1 || seen[3] != 1 {
		t.Fatalf("version counts = %v, want version 2:1 and version 3:1", seen)
	}
}

func TestBoundaryEventCountedOnceAndRetireRules(t *testing.T) {
	assigner := standardAssigner(t)
	mustPartition(t, assigner, "pA")
	mustPartition(t, assigner, "pB")
	mustPartition(t, assigner, "pC")
	cell := baseCell(t, assigner)
	mustPrefix(t, assigner, cell[:2], "pA")
	mustPrefix(t, assigner, cell[:4], "pB")
	_, otherLat, otherLon := findCell(t, assigner, cell[:2], cell[:4])
	if _, err := assigner.RecordEvent("e1", baseLat, baseLon, 1000); err != nil {
		t.Fatalf("RecordEvent e1 failed: %v", err)
	}
	if _, err := assigner.RecordEvent("e2", otherLat, otherLon, 1001); err != nil {
		t.Fatalf("RecordEvent e2 failed: %v", err)
	}
	rows, err := assigner.AggregateByPartition()
	if err != nil {
		t.Fatalf("AggregateByPartition failed: %v", err)
	}
	var total int64
	for _, row := range rows {
		total += row.Count
	}
	if total != 2 {
		t.Fatalf("aggregate total = %d, want 2: %+v", total, rows)
	}
	for _, row := range rows {
		if row.Count != 1 {
			t.Fatalf("row %+v counted a boundary point more than once", row)
		}
	}
	if _, err := assigner.RetirePartition("pA"); !errors.Is(err, impl.ErrPartitionHasPrefixes) {
		t.Fatalf("retire partition with prefixes error = %v, want ErrPartitionHasPrefixes", err)
	}
	if _, err := assigner.RetirePartition("p-missing"); !errors.Is(err, impl.ErrPartitionNotFound) {
		t.Fatalf("retire unknown partition error = %v, want ErrPartitionNotFound", err)
	}
	retired, err := assigner.RetirePartition("pC")
	if err != nil {
		t.Fatalf("RetirePartition pC failed: %v", err)
	}
	if retired.State != impl.PartitionRetired {
		t.Fatalf("retired partition = %+v, want retired", retired)
	}
	if _, err := assigner.AssignPrefix("cc", "pC"); !errors.Is(err, impl.ErrPartitionNotActive) {
		t.Fatalf("prefix on retired partition error = %v, want ErrPartitionNotActive", err)
	}
	if partitions := assigner.ListPartitions(); len(partitions) != 3 {
		t.Fatalf("partition count = %d, want 3", len(partitions))
	}
}
