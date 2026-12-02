package task

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func mustSelfCheckRing(t *testing.T, length int) *SurveyAnonymitySaltRing {
	t.Helper()
	ring, err := NewSaltRing(RingOptions{BucketHexLen: length})
	if err != nil {
		t.Fatalf("NewSaltRing(%d) failed: %v", length, err)
	}
	return ring
}

func mustSelfCheckPublish(t *testing.T, ring *SurveyAnonymitySaltRing, version string) SaltVersion {
	t.Helper()
	state, err := ring.PublishVersion(version)
	if err != nil {
		t.Fatalf("PublishVersion(%q) failed: %v", version, err)
	}
	return state
}

func mustSelfCheckSubmit(t *testing.T, ring *SurveyAnonymitySaltRing, version, respondent string, answers map[string]string) Submission {
	t.Helper()
	submission, err := ring.SubmitAnonymous(version, respondent, answers)
	if err != nil {
		t.Fatalf("SubmitAnonymous(%q) failed: %v", respondent, err)
	}
	return submission
}

func TestSelfCheckBucketLengthBoundaries(t *testing.T) {
	for _, length := range []int{8, 32} {
		ring := mustSelfCheckRing(t, length)
		mustSelfCheckPublish(t, ring, "v")
		bucket, err := ring.DeriveBucket("v", "respondent")
		if err != nil {
			t.Fatalf("DeriveBucket at length %d: %v", length, err)
		}
		suffix := strings.TrimPrefix(bucket, "v/")
		if len(suffix) != length {
			t.Fatalf("suffix length = %d, want %d (bucket %q)", len(suffix), length, bucket)
		}
		if _, err := hex.DecodeString(suffix); err != nil {
			t.Fatalf("suffix %q is not hex: %v", suffix, err)
		}
	}
	for _, length := range []int{0, 7, 33, -1} {
		if _, err := NewSaltRing(RingOptions{BucketHexLen: length}); !errors.Is(err, ErrInvalidRingOptions) {
			t.Fatalf("BucketHexLen=%d error = %v, want ErrInvalidRingOptions", length, err)
		}
	}
}

func TestSelfCheckCollisionRegistry(t *testing.T) {
	ring := mustSelfCheckRing(t, 16)

	if _, err := ring.RegisterCollision("missing", "v1/0123456789abcdef", "note"); !errors.Is(err, ErrUnknownVersion) {
		t.Fatalf("register on unknown version error = %v, want ErrUnknownVersion", err)
	}
	mustSelfCheckPublish(t, ring, "v1")
	if _, err := ring.RegisterCollision("v1", "v1/0123456789abcdef", ""); !errors.Is(err, ErrInvalidCollision) {
		t.Fatalf("empty note error = %v, want ErrInvalidCollision", err)
	}
	if _, err := ring.RegisterCollision("v1", "", "note"); !errors.Is(err, ErrInvalidCollision) {
		t.Fatalf("empty bucket error = %v, want ErrInvalidCollision", err)
	}

	first, err := ring.RegisterCollision("v1", "v1/0123456789abcdef", "two respondents truncated to one bucket")
	if err != nil {
		t.Fatalf("RegisterCollision first failed: %v", err)
	}
	if first.ID == "" || first.Seq != 1 || first.Version != "v1" || first.Bucket != "v1/0123456789abcdef" || first.Note == "" {
		t.Fatalf("unexpected collision record: %+v", first)
	}
	second, err := ring.RegisterCollision("v1", "v1/fedcba9876543210", "second false duplicate")
	if err != nil {
		t.Fatalf("RegisterCollision second failed: %v", err)
	}

	collisions, err := ring.Collisions("v1")
	if err != nil {
		t.Fatalf("Collisions failed: %v", err)
	}
	if len(collisions) != 2 || collisions[0].ID != first.ID || collisions[1].ID != second.ID || collisions[1].Seq != 2 {
		t.Fatalf("collisions = %+v", collisions)
	}

	collisions[0].Note = "mutated through returned slice"
	again, err := ring.Collisions("v1")
	if err != nil {
		t.Fatalf("second Collisions failed: %v", err)
	}
	if again[0].Note != first.Note {
		t.Fatalf("stored collision note mutated via exported slice: %q", again[0].Note)
	}
	if _, err := ring.Collisions("missing"); !errors.Is(err, ErrUnknownVersion) {
		t.Fatalf("Collisions unknown version error = %v, want ErrUnknownVersion", err)
	}
	if count, err := ring.SubmissionCount("v1"); err != nil || count != 0 {
		t.Fatalf("SubmissionCount after collisions = %d, %v, want 0", count, err)
	}
}

