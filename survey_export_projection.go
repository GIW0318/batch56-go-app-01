package task

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var (
	ErrInvalidPolicy      = errors.New("invalid field policy")
	ErrUnknownPolicyField = errors.New("field has no field policy")
	ErrInvalidRequest     = errors.New("invalid export request")
	ErrInvalidFieldValue  = errors.New("field value cannot be projected")
	ErrExportNotFound     = errors.New("export request not found")
	ErrExportState        = errors.New("export is not ready for this action")
	ErrExportExpired      = errors.New("export has expired")
	ErrCredentialNotFound = errors.New("download credential not found")
	ErrCredentialUsed     = errors.New("download credential already used")
	ErrCredentialRevoked  = errors.New("download credential revoked")
)

// Field policy kinds understood by the projection guard.
const (
	KindPlain  = "plain"
	KindBucket = "bucket"
	KindRange  = "range"
)

// ExportStatus is the lifecycle state of one export request.
type ExportStatus string

const (
	ExportAccepted   ExportStatus = "accepted"
	ExportGenerating ExportStatus = "generating"
	ExportReady      ExportStatus = "ready"
	ExportExpired    ExportStatus = "expired"
)

// CredentialStatus is the lifecycle state of one download credential.
type CredentialStatus string

const (
	CredentialIssued  CredentialStatus = "issued"
	CredentialUsed    CredentialStatus = "used"
	CredentialRevoked CredentialStatus = "revoked"
)

// FieldPolicy describes how one field is projected for one role set.
type FieldPolicy struct {
	Field        string
	Kind         string
	BucketDigits int
	RangeStep    int64
	AllowedRoles []string
}

// ExportRow is one raw respondent row handed to an export request.
type ExportRow struct {
	Group  string
	Values map[string]string
}

// ExportRequest is the payload of one export request.
type ExportRequest struct {
	RequestID string
	Role      string
	Fields    []string
	Rows      []ExportRow
}

// ProjectedRow is one aggregated, already projected output row.
type ProjectedRow struct {
	Group   string
	Values  map[string]string
	Members int
}

// ExportState is the external view of one export request.
type ExportState struct {
	RequestID     string
	Role          string
	Status        ExportStatus
	FileID        string
	Groups        int
	Suppressed    int
	PolicyVersion int
}

// RedactionNote explains how one field was projected for one export.
type RedactionNote struct {
	Field         string
	Kind          string
	Detail        string
	PolicyVersion int
}

// DownloadCredential is one download ticket for a ready export.
type DownloadCredential struct {
	Token     string
	RequestID string
	Status    CredentialStatus
}

// ExportFile is the downloadable content behind one credential.
type ExportFile struct {
	RequestID     string
	FileID        string
	PolicyVersion int
	Rows          []ProjectedRow
}

// SurveyExportProjectionGuard owns export requests, frozen field policies,
// small group suppression and one-time download credentials.
type SurveyExportProjectionGuard struct {
	mu                  sync.Mutex
	smallGroupThreshold int
	policies            map[string]FieldPolicy
	policyVersion       int
	exports             map[string]*exportRecord
	credentials         map[string]*credentialRecord
	fileSequence        uint64
	tokenSequence       uint64
}

type exportRecord struct {
	requestID     string
	role          string
	fields        []string
	policies      []FieldPolicy
	policyVersion int
	status        ExportStatus
	fileID        string
	groups        int
	suppressed    int
	rows          []ProjectedRow
	acceptedState ExportState
}

type credentialRecord struct {
	token     string
	requestID string
	status    CredentialStatus
}

// NewExportGuard builds a guard that suppresses every group with fewer than
// smallGroupThreshold members.
func NewExportGuard(smallGroupThreshold int) *SurveyExportProjectionGuard {
	return &SurveyExportProjectionGuard{
		smallGroupThreshold: smallGroupThreshold,
		policies:            make(map[string]FieldPolicy),
		exports:             make(map[string]*exportRecord),
		credentials:         make(map[string]*credentialRecord),
	}
}

