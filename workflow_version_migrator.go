package task

import "errors"

var (
	errNotImplemented = errors.New("workflow version migrator: not implemented")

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
type WorkflowVersionMigrator struct {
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

// PublishVersion publishes one workflow definition version.
func (m *WorkflowVersionMigrator) PublishVersion(definitionID string, version int, nodes []string) error {
	return errNotImplemented
}

// PinDefinition creates one instance pinned to a published version.
func (m *WorkflowVersionMigrator) PinDefinition(instanceID, definitionID string, version int) (Instance, error) {
	return Instance{}, errNotImplemented
}

// GetInstanceVersion returns the pinned version of one instance.
func (m *WorkflowVersionMigrator) GetInstanceVersion(instanceID string) (Instance, error) {
	return Instance{}, errNotImplemented
}

// MapNode registers one old node to new node mapping.
func (m *WorkflowVersionMigrator) MapNode(instanceID, fromNode, toNode string) error {
	return errNotImplemented
}

// ListGaps lists the old nodes that have no usable mapping.
func (m *WorkflowVersionMigrator) ListGaps(instanceID string) ([]string, error) {
	return nil, errNotImplemented
}

// Migrate starts one migration of an instance to the latest published version.
func (m *WorkflowVersionMigrator) Migrate(instanceID string) (MigrationReport, error) {
	return MigrationReport{}, errNotImplemented
}

// SealOldVersion finalizes the in-flight migration and seals the old record.
func (m *WorkflowVersionMigrator) SealOldVersion(instanceID string) (Instance, error) {
	return Instance{}, errNotImplemented
}

// AbortMigration cancels the in-flight migration without changing the version.
func (m *WorkflowVersionMigrator) AbortMigration(instanceID string) error {
	return errNotImplemented
}

// ExplainMapping explains where one old node of an instance goes.
func (m *WorkflowVersionMigrator) ExplainMapping(instanceID, node string) (MappingExplanation, error) {
	return MappingExplanation{}, errNotImplemented
}

// Records lists the version records of one instance.
func (m *WorkflowVersionMigrator) Records(instanceID string) ([]VersionRecord, error) {
	return nil, errNotImplemented
}

// AmendRecord rewrites the nodes of one unsealed version record.
func (m *WorkflowVersionMigrator) AmendRecord(instanceID string, version int, nodes []string) error {
	return errNotImplemented
}
