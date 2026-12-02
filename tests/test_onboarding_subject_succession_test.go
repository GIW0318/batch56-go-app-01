package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-onboarding-04"
)

const naturalKey = "91330000ABC"

func mustSubjectFile(t *testing.T, m *impl.OnboardingSubjectSuccession, subjectID, key string) {
	t.Helper()
	if err := m.AddSubjectFile(subjectID, key); err != nil {
		t.Fatalf("AddSubjectFile(%q, %q) failed: %v", subjectID, key, err)
	}
}

func mustQualification(t *testing.T, m *impl.OnboardingSubjectSuccession, subjectID, qualID string, version int) {
	t.Helper()
	if err := m.AddQualification(subjectID, qualID, version); err != nil {
		t.Fatalf("AddQualification(%q, %q, %d) failed: %v", subjectID, qualID, version, err)
	}
}

func mustApplication(t *testing.T, m *impl.OnboardingSubjectSuccession, subjectID, appID, qualID string, submittedAt int64, conclusion string) {
	t.Helper()
	if err := m.AddPendingApplication(subjectID, appID, qualID, submittedAt, conclusion); err != nil {
		t.Fatalf("AddPendingApplication(%q, %q) failed: %v", appID, qualID, err)
	}
}

func mustDraftChange(t *testing.T, m *impl.OnboardingSubjectSuccession, changeID, fromSubject, toSubject string) {
	t.Helper()
	if err := m.DraftChange(changeID, fromSubject, toSubject); err != nil {
		t.Fatalf("DraftChange(%q) failed: %v", changeID, err)
	}
}

func mustClassify(t *testing.T, m *impl.OnboardingSubjectSuccession, changeID, qualID, class string) {
	t.Helper()
	if err := m.ClassifyQualification(changeID, qualID, class); err != nil {
		t.Fatalf("ClassifyQualification(%q, %q) failed: %v", changeID, qualID, err)
	}
}

func mustSubmitChange(t *testing.T, m *impl.OnboardingSubjectSuccession, changeID string) {
	t.Helper()
	if err := m.SubmitChange(changeID); err != nil {
		t.Fatalf("SubmitChange(%q) failed: %v", changeID, err)
	}
}

func mustVerifyInherited(t *testing.T, m *impl.OnboardingSubjectSuccession, changeID, qualID string) {
	t.Helper()
	if err := m.VerifyInherited(changeID, qualID); err != nil {
		t.Fatalf("VerifyInherited(%q, %q) failed: %v", changeID, qualID, err)
	}
}

func mustTakeEffect(t *testing.T, m *impl.OnboardingSubjectSuccession, changeID string) int {
	t.Helper()
	rebound, err := m.TakeEffect(changeID, 2_000_000)
	if err != nil {
		t.Fatalf("TakeEffect(%q) failed: %v", changeID, err)
	}
	return rebound
}

// threeClassSetup builds one old subject with inherited, reverify and
// non-inheritable qualifications, all classified on a draft change.
func threeClassSetup(t *testing.T) (*impl.OnboardingSubjectSuccession, string) {
	t.Helper()
	m := impl.NewOnboardingSubjectSuccession()
	mustSubjectFile(t, m, "s1", naturalKey)
	mustQualification(t, m, "s1", "q1", 2)
	mustQualification(t, m, "s1", "q2", 3)
	mustQualification(t, m, "s1", "q3", 5)
	mustDraftChange(t, m, "ch1", "s1", "s2")
	mustClassify(t, m, "ch1", "q1", impl.QualClassInherit)
	mustClassify(t, m, "ch1", "q2", impl.QualClassReverify)
	mustClassify(t, m, "ch1", "q3", impl.QualClassNonInherit)
	return m, "ch1"
}

