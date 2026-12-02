package task

import (
	"errors"
	"testing"

	impl "gsb/batch56-go-app-session-03"
)

func registerSessionDevice(t *testing.T, g *impl.TrustTierGate, deviceID, userID string) impl.DeviceTrust {
	t.Helper()
	device, err := g.RegisterDevice(deviceID, userID)
	if err != nil {
		t.Fatalf("RegisterDevice(%q, %q) failed: %v", deviceID, userID, err)
	}
	return device
}

func issueSession(t *testing.T, g *impl.TrustTierGate, sessionID, deviceID, userID, token string, now int64) impl.Session {
	t.Helper()
	session, err := g.IssueRestrictedSession(sessionID, deviceID, userID, token, now)
	if err != nil {
		t.Fatalf("IssueRestrictedSession(%q) failed: %v", sessionID, err)
	}
	return session
}

func trustedSetup(t *testing.T, g *impl.TrustTierGate) (impl.DeviceTrust, impl.Session) {
	t.Helper()
	registerSessionDevice(t, g, "dev-1", "user-1")
	session := issueSession(t, g, "sess-1", "dev-1", "user-1", "tok-1", 900)
	if _, err := g.CompleteSecondFactor("dev-1", "user-1", "totp", true); err != nil {
		t.Fatalf("CompleteSecondFactor failed: %v", err)
	}
	device, err := g.ElevateTrust("dev-1", "user-1", 1000, 100)
	if err != nil {
		t.Fatalf("ElevateTrust failed: %v", err)
	}
	return device, session
}

func TestRegisterDeviceStartsUntrusted(t *testing.T) {
	g := impl.NewTrustTierGate()
	device := registerSessionDevice(t, g, "dev-1", "user-1")
	if device.Tier != impl.TierUntrusted || device.TrustedUntil != 0 || device.Verified {
		t.Fatalf("device = %+v, want untrusted without expiry", device)
	}
	if _, err := g.RegisterDevice("dev-1", "user-1"); !errors.Is(err, impl.ErrDeviceExists) {
		t.Fatalf("duplicate device error = %v, want ErrDeviceExists", err)
	}
	if _, err := g.RegisterDevice("", "user-1"); !errors.Is(err, impl.ErrInvalidDevice) {
		t.Fatalf("empty device error = %v, want ErrInvalidDevice", err)
	}
}

func TestIssueRestrictedSessionGivesRestrictedCapabilities(t *testing.T) {
	g := impl.NewTrustTierGate()
	registerSessionDevice(t, g, "dev-1", "user-1")
	session := issueSession(t, g, "sess-1", "dev-1", "user-1", "tok-1", 1000)
	if session.Tier != impl.TierRestricted {
		t.Fatalf("session tier = %d, want restricted", session.Tier)
	}
	if session.Token != "tok-1" {
		t.Fatalf("session token = %q, want tok-1", session.Token)
	}
	want := []string{impl.CapListOwn, impl.CapReadSelf}
	if len(session.Capabilities) != len(want) {
		t.Fatalf("capabilities = %v, want %v", session.Capabilities, want)
	}
	for i, capability := range want {
		if session.Capabilities[i] != capability {
			t.Fatalf("capabilities[%d] = %q, want %q", i, session.Capabilities[i], capability)
		}
	}
	if ok, err := g.CheckCapability("sess-1", impl.CapWrite); err != nil || ok {
		t.Fatalf("write capability = %v err = %v, want false without error", ok, err)
	}
	if ok, err := g.CheckCapability("sess-1", impl.CapReadSelf); err != nil || !ok {
		t.Fatalf("read capability = %v err = %v, want true", ok, err)
	}
}

