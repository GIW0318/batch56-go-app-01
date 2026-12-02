package task

import (
	"errors"
	"math"
	"sort"
	"strings"
	"sync"
)

var (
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

const geohashBase32 = "0123456789bcdefghjkmnpqrstuvwxyz"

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

type matchedPrefix struct {
	prefix      string
	partitionID string
	version     int64
}

type aggregateKey struct {
	partitionID string
	version     int64
}

// GeoCellPartitionAssigner assigns cells to partitions by longest matching
// geohash prefix.
type GeoCellPartitionAssigner struct {
	mu sync.RWMutex

	opts         AssignerOptions
	partitions   map[string]*Partition
	partitionSeq []string
	prefixOwners map[string]string
	events       map[string]Event
}

// NewGeoCellPartitionAssigner builds an empty assigner.
func NewGeoCellPartitionAssigner(opts AssignerOptions) (*GeoCellPartitionAssigner, error) {
	if opts.CellDigits < 1 || opts.CellDigits > 12 ||
		opts.MinPrefixLen < 1 || opts.MinPrefixLen > opts.CellDigits ||
		opts.MaxPrefixes <= 0 {
		return nil, ErrInvalidOptions
	}

	return &GeoCellPartitionAssigner{
		opts:         opts,
		partitions:   make(map[string]*Partition),
		prefixOwners: make(map[string]string),
		events:       make(map[string]Event),
	}, nil
}

// EncodeCell encodes one coordinate into a fixed length cell string.
func (a *GeoCellPartitionAssigner) EncodeCell(lat, lon float64) (string, error) {
	return a.encodeCell(lat, lon)
}

func (a *GeoCellPartitionAssigner) encodeCell(lat, lon float64) (string, error) {
	if math.IsNaN(lat) || math.IsNaN(lon) ||
		math.IsInf(lat, 0) || math.IsInf(lon, 0) ||
		lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return "", ErrInvalidCoordinate
	}

	latMin, latMax := -90.0, 90.0
	lonMin, lonMax := -180.0, 180.0
	cell := make([]byte, 0, a.opts.CellDigits)
	even := true
	bit := 0
	value := 0

	for len(cell) < a.opts.CellDigits {
		if even {
			mid := (lonMin + lonMax) / 2
			if lon >= mid {
				value = value<<1 | 1
				lonMin = mid
			} else {
				value <<= 1
				lonMax = mid
			}
		} else {
			mid := (latMin + latMax) / 2
			if lat >= mid {
				value = value<<1 | 1
				latMin = mid
			} else {
				value <<= 1
				latMax = mid
			}
		}
		even = !even
		bit++
		if bit == 5 {
			cell = append(cell, geohashBase32[value])
			bit = 0
			value = 0
		}
	}

	return string(cell), nil
}

// AddPartition creates one partition in the planned state.
func (a *GeoCellPartitionAssigner) AddPartition(partitionID string) (Partition, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if _, exists := a.partitions[partitionID]; exists {
		return Partition{}, ErrPartitionExists
	}

	partition := &Partition{
		ID:    partitionID,
		State: PartitionPlanned,
	}
	a.partitions[partitionID] = partition
	a.partitionSeq = append(a.partitionSeq, partitionID)
	return copyPartition(partition), nil
}

// ActivatePartition moves a planned partition into service.
func (a *GeoCellPartitionAssigner) ActivatePartition(partitionID string) (Partition, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	partition, exists := a.partitions[partitionID]
	if !exists {
		return Partition{}, ErrPartitionNotFound
	}
	if partition.State == PartitionActive {
		return copyPartition(partition), nil
	}
	if partition.State != PartitionPlanned {
		return Partition{}, ErrPartitionNotActive
	}

	partition.State = PartitionActive
	partition.Version = 1
	return copyPartition(partition), nil
}

// RetirePartition retires a partition that no longer owns prefixes.
func (a *GeoCellPartitionAssigner) RetirePartition(partitionID string) (Partition, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	partition, exists := a.partitions[partitionID]
	if !exists {
		return Partition{}, ErrPartitionNotFound
	}
	if partition.PrefixCount > 0 {
		return Partition{}, ErrPartitionHasPrefixes
	}
	if partition.State == PartitionRetired {
		return copyPartition(partition), nil
	}

	partition.State = PartitionRetired
	return copyPartition(partition), nil
}