func TestSelfCheckExplainAndRotationPolicy(t *testing.T) {
	ring := mustSelfCheckRing(t, 16)
	mustSelfCheckPublish(t, ring, "v1")
	submission := mustSelfCheckSubmit(t, ring, "v1", "respondent-x", map[string]string{"q1": "yes"})

	explanation, err := ring.ExplainBucket("v1", "respondent-x")
	if err != nil {
		t.Fatalf("ExplainBucket failed: %v", err)
	}
	if explanation.Bucket != submission.Bucket || explanation.Version != "v1" ||
		explanation.Generation != 1 || explanation.SaltState != SaltActive {
		t.Fatalf("explanation %+v does not match submission %+v", explanation, submission)
	}
	if _, err := ring.ExplainBucket("v1", ""); !errors.Is(err, ErrEmptyRespondent) {
		t.Fatalf("ExplainBucket empty respondent error = %v", err)
	}

	rotated, err := ring.RotateSalt("v1")
	if err != nil {
		t.Fatalf("RotateSalt failed: %v", err)
	}
	if rotated.Generation != 2 || rotated.Rotations != 1 || rotated.State != SaltActive {
		t.Fatalf("rotated state = %+v, want generation 2 rotations 1 active", rotated)
	}

	afterRotation, err := ring.ExplainBucket("v1", "respondent-x")
	if err != nil {
		t.Fatalf("post-rotation ExplainBucket failed: %v", err)
	}
	if afterRotation.Generation != 2 || afterRotation.SaltState != SaltActive ||
		afterRotation.Bucket == submission.Bucket {
		t.Fatalf("post-rotation explanation %+v must use a new generation bucket", afterRotation)
	}

	rows, err := ring.ExportAnonymized("v1")
	if err != nil {
		t.Fatalf("ExportAnonymized after rotation failed: %v", err)
	}
	if len(rows) != 1 || rows[0].Bucket != submission.Bucket || rows[0].Seq != 1 {
		t.Fatalf("stored row changed after rotation: %+v", rows)
	}

	secondRotation, err := ring.RotateSalt("v1")
	if err != nil {
		t.Fatalf("second RotateSalt failed: %v", err)
	}
	if secondRotation.Generation != 3 || secondRotation.Rotations != 2 {
		t.Fatalf("second rotation = %+v, want generation 3 rotations 2", secondRotation)
	}
	rowsAfterSecond, err := ring.ExportAnonymized("v1")
	if err != nil {
		t.Fatalf("ExportAnonymized after second rotation failed: %v", err)
	}
	if !reflect.DeepEqual(rows, rowsAfterSecond) {
		t.Fatalf("export changed across repeated rotations:\nbefore=%+v\nafter=%+v", rows, rowsAfterSecond)
	}
	if versions := ring.ListSaltVersions(); len(versions) != 1 || versions[0].Generation != 3 || versions[0].Rotations != 2 {
		t.Fatalf("ListSaltVersions after rotations = %+v", versions)
	}
}

func TestSelfCheckDuplicateKeepsOriginalRecord(t *testing.T) {
	ring := mustSelfCheckRing(t, 16)
	mustSelfCheckPublish(t, ring, "v1")
	first := mustSelfCheckSubmit(t, ring, "v1", "respondent-r1", map[string]string{"q1": "yes"})

	duplicate, err := ring.SubmitAnonymous("v1", "respondent-r1", map[string]string{"q1": "overwritten"})
	if !errors.Is(err, ErrDuplicateBucket) {
		t.Fatalf("duplicate error = %v, want ErrDuplicateBucket", err)
	}
	if duplicate.ID != first.ID || duplicate.Seq != first.Seq || duplicate.Bucket != first.Bucket {
		t.Fatalf("duplicate returned record %+v does not identify original %+v", duplicate, first)
	}
	if duplicate.Answers["q1"] != "yes" {
		t.Fatalf("duplicate return carried replacement answers: %+v", duplicate.Answers)
	}
	rows, err := ring.ExportAnonymized("v1")
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].Answers["q1"] != "yes" {
		t.Fatalf("stored answers were overwritten by duplicate: %+v", rows[0].Answers)
	}
	count, _ := ring.SubmissionCount("v1")
	if count != 1 {
		t.Fatalf("count = %d, want 1", count)
	}
}