func TestIssueRestrictedSessionRejectsWrongUser(t *testing.T) {
	g := impl.NewTrustTierGate()
	registerSessionDevice(t, g, "dev-1", "user-1")
	if _, err := g.IssueRestrictedSession("sess-1", "dev-1", "user-2", "tok-1", 1000); !errors.Is(err, impl.ErrUserMismatch) {
		t.Fatalf("wrong user error = %v, want ErrUserMismatch", err)
	}
	if _, err := g.IssueRestrictedSession("sess-1", "dev-x", "user-1", "tok-1", 1000); !errors.Is(err, impl.ErrDeviceNotFound) {
		t.Fatalf("unknown device error = %v, want ErrDeviceNotFound", err)
	}
	if _, err := g.IssueRestrictedSession("sess-1", "dev-1", "user-1", "", 1000); !errors.Is(err, impl.ErrInvalidSession) {
		t.Fatalf("empty token error = %v, want ErrInvalidSession", err)
	}
}

func TestCompleteSecondFactorRecordsWithoutElevating(t *testing.T) {
	g := impl.NewTrustTierGate()
	registerSessionDevice(t, g, "dev-1", "user-1")
	issueSession(t, g, "sess-1", "dev-1", "user-1", "tok-1", 900)
	record, err := g.CompleteSecondFactor("dev-1", "user-1", "totp", true)
	if err != nil {
		t.Fatalf("CompleteSecondFactor failed: %v", err)
	}
	if record.Method != "totp" || !record.Strong {
		t.Fatalf("record = %+v, want totp strong", record)
	}
	device, err := g.GetTrust("dev-1")
	if err != nil {
		t.Fatalf("GetTrust failed: %v", err)
	}
	if device.Tier != impl.TierRestricted {
		t.Fatalf("tier after factor = %d, want restricted", device.Tier)
	}
	caps := g.ListCapabilities("sess-1")
	if len(caps) != 2 {
		t.Fatalf("capabilities after factor = %v, want restricted set", caps)
	}
}

func TestElevateTrustRequiresStrongFactor(t *testing.T) {
	g := impl.NewTrustTierGate()
	registerSessionDevice(t, g, "dev-1", "user-1")
	issueSession(t, g, "sess-1", "dev-1", "user-1", "tok-1", 900)
	if _, err := g.ElevateTrust("dev-1", "user-1", 1000, 100); !errors.Is(err, impl.ErrSecondFactorRequired) {
		t.Fatalf("elevate without factor error = %v, want ErrSecondFactorRequired", err)
	}
	if _, err := g.CompleteSecondFactor("dev-1", "user-1", "sms", false); err != nil {
		t.Fatalf("CompleteSecondFactor failed: %v", err)
	}
	if _, err := g.ElevateTrust("dev-1", "user-1", 1000, 100); !errors.Is(err, impl.ErrSecondFactorRequired) {
		t.Fatalf("elevate without strong factor error = %v, want ErrSecondFactorRequired", err)
	}
	device, err := g.GetTrust("dev-1")
	if err != nil {
		t.Fatalf("GetTrust failed: %v", err)
	}
	if device.Tier != impl.TierRestricted {
		t.Fatalf("tier = %d, want restricted", device.Tier)
	}
}

func TestElevateTrustExpandsCapabilitiesWithoutNewToken(t *testing.T) {
	g := impl.NewTrustTierGate()
	device, _ := trustedSetup(t, g)
	if device.Tier != impl.TierTrusted || device.TrustedUntil != 1100 {
		t.Fatalf("device = %+v, want trusted until 1100", device)
	}
	session, ok := g.SessionOf("sess-1")
	if !ok {
		t.Fatalf("SessionOf(sess-1) = false, want true")
	}
	if session.Token != "tok-1" {
		t.Fatalf("session token = %q, want tok-1 unchanged", session.Token)
	}
	if session.Tier != impl.TierTrusted {
		t.Fatalf("session tier = %d, want trusted", session.Tier)
	}
	if got := g.ListCapabilities("sess-1"); len(got) != 5 {
		t.Fatalf("capabilities = %v, want five trusted capabilities", got)
	}
	if ok, err := g.CheckCapability("sess-1", impl.CapWrite); err != nil || !ok {
		t.Fatalf("write capability = %v err = %v, want true", ok, err)
	}
}

