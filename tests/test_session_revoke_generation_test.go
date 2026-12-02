package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-session-04"
)

func loginWithToken(t *testing.T, bus *impl.RevokeGenerationBus, userID, deviceID string) (impl.Session, impl.Token) {
	t.Helper()
	session, err := bus.Login(userID, deviceID)
	if err != nil {
		t.Fatalf("Login(%q, %q) failed: %v", userID, deviceID, err)
	}
	token, err := bus.IssueToken(session.SessionID)
	if err != nil {
		t.Fatalf("IssueToken(%q) failed: %v", session.SessionID, err)
	}
	return session, token
}

func TestLoginRejectsEmptyIdentity(t *testing.T) {
	bus := impl.NewRevokeGenerationBus()
	if _, err := bus.Login("", "device-1"); !errors.Is(err, impl.ErrInvalidIdentity) {
		t.Fatalf("empty user error = %v, want ErrInvalidIdentity", err)
	}
	if _, err := bus.Login("user-1", ""); !errors.Is(err, impl.ErrInvalidIdentity) {
		t.Fatalf("empty device error = %v, want ErrInvalidIdentity", err)
	}
	session, err := bus.Login("user-1", "device-1")
	if err != nil {
		t.Fatalf("Login failed: %v", err)
	}
	if session.SessionID == "" || session.UserID != "user-1" || session.DeviceID != "device-1" || session.State != impl.SessionActive {
		t.Fatalf("session = %+v, want active bound to user-1/device-1", session)
	}
}

func TestFreshTokenValidates(t *testing.T) {
	bus := impl.NewRevokeGenerationBus()
	session, token := loginWithToken(t, bus, "user-1", "device-1")
	validated, err := bus.ValidateToken(token)
	if err != nil {
		t.Fatalf("ValidateToken failed: %v", err)
	}
	if validated.SessionID != session.SessionID || validated.State != impl.SessionActive {
		t.Fatalf("validated session = %+v, want active %q", validated, session.SessionID)
	}
	if gen, err := bus.GenerationOf(impl.ScopeUser, "user-1"); err != nil || gen != 0 {
		t.Fatalf("user generation = %d/%v, want 0", gen, err)
	}
	if gen, err := bus.GenerationOf(impl.ScopeDevice, "device-1"); err != nil || gen != 0 {
		t.Fatalf("device generation = %d/%v, want 0", gen, err)
	}
}

func TestRevokeUserBumpsGenerationAndClosesSessions(t *testing.T) {
	bus := impl.NewRevokeGenerationBus()
	first, _ := loginWithToken(t, bus, "user-1", "device-1")
	second, _ := loginWithToken(t, bus, "user-1", "device-2")
	revocation, err := bus.RevokeUser("user-1")
	if err != nil {
		t.Fatalf("RevokeUser failed: %v", err)
	}
	if revocation.Scope != impl.ScopeUser || revocation.ScopeID != "user-1" || revocation.Generation != 1 {
		t.Fatalf("revocation = %+v, want user-1 generation 1", revocation)
	}
	if gen, err := bus.GenerationOf(impl.ScopeUser, "user-1"); err != nil || gen != 1 {
		t.Fatalf("user generation = %d/%v, want 1", gen, err)
	}
	for _, sessionID := range []string{first.SessionID, second.SessionID} {
		state, err := bus.SessionState(sessionID)
		if err != nil || state != impl.SessionRevoked {
			t.Fatalf("session %q state = %q/%v, want revoked", sessionID, state, err)
		}
	}
	revoked := bus.ListRevoked("user-1")
	if len(revoked) != 1 || revoked[0].RevocationID != revocation.RevocationID {
		t.Fatalf("revoked list = %+v, want one entry", revoked)
	}
}

func TestOfflineTokenRejectedAfterUserRevoke(t *testing.T) {
	bus := impl.NewRevokeGenerationBus()
	_, token := loginWithToken(t, bus, "user-1", "device-offline")
	if _, err := bus.RevokeUser("user-1"); err != nil {
		t.Fatalf("RevokeUser failed: %v", err)
	}
	if _, err := bus.ValidateToken(token); !errors.Is(err, impl.ErrTokenStale) {
		t.Fatalf("stale user generation error = %v, want ErrTokenStale", err)
	}
}