// AssignPrefix gives one prefix to an active partition.
func (a *GeoCellPartitionAssigner) AssignPrefix(prefix, partitionID string) (PrefixAssignment, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !a.validPrefix(prefix) {
		return PrefixAssignment{}, ErrInvalidPrefix
	}
	partition, exists := a.partitions[partitionID]
	if !exists {
		return PrefixAssignment{}, ErrPartitionNotFound
	}
	if partition.State != PartitionActive {
		return PrefixAssignment{}, ErrPartitionNotActive
	}
	if _, assigned := a.prefixOwners[prefix]; assigned {
		return PrefixAssignment{}, ErrPrefixAssigned
	}
	if partition.PrefixCount >= a.opts.MaxPrefixes {
		return PrefixAssignment{}, ErrPrefixCapacity
	}

	a.prefixOwners[prefix] = partitionID
	partition.PrefixCount++
	partition.Version++
	return PrefixAssignment{
		Prefix:      prefix,
		PartitionID: partitionID,
		Version:     partition.Version,
	}, nil
}

// ExpandPrefix assigns a more specific child prefix under the same partition.
func (a *GeoCellPartitionAssigner) ExpandPrefix(prefix, partitionID string) (PrefixAssignment, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !a.validPrefix(prefix) {
		return PrefixAssignment{}, ErrInvalidPrefix
	}
	partition, exists := a.partitions[partitionID]
	if !exists {
		return PrefixAssignment{}, ErrPartitionNotFound
	}
	if partition.State != PartitionActive {
		return PrefixAssignment{}, ErrPartitionNotActive
	}
	if _, assigned := a.prefixOwners[prefix]; assigned {
		return PrefixAssignment{}, ErrPrefixAssigned
	}
	if partition.PrefixCount >= a.opts.MaxPrefixes {
		return PrefixAssignment{}, ErrPrefixCapacity
	}

	hasParent := false
	for parent, owner := range a.prefixOwners {
		if owner == partitionID && len(parent) < len(prefix) && strings.HasPrefix(prefix, parent) {
			hasParent = true
			break
		}
	}
	if !hasParent {
		return PrefixAssignment{}, ErrNoParentPrefix
	}

	a.prefixOwners[prefix] = partitionID
	partition.PrefixCount++
	partition.Version++
	return PrefixAssignment{
		Prefix:      prefix,
		PartitionID: partitionID,
		Version:     partition.Version,
	}, nil
}

// MigratePrefix moves one assigned prefix to another active partition.
func (a *GeoCellPartitionAssigner) MigratePrefix(prefix, toPartitionID string) (Migration, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !a.validPrefix(prefix) {
		return Migration{}, ErrInvalidPrefix
	}
	fromPartitionID, assigned := a.prefixOwners[prefix]
	if !assigned {
		return Migration{}, ErrPrefixNotAssigned
	}
	toPartition, exists := a.partitions[toPartitionID]
	if !exists {
		return Migration{}, ErrPartitionNotFound
	}
	if fromPartitionID == toPartitionID {
		return Migration{}, ErrSamePartition
	}
	if toPartition.State != PartitionActive {
		return Migration{}, ErrPartitionNotActive
	}
	fromPartition, exists := a.partitions[fromPartitionID]
	if !exists {
		return Migration{}, ErrPartitionNotFound
	}
	if toPartition.PrefixCount >= a.opts.MaxPrefixes {
		return Migration{}, ErrPrefixCapacity
	}

	fromPartition.PrefixCount--
	fromPartition.Version++
	toPartition.PrefixCount++
	toPartition.Version++
	a.prefixOwners[prefix] = toPartitionID

	return Migration{
		Prefix:        prefix,
		FromPartition: fromPartitionID,
		ToPartition:   toPartitionID,
		FromVersion:   fromPartition.Version,
		ToVersion:     toPartition.Version,
	}, nil
}

// AssignPartition resolves one point to its single partition.
func (a *GeoCellPartitionAssigner) AssignPartition(lat, lon float64) (CellAssignment, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	cell, err := a.encodeCell(lat, lon)
	if err != nil {
		return CellAssignment{}, err
	}
	matches := a.matchesLocked(cell)
	if len(matches) == 0 {
		return CellAssignment{}, ErrNoPartitionMatch
	}

	top := matches[0]
	return CellAssignment{
		Cell:             cell,
		Prefix:           top.prefix,
		PartitionID:      top.partitionID,
		PartitionVersion: top.version,
	}, nil
}

