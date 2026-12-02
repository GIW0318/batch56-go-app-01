package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-onboarding-07"
)

func sampleRequest(id string) impl.IngestRequest {
	return impl.IngestRequest{
		ArtifactID: id,
		Applicant:  "candidate-1",
		Kind:       "id_card",
		Level:      impl.LevelMedium,
		Conclusion: impl.ConclusionApproved,
		Raw:        "raw-id-123456",
		Masked:     "****3456",
		At:         1000,
	}
}

func mustIngest(t *testing.T, v *impl.OnboardingArtifactVault, req impl.IngestRequest) impl.Artifact {
	t.Helper()
	artifact, err := v.Ingest(req)
	if err != nil {
		t.Fatalf("Ingest(%q) failed: %v", req.ArtifactID, err)
	}
	return artifact
}

func mustGrant(t *testing.T, v *impl.OnboardingArtifactVault, artifactID, purpose, applicant string, expiresAt int64) impl.RevealGrant {
	t.Helper()
	grant, err := v.IssueRevealGrant(artifactID, purpose, applicant, expiresAt)
	if err != nil {
		t.Fatalf("IssueRevealGrant(%q,%q,%q,%d) failed: %v", artifactID, purpose, applicant, expiresAt, err)
	}
	return grant
}

func TestIngestStoresMaskedArtifact(t *testing.T) {
	v := impl.NewOnboardingArtifactVault()
	artifact := mustIngest(t, v, sampleRequest("art-1"))
	if artifact.ArtifactID != "art-1" || artifact.Applicant != "candidate-1" || artifact.Kind != "id_card" {
		t.Fatalf("artifact = %+v", artifact)
	}
	if artifact.Level != impl.LevelMedium || artifact.Conclusion != impl.ConclusionApproved {
		t.Fatalf("level/conclusion = %d/%q", artifact.Level, artifact.Conclusion)
	}
	if artifact.Masked != "****3456" || artifact.Masked == "raw-id-123456" {
		t.Fatalf("masked = %q", artifact.Masked)
	}
	if artifact.Digest == "" || artifact.Digest == "raw-id-123456" {
		t.Fatalf("digest = %q want non-empty and not raw", artifact.Digest)
	}
	if artifact.Handle == "" || artifact.Handle == "raw-id-123456" {
		t.Fatalf("handle = %q want opaque handle", artifact.Handle)
	}
	if artifact.Version != 1 || !artifact.RawPresent {
		t.Fatalf("version/raw = %d/%v want 1/true", artifact.Version, artifact.RawPresent)
	}
	if artifact.RetainUntil != 1000+impl.DefaultApprovedRetention {
		t.Fatalf("retain until = %d want %d", artifact.RetainUntil, 1000+impl.DefaultApprovedRetention)
	}
}

func TestIngestValidation(t *testing.T) {
	v := impl.NewOnboardingArtifactVault()
	cases := []struct {
		name   string
		mutate func(*impl.IngestRequest)
		want   error
	}{
		{"empty id", func(r *impl.IngestRequest) { r.ArtifactID = "" }, impl.ErrInvalidArtifactID},
		{"blank id", func(r *impl.IngestRequest) { r.ArtifactID = "   " }, impl.ErrInvalidArtifactID},
		{"empty applicant", func(r *impl.IngestRequest) { r.Applicant = "" }, impl.ErrInvalidApplicant},
		{"empty kind", func(r *impl.IngestRequest) { r.Kind = "" }, impl.ErrInvalidKind},
		{"level zero", func(r *impl.IngestRequest) { r.Level = 0 }, impl.ErrInvalidLevel},
		{"level four", func(r *impl.IngestRequest) { r.Level = 4 }, impl.ErrInvalidLevel},
		{"bad conclusion", func(r *impl.IngestRequest) { r.Conclusion = "maybe" }, impl.ErrInvalidConclusion},
		{"empty raw", func(r *impl.IngestRequest) { r.Raw = "" }, impl.ErrInvalidRaw},
		{"empty mask", func(r *impl.IngestRequest) { r.Masked = "" }, impl.ErrInvalidMask},
		{"zero time", func(r *impl.IngestRequest) { r.At = 0 }, impl.ErrInvalidTime},
	}
	for _, tc := range cases {
		req := sampleRequest("art-1")
		tc.mutate(&req)
		if _, err := v.Ingest(req); !errors.Is(err, tc.want) {
			t.Fatalf("%s: error = %v want %v", tc.name, err, tc.want)
		}
	}
}