func TestReissuedTokenOnRevokedSessionRejected(t *testing.T) {
	bus := impl.NewRevokeGenerationBus()
	session, _ := loginWithToken(t, bus, "user-1", "device-1")
	if _, err := bus.RevokeUser("user-1"); err != nil {
		t.Fatalf("RevokeUser failed: %v", err)
	}
	reissued, err := bus.IssueToken(session.SessionID)
	if err != nil {
		t.Fatalf("IssueToken on revoked session failed: %v", err)
	}
	if _, err := bus.ValidateToken(reissued); !errors.Is(err, impl.ErrSessionRevoked) {
		t.Fatalf("revoked session validation error = %v, want ErrSessionRevoked", err)
	}
}

func TestRevokeDeviceOnlyAffectsItsSessions(t *testing.T) {
	bus := impl.NewRevokeGenerationBus()
	_, deviceToken := loginWithToken(t, bus, "user-1", "device-1")
	_, otherToken := loginWithToken(t, bus, "user-1", "device-2")
	revocation, err := bus.RevokeDevice("device-1")
	if err != nil {
		t.Fatalf("RevokeDevice failed: %v", err)
	}
	if revocation.Scope != impl.ScopeDevice || revocation.Generation != 1 {
		t.Fatalf("revocation = %+v, want device generation 1", revocation)
	}
	if _, err := bus.ValidateToken(deviceToken); !errors.Is(err, impl.ErrTokenStale) {
		t.Fatalf("revoked device token error = %v, want ErrTokenStale", err)
	}
	if _, err := bus.ValidateToken(otherToken); err != nil {
		t.Fatalf("other device token failed: %v", err)
	}
	if gen, err := bus.GenerationOf(impl.ScopeDevice, "device-2"); err != nil || gen != 0 {
		t.Fatalf("other device generation = %d/%v, want 0", gen, err)
	}
}

func TestRevokeSessionLeavesSiblingsActive(t *testing.T) {
	bus := impl.NewRevokeGenerationBus()
	first, _ := loginWithToken(t, bus, "user-1", "device-1")
	second, secondToken := loginWithToken(t, bus, "user-1", "device-1")
	revocation, err := bus.RevokeSession(first.SessionID)
	if err != nil {
		t.Fatalf("RevokeSession failed: %v", err)
	}
	if revocation.Scope != impl.ScopeSession || len(revocation.SessionIDs) != 1 || revocation.SessionIDs[0] != first.SessionID {
		t.Fatalf("revocation = %+v, want only %q", revocation, first.SessionID)
	}
	if state, err := bus.SessionState(second.SessionID); err != nil || state != impl.SessionActive {
		t.Fatalf("sibling session state = %q/%v, want active", state, err)
	}
	if _, err := bus.ValidateToken(secondToken); err != nil {
		t.Fatalf("sibling token failed: %v", err)
	}
	if gen, err := bus.GenerationOf(impl.ScopeUser, "user-1"); err != nil || gen != 0 {
		t.Fatalf("user generation = %d/%v, want 0", gen, err)
	}
	if gen, err := bus.GenerationOf(impl.ScopeDevice, "device-1"); err != nil || gen != 0 {
		t.Fatalf("device generation = %d/%v, want 0", gen, err)
	}
}

func TestRevokeSessionIsIdempotent(t *testing.T) {
	bus := impl.NewRevokeGenerationBus()
	session, _ := loginWithToken(t, bus, "user-1", "device-1")
	first, err := bus.RevokeSession(session.SessionID)
	if err != nil {
		t.Fatalf("first RevokeSession failed: %v", err)
	}
	second, err := bus.RevokeSession(session.SessionID)
	if err != nil {
		t.Fatalf("second RevokeSession failed: %v", err)
	}
	if second.RevocationID != first.RevocationID || second.Generation != first.Generation {
		t.Fatalf("second revocation = %+v, want unchanged %+v", second, first)
	}
	if bus.TotalRevocations() != 1 {
		t.Fatalf("total revocations = %d, want 1", bus.TotalRevocations())
	}
	if gen, err := bus.GenerationOf(impl.ScopeUser, "user-1"); err != nil || gen != 0 {
		t.Fatalf("user generation after session revoke = %d/%v, want 0", gen, err)
	}
}

