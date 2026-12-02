package task

import (
	"errors"
	"slices"
	"testing"

	impl "gsb/batch56-go-app-survey-04"
)

func TestEdgeMissingParentAnswerKeepsEntireBranchHidden(t *testing.T) {
	questions := []impl.Question{
		{ID: "entry", Text: "入口", Required: false},
		{ID: "channel", Text: "购买渠道", Required: true, DependsOn: "entry", DependsValue: "yes"},
		{ID: "mobile", Text: "手机渠道", Required: false, DependsOn: "channel", DependsValue: "online"},
	}
	validator := buildSurveyVersion(t, "edge-missing-parent", "entry", questions)
	sheet := answersOf("channel", "store", "mobile", "app")

	visible, err := validator.ResolveVisibility("edge-missing-parent", sheet)
	if err != nil {
		t.Fatalf("ResolveVisibility failed: %v", err)
	}
	if want := []string{"entry"}; !slices.Equal(visible, want) {
		t.Fatalf("visible = %v, want %v", visible, want)
	}

	report, err := validator.ValidateAnswers("edge-missing-parent", sheet)
	if err != nil {
		t.Fatalf("ValidateAnswers failed: %v", err)
	}
	if report.Rejected || len(report.Missing) != 0 {
		t.Fatalf("report = %+v, hidden required question must not be missing", report)
	}
	if want := []string{"channel", "mobile"}; !slices.Equal(report.Ignored, want) {
		t.Fatalf("Ignored = %v, want %v", report.Ignored, want)
	}

	channel, err := validator.ExplainSkip("edge-missing-parent", "channel", sheet)
	if err != nil {
		t.Fatalf("ExplainSkip(channel) failed: %v", err)
	}
	if channel.Visible || channel.Blocker != "entry" || channel.Reason == "" {
		t.Fatalf("channel explanation = %+v, want hidden by entry", channel)
	}
	mobile, err := validator.ExplainSkip("edge-missing-parent", "mobile", sheet)
	if err != nil {
		t.Fatalf("ExplainSkip(mobile) failed: %v", err)
	}
	if mobile.Visible || mobile.Blocker != "channel" || mobile.Reason == "" {
		t.Fatalf("mobile explanation = %+v, want hidden by direct parent channel", mobile)
	}

	submission, err := validator.SubmitAnswers("edge-missing-parent", "r-missing-parent", sheet)
	if err != nil {
		t.Fatalf("SubmitAnswers failed: %v", err)
	}
	if submission.State != impl.SubmissionAccepted || len(submission.Scored) != 0 {
		t.Fatalf("submission = %+v, want accepted with no scored hidden answers", submission)
	}
	if want := []string{"channel", "mobile"}; !slices.Equal(submission.Ignored, want) {
		t.Fatalf("submission.Ignored = %v, want %v", submission.Ignored, want)
	}
	if validator.SubmissionCount("edge-missing-parent") != 1 {
		t.Fatalf("count = %d, want 1", validator.SubmissionCount("edge-missing-parent"))
	}
}

func TestEdgeDuplicateAnswersKeepLastOccurrence(t *testing.T) {
	validator := publishedSurvey(t)

	duplicateChild := answersOf("q1", "yes", "q2", "store", "q2", "online", "q3", "high")
	report, err := validator.ValidateAnswers("v1", duplicateChild)
	if err != nil {
		t.Fatalf("ValidateAnswers duplicate child failed: %v", err)
	}
	if want := []string{"q1", "q2", "q3"}; !slices.Equal(report.Visible, want) {
		t.Fatalf("visible = %v, want %v", report.Visible, want)
	}
	if len(report.Ignored) != 0 {
		t.Fatalf("Ignored = %v, want empty after latest duplicate matches", report.Ignored)
	}
	submission, err := validator.SubmitAnswers("v1", "r-duplicate-child", duplicateChild)
	if err != nil {
		t.Fatalf("SubmitAnswers duplicate child failed: %v", err)
	}
	wantScored := []impl.Answer{
		{QuestionID: "q1", Value: "yes"},
		{QuestionID: "q2", Value: "online"},
		{QuestionID: "q3", Value: "high"},
	}
	if !slices.Equal(submission.Scored, wantScored) {
		t.Fatalf("scored = %+v, want %+v", submission.Scored, wantScored)
	}
	answer, ok := validator.AnswerOf("r-duplicate-child", "q2")
	if !ok || answer.Value != "online" {
		t.Fatalf("AnswerOf(q2) = %+v/%v, want online", answer, ok)
	}

	reversedEntry := answersOf("q1", "no", "q1", "yes", "q2", "store", "q4", "price")
	visible, err := validator.ResolveVisibility("v1", reversedEntry)
	if err != nil {
		t.Fatalf("ResolveVisibility reversed entry failed: %v", err)
	}
	if want := []string{"q1", "q2"}; !slices.Equal(visible, want) {
		t.Fatalf("reversed entry visible = %v, want %v", visible, want)
	}
	reversedSubmission, err := validator.SubmitAnswers("v1", "r-duplicate-entry", reversedEntry)
	if err != nil {
		t.Fatalf("SubmitAnswers reversed entry failed: %v", err)
	}
	if want := []impl.Answer{{QuestionID: "q1", Value: "yes"}, {QuestionID: "q2", Value: "store"}}; !slices.Equal(reversedSubmission.Scored, want) {
		t.Fatalf("reversed scored = %+v, want %+v", reversedSubmission.Scored, want)
	}
	if want := []string{"q4"}; !slices.Equal(reversedSubmission.Ignored, want) {
		t.Fatalf("reversed ignored = %v, want %v", reversedSubmission.Ignored, want)
	}
}

