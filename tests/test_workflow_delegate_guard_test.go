package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-workflow-02"
)

func mustGuard(t *testing.T) *impl.WorkflowDelegateGuard {
	t.Helper()
	return impl.NewWorkflowDelegateGuard()
}

func mustSubmit(t *testing.T, g *impl.WorkflowDelegateGuard, todoID, approver string, at int64) impl.Todo {
	t.Helper()
	todo, err := g.Submit(todoID, approver, at)
	if err != nil {
		t.Fatalf("submit %s: %v", todoID, err)
	}
	return todo
}

func mustGrant(t *testing.T, g *impl.WorkflowDelegateGuard, principal, agent string, expiresAt int64) impl.ProxyGrant {
	t.Helper()
	grant, err := g.GrantProxy(principal, agent, expiresAt)
	if err != nil {
		t.Fatalf("grant %s->%s: %v", principal, agent, err)
	}
	return grant
}

func TestSubmitRejectsInvalidTodo(t *testing.T) {
	g := mustGuard(t)
	if _, err := g.Submit("", "alice", 100); !errors.Is(err, impl.ErrInvalidTodo) {
		t.Fatalf("want ErrInvalidTodo for empty id, got %v", err)
	}
	if _, err := g.Submit("t-1", "", 100); !errors.Is(err, impl.ErrInvalidTodo) {
		t.Fatalf("want ErrInvalidTodo for empty approver, got %v", err)
	}
	if _, err := g.Submit("t-1", "alice", 0); !errors.Is(err, impl.ErrInvalidTodo) {
		t.Fatalf("want ErrInvalidTodo for zero time, got %v", err)
	}
	mustSubmit(t, g, "t-1", "alice", 100)
	if _, err := g.Submit("t-1", "alice", 200); !errors.Is(err, impl.ErrDuplicateTodo) {
		t.Fatalf("want ErrDuplicateTodo, got %v", err)
	}
}

func TestSubmitCreatesPendingTodo(t *testing.T) {
	g := mustGuard(t)
	todo := mustSubmit(t, g, "t-1", "alice", 100)
	if todo.TodoID != "t-1" || todo.Assignee != "alice" || todo.Status != impl.TodoPending || todo.Mode != impl.ModeDirect {
		t.Fatalf("todo = %+v", todo)
	}
	if todo.Decision != "" || len(todo.Notes) != 0 {
		t.Fatalf("fresh todo = %+v", todo)
	}
	got, err := g.Todo("t-1")
	if err != nil {
		t.Fatalf("todo lookup: %v", err)
	}
	if !reflect.DeepEqual(got, todo) {
		t.Fatalf("lookup = %+v, want %+v", got, todo)
	}
	if _, err := g.Todo("missing"); !errors.Is(err, impl.ErrTodoUnknown) {
		t.Fatalf("want ErrTodoUnknown, got %v", err)
	}
}

func TestDecideRecordsDirectDecision(t *testing.T) {
	g := mustGuard(t)
	mustSubmit(t, g, "t-1", "alice", 100)
	dec, err := g.Decide("t-1", "alice", "approve", 200)
	if err != nil {
		t.Fatalf("decide: %v", err)
	}
	if dec.TodoID != "t-1" || dec.Decision != "approve" || dec.Principal != "alice" || dec.Agent != "" || dec.Via != impl.ViaDirect || dec.SignedAt != 200 {
		t.Fatalf("decision = %+v", dec)
	}
	todo, err := g.Todo("t-1")
	if err != nil {
		t.Fatalf("todo: %v", err)
	}
	if todo.Status != impl.TodoDecided || todo.Decision != "approve" {
		t.Fatalf("todo after decision = %+v", todo)
	}
	if _, err := g.Decide("t-1", "alice", "reject", 300); !errors.Is(err, impl.ErrTodoDecided) {
		t.Fatalf("want ErrTodoDecided, got %v", err)
	}
}