func TestElevateTwiceOnlyExtendsExpiry(t *testing.T) {
	g := impl.NewTrustTierGate()
	trustedSetup(t, g)
	second, err := g.ElevateTrust("dev-1", "user-1", 1050, 500)
	if err != nil {
		t.Fatalf("second ElevateTrust failed: %v", err)
	}
	if second.Tier != impl.TierTrusted || second.TrustedUntil != 1550 {
		t.Fatalf("device after second elevation = %+v, want trusted until 1550", second)
	}
	third, err := g.ElevateTrust("dev-1", "user-1", 1060, 50)
	if err != nil {
		t.Fatalf("third ElevateTrust failed: %v", err)
	}
	if third.TrustedUntil != 1550 {
		t.Fatalf("trusted until after shorter refresh = %d, want 1550", third.TrustedUntil)
	}
	if got := g.ListCapabilities("sess-1"); len(got) != 5 {
		t.Fatalf("capabilities = %v, want five without duplicates", got)
	}
}

func TestExpireTrustDowngradesSessions(t *testing.T) {
	g := impl.NewTrustTierGate()
	trustedSetup(t, g)
	expired, err := g.ExpireTrust("dev-1", 1200)
	if err != nil {
		t.Fatalf("ExpireTrust failed: %v", err)
	}
	if expired.Tier != impl.TierExpired {
		t.Fatalf("tier after expiry = %d, want expired", expired.Tier)
	}
	session, ok := g.SessionOf("sess-1")
	if !ok {
		t.Fatalf("SessionOf(sess-1) = false, want true")
	}
	if session.Token != "tok-1" {
		t.Fatalf("session token = %q, want tok-1 unchanged", session.Token)
	}
	if len(session.Capabilities) != 2 {
		t.Fatalf("capabilities after expiry = %v, want restricted set", session.Capabilities)
	}
	if ok, err := g.CheckCapability("sess-1", impl.CapWrite); err != nil || ok {
		t.Fatalf("write capability after expiry = %v err = %v, want false", ok, err)
	}
}

func TestExpireTrustBeforeDeadlineKeepsTier(t *testing.T) {
	g := impl.NewTrustTierGate()
	trustedSetup(t, g)
	device, err := g.ExpireTrust("dev-1", 1099)
	if err != nil {
		t.Fatalf("ExpireTrust failed: %v", err)
	}
	if device.Tier != impl.TierTrusted || device.TrustedUntil != 1100 {
		t.Fatalf("device = %+v, want trusted until 1100", device)
	}
	if ok, err := g.CheckCapability("sess-1", impl.CapWrite); err != nil || !ok {
		t.Fatalf("write capability = %v err = %v, want true", ok, err)
	}
}

func TestExpireTrustAtExactDeadlineExpires(t *testing.T) {
	g := impl.NewTrustTierGate()
	trustedSetup(t, g)
	device, err := g.ExpireTrust("dev-1", 1100)
	if err != nil {
		t.Fatalf("ExpireTrust failed: %v", err)
	}
	if device.Tier != impl.TierExpired {
		t.Fatalf("tier at exact deadline = %d, want expired", device.Tier)
	}
}

