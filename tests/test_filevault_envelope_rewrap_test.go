package task

import (
	"bytes"
	"errors"
	"testing"

	impl "gsb/batch56-go-app-filevault-07"
)

func mustWrap(t *testing.T, v *impl.FilevaultEnvelopeRewrap, objectID string, key []byte) impl.Envelope {
	t.Helper()
	env, err := v.WrapKey(objectID, key)
	if err != nil {
		t.Fatalf("WrapKey(%s): %v", objectID, err)
	}
	if env.ObjectID != objectID {
		t.Fatalf("WrapKey(%s) returned object %q", objectID, env.ObjectID)
	}
	return env
}

func mustRotate(t *testing.T, v *impl.FilevaultEnvelopeRewrap, version int) {
	t.Helper()
	if err := v.RotateMaster(version); err != nil {
		t.Fatalf("RotateMaster(%d): %v", version, err)
	}
}

func TestNewVaultStartsOnMasterOne(t *testing.T) {
	v := impl.NewFilevaultEnvelopeRewrap()
	if got := v.CurrentMaster(); got != 1 {
		t.Fatalf("CurrentMaster() = %d, want 1", got)
	}
	env := mustWrap(t, v, "obj-1", []byte("data-key-1"))
	if env.MasterVersion != 1 {
		t.Fatalf("fresh envelope master version = %d, want 1", env.MasterVersion)
	}
	if len(env.WrappedKey) == 0 {
		t.Fatalf("fresh envelope has no wrapped key material")
	}
}

func TestWrapRejectsInvalidInput(t *testing.T) {
	v := impl.NewFilevaultEnvelopeRewrap()
	if _, err := v.WrapKey("", []byte("key")); !errors.Is(err, impl.ErrEmptyObjectID) {
		t.Fatalf("empty object id error = %v, want ErrEmptyObjectID", err)
	}
	if _, err := v.WrapKey("obj-1", nil); !errors.Is(err, impl.ErrEmptyDataKey) {
		t.Fatalf("empty data key error = %v, want ErrEmptyDataKey", err)
	}
	mustWrap(t, v, "obj-1", []byte("key"))
	if _, err := v.WrapKey("obj-1", []byte("other")); !errors.Is(err, impl.ErrObjectExists) {
		t.Fatalf("duplicate object error = %v, want ErrObjectExists", err)
	}
}

func TestUnwrapReturnsOriginalKey(t *testing.T) {
	v := impl.NewFilevaultEnvelopeRewrap()
	key := []byte{0x01, 0x02, 0x03, 0x04, 0x05}
	env := mustWrap(t, v, "obj-1", key)
	got, err := v.Unwrap(env)
	if err != nil {
		t.Fatalf("Unwrap: %v", err)
	}
	if !bytes.Equal(got, key) {
		t.Fatalf("Unwrap returned %v, want %v", got, key)
	}
}

func TestUnwrapUnknownMasterVersion(t *testing.T) {
	v := impl.NewFilevaultEnvelopeRewrap()
	env := mustWrap(t, v, "obj-1", []byte("key"))
	env.MasterVersion = 99
	if _, err := v.Unwrap(env); !errors.Is(err, impl.ErrMasterNotFound) {
		t.Fatalf("Unwrap(unknown master) error = %v, want ErrMasterNotFound", err)
	}
}

func TestRotationKeepsOldObjectsReadable(t *testing.T) {
	v := impl.NewFilevaultEnvelopeRewrap()
	oldEnv := mustWrap(t, v, "obj-old", []byte("old-key"))
	mustRotate(t, v, 2)
	newEnv := mustWrap(t, v, "obj-new", []byte("new-key"))
	if newEnv.MasterVersion != 2 {
		t.Fatalf("new write master version = %d, want 2", newEnv.MasterVersion)
	}
	got, err := v.Unwrap(oldEnv)
	if err != nil {
		t.Fatalf("Unwrap old envelope after rotation: %v", err)
	}
	if !bytes.Equal(got, []byte("old-key")) {
		t.Fatalf("old envelope opened to %v", got)
	}
	if got := v.CountWrapped(1); got != 1 {
		t.Fatalf("CountWrapped(1) = %d, want 1", got)
	}
	if got := v.CountWrapped(2); got != 1 {
		t.Fatalf("CountWrapped(2) = %d, want 1", got)
	}
}

