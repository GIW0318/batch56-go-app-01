package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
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

	caseOpen = "open"
)

const snapshotVersion = 1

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

type reportKey struct {
	Revision     int64
	ReasonFamily string
	ReporterID   string
}

type caseKey struct {
	ContentID    string
	Revision     int64
	ReasonFamily string
}

type contentFamilyKey struct {
	ContentID    string
	ReasonFamily string
}

type windowKey struct {
	ContentID    string
	Revision     int64
	ReasonFamily string
}

type caseLedger struct {
	data        Case
	reportIDs   []string
	reporters   []string
	reporterSet map[string]struct{}
}

// ModerationReportMerge merges duplicate reports and keeps recurrence signals.
type ModerationReportMerge struct {
	mu sync.RWMutex

	window           int64
	nextReportSeq    int64
	nextCaseSeq      int64
	reportsByID      map[string]*Report
	reportKeys       map[reportKey]string
	casesByID        map[string]*caseLedger
	caseOrder        []string
	currentCase      map[caseKey]string
	latestCaseByFeed map[contentFamilyKey]string
	windows          map[windowKey]WindowState
}

type rosterSnapshot struct {
	CaseID    string
	Reporters []string
}

type snapshotData struct {
	Version       int              `json:"version"`
	Window        int64            `json:"window"`
	NextReportSeq int64            `json:"nextReportSeq"`
	NextCaseSeq   int64            `json:"nextCaseSeq"`
	Cases         []Case           `json:"cases"`
	Reports       []Report         `json:"reports"`
	Rosters       []rosterSnapshot `json:"rosters"`
	Windows       []WindowState    `json:"windows"`
}

// NewModerationReportMerge builds an empty report merger with a fixed window length.
func NewModerationReportMerge(window int64) *ModerationReportMerge {
	return &ModerationReportMerge{
		window:           window,
		reportsByID:      make(map[string]*Report),
		reportKeys:       make(map[reportKey]string),
		casesByID:        make(map[string]*caseLedger),
		currentCase:      make(map[caseKey]string),
		latestCaseByFeed: make(map[contentFamilyKey]string),
		windows:          make(map[windowKey]WindowState),
	}
}