func TestIngestRejectsDuplicateArtifactID(t *testing.T) {
	v := impl.NewOnboardingArtifactVault()
	mustIngest(t, v, sampleRequest("art-1"))
	if _, err := v.Ingest(sampleRequest("art-1")); !errors.Is(err, impl.ErrArtifactExists) {
		t.Fatalf("duplicate ingest error = %v want ErrArtifactExists", err)
	}
}

func TestMaskedViewAndMetaNeverReturnRaw(t *testing.T) {
	v := impl.NewOnboardingArtifactVault()
	mustIngest(t, v, sampleRequest("art-1"))
	masked, err := v.MaskedView("art-1")
	if err != nil {
		t.Fatalf("MaskedView failed: %v", err)
	}
	if masked != "****3456" || masked == "raw-id-123456" {
		t.Fatalf("masked view = %q", masked)
	}
	meta, err := v.ArtifactMeta("art-1")
	if err != nil {
		t.Fatalf("ArtifactMeta failed: %v", err)
	}
	if meta.Masked != "****3456" || meta.Digest == "" || meta.Handle == "" {
		t.Fatalf("meta = %+v", meta)
	}
	handle, err := v.Handle("art-1")
	if err != nil {
		t.Fatalf("Handle failed: %v", err)
	}
	if handle != meta.Handle || handle == "raw-id-123456" {
		t.Fatalf("handle = %q want %q", handle, meta.Handle)
	}
	if _, err := v.MaskedView("missing"); !errors.Is(err, impl.ErrArtifactNotFound) {
		t.Fatalf("masked missing error = %v want ErrArtifactNotFound", err)
	}
	if _, err := v.ArtifactMeta("missing"); !errors.Is(err, impl.ErrArtifactNotFound) {
		t.Fatalf("meta missing error = %v want ErrArtifactNotFound", err)
	}
	if _, err := v.Handle("missing"); !errors.Is(err, impl.ErrArtifactNotFound) {
		t.Fatalf("handle missing error = %v want ErrArtifactNotFound", err)
	}
}

func TestIssueRevealGrantBindsFields(t *testing.T) {
	v := impl.NewOnboardingArtifactVault()
	mustIngest(t, v, sampleRequest("art-1"))
	grant := mustGrant(t, v, "art-1", "loan_audit", "auditor-1", 2000)
	if grant.GrantID == "" || grant.ArtifactID != "art-1" || grant.Purpose != "loan_audit" || grant.Applicant != "auditor-1" {
		t.Fatalf("grant = %+v", grant)
	}
	if grant.ExpiresAt != 2000 || grant.Used || grant.Revoked {
		t.Fatalf("grant flags = %+v", grant)
	}
	stored, ok := v.Grant(grant.GrantID)
	if !ok || stored.Applicant != "auditor-1" || stored.Purpose != "loan_audit" {
		t.Fatalf("stored grant = %+v ok=%v", stored, ok)
	}
	if _, err := v.IssueRevealGrant("missing", "audit", "auditor-1", 2000); !errors.Is(err, impl.ErrArtifactNotFound) {
		t.Fatalf("missing artifact error = %v want ErrArtifactNotFound", err)
	}
	if _, err := v.IssueRevealGrant("art-1", "  ", "auditor-1", 2000); !errors.Is(err, impl.ErrInvalidPurpose) {
		t.Fatalf("blank purpose error = %v want ErrInvalidPurpose", err)
	}
	if _, err := v.IssueRevealGrant("art-1", "audit", "", 2000); !errors.Is(err, impl.ErrInvalidApplicant) {
		t.Fatalf("blank applicant error = %v want ErrInvalidApplicant", err)
	}
	if _, err := v.IssueRevealGrant("art-1", "audit", "auditor-1", 0); !errors.Is(err, impl.ErrInvalidGrant) {
		t.Fatalf("zero expiry error = %v want ErrInvalidGrant", err)
	}
}