func TestRotateRejectsNonIncreasingVersion(t *testing.T) {
	v := impl.NewFilevaultEnvelopeRewrap()
	if err := v.RotateMaster(1); !errors.Is(err, impl.ErrInvalidMasterVersion) {
		t.Fatalf("RotateMaster(1) error = %v, want ErrInvalidMasterVersion", err)
	}
	if err := v.RotateMaster(0); !errors.Is(err, impl.ErrInvalidMasterVersion) {
		t.Fatalf("RotateMaster(0) error = %v, want ErrInvalidMasterVersion", err)
	}
}

func TestRetireRejectedWhileObjectsWrapped(t *testing.T) {
	v := impl.NewFilevaultEnvelopeRewrap()
	mustWrap(t, v, "obj-1", []byte("key"))
	mustRotate(t, v, 2)
	if err := v.RetireMaster(1); !errors.Is(err, impl.ErrMasterInUse) {
		t.Fatalf("RetireMaster(1) with wrapped objects error = %v, want ErrMasterInUse", err)
	}
	if got := v.CountWrapped(1); got != 1 {
		t.Fatalf("CountWrapped(1) after rejected retire = %d, want 1", got)
	}
	if got := v.CurrentMaster(); got != 2 {
		t.Fatalf("CurrentMaster() after rejected retire = %d, want 2", got)
	}
}

func TestRetireSucceedsWhenNothingWrapped(t *testing.T) {
	v := impl.NewFilevaultEnvelopeRewrap()
	oldEnv := mustWrap(t, v, "obj-1", []byte("key"))
	mustRotate(t, v, 2)
	if _, err := v.RewrapObject("obj-1", 1); err != nil {
		t.Fatalf("RewrapObject: %v", err)
	}
	if err := v.RetireMaster(1); err != nil {
		t.Fatalf("RetireMaster(1): %v", err)
	}
	if _, err := v.Unwrap(oldEnv); !errors.Is(err, impl.ErrMasterRetired) {
		t.Fatalf("Unwrap after retire error = %v, want ErrMasterRetired", err)
	}
}

func TestRewrapMovesEnvelopeToLatest(t *testing.T) {
	v := impl.NewFilevaultEnvelopeRewrap()
	mustWrap(t, v, "obj-1", []byte("key"))
	mustRotate(t, v, 2)
	env, err := v.RewrapObject("obj-1", 1)
	if err != nil {
		t.Fatalf("RewrapObject(obj-1): %v", err)
	}
	if env.MasterVersion != 2 {
		t.Fatalf("rewrapped master version = %d, want 2", env.MasterVersion)
	}
	got, err := v.Unwrap(env)
	if err != nil {
		t.Fatalf("Unwrap rewrapped envelope: %v", err)
	}
	if !bytes.Equal(got, []byte("key")) {
		t.Fatalf("rewrapped envelope opened to %v", got)
	}
	if got := v.CountWrapped(1); got != 0 {
		t.Fatalf("CountWrapped(1) after rewrap = %d, want 0", got)
	}
	if got := v.CountWrapped(2); got != 1 {
		t.Fatalf("CountWrapped(2) after rewrap = %d, want 1", got)
	}
}

func TestRewrapIsIdempotentPerObjectVersion(t *testing.T) {
	v := impl.NewFilevaultEnvelopeRewrap()
	mustWrap(t, v, "obj-1", []byte("key"))
	mustRotate(t, v, 2)
	first, err := v.RewrapObject("obj-1", 1)
	if err != nil {
		t.Fatalf("first RewrapObject: %v", err)
	}
	second, err := v.RewrapObject("obj-1", 1)
	if err != nil {
		t.Fatalf("second RewrapObject: %v", err)
	}
	if first.MasterVersion != second.MasterVersion {
		t.Fatalf("duplicate rewrap changed master version: %d vs %d", first.MasterVersion, second.MasterVersion)
	}
	if got := v.CountWrapped(2); got != 1 {
		t.Fatalf("CountWrapped(2) after duplicate rewrap = %d, want 1", got)
	}
	if got := v.CountWrapped(1); got != 0 {
		t.Fatalf("CountWrapped(1) after duplicate rewrap = %d, want 0", got)
	}
}

func TestRewrapRejectsStaleObjectVersion(t *testing.T) {
	v := impl.NewFilevaultEnvelopeRewrap()
	mustWrap(t, v, "obj-1", []byte("key"))
	mustRotate(t, v, 2)
	if _, err := v.RewrapObject("obj-1", 0); !errors.Is(err, impl.ErrObjectVersionConflict) {
		t.Fatalf("RewrapObject(version 0) error = %v, want ErrObjectVersionConflict", err)
	}
	if _, err := v.RewrapObject("obj-1", 5); !errors.Is(err, impl.ErrObjectVersionConflict) {
		t.Fatalf("RewrapObject(version 5) error = %v, want ErrObjectVersionConflict", err)
	}
	if _, err := v.RewrapObject("missing", 1); !errors.Is(err, impl.ErrObjectNotFound) {
		t.Fatalf("RewrapObject(missing) error = %v, want ErrObjectNotFound", err)
	}
}

