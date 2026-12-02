package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-moderation-07"
)

func sampleItems() []impl.EvidenceItem {
	return []impl.EvidenceItem{
		{ItemID: "report-1", Kind: impl.KindReport, Content: "report body"},
		{ItemID: "snap-1", Kind: impl.KindSnapshot, Content: "snapshot body"},
		{ItemID: "review-1", Kind: impl.KindReviewRecord, Content: "review body"},
	}
}

func mustBuild(t *testing.T, m *impl.ModerationEvidenceBundle, caseID, bundleID string, items []impl.EvidenceItem) impl.EvidenceBundle {
	t.Helper()
	bundle, err := m.BuildBundle(caseID, bundleID, items)
	if err != nil {
		t.Fatalf("BuildBundle(%q,%q) failed: %v", caseID, bundleID, err)
	}
	return bundle
}

func mustSeal(t *testing.T, m *impl.ModerationEvidenceBundle, bundleID string) impl.EvidenceBundle {
	t.Helper()
	bundle, err := m.SealBundle(bundleID)
	if err != nil {
		t.Fatalf("SealBundle(%q) failed: %v", bundleID, err)
	}
	return bundle
}

func TestBuildBundleValidatesIdentityAndItems(t *testing.T) {
	m := impl.NewModerationEvidenceBundle()
	bundle := mustBuild(t, m, "case-1", "bundle-1", sampleItems())
	if bundle.CaseID != "case-1" || bundle.BundleID != "bundle-1" {
		t.Fatalf("bundle = %+v", bundle)
	}
	if bundle.Version != 0 || bundle.BaseVersion != 0 || bundle.State != impl.BundleStateBuilding {
		t.Fatalf("initial bundle = %+v want version 0 building", bundle)
	}
	if len(bundle.Items) != 3 || bundle.Digest != "" {
		t.Fatalf("items/digest = %d/%q", len(bundle.Items), bundle.Digest)
	}

	valid := []impl.EvidenceItem{{ItemID: "report-1", Kind: impl.KindReport, Content: "body"}}
	if _, err := m.BuildBundle("", "bundle-2", valid); !errors.Is(err, impl.ErrInvalidCaseID) {
		t.Fatalf("empty case error = %v want ErrInvalidCaseID", err)
	}
	if _, err := m.BuildBundle("case-2", "", valid); !errors.Is(err, impl.ErrInvalidBundleID) {
		t.Fatalf("empty bundle error = %v want ErrInvalidBundleID", err)
	}
	if _, err := m.BuildBundle("case-2", "bundle-3", nil); !errors.Is(err, impl.ErrInvalidItem) {
		t.Fatalf("nil items error = %v want ErrInvalidItem", err)
	}
	if _, err := m.BuildBundle("case-2", "bundle-4", []impl.EvidenceItem{{ItemID: "", Kind: impl.KindReport, Content: "body"}}); !errors.Is(err, impl.ErrInvalidItemID) {
		t.Fatalf("empty item id error = %v want ErrInvalidItemID", err)
	}
	if _, err := m.BuildBundle("case-2", "bundle-5", []impl.EvidenceItem{{ItemID: "report-1", Kind: impl.KindReport, Content: ""}}); !errors.Is(err, impl.ErrInvalidItem) {
		t.Fatalf("empty content error = %v want ErrInvalidItem", err)
	}
}

func TestBuildBundleRejectsKindAndDuplicates(t *testing.T) {
	m := impl.NewModerationEvidenceBundle()
	if _, err := m.BuildBundle("case-1", "bundle-1", []impl.EvidenceItem{{ItemID: "chat-1", Kind: "chat", Content: "body"}}); !errors.Is(err, impl.ErrInvalidKind) {
		t.Fatalf("unknown kind error = %v want ErrInvalidKind", err)
	}
	if _, err := m.BuildBundle("case-1", "bundle-2", []impl.EvidenceItem{
		{ItemID: "report-1", Kind: impl.KindReport, Content: "one"},
		{ItemID: "report-1", Kind: impl.KindAppeal, Content: "two"},
	}); !errors.Is(err, impl.ErrDuplicateItem) {
		t.Fatalf("duplicate item error = %v want ErrDuplicateItem", err)
	}
	mustBuild(t, m, "case-1", "bundle-3", sampleItems())
	if _, err := m.BuildBundle("case-1", "bundle-3", sampleItems()); !errors.Is(err, impl.ErrBundleExists) {
		t.Fatalf("duplicate bundle error = %v want ErrBundleExists", err)
	}
}

