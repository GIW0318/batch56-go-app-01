package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	ErrInvalidDefinition   = errors.New("invalid workflow definition")
	ErrInvalidVersion      = errors.New("invalid workflow version")
	ErrVersionExists       = errors.New("workflow version already exists")
	ErrVersionOrder        = errors.New("workflow version must increase")
	ErrInvalidInstance     = errors.New("invalid workflow instance")
	ErrInstanceExists      = errors.New("workflow instance already exists")
	ErrInstanceNotFound    = errors.New("workflow instance not found")
	ErrVersionNotFound     = errors.New("workflow version not found")
	ErrUnknownNode         = errors.New("unknown workflow node")
	ErrMappingIncomplete   = errors.New("node mapping is incomplete")
	ErrMigrationInFlight   = errors.New("a migration is already in flight")
	ErrNoMigrationInFlight = errors.New("no migration in flight")
	ErrAlreadyLatest       = errors.New("instance already runs the latest version")
	ErrTooManyNodes        = errors.New("migration exceeds its node limit")
	ErrRecordNotFound      = errors.New("version record not found")
	ErrRecordSealed        = errors.New("version record is sealed")
)

const (
	stateActive    = "active"
	stateMigrating = "migrating"
)

// Version is one published workflow definition version.
type Version struct {
	DefinitionID string
	Version      int
	Nodes        []string
}

// Instance is one workflow instance pinned to a definition version.
type Instance struct {
	ID            string
	DefinitionID  string
	Version       int
	Nodes         []string
	State         string
	TargetVersion int
}

// VersionRecord is one immutable version record of an instance.
type VersionRecord struct {
	InstanceID string
	Version    int
	Nodes      []string
	Sealed     bool
}

// MappingExplanation explains where one old node goes.
type MappingExplanation struct {
	FromNode string
	ToNode   string
	Status   string
}

// MigrationReport describes one migration attempt.
type MigrationReport struct {
	InstanceID  string
	FromVersion int
	ToVersion   int
	Complete    bool
	Gaps        []string
	MappedNodes int
	State       string
}

// MigrationPolicy bounds one migration request.
type MigrationPolicy struct {
	MaxNodesPerMigration int
}

type definitionRecord struct {
	versions map[int]Version
	latest   int
}

type instanceRecord struct {
	ID           string
	DefinitionID string
	Version      int
	Nodes        []string
	State        string
	Target       int
}

// WorkflowVersionMigrator owns definitions, instances and version records.
//
// Every public method is serialized by one mutex. The lock covers the whole
// check-and-transition of a migration start, so concurrent Migrate calls on
// the same instance can never both enter the migrating state.
type WorkflowVersionMigrator struct {
	mu        sync.Mutex
	policy    MigrationPolicy
	defs      map[string]*definitionRecord
	instances map[string]*instanceRecord
	mappings  map[string]map[string]string
	records   map[string][]VersionRecord
}

// NewWorkflowVersionMigrator builds an empty migrator with the given policy.
func NewWorkflowVersionMigrator(policy MigrationPolicy) *WorkflowVersionMigrator {
	return &WorkflowVersionMigrator{
		policy:    policy,
		defs:      make(map[string]*definitionRecord),
		instances: make(map[string]*instanceRecord),
		mappings:  make(map[string]map[string]string),
		records:   make(map[string][]VersionRecord),
	}
}

// PublishVersion publishes one workflow definition version. Versions start at
// 1 and only move forward: a repeat is ErrVersionExists and a regression is
// ErrVersionOrder. The published node list is stored as a snapshot and must
// be non-empty with unique node names.
func (m *WorkflowVersionMigrator) PublishVersion(definitionID string, version int, nodes []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if definitionID == "" {
		return ErrInvalidDefinition
	}
	if err := validateNodeList(nodes); err != nil {
		return err
	}
	if version < 1 {
		return ErrInvalidVersion
	}

	def := m.defs[definitionID]
	if def == nil {
		def = &definitionRecord{versions: make(map[int]Version)}
		m.defs[definitionID] = def
	}
	if _, exists := def.versions[version]; exists {
		return ErrVersionExists
	}
	if version < def.latest {
		return ErrVersionOrder
	}

	snapshot := cloneStrings(nodes)
	def.versions[version] = Version{
		DefinitionID: definitionID,
		Version:      version,
		Nodes:        snapshot,
	}
	if version > def.latest {
		def.latest = version
	}
	return nil
}

