package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidSalt             = errors.New("tenant salt must not be empty")
	ErrInvalidEntry            = errors.New("entry id must not be empty")
	ErrInvalidField            = errors.New("field name must not be empty")
	ErrUnknownEntry            = errors.New("unknown entry")
	ErrUnknownField            = errors.New("field is not stored on the entry")
	ErrNoFields                = errors.New("at least one field is required")
	ErrInvalidPurpose          = errors.New("purpose code must not be empty")
	ErrUnknownRequest          = errors.New("unknown unmask request")
	ErrRequestState            = errors.New("unmask request is not pending")
	ErrInvalidTTL              = errors.New("credential ttl out of range")
	ErrInvalidTime             = errors.New("timestamp must be positive")
	ErrUnknownCredential       = errors.New("unknown credential")
	ErrCredentialUsed          = errors.New("credential already consumed")
	ErrCredentialExpired       = errors.New("credential expired")
	ErrCredentialRevoked       = errors.New("credential revoked")
	ErrCredentialEntryMismatch = errors.New("credential is bound to another entry")
)

// MaxCredentialTTL is the upper bound of a credential lifetime in seconds.
const MaxCredentialTTL int64 = 600

const (
	CredentialIssued  = "issued"
	CredentialUsed    = "used"
	CredentialExpired = "expired"
	CredentialRevoked = "revoked"

	RequestPending  = "pending"
	RequestApproved = "approved"
)

// MaskedField is one stored field: its mask and its tenant scoped fingerprint.
type MaskedField struct {
	Name        string
	Mask        string
	Fingerprint string
}

// MaskedEntry is the masked projection of one business entry.
type MaskedEntry struct {
	EntryID string
	Fields  []MaskedField
}

// UnmaskRequest records a request to reveal a field set for one purpose.
type UnmaskRequest struct {
	RequestID   string
	EntryID     string
	Fields      []string
	PurposeCode string
	State       string
}

// Credential is a one time, purpose bound, absolutely expiring unmask permit.
type Credential struct {
	CredentialID string
	RequestID    string
	EntryID      string
	Fields       []string
	PurposeCode  string
	IssuedAt     int64
	ExpiresAt    int64
	State        string
}

// UnmaskResult carries the revealed values of one successful unmask.
type UnmaskResult struct {
	EntryID  string
	Values   map[string]string
	AccessNo int64
}

// AccessRecord is the audit trail of one revealed field set.
type AccessRecord struct {
	AccessNo    int64
	EntryID     string
	Fields      []string
	PurposeCode string
}

// AuditMaskVault stores masked fields and issues one time unmask credentials.
type AuditMaskVault struct {
	salt string
}

func NewAuditMaskVault(tenantSalt string) (*AuditMaskVault, error) {
	return nil, errNotImplemented
}

func (v *AuditMaskVault) MaskFields(entryID string, fields map[string]string) (MaskedEntry, error) {
	return MaskedEntry{}, errNotImplemented
}

func (v *AuditMaskVault) FingerprintField(tenantID, fieldName, plaintext string) (string, error) {
	return "", errNotImplemented
}

func (v *AuditMaskVault) RequestUnmask(entryID string, fields []string, purposeCode string) (UnmaskRequest, error) {
	return UnmaskRequest{}, errNotImplemented
}

func (v *AuditMaskVault) ApproveUnmask(requestID string, issuedAt, ttlSeconds int64) (Credential, error) {
	return Credential{}, errNotImplemented
}

func (v *AuditMaskVault) Unmask(credentialID, entryID string, at int64) (UnmaskResult, error) {
	return UnmaskResult{}, errNotImplemented
}

func (v *AuditMaskVault) Remask(entryID string) (MaskedEntry, error) {
	return MaskedEntry{}, errNotImplemented
}

func (v *AuditMaskVault) ListMasked(entryID string) ([]MaskedField, error) {
	return nil, errNotImplemented
}

func (v *AuditMaskVault) AuditAccess(entryID string) ([]AccessRecord, error) {
	return nil, errNotImplemented
}

func (v *AuditMaskVault) RevokeUnmask(credentialID string, at int64) error {
	return errNotImplemented
}

func (v *AuditMaskVault) CredentialState(credentialID string, at int64) (string, error) {
	return "", errNotImplemented
}