func TestSealBundleComputesDigest(t *testing.T) {
	m := impl.NewModerationEvidenceBundle()
	mustBuild(t, m, "case-1", "bundle-1", sampleItems())
	sealed := mustSeal(t, m, "bundle-1")
	if sealed.Version != 1 || sealed.BaseVersion != 0 || sealed.State != impl.BundleStateSealed {
		t.Fatalf("sealed = %+v want version 1 sealed", sealed)
	}
	if sealed.Digest == "" {
		t.Fatalf("sealed digest is empty")
	}
	stored, err := m.BundleState("bundle-1")
	if err != nil {
		t.Fatalf("BundleState failed: %v", err)
	}
	if stored.Version != 1 || stored.Digest != sealed.Digest || len(stored.Items) != 3 {
		t.Fatalf("stored bundle = %+v", stored)
	}
	at, ok := m.BundleAt("bundle-1", 1)
	if !ok || at.Version != 1 || at.Digest != sealed.Digest {
		t.Fatalf("BundleAt(1) = %+v ok=%v", at, ok)
	}
}

func TestSealBundleRejectsResealAndUnknown(t *testing.T) {
	m := impl.NewModerationEvidenceBundle()
	mustBuild(t, m, "case-1", "bundle-1", sampleItems())
	mustSeal(t, m, "bundle-1")
	if _, err := m.SealBundle("bundle-1"); !errors.Is(err, impl.ErrBundleSealed) {
		t.Fatalf("reseal error = %v want ErrBundleSealed", err)
	}
	if _, err := m.SealBundle("missing"); !errors.Is(err, impl.ErrBundleNotFound) {
		t.Fatalf("seal unknown error = %v want ErrBundleNotFound", err)
	}
	if _, err := m.BundleState("missing"); !errors.Is(err, impl.ErrBundleNotFound) {
		t.Fatalf("state unknown error = %v want ErrBundleNotFound", err)
	}
	if _, ok := m.BundleAt("bundle-1", 9); ok {
		t.Fatalf("BundleAt(9) reported present")
	}
}

func TestAppendEvidenceCreatesNewVersion(t *testing.T) {
	m := impl.NewModerationEvidenceBundle()
	mustBuild(t, m, "case-1", "bundle-1", sampleItems()[:2])
	mustSeal(t, m, "bundle-1")
	appended, err := m.AppendEvidence("bundle-1", []impl.EvidenceItem{{ItemID: "appeal-1", Kind: impl.KindAppeal, Content: "appeal body"}})
	if err != nil {
		t.Fatalf("AppendEvidence failed: %v", err)
	}
	if appended.Version != 2 || appended.BaseVersion != 1 || appended.State != impl.BundleStateSealed {
		t.Fatalf("appended = %+v want version 2 base 1 sealed", appended)
	}
	if len(appended.Items) != 3 || appended.Digest == "" {
		t.Fatalf("appended items/digest = %d/%q", len(appended.Items), appended.Digest)
	}
	if appended.Items[2].ItemID != "appeal-1" {
		t.Fatalf("appended items = %+v want appeal-1 last", appended.Items)
	}
	first, ok := m.BundleAt("bundle-1", 1)
	if !ok || len(first.Items) != 2 || first.Version != 1 {
		t.Fatalf("version 1 = %+v ok=%v want 2 items", first, ok)
	}
}

func TestAppendEvidenceRequiresSealedBundle(t *testing.T) {
	m := impl.NewModerationEvidenceBundle()
	mustBuild(t, m, "case-1", "bundle-1", sampleItems())
	if _, err := m.AppendEvidence("bundle-1", []impl.EvidenceItem{{ItemID: "appeal-1", Kind: impl.KindAppeal, Content: "body"}}); !errors.Is(err, impl.ErrBundleNotSealed) {
		t.Fatalf("append to building error = %v want ErrBundleNotSealed", err)
	}
	if _, err := m.AppendEvidence("missing", []impl.EvidenceItem{{ItemID: "appeal-1", Kind: impl.KindAppeal, Content: "body"}}); !errors.Is(err, impl.ErrBundleNotFound) {
		t.Fatalf("append to unknown error = %v want ErrBundleNotFound", err)
	}
}