func TestRevealWithValidGrantReturnsRawOnce(t *testing.T) {
	v := impl.NewOnboardingArtifactVault()
	mustIngest(t, v, sampleRequest("art-1"))
	grant := mustGrant(t, v, "art-1", "loan_audit", "auditor-1", 2000)
	raw, err := v.Reveal(grant.GrantID, "auditor-1", 1500)
	if err != nil {
		t.Fatalf("Reveal failed: %v", err)
	}
	if raw != "raw-id-123456" {
		t.Fatalf("raw = %q want original value", raw)
	}
	if _, err := v.Reveal(grant.GrantID, "auditor-1", 1501); !errors.Is(err, impl.ErrGrantUsed) {
		t.Fatalf("second reveal error = %v want ErrGrantUsed", err)
	}
	stored, ok := v.Grant(grant.GrantID)
	if !ok || !stored.Used {
		t.Fatalf("grant used = %+v ok=%v want true", stored, ok)
	}
	log := v.RevealLog("art-1")
	if len(log) != 1 {
		t.Fatalf("reveal log = %+v want one entry", log)
	}
	if log[0].GrantID != grant.GrantID || log[0].Purpose != "loan_audit" || log[0].Applicant != "auditor-1" || log[0].At != 1500 {
		t.Fatalf("reveal record = %+v", log[0])
	}
}

func TestRevealRejectsWrongApplicant(t *testing.T) {
	v := impl.NewOnboardingArtifactVault()
	mustIngest(t, v, sampleRequest("art-1"))
	grant := mustGrant(t, v, "art-1", "loan_audit", "auditor-1", 2000)
	if _, err := v.Reveal(grant.GrantID, "auditor-2", 1500); !errors.Is(err, impl.ErrGrantApplicant) {
		t.Fatalf("wrong applicant error = %v want ErrGrantApplicant", err)
	}
	stored, _ := v.Grant(grant.GrantID)
	if stored.Used {
		t.Fatalf("grant consumed by rejected reveal: %+v", stored)
	}
	if _, err := v.Reveal(grant.GrantID, "auditor-1", 1500); err != nil {
		t.Fatalf("correct applicant reveal failed: %v", err)
	}
}

func TestRevealRejectsExpiredGrant(t *testing.T) {
	v := impl.NewOnboardingArtifactVault()
	mustIngest(t, v, sampleRequest("art-1"))
	mustIngest(t, v, sampleRequest("art-2"))
	expired := mustGrant(t, v, "art-1", "loan_audit", "auditor-1", 200)
	if _, err := v.Reveal(expired.GrantID, "auditor-1", 200); !errors.Is(err, impl.ErrGrantExpired) {
		t.Fatalf("expired reveal error = %v want ErrGrantExpired", err)
	}
	if stored, _ := v.Grant(expired.GrantID); stored.Used {
		t.Fatalf("expired grant marked used: %+v", stored)
	}
	boundary := mustGrant(t, v, "art-2", "loan_audit", "auditor-1", 200)
	if _, err := v.Reveal(boundary.GrantID, "auditor-1", 199); err != nil {
		t.Fatalf("reveal just before expiry failed: %v", err)
	}
}

func TestRevokeGrantBlocksReveal(t *testing.T) {
	v := impl.NewOnboardingArtifactVault()
	mustIngest(t, v, sampleRequest("art-1"))
	grant := mustGrant(t, v, "art-1", "loan_audit", "auditor-1", 2000)
	if err := v.RevokeGrant(grant.GrantID); err != nil {
		t.Fatalf("RevokeGrant failed: %v", err)
	}
	if err := v.RevokeGrant(grant.GrantID); err != nil {
		t.Fatalf("second RevokeGrant failed: %v", err)
	}
	if _, err := v.Reveal(grant.GrantID, "auditor-1", 1500); !errors.Is(err, impl.ErrGrantRevoked) {
		t.Fatalf("reveal after revoke error = %v want ErrGrantRevoked", err)
	}
	if err := v.RevokeGrant("missing"); !errors.Is(err, impl.ErrGrantNotFound) {
		t.Fatalf("revoke missing error = %v want ErrGrantNotFound", err)
	}
}

func TestRevealKeepsArtifactVersionAndAppendsLog(t *testing.T) {
	v := impl.NewOnboardingArtifactVault()
	mustIngest(t, v, sampleRequest("art-1"))
	grant := mustGrant(t, v, "art-1", "loan_audit", "auditor-1", 2000)
	if _, err := v.Reveal(grant.GrantID, "auditor-1", 1500); err != nil {
		t.Fatalf("Reveal failed: %v", err)
	}
	meta, err := v.ArtifactMeta("art-1")
	if err != nil {
		t.Fatalf("ArtifactMeta failed: %v", err)
	}
	if meta.Version != 1 {
		t.Fatalf("version after reveal = %d want 1", meta.Version)
	}
	log := v.RevealLog("art-1")
	if len(log) != 1 || log[0].Version != 1 {
		t.Fatalf("reveal log = %+v want one entry at version 1", log)
	}
	if masked, err := v.MaskedView("art-1"); err != nil || masked != "****3456" {
		t.Fatalf("masked view = %q err=%v", masked, err)
	}
}

