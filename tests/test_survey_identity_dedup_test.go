package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-survey-02"
)

func newDedupIndex(t *testing.T) *impl.SurveyIdentityDedupIndex {
	t.Helper()
	return impl.NewSurveyIdentityDedupIndex()
}

func declareSurvey(t *testing.T, idx *impl.SurveyIdentityDedupIndex, surveyID string, anonymous bool, fields []string) impl.SurveySpec {
	t.Helper()
	spec, err := idx.DeclareSurvey(surveyID, anonymous, fields)
	if err != nil {
		t.Fatalf("DeclareSurvey(%q) failed: %v", surveyID, err)
	}
	return spec
}

func bindIdentity(t *testing.T, idx *impl.SurveyIdentityDedupIndex, surveyID, accountID string, values map[string]string) string {
	t.Helper()
	key, err := idx.BindIdentity(surveyID, accountID, values)
	if err != nil {
		t.Fatalf("BindIdentity(%q, %q) failed: %v", surveyID, accountID, err)
	}
	return key
}

func submitAnswers(t *testing.T, idx *impl.SurveyIdentityDedupIndex, submissionID, surveyID, accountID, token string, answers map[string]string) impl.Submission {
	t.Helper()
	sub, err := idx.Submit(submissionID, surveyID, accountID, token, answers)
	if err != nil {
		t.Fatalf("Submit(%q) failed: %v", submissionID, err)
	}
	return sub
}

func TestDeclareSurveyRejectsInvalidIdentityFields(t *testing.T) {
	idx := impl.NewSurveyIdentityDedupIndex()
	if _, err := idx.DeclareSurvey("s1", false, nil); !errors.Is(err, impl.ErrInvalidSurvey) {
		t.Fatalf("named survey without fields error = %v, want ErrInvalidSurvey", err)
	}
	if _, err := idx.DeclareSurvey("s2", true, []string{"phone"}); !errors.Is(err, impl.ErrInvalidSurvey) {
		t.Fatalf("anonymous survey with fields error = %v, want ErrInvalidSurvey", err)
	}
	if _, err := idx.DeclareSurvey("s3", false, []string{"phone", "phone"}); !errors.Is(err, impl.ErrInvalidSurvey) {
		t.Fatalf("duplicate identity fields error = %v, want ErrInvalidSurvey", err)
	}
}

func TestDeclareSurveyRejectsDuplicate(t *testing.T) {
	idx := newDedupIndex(t)
	declareSurvey(t, idx, "s1", false, []string{"phone"})
	if _, err := idx.DeclareSurvey("s1", false, []string{"phone"}); !errors.Is(err, impl.ErrSurveyExists) {
		t.Fatalf("duplicate survey error = %v, want ErrSurveyExists", err)
	}
}

func TestSubmitRejectsUnboundIdentity(t *testing.T) {
	idx := newDedupIndex(t)
	declareSurvey(t, idx, "s1", false, []string{"phone", "idcard"})
	if _, err := idx.Submit("sub-1", "s1", "acct-a", "", map[string]string{"q1": "a"}); !errors.Is(err, impl.ErrIdentityNotBound) {
		t.Fatalf("submit without binding error = %v, want ErrIdentityNotBound", err)
	}
	if _, err := idx.Submit("sub-2", "missing", "acct-a", "", nil); !errors.Is(err, impl.ErrSurveyNotFound) {
		t.Fatalf("submit on unknown survey error = %v, want ErrSurveyNotFound", err)
	}
}

func TestFirstSubmissionForKeyIsValid(t *testing.T) {
	idx := newDedupIndex(t)
	declareSurvey(t, idx, "s1", false, []string{"phone", "idcard"})
	key := bindIdentity(t, idx, "s1", "acct-a", map[string]string{"phone": "13800000000", "idcard": "110101"})
	sub := submitAnswers(t, idx, "sub-1", "s1", "acct-a", "", map[string]string{"q1": "a"})
	if sub.Status != impl.StatusValid || sub.Revision != 0 {
		t.Fatalf("submission = %+v, want valid revision 0", sub)
	}
	if sub.IdentityKey != key {
		t.Fatalf("submission identity key = %q, want %q", sub.IdentityKey, key)
	}
	if got := idx.CountUnique("s1"); got != 1 {
		t.Fatalf("unique count = %d, want 1", got)
	}
}

