package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
	dataKey  []byte
	version  int
	envelope Envelope
	recycled bool
}

// FilevaultEnvelopeRewrap stores per-object data keys wrapped by versioned
// master keys and rewraps stale objects lazily.
type FilevaultEnvelopeRewrap struct {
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
	return 0
}

// WrapKey wraps a fresh data key under the current master version.
func (v *FilevaultEnvelopeRewrap) WrapKey(objectID string, dataKey []byte) (Envelope, error) {
	return Envelope{}, errNotImplemented
}

// Unwrap opens an envelope using the master version recorded in it.
func (v *FilevaultEnvelopeRewrap) Unwrap(env Envelope) ([]byte, error) {
	return nil, errNotImplemented
}

// RotateMaster introduces a newer master-key version.
func (v *FilevaultEnvelopeRewrap) RotateMaster(newVersion int) error {
	return errNotImplemented
}

// RewrapObject moves one object's envelope to the current master version.
func (v *FilevaultEnvelopeRewrap) RewrapObject(objectID string, expectedVersion int) (Envelope, error) {
	return Envelope{}, errNotImplemented
}

// RetireMaster retires an old master version once nothing is wrapped by it.
func (v *FilevaultEnvelopeRewrap) RetireMaster(version int) error {
	return errNotImplemented
}

// CountWrapped reports how many objects are still wrapped by one master version.
func (v *FilevaultEnvelopeRewrap) CountWrapped(version int) int {
	return 0
}

// ListStale returns the objects whose envelope is not on the current version.
func (v *FilevaultEnvelopeRewrap) ListStale() []string {
	return nil
}

// VerifyEnvelope checks one envelope against the master key ring.
func (v *FilevaultEnvelopeRewrap) VerifyEnvelope(env Envelope) error {
	return errNotImplemented
}

// RewrapBatch rewraps at most limit stale objects in one round.
func (v *FilevaultEnvelopeRewrap) RewrapBatch(limit int) (int, error) {
	return 0, errNotImplemented
}

// RecycleObject moves one object into the recycle bin.
func (v *FilevaultEnvelopeRewrap) RecycleObject(objectID string) error {
	return errNotImplemented
}

// PurgeObject removes one object from the vault for good.
func (v *FilevaultEnvelopeRewrap) PurgeObject(objectID string) error {
	return errNotImplemented
}