func TestUnknownTokenAndSession(t *testing.T) {
	bus := impl.NewRevokeGenerationBus()
	if _, err := bus.ValidateToken(impl.Token{TokenID: "forged", SessionID: "forged"}); !errors.Is(err, impl.ErrTokenUnknown) {
		t.Fatalf("forged token error = %v, want ErrTokenUnknown", err)
	}
	if _, err := bus.SessionState("session-missing"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("unknown session error = %v, want ErrSessionNotFound", err)
	}
}

func TestBumpGenerationIsMonotonic(t *testing.T) {
	bus := impl.NewRevokeGenerationBus()
	if gen, err := bus.BumpGeneration(impl.ScopeUser, "user-1"); err != nil || gen != 1 {
		t.Fatalf("first user bump = %d/%v, want 1", gen, err)
	}
	if gen, err := bus.BumpGeneration(impl.ScopeUser, "user-1"); err != nil || gen != 2 {
		t.Fatalf("second user bump = %d/%v, want 2", gen, err)
	}
	if gen, err := bus.BumpGeneration(impl.ScopeDevice, "device-1"); err != nil || gen != 1 {
		t.Fatalf("device bump = %d/%v, want 1", gen, err)
	}
	if _, err := bus.BumpGeneration(impl.ScopeSession, "session-1"); !errors.Is(err, impl.ErrInvalidScope) {
		t.Fatalf("session scope bump error = %v, want ErrInvalidScope", err)
	}
	if _, err := bus.BumpGeneration(impl.ScopeUser, ""); !errors.Is(err, impl.ErrInvalidIdentity) {
		t.Fatalf("empty scope id error = %v, want ErrInvalidIdentity", err)
	}
}

func TestBroadcastRevocationIsIdempotent(t *testing.T) {
	bus := impl.NewRevokeGenerationBus()
	loginWithToken(t, bus, "user-1", "device-1")
	revocation, err := bus.RevokeUser("user-1")
	if err != nil {
		t.Fatalf("RevokeUser failed: %v", err)
	}
	broadcast, err := bus.BroadcastRevocation(revocation.RevocationID)
	if err != nil {
		t.Fatalf("BroadcastRevocation failed: %v", err)
	}
	if !broadcast.Broadcast || broadcast.Seq != revocation.Seq {
		t.Fatalf("broadcast = %+v, want marked with original seq", broadcast)
	}
	if _, err := bus.BroadcastRevocation(revocation.RevocationID); err != nil {
		t.Fatalf("second BroadcastRevocation failed: %v", err)
	}
	if bus.TotalRevocations() != 1 {
		t.Fatalf("total revocations = %d, want 1", bus.TotalRevocations())
	}
	list := bus.ListRevoked("user-1")
	if len(list) != 1 || !list[0].Broadcast {
		t.Fatalf("revoked list = %+v, want broadcast flag", list)
	}
}

func TestAckRevocationRequiresBroadcast(t *testing.T) {
	bus := impl.NewRevokeGenerationBus()
	loginWithToken(t, bus, "user-1", "device-1")
	deviceRevocation, err := bus.RevokeDevice("device-1")
	if err != nil {
		t.Fatalf("RevokeDevice failed: %v", err)
	}
	if _, err := bus.AckRevocation(deviceRevocation.RevocationID, "device-1"); !errors.Is(err, impl.ErrInvalidBroadcast) {
		t.Fatalf("ack before broadcast error = %v, want ErrInvalidBroadcast", err)
	}
	if _, err := bus.BroadcastRevocation(deviceRevocation.RevocationID); err != nil {
		t.Fatalf("BroadcastRevocation failed: %v", err)
	}
	if _, err := bus.AckRevocation(deviceRevocation.RevocationID, "device-1"); err != nil {
		t.Fatalf("first AckRevocation failed: %v", err)
	}
	acked, err := bus.AckRevocation(deviceRevocation.RevocationID, "device-1")
	if err != nil {
		t.Fatalf("second AckRevocation failed: %v", err)
	}
	if len(acked.Acks) != 1 || acked.Acks[0] != "device-1" {
		t.Fatalf("acks = %v, want one device-1 ack", acked.Acks)
	}
}

