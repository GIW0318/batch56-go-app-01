package task

import "errors"

var errNotImplemented = errors.New("not implemented")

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
}

// NewExportGuard builds a guard that suppresses every group with fewer than
// smallGroupThreshold members.
func NewExportGuard(smallGroupThreshold int) *SurveyExportProjectionGuard {
	return nil
}

// ApplyFieldPolicy registers or replaces the current policy of one field.
func (g *SurveyExportProjectionGuard) ApplyFieldPolicy(p FieldPolicy) error {
	return errNotImplemented
}

// GetExportPolicy returns the policy snapshot frozen for one export request.
func (g *SurveyExportProjectionGuard) GetExportPolicy(requestID string) ([]FieldPolicy, error) {
	return nil, errNotImplemented
}

// RequestExport accepts one export request and freezes the policy snapshot.
func (g *SurveyExportProjectionGuard) RequestExport(req ExportRequest) (ExportState, error) {
	return ExportState{}, errNotImplemented
}

// GenerateExport moves an accepted export to ready and assigns its file id.
func (g *SurveyExportProjectionGuard) GenerateExport(requestID string) (ExportState, error) {
	return ExportState{}, errNotImplemented
}

// ExportRows returns the projected rows of one generated export.
func (g *SurveyExportProjectionGuard) ExportRows(requestID string) ([]ProjectedRow, error) {
	return nil, errNotImplemented
}

// ExplainRedaction explains the frozen projection of one field.
func (g *SurveyExportProjectionGuard) ExplainRedaction(requestID, field string) (RedactionNote, error) {
	return RedactionNote{}, errNotImplemented
}

// IssueDownload signs one download credential for a ready export.
func (g *SurveyExportProjectionGuard) IssueDownload(requestID string) (DownloadCredential, error) {
	return DownloadCredential{}, errNotImplemented
}

// RedeemDownload consumes one credential and returns the export file.
func (g *SurveyExportProjectionGuard) RedeemDownload(token string) (ExportFile, error) {
	return ExportFile{}, errNotImplemented
}

// RevokeDownload revokes one still unused credential.
func (g *SurveyExportProjectionGuard) RevokeDownload(token string) error {
	return errNotImplemented
}

// ExpireExport marks one export as expired and drops its unused credentials.
func (g *SurveyExportProjectionGuard) ExpireExport(requestID string) error {
	return errNotImplemented
}

// ListExports lists exports visible to one role, ordered by request id.
func (g *SurveyExportProjectionGuard) ListExports(role string) []ExportState {
	return nil
}

// SuppressSmallGroups drops every aggregated row whose member count is below
// the threshold.
func SuppressSmallGroups(rows []ProjectedRow, threshold int) []ProjectedRow {
	return nil
}