func TestDuplicateNaturalKeyRejected(t *testing.T) {
	m := impl.NewOnboardingSubjectSuccession()
	mustSubjectFile(t, m, "s1", naturalKey)

	if err := m.AddSubjectFile("s2", naturalKey); !errors.Is(err, impl.ErrNaturalKeyTaken) {
		t.Fatalf("duplicate key error = %v, want ErrNaturalKeyTaken", err)
	}
	valid := m.ValidSubjects(naturalKey)
	if len(valid) != 1 || valid[0] != "s1" {
		t.Fatalf("valid subjects = %v, want [s1]", valid)
	}
	if err := m.AddSubjectFile("s1", "other-key"); !errors.Is(err, impl.ErrSubjectExists) {
		t.Fatalf("duplicate subject error = %v, want ErrSubjectExists", err)
	}
	if err := m.AddSubjectFile("", "key-3"); !errors.Is(err, impl.ErrInvalidSubject) {
		t.Fatalf("blank subject error = %v, want ErrInvalidSubject", err)
	}
}

func TestDraftChangeRequiresKnownSource(t *testing.T) {
	m := impl.NewOnboardingSubjectSuccession()
	mustSubjectFile(t, m, "s1", naturalKey)

	if err := m.DraftChange("ch1", "missing", "s2"); !errors.Is(err, impl.ErrSubjectNotFound) {
		t.Fatalf("missing source error = %v, want ErrSubjectNotFound", err)
	}
	mustDraftChange(t, m, "ch2", "s1", "s2")
	if err := m.DraftChange("ch2", "s1", "s2"); !errors.Is(err, impl.ErrChangeExists) {
		t.Fatalf("duplicate change error = %v, want ErrChangeExists", err)
	}
	state, err := m.ChangeState("ch2")
	if err != nil {
		t.Fatalf("ChangeState(ch2) failed: %v", err)
	}
	if state != impl.ChangeDraft {
		t.Fatalf("state = %q, want %q", state, impl.ChangeDraft)
	}
}

func TestSubmitChangeRequiresFullClassification(t *testing.T) {
	m := impl.NewOnboardingSubjectSuccession()
	mustSubjectFile(t, m, "s1", naturalKey)
	mustQualification(t, m, "s1", "q1", 1)
	mustQualification(t, m, "s1", "q2", 1)
	mustDraftChange(t, m, "ch1", "s1", "s2")
	mustClassify(t, m, "ch1", "q1", impl.QualClassInherit)

	if err := m.SubmitChange("ch1"); !errors.Is(err, impl.ErrClassificationIncomplete) {
		t.Fatalf("submit with missing class error = %v, want ErrClassificationIncomplete", err)
	}
	state, err := m.ChangeState("ch1")
	if err != nil {
		t.Fatalf("ChangeState(ch1) failed: %v", err)
	}
	if state != impl.ChangeDraft {
		t.Fatalf("state after rejected submit = %q, want %q", state, impl.ChangeDraft)
	}
}

func TestClassifyRejectsUnknownClass(t *testing.T) {
	m := impl.NewOnboardingSubjectSuccession()
	mustSubjectFile(t, m, "s1", naturalKey)
	mustQualification(t, m, "s1", "q1", 1)
	mustDraftChange(t, m, "ch1", "s1", "s2")

	if err := m.ClassifyQualification("ch1", "q1", "keep"); !errors.Is(err, impl.ErrInvalidClass) {
		t.Fatalf("unknown class error = %v, want ErrInvalidClass", err)
	}
	if err := m.ClassifyQualification("ch1", "missing", impl.QualClassInherit); !errors.Is(err, impl.ErrQualificationNotFound) {
		t.Fatalf("unknown qualification error = %v, want ErrQualificationNotFound", err)
	}
	mustClassify(t, m, "ch1", "q1", impl.QualClassInherit)
	if err := m.ClassifyQualification("ch1", "q1", impl.QualClassReverify); !errors.Is(err, impl.ErrAlreadyClassified) {
		t.Fatalf("second class error = %v, want ErrAlreadyClassified", err)
	}
}