func TestApplyBroadcastDropsOldGeneration(t *testing.T) {
	bus := impl.NewRevokeGenerationBus()
	loginWithToken(t, bus, "user-1", "device-1")
	if _, err := bus.RevokeUser("user-1"); err != nil {
		t.Fatalf("RevokeUser failed: %v", err)
	}
	applied, err := bus.ApplyBroadcast(impl.BroadcastEvent{Scope: impl.ScopeUser, ScopeID: "user-1", Generation: 1, Kind: impl.BroadcastKindRevoke})
	if err != nil {
		t.Fatalf("ApplyBroadcast same generation failed: %v", err)
	}
	if applied {
		t.Fatalf("same generation was applied")
	}
	applied, err = bus.ApplyBroadcast(impl.BroadcastEvent{Scope: impl.ScopeUser, ScopeID: "user-1", Generation: 2, Kind: impl.BroadcastKindRevoke})
	if err != nil || !applied {
		t.Fatalf("higher generation applied = %v/%v, want true", applied, err)
	}
	applied, err = bus.ApplyBroadcast(impl.BroadcastEvent{Scope: impl.ScopeUser, ScopeID: "user-1", Generation: 1, Kind: impl.BroadcastKindRevoke})
	if err != nil || applied {
		t.Fatalf("stale generation applied = %v/%v, want false", applied, err)
	}
	if gen, err := bus.GenerationOf(impl.ScopeUser, "user-1"); err != nil || gen != 2 {
		t.Fatalf("user generation = %d/%v, want 2", gen, err)
	}
}

func TestApplyBroadcastRestoreRejected(t *testing.T) {
	bus := impl.NewRevokeGenerationBus()
	_, token := loginWithToken(t, bus, "user-1", "device-1")
	if _, err := bus.RevokeUser("user-1"); err != nil {
		t.Fatalf("RevokeUser failed: %v", err)
	}
	applied, err := bus.ApplyBroadcast(impl.BroadcastEvent{Scope: impl.ScopeUser, ScopeID: "user-1", Generation: 5, Kind: impl.BroadcastKindRestore})
	if !errors.Is(err, impl.ErrIrreversible) {
		t.Fatalf("restore error = %v, want ErrIrreversible", err)
	}
	if applied {
		t.Fatalf("restore event was applied")
	}
	if gen, err := bus.GenerationOf(impl.ScopeUser, "user-1"); err != nil || gen != 1 {
		t.Fatalf("user generation after restore = %d/%v, want 1", gen, err)
	}
	if _, err := bus.ValidateToken(token); !errors.Is(err, impl.ErrTokenStale) {
		t.Fatalf("token after restore error = %v, want ErrTokenStale", err)
	}
}

func TestConcurrentRevokeUserKeepsGenerations(t *testing.T) {
	bus := impl.NewRevokeGenerationBus()
	_, token := loginWithToken(t, bus, "user-1", "device-1")
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := bus.RevokeUser("user-1"); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent RevokeUser failed: %v", err)
	}
	if gen, err := bus.GenerationOf(impl.ScopeUser, "user-1"); err != nil || gen != 8 {
		t.Fatalf("user generation = %d/%v, want 8", gen, err)
	}
	if bus.TotalRevocations() != 8 {
		t.Fatalf("total revocations = %d, want 8", bus.TotalRevocations())
	}
	if _, err := bus.ValidateToken(token); !errors.Is(err, impl.ErrTokenStale) {
		t.Fatalf("token after concurrent revokes error = %v, want ErrTokenStale", err)
	}
}
