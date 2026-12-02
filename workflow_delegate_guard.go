package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
	ErrInvalidTodo     = errors.New("invalid todo parameters")
	ErrDuplicateTodo   = errors.New("todo already exists")
	ErrTodoUnknown     = errors.New("todo not found")
	ErrTodoDecided     = errors.New("todo already decided")
	ErrNotAssignee     = errors.New("actor is not the current assignee")
	ErrInvalidGrant    = errors.New("invalid proxy grant")
	ErrGrantUnknown    = errors.New("proxy grant not found")
	ErrProxyExists     = errors.New("an active proxy grant already exists")
	ErrNoProxy         = errors.New("no proxy grant covers this todo")
	ErrProxyExpired    = errors.New("proxy grant has expired")
	ErrProxyRevoked    = errors.New("proxy grant has been revoked")
	ErrProxyChain      = errors.New("proxy may not transfer the todo again")
	ErrNotDecided      = errors.New("todo has no decision yet")
	ErrInvalidDecision = errors.New("invalid decision")
	ErrInvalidNote     = errors.New("invalid proxy note")
	ErrGrantState      = errors.New("grant state does not allow this operation")
)

const (
	TodoPending = "pending"
	TodoDecided = "decided"

	ModeDirect      = "direct"
	ModeTransferred = "transferred"
	ModeProxied     = "proxied"

	GrantActive  = "active"
	GrantExpired = "expired"
	GrantRevoked = "revoked"

	ViaDirect = "direct"
	ViaProxy  = "proxy"
)

// Todo 是一条审批待办。
type Todo struct {
	TodoID   string
	Assignee string
	Status   string
	Mode     string
	Decision string
	Notes    []string
}

// ProxyGrant 是一张代理凭据。
type ProxyGrant struct {
	GrantID   string
	Principal string
	Agent     string
	ExpiresAt int64
	Status    string
}

// Decision 是一条审批决定及其签署人。
type Decision struct {
	TodoID    string
	Decision  string
	Principal string
	Agent     string
	Via       string
	SignedAt  int64
}

type todoRecord struct {
	todo         Todo
	decision     Decision
	decided      bool
	proxyGrantID string
}

type grantRecord struct {
	grant     ProxyGrant
	reclaimed bool
}

// WorkflowDelegateGuard 区分永久转签与临时代理。
type WorkflowDelegateGuard struct {
	mu                sync.RWMutex
	todos             map[string]*todoRecord
	grants            map[string]*grantRecord
	grantsByPrincipal map[string][]*grantRecord
	nextGrantID       int64
}

// NewWorkflowDelegateGuard 建立审批委派守卫。
func NewWorkflowDelegateGuard() *WorkflowDelegateGuard {
	return &WorkflowDelegateGuard{
		todos:             make(map[string]*todoRecord),
		grants:            make(map[string]*grantRecord),
		grantsByPrincipal: make(map[string][]*grantRecord),
	}
}

func cloneTodo(todo Todo) Todo {
	if len(todo.Notes) > 0 {
		todo.Notes = append([]string(nil), todo.Notes...)
	}
	return todo
}

func (g *WorkflowDelegateGuard) latestGrantLocked(principal, agent string) *grantRecord {
	records := g.grantsByPrincipal[principal]
	for i := len(records) - 1; i >= 0; i-- {
		if records[i].grant.Agent == agent {
			return records[i]
		}
	}
	return nil
}

func (g *WorkflowDelegateGuard) activeGrantLocked(principal string, at int64) *grantRecord {
	records := g.grantsByPrincipal[principal]
	for i := len(records) - 1; i >= 0; i-- {
		record := records[i]
		if record.grant.Status != GrantActive {
			continue
		}
		if at >= record.grant.ExpiresAt {
			record.grant.Status = GrantExpired
			continue
		}
		return record
	}
	return nil
}

func (g *WorkflowDelegateGuard) grantStateForTodoLocked(todo *todoRecord, agent string, at int64) (*grantRecord, error) {
	grant := g.latestGrantLocked(todo.todo.Assignee, agent)
	if grant == nil {
		return nil, ErrNoProxy
	}
	switch grant.grant.Status {
	case GrantRevoked:
		return nil, ErrProxyRevoked
	case GrantExpired:
		return nil, ErrProxyExpired
	}
	if at >= grant.grant.ExpiresAt {
		grant.grant.Status = GrantExpired
		return nil, ErrProxyExpired
	}
	return grant, nil
}

