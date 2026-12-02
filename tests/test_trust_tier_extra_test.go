package task

import (
	"errors"
	"sort"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-session-03"
)

func TestWeakFactorRollsBackElevatedTrust(t *testing.T) {
	g := impl.NewTrustTierGate()
	registerSessionDevice(t, g, "dev-1", "user-1")
	issueSession(t, g, "sess-1", "dev-1", "user-1", "tok-1", 900)
	if _, err := g.CompleteSecondFactor("dev-1", "user-1", "totp", true); err != nil {
		t.Fatalf("strong factor failed: %v", err)
	}
	if _, err := g.ElevateTrust("dev-1", "user-1", 1000, 100); err != nil {
		t.Fatalf("ElevateTrust failed: %v", err)
	}
	if _, err := g.CompleteSecondFactor("dev-1", "user-1", "sms", false); err != nil {
		t.Fatalf("weak factor failed: %v", err)
	}
	device, err := g.GetTrust("dev-1")
	if err != nil {
		t.Fatalf("GetTrust failed: %v", err)
	}
	if device.Tier != impl.TierRestricted {
		t.Fatalf("tier after weak factor = %d, want restricted", device.Tier)
	}
	if caps := g.ListCapabilities("sess-1"); len(caps) != 2 {
		t.Fatalf("capabilities after weak factor = %v, want restricted set", caps)
	}
	if _, err := g.ElevateTrust("dev-1", "user-1", 1010, 100); !errors.Is(err, impl.ErrSecondFactorRequired) {
		t.Fatalf("re-elevate after weak factor error = %v, want ErrSecondFactorRequired", err)
	}
	if _, err := g.CompleteSecondFactor("dev-1", "user-1", "totp", true); err != nil {
		t.Fatalf("second strong factor failed: %v", err)
	}
	elevated, err := g.ElevateTrust("dev-1", "user-1", 1020, 100)
	if err != nil {
		t.Fatalf("re-elevate after strong factor failed: %v", err)
	}
	if elevated.Tier != impl.TierTrusted {
		t.Fatalf("tier after re-elevation = %d, want trusted", elevated.Tier)
	}
}

func TestRevokeAndRebindTreatsDeviceAsNew(t *testing.T) {
	g := impl.NewTrustTierGate()
	registerSessionDevice(t, g, "dev-1", "user-1")
	issueSession(t, g, "sess-1", "dev-1", "user-1", "tok-1", 900)
	if _, err := g.CompleteSecondFactor("dev-1", "user-1", "totp", true); err != nil {
		t.Fatalf("CompleteSecondFactor failed: %v", err)
	}
	if _, err := g.ElevateTrust("dev-1", "user-1", 1000, 100); err != nil {
		t.Fatalf("ElevateTrust failed: %v", err)
	}
	if _, err := g.RevokeTrust("dev-1"); err != nil {
		t.Fatalf("RevokeTrust failed: %v", err)
	}
	device, err := g.RegisterDevice("dev-1", "user-2")
	if err != nil {
		t.Fatalf("re-register to another user failed: %v", err)
	}
	if device.Tier != impl.TierUntrusted || device.TrustedUntil != 0 || device.Verified {
		t.Fatalf("rebound device = %+v, want fresh untrusted device", device)
	}
	session := issueSession(t, g, "sess-2", "dev-1", "user-2", "tok-2", 1100)
	if session.Tier != impl.TierRestricted || len(session.Capabilities) != 2 {
		t.Fatalf("rebound session = %+v, want restricted capabilities", session)
	}
	for _, sessionID := range []string{"sess-1", "sess-2"} {
		if ok, err := g.CheckCapability(sessionID, impl.CapWrite); err != nil || ok {
			t.Fatalf("%s write after rebind = %v err = %v, want false", sessionID, ok, err)
		}
	}
}

func TestListCapabilitiesReturnsSortedCopy(t *testing.T) {
	g := impl.NewTrustTierGate()
	registerSessionDevice(t, g, "dev-1", "user-1")
	issueSession(t, g, "sess-1", "dev-1", "user-1", "tok-1", 900)
	caps := g.ListCapabilities("sess-1")
	if caps == nil {
		t.Fatalf("capabilities = nil, want non-nil slice")
	}
	caps[0] = "tampered"
	again := g.ListCapabilities("sess-1")
	if again[0] == "tampered" {
		t.Fatalf("returned capabilities share storage with the gate state")
	}
	if !sort.StringsAreSorted(again) {
		t.Fatalf("capabilities %v are not sorted", again)
	}
	if caps := g.ListCapabilities("sess-x"); caps == nil || len(caps) != 0 {
		t.Fatalf("unknown session capabilities = %v, want empty non-nil slice", caps)
	}
}

func TestConcurrentMutationsNeverExposePartialCapabilities(t *testing.T) {
	g := impl.NewTrustTierGate()
	registerSessionDevice(t, g, "dev-1", "user-1")
	issueSession(t, g, "sess-1", "dev-1", "user-1", "tok-1", 900)
	issueSession(t, g, "sess-2", "dev-1", "user-1", "tok-2", 901)

	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				if _, err := g.CompleteSecondFactor("dev-1", "user-1", "totp", true); err != nil {
					t.Errorf("CompleteSecondFactor failed: %v", err)
					return
				}
				if _, err := g.ElevateTrust("dev-1", "user-1", 1000, 100); err != nil {
					t.Errorf("ElevateTrust failed: %v", err)
					return
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			if _, err := g.ExpireTrust("dev-1", 5000); err != nil {
				t.Errorf("ExpireTrust failed: %v", err)
				return
			}
		}
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			if _, err := g.DowngradeSession("sess-2"); err != nil {
				t.Errorf("DowngradeSession failed: %v", err)
				return
			}
		}
	}()
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				for _, sessionID := range []string{"sess-1", "sess-2"} {
					caps := g.ListCapabilities(sessionID)
					if len(caps) != 2 && len(caps) != 5 {
						t.Errorf("partial capability set for %s: %v", sessionID, caps)
						return
					}
					if !sort.StringsAreSorted(caps) {
						t.Errorf("unsorted capability set for %s: %v", sessionID, caps)
						return
					}
					session, ok := g.SessionOf(sessionID)
					wantToken := sessionIDToToken(sessionID)
					if !ok || session.Token != wantToken {
						t.Errorf("session %s changed identity: %+v ok=%v", sessionID, session, ok)
						return
					}
				}
			}
		}()
	}
	for range 100 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := g.CheckCapability("sess-1", impl.CapWrite); err != nil {
				t.Errorf("CheckCapability failed: %v", err)
			}
		}()
	}
	close(stop)
	wg.Wait()

	for _, sessionID := range []string{"sess-1", "sess-2"} {
		session, ok := g.SessionOf(sessionID)
		if !ok {
			t.Fatalf("SessionOf(%q) = false", sessionID)
		}
		if session.Token != sessionIDToToken(sessionID) {
			t.Fatalf("%s token = %q, want unchanged", sessionID, session.Token)
		}
	}
}

func sessionIDToToken(sessionID string) string {
	if sessionID == "sess-2" {
		return "tok-2"
	}
	return "tok-1"
}