func TestAppendEvidenceRejectsDuplicateItemID(t *testing.T) {
	m := impl.NewModerationEvidenceBundle()
	mustBuild(t, m, "case-1", "bundle-1", sampleItems()[:2])
	mustSeal(t, m, "bundle-1")
	if _, err := m.AppendEvidence("bundle-1", []impl.EvidenceItem{{ItemID: "report-1", Kind: impl.KindReport, Content: "again"}}); !errors.Is(err, impl.ErrDuplicateItem) {
		t.Fatalf("duplicate against prior version error = %v want ErrDuplicateItem", err)
	}
	if _, err := m.AppendEvidence("bundle-1", []impl.EvidenceItem{
		{ItemID: "appeal-1", Kind: impl.KindAppeal, Content: "one"},
		{ItemID: "appeal-1", Kind: impl.KindAppeal, Content: "two"},
	}); !errors.Is(err, impl.ErrDuplicateItem) {
		t.Fatalf("duplicate inside append error = %v want ErrDuplicateItem", err)
	}
	if _, err := m.AppendEvidence("bundle-1", []impl.EvidenceItem{{ItemID: "appeal-1", Kind: impl.KindAppeal, Content: "one"}}); err != nil {
		t.Fatalf("first append failed: %v", err)
	}
	if _, err := m.AppendEvidence("bundle-1", []impl.EvidenceItem{{ItemID: "appeal-1", Kind: impl.KindAppeal, Content: "again"}}); !errors.Is(err, impl.ErrDuplicateItem) {
		t.Fatalf("duplicate against appended version error = %v want ErrDuplicateItem", err)
	}
}

func TestAppendEvidenceKeepsOldVersionReadOnly(t *testing.T) {
	m := impl.NewModerationEvidenceBundle()
	mustBuild(t, m, "case-1", "bundle-1", sampleItems()[:2])
	mustSeal(t, m, "bundle-1")
	if _, err := m.AppendEvidence("bundle-1", []impl.EvidenceItem{{ItemID: "appeal-1", Kind: impl.KindAppeal, Content: "appeal body"}}); err != nil {
		t.Fatalf("AppendEvidence failed: %v", err)
	}
	first, ok := m.BundleAt("bundle-1", 1)
	if !ok || first.State != impl.BundleStateSealed || len(first.Items) != 2 {
		t.Fatalf("version 1 = %+v ok=%v want sealed with 2 items", first, ok)
	}
	if first.Items[0].ItemID != "report-1" || first.Items[1].ItemID != "snap-1" {
		t.Fatalf("version 1 items = %+v", first.Items)
	}
	current, err := m.BundleState("bundle-1")
	if err != nil || current.Version != 2 || len(current.Items) != 3 {
		t.Fatalf("current = %+v err=%v want version 2 with 3 items", current, err)
	}
}

func TestVerifyDigestAcceptsMatchingIndex(t *testing.T) {
	m := impl.NewModerationEvidenceBundle()
	mustBuild(t, m, "case-1", "bundle-1", sampleItems())
	sealed := mustSeal(t, m, "bundle-1")
	bundle, err := m.VerifyDigest("bundle-1", sealed.Digest)
	if err != nil {
		t.Fatalf("VerifyDigest failed: %v", err)
	}
	if bundle.State != impl.BundleStateSealed || bundle.Digest != sealed.Digest {
		t.Fatalf("verified bundle = %+v", bundle)
	}
	if _, err := m.VerifyDigest("bundle-1", sealed.Digest); err != nil {
		t.Fatalf("second VerifyDigest failed: %v", err)
	}
}

func TestVerifyDigestMismatchMarksAnomalous(t *testing.T) {
	m := impl.NewModerationEvidenceBundle()
	mustBuild(t, m, "case-1", "bundle-1", sampleItems())
	mustSeal(t, m, "bundle-1")
	if _, err := m.VerifyDigest("bundle-1", "0000000000000000"); !errors.Is(err, impl.ErrDigestMismatch) {
		t.Fatalf("mismatch error = %v want ErrDigestMismatch", err)
	}
	state, err := m.BundleState("bundle-1")
	if err != nil {
		t.Fatalf("BundleState failed: %v", err)
	}
	if state.State != impl.BundleStateAnomalous {
		t.Fatalf("state after mismatch = %q want anomalous", state.State)
	}
	if _, err := m.VerifyDigest("missing", "x"); !errors.Is(err, impl.ErrBundleNotFound) {
		t.Fatalf("verify unknown error = %v want ErrBundleNotFound", err)
	}
}

