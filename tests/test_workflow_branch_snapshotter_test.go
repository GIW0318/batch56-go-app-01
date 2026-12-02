package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-workflow-06"
)

func newSnapshotter(t *testing.T) *impl.WorkflowBranchSnapshotter {
	t.Helper()
	s := impl.NewWorkflowBranchSnapshotter()
	if s == nil {
		t.Fatalf("NewWorkflowBranchSnapshotter returned nil")
	}
	return s
}

func addBranch(t *testing.T, s *impl.WorkflowBranchSnapshotter, id string) {
	t.Helper()
	if err := s.RegisterBranch(id, id, 1); err != nil {
		t.Fatalf("RegisterBranch(%q) failed: %v", id, err)
	}
}

func addCondition(t *testing.T, s *impl.WorkflowBranchSnapshotter, version int, branchID, field, op string, value int64) {
	t.Helper()
	c := impl.BranchCondition{Version: version, BranchID: branchID, Field: field, Op: op, Value: value}
	if err := s.RegisterCondition(c); err != nil {
		t.Fatalf("RegisterCondition(%+v) failed: %v", c, err)
	}
}

func twoBranchSnapshotter(t *testing.T) *impl.WorkflowBranchSnapshotter {
	t.Helper()
	s := newSnapshotter(t)
	addBranch(t, s, "gm")
	addBranch(t, s, "mgr")
	addCondition(t, s, 1, "gm", "amount", ">=", 5000)
	addCondition(t, s, 1, "mgr", "amount", "<", 5000)
	addCondition(t, s, 2, "gm", "amount", ">=", 10000)
	addCondition(t, s, 2, "mgr", "amount", "<", 10000)
	return s
}

func TestRegisterConditionRejectsUnknownBranch(t *testing.T) {
	s := newSnapshotter(t)
	c := impl.BranchCondition{Version: 1, BranchID: "ghost", Field: "amount", Op: ">=", Value: 10}
	if err := s.RegisterCondition(c); !errors.Is(err, impl.ErrUnknownBranch) {
		t.Fatalf("unknown branch error = %v, want ErrUnknownBranch", err)
	}
}

func TestRegisterConditionRejectsUnknownOp(t *testing.T) {
	s := newSnapshotter(t)
	addBranch(t, s, "gm")
	c := impl.BranchCondition{Version: 1, BranchID: "gm", Field: "amount", Op: "~=", Value: 10}
	if err := s.RegisterCondition(c); !errors.Is(err, impl.ErrInvalidCondition) {
		t.Fatalf("unknown operator error = %v, want ErrInvalidCondition", err)
	}
}

func TestListCandidatesFiltersByVersion(t *testing.T) {
	s := twoBranchSnapshotter(t)
	v1, err := s.ListCandidates(1, impl.FormData{"amount": 6000})
	if err != nil {
		t.Fatalf("ListCandidates(1) failed: %v", err)
	}
	if len(v1) != 1 || v1[0] != "gm" {
		t.Fatalf("version 1 candidates = %v, want [gm]", v1)
	}
	v2, err := s.ListCandidates(2, impl.FormData{"amount": 6000})
	if err != nil {
		t.Fatalf("ListCandidates(2) failed: %v", err)
	}
	if len(v2) != 1 || v2[0] != "mgr" {
		t.Fatalf("version 2 candidates = %v, want [mgr]", v2)
	}
	if _, err := s.ListCandidates(9, impl.FormData{"amount": 6000}); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("unknown version error = %v, want ErrVersionNotFound", err)
	}
}

func TestSubmitFreezesSelectedBranch(t *testing.T) {
	s := twoBranchSnapshotter(t)
	res, err := s.Submit("inst-1", impl.FormData{"amount": 8000}, 1, 100)
	if err != nil {
		t.Fatalf("Submit failed: %v", err)
	}
	if res.Frozen.BranchID != "gm" {
		t.Fatalf("frozen branch = %q, want gm", res.Frozen.BranchID)
	}
	if res.Frozen.ConditionVersion != 1 {
		t.Fatalf("frozen condition version = %d, want 1", res.Frozen.ConditionVersion)
	}
	if res.Frozen.FrozenAt != 100 {
		t.Fatalf("frozen at = %d, want 100", res.Frozen.FrozenAt)
	}
	if res.Frozen.Revision != 1 {
		t.Fatalf("frozen revision = %d, want 1", res.Frozen.Revision)
	}
	if len(res.Candidates) != 1 || res.Candidates[0] != "gm" {
		t.Fatalf("submit candidates = %v, want [gm]", res.Candidates)
	}
	state, err := s.InstanceState("inst-1")
	if err != nil {
		t.Fatalf("InstanceState failed: %v", err)
	}
	if state != "frozen" {
		t.Fatalf("instance state = %q, want frozen", state)
	}
}

