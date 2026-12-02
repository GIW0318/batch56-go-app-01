package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-filevault-01"
)

func newVerifier(t *testing.T, maxPerAccount int) *impl.FilevaultInstantHitVerifier {
	t.Helper()
	f := impl.NewFilevaultInstantHitVerifier(maxPerAccount)
	if f == nil {
		t.Fatal("NewFilevaultInstantHitVerifier returned nil")
	}
	return f
}

func mustRegisterObject(t *testing.T, f *impl.FilevaultInstantHitVerifier, objectID string, size int64, weak, strong string) {
	t.Helper()
	if err := f.RegisterObject(objectID, size, weak, strong); err != nil {
		t.Fatalf("RegisterObject(%q) failed: %v", objectID, err)
	}
}

func mustProbe(t *testing.T, f *impl.FilevaultInstantHitVerifier, key, account string, size int64, weak, strong string) impl.InstantRequest {
	t.Helper()
	req, err := f.ProbeInstant(key, account, size, weak, strong)
	if err != nil {
		t.Fatalf("ProbeInstant(%q) failed: %v", key, err)
	}
	return req
}

func TestRegisterObjectValidatesInput(t *testing.T) {
	f := newVerifier(t, 8)
	if err := f.RegisterObject("", 10, "w1", "s1"); !errors.Is(err, impl.ErrInvalidObject) {
		t.Fatalf("empty object id error = %v, want ErrInvalidObject", err)
	}
	mustRegisterObject(t, f, "obj-1", 10, "w1", "s1")
	if err := f.RegisterObject("obj-1", 10, "w1", "s1"); !errors.Is(err, impl.ErrObjectExists) {
		t.Fatalf("duplicate object error = %v, want ErrObjectExists", err)
	}
}

func TestProbeCreatesCandidateFromWeakDigest(t *testing.T) {
	f := newVerifier(t, 8)
	mustRegisterObject(t, f, "obj-1", 4096, "weak-a", "strong-a")
	req := mustProbe(t, f, "req-1", "acct-1", 4096, "weak-a", "strong-a")
	if req.State != impl.StateCandidate {
		t.Fatalf("request state = %q, want %q", req.State, impl.StateCandidate)
	}
	if req.CandidateID != "obj-1" {
		t.Fatalf("candidate = %q, want obj-1", req.CandidateID)
	}
	if _, ok := f.GetReference("req-1"); ok {
		t.Fatal("a weak-digest candidate must not create a logical reference")
	}
}

func TestProbeWithoutCandidateFallsBack(t *testing.T) {
	f := newVerifier(t, 8)
	mustRegisterObject(t, f, "obj-1", 4096, "weak-a", "strong-a")
	req := mustProbe(t, f, "req-1", "acct-1", 2048, "weak-b", "strong-b")
	if req.State != impl.StateFallback {
		t.Fatalf("request state = %q, want %q", req.State, impl.StateFallback)
	}
	if req.CandidateID != "" {
		t.Fatalf("candidate = %q, want empty for a miss", req.CandidateID)
	}
}

func TestProbeSameRequestKeyIsIdempotent(t *testing.T) {
	f := newVerifier(t, 8)
	mustRegisterObject(t, f, "obj-1", 4096, "weak-a", "strong-a")
	first := mustProbe(t, f, "req-1", "acct-1", 4096, "weak-a", "strong-a")
	second := mustProbe(t, f, "req-1", "acct-1", 1, "other-weak", "other-strong")
	if first.RequestKey != second.RequestKey || first.CandidateID != second.CandidateID || first.State != second.State {
		t.Fatalf("repeated request = %+v, want the first result %+v", second, first)
	}
	if len(f.ListProbes()) != 1 {
		t.Fatalf("probes = %d, want one request after a repeated submission", len(f.ListProbes()))
	}
}

func TestVerifyStrongAcceptsMatchingDigest(t *testing.T) {
	f := newVerifier(t, 8)
	mustRegisterObject(t, f, "obj-1", 4096, "weak-a", "strong-a")
	mustProbe(t, f, "req-1", "acct-1", 4096, "weak-a", "strong-a")
	ok, err := f.VerifyStrong("req-1")
	if err != nil {
		t.Fatalf("VerifyStrong failed: %v", err)
	}
	if !ok {
		t.Fatal("matching strong digest was not accepted")
	}
	ref, err := f.CommitHit("req-1")
	if err != nil {
		t.Fatalf("CommitHit failed: %v", err)
	}
	if ref.ObjectID != "obj-1" || ref.RequestKey != "req-1" {
		t.Fatalf("reference = %+v, want the request bound to obj-1", ref)
	}
}