func TestDecideRejectsNonAssignee(t *testing.T) {
	g := mustGuard(t)
	mustSubmit(t, g, "t-1", "alice", 100)
	if _, err := g.Decide("t-1", "bob", "approve", 200); !errors.Is(err, impl.ErrNotAssignee) {
		t.Fatalf("want ErrNotAssignee, got %v", err)
	}
	if _, err := g.Decide("t-1", "alice", "", 200); !errors.Is(err, impl.ErrInvalidDecision) {
		t.Fatalf("want ErrInvalidDecision, got %v", err)
	}
	todo, err := g.Todo("t-1")
	if err != nil {
		t.Fatalf("todo: %v", err)
	}
	if todo.Status != impl.TodoPending || todo.Decision != "" {
		t.Fatalf("failed decisions must not change the todo: %+v", todo)
	}
}

func TestTransferMovesTodoPermanently(t *testing.T) {
	g := mustGuard(t)
	mustSubmit(t, g, "t-1", "alice", 100)
	moved, err := g.Transfer("t-1", "alice", "bob", 200)
	if err != nil {
		t.Fatalf("transfer: %v", err)
	}
	if moved.Assignee != "bob" || moved.Mode != impl.ModeTransferred || moved.Status != impl.TodoPending {
		t.Fatalf("todo after transfer = %+v", moved)
	}
	if _, err := g.Decide("t-1", "alice", "approve", 300); !errors.Is(err, impl.ErrNotAssignee) {
		t.Fatalf("original approver must lose the todo, got %v", err)
	}
	dec, err := g.Decide("t-1", "bob", "approve", 400)
	if err != nil {
		t.Fatalf("decide by new assignee: %v", err)
	}
	if dec.Principal != "bob" || dec.Via != impl.ViaDirect {
		t.Fatalf("decision = %+v", dec)
	}
}

func TestTransferRejectsDecidedOrNonOwner(t *testing.T) {
	g := mustGuard(t)
	mustSubmit(t, g, "t-1", "alice", 100)
	if _, err := g.Transfer("t-1", "bob", "carol", 200); !errors.Is(err, impl.ErrNotAssignee) {
		t.Fatalf("want ErrNotAssignee, got %v", err)
	}
	if _, err := g.Transfer("t-1", "alice", "", 200); !errors.Is(err, impl.ErrInvalidTodo) {
		t.Fatalf("want ErrInvalidTodo, got %v", err)
	}
	if _, err := g.Decide("t-1", "alice", "approve", 300); err != nil {
		t.Fatalf("decide: %v", err)
	}
	if _, err := g.Transfer("t-1", "alice", "bob", 400); !errors.Is(err, impl.ErrTodoDecided) {
		t.Fatalf("want ErrTodoDecided, got %v", err)
	}
	if _, err := g.Transfer("missing", "alice", "bob", 400); !errors.Is(err, impl.ErrTodoUnknown) {
		t.Fatalf("want ErrTodoUnknown, got %v", err)
	}
}

func TestGrantProxyRejectsInvalidGrant(t *testing.T) {
	g := mustGuard(t)
	if _, err := g.GrantProxy("", "bob", 1000); !errors.Is(err, impl.ErrInvalidGrant) {
		t.Fatalf("want ErrInvalidGrant for empty principal, got %v", err)
	}
	if _, err := g.GrantProxy("alice", "", 1000); !errors.Is(err, impl.ErrInvalidGrant) {
		t.Fatalf("want ErrInvalidGrant for empty agent, got %v", err)
	}
	if _, err := g.GrantProxy("alice", "bob", 0); !errors.Is(err, impl.ErrInvalidGrant) {
		t.Fatalf("want ErrInvalidGrant for zero expiry, got %v", err)
	}
	first := mustGrant(t, g, "alice", "bob", 1000)
	if first.GrantID == "" || first.Principal != "alice" || first.Agent != "bob" || first.ExpiresAt != 1000 || first.Status != impl.GrantActive {
		t.Fatalf("grant = %+v", first)
	}
	if _, err := g.GrantProxy("alice", "carol", 2000); !errors.Is(err, impl.ErrProxyExists) {
		t.Fatalf("want ErrProxyExists, got %v", err)
	}
	if got := len(g.Grants("alice")); got != 1 {
		t.Fatalf("want 1 grant, got %d", got)
	}
}

