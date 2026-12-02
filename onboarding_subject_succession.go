package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
	ErrInvalidSubject           = errors.New("invalid subject")
	ErrSubjectExists            = errors.New("subject file already exists")
	ErrSubjectNotFound          = errors.New("subject not found")
	ErrNaturalKeyTaken          = errors.New("natural key already has a valid file")
	ErrInvalidQualification     = errors.New("invalid qualification")
	ErrQualificationExists      = errors.New("qualification already exists")
	ErrQualificationNotFound    = errors.New("qualification not found")
	ErrApplicationExists        = errors.New("application already exists")
	ErrApplicationNotFound      = errors.New("application not found")
	ErrChangeExists             = errors.New("change already exists")
	ErrChangeNotFound           = errors.New("change not found")
	ErrInvalidChange            = errors.New("invalid change")
	ErrTargetActive             = errors.New("target subject already holds a valid file")
	ErrInvalidClass             = errors.New("invalid qualification class")
	ErrAlreadyClassified        = errors.New("qualification already classified")
	ErrClassificationIncomplete = errors.New("qualification classification incomplete")
	ErrChangeState              = errors.New("change is not in the required state")
	ErrVerificationPending      = errors.New("inherited qualification verification pending")
	ErrNotReverifyClass         = errors.New("qualification is not in the reverify class")
	ErrNotEffective             = errors.New("change is not effective")
	ErrBadSnapshot              = errors.New("malformed onboarding snapshot")
)

// Qualification inheritance classes.
const (
	QualClassInherit    = "inherit"
	QualClassReverify   = "reverify"
	QualClassNonInherit = "noninherit"
)

// Qualification statuses.
const (
	QualStatusActive = "active"
	QualStatusVoided = "voided"
)

// Inherited item results.
const (
	ItemStatusInherited  = "inherited"
	ItemStatusReverified = "reverified"
	ItemStatusVoided     = "voided"
)

// Change states.
const (
	ChangeDraft     = "draft"
	ChangePending   = "pending"
	ChangeEffective = "effective"
	ChangeHung      = "hung"
	ChangeAborted   = "aborted"
)

const (
	snapshotKind    = "gsb/batch56-go-app-onboarding-04/onboarding-subject-succession"
	snapshotVersion = 1
)

// Qualification is one qualification record bound to a subject.
type Qualification struct {
	ID        string
	SubjectID string
	Version   int
	Status    string
}

// Application is one in-flight onboarding application.
type Application struct {
	ID            string
	SubjectID     string
	QualID        string
	QualVersion   int
	SubmittedAt   int64
	Conclusion    string
	NeedsReverify bool
}

// InheritItem is one qualification line of an effective subject change.
type InheritItem struct {
	QualificationID string
	Class           string
	OldVersion      int
	NewVersion      int
	Status          string
}

// Change is one subject succession change order.
type Change struct {
	ID          string
	FromSubject string
	ToSubject   string
	State       string
}

// subjectFile is the archive of one subject under one natural key. A
// superseded archive keeps its record with Valid=false so history stays
// queryable while the natural key has at most one valid holder.
type subjectFile struct {
	SubjectID  string `json:"subject_id"`
	NaturalKey string `json:"natural_key"`
	Valid      bool   `json:"valid"`
}

// classLine is one qualification classification line on a change order.
type classLine struct {
	QualificationID string `json:"qualification_id"`
	Class           string `json:"class"`
	OldVersion      int    `json:"old_version"`
	Verified        bool   `json:"verified"`
}

// changeRecord is the internal working state of one change order.
type changeRecord struct {
	Change
	EffectAt int64                 `json:"effect_at"`
	Order    []string              `json:"order"`
	Lines    map[string]*classLine `json:"lines"`
	Items    []InheritItem         `json:"items"`
}

// snapshotData is the full serializable book.
type snapshotData struct {
	Kind           string           `json:"kind"`
	FormatVersion  int              `json:"format_version"`
	Files          []subjectFile    `json:"files"`
	Qualifications []Qualification  `json:"qualifications"`
	Applications   []Application    `json:"applications"`
	Changes        []snapshotChange `json:"changes"`
}

type snapshotChange struct {
	Change   Change                `json:"change"`
	EffectAt int64                 `json:"effect_at"`
	Order    []string              `json:"order"`
	Lines    map[string]*classLine `json:"lines"`
	Items    []InheritItem         `json:"items"`
}

// OnboardingSubjectSuccession owns subject files, qualifications and changes.
type OnboardingSubjectSuccession struct {
	mu      sync.Mutex
	files   map[string]*subjectFile
	quals   map[string]*Qualification
	apps    map[string]*Application
	changes map[string]*changeRecord
}

