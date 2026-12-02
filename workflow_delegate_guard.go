package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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

// WorkflowDelegateGuard 区分永久转签与临时代理。
type WorkflowDelegateGuard struct{}

// NewWorkflowDelegateGuard 建立审批委派守卫。
func NewWorkflowDelegateGuard() *WorkflowDelegateGuard { return &WorkflowDelegateGuard{} }

// Submit 建立一条待办。
func (g *WorkflowDelegateGuard) Submit(todoID, approver string, at int64) (Todo, error) {
	return Todo{}, errNotImplemented
}

// Transfer 把待办永久移交给另一个人。
func (g *WorkflowDelegateGuard) Transfer(todoID, from, to string, at int64) (Todo, error) {
	return Todo{}, errNotImplemented
}

// GrantProxy 签发一张绑定绝对到期时刻的代理凭据。
func (g *WorkflowDelegateGuard) GrantProxy(principal, agent string, expiresAt int64) (ProxyGrant, error) {
	return ProxyGrant{}, errNotImplemented
}

// ActAsProxy 由代理人在凭据有效期内处理待办。
func (g *WorkflowDelegateGuard) ActAsProxy(todoID, agent, decision string, at int64) (Decision, error) {
	return Decision{}, errNotImplemented
}

// Decide 由当前审批人直接做出决定。
func (g *WorkflowDelegateGuard) Decide(todoID, approver, decision string, at int64) (Decision, error) {
	return Decision{}, errNotImplemented
}

// RevokeProxy 撤销一张代理凭据。
func (g *WorkflowDelegateGuard) RevokeProxy(grantID string, at int64) error {
	return errNotImplemented
}

// ListProxied 列出某位被代理人名下正在被代理的待办。
func (g *WorkflowDelegateGuard) ListProxied(principal string) []Todo { return nil }

// ReclaimOnExpiry 把到期未处理的待办收回被代理人。
func (g *WorkflowDelegateGuard) ReclaimOnExpiry(principal string, at int64) ([]string, error) {
	return nil, errNotImplemented
}

// ExplainSigner 返回某条待办的决定及其签署人。
func (g *WorkflowDelegateGuard) ExplainSigner(todoID string) (Decision, error) {
	return Decision{}, errNotImplemented
}

// RejectChain 拒绝代理人把待办再转签给第三人。
func (g *WorkflowDelegateGuard) RejectChain(todoID, agent, to string, at int64) error {
	return errNotImplemented
}

// Annotate 由代理人在待办上追加一条处理意见。
func (g *WorkflowDelegateGuard) Annotate(todoID, agent, text string, at int64) error {
	return errNotImplemented
}

// Grants 返回某位被代理人的全部代理凭据。
func (g *WorkflowDelegateGuard) Grants(principal string) []ProxyGrant { return nil }

// ActiveGrant 返回某位被代理人在指定时刻有效的代理凭据。
func (g *WorkflowDelegateGuard) ActiveGrant(principal string, at int64) (ProxyGrant, bool) {
	return ProxyGrant{}, false
}

// Todo 返回一条待办。
func (g *WorkflowDelegateGuard) Todo(todoID string) (Todo, error) {
	return Todo{}, errNotImplemented
}
