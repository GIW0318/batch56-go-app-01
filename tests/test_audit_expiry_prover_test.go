package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-audit-10"
)

func auditEntries(ids ...string) []impl.AuditEntry {
	out := make([]impl.AuditEntry, 0, len(ids))
	for _, id := range ids {
		out = append(out, impl.AuditEntry{ID: id, Payload: "payload-" + id})
	}
	return out
}

func newProver(t *testing.T) *impl.AuditExpiryProver {
	t.Helper()
	return impl.NewAuditExpiryProver(map[string]int64{"ops": 100, "legal": 50})
}

func ingestRange(t *testing.T, p *impl.AuditExpiryProver, rangeID, category string, at int64, entries []impl.AuditEntry) impl.RetentionRange {
	t.Helper()
	r, err := p.Ingest(rangeID, category, at, entries)
	if err != nil {
		t.Fatalf("Ingest(%q, %q, %d) failed: %v", rangeID, category, at, err)
	}
	return r
}

func findRange(t *testing.T, ranges []impl.RetentionRange, rangeID string) impl.RetentionRange {
	t.Helper()
	for _, r := range ranges {
		if r.RangeID == rangeID {
			return r
		}
	}
	t.Fatalf("range %q not found in %+v", rangeID, ranges)
	return impl.RetentionRange{}
}

func TestIngestRejectsUnknownCategoryAndDuplicateRange(t *testing.T) {
	p := newProver(t)
	if _, err := p.Ingest("r1", "unknown", 0, auditEntries("a")); !errors.Is(err, impl.ErrUnknownCategory) {
		t.Fatalf("unknown category error = %v, want ErrUnknownCategory", err)
	}
	if _, err := p.Ingest("", "ops", 0, auditEntries("a")); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("empty range id error = %v, want ErrInvalidRange", err)
	}
	r := ingestRange(t, p, "r1", "ops", 0, auditEntries("a", "b"))
	if r.ExpiresAt != 100 || r.Count != 2 || r.State != impl.RangeStateLive {
		t.Fatalf("ingested range = %+v, want expiry 100 count 2 live", r)
	}
	if _, err := p.Ingest("r1", "ops", 0, auditEntries("a")); !errors.Is(err, impl.ErrRangeExists) {
		t.Fatalf("duplicate range error = %v, want ErrRangeExists", err)
	}
}

func TestIngestRejectsInvalidEntriesAndOversizedRange(t *testing.T) {
	p := newProver(t)
	if _, err := p.Ingest("r1", "ops", 0, nil); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("empty entries error = %v, want ErrInvalidRange", err)
	}
	if _, err := p.Ingest("r1", "ops", 0, []impl.AuditEntry{{ID: "", Payload: "x"}}); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("empty entry id error = %v, want ErrInvalidRange", err)
	}
	if _, err := p.Ingest("r1", "ops", 0, []impl.AuditEntry{{ID: "a", Payload: "x"}, {ID: "a", Payload: "y"}}); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("duplicate entry id error = %v, want ErrInvalidRange", err)
	}
	big := make([]impl.AuditEntry, 0, impl.MaxPurgeEntries+1)
	for i := 0; i <= impl.MaxPurgeEntries; i++ {
		big = append(big, impl.AuditEntry{ID: fmt.Sprintf("e-%03d", i), Payload: "x"})
	}
	if _, err := p.Ingest("r1", "ops", 0, big); !errors.Is(err, impl.ErrRangeTooLarge) {
		t.Fatalf("oversized range error = %v, want ErrRangeTooLarge", err)
	}
}

func TestPlanExpiryListsOnlyActionableDueRanges(t *testing.T) {
	p := newProver(t)
	ingestRange(t, p, "r1", "ops", 0, auditEntries("a"))
	ingestRange(t, p, "r2", "legal", 0, auditEntries("b"))
	due, err := p.PlanExpiry(60)
	if err != nil {
		t.Fatalf("PlanExpiry failed: %v", err)
	}
	if len(due) != 1 || due[0].RangeID != "r2" {
		t.Fatalf("due ranges at 60 = %+v, want only r2", due)
	}
	none, err := p.PlanExpiry(40)
	if err != nil {
		t.Fatalf("PlanExpiry at 40 failed: %v", err)
	}
	if len(none) != 0 {
		t.Fatalf("due ranges at 40 = %+v, want none", none)
	}
	if _, err := p.HoldRange("r2", "case-1", 1000); err != nil {
		t.Fatalf("HoldRange failed: %v", err)
	}
	heldDue, err := p.PlanExpiry(60)
	if err != nil {
		t.Fatalf("PlanExpiry while held failed: %v", err)
	}
	if len(heldDue) != 0 {
		t.Fatalf("held range still actionable: %+v", heldDue)
	}
}