func TestRevokeTrustDowngradesAllSessions(t *testing.T) {
	g := impl.NewTrustTierGate()
	trustedSetup(t, g)
	issueSession(t, g, "sess-2", "dev-1", "user-1", "tok-2", 950)
	device, err := g.RevokeTrust("dev-1")
	if err != nil {
		t.Fatalf("RevokeTrust failed: %v", err)
	}
	if device.Tier != impl.TierUntrusted || device.TrustedUntil != 0 {
		t.Fatalf("device after revoke = %+v, want untrusted without expiry", device)
	}
	for _, sessionID := range []string{"sess-1", "sess-2"} {
		session, ok := g.SessionOf(sessionID)
		if !ok {
			t.Fatalf("SessionOf(%q) = false, want true", sessionID)
		}
		if len(session.Capabilities) != 2 {
			t.Fatalf("%s capabilities = %v, want restricted set", sessionID, session.Capabilities)
		}
		if ok, err := g.CheckCapability(sessionID, impl.CapWrite); err != nil || ok {
			t.Fatalf("%s write capability = %v err = %v, want false", sessionID, ok, err)
		}
	}
}

func TestDowngradeSessionOnlyAffectsOneSession(t *testing.T) {
	g := impl.NewTrustTierGate()
	trustedSetup(t, g)
	issueSession(t, g, "sess-2", "dev-1", "user-1", "tok-2", 950)
	if _, err := g.ElevateTrust("dev-1", "user-1", 1050, 100); err != nil {
		t.Fatalf("ElevateTrust failed: %v", err)
	}
	downgraded, err := g.DowngradeSession("sess-1")
	if err != nil {
		t.Fatalf("DowngradeSession failed: %v", err)
	}
	if len(downgraded.Capabilities) != 2 || downgraded.Token != "tok-1" {
		t.Fatalf("downgraded session = %+v, want restricted caps and unchanged token", downgraded)
	}
	if ok, err := g.CheckCapability("sess-2", impl.CapWrite); err != nil || !ok {
		t.Fatalf("sess-2 write capability = %v err = %v, want true", ok, err)
	}
	if ok, err := g.CheckCapability("sess-1", impl.CapWrite); err != nil || ok {
		t.Fatalf("sess-1 write capability = %v err = %v, want false", ok, err)
	}
}

func TestListCapabilitiesSortedAndUnique(t *testing.T) {
	g := impl.NewTrustTierGate()
	trustedSetup(t, g)
	want := []string{impl.CapExport, impl.CapListOwn, impl.CapReadSelf, impl.CapShare, impl.CapWrite}
	got := g.ListCapabilities("sess-1")
	if len(got) != len(want) {
		t.Fatalf("capabilities = %v, want %v", got, want)
	}
	for i, capability := range want {
		if got[i] != capability {
			t.Fatalf("capabilities[%d] = %q, want %q", i, got[i], capability)
		}
	}
}

func TestCheckCapabilityUnknownSessionAndCapability(t *testing.T) {
	g := impl.NewTrustTierGate()
	registerSessionDevice(t, g, "dev-1", "user-1")
	issueSession(t, g, "sess-1", "dev-1", "user-1", "tok-1", 1000)
	if _, err := g.CheckCapability("sess-x", impl.CapWrite); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("unknown session error = %v, want ErrSessionNotFound", err)
	}
	if ok, err := g.CheckCapability("sess-1", "teleport"); err != nil || ok {
		t.Fatalf("unknown capability = %v err = %v, want false without error", ok, err)
	}
}

func TestSessionOfReturnsStoredSession(t *testing.T) {
	g := impl.NewTrustTierGate()
	trustedSetup(t, g)
	session, ok := g.SessionOf("sess-1")
	if !ok {
		t.Fatalf("SessionOf(sess-1) = false, want true")
	}
	if session.DeviceID != "dev-1" || session.UserID != "user-1" || session.Tier != impl.TierTrusted {
		t.Fatalf("session = %+v, want trusted session of dev-1 and user-1", session)
	}
	if _, ok := g.SessionOf("sess-x"); ok {
		t.Fatalf("SessionOf(sess-x) = true, want false")
	}
	if _, err := g.GetTrust("dev-x"); !errors.Is(err, impl.ErrDeviceNotFound) {
		t.Fatalf("unknown device trust error = %v, want ErrDeviceNotFound", err)
	}
}