func TestSelfCheckExportContainsNoIdentityAndOnlyFourFields(t *testing.T) {
	ring := mustSelfCheckRing(t, 16)
	mustSelfCheckPublish(t, ring, "audit-v1")
	secretReferences := []string{"13800001111", "zhang-san-010-chaoyang", "phone-tail-4421"}
	for index, reference := range secretReferences {
		answers := map[string]string{"channel": "web", "q1": "yes", "index": fmt.Sprint(index)}
		if _, err := ring.SubmitAnonymous("audit-v1", reference, answers); err != nil {
			t.Fatalf("submit %d failed: %v", index, err)
		}
	}

	rows, err := ring.ExportAnonymized("audit-v1")
	if err != nil {
		t.Fatalf("ExportAnonymized failed: %v", err)
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatalf("marshal export: %v", err)
	}
	for _, reference := range secretReferences {
		if strings.Contains(string(raw), reference) {
			t.Fatalf("export JSON still contains respondent reference %q", reference)
		}
	}

	var genericRows []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &genericRows); err != nil {
		t.Fatalf("unmarshal export: %v", err)
	}
	if len(genericRows) != 3 {
		t.Fatalf("row count = %d, want 3", len(genericRows))
	}
	for index, row := range genericRows {
		if len(row) != 4 {
			t.Fatalf("row %d has %d top-level fields: %s", index, len(row), raw)
		}
		for _, key := range []string{"Seq", "Version", "Bucket", "Answers"} {
			if _, ok := row[key]; !ok {
				t.Fatalf("row %d missing export field %q", index, key)
			}
		}
	}

	buffer := []byte("13800001111")
	if err := ring.PurgeIdentity(buffer); err != nil {
		t.Fatalf("PurgeIdentity failed: %v", err)
	}
	for index, byteValue := range buffer {
		if byteValue != 0 {
			t.Fatalf("purged byte %d = %d", index, byteValue)
		}
	}
	if err := ring.PurgeIdentity([]byte{}); !errors.Is(err, ErrEmptyIdentityBuffer) {
		t.Fatalf("empty non-nil buffer error = %v, want ErrEmptyIdentityBuffer", err)
	}
}

func TestSelfCheckMixedConcurrentSubmitAndCollisionSerial(t *testing.T) {
	ring := mustSelfCheckRing(t, 16)
	mustSelfCheckPublish(t, ring, "v1")

	const distinctRespondents = 32
	var wg sync.WaitGroup
	for i := 0; i < distinctRespondents; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			reference := fmt.Sprintf("concurrent-respondent-%02d", index)
			if _, err := ring.SubmitAnonymous("v1", reference, map[string]string{"q1": "yes"}); err != nil {
				t.Errorf("distinct submit %d failed: %v", index, err)
			}
		}(i)
	}
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			if _, err := ring.RegisterCollision("v1", fmt.Sprintf("v1/collision-%02d", index), "concurrent audit note"); err != nil {
				t.Errorf("collision %d failed: %v", index, err)
			}
		}(i)
	}
	wg.Wait()

	count, err := ring.SubmissionCount("v1")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := ring.ExportAnonymized("v1")
	if err != nil {
		t.Fatal(err)
	}
	if count != distinctRespondents || len(rows) != distinctRespondents {
		t.Fatalf("count=%d export=%d want %d", count, len(rows), distinctRespondents)
	}
	collisions, err := ring.Collisions("v1")
	if err != nil {
		t.Fatal(err)
	}
	if len(collisions) != 16 {
		t.Fatalf("collisions = %d, want 16", len(collisions))
	}

	const sameRefWorkers = 12
	var sameWG sync.WaitGroup
	results := make(chan error, sameRefWorkers)
	for i := 0; i < sameRefWorkers; i++ {
		sameWG.Add(1)
		go func() {
			defer sameWG.Done()
			_, err := ring.SubmitAnonymous("v1", "same-concurrent-reference", map[string]string{"q1": "yes"})
			results <- err
		}()
	}
	sameWG.Wait()
	close(results)
	accepted, duplicates := 0, 0
	for err := range results {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, ErrDuplicateBucket):
			duplicates++
		default:
			t.Fatalf("unexpected same-reference error: %v", err)
		}
	}
	if accepted != 1 || duplicates != sameRefWorkers-1 {
		t.Fatalf("same-ref accepted=%d duplicates=%d", accepted, duplicates)
	}
	count, _ = ring.SubmissionCount("v1")
	rows, _ = ring.ExportAnonymized("v1")
	if count != len(rows) || count != distinctRespondents+1 {
		t.Fatalf("final count=%d export=%d want %d", count, len(rows), distinctRespondents+1)
	}
}