func TestRetentionStateUsesConclusionPolicy(t *testing.T) {
	v := impl.NewOnboardingArtifactVault()
	approved := sampleRequest("art-approved")
	rejected := sampleRequest("art-rejected")
	rejected.Conclusion = impl.ConclusionRejected
	pending := sampleRequest("art-pending")
	pending.Conclusion = impl.ConclusionPending
	mustIngest(t, v, approved)
	mustIngest(t, v, rejected)
	mustIngest(t, v, pending)

	approvedState, err := v.RetentionState("art-approved")
	if err != nil {
		t.Fatalf("RetentionState approved failed: %v", err)
	}
	if approvedState.RetainUntil != 1000+impl.DefaultApprovedRetention {
		t.Fatalf("approved retain until = %d want %d", approvedState.RetainUntil, 1000+impl.DefaultApprovedRetention)
	}
	rejectedState, err := v.RetentionState("art-rejected")
	if err != nil {
		t.Fatalf("RetentionState rejected failed: %v", err)
	}
	if rejectedState.RetainUntil != 1000+impl.DefaultRejectedRetention {
		t.Fatalf("rejected retain until = %d want %d", rejectedState.RetainUntil, 1000+impl.DefaultRejectedRetention)
	}
	if rejectedState.RetainUntil >= approvedState.RetainUntil {
		t.Fatalf("rejected retention %d not shorter than approved %d", rejectedState.RetainUntil, approvedState.RetainUntil)
	}
	pendingState, err := v.RetentionState("art-pending")
	if err != nil {
		t.Fatalf("RetentionState pending failed: %v", err)
	}
	if pendingState.RetainUntil != 1000+impl.DefaultPendingRetention {
		t.Fatalf("pending retain until = %d want %d", pendingState.RetainUntil, 1000+impl.DefaultPendingRetention)
	}
	if !approvedState.RawPresent || approvedState.Masked != "****3456" || approvedState.Digest == "" {
		t.Fatalf("approved state = %+v", approvedState)
	}
	if _, err := v.RetentionState("missing"); !errors.Is(err, impl.ErrArtifactNotFound) {
		t.Fatalf("missing retention error = %v want ErrArtifactNotFound", err)
	}
}

func TestSetRetentionPolicyValidatedForNewIngest(t *testing.T) {
	v := impl.NewOnboardingArtifactVault()
	policy := impl.RetentionPolicy{Approved: 1000, Rejected: 100, Pending: 50}
	if err := v.SetRetentionPolicy(policy); err != nil {
		t.Fatalf("SetRetentionPolicy failed: %v", err)
	}
	if got := v.Policy(); got != policy {
		t.Fatalf("policy = %+v want %+v", got, policy)
	}
	artifact := mustIngest(t, v, sampleRequest("art-1"))
	if artifact.RetainUntil != 2000 {
		t.Fatalf("retain until = %d want 2000", artifact.RetainUntil)
	}
	badPolicies := []impl.RetentionPolicy{
		{Approved: 0, Rejected: 10, Pending: 10},
		{Approved: 100, Rejected: 100, Pending: 10},
		{Approved: 100, Rejected: 200, Pending: 10},
		{Approved: 100, Rejected: 10, Pending: 0},
	}
	for _, bad := range badPolicies {
		if err := v.SetRetentionPolicy(bad); !errors.Is(err, impl.ErrInvalidPolicy) {
			t.Fatalf("policy %+v error = %v want ErrInvalidPolicy", bad, err)
		}
	}
	if got := v.Policy(); got != policy {
		t.Fatalf("policy changed by rejected update: %+v", got)
	}
}

