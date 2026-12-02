package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch56-go-app-session-02"
)

var sessionBase = time.Unix(1700000000, 0)

func newFlight(t *testing.T) *impl.RefreshSingleFlight {
	t.Helper()
	return impl.NewRefreshSingleFlight(2 * time.Second)
}

func registerToken(t *testing.T, f *impl.RefreshSingleFlight, familyID, token string, at time.Time) impl.TokenRecord {
	t.Helper()
	record, err := f.RegisterToken(familyID, token, at)
	if err != nil {
		t.Fatalf("RegisterToken(%q) failed: %v", token, err)
	}
	return record
}

func beginRefresh(t *testing.T, f *impl.RefreshSingleFlight, token, requestID string, at time.Time) impl.RefreshTicket {
	t.Helper()
	ticket, err := f.BeginRefresh(token, requestID, at)
	if err != nil {
		t.Fatalf("BeginRefresh(%q) failed: %v", token, err)
	}
	return ticket
}

func rotateToken(t *testing.T, f *impl.RefreshSingleFlight, token, requestID, newToken string, at time.Time) impl.Rotation {
	t.Helper()
	rotation, err := f.RotateToken(token, requestID, newToken, at)
	if err != nil {
		t.Fatalf("RotateToken(%q) failed: %v", token, err)
	}
	return rotation
}

func completeRefresh(t *testing.T, f *impl.RefreshSingleFlight, token, requestID string, at time.Time) impl.Rotation {
	t.Helper()
	rotation, err := f.CompleteRefresh(token, requestID, at)
	if err != nil {
		t.Fatalf("CompleteRefresh(%q) failed: %v", token, err)
	}
	return rotation
}

func publishedRotation(t *testing.T, f *impl.RefreshSingleFlight, oldToken string) impl.Rotation {
	t.Helper()
	ticket := beginRefresh(t, f, oldToken, "req-exec", sessionBase)
	if !ticket.Executor {
		t.Fatalf("first refresh is not the executor")
	}
	rotateToken(t, f, oldToken, "req-exec", "new-token", sessionBase)
	return completeRefresh(t, f, oldToken, "req-exec", sessionBase.Add(time.Second))
}

func TestRegisterTokenRejectsInvalidInput(t *testing.T) {
	f := impl.NewRefreshSingleFlight(2 * time.Second)
	if _, err := f.RegisterToken("", "tok-a", sessionBase); !errors.Is(err, impl.ErrInvalidFamily) {
		t.Fatalf("empty family error = %v, want ErrInvalidFamily", err)
	}
	if _, err := f.RegisterToken("fam", "", sessionBase); !errors.Is(err, impl.ErrInvalidToken) {
		t.Fatalf("empty token error = %v, want ErrInvalidToken", err)
	}
	record := registerToken(t, f, "fam", "tok-a", sessionBase)
	if record.State != impl.TokenValid || record.FamilyID != "fam" {
		t.Fatalf("token record = %+v, want valid in fam", record)
	}
	if _, err := f.RegisterToken("fam", "tok-a", sessionBase); !errors.Is(err, impl.ErrTokenExists) {
		t.Fatalf("duplicate token error = %v, want ErrTokenExists", err)
	}
}

func TestBeginRefreshRejectsUnknownToken(t *testing.T) {
	f := newFlight(t)
	if _, err := f.BeginRefresh("missing", "req-a", sessionBase); !errors.Is(err, impl.ErrTokenUnknown) {
		t.Fatalf("unknown token error = %v, want ErrTokenUnknown", err)
	}
	if _, err := f.RotateToken("missing", "req-a", "new-token", sessionBase); !errors.Is(err, impl.ErrTokenUnknown) {
		t.Fatalf("rotate unknown token error = %v, want ErrTokenUnknown", err)
	}
	if _, err := f.CompleteRefresh("missing", "req-a", sessionBase); !errors.Is(err, impl.ErrTokenUnknown) {
		t.Fatalf("complete unknown token error = %v, want ErrTokenUnknown", err)
	}
}

func TestBeginRefreshFirstRequestIsExecutor(t *testing.T) {
	f := newFlight(t)
	registerToken(t, f, "fam", "tok-a", sessionBase)
	ticket := beginRefresh(t, f, "tok-a", "req-a", sessionBase)
	if !ticket.Executor || ticket.Published {
		t.Fatalf("ticket = %+v, want executor before publish", ticket)
	}
	if ticket.RotationID == "" || ticket.Token != "tok-a" || ticket.RequestID != "req-a" {
		t.Fatalf("ticket = %+v, want token tok-a and a rotation id", ticket)
	}
}

