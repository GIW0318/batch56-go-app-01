package task

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-survey-06"
)

func standardRing(t *testing.T) *impl.SurveyAnonymitySaltRing {
	t.Helper()
	ring, err := impl.NewSaltRing(impl.RingOptions{BucketHexLen: 16})
	if err != nil {
		t.Fatalf("NewSaltRing failed: %v", err)
	}
	return ring
}

func mustPublish(t *testing.T, ring *impl.SurveyAnonymitySaltRing, version string) impl.SaltVersion {
	t.Helper()
	salt, err := ring.PublishVersion(version)
	if err != nil {
		t.Fatalf("PublishVersion(%q) failed: %v", version, err)
	}
	return salt
}

func mustSubmit(t *testing.T, ring *impl.SurveyAnonymitySaltRing, version, respondent string) impl.Submission {
	t.Helper()
	sub, err := ring.SubmitAnonymous(version, respondent, map[string]string{"q1": "yes", "q2": "3"})
	if err != nil {
		t.Fatalf("SubmitAnonymous(%q, %q) failed: %v", version, respondent, err)
	}
	return sub
}

func TestNewSaltRingRejectsInvalidOptions(t *testing.T) {
	if _, err := impl.NewSaltRing(impl.RingOptions{BucketHexLen: 2}); !errors.Is(err, impl.ErrInvalidRingOptions) {
		t.Fatalf("short bucket length error = %v, want ErrInvalidRingOptions", err)
	}
	ring, err := impl.NewSaltRing(impl.RingOptions{BucketHexLen: 16})
	if err != nil || ring == nil {
		t.Fatalf("valid options returned ring=%v err=%v", ring, err)
	}
}

func TestPublishVersionRejectsEmptyAndDuplicate(t *testing.T) {
	ring := standardRing(t)
	if _, err := ring.PublishVersion(""); !errors.Is(err, impl.ErrEmptyVersion) {
		t.Fatalf("empty version error = %v, want ErrEmptyVersion", err)
	}
	mustPublish(t, ring, "v1")
	if _, err := ring.PublishVersion("v1"); !errors.Is(err, impl.ErrVersionExists) {
		t.Fatalf("duplicate version error = %v, want ErrVersionExists", err)
	}
}

func TestDeriveBucketStableWithinVersion(t *testing.T) {
	ring := standardRing(t)
	mustPublish(t, ring, "v1")
	first, err := ring.DeriveBucket("v1", "respondent-7")
	if err != nil {
		t.Fatalf("DeriveBucket failed: %v", err)
	}
	second, err := ring.DeriveBucket("v1", "respondent-7")
	if err != nil {
		t.Fatalf("second DeriveBucket failed: %v", err)
	}
	if first != second {
		t.Fatalf("bucket drifted within one version: %q != %q", first, second)
	}
	if !strings.HasPrefix(first, "v1/") {
		t.Fatalf("bucket %q does not carry its version tag", first)
	}
	if len(first) != len("v1/")+16 {
		t.Fatalf("bucket %q length = %d, want %d", first, len(first), len("v1/")+16)
	}
}

func TestDeriveBucketRejectsUnknownVersion(t *testing.T) {
	ring := standardRing(t)
	if _, err := ring.DeriveBucket("v-missing", "respondent-7"); !errors.Is(err, impl.ErrUnknownVersion) {
		t.Fatalf("unknown version error = %v, want ErrUnknownVersion", err)
	}
}

func TestSubmitAnonymousStoresOnlyBucket(t *testing.T) {
	ring := standardRing(t)
	mustPublish(t, ring, "v1")
	sub := mustSubmit(t, ring, "v1", "13800001111")
	want, err := ring.DeriveBucket("v1", "13800001111")
	if err != nil {
		t.Fatalf("DeriveBucket failed: %v", err)
	}
	if sub.Bucket != want || sub.Version != "v1" || sub.Seq != 1 {
		t.Fatalf("submission = %+v, want bucket %q version v1 seq 1", sub, want)
	}
	if sub.Answers["q1"] != "yes" || sub.Answers["q2"] != "3" {
		t.Fatalf("submission answers = %+v, want q1=yes q2=3", sub.Answers)
	}
	if strings.Contains(fmt.Sprintf("%+v", sub), "13800001111") {
		t.Fatalf("accepted submission still serializes the respondent text: %+v", sub)
	}
	count, err := ring.SubmissionCount("v1")
	if err != nil || count != 1 {
		t.Fatalf("SubmissionCount = %d, %v, want 1, nil", count, err)
	}
}

