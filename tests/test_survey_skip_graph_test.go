package task

import (
	"errors"
	"slices"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-survey-04"
)

func surveyQuestions() []impl.Question {
	return []impl.Question{
		{ID: "q1", Text: "是否购买", Required: true},
		{ID: "q2", Text: "购买渠道", Required: true, DependsOn: "q1", DependsValue: "yes"},
		{ID: "q3", Text: "预算档位", Required: false, DependsOn: "q2", DependsValue: "online"},
		{ID: "q4", Text: "放弃原因", Required: false, DependsOn: "q1", DependsValue: "no"},
	}
}

func buildSurveyVersion(t *testing.T, versionID string, entry string, questions []impl.Question) *impl.SurveySkipGraphValidator {
	t.Helper()
	validator := impl.NewSurveySkipGraphValidator()
	for _, question := range questions {
		if err := validator.AddQuestion(versionID, question); err != nil {
			t.Fatalf("AddQuestion(%q) failed: %v", question.ID, err)
		}
	}
	if err := validator.SetEntry(versionID, entry); err != nil {
		t.Fatalf("SetEntry(%q) failed: %v", entry, err)
	}
	if _, err := validator.PublishVersion(versionID); err != nil {
		t.Fatalf("PublishVersion(%q) failed: %v", versionID, err)
	}
	return validator
}

func publishedSurvey(t *testing.T) *impl.SurveySkipGraphValidator {
	t.Helper()
	return buildSurveyVersion(t, "v1", "q1", surveyQuestions())
}

func answersOf(pairs ...string) []impl.Answer {
	result := make([]impl.Answer, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		result = append(result, impl.Answer{QuestionID: pairs[i], Value: pairs[i+1]})
	}
	return result
}

func TestAddQuestionRejectsInvalidAndDuplicate(t *testing.T) {
	validator := impl.NewSurveySkipGraphValidator()
	if err := validator.AddQuestion("v1", impl.Question{ID: "", Text: "空标识"}); !errors.Is(err, impl.ErrInvalidQuestion) {
		t.Fatalf("empty question id error = %v, want ErrInvalidQuestion", err)
	}
	if err := validator.AddQuestion("v1", impl.Question{ID: "q1", Text: "是否购买"}); err != nil {
		t.Fatalf("first AddQuestion failed: %v", err)
	}
	if err := validator.AddQuestion("v1", impl.Question{ID: "q1", Text: "重复"}); !errors.Is(err, impl.ErrDuplicateQuestion) {
		t.Fatalf("duplicate question error = %v, want ErrDuplicateQuestion", err)
	}
}

func TestAddQuestionAfterPublishRejected(t *testing.T) {
	validator := publishedSurvey(t)
	err := validator.AddQuestion("v1", impl.Question{ID: "q5", Text: "新增题"})
	if !errors.Is(err, impl.ErrVersionPublished) {
		t.Fatalf("AddQuestion on published version error = %v, want ErrVersionPublished", err)
	}
	graph, err := validator.GetVersionGraph("v1")
	if err != nil {
		t.Fatalf("GetVersionGraph failed: %v", err)
	}
	if len(graph.Questions) != 4 {
		t.Fatalf("question count after rejected add = %d, want 4", len(graph.Questions))
	}
}

func TestPublishRequiresEntry(t *testing.T) {
	validator := impl.NewSurveySkipGraphValidator()
	for _, question := range surveyQuestions() {
		if err := validator.AddQuestion("v1", question); err != nil {
			t.Fatalf("AddQuestion(%q) failed: %v", question.ID, err)
		}
	}
	if _, err := validator.PublishVersion("v1"); !errors.Is(err, impl.ErrEntryNotSet) {
		t.Fatalf("publish without entry error = %v, want ErrEntryNotSet", err)
	}
}

func TestPublishRejectsDanglingReference(t *testing.T) {
	questions := []impl.Question{
		{ID: "q1", Text: "入口", Required: true},
		{ID: "q2", Text: "悬空依赖", DependsOn: "ghost", DependsValue: "yes"},
	}
	validator := impl.NewSurveySkipGraphValidator()
	for _, question := range questions {
		if err := validator.AddQuestion("v1", question); err != nil {
			t.Fatalf("AddQuestion(%q) failed: %v", question.ID, err)
		}
	}
	if err := validator.SetEntry("v1", "q1"); err != nil {
		t.Fatalf("SetEntry failed: %v", err)
	}
	if _, err := validator.PublishVersion("v1"); !errors.Is(err, impl.ErrDanglingQuestion) {
		t.Fatalf("dangling dependency error = %v, want ErrDanglingQuestion", err)
	}
	report, err := validator.DetectCycle("v1")
	if err != nil {
		t.Fatalf("DetectCycle failed: %v", err)
	}
	if report.HasCycle || !slices.Contains(report.Missing, "ghost") {
		t.Fatalf("cycle report = %+v, want no cycle and missing ghost", report)
	}
}