func TestSecondSubmissionSameIdentityBecomesPending(t *testing.T) {
	idx := newDedupIndex(t)
	declareSurvey(t, idx, "s1", false, []string{"phone"})
	identity := map[string]string{"phone": "13800000000"}
	bindIdentity(t, idx, "s1", "acct-a", identity)
	bindIdentity(t, idx, "s1", "acct-b", identity)
	submitAnswers(t, idx, "sub-1", "s1", "acct-a", "", map[string]string{"q1": "a"})
	second := submitAnswers(t, idx, "sub-2", "s1", "acct-b", "", map[string]string{"q1": "b"})
	if second.Status != impl.StatusPending || second.OriginalID != "sub-1" {
		t.Fatalf("second submission = %+v, want pending duplicate of sub-1", second)
	}
	if got := idx.CountUnique("s1"); got != 1 {
		t.Fatalf("unique count = %d, want 1", got)
	}
	duplicates := idx.ListDuplicates("s1")
	if len(duplicates) != 1 || duplicates[0].SubmissionID != "sub-2" {
		t.Fatalf("duplicates = %+v, want only sub-2", duplicates)
	}
}

func TestPendingStaysOutOfStatistics(t *testing.T) {
	idx := newDedupIndex(t)
	declareSurvey(t, idx, "s1", false, []string{"phone"})
	identity := map[string]string{"phone": "13800000000"}
	bindIdentity(t, idx, "s1", "acct-a", identity)
	bindIdentity(t, idx, "s1", "acct-b", identity)
	submitAnswers(t, idx, "sub-1", "s1", "acct-a", "", map[string]string{"q1": "a"})
	submitAnswers(t, idx, "sub-2", "s1", "acct-b", "", map[string]string{"q1": "b"})
	if got := idx.CountUnique("s1"); got != 1 {
		t.Fatalf("unique count = %d, want 1", got)
	}
	if revisions := idx.Revisions("sub-1"); len(revisions) != 0 {
		t.Fatalf("revisions before adoption = %+v, want none", revisions)
	}
	dup, err := idx.DetectDuplicate("sub-2")
	if err != nil {
		t.Fatalf("DetectDuplicate(sub-2) failed: %v", err)
	}
	if dup.OriginalID != "sub-1" || dup.IdentityKey == "" {
		t.Fatalf("duplicate record = %+v, want original sub-1 with an identity key", dup)
	}
	if _, err := idx.DetectDuplicate("sub-1"); !errors.Is(err, impl.ErrNotDuplicate) {
		t.Fatalf("detect on primary error = %v, want ErrNotDuplicate", err)
	}
}

func TestAdoptRevisionKeepsOriginalReadOnly(t *testing.T) {
	idx := newDedupIndex(t)
	declareSurvey(t, idx, "s1", false, []string{"phone"})
	identity := map[string]string{"phone": "13800000000"}
	bindIdentity(t, idx, "s1", "acct-a", identity)
	bindIdentity(t, idx, "s1", "acct-b", identity)
	submitAnswers(t, idx, "sub-1", "s1", "acct-a", "", map[string]string{"q1": "a", "q2": "b"})
	submitAnswers(t, idx, "sub-2", "s1", "acct-b", "", map[string]string{"q1": "x", "q2": "b"})
	revision, err := idx.AdoptRevision("sub-2")
	if err != nil {
		t.Fatalf("AdoptRevision(sub-2) failed: %v", err)
	}
	if revision.Revision != 1 || revision.Status != impl.StatusAdopted || revision.OriginalID != "sub-1" {
		t.Fatalf("revision = %+v, want revision 1 adopted from sub-1", revision)
	}
	original, ok := idx.SubmissionAt("sub-1")
	if !ok {
		t.Fatalf("original submission missing after adoption")
	}
	if original.Status != impl.StatusValid || original.Revision != 0 || original.Answers["q1"] != "a" {
		t.Fatalf("original after adoption = %+v, want unchanged valid revision 0", original)
	}
	revisions := idx.Revisions("sub-1")
	if len(revisions) != 1 || revisions[0].SubmissionID != "sub-2" || revisions[0].Answers["q1"] != "x" {
		t.Fatalf("revisions = %+v, want adopted sub-2", revisions)
	}
	if got := idx.CountUnique("s1"); got != 1 {
		t.Fatalf("unique count after adoption = %d, want 1", got)
	}
	if duplicates := idx.ListDuplicates("s1"); len(duplicates) != 0 {
		t.Fatalf("duplicates after adoption = %+v, want none", duplicates)
	}
}

func TestAdoptNonPendingRejected(t *testing.T) {
	idx := newDedupIndex(t)
	declareSurvey(t, idx, "s1", false, []string{"phone"})
	bindIdentity(t, idx, "s1", "acct-a", map[string]string{"phone": "138"})
	submitAnswers(t, idx, "sub-1", "s1", "acct-a", "", map[string]string{"q1": "a"})
	if _, err := idx.AdoptRevision("sub-1"); !errors.Is(err, impl.ErrPendingNotOpen) {
		t.Fatalf("adopt primary error = %v, want ErrPendingNotOpen", err)
	}
	if _, err := idx.AdoptRevision("missing"); !errors.Is(err, impl.ErrSubmissionNotFound) {
		t.Fatalf("adopt missing error = %v, want ErrSubmissionNotFound", err)
	}
}