func TestSecondBeginRefreshJoinsInflight(t *testing.T) {
	f := newFlight(t)
	registerToken(t, f, "fam", "tok-a", sessionBase)
	first := beginRefresh(t, f, "tok-a", "req-a", sessionBase)
	second := beginRefresh(t, f, "tok-a", "req-b", sessionBase)
	if !first.Executor {
		t.Fatalf("first ticket = %+v, want executor", first)
	}
	if second.Executor || second.RotationID != first.RotationID {
		t.Fatalf("second ticket = %+v, want join of %q", second, first.RotationID)
	}
	joined, err := f.JoinInflight("tok-a", "req-c")
	if err != nil {
		t.Fatalf("JoinInflight failed: %v", err)
	}
	if joined.Executor || joined.RotationID != first.RotationID {
		t.Fatalf("joined ticket = %+v, want same rotation %q", joined, first.RotationID)
	}
}

func TestJoinInflightRequiresInflight(t *testing.T) {
	f := newFlight(t)
	registerToken(t, f, "fam", "tok-a", sessionBase)
	if _, err := f.JoinInflight("tok-a", "req-a"); !errors.Is(err, impl.ErrNoInflight) {
		t.Fatalf("join without inflight error = %v, want ErrNoInflight", err)
	}
	ticket := beginRefresh(t, f, "tok-a", "req-a", sessionBase)
	joined, err := f.JoinInflight("tok-a", "req-b")
	if err != nil {
		t.Fatalf("JoinInflight failed: %v", err)
	}
	if joined.RotationID != ticket.RotationID || joined.Executor {
		t.Fatalf("joined ticket = %+v, want follower of %q", joined, ticket.RotationID)
	}
}

func TestRotateTokenRejectsNonExecutor(t *testing.T) {
	f := newFlight(t)
	registerToken(t, f, "fam", "tok-a", sessionBase)
	beginRefresh(t, f, "tok-a", "req-a", sessionBase)
	if _, err := f.RotateToken("tok-a", "req-b", "new-token", sessionBase); !errors.Is(err, impl.ErrNotExecutor) {
		t.Fatalf("non executor rotate error = %v, want ErrNotExecutor", err)
	}
	rotation := rotateToken(t, f, "tok-a", "req-a", "new-token", sessionBase)
	if rotation.NewToken != "new-token" || rotation.RequestID != "req-a" {
		t.Fatalf("rotation = %+v, want new-token by req-a", rotation)
	}
	again, err := f.RotateToken("tok-a", "req-a", "new-token", sessionBase)
	if err != nil || again.NewToken != "new-token" {
		t.Fatalf("idempotent rotate = %+v, %v", again, err)
	}
	if _, err := f.RotateToken("tok-a", "req-a", "other-token", sessionBase); !errors.Is(err, impl.ErrRotationDone) {
		t.Fatalf("second new token error = %v, want ErrRotationDone", err)
	}
}

func TestCompleteRefreshPublishesRotation(t *testing.T) {
	f := newFlight(t)
	registerToken(t, f, "fam", "tok-a", sessionBase)
	beginRefresh(t, f, "tok-a", "req-a", sessionBase)
	rotateToken(t, f, "tok-a", "req-a", "new-token", sessionBase)
	rotation := completeRefresh(t, f, "tok-a", "req-a", sessionBase.Add(time.Second))
	if !rotation.Published || rotation.NewToken != "new-token" {
		t.Fatalf("rotation = %+v, want published new-token", rotation)
	}
	if !rotation.GraceUntil.Equal(sessionBase.Add(3 * time.Second)) {
		t.Fatalf("grace until = %v, want %v", rotation.GraceUntil, sessionBase.Add(3*time.Second))
	}
	old, ok := f.TokenState("tok-a")
	if !ok || old.State != impl.TokenRotated || old.RotationID != rotation.RotationID {
		t.Fatalf("old token = %+v, want rotated with rotation id", old)
	}
	fresh, ok := f.TokenState("new-token")
	if !ok || fresh.State != impl.TokenValid || fresh.FamilyID != "fam" {
		t.Fatalf("new token = %+v, want valid in fam", fresh)
	}
	if got := len(f.FamilyTokens("fam")); got != 2 {
		t.Fatalf("family token count = %d, want 2", got)
	}
}