// SubmitReport records one report against a content revision.
func (m *ModerationReportMerge) SubmitReport(reportID, contentID string, revision int64, reasonFamily, reporterID string, receivedAt int64) (SubmitOutcome, error) {
	if m.window <= 0 {
		return SubmitOutcome{}, ErrInvalidWindow
	}
	if reportID == "" || contentID == "" || reasonFamily == "" || reporterID == "" {
		return SubmitOutcome{}, ErrInvalidReport
	}
	if revision <= 0 {
		return SubmitOutcome{}, ErrInvalidRevision
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	key := reportKey{
		Revision:     revision,
		ReasonFamily: reasonFamily,
		ReporterID:   reporterID,
	}
	if originalID, ok := m.reportKeys[key]; ok {
		original := m.reportsByID[originalID]
		return SubmitOutcome{
			Report:    *original,
			Duplicate: true,
			CaseID:    original.CaseID,
		}, nil
	}
	if _, exists := m.reportsByID[reportID]; exists {
		return SubmitOutcome{}, ErrInvalidReport
	}

	m.nextReportSeq++
	report := &Report{
		ReportID:     reportID,
		ContentID:    contentID,
		Revision:     revision,
		ReasonFamily: reasonFamily,
		ReporterID:   reporterID,
		ReceivedAt:   receivedAt,
		Seq:          m.nextReportSeq,
	}
	m.reportsByID[reportID] = report
	m.reportKeys[key] = reportID

	return SubmitOutcome{Report: *report}, nil
}

// MergeReport merges a submitted report into the matching case.
func (m *ModerationReportMerge) MergeReport(reportID string) (Case, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	report, ok := m.reportsByID[reportID]
	if !ok {
		return Case{}, ErrReportNotFound
	}
	if report.CaseID != "" {
		if ledger, exists := m.casesByID[report.CaseID]; exists {
			return ledger.data, nil
		}
		return Case{}, ErrCaseNotFound
	}

	key := caseKey{
		ContentID:    report.ContentID,
		Revision:     report.Revision,
		ReasonFamily: report.ReasonFamily,
	}
	if caseID, exists := m.currentCase[key]; exists {
		ledger := m.casesByID[caseID]
		if ledger.data.State == CaseClosed {
			return Case{}, ErrCaseClosed
		}
		m.attachReport(ledger, report)
		return ledger.data, nil
	}

	if _, exists := m.windows[windowKey(key)]; !exists {
		m.windows[windowKey(key)] = WindowState{
			ContentID:    report.ContentID,
			Revision:     report.Revision,
			ReasonFamily: report.ReasonFamily,
			AnchorAt:     report.ReceivedAt,
			EndsAt:       report.ReceivedAt + m.window,
		}
	}

	priorCaseID := ""
	if priorID, exists := m.latestCaseByFeed[contentFamilyKey{
		ContentID:    report.ContentID,
		ReasonFamily: report.ReasonFamily,
	}]; exists {
		if prior := m.casesByID[priorID]; prior.data.Revision != report.Revision {
			priorCaseID = prior.data.CaseID
		}
	}

	ledger := m.newCase(report, caseOpen, priorCaseID)
	m.currentCase[key] = ledger.data.CaseID
	m.latestCaseByFeed[contentFamilyKey{
		ContentID:    report.ContentID,
		ReasonFamily: report.ReasonFamily,
	}] = ledger.data.CaseID
	m.attachReport(ledger, report)
	return ledger.data, nil
}

// AcceptCase accepts one case exactly once.
func (m *ModerationReportMerge) AcceptCase(caseID string) (Case, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	ledger, ok := m.casesByID[caseID]
	if !ok {
		return Case{}, ErrCaseNotFound
	}
	if ledger.data.State == CaseClosed || ledger.data.Accepted {
		return ledger.data, nil
	}
	ledger.data.Accepted = true
	ledger.data.State = CaseAccepted
	return ledger.data, nil
}

// CloseCase closes an accepted case with a conclusion.
func (m *ModerationReportMerge) CloseCase(caseID, conclusion string) (Case, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	ledger, ok := m.casesByID[caseID]
	if !ok {
		return Case{}, ErrCaseNotFound
	}
	if ledger.data.State == CaseClosed {
		return Case{}, ErrCaseClosed
	}
	if !ledger.data.Accepted {
		return Case{}, ErrCaseState
	}

	ledger.data.State = CaseClosed
	ledger.data.Conclusion = conclusion
	key := windowKey{
		ContentID:    ledger.data.ContentID,
		Revision:     ledger.data.Revision,
		ReasonFamily: ledger.data.ReasonFamily,
	}
	if window, exists := m.windows[key]; exists {
		window.Closed = true
		m.windows[key] = window
	}
	return ledger.data, nil
}

// OpenRecurrenceCase opens a recurrence case for a closed content revision.
func (m *ModerationReportMerge) OpenRecurrenceCase(reportID string) (Case, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	report, ok := m.reportsByID[reportID]
	if !ok {
		return Case{}, ErrReportNotFound
	}
	if report.CaseID != "" {
		return Case{}, ErrNotRecurrence
	}

	key := caseKey{
		ContentID:    report.ContentID,
		Revision:     report.Revision,
		ReasonFamily: report.ReasonFamily,
	}
	currentID, ok := m.currentCase[key]
	if !ok {
		return Case{}, ErrNotRecurrence
	}
	prior := m.casesByID[currentID]
	if prior.data.State != CaseClosed {
		return Case{}, ErrNotRecurrence
	}

	ledger := m.newCase(report, CaseRecurrence, prior.data.CaseID)
	ledger.data.PriorConclusion = prior.data.Conclusion

	m.currentCase[key] = ledger.data.CaseID
	m.latestCaseByFeed[contentFamilyKey{
		ContentID:    report.ContentID,
		ReasonFamily: report.ReasonFamily,
	}] = ledger.data.CaseID
	m.windows[windowKey(key)] = WindowState{
		ContentID:    report.ContentID,
		Revision:     report.Revision,
		ReasonFamily: report.ReasonFamily,
		AnchorAt:     report.ReceivedAt,
		EndsAt:       report.ReceivedAt + m.window,
	}
	m.attachReport(ledger, report)
	return ledger.data, nil
}

// CaseReports returns the reports merged into one case.
func (m *ModerationReportMerge) CaseReports(caseID string) []Report {
	m.mu.RLock()
	defer m.mu.RUnlock()

	ledger, ok := m.casesByID[caseID]
	if !ok {
		return nil
	}
	return m.copyCaseReports(ledger)
}

// ReporterRoster returns the unique reporters of one case.
func (m *ModerationReportMerge) ReporterRoster(caseID string) []string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	ledger, ok := m.casesByID[caseID]
	if !ok {
		return nil
	}
	roster := make([]string, len(ledger.reporters))
	copy(roster, ledger.reporters)
	return roster
}