// NewOnboardingSubjectSuccession builds an empty succession book.
func NewOnboardingSubjectSuccession() *OnboardingSubjectSuccession {
	return &OnboardingSubjectSuccession{
		files:   make(map[string]*subjectFile),
		quals:   make(map[string]*Qualification),
		apps:    make(map[string]*Application),
		changes: make(map[string]*changeRecord),
	}
}

func (m *OnboardingSubjectSuccession) ensureLocked() {
	if m.files == nil {
		m.files = make(map[string]*subjectFile)
	}
	if m.quals == nil {
		m.quals = make(map[string]*Qualification)
	}
	if m.apps == nil {
		m.apps = make(map[string]*Application)
	}
	if m.changes == nil {
		m.changes = make(map[string]*changeRecord)
	}
}

// writeBlockedLocked reports whether a subject is frozen or retired by an
// open/effective succession order. The caller must hold m.mu.
func (m *OnboardingSubjectSuccession) writeBlockedLocked(subjectID string) bool {
	for _, rec := range m.changes {
		if rec.FromSubject == subjectID {
			switch rec.State {
			case ChangePending, ChangeHung, ChangeEffective:
				return true
			}
		}
		if rec.ToSubject == subjectID {
			switch rec.State {
			case ChangePending, ChangeHung:
				return true
			}
		}
	}
	return false
}

func (m *OnboardingSubjectSuccession) involvedInChangeLocked(subjectID string) bool {
	for _, rec := range m.changes {
		if rec.FromSubject == subjectID || rec.ToSubject == subjectID {
			return true
		}
	}
	return false
}

// AddSubjectFile registers one valid subject file under a natural key.
func (m *OnboardingSubjectSuccession) AddSubjectFile(subjectID, naturalKey string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	if subjectID == "" || naturalKey == "" {
		return ErrInvalidSubject
	}
	if m.writeBlockedLocked(subjectID) {
		return ErrChangeState
	}
	if _, exists := m.files[subjectID]; exists {
		return ErrSubjectExists
	}
	for _, file := range m.files {
		if file.Valid && file.NaturalKey == naturalKey && file.SubjectID != subjectID {
			return ErrNaturalKeyTaken
		}
	}
	m.files[subjectID] = &subjectFile{
		SubjectID:  subjectID,
		NaturalKey: naturalKey,
		Valid:      true,
	}
	return nil
}

// ValidSubjects lists the subjects holding a valid file for one natural key.
func (m *OnboardingSubjectSuccession) ValidSubjects(naturalKey string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()

	subjects := make([]string, 0)
	for _, file := range m.files {
		if file.Valid && file.NaturalKey == naturalKey {
			subjects = append(subjects, file.SubjectID)
		}
	}
	sort.Strings(subjects)
	return subjects
}

// AddQualification records one qualification on a subject.
func (m *OnboardingSubjectSuccession) AddQualification(subjectID, qualID string, version int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	if subjectID == "" || qualID == "" || version < 0 {
		return ErrInvalidQualification
	}
	if _, ok := m.files[subjectID]; !ok {
		return ErrSubjectNotFound
	}
	if _, exists := m.quals[qualID]; exists {
		return ErrQualificationExists
	}
	m.quals[qualID] = &Qualification{
		ID:        qualID,
		SubjectID: subjectID,
		Version:   version,
		Status:    QualStatusActive,
	}
	return nil
}

// Qualification returns one qualification of a subject.
func (m *OnboardingSubjectSuccession) Qualification(subjectID, qualID string) (Qualification, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	qual, ok := m.quals[qualID]
	if !ok || qual.SubjectID != subjectID {
		return Qualification{}, false
	}
	return *qual, true
}

// AddPendingApplication records one in-flight application of a subject.
func (m *OnboardingSubjectSuccession) AddPendingApplication(subjectID, appID, qualID string, submittedAt int64, conclusion string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	if subjectID == "" || appID == "" || qualID == "" {
		return ErrApplicationNotFound
	}
	if _, exists := m.apps[appID]; exists {
		return ErrApplicationExists
	}
	qualVersion := 0
	if qual, ok := m.quals[qualID]; ok {
		qualVersion = qual.Version
	}
	m.apps[appID] = &Application{
		ID:          appID,
		SubjectID:   subjectID,
		QualID:      qualID,
		QualVersion: qualVersion,
		SubmittedAt: submittedAt,
		Conclusion:  conclusion,
	}
	return nil
}

