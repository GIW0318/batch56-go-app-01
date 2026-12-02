package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidOrderID  = errors.New("invalid order id")
	ErrInvalidDriverID = errors.New("invalid driver id")
	ErrInvalidTTL      = errors.New("invalid token ttl")
	ErrTokenNotFound   = errors.New("dispatch token not found")
	ErrTokenState      = errors.New("dispatch token state does not allow the operation")
	ErrOrderNotFound   = errors.New("order not found")
	ErrOrderCancelled  = errors.New("order already cancelled")
)

// Token states.
const (
	TokenActive     = "active"
	TokenConsumed   = "consumed"
	TokenSuperseded = "superseded"
	TokenExpired    = "expired"
)

// Order states.
const (
	OrderDispatched = "dispatched"
	OrderAccepted   = "accepted"
	OrderCancelled  = "cancelled"
)

// Accept reasons.
const (
	AcceptOK      = "accepted"
	AcceptAlready = "already_accepted"
	AcceptExpired = "token_expired"
	AcceptStale   = "stale_generation"
)

// Token is one dispatch token carrying the order generation it was issued for.
type Token struct {
	TokenID    string
	OrderID    string
	Generation int64
	ExpiresAt  int64
	State      string
}

// Acceptance is the single winning acceptance of one order.
type Acceptance struct {
	OrderID    string
	DriverID   string
	TokenID    string
	Generation int64
	AcceptedAt int64
}

// AcceptResult reports one acceptance attempt.
type AcceptResult struct {
	Accepted   bool
	Reason     string
	Generation int64
	Acceptance Acceptance
}

// OrderState is the dispatch state of one order.
type OrderState struct {
	OrderID       string
	State         string
	Generation    int64
	Cancellations int
	CurrentToken  string
}

// DispatchToken is the per-order dispatch board that issues and validates tokens.
type DispatchToken struct {
}

// NewDispatchBoard builds an empty dispatch board.
func NewDispatchBoard() *DispatchToken {
	return &DispatchToken{}
}

// IssueToken issues a new dispatch token for one order.
func (d *DispatchToken) IssueToken(orderID string, now, ttl int64) (Token, error) {
	return Token{}, errNotImplemented
}

// Accept records one driver acceptance with the current generation token.
func (d *DispatchToken) Accept(orderID, driverID, tokenID string, now int64) (AcceptResult, error) {
	return AcceptResult{}, errNotImplemented
}

// RejectStale records why a token outside the current generation was refused.
func (d *DispatchToken) RejectStale(orderID, tokenID string) (AcceptResult, error) {
	return AcceptResult{}, errNotImplemented
}

// ConsumeToken consumes the token of the winning acceptance.
func (d *DispatchToken) ConsumeToken(orderID, tokenID string) (Token, error) {
	return Token{}, errNotImplemented
}

// CancelOrder records a cancellation of one order.
func (d *DispatchToken) CancelOrder(orderID, reason string) (OrderState, error) {
	return OrderState{}, errNotImplemented
}

// CurrentGeneration returns the current dispatch generation of one order.
func (d *DispatchToken) CurrentGeneration(orderID string) (int64, error) {
	return 0, errNotImplemented
}

// ResultOf returns the single acceptance of one order.
func (d *DispatchToken) ResultOf(orderID string) (Acceptance, bool) {
	return Acceptance{}, false
}

// TokenOf returns a copy of the current token of one order.
func (d *DispatchToken) TokenOf(orderID string) (Token, error) {
	return Token{}, errNotImplemented
}

// OrderStateOf returns a copy of the dispatch state of one order.
func (d *DispatchToken) OrderStateOf(orderID string) (OrderState, error) {
	return OrderState{}, errNotImplemented
}

// DispatchCount returns how many tokens have been issued for one order.
func (d *DispatchToken) DispatchCount(orderID string) int {
	return 0
}