func TestDiscardPendingClosesWithoutMerging(t *testing.T) {
	idx := newDedupIndex(t)
	declareSurvey(t, idx, "s1", false, []string{"phone"})
	identity := map[string]string{"phone": "138"}
	bindIdentity(t, idx, "s1", "acct-a", identity)
	bindIdentity(t, idx, "s1", "acct-b", identity)
	submitAnswers(t, idx, "sub-1", "s1", "acct-a", "", map[string]string{"q1": "a"})
	submitAnswers(t, idx, "sub-2", "s1", "acct-b", "", map[string]string{"q1": "b"})
	discarded, err := idx.DiscardPending("sub-2")
	if err != nil {
		t.Fatalf("DiscardPending(sub-2) failed: %v", err)
	}
	if discarded.Status != impl.StatusDiscarded {
		t.Fatalf("discarded status = %q, want %q", discarded.Status, impl.StatusDiscarded)
	}
	if duplicates := idx.ListDuplicates("s1"); len(duplicates) != 0 {
		t.Fatalf("duplicates after discard = %+v, want none", duplicates)
	}
	if _, err := idx.AdoptRevision("sub-2"); !errors.Is(err, impl.ErrPendingNotOpen) {
		t.Fatalf("adopt discarded error = %v, want ErrPendingNotOpen", err)
	}
	if got := idx.CountUnique("s1"); got != 1 {
		t.Fatalf("unique count after discard = %d, want 1", got)
	}
}

func TestMergePendingPreviewsFieldChanges(t *testing.T) {
	idx := newDedupIndex(t)
	declareSurvey(t, idx, "s1", false, []string{"phone"})
	identity := map[string]string{"phone": "138"}
	bindIdentity(t, idx, "s1", "acct-a", identity)
	bindIdentity(t, idx, "s1", "acct-b", identity)
	submitAnswers(t, idx, "sub-1", "s1", "acct-a", "", map[string]string{"q1": "a", "q2": "b"})
	submitAnswers(t, idx, "sub-2", "s1", "acct-b", "", map[string]string{"q1": "x", "q3": "c"})
	preview, err := idx.MergePending("sub-2")
	if err != nil {
		t.Fatalf("MergePending(sub-2) failed: %v", err)
	}
	if preview.OriginalID != "sub-1" || preview.PendingID != "sub-2" || len(preview.Changes) != 3 {
		t.Fatalf("preview = %+v, want 3 changes against sub-1", preview)
	}
	want := []impl.FieldChange{
		{Field: "q1", Original: "a", Pending: "x"},
		{Field: "q2", Original: "b", Pending: ""},
		{Field: "q3", Original: "", Pending: "c"},
	}
	for i, change := range preview.Changes {
		if change != want[i] {
			t.Fatalf("change %d = %+v, want %+v", i, change, want[i])
		}
	}
	if _, err := idx.MergePending("sub-1"); !errors.Is(err, impl.ErrPendingNotOpen) {
		t.Fatalf("merge on primary error = %v, want ErrPendingNotOpen", err)
	}
	original, ok := idx.SubmissionAt("sub-1")
	if !ok || original.Answers["q1"] != "a" {
		t.Fatalf("original answers changed by preview: %+v", original)
	}
	if duplicates := idx.ListDuplicates("s1"); len(duplicates) != 1 {
		t.Fatalf("duplicates after preview = %+v, want open sub-2", duplicates)
	}
}

func TestAnonymousSurveyDedupesByToken(t *testing.T) {
	idx := newDedupIndex(t)
	declareSurvey(t, idx, "anon", true, nil)
	first := submitAnswers(t, idx, "sub-1", "anon", "acct-a", "tok-1", map[string]string{"q1": "a"})
	if first.Status != impl.StatusValid || first.IdentityKey != "" {
		t.Fatalf("anonymous submission = %+v, want valid without identity key", first)
	}
	second := submitAnswers(t, idx, "sub-2", "anon", "acct-b", "tok-2", map[string]string{"q1": "b"})
	if second.Status != impl.StatusValid {
		t.Fatalf("second anonymous submission = %+v, want valid", second)
	}
	if _, err := idx.Submit("sub-3", "anon", "acct-c", "tok-1", nil); !errors.Is(err, impl.ErrDuplicateToken) {
		t.Fatalf("reused token error = %v, want ErrDuplicateToken", err)
	}
	if got := idx.CountUnique("anon"); got != 2 {
		t.Fatalf("unique count = %d, want 2", got)
	}
}