func TestVerifyStrongRejectsMismatchedDigest(t *testing.T) {
	f := newVerifier(t, 8)
	mustRegisterObject(t, f, "obj-1", 4096, "weak-a", "strong-a")
	mustProbe(t, f, "req-1", "acct-1", 4096, "weak-a", "strong-b")
	ok, err := f.VerifyStrong("req-1")
	if err != nil {
		t.Fatalf("VerifyStrong failed: %v", err)
	}
	if ok {
		t.Fatal("mismatched strong digest was accepted")
	}
	if _, err := f.CommitHit("req-1"); !errors.Is(err, impl.ErrNotVerified) {
		t.Fatalf("commit after mismatch error = %v, want ErrNotVerified", err)
	}
}

func TestCommitHitRequiresVerification(t *testing.T) {
	f := newVerifier(t, 8)
	mustRegisterObject(t, f, "obj-1", 4096, "weak-a", "strong-a")
	mustProbe(t, f, "req-1", "acct-1", 4096, "weak-a", "strong-a")
	if _, err := f.CommitHit("req-1"); !errors.Is(err, impl.ErrNotVerified) {
		t.Fatalf("commit before verification error = %v, want ErrNotVerified", err)
	}
	if _, ok := f.GetReference("req-1"); ok {
		t.Fatal("commit before verification created a logical reference")
	}
}

func TestCommitHitIsIdempotent(t *testing.T) {
	f := newVerifier(t, 8)
	mustRegisterObject(t, f, "obj-1", 4096, "weak-a", "strong-a")
	mustProbe(t, f, "req-1", "acct-1", 4096, "weak-a", "strong-a")
	if _, err := f.VerifyStrong("req-1"); err != nil {
		t.Fatalf("VerifyStrong failed: %v", err)
	}
	first, err := f.CommitHit("req-1")
	if err != nil {
		t.Fatalf("first CommitHit failed: %v", err)
	}
	second, err := f.CommitHit("req-1")
	if err != nil {
		t.Fatalf("second CommitHit failed: %v", err)
	}
	if first.RefID != second.RefID {
		t.Fatalf("reference ids = %q and %q, want the same reference", first.RefID, second.RefID)
	}
	count, err := f.ReferenceCount("obj-1")
	if err != nil {
		t.Fatalf("ReferenceCount failed: %v", err)
	}
	if count != 1 {
		t.Fatalf("reference count = %d, want 1 after a repeated commit", count)
	}
}

func TestRecordCollisionProducesNoReference(t *testing.T) {
	f := newVerifier(t, 8)
	mustRegisterObject(t, f, "obj-1", 4096, "weak-a", "strong-a")
	mustProbe(t, f, "req-1", "acct-1", 4096, "weak-a", "strong-b")
	if _, err := f.VerifyStrong("req-1"); err != nil {
		t.Fatalf("VerifyStrong failed: %v", err)
	}
	collision, err := f.RecordCollision("req-1")
	if err != nil {
		t.Fatalf("RecordCollision failed: %v", err)
	}
	if collision.CandidateID != "obj-1" || collision.RequestStrongDigest != "strong-b" {
		t.Fatalf("collision = %+v, want the weak match with the request strong digest", collision)
	}
	if _, ok := f.GetReference("req-1"); ok {
		t.Fatal("a collision created a logical reference")
	}
}

func TestFallbackUploadCreatesSession(t *testing.T) {
	f := newVerifier(t, 8)
	mustRegisterObject(t, f, "obj-1", 4096, "weak-a", "strong-a")
	mustProbe(t, f, "req-1", "acct-1", 4096, "weak-a", "strong-b")
	if _, err := f.VerifyStrong("req-1"); err != nil {
		t.Fatalf("VerifyStrong failed: %v", err)
	}
	session, err := f.FallbackUpload("req-1")
	if err != nil {
		t.Fatalf("FallbackUpload failed: %v", err)
	}
	if session.RequestKey != "req-1" || session.SessionID == "" || session.State != impl.StateUploading {
		t.Fatalf("session = %+v, want an uploading session for req-1", session)
	}
	mustProbe(t, f, "req-2", "acct-1", 4096, "weak-a", "strong-c")
	if _, err := f.VerifyStrong("req-2"); err != nil {
		t.Fatalf("VerifyStrong for req-2 failed: %v", err)
	}
	other, err := f.FallbackUpload("req-2")
	if err != nil {
		t.Fatalf("FallbackUpload for req-2 failed: %v", err)
	}
	if other.SessionID == session.SessionID {
		t.Fatalf("two requests share the upload session %q", session.SessionID)
	}
}

