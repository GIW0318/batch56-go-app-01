package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidOptions       = errors.New("invalid assigner options")
	ErrInvalidCoordinate    = errors.New("invalid coordinate")
	ErrInvalidPrefix        = errors.New("invalid cell prefix")
	ErrPartitionExists      = errors.New("partition already exists")
	ErrPartitionNotFound    = errors.New("partition not found")
	ErrPartitionNotActive   = errors.New("partition is not active")
	ErrPartitionHasPrefixes = errors.New("partition still owns prefixes")
	ErrPrefixAssigned       = errors.New("prefix already assigned")
	ErrPrefixNotAssigned    = errors.New("prefix is not assigned")
	ErrNoParentPrefix       = errors.New("no parent prefix belongs to this partition")
	ErrPrefixCapacity       = errors.New("prefix capacity exceeded")
	ErrNoPartitionMatch     = errors.New("no partition matches the cell")
	ErrEventExists          = errors.New("event already recorded")
	ErrSamePartition        = errors.New("prefix already belongs to this partition")
)

// Partition states.
const (
	PartitionPlanned   = "planned"
	PartitionActive    = "active"
	PartitionMigrating = "migrating"
	PartitionRetired   = "retired"
)

// AssignerOptions configures cell encoding and prefix capacity.
type AssignerOptions struct {
	CellDigits   int
	MinPrefixLen int
	MaxPrefixes  int
}

// Partition is one geographic partition.
type Partition struct {
	ID          string
	State       string
	Version     int64
	PrefixCount int
}

// CellAssignment is the single partition a point belongs to.
type CellAssignment struct {
	Cell             string
	Prefix           string
	PartitionID      string
	PartitionVersion int64
}

// PrefixAssignment is one prefix owned by a partition.
type PrefixAssignment struct {
	Prefix      string
	PartitionID string
	Version     int64
}

// Migration records one prefix moving between partitions.
type Migration struct {
	Prefix        string
	FromPartition string
	ToPartition   string
	FromVersion   int64
	ToVersion     int64
}

// Event is one recorded point, frozen to the partition version at arrival.
type Event struct {
	ID               string
	Cell             string
	PartitionID      string
	PartitionVersion int64
	At               int64
}

// AggregateRow is one partition version bucket of recorded events.
type AggregateRow struct {
	PartitionID      string
	PartitionVersion int64
	Count            int64
}

// CellExplanation reports the matched prefix chain of one point.
type CellExplanation struct {
	Cell             string
	Prefix           string
	PartitionID      string
	PartitionVersion int64
	MatchedPrefixes  []string
}

// GeoCellPartitionAssigner assigns cells to partitions by longest matching
// geohash prefix.
type GeoCellPartitionAssigner struct {
	opts AssignerOptions
}

// NewGeoCellPartitionAssigner builds an empty assigner.
func NewGeoCellPartitionAssigner(opts AssignerOptions) (*GeoCellPartitionAssigner, error) {
	return nil, errNotImplemented
}

// EncodeCell encodes one coordinate into a fixed length cell string.
func (a *GeoCellPartitionAssigner) EncodeCell(lat, lon float64) (string, error) {
	return "", errNotImplemented
}

// AddPartition creates one partition in the planned state.
func (a *GeoCellPartitionAssigner) AddPartition(partitionID string) (Partition, error) {
	return Partition{}, errNotImplemented
}

// ActivatePartition moves a planned partition into service.
func (a *GeoCellPartitionAssigner) ActivatePartition(partitionID string) (Partition, error) {
	return Partition{}, errNotImplemented
}

// RetirePartition retires a partition that no longer owns prefixes.
func (a *GeoCellPartitionAssigner) RetirePartition(partitionID string) (Partition, error) {
	return Partition{}, errNotImplemented
}

// AssignPrefix gives one prefix to an active partition.
func (a *GeoCellPartitionAssigner) AssignPrefix(prefix, partitionID string) (PrefixAssignment, error) {
	return PrefixAssignment{}, errNotImplemented
}

// ExpandPrefix assigns a more specific child prefix under the same partition.
func (a *GeoCellPartitionAssigner) ExpandPrefix(prefix, partitionID string) (PrefixAssignment, error) {
	return PrefixAssignment{}, errNotImplemented
}

// MigratePrefix moves one assigned prefix to another active partition.
func (a *GeoCellPartitionAssigner) MigratePrefix(prefix, toPartitionID string) (Migration, error) {
	return Migration{}, errNotImplemented
}

// AssignPartition resolves one point to its single partition.
func (a *GeoCellPartitionAssigner) AssignPartition(lat, lon float64) (CellAssignment, error) {
	return CellAssignment{}, errNotImplemented
}

// RecordEvent stores one point with the partition version valid at arrival.
func (a *GeoCellPartitionAssigner) RecordEvent(eventID string, lat, lon float64, at int64) (Event, error) {
	return Event{}, errNotImplemented
}

// AggregateByPartition groups recorded events by partition and frozen version.
func (a *GeoCellPartitionAssigner) AggregateByPartition() ([]AggregateRow, error) {
	return nil, errNotImplemented
}

// ExplainCell reports the whole matching prefix chain of one point.
func (a *GeoCellPartitionAssigner) ExplainCell(lat, lon float64) (CellExplanation, error) {
	return CellExplanation{}, errNotImplemented
}

// ListPartitions returns every partition in creation order.
func (a *GeoCellPartitionAssigner) ListPartitions() []Partition {
	return nil
}

// GetPartitionVersion returns the current version of one partition.
func (a *GeoCellPartitionAssigner) GetPartitionVersion(partitionID string) (int64, error) {
	return 0, errNotImplemented
}