func TestActAsProxyRecordsDualSign(t *testing.T) {
	g := mustGuard(t)
	mustSubmit(t, g, "t-1", "alice", 100)
	mustGrant(t, g, "alice", "bob", 1000)
	dec, err := g.ActAsProxy("t-1", "bob", "approve", 500)
	if err != nil {
		t.Fatalf("act as proxy: %v", err)
	}
	if dec.Principal != "alice" || dec.Agent != "bob" || dec.Via != impl.ViaProxy {
		t.Fatalf("proxy decision must carry both signers: %+v", dec)
	}
	if dec.Decision != "approve" || dec.SignedAt != 500 || dec.TodoID != "t-1" {
		t.Fatalf("proxy decision = %+v", dec)
	}
	todo, err := g.Todo("t-1")
	if err != nil {
		t.Fatalf("todo: %v", err)
	}
	if todo.Status != impl.TodoDecided || todo.Decision != "approve" || todo.Mode != impl.ModeProxied {
		t.Fatalf("todo after proxy decision = %+v", todo)
	}
	explained, err := g.ExplainSigner("t-1")
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	if !reflect.DeepEqual(explained, dec) {
		t.Fatalf("explained = %+v, want %+v", explained, dec)
	}
}

func TestActAsProxyRejectsExpiredGrant(t *testing.T) {
	g := mustGuard(t)
	mustSubmit(t, g, "t-1", "alice", 100)
	mustGrant(t, g, "alice", "bob", 1000)
	if _, err := g.ActAsProxy("t-1", "bob", "approve", 1000); !errors.Is(err, impl.ErrProxyExpired) {
		t.Fatalf("want ErrProxyExpired, got %v", err)
	}
	todo, err := g.Todo("t-1")
	if err != nil {
		t.Fatalf("todo: %v", err)
	}
	if todo.Status != impl.TodoPending || todo.Decision != "" {
		t.Fatalf("expired proxy must not decide the todo: %+v", todo)
	}
}

func TestActAsProxyRejectsWithoutGrant(t *testing.T) {
	g := mustGuard(t)
	mustSubmit(t, g, "t-1", "alice", 100)
	mustSubmit(t, g, "t-2", "carol", 100)
	mustGrant(t, g, "carol", "dave", 1000)
	if _, err := g.ActAsProxy("t-1", "bob", "approve", 200); !errors.Is(err, impl.ErrNoProxy) {
		t.Fatalf("want ErrNoProxy for stranger, got %v", err)
	}
	if _, err := g.ActAsProxy("t-1", "dave", "approve", 200); !errors.Is(err, impl.ErrNoProxy) {
		t.Fatalf("want ErrNoProxy for other principal's agent, got %v", err)
	}
}

func TestRevokeProxyRejectsFurtherDecisions(t *testing.T) {
	g := mustGuard(t)
	mustSubmit(t, g, "t-1", "alice", 100)
	grant := mustGrant(t, g, "alice", "bob", 1000)
	if err := g.RevokeProxy(grant.GrantID, 300); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if _, err := g.ActAsProxy("t-1", "bob", "approve", 400); !errors.Is(err, impl.ErrProxyRevoked) {
		t.Fatalf("want ErrProxyRevoked, got %v", err)
	}
	if err := g.RevokeProxy(grant.GrantID, 500); !errors.Is(err, impl.ErrGrantState) {
		t.Fatalf("want ErrGrantState, got %v", err)
	}
	if err := g.RevokeProxy("missing", 500); !errors.Is(err, impl.ErrGrantUnknown) {
		t.Fatalf("want ErrGrantUnknown, got %v", err)
	}
	if _, ok := g.ActiveGrant("alice", 600); ok {
		t.Fatalf("revoked grant must not be active")
	}
}