func TestSubmitRejectsNoMatch(t *testing.T) {
	s := newSnapshotter(t)
	addBranch(t, s, "vp")
	addCondition(t, s, 2, "vp", "days", ">=", 10)
	_, err := s.Submit("inst-no", impl.FormData{"days": 3}, 2, 100)
	if !errors.Is(err, impl.ErrNoMatch) {
		t.Fatalf("no-match submit error = %v, want ErrNoMatch", err)
	}
	state, err := s.InstanceState("inst-no")
	if err != nil {
		t.Fatalf("InstanceState failed: %v", err)
	}
	if state != "rejected" {
		t.Fatalf("no-match state = %q, want rejected", state)
	}
	if _, err := s.GetFrozen("inst-no"); !errors.Is(err, impl.ErrNotFrozen) {
		t.Fatalf("no-match frozen error = %v, want ErrNotFrozen", err)
	}
}

func TestSubmitRejectsAmbiguous(t *testing.T) {
	s := newSnapshotter(t)
	addBranch(t, s, "gm")
	addBranch(t, s, "mgr")
	addCondition(t, s, 3, "gm", "amount", ">=", 1000)
	addCondition(t, s, 3, "mgr", "amount", ">=", 1000)
	_, err := s.Submit("inst-amb", impl.FormData{"amount": 5000}, 3, 100)
	if !errors.Is(err, impl.ErrAmbiguous) {
		t.Fatalf("ambiguous submit error = %v, want ErrAmbiguous", err)
	}
	if _, err := s.GetFrozen("inst-amb"); !errors.Is(err, impl.ErrNotFrozen) {
		t.Fatalf("ambiguous frozen error = %v, want ErrNotFrozen", err)
	}
}

func TestFrozenDigestMatchesFormDigest(t *testing.T) {
	s := twoBranchSnapshotter(t)
	res, err := s.Submit("inst-digest", impl.FormData{"amount": 8000}, 1, 100)
	if err != nil {
		t.Fatalf("Submit failed: %v", err)
	}
	digest, err := s.FormDigest("inst-digest")
	if err != nil {
		t.Fatalf("FormDigest failed: %v", err)
	}
	if len(digest) != 64 {
		t.Fatalf("digest length = %d, want 64 hex chars", len(digest))
	}
	if digest != res.Frozen.InputDigest {
		t.Fatalf("form digest = %q, want frozen digest %q", digest, res.Frozen.InputDigest)
	}
}

func TestAmendFormDoesNotChangeFrozenBranch(t *testing.T) {
	s := twoBranchSnapshotter(t)
	res, err := s.Submit("inst-amend", impl.FormData{"amount": 8000}, 1, 100)
	if err != nil {
		t.Fatalf("Submit failed: %v", err)
	}
	amended, err := s.AmendForm("inst-amend", impl.FormData{"amount": 100})
	if err != nil {
		t.Fatalf("AmendForm failed: %v", err)
	}
	if amended.BranchID != "gm" {
		t.Fatalf("branch after amendment = %q, want gm", amended.BranchID)
	}
	if amended.InputDigest != res.Frozen.InputDigest {
		t.Fatalf("digest changed after amendment: %q want %q", amended.InputDigest, res.Frozen.InputDigest)
	}
	frozen, err := s.GetFrozen("inst-amend")
	if err != nil {
		t.Fatalf("GetFrozen failed: %v", err)
	}
	if frozen.BranchID != "gm" {
		t.Fatalf("stored branch after amendment = %q, want gm", frozen.BranchID)
	}
}

func TestGetFrozenRejectsUnknownInstance(t *testing.T) {
	s := newSnapshotter(t)
	if _, err := s.GetFrozen("never-seen"); !errors.Is(err, impl.ErrNotFrozen) {
		t.Fatalf("unknown instance frozen error = %v, want ErrNotFrozen", err)
	}
}

func TestChangeBranchCreatesNewInstance(t *testing.T) {
	s := twoBranchSnapshotter(t)
	base, err := s.Submit("inst-1", impl.FormData{"amount": 8000}, 1, 100)
	if err != nil {
		t.Fatalf("Submit failed: %v", err)
	}
	changed, err := s.ChangeBranch("inst-1", "mgr", 200)
	if err != nil {
		t.Fatalf("ChangeBranch failed: %v", err)
	}
	if changed.InstanceID == "inst-1" {
		t.Fatalf("changed instance reused the original id")
	}
	if changed.BranchID != "mgr" {
		t.Fatalf("changed branch = %q, want mgr", changed.BranchID)
	}
	if changed.Revision != base.Frozen.Revision+1 {
		t.Fatalf("changed revision = %d, want %d", changed.Revision, base.Frozen.Revision+1)
	}
	if changed.ConditionVersion != base.Frozen.ConditionVersion {
		t.Fatalf("changed condition version = %d, want %d", changed.ConditionVersion, base.Frozen.ConditionVersion)
	}
	if changed.InputDigest != base.Frozen.InputDigest {
		t.Fatalf("changed digest = %q, want %q", changed.InputDigest, base.Frozen.InputDigest)
	}
	original, err := s.GetFrozen("inst-1")
	if err != nil {
		t.Fatalf("GetFrozen original failed: %v", err)
	}
	if original.BranchID != "gm" {
		t.Fatalf("original branch after change = %q, want gm", original.BranchID)
	}
}