func TestMarkGapValidation(t *testing.T) {
	m := impl.NewModerationEvidenceBundle()
	mustBuild(t, m, "case-1", "bundle-1", sampleItems())
	if err := m.MarkGap("bundle-1", "report-1", "missing"); !errors.Is(err, impl.ErrBundleNotSealed) {
		t.Fatalf("gap before seal error = %v want ErrBundleNotSealed", err)
	}
	mustSeal(t, m, "bundle-1")
	if err := m.MarkGap("bundle-1", "unknown-1", "missing"); !errors.Is(err, impl.ErrItemNotFound) {
		t.Fatalf("unknown item error = %v want ErrItemNotFound", err)
	}
	if err := m.MarkGap("bundle-1", "report-1", "  "); !errors.Is(err, impl.ErrInvalidReason) {
		t.Fatalf("blank reason error = %v want ErrInvalidReason", err)
	}
	if err := m.MarkGap("bundle-1", "report-1", "report body missing"); err != nil {
		t.Fatalf("MarkGap failed: %v", err)
	}
	gaps := m.Gaps("bundle-1")
	if len(gaps) != 1 || gaps[0].ItemID != "report-1" || gaps[0].Version != 1 || gaps[0].Reason != "report body missing" {
		t.Fatalf("gaps = %+v", gaps)
	}
	if err := m.MarkGap("bundle-1", "report-1", "again"); !errors.Is(err, impl.ErrGapExists) {
		t.Fatalf("duplicate gap error = %v want ErrGapExists", err)
	}
	if err := m.MarkGap("missing", "report-1", "why"); !errors.Is(err, impl.ErrBundleNotFound) {
		t.Fatalf("gap unknown bundle error = %v want ErrBundleNotFound", err)
	}
}

func TestReviewWithGapsHighConfidence(t *testing.T) {
	m := impl.NewModerationEvidenceBundle()
	mustBuild(t, m, "case-1", "bundle-1", sampleItems())
	mustSeal(t, m, "bundle-1")
	result, err := m.ReviewWithGaps("bundle-1", "violation")
	if err != nil {
		t.Fatalf("ReviewWithGaps failed: %v", err)
	}
	if result.Conclusion != "violation" || result.Confidence != impl.ConfidenceHigh {
		t.Fatalf("result = %+v want violation/high", result)
	}
	if len(result.Gaps) != 0 {
		t.Fatalf("gaps = %+v want none", result.Gaps)
	}
	if result.CaseID != "case-1" || result.BundleID != "bundle-1" || result.Version != 1 {
		t.Fatalf("result identity = %+v", result)
	}
	reviews := m.Reviews("bundle-1")
	if len(reviews) != 1 || reviews[0].Conclusion != "violation" {
		t.Fatalf("reviews = %+v", reviews)
	}
	if _, err := m.ReviewWithGaps("bundle-1", ""); !errors.Is(err, impl.ErrInvalidConclusion) {
		t.Fatalf("blank conclusion error = %v want ErrInvalidConclusion", err)
	}
}

func TestReviewWithGapsDegradesConfidence(t *testing.T) {
	m := impl.NewModerationEvidenceBundle()
	mustBuild(t, m, "case-1", "bundle-1", sampleItems())
	mustSeal(t, m, "bundle-1")
	if err := m.MarkGap("bundle-1", "snap-1", "snapshot missing"); err != nil {
		t.Fatalf("MarkGap failed: %v", err)
	}
	result, err := m.ReviewWithGaps("bundle-1", "violation")
	if err != nil {
		t.Fatalf("ReviewWithGaps failed: %v", err)
	}
	if result.Conclusion != impl.ConclusionInconclusive {
		t.Fatalf("conclusion with gaps = %q want %q", result.Conclusion, impl.ConclusionInconclusive)
	}
	if result.Confidence != impl.ConfidenceLow {
		t.Fatalf("confidence = %q want low", result.Confidence)
	}
	if len(result.Gaps) != 1 || result.Gaps[0].ItemID != "snap-1" {
		t.Fatalf("gaps = %+v want snap-1", result.Gaps)
	}
	if reviews := m.Reviews("bundle-1"); len(reviews) != 1 || reviews[0].Confidence != impl.ConfidenceLow {
		t.Fatalf("reviews = %+v", reviews)
	}
}

