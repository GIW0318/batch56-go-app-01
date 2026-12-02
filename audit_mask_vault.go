package task

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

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
	mu sync.Mutex

	salt string

	entries  map[string]*entryState
	requests map[string]*UnmaskRequest
	creds    map[string]*Credential
	access   map[string][]AccessRecord

	requestSeq    int64
	credentialSeq int64
	accessSeq     map[string]int64
}

// entryState is the private, mutable projection of one business entry.
// The plaintext is retained only so an authorized one-time Unmask can
// reveal it; it never leaves through any exported read structure.
type entryState struct {
	entryID string
	fields  map[string]*storedField
}

type storedField struct {
	name        string
	mask        string
	fingerprint string
	plaintext   string
}

func NewAuditMaskVault(tenantSalt string) (*AuditMaskVault, error) {
	if tenantSalt == "" {
		return nil, ErrInvalidSalt
	}
	return &AuditMaskVault{
		salt:      tenantSalt,
		entries:   make(map[string]*entryState),
		requests:  make(map[string]*UnmaskRequest),
		creds:     make(map[string]*Credential),
		access:    make(map[string][]AccessRecord),
		accessSeq: make(map[string]int64),
	}, nil
}

// maskPlaintext applies the write-time masking rule: values of at least eight
// runes keep the first three and last four runes with the middle replaced by
// the matching number of stars; shorter values become an equal-length star run.
func maskPlaintext(plaintext string) string {
	runes := []rune(plaintext)
	length := len(runes)
	if length < 8 {
		return strings.Repeat("*", length)
	}
	var builder strings.Builder
	builder.WriteString(string(runes[:3]))
	builder.WriteString(strings.Repeat("*", length-7))
	builder.WriteString(string(runes[length-4:]))
	return builder.String()
}

// fingerprint computes the fixed-length lowercase hex tenant-scoped fingerprint
// as an HMAC-SHA256 over the vault salt and length-framed identity tuple.
func (v *AuditMaskVault) fingerprint(tenantID, fieldName, plaintext string) string {
	mac := hmac.New(sha256.New, []byte(v.salt))
	writeFrame := func(value string) {
		var lengthBytes [8]byte
		binary.BigEndian.PutUint64(lengthBytes[:], uint64(len(value)))
		mac.Write(lengthBytes[:])
		mac.Write([]byte(value))
	}
	writeFrame(tenantID)
	writeFrame(fieldName)
	writeFrame(plaintext)
	return hex.EncodeToString(mac.Sum(nil))
}

