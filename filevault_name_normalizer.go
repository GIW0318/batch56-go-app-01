package task

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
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

const (
	identityKeyPrefix = "key-"
	nameSuffixSep     = "~"
	suffixHashLength  = 12

	// conflictReason is the stable explanation attached to every real
	// same-key conflict report.
	conflictReason = "multiple uploads share one identity key; the lowest upload sequence keeps the name and all other uploads receive deterministic display-name suffixes"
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

// uploadRef is the idempotency identity of one concrete upload: a namespace,
// the identity key it targets and its upload sequence. Repeating the same
// upload returns the same FileObject instead of creating a second record.
type uploadRef struct {
	namespace   string
	identityKey string
	uploadSeq   int64
}

// FilevaultNameNormalizer maps names to identity keys under per-namespace
// policies and keeps at most one object per key.
type FilevaultNameNormalizer struct {
	mu       sync.Mutex
	policies map[string]NamePolicy
	objects  map[string]FileObject
	order    []string
	nextID   int64
	uploads  map[uploadRef]string
}

// NewFilevaultNameNormalizer builds a normalizer for the supplied namespaces.
func NewFilevaultNameNormalizer(policies map[string]NamePolicy) (*FilevaultNameNormalizer, error) {
	copied := make(map[string]NamePolicy, len(policies))
	for namespace, policy := range policies {
		if err := validatePolicy(policy); err != nil {
			return nil, fmt.Errorf("%w: namespace %q", err, namespace)
		}
		copied[namespace] = policy
	}
	return &FilevaultNameNormalizer{
		policies: copied,
		objects:  make(map[string]FileObject),
		uploads:  make(map[uploadRef]string),
	}, nil
}

func validatePolicy(policy NamePolicy) error {
	if policy.MaxObjects < 0 {
		return ErrInvalidPolicy
	}
	return nil
}

// Normalize returns the canonical name form of the given namespace policy.
func (v *FilevaultNameNormalizer) Normalize(namespace, name string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	policy, ok := v.policies[namespace]
	if !ok {
		return "", ErrUnknownNamespace
	}
	return canonicalName(policy, name)
}

// ReserveName registers a name for an upload sequence and resolves any
// conflict on the resulting identity key.
func (v *FilevaultNameNormalizer) ReserveName(namespace, name string, uploadSeq int64) (FileObject, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	if uploadSeq <= 0 {
		return FileObject{}, ErrInvalidUploadSeq
	}
	policy, ok := v.policies[namespace]
	if !ok {
		return FileObject{}, ErrUnknownNamespace
	}
	canonical, err := canonicalName(policy, name)
	if err != nil {
		return FileObject{}, err
	}
	identityKey := makeIdentityKey(namespace, canonical)
	ref := uploadRef{namespace: namespace, identityKey: identityKey, uploadSeq: uploadSeq}

	// A retried upload is idempotent: return the record already registered
	// for this exact namespace/key/sequence without appending another object.
	if existingID, ok := v.uploads[ref]; ok {
		return v.objects[existingID], nil
	}

	// The per-namespace entry cap is a hard boundary: reject before inserting
	// anything and never evict or overwrite existing objects.
	if v.countObjectsLocked(namespace) >= policy.MaxObjects {
		return FileObject{}, ErrDirFull
	}

	v.nextID++
	objectID := fmt.Sprintf("obj-%d", v.nextID)
	object := FileObject{
		ID:          objectID,
		Namespace:   namespace,
		BaseName:    canonical,
		DisplayName: canonical,
		IdentityKey: identityKey,
		UploadSeq:   uploadSeq,
		State:       NameStateOccupied,
	}
	v.objects[objectID] = object
	v.order = append(v.order, objectID)
	v.uploads[ref] = objectID

	// Resolve the whole key group so the single-keeper rule and the
	// deterministic suffixes hold regardless of lock acquisition order.
	v.reconcileKeyLocked(namespace, identityKey)
	return v.objects[objectID], nil
}

// ResolveConflict recomputes the keeper among all objects sharing an identity
// key and returns the report.
func (v *FilevaultNameNormalizer) ResolveConflict(namespace, identityKey string) (ConflictReport, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	if _, ok := v.policies[namespace]; !ok {
		return ConflictReport{}, ErrUnknownNamespace
	}
	members := v.membersLocked(namespace, identityKey)
	if len(members) == 0 {
		return ConflictReport{}, ErrObjectNotFound
	}

	v.reconcileKeyLocked(namespace, identityKey)
	members = v.membersLocked(namespace, identityKey)
	return buildConflictReport(namespace, identityKey, members), nil
}

// Rename changes the display name only.
func (v *FilevaultNameNormalizer) Rename(objectID, display string) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	object, ok := v.objects[objectID]
	if !ok {
		return ErrObjectNotFound
	}
	object.DisplayName = display
	v.objects[objectID] = object
	return nil
}