// Application returns one application by id.
func (m *OnboardingSubjectSuccession) Application(appID string) (Application, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	app, ok := m.apps[appID]
	if !ok {
		return Application{}, false
	}
	return *app, true
}

// ApplicationsOf lists applications of one subject by submission time and id.
func (m *OnboardingSubjectSuccession) ApplicationsOf(subjectID string) []Application {
	m.mu.Lock()
	defer m.mu.Unlock()

	apps := make([]Application, 0)
	for _, app := range m.apps {
		if app.SubjectID == subjectID {
			apps = append(apps, *app)
		}
	}
	sortApplications(apps)
	return apps
}

func sortApplications(apps []Application) {
	sort.Slice(apps, func(i, j int) bool {
		if apps[i].SubmittedAt != apps[j].SubmittedAt {
			return apps[i].SubmittedAt < apps[j].SubmittedAt
		}
		return apps[i].ID < apps[j].ID
	})
}

// DraftChange opens one subject change order.
func (m *OnboardingSubjectSuccession) DraftChange(changeID, fromSubject, toSubject string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	if changeID == "" || fromSubject == "" || toSubject == "" {
		return ErrInvalidChange
	}
	if _, exists := m.changes[changeID]; exists {
		return ErrChangeExists
	}
	fromFile, ok := m.files[fromSubject]
	if !ok || !fromFile.Valid {
		return ErrSubjectNotFound
	}
	if fromSubject == toSubject {
		return ErrInvalidChange
	}
	if targetFile, ok := m.files[toSubject]; ok && targetFile.Valid {
		return ErrTargetActive
	}
	if m.writeBlockedLocked(fromSubject) {
		return ErrChangeState
	}
	m.changes[changeID] = &changeRecord{
		Change: Change{
			ID:          changeID,
			FromSubject: fromSubject,
			ToSubject:   toSubject,
			State:       ChangeDraft,
		},
		Order: make([]string, 0),
		Lines: make(map[string]*classLine),
	}
	return nil
}

// ClassifyQualification assigns one qualification to an inheritance class.
func (m *OnboardingSubjectSuccession) ClassifyQualification(changeID, qualID, class string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, ok := m.changes[changeID]
	if !ok {
		return ErrChangeNotFound
	}
	if rec.State != ChangeDraft {
		return ErrChangeState
	}
	switch class {
	case QualClassInherit, QualClassReverify, QualClassNonInherit:
	default:
		return ErrInvalidClass
	}
	qual, ok := m.quals[qualID]
	if !ok || qual.SubjectID != rec.FromSubject {
		return ErrQualificationNotFound
	}
	if _, exists := rec.Lines[qualID]; exists {
		return ErrAlreadyClassified
	}
	rec.Lines[qualID] = &classLine{
		QualificationID: qualID,
		Class:           class,
		OldVersion:      qual.Version,
	}
	rec.Order = append(rec.Order, qualID)
	return nil
}

// SubmitChange moves a draft change into the pending state.
func (m *OnboardingSubjectSuccession) SubmitChange(changeID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, ok := m.changes[changeID]
	if !ok {
		return ErrChangeNotFound
	}
	if rec.State != ChangeDraft {
		return ErrChangeState
	}
	for qualID, qual := range m.quals {
		if qual.SubjectID != rec.FromSubject {
			continue
		}
		if _, classified := rec.Lines[qualID]; !classified {
			return ErrClassificationIncomplete
		}
	}
	rec.State = ChangePending
	return nil
}

// VerifyInherited marks one reverify-class qualification as verified.
// Verification yields the post-verification version immediately so a later
// abort never rolls the verified version back (rule 10).
func (m *OnboardingSubjectSuccession) VerifyInherited(changeID, qualID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, ok := m.changes[changeID]
	if !ok {
		return ErrChangeNotFound
	}
	if rec.State != ChangePending && rec.State != ChangeHung {
		return ErrChangeState
	}
	line, ok := rec.Lines[qualID]
	if !ok {
		return ErrQualificationNotFound
	}
	if line.Class != QualClassReverify {
		return ErrNotReverifyClass
	}
	if line.Verified {
		return nil
	}
	line.Verified = true
	if qual, ok := m.quals[qualID]; ok {
		qual.Version++
	}
	return nil
}

