package task

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"sort"
	"sync"
)

var (
	ErrEmptyObjectID         = errors.New("envelope: empty object id")
	ErrEmptyDataKey          = errors.New("envelope: empty data key")
	ErrObjectExists          = errors.New("envelope: object already wrapped")
	ErrObjectNotFound        = errors.New("envelope: object not found")
	ErrMasterNotFound        = errors.New("envelope: master version not found")
	ErrMasterActive          = errors.New("envelope: master version is still current")
	ErrMasterRetired         = errors.New("envelope: master version already retired")
	ErrMasterInUse           = errors.New("envelope: master version still wraps objects")
	ErrInvalidMasterVersion  = errors.New("envelope: master version must increase")
	ErrObjectVersionConflict = errors.New("envelope: object version does not match")
	ErrInvalidBatchLimit     = errors.New("envelope: invalid rewrap batch limit")
	ErrEnvelopeInvalid       = errors.New("envelope: envelope failed verification")
)

// Envelope is one data-key package together with the master-key version that
// wrapped it and the content version of the object it belongs to.
type Envelope struct {
	ObjectID      string
	MasterVersion int
	ObjectVersion int
	WrappedKey    []byte
	KeyDigest     string
}

type vaultObject struct {
	dataKey      []byte
	version      int
	envelope     Envelope
	recycled     bool
	rewrapResult map[int]Envelope
}

const (
	wrapKeyDomain   = "gsb/batch56-go-app-filevault-07/filevault-envelope/v1"
	derivedKeyBytes = 32
)

// FilevaultEnvelopeRewrap stores per-object data keys wrapped by versioned
// master keys and rewraps stale objects lazily.
type FilevaultEnvelopeRewrap struct {
	mu      sync.Mutex
	current int
	masters map[int][]byte
	retired map[int]bool
	objects map[string]*vaultObject
}

// NewFilevaultEnvelopeRewrap creates a vault whose first master version is 1.
func NewFilevaultEnvelopeRewrap() *FilevaultEnvelopeRewrap {
	return &FilevaultEnvelopeRewrap{
		current: 1,
		masters: map[int][]byte{1: {0x11, 0x22, 0x33, 0x44}},
		retired: make(map[int]bool),
		objects: make(map[string]*vaultObject),
	}
}

// CurrentMaster reports the newest master-key version.
func (v *FilevaultEnvelopeRewrap) CurrentMaster() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.current
}

// WrapKey wraps a fresh data key under the current master version. Every new
// write is therefore always sealed with the newest master version; no code
// path can wrap a new object with an older version.
func (v *FilevaultEnvelopeRewrap) WrapKey(objectID string, dataKey []byte) (Envelope, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	if objectID == "" {
		return Envelope{}, ErrEmptyObjectID
	}
	if len(dataKey) == 0 {
		return Envelope{}, ErrEmptyDataKey
	}
	if _, exists := v.objects[objectID]; exists {
		return Envelope{}, ErrObjectExists
	}

	masterMaterial, ok := v.masters[v.current]
	if !ok {
		return Envelope{}, ErrMasterNotFound
	}

	wrapped, err := sealWithMaster(masterMaterial, v.current, dataKey)
	if err != nil {
		return Envelope{}, ErrEnvelopeInvalid
	}

	env := Envelope{
		ObjectID:      objectID,
		MasterVersion: v.current,
		ObjectVersion: 1,
		WrappedKey:    wrapped,
		KeyDigest:     digestDataKey(dataKey),
	}

	v.objects[objectID] = &vaultObject{
		dataKey:      cloneBytes(dataKey),
		version:      1,
		envelope:     cloneEnvelope(env),
		rewrapResult: make(map[int]Envelope),
	}
	return env, nil
}

// Unwrap opens an envelope using the master version recorded in it. A retired
// version is refused even though its version record is still known.
func (v *FilevaultEnvelopeRewrap) Unwrap(env Envelope) ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	masterMaterial, ok := v.masters[env.MasterVersion]
	if !ok {
		return nil, ErrMasterNotFound
	}
	if v.retired[env.MasterVersion] {
		return nil, ErrMasterRetired
	}

	plaintext, err := openWithMaster(masterMaterial, env.MasterVersion, env.WrappedKey)
	if err != nil {
		return nil, err
	}
	if env.KeyDigest != "" && digestDataKey(plaintext) != env.KeyDigest {
		return nil, ErrEnvelopeInvalid
	}
	return plaintext, nil
}