// PinDefinition creates one instance pinned to a published version and takes
// that version's node snapshot. Later publications never move the instance.
func (m *WorkflowVersionMigrator) PinDefinition(instanceID, definitionID string, version int) (Instance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if instanceID == "" {
		return Instance{}, ErrInvalidInstance
	}
	def := m.defs[definitionID]
	if def == nil {
		return Instance{}, ErrVersionNotFound
	}
	pinned, ok := def.versions[version]
	if !ok {
		return Instance{}, ErrVersionNotFound
	}
	if _, exists := m.instances[instanceID]; exists {
		return Instance{}, ErrInstanceExists
	}

	nodes := cloneStrings(pinned.Nodes)
	inst := &instanceRecord{
		ID:           instanceID,
		DefinitionID: definitionID,
		Version:      version,
		Nodes:        nodes,
		State:        stateActive,
	}
	m.instances[instanceID] = inst
	m.mappings[instanceID] = make(map[string]string)
	// The pinned version's original record is born unsealed; Migrate seals it
	// once a migration is actually started.
	m.records[instanceID] = []VersionRecord{{
		InstanceID: instanceID,
		Version:    version,
		Nodes:      cloneStrings(nodes),
		Sealed:     false,
	}}
	return m.instanceSnapshotLocked(inst), nil
}

// GetInstanceVersion returns a copy of one instance's current state.
func (m *WorkflowVersionMigrator) GetInstanceVersion(instanceID string) (Instance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	inst := m.instances[instanceID]
	if inst == nil {
		return Instance{}, ErrInstanceNotFound
	}
	return m.instanceSnapshotLocked(inst), nil
}

// MapNode registers one old node (from the instance's pinned version) to a
// new node (of the latest published version). Re-registering an old node
// replaces the previous target.
func (m *WorkflowVersionMigrator) MapNode(instanceID, fromNode, toNode string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	inst := m.instances[instanceID]
	if inst == nil {
		return ErrInstanceNotFound
	}
	current := m.versionLocked(inst.DefinitionID, inst.Version)
	if !containsString(current.Nodes, fromNode) {
		return ErrUnknownNode
	}
	latest := m.latestVersionLocked(inst.DefinitionID)
	if !containsString(latest.Nodes, toNode) {
		return ErrUnknownNode
	}
	if m.mappings[instanceID] == nil {
		m.mappings[instanceID] = make(map[string]string)
	}
	m.mappings[instanceID][fromNode] = toNode
	return nil
}

// ListGaps lists the pinned-version old nodes that have no usable mapping, in
// the order in which the old version declares them.
func (m *WorkflowVersionMigrator) ListGaps(instanceID string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	inst := m.instances[instanceID]
	if inst == nil {
		return nil, ErrInstanceNotFound
	}
	return m.gapsLocked(inst), nil
}

// Migrate starts one migration of an instance to the latest published version.
// The mapping must be complete and the node count within policy; otherwise no
// state or record is changed and the full gap list is returned on the report.
// On success the instance enters migrating and its old record is sealed.
func (m *WorkflowVersionMigrator) Migrate(instanceID string) (MigrationReport, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	inst := m.instances[instanceID]
	if inst == nil {
		return MigrationReport{InstanceID: instanceID}, ErrInstanceNotFound
	}

	report := MigrationReport{
		InstanceID:  instanceID,
		FromVersion: inst.Version,
		State:       inst.State,
	}

	// Serialized in-flight guard: only the first caller can pass this point.
	if inst.State == stateMigrating {
		return report, ErrMigrationInFlight
	}

	def := m.defs[inst.DefinitionID]
	report.ToVersion = def.latest

	if inst.Version == def.latest {
		return report, ErrAlreadyLatest
	}

	if m.policy.MaxNodesPerMigration > 0 && len(inst.Nodes) > m.policy.MaxNodesPerMigration {
		report.Gaps = m.gapsLocked(inst)
		report.MappedNodes = m.mappedCountLocked(inst)
		return report, ErrTooManyNodes
	}

	gaps := m.gapsLocked(inst)
	report.MappedNodes = len(inst.Nodes) - len(gaps)
	if len(gaps) > 0 {
		// No half migration: stay on the original version, touch no record.
		report.Complete = false
		report.Gaps = gaps
		return report, ErrMappingIncomplete
	}

	inst.State = stateMigrating
	inst.Target = def.latest
	m.sealVersionRecordLocked(instanceID, inst.Version)

	report.Complete = true
	report.Gaps = []string{}
	report.MappedNodes = len(inst.Nodes)
	report.State = stateMigrating
	return report, nil
}

// SealOldVersion finalizes the in-flight migration: it writes the target
// version's new record from the published target node snapshot and moves the
// instance onto the new version with those nodes. The old record stays sealed.
func (m *WorkflowVersionMigrator) SealOldVersion(instanceID string) (Instance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	inst := m.instances[instanceID]
	if inst == nil {
		return Instance{}, ErrInstanceNotFound
	}
	if inst.State != stateMigrating {
		return Instance{}, ErrNoMigrationInFlight
	}

	def := m.defs[inst.DefinitionID]
	target, ok := def.versions[inst.Target]
	if !ok {
		return Instance{}, ErrVersionNotFound
	}

	// The instance advances onto the target published version: its node set
	// is the target version snapshot (e.g. a merged-away node disappears),
	// while the registered mapping records how every old node was routed.
	newNodes := cloneStrings(target.Nodes)

	// The target record is created exactly once, at finalization. The state
	// transition below makes a second Seal fail with ErrNoMigrationInFlight.
	m.records[instanceID] = append(m.records[instanceID], VersionRecord{
		InstanceID: instanceID,
		Version:    inst.Target,
		Nodes:      cloneStrings(newNodes),
		Sealed:     false,
	})

	inst.Version = inst.Target
	inst.Nodes = cloneStrings(newNodes)
	inst.State = stateActive
	inst.Target = 0

	return m.instanceSnapshotLocked(inst), nil
}