func TestChangeBranchRejectsInvalidTarget(t *testing.T) {
	s := twoBranchSnapshotter(t)
	if _, err := s.Submit("inst-1", impl.FormData{"amount": 8000}, 1, 100); err != nil {
		t.Fatalf("Submit failed: %v", err)
	}
	if _, err := s.ChangeBranch("inst-1", "gm", 200); !errors.Is(err, impl.ErrSameBranch) {
		t.Fatalf("same branch error = %v, want ErrSameBranch", err)
	}
	if _, err := s.ChangeBranch("inst-1", "ghost", 200); !errors.Is(err, impl.ErrUnknownBranch) {
		t.Fatalf("unknown target error = %v, want ErrUnknownBranch", err)
	}
}

func TestSealBranchBlocksChangeBranch(t *testing.T) {
	s := twoBranchSnapshotter(t)
	if _, err := s.Submit("inst-1", impl.FormData{"amount": 8000}, 1, 100); err != nil {
		t.Fatalf("Submit failed: %v", err)
	}
	sealed, err := s.SealBranch("inst-1", 150)
	if err != nil {
		t.Fatalf("SealBranch failed: %v", err)
	}
	if !sealed.Sealed {
		t.Fatalf("sealed branch flag is false")
	}
	state, err := s.InstanceState("inst-1")
	if err != nil {
		t.Fatalf("InstanceState failed: %v", err)
	}
	if state != "sealed" {
		t.Fatalf("sealed state = %q, want sealed", state)
	}
	if _, err := s.ChangeBranch("inst-1", "mgr", 200); !errors.Is(err, impl.ErrSealed) {
		t.Fatalf("change after seal error = %v, want ErrSealed", err)
	}
}

func TestExplainEvalReportsFrozenCondition(t *testing.T) {
	s := twoBranchSnapshotter(t)
	res, err := s.Submit("inst-1", impl.FormData{"amount": 8000}, 1, 100)
	if err != nil {
		t.Fatalf("Submit failed: %v", err)
	}
	exp, err := s.ExplainEval("inst-1")
	if err != nil {
		t.Fatalf("ExplainEval failed: %v", err)
	}
	if exp.BranchID != "gm" || exp.ConditionVersion != 1 {
		t.Fatalf("explanation branch/version = %q/%d, want gm/1", exp.BranchID, exp.ConditionVersion)
	}
	if exp.Field != "amount" || exp.Op != ">=" || exp.Value != 5000 {
		t.Fatalf("explanation rule = %s %s %d, want amount >= 5000", exp.Field, exp.Op, exp.Value)
	}
	if exp.InputDigest != res.Frozen.InputDigest {
		t.Fatalf("explanation digest = %q, want %q", exp.InputDigest, res.Frozen.InputDigest)
	}
}

func TestRejectAmbiguousReturnsCandidates(t *testing.T) {
	s := newSnapshotter(t)
	addBranch(t, s, "gm")
	addBranch(t, s, "mgr")
	addCondition(t, s, 3, "gm", "amount", ">=", 1000)
	addCondition(t, s, 3, "mgr", "amount", ">=", 1000)
	if _, err := s.EvaluateBranch("inst-amb", impl.FormData{"amount": 5000}, 3); !errors.Is(err, impl.ErrAmbiguous) {
		t.Fatalf("ambiguous evaluate error = %v, want ErrAmbiguous", err)
	}
	report, err := s.RejectAmbiguous("inst-amb")
	if err != nil {
		t.Fatalf("RejectAmbiguous failed: %v", err)
	}
	if len(report.Candidates) != 2 || report.Candidates[0] != "gm" || report.Candidates[1] != "mgr" {
		t.Fatalf("reject candidates = %v, want [gm mgr]", report.Candidates)
	}
	if report.Reason == "" {
		t.Fatalf("reject reason is empty")
	}
	state, err := s.InstanceState("inst-amb")
	if err != nil {
		t.Fatalf("InstanceState failed: %v", err)
	}
	if state != "rejected" {
		t.Fatalf("ambiguous state = %q, want rejected", state)
	}
}

func TestInputDigestStableAcrossKeyOrder(t *testing.T) {
	s := twoBranchSnapshotter(t)
	first := impl.FormData{"amount": 8000, "days": 2}
	second := impl.FormData{}
	second["days"] = 2
	second["amount"] = 8000
	if _, err := s.Submit("inst-a", first, 1, 100); err != nil {
		t.Fatalf("Submit inst-a failed: %v", err)
	}
	if _, err := s.Submit("inst-b", second, 1, 100); err != nil {
		t.Fatalf("Submit inst-b failed: %v", err)
	}
	digestA, err := s.FormDigest("inst-a")
	if err != nil {
		t.Fatalf("FormDigest inst-a failed: %v", err)
	}
	digestB, err := s.FormDigest("inst-b")
	if err != nil {
		t.Fatalf("FormDigest inst-b failed: %v", err)
	}
	if digestA != digestB {
		t.Fatalf("digest depends on key order: %q != %q", digestA, digestB)
	}
}