// WindowState returns the acceptance window of one content revision and reason family.
func (m *ModerationReportMerge) WindowState(contentID string, revision int64, reasonFamily string) (WindowState, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	window, ok := m.windows[windowKey{
		ContentID:    contentID,
		Revision:     revision,
		ReasonFamily: reasonFamily,
	}]
	return window, ok
}

// Cases lists all cases in opening order.
func (m *ModerationReportMerge) Cases() []Case {
	m.mu.RLock()
	defer m.mu.RUnlock()

	cases := make([]Case, 0, len(m.caseOrder))
	for _, caseID := range m.caseOrder {
		cases = append(cases, m.casesByID[caseID].data)
	}
	return cases
}

// Snapshot exports all cases, reports, rosters and window anchors.
func (m *ModerationReportMerge) Snapshot() ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	data := snapshotData{
		Version:       snapshotVersion,
		Window:        m.window,
		NextReportSeq: m.nextReportSeq,
		NextCaseSeq:   m.nextCaseSeq,
		Cases:         make([]Case, 0, len(m.caseOrder)),
	}
	for _, caseID := range m.caseOrder {
		ledger := m.casesByID[caseID]
		data.Cases = append(data.Cases, ledger.data)
		roster := make([]string, len(ledger.reporters))
		copy(roster, ledger.reporters)
		data.Rosters = append(data.Rosters, rosterSnapshot{
			CaseID:    caseID,
			Reporters: roster,
		})
	}

	reports := make([]Report, 0, len(m.reportsByID))
	for _, report := range m.reportsByID {
		reports = append(reports, *report)
	}
	sortReports(reports)
	data.Reports = reports

	for _, window := range m.windows {
		data.Windows = append(data.Windows, window)
	}
	sort.Slice(data.Windows, func(i, j int) bool {
		a, b := data.Windows[i], data.Windows[j]
		if a.ContentID != b.ContentID {
			return a.ContentID < b.ContentID
		}
		if a.Revision != b.Revision {
			return a.Revision < b.Revision
		}
		return a.ReasonFamily < b.ReasonFamily
	})

	encoded, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	return encoded, nil
}