func TestBundlesListsSealedVersionsAscending(t *testing.T) {
	m := impl.NewModerationEvidenceBundle()
	mustBuild(t, m, "case-1", "bundle-1", sampleItems())
	mustSeal(t, m, "bundle-1")
	if _, err := m.AppendEvidence("bundle-1", []impl.EvidenceItem{{ItemID: "appeal-1", Kind: impl.KindAppeal, Content: "one"}}); err != nil {
		t.Fatalf("first append failed: %v", err)
	}
	if _, err := m.AppendEvidence("bundle-1", []impl.EvidenceItem{{ItemID: "appeal-2", Kind: impl.KindAppeal, Content: "two"}}); err != nil {
		t.Fatalf("second append failed: %v", err)
	}
	versions := m.Bundles("case-1")
	if len(versions) != 3 {
		t.Fatalf("versions = %d want 3: %+v", len(versions), versions)
	}
	for i, want := range []int{1, 2, 3} {
		if versions[i].Version != want {
			t.Fatalf("version %d = %d want %d", i, versions[i].Version, want)
		}
		if versions[i].BundleID != "bundle-1" || versions[i].CaseID != "case-1" {
			t.Fatalf("version %d identity = %+v", i, versions[i])
		}
	}
	if got := m.Bundles("case-9"); len(got) != 0 {
		t.Fatalf("unknown case bundles = %+v want empty", got)
	}
}

func TestSnapshotRestorePreservesChain(t *testing.T) {
	m := impl.NewModerationEvidenceBundle()
	mustBuild(t, m, "case-1", "bundle-1", sampleItems())
	mustSeal(t, m, "bundle-1")
	if _, err := m.AppendEvidence("bundle-1", []impl.EvidenceItem{{ItemID: "appeal-1", Kind: impl.KindAppeal, Content: "appeal body"}}); err != nil {
		t.Fatalf("AppendEvidence failed: %v", err)
	}
	if err := m.MarkGap("bundle-1", "appeal-1", "appeal unsigned"); err != nil {
		t.Fatalf("MarkGap failed: %v", err)
	}
	if _, err := m.ReviewWithGaps("bundle-1", "violation"); err != nil {
		t.Fatalf("ReviewWithGaps failed: %v", err)
	}
	snapshot, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	found := false
	for i := range snapshot.Bundles {
		if snapshot.Bundles[i].Version == 1 {
			snapshot.Bundles[i].Items[0].Content = "tampered"
			found = true
		}
	}
	if !found {
		t.Fatalf("snapshot missing version 1: %+v", snapshot.Bundles)
	}
	first, ok := m.BundleAt("bundle-1", 1)
	if !ok || first.Items[0].Content != "report body" {
		t.Fatalf("snapshot aliases store: %+v ok=%v", first, ok)
	}
	snapshot, err = m.Snapshot()
	if err != nil {
		t.Fatalf("second Snapshot failed: %v", err)
	}
	restored := impl.NewModerationEvidenceBundle()
	if err := restored.Restore(snapshot); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	current, err := restored.BundleState("bundle-1")
	if err != nil {
		t.Fatalf("BundleState after restore failed: %v", err)
	}
	if current.Version != 2 || len(current.Items) != 4 || current.Digest == "" || current.BaseVersion != 1 {
		t.Fatalf("current after restore = %+v want version 2 base 1 with 4 items", current)
	}
	old, ok := restored.BundleAt("bundle-1", 1)
	if !ok || len(old.Items) != 3 || old.State != impl.BundleStateSealed {
		t.Fatalf("version 1 after restore = %+v ok=%v", old, ok)
	}
	gaps := restored.Gaps("bundle-1")
	if len(gaps) != 1 || gaps[0].ItemID != "appeal-1" || gaps[0].Version != 2 {
		t.Fatalf("gaps after restore = %+v", gaps)
	}
	reviews := restored.Reviews("bundle-1")
	if len(reviews) != 1 || reviews[0].Confidence != impl.ConfidenceLow || reviews[0].Conclusion != impl.ConclusionInconclusive {
		t.Fatalf("reviews after restore = %+v", reviews)
	}
}