func TestAnonymousSubmissionSkipsIdentity(t *testing.T) {
	idx := newDedupIndex(t)
	declareSurvey(t, idx, "anon", true, nil)
	sub := submitAnswers(t, idx, "sub-1", "anon", "acct-a", "tok-1", map[string]string{"q1": "a"})
	if sub.IdentityKey != "" {
		t.Fatalf("anonymous identity key = %q, want empty", sub.IdentityKey)
	}
	explanation, err := idx.ExplainIdentity("sub-1")
	if err != nil {
		t.Fatalf("ExplainIdentity(sub-1) failed: %v", err)
	}
	if len(explanation.Fields) != 0 || explanation.Key != "" || !explanation.Primary {
		t.Fatalf("anonymous explanation = %+v, want primary with no identity fields", explanation)
	}
	if got := idx.CountUnique("anon"); got != 1 {
		t.Fatalf("unique count = %d, want 1", got)
	}
}

func TestExplainIdentityListsDeclaredFields(t *testing.T) {
	idx := newDedupIndex(t)
	declareSurvey(t, idx, "s1", false, []string{"phone", "idcard"})
	key := bindIdentity(t, idx, "s1", "acct-a", map[string]string{"phone": "138", "idcard": "X9"})
	submitAnswers(t, idx, "sub-1", "s1", "acct-a", "", map[string]string{"q1": "a"})
	explanation, err := idx.ExplainIdentity("sub-1")
	if err != nil {
		t.Fatalf("ExplainIdentity(sub-1) failed: %v", err)
	}
	if explanation.Key != key || explanation.AccountID != "acct-a" || !explanation.Primary {
		t.Fatalf("explanation = %+v, want primary key %q for acct-a", explanation, key)
	}
	if len(explanation.Fields) != 2 {
		t.Fatalf("identity field count = %d, want 2", len(explanation.Fields))
	}
	if explanation.Fields[0] != (impl.IdentityField{Name: "phone", Value: "138"}) {
		t.Fatalf("first identity field = %+v, want phone=138", explanation.Fields[0])
	}
	if explanation.Fields[1] != (impl.IdentityField{Name: "idcard", Value: "X9"}) {
		t.Fatalf("second identity field = %+v, want idcard=X9", explanation.Fields[1])
	}
}

func TestBindIdentityRejectsIncomplete(t *testing.T) {
	idx := newDedupIndex(t)
	declareSurvey(t, idx, "s1", false, []string{"phone", "idcard"})
	declareSurvey(t, idx, "anon", true, nil)
	if _, err := idx.BindIdentity("s1", "acct-a", map[string]string{"phone": "138"}); !errors.Is(err, impl.ErrIncompleteIdentity) {
		t.Fatalf("missing field error = %v, want ErrIncompleteIdentity", err)
	}
	if _, err := idx.BindIdentity("s1", "acct-a", map[string]string{"phone": "138", "idcard": ""}); !errors.Is(err, impl.ErrIncompleteIdentity) {
		t.Fatalf("empty field error = %v, want ErrIncompleteIdentity", err)
	}
	if _, err := idx.BindIdentity("anon", "acct-a", map[string]string{"phone": "138"}); !errors.Is(err, impl.ErrAnonymousIdentity) {
		t.Fatalf("bind on anonymous survey error = %v, want ErrAnonymousIdentity", err)
	}
	if _, err := idx.BindIdentity("missing", "acct-a", map[string]string{"phone": "138"}); !errors.Is(err, impl.ErrSurveyNotFound) {
		t.Fatalf("bind on unknown survey error = %v, want ErrSurveyNotFound", err)
	}
}

func TestConcurrentIdentitySubmissionsKeepOneValid(t *testing.T) {
	idx := newDedupIndex(t)
	declareSurvey(t, idx, "s1", false, []string{"phone"})
	identity := map[string]string{"phone": "13800000000"}
	const workers = 10
	for i := 0; i < workers; i++ {
		bindIdentity(t, idx, "s1", fmt.Sprintf("acct-%d", i), identity)
	}
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			_, err := idx.Submit(fmt.Sprintf("sub-%d", n), "s1", fmt.Sprintf("acct-%d", n), "", map[string]string{"q1": "a"})
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Submit failed: %v", err)
		}
	}
	if got := idx.CountUnique("s1"); got != 1 {
		t.Fatalf("unique count = %d, want 1", got)
	}
	if got := len(idx.ListDuplicates("s1")); got != workers-1 {
		t.Fatalf("pending count = %d, want %d", got, workers-1)
	}
}