// ListByKey lists the objects that hold an identity key, ordered by upload
// sequence.
func (v *FilevaultNameNormalizer) ListByKey(namespace, identityKey string) []FileObject {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.membersLocked(namespace, identityKey)
}

// GetPolicy returns the policy declared for a namespace.
func (v *FilevaultNameNormalizer) GetPolicy(namespace string) (NamePolicy, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	policy, ok := v.policies[namespace]
	return policy, ok
}

// ExplainConflict explains the conflict found for a raw name in a namespace.
// It returns false when the name normalises to a key held by zero or one
// object, i.e. when there is no conflict.
func (v *FilevaultNameNormalizer) ExplainConflict(namespace, name string) (ConflictReport, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()

	policy, ok := v.policies[namespace]
	if !ok {
		return ConflictReport{}, false
	}
	canonical, err := canonicalName(policy, name)
	if err != nil {
		return ConflictReport{}, false
	}
	identityKey := makeIdentityKey(namespace, canonical)
	members := v.membersLocked(namespace, identityKey)
	if len(members) < 2 {
		return ConflictReport{}, false
	}
	return buildConflictReport(namespace, identityKey, members), true
}

// ReleaseName removes an object and frees the name it held.
func (v *FilevaultNameNormalizer) ReleaseName(objectID string) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	object, ok := v.objects[objectID]
	if !ok {
		return ErrObjectNotFound
	}
	delete(v.objects, objectID)
	delete(v.uploads, uploadRef{
		namespace:   object.Namespace,
		identityKey: object.IdentityKey,
		uploadSeq:   object.UploadSeq,
	})
	v.removeFromOrderLocked(objectID)

	// Promote the next-lowest sequence if the released object was the
	// keeper, keeping exactly one occupant per key.
	v.reconcileKeyLocked(object.Namespace, object.IdentityKey)
	return nil
}

// IdentityKey returns the identity key recorded for an object.
func (v *FilevaultNameNormalizer) IdentityKey(objectID string) (string, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	object, ok := v.objects[objectID]
	if !ok {
		return "", false
	}
	return object.IdentityKey, true
}