func TestSubmitAnonymousRejectsEmptyInputAndPurgesBuffer(t *testing.T) {
	ring := standardRing(t)
	mustPublish(t, ring, "v1")
	if _, err := ring.SubmitAnonymous("v1", "", map[string]string{"q1": "yes"}); !errors.Is(err, impl.ErrEmptyRespondent) {
		t.Fatalf("empty respondent error = %v, want ErrEmptyRespondent", err)
	}
	if _, err := ring.SubmitAnonymous("v1", "respondent-7", map[string]string{}); !errors.Is(err, impl.ErrEmptyAnswers) {
		t.Fatalf("empty answers error = %v, want ErrEmptyAnswers", err)
	}
	buf := []byte("13800001111")
	if err := ring.PurgeIdentity(buf); err != nil {
		t.Fatalf("PurgeIdentity failed: %v", err)
	}
	for i, b := range buf {
		if b != 0 {
			t.Fatalf("identity buffer byte %d = %d, want zeroed", i, b)
		}
	}
	if err := ring.PurgeIdentity(nil); !errors.Is(err, impl.ErrEmptyIdentityBuffer) {
		t.Fatalf("nil buffer error = %v, want ErrEmptyIdentityBuffer", err)
	}
}

func TestDuplicateSubmissionRejected(t *testing.T) {
	ring := standardRing(t)
	mustPublish(t, ring, "v1")
	first := mustSubmit(t, ring, "v1", "respondent-7")
	second, err := ring.SubmitAnonymous("v1", "respondent-7", map[string]string{"q1": "no"})
	if !errors.Is(err, impl.ErrDuplicateBucket) {
		t.Fatalf("duplicate submission error = %v, want ErrDuplicateBucket", err)
	}
	if second.ID != first.ID {
		t.Fatalf("duplicate submission id = %q, want original %q", second.ID, first.ID)
	}
	count, err := ring.SubmissionCount("v1")
	if err != nil || count != 1 {
		t.Fatalf("SubmissionCount after duplicate = %d, %v, want 1, nil", count, err)
	}
}