// TakeEffect performs the single point switch and rebinds in-flight
// applications. It returns the number of applications rebound in this call.
func (m *OnboardingSubjectSuccession) TakeEffect(changeID string, at int64) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, ok := m.changes[changeID]
	if !ok {
		return 0, ErrChangeNotFound
	}
	if rec.State != ChangePending && rec.State != ChangeHung {
		return 0, ErrChangeState
	}

	for _, qualID := range rec.Order {
		line := rec.Lines[qualID]
		if line.Class == QualClassReverify && !line.Verified {
			rec.State = ChangeHung
			return 0, ErrVerificationPending
		}
	}

	rec.EffectAt = at
	items := make([]InheritItem, 0, len(rec.Order))
	for _, qualID := range rec.Order {
		line := rec.Lines[qualID]
		qual := m.quals[qualID]

		switch line.Class {
		case QualClassInherit:
			qual.SubjectID = rec.ToSubject
			qual.Status = QualStatusActive
			items = append(items, InheritItem{
				QualificationID: qualID,
				Class:           QualClassInherit,
				OldVersion:      line.OldVersion,
				NewVersion:      line.OldVersion,
				Status:          ItemStatusInherited,
			})
		case QualClassReverify:
			newVersion := line.OldVersion + 1
			qual.Version = newVersion
			qual.SubjectID = rec.ToSubject
			qual.Status = QualStatusActive
			items = append(items, InheritItem{
				QualificationID: qualID,
				Class:           QualClassReverify,
				OldVersion:      line.OldVersion,
				NewVersion:      newVersion,
				Status:          ItemStatusReverified,
			})
		case QualClassNonInherit:
			qual.Status = QualStatusVoided
			items = append(items, InheritItem{
				QualificationID: qualID,
				Class:           QualClassNonInherit,
				OldVersion:      line.OldVersion,
				NewVersion:      0,
				Status:          ItemStatusVoided,
			})
		}
	}

	// Single point switch for the subject archive: the old valid file is
	// retired and the new subject's file for the same natural key becomes
	// valid in this same step, so the key never has two valid holders.
	fromFile := m.files[rec.FromSubject]
	naturalKey := fromFile.NaturalKey
	fromFile.Valid = false
	if targetFile, exists := m.files[rec.ToSubject]; exists {
		targetFile.NaturalKey = naturalKey
		targetFile.Valid = true
	} else {
		m.files[rec.ToSubject] = &subjectFile{
			SubjectID:  rec.ToSubject,
			NaturalKey: naturalKey,
			Valid:      true,
		}
	}

	rec.Items = items
	rec.State = ChangeEffective

	return m.rebindApplicationsLocked(rec), nil
}

// RebindPending rebinds any in-flight application still bound to the old
// subject. It is idempotent and returns the number of applications moved.
func (m *OnboardingSubjectSuccession) RebindPending(changeID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, ok := m.changes[changeID]
	if !ok {
		return 0, ErrChangeNotFound
	}
	if rec.State != ChangePending && rec.State != ChangeHung && rec.State != ChangeEffective {
		return 0, ErrChangeState
	}
	return m.rebindApplicationsLocked(rec), nil
}

// rebindApplicationsLocked moves every application still on the old subject to
// the new subject in submission order and refreshes the re-verification flag.
// The caller must hold m.mu.
func (m *OnboardingSubjectSuccession) rebindApplicationsLocked(rec *changeRecord) int {
	pending := make([]*Application, 0)
	for _, app := range m.apps {
		if app.SubjectID == rec.FromSubject {
			pending = append(pending, app)
		}
	}
	sort.Slice(pending, func(i, j int) bool {
		if pending[i].SubmittedAt != pending[j].SubmittedAt {
			return pending[i].SubmittedAt < pending[j].SubmittedAt
		}
		return pending[i].ID < pending[j].ID
	})

	moved := 0
	for _, app := range pending {
		app.SubjectID = rec.ToSubject
		app.NeedsReverify = m.applicationNeedsReverifyLocked(rec, app)
		moved++
	}
	return moved
}

// applicationNeedsReverifyLocked applies rule 8 to one rebound application.
func (m *OnboardingSubjectSuccession) applicationNeedsReverifyLocked(rec *changeRecord, app *Application) bool {
	line, ok := rec.Lines[app.QualID]
	if !ok {
		return false
	}
	switch line.Class {
	case QualClassReverify, QualClassNonInherit:
		return true
	case QualClassInherit:
		return app.QualVersion != line.OldVersion
	default:
		return false
	}
}

// AbortChange cancels one change and restores the old subject's write access.
// Qualification versions produced by completed verifications are preserved.
func (m *OnboardingSubjectSuccession) AbortChange(changeID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, ok := m.changes[changeID]
	if !ok {
		return ErrChangeNotFound
	}
	if rec.State != ChangeDraft && rec.State != ChangePending && rec.State != ChangeHung {
		return ErrChangeState
	}
	rec.State = ChangeAborted
	return nil
}