func TestSubmitFreezesOldSubject(t *testing.T) {
	m, changeID := threeClassSetup(t)
	mustSubmitChange(t, m, changeID)

	state, err := m.ChangeState(changeID)
	if err != nil {
		t.Fatalf("ChangeState failed: %v", err)
	}
	if state != impl.ChangePending {
		t.Fatalf("state = %q, want %q", state, impl.ChangePending)
	}
	writable, err := m.CanWrite("s1")
	if err != nil {
		t.Fatalf("CanWrite(s1) failed: %v", err)
	}
	if writable {
		t.Fatal("old subject writable after submit, want read-only")
	}
	writable, err = m.CanWrite("s2")
	if err != nil {
		t.Fatalf("CanWrite(s2) failed: %v", err)
	}
	if writable {
		t.Fatal("new subject writable before effect, want read-only")
	}
}

func TestTakeEffectRequiresReverify(t *testing.T) {
	m, changeID := threeClassSetup(t)
	mustSubmitChange(t, m, changeID)

	if _, err := m.TakeEffect(changeID, 2_000_000); !errors.Is(err, impl.ErrVerificationPending) {
		t.Fatalf("effect without reverify error = %v, want ErrVerificationPending", err)
	}
	state, err := m.ChangeState(changeID)
	if err != nil {
		t.Fatalf("ChangeState failed: %v", err)
	}
	if state != impl.ChangeHung {
		t.Fatalf("state = %q, want %q", state, impl.ChangeHung)
	}
	writable, err := m.CanWrite("s1")
	if err != nil {
		t.Fatalf("CanWrite(s1) failed: %v", err)
	}
	if writable {
		t.Fatal("old subject writable while hung, want read-only")
	}
}

func TestVerifyInheritedRejectsWrongClass(t *testing.T) {
	m, changeID := threeClassSetup(t)
	mustSubmitChange(t, m, changeID)

	if err := m.VerifyInherited(changeID, "q1"); !errors.Is(err, impl.ErrNotReverifyClass) {
		t.Fatalf("verify inherit class error = %v, want ErrNotReverifyClass", err)
	}
	if err := m.VerifyInherited(changeID, "q3"); !errors.Is(err, impl.ErrNotReverifyClass) {
		t.Fatalf("verify noninherit class error = %v, want ErrNotReverifyClass", err)
	}
	mustVerifyInherited(t, m, changeID, "q2")
}