// ApplyFieldPolicy registers or replaces the current policy of one field.
func (g *SurveyExportProjectionGuard) ApplyFieldPolicy(p FieldPolicy) error {
	validated, err := validateFieldPolicy(p)
	if err != nil {
		return err
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.policies[validated.Field] = validated
	g.policyVersion++
	return nil
}

// GetExportPolicy returns the policy snapshot frozen for one export request.
func (g *SurveyExportProjectionGuard) GetExportPolicy(requestID string) ([]FieldPolicy, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	rec, ok := g.exports[requestID]
	if !ok {
		return nil, ErrExportNotFound
	}
	return clonePolicies(rec.policies), nil
}

// RequestExport accepts one export request and freezes the policy snapshot.
func (g *SurveyExportProjectionGuard) RequestExport(req ExportRequest) (ExportState, error) {
	requestID := strings.TrimSpace(req.RequestID)
	if requestID == "" || strings.TrimSpace(req.Role) == "" || len(req.Fields) == 0 {
		return ExportState{}, ErrInvalidRequest
	}

	fields := make([]string, 0, len(req.Fields))
	seenFields := make(map[string]struct{}, len(req.Fields))
	for _, field := range req.Fields {
		field = strings.TrimSpace(field)
		if field == "" {
			return ExportState{}, ErrInvalidRequest
		}
		if _, seen := seenFields[field]; seen {
			continue
		}
		seenFields[field] = struct{}{}
		fields = append(fields, field)
	}
	for _, row := range req.Rows {
		if strings.TrimSpace(row.Group) == "" {
			return ExportState{}, ErrInvalidRequest
		}
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if existing, ok := g.exports[requestID]; ok {
		return existing.acceptedState, nil
	}

	frozen := make([]FieldPolicy, 0, len(fields))
	for _, field := range fields {
		policy, ok := g.policies[field]
		if !ok {
			return ExportState{}, ErrUnknownPolicyField
		}
		frozen = append(frozen, clonePolicy(policy))
	}

	rows, groups, suppressed, err := projectRows(
		req.Rows,
		req.Role,
		frozen,
		g.smallGroupThreshold,
	)
	if err != nil {
		return ExportState{}, err
	}

	state := ExportState{
		RequestID:     requestID,
		Role:          req.Role,
		Status:        ExportAccepted,
		Groups:        groups,
		Suppressed:    suppressed,
		PolicyVersion: g.policyVersion,
	}
	g.exports[requestID] = &exportRecord{
		requestID:     requestID,
		role:          req.Role,
		fields:        fields,
		policies:      frozen,
		policyVersion: g.policyVersion,
		status:        ExportAccepted,
		groups:        groups,
		suppressed:    suppressed,
		rows:          rows,
		acceptedState: state,
	}
	return state, nil
}

// GenerateExport moves an accepted export to ready and assigns its file id.
func (g *SurveyExportProjectionGuard) GenerateExport(requestID string) (ExportState, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	rec, ok := g.exports[requestID]
	if !ok {
		return ExportState{}, ErrExportNotFound
	}
	switch rec.status {
	case ExportReady:
		return rec.state(), nil
	case ExportExpired:
		return ExportState{}, ErrExportExpired
	}

	g.fileSequence++
	rec.fileID = fmt.Sprintf("file-%d", g.fileSequence)
	rec.status = ExportReady
	return rec.state(), nil
}

// ExportRows returns the projected rows of one generated export.
func (g *SurveyExportProjectionGuard) ExportRows(requestID string) ([]ProjectedRow, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	rec, ok := g.exports[requestID]
	if !ok {
		return nil, ErrExportNotFound
	}
	if rec.status == ExportExpired {
		return nil, ErrExportExpired
	}
	if rec.status != ExportReady {
		return nil, ErrExportState
	}
	return cloneRows(rec.rows), nil
}

// ExplainRedaction explains the frozen projection of one field.
func (g *SurveyExportProjectionGuard) ExplainRedaction(requestID, field string) (RedactionNote, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	rec, ok := g.exports[requestID]
	if !ok {
		return RedactionNote{}, ErrExportNotFound
	}
	for _, policy := range rec.policies {
		if policy.Field == field {
			return RedactionNote{
				Field:         policy.Field,
				Kind:          policy.Kind,
				Detail:        redactionDetail(policy),
				PolicyVersion: rec.policyVersion,
			}, nil
		}
	}
	return RedactionNote{}, ErrUnknownPolicyField
}

// IssueDownload signs one download credential for a ready export.
func (g *SurveyExportProjectionGuard) IssueDownload(requestID string) (DownloadCredential, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	rec, ok := g.exports[requestID]
	if !ok {
		return DownloadCredential{}, ErrExportNotFound
	}
	if rec.status == ExportExpired {
		return DownloadCredential{}, ErrExportExpired
	}
	if rec.status != ExportReady {
		return DownloadCredential{}, ErrExportState
	}

	token := g.newToken()
	g.credentials[token] = &credentialRecord{
		token:     token,
		requestID: requestID,
		status:    CredentialIssued,
	}
	return DownloadCredential{
		Token:     token,
		RequestID: requestID,
		Status:    CredentialIssued,
	}, nil
}

// RedeemDownload consumes one credential and returns the export file.
func (g *SurveyExportProjectionGuard) RedeemDownload(token string) (ExportFile, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	cred, ok := g.credentials[token]
	if !ok {
		return ExportFile{}, ErrCredentialNotFound
	}
	switch cred.status {
	case CredentialUsed:
		return ExportFile{}, ErrCredentialUsed
	case CredentialRevoked:
		return ExportFile{}, ErrCredentialRevoked
	}

	rec, ok := g.exports[cred.requestID]
	if !ok {
		return ExportFile{}, ErrExportNotFound
	}
	if rec.status == ExportExpired {
		cred.status = CredentialRevoked
		return ExportFile{}, ErrCredentialRevoked
	}
	if rec.status != ExportReady {
		return ExportFile{}, ErrExportState
	}

	cred.status = CredentialUsed
	return ExportFile{
		RequestID:     rec.requestID,
		FileID:        rec.fileID,
		PolicyVersion: rec.policyVersion,
		Rows:          cloneRows(rec.rows),
	}, nil
}

// RevokeDownload revokes one still unused credential.
func (g *SurveyExportProjectionGuard) RevokeDownload(token string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	cred, ok := g.credentials[token]
	if !ok {
		return ErrCredentialNotFound
	}
	switch cred.status {
	case CredentialUsed:
		return ErrCredentialUsed
	case CredentialRevoked:
		return nil
	}
	cred.status = CredentialRevoked
	return nil
}

// ExpireExport marks one export as expired and drops its unused credentials.
func (g *SurveyExportProjectionGuard) ExpireExport(requestID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	rec, ok := g.exports[requestID]
	if !ok {
		return ErrExportNotFound
	}
	rec.status = ExportExpired
	for _, cred := range g.credentials {
		if cred.requestID == requestID && cred.status == CredentialIssued {
			cred.status = CredentialRevoked
		}
	}
	return nil
}

// ListExports lists exports visible to one role, ordered by request id.
func (g *SurveyExportProjectionGuard) ListExports(role string) []ExportState {
	g.mu.Lock()
	defer g.mu.Unlock()

	states := make([]ExportState, 0, len(g.exports))
	for _, rec := range g.exports {
		if role != "" && rec.role != role {
			continue
		}
		states = append(states, rec.state())
	}
	sort.Slice(states, func(i, j int) bool {
		return states[i].RequestID < states[j].RequestID
	})
	return states
}

// SuppressSmallGroups drops every aggregated row whose member count is below
// the threshold.
func SuppressSmallGroups(rows []ProjectedRow, threshold int) []ProjectedRow {
	kept := make([]ProjectedRow, 0, len(rows))
	for _, row := range rows {
		if row.Members < threshold {
			continue
		}
		kept = append(kept, cloneRow(row))
	}
	return kept
}

func validateFieldPolicy(p FieldPolicy) (FieldPolicy, error) {
	p.Field = strings.TrimSpace(p.Field)
	p.Kind = strings.TrimSpace(p.Kind)
	if p.Field == "" {
		return FieldPolicy{}, ErrInvalidPolicy
	}
	switch p.Kind {
	case KindPlain:
	case KindBucket:
		if p.BucketDigits <= 0 {
			return FieldPolicy{}, ErrInvalidPolicy
		}
	case KindRange:
		if p.RangeStep <= 0 {
			return FieldPolicy{}, ErrInvalidPolicy
		}
	default:
		return FieldPolicy{}, ErrInvalidPolicy
	}
	p.AllowedRoles = append([]string(nil), p.AllowedRoles...)
	return p, nil
}

func projectRows(rows []ExportRow, role string, policies []FieldPolicy, threshold int) ([]ProjectedRow, int, int, error) {
	type aggregate struct {
		group   string
		values  map[string]string
		members int
	}

	order := make([]*aggregate, 0)
	byGroup := make(map[string]*aggregate)
	for _, row := range rows {
		agg, ok := byGroup[row.Group]
		if !ok {
			agg = &aggregate{group: row.Group, values: make(map[string]string)}
			byGroup[row.Group] = agg
			order = append(order, agg)
		}
		agg.members++
		for _, policy := range policies {
			if !roleAllows(policy, role) {
				continue
			}
			raw, present := row.Values[policy.Field]
			projected, err := projectValue(policy, raw)
			if err != nil {
				return nil, 0, 0, err
			}
			if !present {
				continue
			}
			if _, exists := agg.values[policy.Field]; !exists {
				agg.values[policy.Field] = projected
			}
		}
	}

	published := make([]ProjectedRow, 0, len(order))
	suppressed := 0
	for _, agg := range order {
		if agg.members < threshold {
			suppressed++
			continue
		}
		published = append(published, ProjectedRow{
			Group:   agg.group,
			Values:  cloneValues(agg.values),
			Members: agg.members,
		})
	}
	return published, len(published), suppressed, nil
}

func roleAllows(policy FieldPolicy, role string) bool {
	if len(policy.AllowedRoles) == 0 {
		return true
	}
	for _, allowed := range policy.AllowedRoles {
		if allowed == role {
			return true
		}
	}
	return false
}

func projectValue(policy FieldPolicy, raw string) (string, error) {
	switch policy.Kind {
	case KindPlain:
		return raw, nil
	case KindBucket:
		runes := []rune(raw)
		keep := policy.BucketDigits
		if keep > len(runes) {
			keep = len(runes)
		}
		return string(runes[:keep]) + strings.Repeat("*", len(runes)-keep), nil
	case KindRange:
		value, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil {
			return "", ErrInvalidFieldValue
		}
		step := policy.RangeStep
		quotient := value / step
		if value%step != 0 && value < 0 {
			quotient--
		}
		lower := quotient * step
		upper := lower + step
		return "[" + strconv.FormatInt(lower, 10) + "," + strconv.FormatInt(upper, 10) + ")", nil
	default:
		return "", ErrInvalidPolicy
	}
}

func redactionDetail(policy FieldPolicy) string {
	switch policy.Kind {
	case KindPlain:
		return "plain value retained"
	case KindBucket:
		return fmt.Sprintf("keep first %d characters, mask the remaining characters", policy.BucketDigits)
	case KindRange:
		return fmt.Sprintf("floor to a step of %d and emit a left-closed, right-open interval", policy.RangeStep)
	default:
		return ""
	}
}

func (r *exportRecord) state() ExportState {
	return ExportState{
		RequestID:     r.requestID,
		Role:          r.role,
		Status:        r.status,
		FileID:        r.fileID,
		Groups:        r.groups,
		Suppressed:    r.suppressed,
		PolicyVersion: r.policyVersion,
	}
}

func (g *SurveyExportProjectionGuard) newToken() string {
	g.tokenSequence++
	bytes := make([]byte, 8)
	if _, err := rand.Read(bytes); err == nil {
		return fmt.Sprintf("dl-%d-%s", g.tokenSequence, hex.EncodeToString(bytes))
	}
	return fmt.Sprintf("dl-%d", g.tokenSequence)
}

func clonePolicy(policy FieldPolicy) FieldPolicy {
	policy.AllowedRoles = append([]string(nil), policy.AllowedRoles...)
	return policy
}

func clonePolicies(policies []FieldPolicy) []FieldPolicy {
	cloned := make([]FieldPolicy, len(policies))
	for i, policy := range policies {
		cloned[i] = clonePolicy(policy)
	}
	return cloned
}

func cloneValues(values map[string]string) map[string]string {
	if values == nil {
		return nil
	}
	cloned := make(map[string]string, len(values))
	for key, value := range values {
		cloned[key] = value
	}
	return cloned
}

func cloneRow(row ProjectedRow) ProjectedRow {
	return ProjectedRow{
		Group:   row.Group,
		Values:  cloneValues(row.Values),
		Members: row.Members,
	}
}

func cloneRows(rows []ProjectedRow) []ProjectedRow {
	cloned := make([]ProjectedRow, len(rows))
	for i, row := range rows {
		cloned[i] = cloneRow(row)
	}
	return cloned
}
