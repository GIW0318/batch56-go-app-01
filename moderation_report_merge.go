package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidWindow   = errors.New("invalid acceptance window")
	ErrInvalidReport   = errors.New("invalid report")
	ErrInvalidRevision = errors.New("invalid content revision")
	ErrReportNotFound  = errors.New("report not found")
	ErrCaseNotFound    = errors.New("case not found")
	ErrCaseState       = errors.New("case state does not allow the operation")
	ErrCaseClosed      = errors.New("case already closed")
	ErrNotRecurrence   = errors.New("report cannot open a recurrence case")
	ErrBadSnapshot     = errors.New("malformed moderation snapshot")
)

// Case states.
const (
	CaseAccepted   = "accepted"
	CaseClosed     = "closed"
	CaseRecurrence = "recurrence"
)

// Report is one moderation report against a content revision.
type Report struct {
	ReportID     string
	ContentID    string
	Revision     int64
	ReasonFamily string
	ReporterID   string
	ReceivedAt   int64
	CaseID       string
	Seq          int64
}

// SubmitOutcome reports how one submitted report was recorded.
type SubmitOutcome struct {
	Report    Report
	Duplicate bool
	CaseID    string
}

// Case is one moderation case merged from repeated reports.
type Case struct {
	CaseID          string
	ContentID       string
	Revision        int64
	ReasonFamily    string
	State           string
	Reports         int
	Reporters       int
	Accepted        bool
	PriorCaseID     string
	PriorConclusion string
	Conclusion      string
	OpenedAt        int64
}

// WindowState is the acceptance window anchored at the first acceptance.
type WindowState struct {
	ContentID    string
	Revision     int64
	ReasonFamily string
	AnchorAt     int64
	EndsAt       int64
	Closed       bool
}

// ModerationReportMerge merges duplicate reports and keeps recurrence signals.
type ModerationReportMerge struct {
}

// NewModerationReportMerge builds an empty report merger with a fixed window length.
func NewModerationReportMerge(window int64) *ModerationReportMerge {
	return &ModerationReportMerge{}
}

// SubmitReport records one report against a content revision.
func (m *ModerationReportMerge) SubmitReport(reportID, contentID string, revision int64, reasonFamily, reporterID string, receivedAt int64) (SubmitOutcome, error) {
	return SubmitOutcome{}, errNotImplemented
}

// MergeReport merges a submitted report into the matching case.
func (m *ModerationReportMerge) MergeReport(reportID string) (Case, error) {
	return Case{}, errNotImplemented
}

// AcceptCase accepts one case exactly once.
func (m *ModerationReportMerge) AcceptCase(caseID string) (Case, error) {
	return Case{}, errNotImplemented
}

// CloseCase closes an accepted case with a conclusion.
func (m *ModerationReportMerge) CloseCase(caseID, conclusion string) (Case, error) {
	return Case{}, errNotImplemented
}

// OpenRecurrenceCase opens a recurrence case for a closed content revision.
func (m *ModerationReportMerge) OpenRecurrenceCase(reportID string) (Case, error) {
	return Case{}, errNotImplemented
}

// CaseReports returns the reports merged into one case.
func (m *ModerationReportMerge) CaseReports(caseID string) []Report {
	return nil
}

// ReporterRoster returns the unique reporters of one case.
func (m *ModerationReportMerge) ReporterRoster(caseID string) []string {
	return nil
}

// WindowState returns the acceptance window of one content revision and reason family.
func (m *ModerationReportMerge) WindowState(contentID string, revision int64, reasonFamily string) (WindowState, bool) {
	return WindowState{}, false
}

// Cases lists all cases in opening order.
func (m *ModerationReportMerge) Cases() []Case {
	return nil
}

// Snapshot exports all cases, reports, rosters and window anchors.
func (m *ModerationReportMerge) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the merger state with an exported snapshot.
func (m *ModerationReportMerge) Restore(data []byte) error {
	return errNotImplemented
}