// Submit 建立一条待办。
func (g *WorkflowDelegateGuard) Submit(todoID, approver string, at int64) (Todo, error) {
	if todoID == "" || approver == "" || at <= 0 {
		return Todo{}, ErrInvalidTodo
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, exists := g.todos[todoID]; exists {
		return Todo{}, ErrDuplicateTodo
	}

	record := &todoRecord{
		todo: Todo{
			TodoID:   todoID,
			Assignee: approver,
			Status:   TodoPending,
			Mode:     ModeDirect,
		},
	}
	if grant := g.activeGrantLocked(approver, at); grant != nil {
		record.proxyGrantID = grant.grant.GrantID
	}
	g.todos[todoID] = record
	return cloneTodo(record.todo), nil
}

// Transfer 把待办永久移交给另一个人。
func (g *WorkflowDelegateGuard) Transfer(todoID, from, to string, at int64) (Todo, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, ok := g.todos[todoID]
	if !ok {
		return Todo{}, ErrTodoUnknown
	}
	if record.decided {
		return Todo{}, ErrTodoDecided
	}
	if record.todo.Assignee != from {
		return Todo{}, ErrNotAssignee
	}
	if to == "" || at <= 0 {
		return Todo{}, ErrInvalidTodo
	}

	record.todo.Assignee = to
	record.todo.Mode = ModeTransferred
	record.proxyGrantID = ""
	return cloneTodo(record.todo), nil
}

// GrantProxy 签发一张绑定绝对到期时刻的代理凭据。
func (g *WorkflowDelegateGuard) GrantProxy(principal, agent string, expiresAt int64) (ProxyGrant, error) {
	if principal == "" || agent == "" || expiresAt <= 0 {
		return ProxyGrant{}, ErrInvalidGrant
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	for _, record := range g.grantsByPrincipal[principal] {
		if record.grant.Status == GrantActive {
			return ProxyGrant{}, ErrProxyExists
		}
	}

	g.nextGrantID++
	grant := &grantRecord{
		grant: ProxyGrant{
			GrantID:   fmt.Sprintf("grant-%d", g.nextGrantID),
			Principal: principal,
			Agent:     agent,
			ExpiresAt: expiresAt,
			Status:    GrantActive,
		},
	}
	g.grants[grant.grant.GrantID] = grant
	g.grantsByPrincipal[principal] = append(g.grantsByPrincipal[principal], grant)

	for _, todo := range g.todos {
		if todo.decided || todo.todo.Assignee != principal {
			continue
		}
		todo.todo.Mode = ModeProxied
		todo.proxyGrantID = grant.grant.GrantID
	}

	return grant.grant, nil
}

// ActAsProxy 由代理人在凭据有效期内处理待办。
func (g *WorkflowDelegateGuard) ActAsProxy(todoID, agent, decision string, at int64) (Decision, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, ok := g.todos[todoID]
	if !ok {
		return Decision{}, ErrTodoUnknown
	}
	if record.decided {
		return Decision{}, ErrTodoDecided
	}
	grant, err := g.grantStateForTodoLocked(record, agent, at)
	if err != nil {
		return Decision{}, err
	}
	if decision == "" {
		return Decision{}, ErrInvalidDecision
	}

	record.decided = true
	record.todo.Status = TodoDecided
	record.todo.Decision = decision
	record.todo.Mode = ModeProxied
	record.proxyGrantID = grant.grant.GrantID
	record.decision = Decision{
		TodoID:    todoID,
		Decision:  decision,
		Principal: record.todo.Assignee,
		Agent:     agent,
		Via:       ViaProxy,
		SignedAt:  at,
	}
	return record.decision, nil
}

// Decide 由当前审批人直接做出决定。
func (g *WorkflowDelegateGuard) Decide(todoID, approver, decision string, at int64) (Decision, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, ok := g.todos[todoID]
	if !ok {
		return Decision{}, ErrTodoUnknown
	}
	if record.decided {
		return Decision{}, ErrTodoDecided
	}
	if record.todo.Assignee != approver {
		return Decision{}, ErrNotAssignee
	}
	if decision == "" {
		return Decision{}, ErrInvalidDecision
	}

	record.decided = true
	record.todo.Status = TodoDecided
	record.todo.Decision = decision
	if record.proxyGrantID != "" {
		record.todo.Mode = ModeDirect
		record.proxyGrantID = ""
	}
	record.decision = Decision{
		TodoID:    todoID,
		Decision:  decision,
		Principal: approver,
		Via:       ViaDirect,
		SignedAt:  at,
	}
	return record.decision, nil
}

// RevokeProxy 撤销一张代理凭据。
func (g *WorkflowDelegateGuard) RevokeProxy(grantID string, at int64) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, ok := g.grants[grantID]
	if !ok {
		return ErrGrantUnknown
	}
	if record.grant.Status != GrantActive {
		return ErrGrantState
	}
	if at >= record.grant.ExpiresAt {
		record.grant.Status = GrantExpired
		return ErrGrantState
	}

	record.grant.Status = GrantRevoked
	for _, todo := range g.todos {
		if todo.decided || todo.proxyGrantID != grantID {
			continue
		}
		todo.todo.Mode = ModeDirect
		todo.proxyGrantID = ""
	}
	return nil
}

// ListProxied 列出某位被代理人名下正在被代理的待办。
func (g *WorkflowDelegateGuard) ListProxied(principal string) []Todo {
	g.mu.Lock()
	defer g.mu.Unlock()

	grant := g.activeGrantLocked(principal, 0)
	if grant == nil {
		return []Todo{}
	}

	todos := make([]Todo, 0)
	for _, record := range g.todos {
		if record.todo.Status != TodoPending || record.todo.Assignee != principal {
			continue
		}
		todos = append(todos, cloneTodo(record.todo))
	}
	sort.Slice(todos, func(i, j int) bool {
		return todos[i].TodoID < todos[j].TodoID
	})
	return todos
}

// ReclaimOnExpiry 把到期未处理的待办收回被代理人。
func (g *WorkflowDelegateGuard) ReclaimOnExpiry(principal string, at int64) ([]string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	reclaimed := make(map[string]struct{})
	for _, grant := range g.grantsByPrincipal[principal] {
		if grant.reclaimed || grant.grant.ExpiresAt > at {
			continue
		}
		if grant.grant.Status == GrantRevoked {
			continue
		}

		if grant.grant.Status == GrantActive {
			grant.grant.Status = GrantExpired
		}
		grant.reclaimed = true

		for todoID, todo := range g.todos {
			if todo.decided || todo.proxyGrantID != grant.grant.GrantID {
				continue
			}
			todo.todo.Assignee = principal
			todo.todo.Status = TodoPending
			todo.todo.Mode = ModeDirect
			todo.proxyGrantID = ""
			reclaimed[todoID] = struct{}{}
		}
	}

	ids := make([]string, 0, len(reclaimed))
	for todoID := range reclaimed {
		ids = append(ids, todoID)
	}
	sort.Strings(ids)
	return ids, nil
}

// ExplainSigner 返回某条待办的决定及其签署人。
func (g *WorkflowDelegateGuard) ExplainSigner(todoID string) (Decision, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	record, ok := g.todos[todoID]
	if !ok {
		return Decision{}, ErrTodoUnknown
	}
	if !record.decided {
		return Decision{}, ErrNotDecided
	}
	return record.decision, nil
}

// RejectChain 拒绝代理人把待办再转签给第三人。
func (g *WorkflowDelegateGuard) RejectChain(todoID, agent, to string, at int64) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, ok := g.todos[todoID]
	if !ok {
		return ErrTodoUnknown
	}
	if _, err := g.grantStateForTodoLocked(record, agent, at); err != nil {
		return err
	}
	return ErrProxyChain
}