func TestQuarantinedObjectIsRejected(t *testing.T) {
	f := newVerifier(t, 8)
	mustRegisterObject(t, f, "obj-1", 4096, "weak-a", "strong-a")
	if err := f.RejectUnreadable("obj-1"); err != nil {
		t.Fatalf("RejectUnreadable failed: %v", err)
	}
	if _, err := f.ProbeInstant("req-1", "acct-1", 4096, "weak-a", "strong-a"); !errors.Is(err, impl.ErrObjectQuarantined) {
		t.Fatalf("probe against a quarantined object error = %v, want ErrObjectQuarantined", err)
	}
}

func TestProbeListPreservesCreationOrder(t *testing.T) {
	f := newVerifier(t, 8)
	mustRegisterObject(t, f, "obj-1", 4096, "weak-a", "strong-a")
	mustProbe(t, f, "req-1", "acct-1", 4096, "weak-a", "strong-a")
	mustProbe(t, f, "req-2", "acct-1", 10, "weak-x", "strong-x")
	probes := f.ListProbes()
	if len(probes) != 2 {
		t.Fatalf("probes = %d, want 2", len(probes))
	}
	if probes[0].RequestKey != "req-1" || probes[1].RequestKey != "req-2" {
		t.Fatalf("probe order = %q, %q, want req-1 then req-2", probes[0].RequestKey, probes[1].RequestKey)
	}
}

func TestReferenceBindsRequestAndAccount(t *testing.T) {
	f := newVerifier(t, 8)
	mustRegisterObject(t, f, "obj-1", 4096, "weak-a", "strong-a")
	mustProbe(t, f, "req-1", "acct-1", 4096, "weak-a", "strong-a")
	if _, err := f.VerifyStrong("req-1"); err != nil {
		t.Fatalf("VerifyStrong failed: %v", err)
	}
	committed, err := f.CommitHit("req-1")
	if err != nil {
		t.Fatalf("CommitHit failed: %v", err)
	}
	ref, ok := f.GetReference("req-1")
	if !ok {
		t.Fatal("GetReference did not find the committed reference")
	}
	if ref != committed {
		t.Fatalf("GetReference = %+v, want the committed %+v", ref, committed)
	}
	if ref.AccountID != "acct-1" || ref.ObjectID != "obj-1" {
		t.Fatalf("reference = %+v, want account acct-1 and object obj-1", ref)
	}
}

func TestPerAccountRateLimit(t *testing.T) {
	f := newVerifier(t, 2)
	mustProbe(t, f, "req-1", "acct-1", 10, "w1", "s1")
	mustProbe(t, f, "req-2", "acct-1", 20, "w2", "s2")
	if _, err := f.ProbeInstant("req-3", "acct-1", 30, "w3", "s3"); !errors.Is(err, impl.ErrRateLimited) {
		t.Fatalf("third probe error = %v, want ErrRateLimited", err)
	}
	if _, err := f.ProbeInstant("req-4", "acct-2", 30, "w3", "s3"); err != nil {
		t.Fatalf("probe for another account was limited: %v", err)
	}
}

func TestUnknownRequestLookupsFail(t *testing.T) {
	f := newVerifier(t, 8)
	if _, err := f.VerifyStrong("ghost"); !errors.Is(err, impl.ErrRequestNotFound) {
		t.Fatalf("VerifyStrong unknown error = %v, want ErrRequestNotFound", err)
	}
	if _, err := f.CommitHit("ghost"); !errors.Is(err, impl.ErrRequestNotFound) {
		t.Fatalf("CommitHit unknown error = %v, want ErrRequestNotFound", err)
	}
	if _, err := f.FallbackUpload("ghost"); !errors.Is(err, impl.ErrRequestNotFound) {
		t.Fatalf("FallbackUpload unknown error = %v, want ErrRequestNotFound", err)
	}
}
