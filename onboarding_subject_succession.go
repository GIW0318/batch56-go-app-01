package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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

// OnboardingSubjectSuccession owns subject files, qualifications and changes.
type OnboardingSubjectSuccession struct {
}

// NewOnboardingSubjectSuccession builds an empty succession book.
func NewOnboardingSubjectSuccession() *OnboardingSubjectSuccession {
	return &OnboardingSubjectSuccession{}
}

// AddSubjectFile registers one valid subject file under a natural key.
func (m *OnboardingSubjectSuccession) AddSubjectFile(subjectID, naturalKey string) error {
	return errNotImplemented
}

// ValidSubjects lists the subjects holding a valid file for one natural key.
func (m *OnboardingSubjectSuccession) ValidSubjects(naturalKey string) []string {
	return nil
}

// AddQualification records one qualification on a subject.
func (m *OnboardingSubjectSuccession) AddQualification(subjectID, qualID string, version int) error {
	return errNotImplemented
}

// Qualification returns one qualification of a subject.
func (m *OnboardingSubjectSuccession) Qualification(subjectID, qualID string) (Qualification, bool) {
	return Qualification{}, false
}

// AddPendingApplication records one in-flight application of a subject.
func (m *OnboardingSubjectSuccession) AddPendingApplication(subjectID, appID, qualID string, submittedAt int64, conclusion string) error {
	return errNotImplemented
}

// Application returns one application by id.
func (m *OnboardingSubjectSuccession) Application(appID string) (Application, bool) {
	return Application{}, false
}

// ApplicationsOf lists applications of one subject by submission time.
func (m *OnboardingSubjectSuccession) ApplicationsOf(subjectID string) []Application {
	return nil
}

// DraftChange opens one subject change order.
func (m *OnboardingSubjectSuccession) DraftChange(changeID, fromSubject, toSubject string) error {
	return errNotImplemented
}

// ClassifyQualification assigns one qualification to an inheritance class.
func (m *OnboardingSubjectSuccession) ClassifyQualification(changeID, qualID, class string) error {
	return errNotImplemented
}

// SubmitChange moves a draft change into the pending state.
func (m *OnboardingSubjectSuccession) SubmitChange(changeID string) error {
	return errNotImplemented
}

// VerifyInherited marks one reverify-class qualification as verified.
func (m *OnboardingSubjectSuccession) VerifyInherited(changeID, qualID string) error {
	return errNotImplemented
}

// TakeEffect performs the single point switch and rebinds in-flight applications.
func (m *OnboardingSubjectSuccession) TakeEffect(changeID string, at int64) (int, error) {
	return 0, errNotImplemented
}

// RebindPending rebinds any in-flight application still bound to the old subject.
func (m *OnboardingSubjectSuccession) RebindPending(changeID string) (int, error) {
	return 0, errNotImplemented
}

// AbortChange cancels one change and restores the old subject.
func (m *OnboardingSubjectSuccession) AbortChange(changeID string) error {
	return errNotImplemented
}

// ChangeState returns the state of one change.
func (m *OnboardingSubjectSuccession) ChangeState(changeID string) (string, error) {
	return "", errNotImplemented
}

// InheritedItems lists the qualification lines of an effective change.
func (m *OnboardingSubjectSuccession) InheritedItems(changeID string) ([]InheritItem, error) {
	return nil, errNotImplemented
}

// CanWrite reports whether one subject currently accepts writes.
func (m *OnboardingSubjectSuccession) CanWrite(subjectID string) (bool, error) {
	return false, errNotImplemented
}

// Snapshot exports the whole succession book.
func (m *OnboardingSubjectSuccession) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the succession book with an exported snapshot.
func (m *OnboardingSubjectSuccession) Restore(data []byte) error {
	return errNotImplemented
}