// Restore replaces the merger state with an exported snapshot.
func (m *ModerationReportMerge) Restore(data []byte) error {
	var snapshot snapshotData
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Version != snapshotVersion || snapshot.Window <= 0 {
		return ErrBadSnapshot
	}
	if snapshot.NextReportSeq < 0 || snapshot.NextCaseSeq < 0 {
		return ErrBadSnapshot
	}

	restored := NewModerationReportMerge(snapshot.Window)
	restored.nextReportSeq = snapshot.NextReportSeq
	restored.nextCaseSeq = snapshot.NextCaseSeq

	casesByID := make(map[string]*caseLedger, len(snapshot.Cases))
	for _, moderationCase := range snapshot.Cases {
		if err := validateCaseRecord(moderationCase); err != nil {
			return ErrBadSnapshot
		}
		if _, exists := casesByID[moderationCase.CaseID]; exists {
			return ErrBadSnapshot
		}
		casesByID[moderationCase.CaseID] = &caseLedger{
			data:        moderationCase,
			reporterSet: make(map[string]struct{}),
		}
		restored.caseOrder = append(restored.caseOrder, moderationCase.CaseID)
	}

	reports := append([]Report(nil), snapshot.Reports...)
	sortReports(reports)
	var maxReportSeq int64
	for _, report := range reports {
		if err := validateReportRecord(report); err != nil {
			return ErrBadSnapshot
		}
		if report.Seq > maxReportSeq {
			maxReportSeq = report.Seq
		}
		if _, exists := restored.reportsByID[report.ReportID]; exists {
			return ErrBadSnapshot
		}
		key := reportKey{
			Revision:     report.Revision,
			ReasonFamily: report.ReasonFamily,
			ReporterID:   report.ReporterID,
		}
		if _, exists := restored.reportKeys[key]; exists {
			return ErrBadSnapshot
		}
		stored := report
		restored.reportsByID[report.ReportID] = &stored
		restored.reportKeys[key] = report.ReportID

		if report.CaseID == "" {
			continue
		}
		ledger, exists := casesByID[report.CaseID]
		if !exists {
			return ErrBadSnapshot
		}
		if ledger.data.ContentID != report.ContentID ||
			ledger.data.Revision != report.Revision ||
			ledger.data.ReasonFamily != report.ReasonFamily {
			return ErrBadSnapshot
		}
		ledger.reportIDs = append(ledger.reportIDs, report.ReportID)
	}
	if snapshot.NextReportSeq < maxReportSeq {
		return ErrBadSnapshot
	}

	rostersByCase := make(map[string][]string, len(snapshot.Rosters))
	for _, roster := range snapshot.Rosters {
		ledger, exists := casesByID[roster.CaseID]
		if !exists {
			return ErrBadSnapshot
		}
		if _, duplicate := rostersByCase[roster.CaseID]; duplicate {
			return ErrBadSnapshot
		}
		seen := make(map[string]struct{}, len(roster.Reporters))
		for _, reporter := range roster.Reporters {
			if reporter == "" {
				return ErrBadSnapshot
			}
			if _, duplicate := seen[reporter]; duplicate {
				return ErrBadSnapshot
			}
			seen[reporter] = struct{}{}
			ledger.reporterSet[reporter] = struct{}{}
		}
		ledger.reporters = append([]string(nil), roster.Reporters...)
		rostersByCase[roster.CaseID] = roster.Reporters
	}

	for caseID, ledger := range casesByID {
		if len(ledger.reportIDs) == 0 {
			return ErrBadSnapshot
		}
		expected := make(map[string]struct{})
		for _, reportID := range ledger.reportIDs {
			report := restored.reportsByID[reportID]
			expected[report.ReporterID] = struct{}{}
		}
		roster, exists := rostersByCase[caseID]
		if !exists || len(roster) != len(expected) {
			return ErrBadSnapshot
		}
		for reporter := range expected {
			if _, exists := ledger.reporterSet[reporter]; !exists {
				return ErrBadSnapshot
			}
		}
		ledger.data.Reports = len(ledger.reportIDs)
		ledger.data.Reporters = len(ledger.reporters)
		sort.Slice(ledger.reportIDs, func(i, j int) bool {
			a, b := restored.reportsByID[ledger.reportIDs[i]], restored.reportsByID[ledger.reportIDs[j]]
			if a.Seq != b.Seq {
				return a.Seq < b.Seq
			}
			return a.ReportID < b.ReportID
		})
	}

	for _, caseID := range restored.caseOrder {
		ledger := casesByID[caseID]
		key := caseKey{
			ContentID:    ledger.data.ContentID,
			Revision:     ledger.data.Revision,
			ReasonFamily: ledger.data.ReasonFamily,
		}
		restored.currentCase[key] = caseID
		restored.latestCaseByFeed[contentFamilyKey{
			ContentID:    ledger.data.ContentID,
			ReasonFamily: ledger.data.ReasonFamily,
		}] = caseID
	}

	for _, window := range snapshot.Windows {
		key := windowKey{
			ContentID:    window.ContentID,
			Revision:     window.Revision,
			ReasonFamily: window.ReasonFamily,
		}
		if key.ContentID == "" || key.Revision <= 0 || key.ReasonFamily == "" {
			return ErrBadSnapshot
		}
		if window.AnchorAt+snapshot.Window != window.EndsAt {
			return ErrBadSnapshot
		}
		if _, duplicate := restored.windows[key]; duplicate {
			return ErrBadSnapshot
		}
		restored.windows[key] = window
	}

	restored.casesByID = casesByID

	m.mu.Lock()
	defer m.mu.Unlock()
	m.window = restored.window
	m.nextReportSeq = restored.nextReportSeq
	m.nextCaseSeq = restored.nextCaseSeq
	m.reportsByID = restored.reportsByID
	m.reportKeys = restored.reportKeys
	m.casesByID = restored.casesByID
	m.caseOrder = restored.caseOrder
	m.currentCase = restored.currentCase
	m.latestCaseByFeed = restored.latestCaseByFeed
	m.windows = restored.windows
	return nil
}