func TestListExpiredIncludesHeldAndPurged(t *testing.T) {
	p := newProver(t)
	ingestRange(t, p, "r1", "ops", 0, auditEntries("a", "b"))
	ingestRange(t, p, "r2", "ops", 0, auditEntries("c", "d", "e"))
	ingestRange(t, p, "r3", "ops", 400, auditEntries("f"))
	if _, err := p.HoldRange("r1", "case-1", 1000); err != nil {
		t.Fatalf("HoldRange failed: %v", err)
	}
	if _, err := p.AppendProof("r2", 200); err != nil {
		t.Fatalf("AppendProof failed: %v", err)
	}
	if _, err := p.PurgeRange("r2", 300); err != nil {
		t.Fatalf("PurgeRange failed: %v", err)
	}
	all, err := p.ListExpired(200)
	if err != nil {
		t.Fatalf("ListExpired failed: %v", err)
	}
	held := findRange(t, all, "r1")
	if held.State != impl.RangeStateDelayed || !held.Held {
		t.Fatalf("held range = %+v, want delayed and held", held)
	}
	purged := findRange(t, all, "r2")
	if purged.State != impl.RangeStatePurged || purged.Count != 3 {
		t.Fatalf("purged range = %+v, want purged with count 3", purged)
	}
	for _, r := range all {
		if r.RangeID == "r3" {
			t.Fatalf("not-due range r3 appeared in expired list")
		}
	}
}

func TestHoldBlocksPurge(t *testing.T) {
	p := newProver(t)
	ingestRange(t, p, "r1", "ops", 0, auditEntries("a", "b"))
	if _, err := p.AppendProof("r1", 200); err != nil {
		t.Fatalf("AppendProof failed: %v", err)
	}
	if _, err := p.HoldRange("r1", "export-9", 1000); err != nil {
		t.Fatalf("HoldRange failed: %v", err)
	}
	if _, err := p.PurgeRange("r1", 300); !errors.Is(err, impl.ErrRangeHeld) {
		t.Fatalf("purge while held error = %v, want ErrRangeHeld", err)
	}
	all, err := p.ListExpired(300)
	if err != nil {
		t.Fatalf("ListExpired failed: %v", err)
	}
	r := findRange(t, all, "r1")
	if r.Count != 2 || r.State != impl.RangeStateDelayed {
		t.Fatalf("held range after rejected purge = %+v, want count 2 delayed", r)
	}
}

func TestReleaseHoldThenPurgeSucceeds(t *testing.T) {
	p := newProver(t)
	ingestRange(t, p, "r1", "ops", 0, auditEntries("a", "b"))
	if _, err := p.HoldRange("r1", "case-7", 1000); err != nil {
		t.Fatalf("HoldRange failed: %v", err)
	}
	if _, err := p.ReleaseHold("r1", "case-7"); err != nil {
		t.Fatalf("ReleaseHold failed: %v", err)
	}
	if _, err := p.AppendProof("r1", 200); err != nil {
		t.Fatalf("AppendProof failed: %v", err)
	}
	result, err := p.PurgeRange("r1", 10000)
	if err != nil {
		t.Fatalf("PurgeRange after release failed: %v", err)
	}
	if result.Count != 2 || result.AlreadyPurged {
		t.Fatalf("purge result = %+v, want count 2 first purge", result)
	}
	all, err := p.ListExpired(10000)
	if err != nil {
		t.Fatalf("ListExpired failed: %v", err)
	}
	r := findRange(t, all, "r1")
	if r.State != impl.RangeStatePurged {
		t.Fatalf("range state after purge = %q, want purged", r.State)
	}
}

func TestPurgeRequiresProof(t *testing.T) {
	p := newProver(t)
	ingestRange(t, p, "r1", "ops", 0, auditEntries("a"))
	if _, err := p.PurgeRange("r1", 200); !errors.Is(err, impl.ErrNoProof) {
		t.Fatalf("purge without proof error = %v, want ErrNoProof", err)
	}
	all, err := p.ListExpired(200)
	if err != nil {
		t.Fatalf("ListExpired failed: %v", err)
	}
	r := findRange(t, all, "r1")
	if r.State != impl.RangeStateLive || r.Count != 1 {
		t.Fatalf("range after rejected purge = %+v, want live count 1", r)
	}
}