func TestListStaleIsSorted(t *testing.T) {
	v := impl.NewFilevaultEnvelopeRewrap()
	mustWrap(t, v, "obj-3", []byte("k3"))
	mustWrap(t, v, "obj-1", []byte("k1"))
	mustWrap(t, v, "obj-2", []byte("k2"))
	mustRotate(t, v, 2)
	stale := v.ListStale()
	if len(stale) != 3 || stale[0] != "obj-1" || stale[1] != "obj-2" || stale[2] != "obj-3" {
		t.Fatalf("ListStale() = %v, want [obj-1 obj-2 obj-3]", stale)
	}
	if _, err := v.RewrapObject("obj-2", 1); err != nil {
		t.Fatalf("RewrapObject(obj-2): %v", err)
	}
	stale = v.ListStale()
	if len(stale) != 2 || stale[0] != "obj-1" || stale[1] != "obj-3" {
		t.Fatalf("ListStale() after one rewrap = %v, want [obj-1 obj-3]", stale)
	}
}

func TestRewrapBatchHonorsLimit(t *testing.T) {
	v := impl.NewFilevaultEnvelopeRewrap()
	for i := 0; i < 5; i++ {
		mustWrap(t, v, "obj-"+string(rune('a'+i)), []byte("key"))
	}
	mustRotate(t, v, 2)
	n, err := v.RewrapBatch(3)
	if err != nil {
		t.Fatalf("RewrapBatch(3): %v", err)
	}
	if n != 3 {
		t.Fatalf("RewrapBatch(3) rewrapped %d, want 3", n)
	}
	if got := v.CountWrapped(1); got != 2 {
		t.Fatalf("CountWrapped(1) after one batch = %d, want 2", got)
	}
	n, err = v.RewrapBatch(3)
	if err != nil {
		t.Fatalf("second RewrapBatch(3): %v", err)
	}
	if n != 2 {
		t.Fatalf("second RewrapBatch(3) rewrapped %d, want 2", n)
	}
	if got := v.CountWrapped(1); got != 0 {
		t.Fatalf("CountWrapped(1) after two batches = %d, want 0", got)
	}
	if _, err := v.RewrapBatch(0); !errors.Is(err, impl.ErrInvalidBatchLimit) {
		t.Fatalf("RewrapBatch(0) error = %v, want ErrInvalidBatchLimit", err)
	}
}

func TestVerifyEnvelopeRejectsTampering(t *testing.T) {
	v := impl.NewFilevaultEnvelopeRewrap()
	env := mustWrap(t, v, "obj-1", []byte("key"))
	if err := v.VerifyEnvelope(env); err != nil {
		t.Fatalf("VerifyEnvelope(valid): %v", err)
	}
	tampered := env
	tampered.WrappedKey = append([]byte(nil), env.WrappedKey...)
	tampered.WrappedKey[0] ^= 0xFF
	if err := v.VerifyEnvelope(tampered); !errors.Is(err, impl.ErrEnvelopeInvalid) {
		t.Fatalf("VerifyEnvelope(tampered) error = %v, want ErrEnvelopeInvalid", err)
	}
	unknown := env
	unknown.MasterVersion = 42
	if err := v.VerifyEnvelope(unknown); !errors.Is(err, impl.ErrMasterNotFound) {
		t.Fatalf("VerifyEnvelope(unknown version) error = %v, want ErrMasterNotFound", err)
	}
}

func TestCountWrappedPerVersion(t *testing.T) {
	v := impl.NewFilevaultEnvelopeRewrap()
	mustWrap(t, v, "obj-1", []byte("k1"))
	mustWrap(t, v, "obj-2", []byte("k2"))
	mustWrap(t, v, "obj-3", []byte("k3"))
	mustRotate(t, v, 2)
	if _, err := v.RewrapObject("obj-2", 1); err != nil {
		t.Fatalf("RewrapObject(obj-2): %v", err)
	}
	if got := v.CountWrapped(1); got != 2 {
		t.Fatalf("CountWrapped(1) = %d, want 2", got)
	}
	if got := v.CountWrapped(2); got != 1 {
		t.Fatalf("CountWrapped(2) = %d, want 1", got)
	}
	if got := v.CountWrapped(7); got != 0 {
		t.Fatalf("CountWrapped(unknown) = %d, want 0", got)
	}
}