func TestPublishRejectsCycle(t *testing.T) {
	questions := []impl.Question{
		{ID: "q1", Text: "入口", Required: true},
		{ID: "q2", Text: "第二题", DependsOn: "q3", DependsValue: "yes"},
		{ID: "q3", Text: "第三题", DependsOn: "q2", DependsValue: "yes"},
	}
	validator := impl.NewSurveySkipGraphValidator()
	for _, question := range questions {
		if err := validator.AddQuestion("v1", question); err != nil {
			t.Fatalf("AddQuestion(%q) failed: %v", question.ID, err)
		}
	}
	if err := validator.SetEntry("v1", "q1"); err != nil {
		t.Fatalf("SetEntry failed: %v", err)
	}
	if _, err := validator.PublishVersion("v1"); !errors.Is(err, impl.ErrGraphCycle) {
		t.Fatalf("cyclic graph error = %v, want ErrGraphCycle", err)
	}
	report, err := validator.DetectCycle("v1")
	if err != nil {
		t.Fatalf("DetectCycle failed: %v", err)
	}
	if !report.HasCycle || len(report.Path) < 3 || report.Path[0] != report.Path[len(report.Path)-1] {
		t.Fatalf("cycle report = %+v, want a closed path", report)
	}
	if !slices.Contains(report.Path, "q2") || !slices.Contains(report.Path, "q3") {
		t.Fatalf("cycle path = %v, want q2 and q3", report.Path)
	}
}