func TestAppendProofRequiresDueRange(t *testing.T) {
	p := newProver(t)
	ingestRange(t, p, "r1", "ops", 100, auditEntries("a"))
	if _, err := p.AppendProof("r1", 50); !errors.Is(err, impl.ErrNotDue) {
		t.Fatalf("proof before expiry error = %v, want ErrNotDue", err)
	}
	if got := len(p.Proofs()); got != 0 {
		t.Fatalf("proof count after rejected append = %d, want 0", got)
	}
}

func TestComputeDigestReportsCountAndStableDigest(t *testing.T) {
	p := newProver(t)
	ingestRange(t, p, "r1", "ops", 0, auditEntries("a", "b"))
	ingestRange(t, p, "r2", "ops", 0, []impl.AuditEntry{{ID: "a", Payload: "other"}, {ID: "b", Payload: "other"}})
	first, err := p.ComputeDigest("r1")
	if err != nil {
		t.Fatalf("ComputeDigest r1 failed: %v", err)
	}
	second, err := p.ComputeDigest("r1")
	if err != nil {
		t.Fatalf("second ComputeDigest r1 failed: %v", err)
	}
	if first.Count != 2 || first.Digest == "" {
		t.Fatalf("digest info = %+v, want count 2 and non-empty digest", first)
	}
	if first.Digest != second.Digest {
		t.Fatalf("digest changed between identical calls: %q vs %q", first.Digest, second.Digest)
	}
	other, err := p.ComputeDigest("r2")
	if err != nil {
		t.Fatalf("ComputeDigest r2 failed: %v", err)
	}
	if other.Digest == first.Digest {
		t.Fatalf("different contents produced the same digest %q", other.Digest)
	}
}

func TestAppendProofRecordsDigestAndDeletionInstant(t *testing.T) {
	p := newProver(t)
	ingestRange(t, p, "r1", "ops", 0, auditEntries("a", "b", "c"))
	digest, err := p.ComputeDigest("r1")
	if err != nil {
		t.Fatalf("ComputeDigest failed: %v", err)
	}
	proof, err := p.AppendProof("r1", 250)
	if err != nil {
		t.Fatalf("AppendProof failed: %v", err)
	}
	if proof.RangeID != "r1" || proof.Category != "ops" || proof.DeletedAt != 250 {
		t.Fatalf("proof identity = %+v", proof)
	}
	if proof.Count != digest.Count || proof.Digest != digest.Digest {
		t.Fatalf("proof digest = count %d digest %q, want count %d digest %q", proof.Count, proof.Digest, digest.Count, digest.Digest)
	}
	if proof.ProofID == "" || proof.ChainDigest == "" {
		t.Fatalf("proof id/chain digest empty: %+v", proof)
	}
	proofs := p.Proofs()
	if len(proofs) != 1 || proofs[0].ProofID != proof.ProofID {
		t.Fatalf("proof list = %+v, want the appended proof", proofs)
	}
}

func TestVerifyProofBeforeDeletion(t *testing.T) {
	p := newProver(t)
	ingestRange(t, p, "r1", "ops", 0, auditEntries("a", "b"))
	proof, err := p.AppendProof("r1", 200)
	if err != nil {
		t.Fatalf("AppendProof failed: %v", err)
	}
	verified, err := p.VerifyProof(proof.ProofID)
	if err != nil {
		t.Fatalf("VerifyProof failed: %v", err)
	}
	if !verified.ChainValid || verified.Count != 2 || verified.Digest != proof.Digest {
		t.Fatalf("verification = %+v, want valid chain count 2", verified)
	}
	if _, err := p.VerifyProof("proof-missing"); !errors.Is(err, impl.ErrProofNotFound) {
		t.Fatalf("unknown proof error = %v, want ErrProofNotFound", err)
	}
}

func TestProofChainLinksSuccessiveRanges(t *testing.T) {
	p := newProver(t)
	ingestRange(t, p, "r1", "ops", 0, auditEntries("a"))
	ingestRange(t, p, "r2", "ops", 0, auditEntries("b"))
	first, err := p.AppendProof("r1", 200)
	if err != nil {
		t.Fatalf("first AppendProof failed: %v", err)
	}
	second, err := p.AppendProof("r2", 210)
	if err != nil {
		t.Fatalf("second AppendProof failed: %v", err)
	}
	if first.PrevDigest != "" {
		t.Fatalf("first proof prev digest = %q, want empty", first.PrevDigest)
	}
	if second.PrevDigest != first.ChainDigest {
		t.Fatalf("second proof prev digest = %q, want %q", second.PrevDigest, first.ChainDigest)
	}
	for _, proof := range []impl.ProofEntry{first, second} {
		verified, err := p.VerifyProof(proof.ProofID)
		if err != nil {
			t.Fatalf("VerifyProof(%q) failed: %v", proof.ProofID, err)
		}
		if !verified.ChainValid {
			t.Fatalf("proof %q chain not valid", proof.ProofID)
		}
	}
	if got := len(p.Proofs()); got != 2 {
		t.Fatalf("proof count = %d, want 2", got)
	}
}