func TestCompleteRefreshRequiresRotatedToken(t *testing.T) {
	f := newFlight(t)
	registerToken(t, f, "fam", "tok-a", sessionBase)
	beginRefresh(t, f, "tok-a", "req-a", sessionBase)
	if _, err := f.CompleteRefresh("tok-a", "req-a", sessionBase.Add(time.Second)); !errors.Is(err, impl.ErrRotationMissing) {
		t.Fatalf("complete before rotate error = %v, want ErrRotationMissing", err)
	}
	rotateToken(t, f, "tok-a", "req-a", "new-token", sessionBase)
	if _, err := f.CompleteRefresh("tok-a", "req-b", sessionBase.Add(time.Second)); !errors.Is(err, impl.ErrNotExecutor) {
		t.Fatalf("complete by non executor error = %v, want ErrNotExecutor", err)
	}
}

func TestReturnRotatedWithinGraceReturnsSameToken(t *testing.T) {
	f := newFlight(t)
	registerToken(t, f, "fam", "tok-a", sessionBase)
	rotation := publishedRotation(t, f, "tok-a")
	first, err := f.ReturnRotated("tok-a", "req-b", sessionBase.Add(2*time.Second))
	if err != nil {
		t.Fatalf("ReturnRotated failed: %v", err)
	}
	second, err := f.ReturnRotated("tok-a", "req-c", sessionBase.Add(2*time.Second))
	if err != nil {
		t.Fatalf("repeated ReturnRotated failed: %v", err)
	}
	if first.NewToken != "new-token" || first.RotationID != rotation.RotationID {
		t.Fatalf("first returned rotation = %+v, want published new-token", first)
	}
	if second.NewToken != first.NewToken || second.RotationID != first.RotationID {
		t.Fatalf("second returned rotation = %+v, want same as %+v", second, first)
	}
	if got := len(f.FamilyTokens("fam")); got != 2 {
		t.Fatalf("family token count = %d, want 2 without a second rotation", got)
	}
}

func TestReturnRotatedBeyondGraceRejected(t *testing.T) {
	f := newFlight(t)
	registerToken(t, f, "fam", "tok-a", sessionBase)
	registerToken(t, f, "fam", "tok-b", sessionBase)
	publishedRotation(t, f, "tok-a")
	if _, err := f.ReturnRotated("tok-a", "req-b", sessionBase.Add(4*time.Second)); !errors.Is(err, impl.ErrGraceExpired) {
		t.Fatalf("outside grace return error = %v, want ErrGraceExpired", err)
	}
	if _, err := f.ReturnRotated("tok-b", "req-b", sessionBase.Add(time.Second)); !errors.Is(err, impl.ErrNotRotated) {
		t.Fatalf("return on valid token error = %v, want ErrNotRotated", err)
	}
}

func TestAllowGraceBoundary(t *testing.T) {
	f := newFlight(t)
	registerToken(t, f, "fam", "tok-a", sessionBase)
	registerToken(t, f, "fam", "tok-b", sessionBase)
	if f.AllowGrace("tok-a", sessionBase.Add(time.Second)) {
		t.Fatalf("grace active before publication")
	}
	publishedRotation(t, f, "tok-a")
	if !f.AllowGrace("tok-a", sessionBase.Add(3*time.Second)) {
		t.Fatalf("grace not active at the deadline")
	}
	if f.AllowGrace("tok-a", sessionBase.Add(3*time.Second+time.Nanosecond)) {
		t.Fatalf("grace active after the deadline")
	}
	if !f.AllowGrace("tok-a", sessionBase.Add(2*time.Second)) {
		t.Fatalf("grace not active inside the window")
	}
	if f.AllowGrace("tok-b", sessionBase.Add(2*time.Second)) {
		t.Fatalf("grace active for an unrotated token")
	}
}

func TestDetectReplayRevokesWholeFamily(t *testing.T) {
	f := newFlight(t)
	registerToken(t, f, "fam", "tok-a", sessionBase)
	publishedRotation(t, f, "tok-a")
	verdict, err := f.DetectReplay("tok-a", sessionBase.Add(5*time.Second))
	if err != nil {
		t.Fatalf("DetectReplay failed: %v", err)
	}
	if !verdict.Replay || !verdict.FamilyRevoked || verdict.FamilyID != "fam" {
		t.Fatalf("verdict = %+v, want replay with family revoked", verdict)
	}
	for _, token := range []string{"tok-a", "new-token"} {
		record, ok := f.TokenState(token)
		if !ok {
			t.Fatalf("token %q missing after replay", token)
		}
		if record.State != impl.TokenRevoked {
			t.Fatalf("token %q state = %q, want revoked", token, record.State)
		}
	}
	tokens := f.FamilyTokens("fam")
	if len(tokens) != 2 {
		t.Fatalf("family token count = %d, want 2", len(tokens))
	}
	for _, token := range tokens {
		if token.State != impl.TokenRevoked {
			t.Fatalf("family token %q state = %q, want revoked", token.Token, token.State)
		}
	}
}