// RecordEvent stores one point with the partition version valid at arrival.
func (a *GeoCellPartitionAssigner) RecordEvent(eventID string, lat, lon float64, at int64) (Event, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if _, exists := a.events[eventID]; exists {
		return Event{}, ErrEventExists
	}

	cell, err := a.encodeCell(lat, lon)
	if err != nil {
		return Event{}, err
	}
	matches := a.matchesLocked(cell)
	if len(matches) == 0 {
		return Event{}, ErrNoPartitionMatch
	}

	top := matches[0]
	event := Event{
		ID:               eventID,
		Cell:             cell,
		PartitionID:      top.partitionID,
		PartitionVersion: top.version,
		At:               at,
	}
	a.events[eventID] = event
	return event, nil
}

// AggregateByPartition groups recorded events by partition and frozen version.
func (a *GeoCellPartitionAssigner) AggregateByPartition() ([]AggregateRow, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	counts := make(map[aggregateKey]int64)
	for _, event := range a.events {
		key := aggregateKey{
			partitionID: event.PartitionID,
			version:     event.PartitionVersion,
		}
		counts[key]++
	}

	rows := make([]AggregateRow, 0, len(counts))
	for key, count := range counts {
		rows = append(rows, AggregateRow{
			PartitionID:      key.partitionID,
			PartitionVersion: key.version,
			Count:            count,
		})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].PartitionID != rows[j].PartitionID {
			return rows[i].PartitionID < rows[j].PartitionID
		}
		return rows[i].PartitionVersion < rows[j].PartitionVersion
	})
	return rows, nil
}

// ExplainCell reports the whole matching prefix chain of one point.
func (a *GeoCellPartitionAssigner) ExplainCell(lat, lon float64) (CellExplanation, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	cell, err := a.encodeCell(lat, lon)
	if err != nil {
		return CellExplanation{}, err
	}
	matches := a.matchesLocked(cell)
	if len(matches) == 0 {
		return CellExplanation{}, ErrNoPartitionMatch
	}

	prefixes := make([]string, len(matches))
	for i, match := range matches {
		prefixes[i] = match.prefix
	}
	top := matches[0]
	return CellExplanation{
		Cell:             cell,
		Prefix:           top.prefix,
		PartitionID:      top.partitionID,
		PartitionVersion: top.version,
		MatchedPrefixes:  prefixes,
	}, nil
}

// ListPartitions returns every partition in creation order.
func (a *GeoCellPartitionAssigner) ListPartitions() []Partition {
	a.mu.RLock()
	defer a.mu.RUnlock()

	partitions := make([]Partition, 0, len(a.partitionSeq))
	for _, partitionID := range a.partitionSeq {
		partitions = append(partitions, copyPartition(a.partitions[partitionID]))
	}
	return partitions
}

// GetPartitionVersion returns the current version of one partition.
func (a *GeoCellPartitionAssigner) GetPartitionVersion(partitionID string) (int64, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	partition, exists := a.partitions[partitionID]
	if !exists {
		return 0, ErrPartitionNotFound
	}
	return partition.Version, nil
}

func (a *GeoCellPartitionAssigner) validPrefix(prefix string) bool {
	if len(prefix) < a.opts.MinPrefixLen || len(prefix) > a.opts.CellDigits {
		return false
	}
	for i := 0; i < len(prefix); i++ {
		ch := prefix[i]
		if (ch < 'a' || ch > 'z') && (ch < '0' || ch > '9') {
			return false
		}
	}
	return true
}

// matchesLocked returns every assigned prefix matching the cell. The ordering
// is deterministic: longest prefix first, then lexicographically smaller
// prefix, then smaller partition ID. Equal-length geohash prefixes are
// disjoint, so the latter two rules only make malformed/ambiguous input stable.
func (a *GeoCellPartitionAssigner) matchesLocked(cell string) []matchedPrefix {
	matches := make([]matchedPrefix, 0, a.opts.CellDigits)
	for prefix, partitionID := range a.prefixOwners {
		if !strings.HasPrefix(cell, prefix) {
			continue
		}
		partition, exists := a.partitions[partitionID]
		if !exists {
			continue
		}
		matches = append(matches, matchedPrefix{
			prefix:      prefix,
			partitionID: partitionID,
			version:     partition.Version,
		})
	}
	sort.Slice(matches, func(i, j int) bool {
		if len(matches[i].prefix) != len(matches[j].prefix) {
			return len(matches[i].prefix) > len(matches[j].prefix)
		}
		if matches[i].prefix != matches[j].prefix {
			return matches[i].prefix < matches[j].prefix
		}
		return matches[i].partitionID < matches[j].partitionID
	})
	return matches
}

func copyPartition(partition *Partition) Partition {
	if partition == nil {
		return Partition{}
	}
	return *partition
}