func TestEdgeReconciliationBranchChangeAlignment(t *testing.T) {
	validator := publishedSurvey(t)
	sheet := answersOf("q1", "no", "q2", "store", "q3", "high", "q4", "price")

	report, err := validator.ValidateAnswers("v1", sheet)
	if err != nil {
		t.Fatalf("ValidateAnswers failed: %v", err)
	}
	if want := []string{"q1", "q4"}; !slices.Equal(report.Visible, want) {
		t.Fatalf("Visible = %v, want %v", report.Visible, want)
	}
	if want := []string{"q2", "q3"}; !slices.Equal(report.Ignored, want) {
		t.Fatalf("Ignored = %v, want %v", report.Ignored, want)
	}
	if report.Rejected || len(report.Missing) != 0 {
		t.Fatalf("report = %+v, want accepted evaluation", report)
	}

	submission, err := validator.SubmitAnswers("v1", "r-reconciliation", sheet)
	if err != nil {
		t.Fatalf("SubmitAnswers failed: %v", err)
	}
	wantScored := []impl.Answer{
		{QuestionID: "q1", Value: "no"},
		{QuestionID: "q4", Value: "price"},
	}
	if !slices.Equal(submission.Scored, wantScored) {
		t.Fatalf("Scored = %+v, want %+v", submission.Scored, wantScored)
	}
	if want := []string{"q2", "q3"}; !slices.Equal(submission.Ignored, want) {
		t.Fatalf("Ignored = %v, want %v", submission.Ignored, want)
	}
	if validator.SubmissionCount("v1") != 1 {
		t.Fatalf("count = %d, want 1", validator.SubmissionCount("v1"))
	}

	q2, err := validator.ExplainSkip("v1", "q2", sheet)
	if err != nil {
		t.Fatalf("ExplainSkip(q2) failed: %v", err)
	}
	if q2.Visible || q2.Blocker != "q1" || q2.Reason == "" {
		t.Fatalf("q2 explanation = %+v, want blocker q1", q2)
	}
	q3, err := validator.ExplainSkip("v1", "q3", sheet)
	if err != nil {
		t.Fatalf("ExplainSkip(q3) failed: %v", err)
	}
	if q3.Visible || q3.Blocker != "q2" || q3.Reason == "" {
		t.Fatalf("q3 explanation = %+v, want direct blocker q2", q3)
	}
}

func TestEdgeUnknownAnswerRejectedBySubmit(t *testing.T) {
	validator := publishedSurvey(t)
	_, err := validator.SubmitAnswers("v1", "r-unknown", answersOf("q1", "yes", "ghost", "x"))
	if !errors.Is(err, impl.ErrUnknownAnswer) {
		t.Fatalf("Submit unknown answer error = %v, want ErrUnknownAnswer", err)
	}
	if validator.SubmissionCount("v1") != 0 {
		t.Fatalf("count = %d, want 0", validator.SubmissionCount("v1"))
	}
	if _, exists := validator.AnswerOf("r-unknown", "q1"); exists {
		t.Fatal("unknown-answer submission was scored")
	}
}