func TestDistinctRespondentsGetDistinctBuckets(t *testing.T) {
	ring := standardRing(t)
	mustPublish(t, ring, "v1")
	first := mustSubmit(t, ring, "v1", "respondent-a")
	second := mustSubmit(t, ring, "v1", "respondent-b")
	if first.Bucket == second.Bucket {
		t.Fatalf("two respondents share bucket %q", first.Bucket)
	}
	rows, err := ring.ExportAnonymized("v1")
	if err != nil {
		t.Fatalf("ExportAnonymized failed: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("export row count = %d, want 2", len(rows))
	}
}

func TestCrossVersionBucketsNotComparable(t *testing.T) {
	ring := standardRing(t)
	mustPublish(t, ring, "v1")
	mustPublish(t, ring, "v2")
	oldBucket, err := ring.DeriveBucket("v1", "respondent-7")
	if err != nil {
		t.Fatalf("DeriveBucket v1 failed: %v", err)
	}
	newBucket, err := ring.DeriveBucket("v2", "respondent-7")
	if err != nil {
		t.Fatalf("DeriveBucket v2 failed: %v", err)
	}
	if oldBucket == newBucket {
		t.Fatalf("same respondent got comparable buckets %q across versions", oldBucket)
	}
	mustSubmit(t, ring, "v1", "respondent-7")
	duplicateNew, err := ring.CheckDuplicate("v2", "respondent-7")
	if err != nil {
		t.Fatalf("CheckDuplicate v2 failed: %v", err)
	}
	if duplicateNew {
		t.Fatalf("submission in v1 was reused as a duplicate in v2")
	}
	duplicateOld, err := ring.CheckDuplicate("v1", "respondent-7")
	if err != nil {
		t.Fatalf("CheckDuplicate v1 failed: %v", err)
	}
	if !duplicateOld {
		t.Fatalf("CheckDuplicate v1 = false after a stored submission")
	}
}

func TestCheckDuplicateRejectsInvalidInput(t *testing.T) {
	ring := standardRing(t)
	if _, err := ring.CheckDuplicate("v-missing", "respondent-7"); !errors.Is(err, impl.ErrUnknownVersion) {
		t.Fatalf("unknown version error = %v, want ErrUnknownVersion", err)
	}
	mustPublish(t, ring, "v1")
	if _, err := ring.CheckDuplicate("v1", ""); !errors.Is(err, impl.ErrEmptyRespondent) {
		t.Fatalf("empty respondent error = %v, want ErrEmptyRespondent", err)
	}
}

func TestExportAnonymizedOrdersRows(t *testing.T) {
	ring := standardRing(t)
	mustPublish(t, ring, "v1")
	respondents := []string{"respondent-a", "respondent-b", "respondent-c"}
	for _, respondent := range respondents {
		mustSubmit(t, ring, "v1", respondent)
	}
	rows, err := ring.ExportAnonymized("v1")
	if err != nil {
		t.Fatalf("ExportAnonymized failed: %v", err)
	}
	if len(rows) != len(respondents) {
		t.Fatalf("export row count = %d, want %d", len(rows), len(respondents))
	}
	for i, respondent := range respondents {
		want, err := ring.DeriveBucket("v1", respondent)
		if err != nil {
			t.Fatalf("DeriveBucket(%q) failed: %v", respondent, err)
		}
		if rows[i].Seq != int64(i+1) {
			t.Fatalf("row %d seq = %d, want %d", i, rows[i].Seq, i+1)
		}
		if rows[i].Bucket != want {
			t.Fatalf("row %d bucket = %q, want %q", i, rows[i].Bucket, want)
		}
		if rows[i].Answers["q1"] != "yes" {
			t.Fatalf("row %d answers = %+v, want q1=yes", i, rows[i].Answers)
		}
	}
}

func TestExportReturnsIndependentCopy(t *testing.T) {
	ring := standardRing(t)
	mustPublish(t, ring, "v1")
	mustSubmit(t, ring, "v1", "respondent-a")
	rows, err := ring.ExportAnonymized("v1")
	if err != nil {
		t.Fatalf("ExportAnonymized failed: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("export row count = %d, want 1", len(rows))
	}
	rows[0].Answers["q1"] = "tampered"
	again, err := ring.ExportAnonymized("v1")
	if err != nil {
		t.Fatalf("second ExportAnonymized failed: %v", err)
	}
	if again[0].Answers["q1"] != "yes" {
		t.Fatalf("stored answers changed through the exported copy: %+v", again[0].Answers)
	}
	if _, err := ring.ExportAnonymized("v-missing"); !errors.Is(err, impl.ErrUnknownVersion) {
		t.Fatalf("unknown version export error = %v, want ErrUnknownVersion", err)
	}
}

func TestRotateSaltKeepsStoredRows(t *testing.T) {
	ring := standardRing(t)
	mustPublish(t, ring, "v1")
	mustSubmit(t, ring, "v1", "respondent-a")
	mustSubmit(t, ring, "v1", "respondent-b")
	before, err := ring.ExportAnonymized("v1")
	if err != nil {
		t.Fatalf("ExportAnonymized before rotation failed: %v", err)
	}
	rotated, err := ring.RotateSalt("v1")
	if err != nil {
		t.Fatalf("RotateSalt failed: %v", err)
	}
	if rotated.Generation != 2 || rotated.Rotations != 1 {
		t.Fatalf("rotated salt = %+v, want generation 2 rotations 1", rotated)
	}
	after, err := ring.ExportAnonymized("v1")
	if err != nil {
		t.Fatalf("ExportAnonymized after rotation failed: %v", err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("stored rows changed after rotation: before %+v after %+v", before, after)
	}
	count, err := ring.SubmissionCount("v1")
	if err != nil || count != 2 {
		t.Fatalf("SubmissionCount after rotation = %d, %v, want 2, nil", count, err)
	}
}

func TestListSaltVersionsTracksStates(t *testing.T) {
	ring := standardRing(t)
	mustPublish(t, ring, "v1")
	mustPublish(t, ring, "v2")
	versions := ring.ListSaltVersions()
	if len(versions) != 2 {
		t.Fatalf("salt version count = %d, want 2", len(versions))
	}
	if versions[0].Version != "v1" || versions[1].Version != "v2" {
		t.Fatalf("publish order = %q, %q, want v1, v2", versions[0].Version, versions[1].Version)
	}
	for _, version := range versions {
		if version.State != impl.SaltActive || version.Generation != 1 {
			t.Fatalf("version %q = %+v, want active generation 1", version.Version, version)
		}
	}
	if _, err := ring.PublishVersion("v3"); err != nil {
		t.Fatalf("PublishVersion v3 failed: %v", err)
	}
	versions = ring.ListSaltVersions()
	if len(versions) != 3 || versions[2].Version != "v3" {
		t.Fatalf("salt versions after third publish = %+v, want v3 appended", versions)
	}
	if _, err := ring.RotateSalt("v-missing"); !errors.Is(err, impl.ErrUnknownVersion) {
		t.Fatalf("rotate unknown version error = %v, want ErrUnknownVersion", err)
	}
}

func TestConcurrentDuplicateSubmitStoresOnce(t *testing.T) {
	ring := standardRing(t)
	mustPublish(t, ring, "v1")
	const workers = 8
	var wg sync.WaitGroup
	results := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := ring.SubmitAnonymous("v1", "respondent-7", map[string]string{"q1": "yes"})
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	accepted := 0
	duplicates := 0
	for err := range results {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, impl.ErrDuplicateBucket):
			duplicates++
		default:
			t.Fatalf("unexpected concurrent submit error: %v", err)
		}
	}
	if accepted != 1 || duplicates != workers-1 {
		t.Fatalf("accepted=%d duplicates=%d, want 1 and %d", accepted, duplicates, workers-1)
	}
	count, err := ring.SubmissionCount("v1")
	if err != nil || count != 1 {
		t.Fatalf("SubmissionCount = %d, %v, want 1, nil", count, err)
	}
}