// ChangeState returns the state of one change.
func (m *OnboardingSubjectSuccession) ChangeState(changeID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, ok := m.changes[changeID]
	if !ok {
		return "", ErrChangeNotFound
	}
	return rec.State, nil
}

// InheritedItems lists the qualification lines of one change.
func (m *OnboardingSubjectSuccession) InheritedItems(changeID string) ([]InheritItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, ok := m.changes[changeID]
	if !ok {
		return nil, ErrChangeNotFound
	}
	if len(rec.Items) > 0 {
		return append(make([]InheritItem, 0, len(rec.Items)), rec.Items...), nil
	}
	items := make([]InheritItem, 0, len(rec.Order))
	for _, qualID := range rec.Order {
		line := rec.Lines[qualID]
		items = append(items, InheritItem{
			QualificationID: qualID,
			Class:           line.Class,
			OldVersion:      line.OldVersion,
		})
	}
	return items, nil
}

// CanWrite reports whether one subject currently accepts writes.
func (m *OnboardingSubjectSuccession) CanWrite(subjectID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if subjectID == "" {
		return false, ErrInvalidSubject
	}
	if m.writeBlockedLocked(subjectID) {
		return false, nil
	}
	if file, ok := m.files[subjectID]; ok && file.Valid {
		return true, nil
	}
	if m.involvedInChangeLocked(subjectID) {
		return false, nil
	}
	return false, ErrSubjectNotFound
}

// Snapshot exports the whole succession book.
func (m *OnboardingSubjectSuccession) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	snap := snapshotData{
		Kind:           snapshotKind,
		FormatVersion:  snapshotVersion,
		Files:          make([]subjectFile, 0, len(m.files)),
		Qualifications: make([]Qualification, 0, len(m.quals)),
		Applications:   make([]Application, 0, len(m.apps)),
		Changes:        make([]snapshotChange, 0, len(m.changes)),
	}
	for _, file := range m.files {
		snap.Files = append(snap.Files, *file)
	}
	for _, qual := range m.quals {
		snap.Qualifications = append(snap.Qualifications, *qual)
	}
	for _, app := range m.apps {
		snap.Applications = append(snap.Applications, *app)
	}
	for _, rec := range m.changes {
		lines := make(map[string]*classLine, len(rec.Lines))
		for qualID, line := range rec.Lines {
			lineCopy := *line
			lines[qualID] = &lineCopy
		}
		order := append(make([]string, 0, len(rec.Order)), rec.Order...)
		items := append(make([]InheritItem, 0, len(rec.Items)), rec.Items...)
		snap.Changes = append(snap.Changes, snapshotChange{
			Change:   rec.Change,
			EffectAt: rec.EffectAt,
			Order:    order,
			Lines:    lines,
			Items:    items,
		})
	}

	data, err := json.Marshal(snap)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	return data, nil
}

// Restore replaces the succession book with an exported snapshot.
func (m *OnboardingSubjectSuccession) Restore(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	var snap snapshotData
	if err := json.Unmarshal(data, &snap); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if snap.Kind != snapshotKind || snap.FormatVersion != snapshotVersion {
		return ErrBadSnapshot
	}

	m.files = make(map[string]*subjectFile, len(snap.Files))
	for i := range snap.Files {
		file := snap.Files[i]
		m.files[file.SubjectID] = &file
	}
	m.quals = make(map[string]*Qualification, len(snap.Qualifications))
	for i := range snap.Qualifications {
		qual := snap.Qualifications[i]
		m.quals[qual.ID] = &qual
	}
	m.apps = make(map[string]*Application, len(snap.Applications))
	for i := range snap.Applications {
		app := snap.Applications[i]
		m.apps[app.ID] = &app
	}
	m.changes = make(map[string]*changeRecord, len(snap.Changes))
	for _, sc := range snap.Changes {
		lines := make(map[string]*classLine, len(sc.Lines))
		for qualID, line := range sc.Lines {
			if line == nil {
				continue
			}
			lineCopy := *line
			lines[qualID] = &lineCopy
		}
		order := append(make([]string, 0, len(sc.Order)), sc.Order...)
		items := append(make([]InheritItem, 0, len(sc.Items)), sc.Items...)
		rec := &changeRecord{
			Change:   sc.Change,
			EffectAt: sc.EffectAt,
			Order:    order,
			Lines:    lines,
			Items:    items,
		}
		m.changes[rec.ID] = rec
	}
	return nil
}