func TestPurgeExpiredDestroysRawKeepsMaskAndDigest(t *testing.T) {
	v := impl.NewOnboardingArtifactVault()
	if err := v.SetRetentionPolicy(impl.RetentionPolicy{Approved: 1000, Rejected: 100, Pending: 300}); err != nil {
		t.Fatalf("SetRetentionPolicy failed: %v", err)
	}
	approved := sampleRequest("art-approved")
	rejected := sampleRequest("art-rejected")
	rejected.Conclusion = impl.ConclusionRejected
	mustIngest(t, v, approved)
	mustIngest(t, v, rejected)
	if n := v.PurgeExpired(600); n != 1 {
		t.Fatalf("purged = %d want 1", n)
	}
	rejectedState, err := v.RetentionState("art-rejected")
	if err != nil {
		t.Fatalf("RetentionState rejected failed: %v", err)
	}
	if rejectedState.RawPresent {
		t.Fatalf("rejected raw still present: %+v", rejectedState)
	}
	if rejectedState.Masked != "****3456" || rejectedState.Digest == "" {
		t.Fatalf("rejected mask/digest lost: %+v", rejectedState)
	}
	approvedState, err := v.RetentionState("art-approved")
	if err != nil {
		t.Fatalf("RetentionState approved failed: %v", err)
	}
	if !approvedState.RawPresent {
		t.Fatalf("approved raw destroyed early: %+v", approvedState)
	}
	if masked, err := v.MaskedView("art-rejected"); err != nil || masked != "****3456" {
		t.Fatalf("masked view after purge = %q err=%v", masked, err)
	}
	if n := v.PurgeExpired(600); n != 0 {
		t.Fatalf("second purge = %d want 0", n)
	}
}

func TestPurgeExpiredSkipsUnexpired(t *testing.T) {
	v := impl.NewOnboardingArtifactVault()
	mustIngest(t, v, sampleRequest("art-1"))
	if n := v.PurgeExpired(1000); n != 0 {
		t.Fatalf("purged = %d want 0", n)
	}
	state, err := v.RetentionState("art-1")
	if err != nil {
		t.Fatalf("RetentionState failed: %v", err)
	}
	if !state.RawPresent {
		t.Fatalf("raw destroyed before retention end: %+v", state)
	}
}

func TestSnapshotRestorePreservesVault(t *testing.T) {
	v := impl.NewOnboardingArtifactVault()
	approved := sampleRequest("art-1")
	rejected := sampleRequest("art-2")
	rejected.Conclusion = impl.ConclusionRejected
	approvedArtifact := mustIngest(t, v, approved)
	mustIngest(t, v, rejected)
	grant := mustGrant(t, v, "art-1", "loan_audit", "auditor-1", 2000)
	if _, err := v.Reveal(grant.GrantID, "auditor-1", 1500); err != nil {
		t.Fatalf("Reveal failed: %v", err)
	}
	snapshot, err := v.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	found := false
	for i := range snapshot.Artifacts {
		if snapshot.Artifacts[i].ArtifactID == "art-1" {
			snapshot.Artifacts[i].Masked = "tampered"
			found = true
		}
	}
	if !found {
		t.Fatalf("snapshot missing art-1: %+v", snapshot.Artifacts)
	}
	if masked, err := v.MaskedView("art-1"); err != nil || masked != approvedArtifact.Masked {
		t.Fatalf("snapshot aliases vault state: mask=%q err=%v", masked, err)
	}
	snapshot, err = v.Snapshot()
	if err != nil {
		t.Fatalf("second Snapshot failed: %v", err)
	}
	restored := impl.NewOnboardingArtifactVault()
	if err := restored.Restore(snapshot); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	masked, err := restored.MaskedView("art-1")
	if err != nil {
		t.Fatalf("MaskedView after restore failed: %v", err)
	}
	if masked != approvedArtifact.Masked {
		t.Fatalf("masked after restore = %q want %q", masked, approvedArtifact.Masked)
	}
	storedGrant, ok := restored.Grant(grant.GrantID)
	if !ok || !storedGrant.Used {
		t.Fatalf("grant after restore = %+v ok=%v want used", storedGrant, ok)
	}
	if _, err := restored.Reveal(grant.GrantID, "auditor-1", 1500); !errors.Is(err, impl.ErrGrantUsed) {
		t.Fatalf("reveal after restore error = %v want ErrGrantUsed", err)
	}
	log := restored.RevealLog("art-1")
	if len(log) != 1 || log[0].GrantID != grant.GrantID {
		t.Fatalf("reveal log after restore = %+v", log)
	}
	state, err := restored.RetentionState("art-2")
	if err != nil {
		t.Fatalf("RetentionState after restore failed: %v", err)
	}
	if state.Conclusion != impl.ConclusionRejected || !state.RawPresent {
		t.Fatalf("rejected state after restore = %+v", state)
	}
}