// sortedFieldNames returns the entry's field names in dictionary order.
func sortedFieldNames(entry *entryState) []string {
	names := make([]string, 0, len(entry.fields))
	for name := range entry.fields {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// maskedProjection builds the exported masked view; it never includes plaintext.
func maskedProjection(entry *entryState) MaskedEntry {
	names := sortedFieldNames(entry)
	fields := make([]MaskedField, 0, len(names))
	for _, name := range names {
		field := entry.fields[name]
		fields = append(fields, MaskedField{
			Name:        field.name,
			Mask:        field.mask,
			Fingerprint: field.fingerprint,
		})
	}
	return MaskedEntry{EntryID: entry.entryID, Fields: fields}
}

func cloneStrings(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	return append([]string(nil), values...)
}

func (v *AuditMaskVault) MaskFields(entryID string, fields map[string]string) (MaskedEntry, error) {
	if entryID == "" {
		return MaskedEntry{}, ErrInvalidEntry
	}

	names := make([]string, 0, len(fields))
	for name := range fields {
		if name == "" {
			return MaskedEntry{}, ErrInvalidField
		}
		names = append(names, name)
	}
	sort.Strings(names)

	v.mu.Lock()
	defer v.mu.Unlock()

	entry := &entryState{entryID: entryID, fields: make(map[string]*storedField, len(names))}
	projection := MaskedEntry{EntryID: entryID, Fields: make([]MaskedField, 0, len(names))}
	for _, name := range names {
		plaintext := fields[name]
		stored := &storedField{
			name:        name,
			mask:        maskPlaintext(plaintext),
			fingerprint: v.fingerprint("", name, plaintext),
			plaintext:   plaintext,
		}
		entry.fields[name] = stored
		projection.Fields = append(projection.Fields, MaskedField{
			Name:        stored.name,
			Mask:        stored.mask,
			Fingerprint: stored.fingerprint,
		})
	}
	v.entries[entryID] = entry
	return projection, nil
}

func (v *AuditMaskVault) FingerprintField(tenantID, fieldName, plaintext string) (string, error) {
	if fieldName == "" || plaintext == "" {
		return "", ErrInvalidField
	}
	return v.fingerprint(tenantID, fieldName, plaintext), nil
}

func (v *AuditMaskVault) RequestUnmask(entryID string, fields []string, purposeCode string) (UnmaskRequest, error) {
	if entryID == "" {
		return UnmaskRequest{}, ErrInvalidEntry
	}
	if purposeCode == "" {
		return UnmaskRequest{}, ErrInvalidPurpose
	}
	if len(fields) == 0 {
		return UnmaskRequest{}, ErrNoFields
	}

	deduped := make([]string, 0, len(fields))
	seen := make(map[string]struct{}, len(fields))
	for _, name := range fields {
		if name == "" {
			return UnmaskRequest{}, ErrInvalidField
		}
		if _, duplicate := seen[name]; duplicate {
			continue
		}
		seen[name] = struct{}{}
		deduped = append(deduped, name)
	}
	sort.Strings(deduped)

	v.mu.Lock()
	defer v.mu.Unlock()

	entry, exists := v.entries[entryID]
	if !exists {
		return UnmaskRequest{}, ErrUnknownEntry
	}
	for _, name := range deduped {
		if _, found := entry.fields[name]; !found {
			return UnmaskRequest{}, ErrUnknownField
		}
	}

	v.requestSeq++
	request := &UnmaskRequest{
		RequestID:   fmt.Sprintf("req-%d", v.requestSeq),
		EntryID:     entryID,
		Fields:      cloneStrings(deduped),
		PurposeCode: purposeCode,
		State:       RequestPending,
	}
	v.requests[request.RequestID] = request
	return UnmaskRequest{
		RequestID:   request.RequestID,
		EntryID:     request.EntryID,
		Fields:      cloneStrings(request.Fields),
		PurposeCode: request.PurposeCode,
		State:       request.State,
	}, nil
}

func (v *AuditMaskVault) ApproveUnmask(requestID string, issuedAt, ttlSeconds int64) (Credential, error) {
	if issuedAt <= 0 {
		return Credential{}, ErrInvalidTime
	}
	if ttlSeconds <= 0 || ttlSeconds > MaxCredentialTTL {
		return Credential{}, ErrInvalidTTL
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	request, exists := v.requests[requestID]
	if !exists {
		return Credential{}, ErrUnknownRequest
	}
	if request.State != RequestPending {
		return Credential{}, ErrRequestState
	}

	v.credentialSeq++
	credential := &Credential{
		CredentialID: fmt.Sprintf("cred-%d", v.credentialSeq),
		RequestID:    request.RequestID,
		EntryID:      request.EntryID,
		Fields:       cloneStrings(request.Fields),
		PurposeCode:  request.PurposeCode,
		IssuedAt:     issuedAt,
		ExpiresAt:    issuedAt + ttlSeconds,
		State:        CredentialIssued,
	}
	v.creds[credential.CredentialID] = credential
	request.State = RequestApproved

	return Credential{
		CredentialID: credential.CredentialID,
		RequestID:    credential.RequestID,
		EntryID:      credential.EntryID,
		Fields:       cloneStrings(credential.Fields),
		PurposeCode:  credential.PurposeCode,
		IssuedAt:     credential.IssuedAt,
		ExpiresAt:    credential.ExpiresAt,
		State:        credential.State,
	}, nil
}

func (v *AuditMaskVault) Unmask(credentialID, entryID string, at int64) (UnmaskResult, error) {
	if entryID == "" {
		return UnmaskResult{}, ErrInvalidEntry
	}
	if at <= 0 {
		return UnmaskResult{}, ErrInvalidTime
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	credential, exists := v.creds[credentialID]
	if !exists {
		return UnmaskResult{}, ErrUnknownCredential
	}
	// Terminal states are checked first so a losing concurrent caller or a
	// repeated use always observes the one-time consumption.
	if credential.State == CredentialUsed {
		return UnmaskResult{}, ErrCredentialUsed
	}
	if credential.State == CredentialRevoked {
		return UnmaskResult{}, ErrCredentialRevoked
	}
	if at >= credential.ExpiresAt {
		return UnmaskResult{}, ErrCredentialExpired
	}
	if entryID != credential.EntryID {
		// A binding mismatch never consumes the credential.
		return UnmaskResult{}, ErrCredentialEntryMismatch
	}

	entry, exists := v.entries[credential.EntryID]
	if !exists {
		return UnmaskResult{}, ErrUnknownEntry
	}

	// Atomic consume: the credential reaches its terminal used state before
	// decryption. The whole check-consume-decrypt-audit sequence runs under
	// one lock, so concurrent callers can never both win. If decryption or
	// field retrieval fails below, the credential stays used (never reusable)
	// and no access record is appended while the entry remains masked.
	credential.State = CredentialUsed

	values := make(map[string]string, len(credential.Fields))
	for _, name := range credential.Fields {
		field, found := entry.fields[name]
		if !found {
			return UnmaskResult{}, ErrUnknownField
		}
		values[name] = field.plaintext
	}

	v.accessSeq[credential.EntryID]++
	accessNo := v.accessSeq[credential.EntryID]
	record := AccessRecord{
		AccessNo:    accessNo,
		EntryID:     credential.EntryID,
		Fields:      cloneStrings(credential.Fields),
		PurposeCode: credential.PurposeCode,
	}
	v.access[credential.EntryID] = append(v.access[credential.EntryID], record)

	return UnmaskResult{
		EntryID:  credential.EntryID,
		Values:   values,
		AccessNo: accessNo,
	}, nil
}

func (v *AuditMaskVault) Remask(entryID string) (MaskedEntry, error) {
	if entryID == "" {
		return MaskedEntry{}, ErrInvalidEntry
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	entry, exists := v.entries[entryID]
	if !exists {
		return MaskedEntry{}, ErrUnknownEntry
	}
	return maskedProjection(entry), nil
}

func (v *AuditMaskVault) ListMasked(entryID string) ([]MaskedField, error) {
	if entryID == "" {
		return nil, ErrInvalidEntry
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	entry, exists := v.entries[entryID]
	if !exists {
		return nil, ErrUnknownEntry
	}
	projection := maskedProjection(entry)
	return projection.Fields, nil
}

func (v *AuditMaskVault) AuditAccess(entryID string) ([]AccessRecord, error) {
	if entryID == "" {
		return nil, ErrInvalidEntry
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	if _, exists := v.entries[entryID]; !exists {
		return nil, ErrUnknownEntry
	}
	records := v.access[entryID]
	result := make([]AccessRecord, 0, len(records))
	for _, record := range records {
		record.Fields = cloneStrings(record.Fields)
		result = append(result, record)
	}
	return result, nil
}

func (v *AuditMaskVault) RevokeUnmask(credentialID string, at int64) error {
	if at <= 0 {
		return ErrInvalidTime
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	credential, exists := v.creds[credentialID]
	if !exists {
		return ErrUnknownCredential
	}
	switch credential.State {
	case CredentialRevoked:
		return ErrCredentialRevoked
	case CredentialUsed:
		return ErrCredentialUsed
	default:
		credential.State = CredentialRevoked
		return nil
	}
}

func (v *AuditMaskVault) CredentialState(credentialID string, at int64) (string, error) {
	if at <= 0 {
		return "", ErrInvalidTime
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	credential, exists := v.creds[credentialID]
	if !exists {
		return "", ErrUnknownCredential
	}
	switch credential.State {
	case CredentialUsed:
		return CredentialUsed, nil
	case CredentialRevoked:
		return CredentialRevoked, nil
	default:
		if at >= credential.ExpiresAt {
			return CredentialExpired, nil
		}
		return CredentialIssued, nil
	}
}