func TestBeginRefreshOnExpiredOldTokenRejected(t *testing.T) {
	f := newFlight(t)
	registerToken(t, f, "fam", "tok-a", sessionBase)
	publishedRotation(t, f, "tok-a")
	if _, err := f.BeginRefresh("tok-a", "req-z", sessionBase.Add(5*time.Second)); !errors.Is(err, impl.ErrTokenReplay) {
		t.Fatalf("expired old token error = %v, want ErrTokenReplay", err)
	}
	fresh, ok := f.TokenState("new-token")
	if !ok || fresh.State != impl.TokenRevoked {
		t.Fatalf("family new token = %+v, want revoked after replay", fresh)
	}
	if _, err := f.BeginRefresh("new-token", "req-y", sessionBase.Add(5*time.Second)); !errors.Is(err, impl.ErrTokenRevoked) {
		t.Fatalf("revoked token error = %v, want ErrTokenRevoked", err)
	}
}

func TestRotationByRequestIDReturnsPublishedResult(t *testing.T) {
	f := newFlight(t)
	registerToken(t, f, "fam", "tok-a", sessionBase)
	first := beginRefresh(t, f, "tok-a", "req-a", sessionBase)
	joined := beginRefresh(t, f, "tok-a", "req-b", sessionBase)
	if joined.RotationID != first.RotationID {
		t.Fatalf("joined rotation = %q, want %q", joined.RotationID, first.RotationID)
	}
	rotateToken(t, f, "tok-a", "req-a", "new-token", sessionBase)
	completeRefresh(t, f, "tok-a", "req-a", sessionBase.Add(time.Second))
	rotation, ok := f.RotationByRequest("req-b")
	if !ok {
		t.Fatalf("rotation by joined request missing")
	}
	if rotation.NewToken != "new-token" || rotation.RotationID != first.RotationID {
		t.Fatalf("rotation by request = %+v, want shared new-token", rotation)
	}
	if _, ok := f.RotationByRequest("req-a"); !ok {
		t.Fatalf("rotation by executor request missing")
	}
	if _, ok := f.RotationByRequest("req-missing"); ok {
		t.Fatalf("unknown request unexpectedly has a rotation")
	}
}

func TestConcurrentBeginRefreshSingleExecutor(t *testing.T) {
	f := newFlight(t)
	registerToken(t, f, "fam", "tok-a", sessionBase)
	const workers = 20
	type result struct {
		ticket impl.RefreshTicket
		err    error
	}
	results := make(chan result, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			ticket, err := f.BeginRefresh("tok-a", fmt.Sprintf("req-%d", n), sessionBase)
			results <- result{ticket: ticket, err: err}
		}(i)
	}
	wg.Wait()
	close(results)
	executors := 0
	executorRequest := ""
	rotationID := ""
	for item := range results {
		if item.err != nil {
			t.Fatalf("concurrent BeginRefresh failed: %v", item.err)
		}
		if item.ticket.Executor {
			executors++
			executorRequest = item.ticket.RequestID
		}
		if rotationID == "" {
			rotationID = item.ticket.RotationID
		}
		if item.ticket.RotationID != rotationID {
			t.Fatalf("rotation id = %q, want %q", item.ticket.RotationID, rotationID)
		}
	}
	if executors != 1 || executorRequest == "" {
		t.Fatalf("executor count = %d request = %q, want exactly one", executors, executorRequest)
	}
	rotateToken(t, f, "tok-a", executorRequest, "new-token", sessionBase)
	completeRefresh(t, f, "tok-a", executorRequest, sessionBase.Add(time.Second))
	for i := 0; i < workers; i++ {
		rotation, err := f.ReturnRotated("tok-a", fmt.Sprintf("req-%d", i), sessionBase.Add(time.Second))
		if err != nil {
			t.Fatalf("ReturnRotated(req-%d) failed: %v", i, err)
		}
		if rotation.NewToken != "new-token" {
			t.Fatalf("ReturnRotated(req-%d) new token = %q, want new-token", i, rotation.NewToken)
		}
	}
	tokens := f.FamilyTokens("fam")
	if len(tokens) != 2 {
		t.Fatalf("family token count = %d, want one old and one new token", len(tokens))
	}
	valid := 0
	for _, token := range tokens {
		if token.State == impl.TokenValid {
			valid++
		}
	}
	if valid != 1 {
		t.Fatalf("valid token count = %d, want 1", valid)
	}
}