func TestPurgeRemovesRangeAndKeepsExpiredEntry(t *testing.T) {
	p := newProver(t)
	ingestRange(t, p, "r1", "ops", 0, auditEntries("a", "b", "c"))
	if _, err := p.AppendProof("r1", 200); err != nil {
		t.Fatalf("AppendProof failed: %v", err)
	}
	result, err := p.PurgeRange("r1", 300)
	if err != nil {
		t.Fatalf("PurgeRange failed: %v", err)
	}
	if result.Count != 3 || result.AlreadyPurged || result.ProofID == "" {
		t.Fatalf("purge result = %+v, want first purge of 3 entries with proof id", result)
	}
	due, err := p.PlanExpiry(300)
	if err != nil {
		t.Fatalf("PlanExpiry failed: %v", err)
	}
	for _, r := range due {
		if r.RangeID == "r1" {
			t.Fatalf("purged range still actionable: %+v", r)
		}
	}
	all, err := p.ListExpired(300)
	if err != nil {
		t.Fatalf("ListExpired failed: %v", err)
	}
	kept := findRange(t, all, "r1")
	if kept.State != impl.RangeStatePurged || kept.Count != 3 {
		t.Fatalf("expired entry after purge = %+v, want purged count 3", kept)
	}
}

func TestConcurrentPurgeDifferentRangesKeepsChain(t *testing.T) {
	p := newProver(t)
	const workers = 8
	for i := 0; i < workers; i++ {
		ingestRange(t, p, fmt.Sprintf("r-%d", i), "ops", 0, auditEntries(fmt.Sprintf("a-%d", i)))
	}
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			rangeID := fmt.Sprintf("r-%d", i)
			if _, err := p.AppendProof(rangeID, 200); err != nil {
				errs <- fmt.Errorf("AppendProof(%s): %w", rangeID, err)
				return
			}
			if _, err := p.PurgeRange(rangeID, 300); err != nil {
				errs <- fmt.Errorf("PurgeRange(%s): %w", rangeID, err)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent purge failed: %v", err)
	}
	proofs := p.Proofs()
	if len(proofs) != workers {
		t.Fatalf("proof count = %d, want %d", len(proofs), workers)
	}
	for i, proof := range proofs {
		if proof.ChainDigest == "" {
			t.Fatalf("proof %q has empty chain digest", proof.ProofID)
		}
		if i == 0 {
			if proof.PrevDigest != "" {
				t.Fatalf("first proof prev digest = %q, want empty", proof.PrevDigest)
			}
			continue
		}
		if proof.PrevDigest != proofs[i-1].ChainDigest {
			t.Fatalf("proof %q prev digest = %q, want %q", proof.ProofID, proof.PrevDigest, proofs[i-1].ChainDigest)
		}
	}
}

func TestHoldRangeValidation(t *testing.T) {
	p := newProver(t)
	ingestRange(t, p, "r1", "ops", 0, auditEntries("a"))
	if _, err := p.HoldRange("missing", "case-1", 100); !errors.Is(err, impl.ErrRangeNotFound) {
		t.Fatalf("hold unknown range error = %v, want ErrRangeNotFound", err)
	}
	if _, err := p.HoldRange("r1", "", 100); !errors.Is(err, impl.ErrInvalidHold) {
		t.Fatalf("empty hold id error = %v, want ErrInvalidHold", err)
	}
	if _, err := p.HoldRange("r1", "case-1", 100); err != nil {
		t.Fatalf("HoldRange failed: %v", err)
	}
	if _, err := p.HoldRange("r1", "case-1", 200); !errors.Is(err, impl.ErrHoldExists) {
		t.Fatalf("duplicate hold error = %v, want ErrHoldExists", err)
	}
	if _, err := p.ReleaseHold("r1", "missing"); !errors.Is(err, impl.ErrHoldNotFound) {
		t.Fatalf("release unknown hold error = %v, want ErrHoldNotFound", err)
	}
}