func TestReclaimOnExpiryReturnsTodoToPrincipal(t *testing.T) {
	g := mustGuard(t)
	mustSubmit(t, g, "t-1", "alice", 100)
	mustGrant(t, g, "alice", "bob", 1000)
	if got := g.ListProxied("alice"); len(got) != 1 || got[0].TodoID != "t-1" {
		t.Fatalf("proxied list = %+v", got)
	}
	reclaimed, err := g.ReclaimOnExpiry("alice", 1000)
	if err != nil {
		t.Fatalf("reclaim: %v", err)
	}
	if len(reclaimed) != 1 || reclaimed[0] != "t-1" {
		t.Fatalf("reclaimed = %v", reclaimed)
	}
	todo, err := g.Todo("t-1")
	if err != nil {
		t.Fatalf("todo: %v", err)
	}
	if todo.Assignee != "alice" || todo.Status != impl.TodoPending || todo.Mode != impl.ModeDirect || todo.Decision != "" {
		t.Fatalf("todo after reclaim = %+v", todo)
	}
	if got := g.ListProxied("alice"); len(got) != 0 {
		t.Fatalf("proxied list after reclaim = %+v", got)
	}
	if _, err := g.ActAsProxy("t-1", "bob", "approve", 1100); !errors.Is(err, impl.ErrProxyExpired) {
		t.Fatalf("want ErrProxyExpired after reclaim, got %v", err)
	}
}

func TestRejectChainRefusesProxyTransfer(t *testing.T) {
	g := mustGuard(t)
	mustSubmit(t, g, "t-1", "alice", 100)
	mustGrant(t, g, "alice", "bob", 1000)
	if err := g.RejectChain("t-1", "bob", "carol", 300); !errors.Is(err, impl.ErrProxyChain) {
		t.Fatalf("want ErrProxyChain, got %v", err)
	}
	if err := g.RejectChain("t-1", "alice", "carol", 300); !errors.Is(err, impl.ErrNoProxy) {
		t.Fatalf("want ErrNoProxy for non-agent, got %v", err)
	}
}

func TestAnnotateRequiresActiveProxy(t *testing.T) {
	g := mustGuard(t)
	mustSubmit(t, g, "t-1", "alice", 100)
	mustGrant(t, g, "alice", "bob", 1000)
	if err := g.Annotate("t-1", "bob", "等待补充发票", 200); err != nil {
		t.Fatalf("annotate: %v", err)
	}
	if err := g.Annotate("t-1", "bob", "已电话确认", 300); err != nil {
		t.Fatalf("annotate again: %v", err)
	}
	todo, err := g.Todo("t-1")
	if err != nil {
		t.Fatalf("todo: %v", err)
	}
	if len(todo.Notes) != 2 || todo.Notes[0] != "等待补充发票" || todo.Notes[1] != "已电话确认" {
		t.Fatalf("notes = %+v", todo.Notes)
	}
	if err := g.Annotate("t-1", "carol", "越权意见", 400); !errors.Is(err, impl.ErrNoProxy) {
		t.Fatalf("want ErrNoProxy, got %v", err)
	}
	if err := g.Annotate("t-1", "bob", "", 400); !errors.Is(err, impl.ErrInvalidNote) {
		t.Fatalf("want ErrInvalidNote, got %v", err)
	}
}

func TestConcurrentActAsProxyOnlyOneDecision(t *testing.T) {
	g := mustGuard(t)
	mustSubmit(t, g, "t-1", "alice", 100)
	mustGrant(t, g, "alice", "bob", 10000)
	var mu sync.Mutex
	ok, decided := 0, 0
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			_, err := g.ActAsProxy("t-1", "bob", "approve", int64(200+w))
			mu.Lock()
			switch {
			case err == nil:
				ok++
			case errors.Is(err, impl.ErrTodoDecided):
				decided++
			}
			mu.Unlock()
		}(w)
	}
	wg.Wait()
	if ok != 1 || decided != 7 {
		t.Fatalf("want 1 decision and 7 rejections, got %d and %d", ok, decided)
	}
	dec, err := g.ExplainSigner("t-1")
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	if dec.Principal != "alice" || dec.Agent != "bob" || dec.Decision != "approve" {
		t.Fatalf("decision = %+v", dec)
	}
	if dec.SignedAt < 200 || dec.SignedAt > 207 {
		t.Fatalf("signed at %d out of range", dec.SignedAt)
	}
}
