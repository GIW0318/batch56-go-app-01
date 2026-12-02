package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrUnknownNamespace = errors.New("unknown namespace")
	ErrInvalidPolicy    = errors.New("invalid name policy")
	ErrEmptyName        = errors.New("name must not be empty")
	ErrDirFull          = errors.New("namespace reached its entry limit")
	ErrObjectNotFound   = errors.New("object not found")
	ErrInvalidUploadSeq = errors.New("upload sequence must be positive")
)

const (
	NameStateOccupied = "occupied"
	NameStateRenamed  = "renamed"
)

// NamePolicy is the canonicalisation policy declared by one namespace.
type NamePolicy struct {
	Lowercase  bool
	FoldWidth  bool
	TrimSpaces bool
	MaxObjects int
}

// FileObject is one registered name holder inside a namespace. The display
// name can change while the identity key stays with the object.
type FileObject struct {
	ID          string
	Namespace   string
	BaseName    string
	DisplayName string
	IdentityKey string
	UploadSeq   int64
	State       string
}

// ConflictReport explains which object keeps an identity key and which objects
// were moved to a suffixed display name.
type ConflictReport struct {
	Namespace   string
	IdentityKey string
	KeeperID    string
	RenamedIDs  []string
	Reason      string
}

// FilevaultNameNormalizer maps names to identity keys under per-namespace
// policies and keeps at most one object per key.
type FilevaultNameNormalizer struct {
	mu       sync.Mutex
	policies map[string]NamePolicy
	objects  map[string]FileObject
	order    []string
	nextID   int64
}

// NewFilevaultNameNormalizer builds a normalizer for the supplied namespaces.
func NewFilevaultNameNormalizer(policies map[string]NamePolicy) (*FilevaultNameNormalizer, error) {
	return nil, errNotImplemented
}

// Normalize returns the canonical name form of the given namespace policy.
func (v *FilevaultNameNormalizer) Normalize(namespace, name string) (string, error) {
	return "", errNotImplemented
}

// ReserveName registers a name for an upload sequence and resolves any
// conflict on the resulting identity key.
func (v *FilevaultNameNormalizer) ReserveName(namespace, name string, uploadSeq int64) (FileObject, error) {
	return FileObject{}, errNotImplemented
}

// ResolveConflict recomputes the keeper among all objects sharing an identity
// key and returns the report.
func (v *FilevaultNameNormalizer) ResolveConflict(namespace, identityKey string) (ConflictReport, error) {
	return ConflictReport{}, errNotImplemented
}

// Rename changes the display name only.
func (v *FilevaultNameNormalizer) Rename(objectID, display string) error {
	return errNotImplemented
}

// ListByKey lists the objects that hold an identity key, ordered by upload
// sequence.
func (v *FilevaultNameNormalizer) ListByKey(namespace, identityKey string) []FileObject {
	return nil
}

// GetPolicy returns the policy declared for a namespace.
func (v *FilevaultNameNormalizer) GetPolicy(namespace string) (NamePolicy, bool) {
	return NamePolicy{}, false
}

// ExplainConflict explains the conflict found for a raw name in a namespace.
func (v *FilevaultNameNormalizer) ExplainConflict(namespace, name string) (ConflictReport, bool) {
	return ConflictReport{}, false
}

// ReleaseName removes an object and frees the name it held.
func (v *FilevaultNameNormalizer) ReleaseName(objectID string) error {
	return errNotImplemented
}

// IdentityKey returns the identity key recorded for an object.
func (v *FilevaultNameNormalizer) IdentityKey(objectID string) (string, bool) {
	return "", false
}

// UpdatePolicy replaces the policy of a namespace for later comparisons.
func (v *FilevaultNameNormalizer) UpdatePolicy(namespace string, policy NamePolicy) error {
	return errNotImplemented
}

// Objects lists every object registered in a namespace.
func (v *FilevaultNameNormalizer) Objects(namespace string) []FileObject {
	return nil
}