func TestTakeEffectTransfersThreeClasses(t *testing.T) {
	m, changeID := threeClassSetup(t)
	mustSubmitChange(t, m, changeID)
	mustVerifyInherited(t, m, changeID, "q2")
	mustTakeEffect(t, m, changeID)

	items, err := m.InheritedItems(changeID)
	if err != nil {
		t.Fatalf("InheritedItems failed: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("items = %d, want 3", len(items))
	}
	want := []impl.InheritItem{
		{QualificationID: "q1", Class: impl.QualClassInherit, OldVersion: 2, NewVersion: 2, Status: impl.ItemStatusInherited},
		{QualificationID: "q2", Class: impl.QualClassReverify, OldVersion: 3, NewVersion: 4, Status: impl.ItemStatusReverified},
		{QualificationID: "q3", Class: impl.QualClassNonInherit, OldVersion: 5, NewVersion: 0, Status: impl.ItemStatusVoided},
	}
	for i := range want {
		if items[i] != want[i] {
			t.Fatalf("item[%d] = %+v, want %+v", i, items[i], want[i])
		}
	}
}

func TestTakeEffectSwitchesWritability(t *testing.T) {
	m, changeID := threeClassSetup(t)
	mustSubmitChange(t, m, changeID)
	mustVerifyInherited(t, m, changeID, "q2")
	mustTakeEffect(t, m, changeID)

	writable, err := m.CanWrite("s1")
	if err != nil {
		t.Fatalf("CanWrite(s1) failed: %v", err)
	}
	if writable {
		t.Fatal("old subject writable after effect, want read-only")
	}
	writable, err = m.CanWrite("s2")
	if err != nil {
		t.Fatalf("CanWrite(s2) failed: %v", err)
	}
	if !writable {
		t.Fatal("new subject read-only after effect, want writable")
	}
	state, err := m.ChangeState(changeID)
	if err != nil {
		t.Fatalf("ChangeState failed: %v", err)
	}
	if state != impl.ChangeEffective {
		t.Fatalf("state = %q, want %q", state, impl.ChangeEffective)
	}
}

func TestTakeEffectKeepsSingleValidFile(t *testing.T) {
	m, changeID := threeClassSetup(t)
	before := m.ValidSubjects(naturalKey)
	if len(before) != 1 || before[0] != "s1" {
		t.Fatalf("valid subjects before effect = %v, want [s1]", before)
	}

	mustSubmitChange(t, m, changeID)
	mustVerifyInherited(t, m, changeID, "q2")
	mustTakeEffect(t, m, changeID)

	after := m.ValidSubjects(naturalKey)
	if len(after) != 1 || after[0] != "s2" {
		t.Fatalf("valid subjects after effect = %v, want [s2]", after)
	}
}

func TestApplicationsRebindInSubmitOrder(t *testing.T) {
	m := impl.NewOnboardingSubjectSuccession()
	mustSubjectFile(t, m, "s1", naturalKey)
	mustQualification(t, m, "s1", "q1", 2)
	mustApplication(t, m, "s1", "a300", "q1", 300, "approved")
	mustApplication(t, m, "s1", "a100", "q1", 100, "approved")
	mustApplication(t, m, "s1", "a200", "q1", 200, "rejected")
	mustDraftChange(t, m, "ch1", "s1", "s2")
	mustClassify(t, m, "ch1", "q1", impl.QualClassInherit)
	mustSubmitChange(t, m, "ch1")
	if rebound := mustTakeEffect(t, m, "ch1"); rebound != 3 {
		t.Fatalf("rebound = %d, want 3", rebound)
	}

	apps := m.ApplicationsOf("s2")
	if len(apps) != 3 {
		t.Fatalf("applications of s2 = %d, want 3", len(apps))
	}
	wantOrder := []string{"a100", "a200", "a300"}
	wantConclusion := []string{"approved", "rejected", "approved"}
	for i := range wantOrder {
		if apps[i].ID != wantOrder[i] {
			t.Fatalf("apps[%d].ID = %q, want %q", i, apps[i].ID, wantOrder[i])
		}
		if apps[i].SubjectID != "s2" {
			t.Fatalf("apps[%d].SubjectID = %q, want s2", i, apps[i].SubjectID)
		}
		if apps[i].Conclusion != wantConclusion[i] {
			t.Fatalf("apps[%d].Conclusion = %q, want %q", i, apps[i].Conclusion, wantConclusion[i])
		}
		if apps[i].SubmittedAt != int64((i+1)*100) {
			t.Fatalf("apps[%d].SubmittedAt = %d", i, apps[i].SubmittedAt)
		}
	}
	if left := m.ApplicationsOf("s1"); len(left) != 0 {
		t.Fatalf("applications left on s1 = %v", left)
	}
}

func TestReverifiedQualificationAppsNeedReverify(t *testing.T) {
	m := impl.NewOnboardingSubjectSuccession()
	mustSubjectFile(t, m, "s1", naturalKey)
	mustQualification(t, m, "s1", "q1", 2)
	mustQualification(t, m, "s1", "q2", 3)
	mustQualification(t, m, "s1", "q3", 5)
	mustApplication(t, m, "s1", "a1", "q1", 100, "approved")
	mustApplication(t, m, "s1", "a2", "q2", 200, "approved")
	mustApplication(t, m, "s1", "a3", "q3", 300, "approved")
	mustDraftChange(t, m, "ch1", "s1", "s2")
	mustClassify(t, m, "ch1", "q1", impl.QualClassInherit)
	mustClassify(t, m, "ch1", "q2", impl.QualClassReverify)
	mustClassify(t, m, "ch1", "q3", impl.QualClassNonInherit)
	mustSubmitChange(t, m, "ch1")
	mustVerifyInherited(t, m, "ch1", "q2")
	mustTakeEffect(t, m, "ch1")

	cases := []struct {
		appID string
		want  bool
	}{
		{appID: "a1", want: false},
		{appID: "a2", want: true},
		{appID: "a3", want: true},
	}
	for _, c := range cases {
		app, ok := m.Application(c.appID)
		if !ok {
			t.Fatalf("Application(%q) not found", c.appID)
		}
		if app.SubjectID != "s2" {
			t.Fatalf("app %q subject = %q, want s2", c.appID, app.SubjectID)
		}
		if app.NeedsReverify != c.want {
			t.Fatalf("app %q NeedsReverify = %v, want %v", c.appID, app.NeedsReverify, c.want)
		}
	}
}

func TestAbortChangeRestoresOldSubject(t *testing.T) {
	m, changeID := threeClassSetup(t)
	mustSubmitChange(t, m, changeID)

	if err := m.AbortChange(changeID); err != nil {
		t.Fatalf("AbortChange failed: %v", err)
	}
	state, err := m.ChangeState(changeID)
	if err != nil {
		t.Fatalf("ChangeState failed: %v", err)
	}
	if state != impl.ChangeAborted {
		t.Fatalf("state = %q, want %q", state, impl.ChangeAborted)
	}
	writable, err := m.CanWrite("s1")
	if err != nil {
		t.Fatalf("CanWrite(s1) failed: %v", err)
	}
	if !writable {
		t.Fatal("old subject read-only after abort, want writable")
	}
	writable, err = m.CanWrite("s2")
	if err != nil {
		t.Fatalf("CanWrite(s2) failed: %v", err)
	}
	if writable {
		t.Fatal("new subject writable after abort, want read-only")
	}
	valid := m.ValidSubjects(naturalKey)
	if len(valid) != 1 || valid[0] != "s1" {
		t.Fatalf("valid subjects after abort = %v, want [s1]", valid)
	}
}

func TestAbortFromHungRestoresOldSubject(t *testing.T) {
	m, changeID := threeClassSetup(t)
	mustSubmitChange(t, m, changeID)
	if _, err := m.TakeEffect(changeID, 2_000_000); !errors.Is(err, impl.ErrVerificationPending) {
		t.Fatalf("effect error = %v, want ErrVerificationPending", err)
	}

	if err := m.AbortChange(changeID); err != nil {
		t.Fatalf("AbortChange from hung failed: %v", err)
	}
	state, err := m.ChangeState(changeID)
	if err != nil {
		t.Fatalf("ChangeState failed: %v", err)
	}
	if state != impl.ChangeAborted {
		t.Fatalf("state = %q, want %q", state, impl.ChangeAborted)
	}
	writable, err := m.CanWrite("s1")
	if err != nil {
		t.Fatalf("CanWrite(s1) failed: %v", err)
	}
	if !writable {
		t.Fatal("old subject read-only after abort from hung, want writable")
	}
}

func TestSnapshotRestoresBindings(t *testing.T) {
	m, changeID := threeClassSetup(t)
	mustApplication(t, m, "s1", "a2", "q1", 200, "approved")
	mustApplication(t, m, "s1", "a1", "q1", 100, "approved")
	mustSubmitChange(t, m, changeID)
	mustVerifyInherited(t, m, changeID, "q2")
	mustTakeEffect(t, m, changeID)

	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewOnboardingSubjectSuccession()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	state, err := restored.ChangeState(changeID)
	if err != nil {
		t.Fatalf("restored ChangeState failed: %v", err)
	}
	if state != impl.ChangeEffective {
		t.Fatalf("restored state = %q, want %q", state, impl.ChangeEffective)
	}
	valid := restored.ValidSubjects(naturalKey)
	if len(valid) != 1 || valid[0] != "s2" {
		t.Fatalf("restored valid subjects = %v, want [s2]", valid)
	}
	apps := restored.ApplicationsOf("s2")
	if len(apps) != 2 || apps[0].ID != "a1" || apps[1].ID != "a2" {
		t.Fatalf("restored applications = %+v", apps)
	}
	items, err := restored.InheritedItems(changeID)
	if err != nil {
		t.Fatalf("restored InheritedItems failed: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("restored items = %d, want 3", len(items))
	}
}