// RotateMaster introduces a newer master-key version. It only moves forward;
// existing envelopes keep recording their own versions and stay readable.
func (v *FilevaultEnvelopeRewrap) RotateMaster(newVersion int) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	if newVersion <= v.current {
		return ErrInvalidMasterVersion
	}

	material := make([]byte, derivedKeyBytes)
	if _, err := rand.Read(material); err != nil {
		return err
	}
	v.masters[newVersion] = material
	v.current = newVersion
	return nil
}

// RewrapObject moves one object's envelope to the current master version.
//
// The call is idempotent on the supplied expected object version: the first
// call matching the object's current version rewraps exactly once and advances
// the object version; a repeated submission with the same expected version is
// served the original envelope from the idempotency record and creates no
// second package.
func (v *FilevaultEnvelopeRewrap) RewrapObject(objectID string, expectedVersion int) (Envelope, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	obj, ok := v.objects[objectID]
	if !ok {
		return Envelope{}, ErrObjectNotFound
	}
	return v.rewrapExpectedLocked(obj, expectedVersion)
}

// RetireMaster retires a non-current master version only after no object
// (including objects sitting in the recycle bin) is still wrapped by it.
func (v *FilevaultEnvelopeRewrap) RetireMaster(version int) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	if _, ok := v.masters[version]; !ok {
		return ErrMasterNotFound
	}
	if version == v.current {
		return ErrMasterActive
	}
	if v.countWrappedLocked(version) > 0 {
		return ErrMasterInUse
	}
	v.retired[version] = true
	return nil
}

// CountWrapped reports how many objects are still wrapped by one master
// version. Recycled objects are counted until they are purged.
func (v *FilevaultEnvelopeRewrap) CountWrapped(version int) int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.countWrappedLocked(version)
}

// ListStale returns the object ids whose active envelope is not on the
// current master version, sorted ascending. Recycled objects are included.
func (v *FilevaultEnvelopeRewrap) ListStale() []string {
	v.mu.Lock()
	defer v.mu.Unlock()

	stale := make([]string, 0)
	for objectID, obj := range v.objects {
		if obj.envelope.MasterVersion != v.current {
			stale = append(stale, objectID)
		}
	}
	sort.Strings(stale)
	return stale
}

// VerifyEnvelope checks the envelope chain: the recorded master version must
// exist, the wrapped material must authenticate, and the key digest must
// match the data key recovered from the envelope.
func (v *FilevaultEnvelopeRewrap) VerifyEnvelope(env Envelope) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	masterMaterial, ok := v.masters[env.MasterVersion]
	if !ok {
		return ErrMasterNotFound
	}
	plaintext, err := openWithMaster(masterMaterial, env.MasterVersion, env.WrappedKey)
	if err != nil {
		return err
	}
	if env.KeyDigest != "" && digestDataKey(plaintext) != env.KeyDigest {
		return ErrEnvelopeInvalid
	}
	return nil
}

// RewrapBatch rewraps at most limit stale objects in one round. Stale ids are
// processed in ascending order; anything beyond the cap is left for the next
// round. The returned value is the number of objects actually rewrapped.
func (v *FilevaultEnvelopeRewrap) RewrapBatch(limit int) (int, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	if limit <= 0 {
		return 0, ErrInvalidBatchLimit
	}

	staleIDs := make([]string, 0)
	for objectID, obj := range v.objects {
		if obj.envelope.MasterVersion != v.current {
			staleIDs = append(staleIDs, objectID)
		}
	}
	sort.Strings(staleIDs)
	if len(staleIDs) > limit {
		staleIDs = staleIDs[:limit]
	}

	rewrapped := 0
	for _, objectID := range staleIDs {
		obj := v.objects[objectID]
		expectedVersion := obj.version
		if _, err := v.rewrapExpectedLocked(obj, expectedVersion); err != nil {
			return rewrapped, err
		}
		rewrapped++
	}
	return rewrapped, nil
}

// RecycleObject moves one object into the recycle bin. Recycling only changes
// the object's lifecycle flag: its envelope and its master-version accounting
// stay exactly as they were.
func (v *FilevaultEnvelopeRewrap) RecycleObject(objectID string) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	obj, ok := v.objects[objectID]
	if !ok {
		return ErrObjectNotFound
	}
	obj.recycled = true
	return nil
}