// UpdatePolicy replaces the policy of a namespace for later comparisons.
// Existing objects keep their identity keys and are never recomputed.
func (v *FilevaultNameNormalizer) UpdatePolicy(namespace string, policy NamePolicy) error {
	if err := validatePolicy(policy); err != nil {
		return err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.policies[namespace] = policy
	return nil
}

// Objects lists every object registered in a namespace in registration order.
func (v *FilevaultNameNormalizer) Objects(namespace string) []FileObject {
	v.mu.Lock()
	defer v.mu.Unlock()
	objects := make([]FileObject, 0, len(v.order))
	for _, objectID := range v.order {
		object, ok := v.objects[objectID]
		if !ok || object.Namespace != namespace {
			continue
		}
		objects = append(objects, object)
	}
	return objects
}

// canonicalName applies exactly the transformations enabled by the policy,
// in the fixed order trim spaces -> fold full-width forms -> lowercase.
func canonicalName(policy NamePolicy, name string) (string, error) {
	if name == "" {
		return "", ErrEmptyName
	}
	canonical := name
	if policy.TrimSpaces {
		canonical = strings.TrimSpace(canonical)
	}
	if policy.FoldWidth {
		canonical = foldFullWidth(canonical)
	}
	if policy.Lowercase {
		canonical = strings.ToLower(canonical)
	}
	if canonical == "" {
		return "", ErrEmptyName
	}
	return canonical, nil
}

// foldFullWidth converts the Unicode full-width/half-width forms used by the
// task (U+3000 ideographic space and U+FF01..U+FF5E full-width ASCII) to
// their ordinary ASCII counterparts.
func foldFullWidth(name string) string {
	var builder strings.Builder
	builder.Grow(len(name))
	for _, r := range name {
		switch {
		case r == '\u3000':
			builder.WriteRune(' ')
		case r >= '\uFF01' && r <= '\uFF5E':
			builder.WriteRune(r - 0xFEE0)
		default:
			builder.WriteRune(r)
		}
	}
	return builder.String()
}

// makeIdentityKey derives the stable, reproducible identity key from the
// namespace and the canonical name. No randomness is involved.
func makeIdentityKey(namespace, canonical string) string {
	sum := sha256.Sum256([]byte(namespace + "\x00" + canonical))
	return identityKeyPrefix + hex.EncodeToString(sum[:])
}

// conflictSuffix derives the deterministic 12-hex suffix fragment from the
// full identity key and the upload sequence.
func conflictSuffix(identityKey string, uploadSeq int64) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%d", identityKey, uploadSeq)))
	return hex.EncodeToString(sum[:])[:suffixHashLength]
}

func suffixedDisplayName(canonical, identityKey string, uploadSeq int64) string {
	return fmt.Sprintf("%s%s%s%s%d", canonical, nameSuffixSep, conflictSuffix(identityKey, uploadSeq), nameSuffixSep, uploadSeq)
}

func (v *FilevaultNameNormalizer) countObjectsLocked(namespace string) int {
	count := 0
	for _, objectID := range v.order {
		object, ok := v.objects[objectID]
		if ok && object.Namespace == namespace {
			count++
		}
	}
	return count
}

func (v *FilevaultNameNormalizer) removeFromOrderLocked(objectID string) {
	for index, current := range v.order {
		if current == objectID {
			v.order = append(v.order[:index], v.order[index+1:]...)
			return
		}
	}
}

// membersLocked returns every active object sharing the namespace and key,
// ordered by upload sequence ascending (ID breaks the rare tie).
func (v *FilevaultNameNormalizer) membersLocked(namespace, identityKey string) []FileObject {
	members := make([]FileObject, 0)
	for _, objectID := range v.order {
		object, ok := v.objects[objectID]
		if !ok || object.Namespace != namespace || object.IdentityKey != identityKey {
			continue
		}
		members = append(members, object)
	}
	sort.SliceStable(members, func(i, j int) bool {
		if members[i].UploadSeq != members[j].UploadSeq {
			return members[i].UploadSeq < members[j].UploadSeq
		}
		return members[i].ID < members[j].ID
	})
	return members
}

// reconcileKeyLocked enforces the single-keeper rule for one identity key:
// the smallest upload sequence keeps the canonical display name and the
// occupied state; every other member is renamed to its deterministic
// key+sequence suffix display.
func (v *FilevaultNameNormalizer) reconcileKeyLocked(namespace, identityKey string) {
	members := v.membersLocked(namespace, identityKey)
	for index, member := range members {
		if index == 0 {
			member.State = NameStateOccupied
			member.DisplayName = member.BaseName
		} else {
			member.State = NameStateRenamed
			member.DisplayName = suffixedDisplayName(member.BaseName, identityKey, member.UploadSeq)
		}
		v.objects[member.ID] = member
	}
}

// buildConflictReport turns sequence-ordered members into the public report.
func buildConflictReport(namespace, identityKey string, members []FileObject) ConflictReport {
	report := ConflictReport{
		Namespace:   namespace,
		IdentityKey: identityKey,
		KeeperID:    members[0].ID,
		RenamedIDs:  make([]string, 0, len(members)-1),
	}
	if len(members) > 1 {
		report.Reason = conflictReason
		for _, member := range members[1:] {
			report.RenamedIDs = append(report.RenamedIDs, member.ID)
		}
	}
	return report
}