func TestResolveVisibilityFollowsGraph(t *testing.T) {
	validator := publishedSurvey(t)
	cases := []struct {
		name    string
		answers []impl.Answer
		want    []string
	}{
		{name: "empty", answers: nil, want: []string{"q1"}},
		{name: "buy yes", answers: answersOf("q1", "yes"), want: []string{"q1", "q2"}},
		{name: "online", answers: answersOf("q1", "yes", "q2", "online"), want: []string{"q1", "q2", "q3"}},
		{name: "buy no", answers: answersOf("q1", "no"), want: []string{"q1", "q4"}},
	}
	for _, tc := range cases {
		got, err := validator.ResolveVisibility("v1", tc.answers)
		if err != nil {
			t.Fatalf("%s: ResolveVisibility failed: %v", tc.name, err)
		}
		if !slices.Equal(got, tc.want) {
			t.Fatalf("%s: visible = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestValidateAnswersIgnoresHiddenAnswers(t *testing.T) {
	validator := publishedSurvey(t)
	report, err := validator.ValidateAnswers("v1", answersOf("q1", "yes", "q2", "store", "q3", "high"))
	if err != nil {
		t.Fatalf("ValidateAnswers failed: %v", err)
	}
	if report.Rejected || len(report.Missing) != 0 {
		t.Fatalf("report = %+v, want accepted without missing answers", report)
	}
	if !slices.Equal(report.Ignored, []string{"q3"}) {
		t.Fatalf("ignored = %v, want [q3]", report.Ignored)
	}
	if _, err := validator.ValidateAnswers("v1", answersOf("q1", "yes", "q2", "online", "ghost", "x")); !errors.Is(err, impl.ErrUnknownAnswer) {
		t.Fatalf("unknown answer error = %v, want ErrUnknownAnswer", err)
	}
}

func TestValidateAnswersReportsMissingRequired(t *testing.T) {
	validator := publishedSurvey(t)
	report, err := validator.ValidateAnswers("v1", answersOf("q1", "yes"))
	if err != nil {
		t.Fatalf("ValidateAnswers failed: %v", err)
	}
	if !report.Rejected || !slices.Equal(report.Missing, []string{"q2"}) {
		t.Fatalf("report = %+v, want rejected with missing q2", report)
	}
	submission, err := validator.SubmitAnswers("v1", "r-missing", answersOf("q1", "yes"))
	if !errors.Is(err, impl.ErrMissingRequired) {
		t.Fatalf("SubmitAnswers error = %v, want ErrMissingRequired", err)
	}
	if submission.State != impl.SubmissionReturned {
		t.Fatalf("returned submission state = %q, want %q", submission.State, impl.SubmissionReturned)
	}
	if validator.SubmissionCount("v1") != 0 {
		t.Fatalf("accepted submissions = %d, want 0", validator.SubmissionCount("v1"))
	}
}

func TestSubmitAcceptedAndScoredOrder(t *testing.T) {
	validator := publishedSurvey(t)
	submission, err := validator.SubmitAnswers("v1", "r-ok", answersOf("q1", "yes", "q2", "online", "q3", "high"))
	if err != nil {
		t.Fatalf("SubmitAnswers failed: %v", err)
	}
	if submission.State != impl.SubmissionAccepted || len(submission.Scored) != 3 {
		t.Fatalf("submission = %+v, want accepted with 3 scored answers", submission)
	}
	scored := validator.ScoredAnswers("r-ok")
	if len(scored) != 3 {
		t.Fatalf("scored answers = %v, want 3 items", scored)
	}
	if scored[0].QuestionID != "q1" || scored[1].QuestionID != "q2" || scored[2].QuestionID != "q3" {
		t.Fatalf("scored order = %v, want q1,q2,q3", scored)
	}
	if validator.SubmissionCount("v1") != 1 {
		t.Fatalf("accepted submissions = %d, want 1", validator.SubmissionCount("v1"))
	}
}

func TestHiddenAnswerNotScored(t *testing.T) {
	validator := publishedSurvey(t)
	submission, err := validator.SubmitAnswers("v1", "r-hidden", answersOf("q1", "no", "q2", "online", "q4", "price"))
	if err != nil {
		t.Fatalf("SubmitAnswers failed: %v", err)
	}
	if submission.State != impl.SubmissionAccepted || len(submission.Scored) != 2 {
		t.Fatalf("submission = %+v, want accepted with 2 scored answers", submission)
	}
	for _, answer := range submission.Scored {
		if answer.QuestionID == "q2" {
			t.Fatalf("hidden answer q2 was scored: %+v", submission.Scored)
		}
	}
	if !slices.Equal(submission.Ignored, []string{"q2"}) {
		t.Fatalf("ignored = %v, want [q2]", submission.Ignored)
	}
}

func TestExplainSkipNamesBlocker(t *testing.T) {
	validator := publishedSurvey(t)
	explanation, err := validator.ExplainSkip("v1", "q3", answersOf("q1", "yes", "q2", "store"))
	if err != nil {
		t.Fatalf("ExplainSkip failed: %v", err)
	}
	if explanation.Visible || explanation.Blocker != "q2" || explanation.Reason == "" {
		t.Fatalf("explanation = %+v, want hidden by q2 with a reason", explanation)
	}
	visible, err := validator.ExplainSkip("v1", "q2", answersOf("q1", "yes"))
	if err != nil {
		t.Fatalf("ExplainSkip visible failed: %v", err)
	}
	if !visible.Visible {
		t.Fatalf("explanation = %+v, want q2 visible", visible)
	}
}

func TestResubmissionUsesLatestAnswer(t *testing.T) {
	validator := publishedSurvey(t)
	if _, err := validator.SubmitAnswers("v1", "r-1", answersOf("q1", "yes", "q2", "online")); err != nil {
		t.Fatalf("first SubmitAnswers failed: %v", err)
	}
	if _, err := validator.SubmitAnswers("v1", "r-1", answersOf("q1", "yes", "q2", "store")); err != nil {
		t.Fatalf("second SubmitAnswers failed: %v", err)
	}
	answer, ok := validator.AnswerOf("r-1", "q2")
	if !ok || answer.Value != "store" {
		t.Fatalf("AnswerOf(r-1, q2) = %+v/%v, want store", answer, ok)
	}
	scored := validator.ScoredAnswers("r-1")
	if len(scored) != 2 || scored[1].Value != "store" {
		t.Fatalf("scored answers = %+v, want q2 with store", scored)
	}
	if validator.SubmissionCount("v1") != 1 {
		t.Fatalf("accepted submissions = %d, want 1", validator.SubmissionCount("v1"))
	}
}

func TestGetVersionGraphReturnsCopy(t *testing.T) {
	validator := publishedSurvey(t)
	graph, err := validator.GetVersionGraph("v1")
	if err != nil {
		t.Fatalf("GetVersionGraph failed: %v", err)
	}
	graph.Questions[0].Text = "被改写的题目"
	again, err := validator.GetVersionGraph("v1")
	if err != nil {
		t.Fatalf("second GetVersionGraph failed: %v", err)
	}
	if again.Questions[0].Text != "是否购买" {
		t.Fatalf("graph text = %q, want original 是否购买", again.Questions[0].Text)
	}
	if state, err := validator.VersionState("v1"); err != nil || state != impl.VersionPublished {
		t.Fatalf("VersionState = %q/%v, want published", state, err)
	}
	if _, err := validator.VersionState("missing"); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("unknown version state error = %v, want ErrVersionNotFound", err)
	}
}

func TestListVisibleIgnoresUnknownAnswers(t *testing.T) {
	validator := publishedSurvey(t)
	got := validator.ListVisible("v1", answersOf("q1", "yes", "ghost", "x"))
	if !slices.Equal(got, []string{"q1", "q2"}) {
		t.Fatalf("ListVisible = %v, want [q1 q2]", got)
	}
	if got := validator.ListVisible("v1", nil); !slices.Equal(got, []string{"q1"}) {
		t.Fatalf("ListVisible empty = %v, want [q1]", got)
	}
}

func TestConcurrentSubmissionsAreCounted(t *testing.T) {
	validator := publishedSurvey(t)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			responseID := "r-concurrent-" + string(rune('a'+index))
			if _, err := validator.SubmitAnswers("v1", responseID, answersOf("q1", "yes", "q2", "online")); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent SubmitAnswers failed: %v", err)
	}
	if validator.SubmissionCount("v1") != 8 {
		t.Fatalf("accepted submissions = %d, want 8", validator.SubmissionCount("v1"))
	}
}