// PurgeObject removes one object from the vault for good. After purging the
// object no longer contributes to CountWrapped or ListStale, so a master
// version can reach zero and be retired.
func (v *FilevaultEnvelopeRewrap) PurgeObject(objectID string) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	if _, ok := v.objects[objectID]; !ok {
		return ErrObjectNotFound
	}
	delete(v.objects, objectID)
	return nil
}

// rewrapExpectedLocked runs the idempotent version-checked rewrap for one
// object. The caller must hold v.mu.
func (v *FilevaultEnvelopeRewrap) rewrapExpectedLocked(obj *vaultObject, expectedVersion int) (Envelope, error) {
	if cached, ok := obj.rewrapResult[expectedVersion]; ok {
		return cloneEnvelope(cached), nil
	}
	if obj.version != expectedVersion {
		return Envelope{}, ErrObjectVersionConflict
	}

	env, err := v.performRewrapLocked(obj)
	if err != nil {
		// The original envelope and object version are untouched because the
		// new envelope is committed only after sealing succeeds.
		return Envelope{}, err
	}
	obj.rewrapResult[expectedVersion] = cloneEnvelope(env)
	return cloneEnvelope(env), nil
}

// performRewrapLocked seals the unchanged data key under the current master
// version, advances the object version by one, and commits the single active
// envelope. The data key and its digest never change.
func (v *FilevaultEnvelopeRewrap) performRewrapLocked(obj *vaultObject) (Envelope, error) {
	masterMaterial := v.masters[v.current]
	wrapped, err := sealWithMaster(masterMaterial, v.current, obj.dataKey)
	if err != nil {
		return Envelope{}, ErrEnvelopeInvalid
	}

	nextObjectVersion := obj.version + 1
	env := Envelope{
		ObjectID:      obj.envelope.ObjectID,
		MasterVersion: v.current,
		ObjectVersion: nextObjectVersion,
		WrappedKey:    wrapped,
		KeyDigest:     digestDataKey(obj.dataKey),
	}

	obj.envelope = cloneEnvelope(env)
	obj.version = nextObjectVersion
	return env, nil
}

func (v *FilevaultEnvelopeRewrap) countWrappedLocked(version int) int {
	count := 0
	for _, obj := range v.objects {
		if obj.envelope.MasterVersion == version {
			count++
		}
	}
	return count
}

func digestDataKey(dataKey []byte) string {
	sum := sha256.Sum256(dataKey)
	return hex.EncodeToString(sum[:])
}

func cloneBytes(in []byte) []byte {
	if len(in) == 0 {
		return nil
	}
	out := make([]byte, len(in))
	copy(out, in)
	return out
}

func cloneEnvelope(env Envelope) Envelope {
	env.WrappedKey = cloneBytes(env.WrappedKey)
	return env
}

// deriveMasterKey expands versioned master material into a 256-bit AES key with
// a domain separator and the master version bound in.
func deriveMasterKey(masterMaterial []byte, masterVersion int) []byte {
	hasher := sha256.New()
	_, _ = hasher.Write([]byte(wrapKeyDomain))
	var versionBytes [8]byte
	binary.BigEndian.PutUint64(versionBytes[:], uint64(masterVersion))
	_, _ = hasher.Write(versionBytes[:])
	_, _ = hasher.Write(masterMaterial)
	return hasher.Sum(nil)
}

// sealWithMaster returns nonce || AES-256-GCM ciphertext (with tag).
func sealWithMaster(masterMaterial []byte, masterVersion int, dataKey []byte) ([]byte, error) {
	block, err := aes.NewCipher(deriveMasterKey(masterMaterial, masterVersion))
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	sealed := gcm.Seal(nil, nonce, dataKey, nil)
	out := make([]byte, 0, len(nonce)+len(sealed))
	out = append(out, nonce...)
	out = append(out, sealed...)
	return out, nil
}

// openWithMaster verifies and decrypts the nonce || ciphertext layout produced
// by sealWithMaster. Any tampering or malformed material yields
// ErrEnvelopeInvalid.
func openWithMaster(masterMaterial []byte, masterVersion int, wrapped []byte) ([]byte, error) {
	block, err := aes.NewCipher(deriveMasterKey(masterMaterial, masterVersion))
	if err != nil {
		return nil, ErrEnvelopeInvalid
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, ErrEnvelopeInvalid
	}
	nonceSize := gcm.NonceSize()
	if len(wrapped) < nonceSize+gcm.Overhead() {
		return nil, ErrEnvelopeInvalid
	}
	nonce := wrapped[:nonceSize]
	ciphertext := wrapped[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, ErrEnvelopeInvalid
	}
	return plaintext, nil
}