// Annotate 由代理人在待办上追加一条处理意见。
func (g *WorkflowDelegateGuard) Annotate(todoID, agent, text string, at int64) error {
	if text == "" {
		return ErrInvalidNote
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	record, ok := g.todos[todoID]
	if !ok {
		return ErrTodoUnknown
	}
	if record.decided {
		return ErrTodoDecided
	}
	if _, err := g.grantStateForTodoLocked(record, agent, at); err != nil {
		return err
	}

	record.todo.Notes = append(record.todo.Notes, text)
	return nil
}

// Grants 返回某位被代理人的全部代理凭据。
func (g *WorkflowDelegateGuard) Grants(principal string) []ProxyGrant {
	g.mu.RLock()
	defer g.mu.RUnlock()

	records := g.grantsByPrincipal[principal]
	grants := make([]ProxyGrant, 0, len(records))
	for _, record := range records {
		grants = append(grants, record.grant)
	}
	return grants
}

// ActiveGrant 返回某位被代理人在指定时刻有效的代理凭据。
func (g *WorkflowDelegateGuard) ActiveGrant(principal string, at int64) (ProxyGrant, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	record := g.activeGrantLocked(principal, at)
	if record == nil {
		return ProxyGrant{}, false
	}
	return record.grant, true
}

// Todo 返回一条待办。
func (g *WorkflowDelegateGuard) Todo(todoID string) (Todo, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	record, ok := g.todos[todoID]
	if !ok {
		return Todo{}, ErrTodoUnknown
	}
	return cloneTodo(record.todo), nil
}