func TestEdgeDraftDiagnosticsLocateCycleAndMissing(t *testing.T) {
	validator := impl.NewSurveySkipGraphValidator()
	questions := []impl.Question{
		{ID: "q1", Text: "入口", Required: true},
		{ID: "q2", Text: "悬空", DependsOn: "ghost", DependsValue: "yes"},
		{ID: "q3", Text: "环一", DependsOn: "q4", DependsValue: "yes"},
		{ID: "q4", Text: "环二", DependsOn: "q3", DependsValue: "yes"},
	}
	for _, question := range questions {
		if err := validator.AddQuestion("v-draft", question); err != nil {
			t.Fatalf("AddQuestion(%q) failed: %v", question.ID, err)
		}
	}
	if err := validator.SetEntry("v-draft", "q1"); err != nil {
		t.Fatalf("SetEntry failed: %v", err)
	}

	report, err := validator.DetectCycle("v-draft")
	if err != nil {
		t.Fatalf("DetectCycle failed: %v", err)
	}
	if !report.HasCycle || len(report.Path) < 3 || report.Path[0] != report.Path[len(report.Path)-1] {
		t.Fatalf("cycle report = %+v, want closed path", report)
	}
	if !slices.Contains(report.Path, "q3") || !slices.Contains(report.Path, "q4") {
		t.Fatalf("path = %v, want q3 and q4", report.Path)
	}
	if !slices.Contains(report.Missing, "ghost") {
		t.Fatalf("Missing = %v, want ghost", report.Missing)
	}

	_, err = validator.PublishVersion("v-draft")
	if !errors.Is(err, impl.ErrDanglingQuestion) {
		t.Fatalf("Publish error = %v, want ErrDanglingQuestion", err)
	}
	if state, stateErr := validator.VersionState("v-draft"); stateErr != nil || state != impl.VersionDraft {
		t.Fatalf("state = %q/%v, want draft after rejected publish", state, stateErr)
	}
}

func TestEdgeVersionIsolationAndFailedResubmissionKeepsAccepted(t *testing.T) {
	validator := publishedSurvey(t)
	if err := validator.SetEntry("v1", "q1"); !errors.Is(err, impl.ErrVersionPublished) {
		t.Fatalf("SetEntry after publish error = %v, want ErrVersionPublished", err)
	}

	v2Questions := []impl.Question{{ID: "q1", Text: "第二版入口", Required: true}}
	for _, question := range v2Questions {
		if err := validator.AddQuestion("v2", question); err != nil {
			t.Fatalf("AddQuestion v2 failed: %v", err)
		}
	}
	if err := validator.SetEntry("v2", "q1"); err != nil {
		t.Fatalf("SetEntry v2 failed: %v", err)
	}
	if _, err := validator.PublishVersion("v2"); err != nil {
		t.Fatalf("PublishVersion v2 failed: %v", err)
	}
	if state, err := validator.VersionState("v2"); err != nil || state != impl.VersionPublished {
		t.Fatalf("v2 state = %q/%v", state, err)
	}

	if _, err := validator.SubmitAnswers("v1", "r-keep", answersOf("q1", "yes", "q2", "online")); err != nil {
		t.Fatalf("first submit failed: %v", err)
	}
	if _, err := validator.SubmitAnswers("v2", "r-v2", answersOf("q1", "yes")); err != nil {
		t.Fatalf("v2 submit failed: %v", err)
	}
	if validator.SubmissionCount("v1") != 1 || validator.SubmissionCount("v2") != 1 {
		t.Fatalf("counts v1=%d v2=%d, want 1/1", validator.SubmissionCount("v1"), validator.SubmissionCount("v2"))
	}

	_, err := validator.SubmitAnswers("v1", "r-keep", answersOf("q1", "yes"))
	if !errors.Is(err, impl.ErrMissingRequired) {
		t.Fatalf("invalid resubmit error = %v, want ErrMissingRequired", err)
	}
	if validator.SubmissionCount("v1") != 1 {
		t.Fatalf("count after invalid resubmit = %d, want 1", validator.SubmissionCount("v1"))
	}
	answer, ok := validator.AnswerOf("r-keep", "q2")
	if !ok || answer.Value != "online" {
		t.Fatalf("AnswerOf after failed resubmit = %+v/%v, want previous online", answer, ok)
	}
	scored := validator.ScoredAnswers("r-keep")
	if len(scored) != 2 || scored[1].QuestionID != "q2" || scored[1].Value != "online" {
		t.Fatalf("ScoredAnswers after failed resubmit = %+v, want previous q2=online", scored)
	}
}