func (m *ModerationReportMerge) newCase(report *Report, state, priorCaseID string) *caseLedger {
	m.nextCaseSeq++
	caseID := fmt.Sprintf("case-%d", m.nextCaseSeq)
	for {
		if _, exists := m.casesByID[caseID]; !exists {
			break
		}
		m.nextCaseSeq++
		caseID = fmt.Sprintf("case-%d", m.nextCaseSeq)
	}

	ledger := &caseLedger{
		data: Case{
			CaseID:       caseID,
			ContentID:    report.ContentID,
			Revision:     report.Revision,
			ReasonFamily: report.ReasonFamily,
			State:        state,
			PriorCaseID:  priorCaseID,
			OpenedAt:     report.ReceivedAt,
		},
		reporterSet: make(map[string]struct{}),
	}
	m.casesByID[caseID] = ledger
	m.caseOrder = append(m.caseOrder, caseID)
	return ledger
}

func (m *ModerationReportMerge) attachReport(ledger *caseLedger, report *Report) {
	report.CaseID = ledger.data.CaseID
	ledger.reportIDs = append(ledger.reportIDs, report.ReportID)
	if _, exists := ledger.reporterSet[report.ReporterID]; !exists {
		ledger.reporterSet[report.ReporterID] = struct{}{}
		ledger.reporters = append(ledger.reporters, report.ReporterID)
	}
	ledger.data.Reports = len(ledger.reportIDs)
	ledger.data.Reporters = len(ledger.reporters)
}

func (m *ModerationReportMerge) copyCaseReports(ledger *caseLedger) []Report {
	reports := make([]Report, 0, len(ledger.reportIDs))
	for _, reportID := range ledger.reportIDs {
		report, exists := m.reportsByID[reportID]
		if exists {
			reports = append(reports, *report)
		}
	}
	sortReports(reports)
	return reports
}

func sortReports(reports []Report) {
	sort.Slice(reports, func(i, j int) bool {
		if reports[i].Seq != reports[j].Seq {
			return reports[i].Seq < reports[j].Seq
		}
		return reports[i].ReportID < reports[j].ReportID
	})
}

func validateCaseRecord(moderationCase Case) error {
	if moderationCase.CaseID == "" ||
		moderationCase.ContentID == "" ||
		moderationCase.Revision <= 0 ||
		moderationCase.ReasonFamily == "" {
		return ErrBadSnapshot
	}
	switch moderationCase.State {
	case caseOpen, CaseRecurrence:
		if moderationCase.Accepted {
			return ErrBadSnapshot
		}
	case CaseAccepted:
		if !moderationCase.Accepted {
			return ErrBadSnapshot
		}
	case CaseClosed:
		if !moderationCase.Accepted {
			return ErrBadSnapshot
		}
	default:
		return ErrBadSnapshot
	}
	return nil
}

func validateReportRecord(report Report) error {
	if report.ReportID == "" ||
		report.ContentID == "" ||
		report.ReasonFamily == "" ||
		report.ReporterID == "" ||
		report.Revision <= 0 ||
		report.Seq <= 0 {
		return ErrBadSnapshot
	}
	return nil
}