// AbortMigration cancels the in-flight migration and returns the instance to
// active on its original version. The old record remains sealed and the
// registered mappings are retained for a later retry.
func (m *WorkflowVersionMigrator) AbortMigration(instanceID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	inst := m.instances[instanceID]
	if inst == nil {
		return ErrInstanceNotFound
	}
	if inst.State != stateMigrating {
		return ErrNoMigrationInFlight
	}

	inst.State = stateActive
	inst.Target = 0
	// inst.Version and inst.Nodes are untouched; the sealed old record and
	// m.mappings[instanceID] are intentionally preserved.
	return nil
}

// ExplainMapping explains one pinned old node: its mapped target, or a gap
// status meaning the node stays on the original version. This is a pure read
// and never changes migration state.
func (m *WorkflowVersionMigrator) ExplainMapping(instanceID, node string) (MappingExplanation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	inst := m.instances[instanceID]
	if inst == nil {
		return MappingExplanation{}, ErrInstanceNotFound
	}
	if !containsString(inst.Nodes, node) {
		return MappingExplanation{}, ErrUnknownNode
	}

	explanation := MappingExplanation{FromNode: node}
	if target, ok := m.mappings[instanceID][node]; ok && target != "" {
		explanation.ToNode = target
		explanation.Status = "mapped"
		return explanation, nil
	}
	explanation.Status = "gap"
	return explanation, nil
}

// Records returns deep copies of all version records of one instance, ordered
// by version number. Sealed records are immutable history.
func (m *WorkflowVersionMigrator) Records(instanceID string) ([]VersionRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.instances[instanceID] == nil {
		return nil, ErrInstanceNotFound
	}
	source := m.records[instanceID]
	records := make([]VersionRecord, 0, len(source))
	for _, record := range source {
		records = append(records, VersionRecord{
			InstanceID: record.InstanceID,
			Version:    record.Version,
			Nodes:      cloneStrings(record.Nodes),
			Sealed:     record.Sealed,
		})
	}
	sort.SliceStable(records, func(i, j int) bool {
		return records[i].Version < records[j].Version
	})
	return records, nil
}

// AmendRecord rewrites the nodes of one unsealed record. A sealed record is
// permanent audit history and returns ErrRecordSealed; an unknown version
// returns ErrRecordNotFound.
func (m *WorkflowVersionMigrator) AmendRecord(instanceID string, version int, nodes []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.instances[instanceID] == nil {
		return ErrInstanceNotFound
	}
	records := m.records[instanceID]
	for i := range records {
		if records[i].Version != version {
			continue
		}
		if records[i].Sealed {
			return ErrRecordSealed
		}
		records[i].Nodes = cloneStrings(nodes)
		return nil
	}
	return ErrRecordNotFound
}

func (m *WorkflowVersionMigrator) instanceSnapshotLocked(inst *instanceRecord) Instance {
	return Instance{
		ID:            inst.ID,
		DefinitionID:  inst.DefinitionID,
		Version:       inst.Version,
		Nodes:         cloneStrings(inst.Nodes),
		State:         inst.State,
		TargetVersion: inst.Target,
	}
}

func (m *WorkflowVersionMigrator) versionLocked(definitionID string, version int) Version {
	def := m.defs[definitionID]
	if def == nil {
		return Version{}
	}
	return def.versions[version]
}

func (m *WorkflowVersionMigrator) latestVersionLocked(definitionID string) Version {
	def := m.defs[definitionID]
	if def == nil || def.latest == 0 {
		return Version{}
	}
	return def.versions[def.latest]
}

func (m *WorkflowVersionMigrator) gapsLocked(inst *instanceRecord) []string {
	gaps := make([]string, 0)
	mappings := m.mappings[inst.ID]
	for _, node := range inst.Nodes {
		target, registered := mappings[node]
		if !registered || target == "" {
			gaps = append(gaps, node)
		}
	}
	return gaps
}

func (m *WorkflowVersionMigrator) mappedCountLocked(inst *instanceRecord) int {
	mappings := m.mappings[inst.ID]
	count := 0
	for _, node := range inst.Nodes {
		if target, registered := mappings[node]; registered && target != "" {
			count++
		}
	}
	return count
}

func (m *WorkflowVersionMigrator) sealVersionRecordLocked(instanceID string, version int) {
	records := m.records[instanceID]
	for i := range records {
		if records[i].Version == version {
			records[i].Sealed = true
		}
	}
}

func validateNodeList(nodes []string) error {
	if len(nodes) == 0 {
		return ErrInvalidDefinition
	}
	seen := make(map[string]struct{}, len(nodes))
	for _, node := range nodes {
		if _, duplicate := seen[node]; duplicate {
			return ErrInvalidDefinition
		}
		seen[node] = struct{}{}
	}
	return nil
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}
