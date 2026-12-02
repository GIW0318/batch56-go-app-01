package task

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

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

// CancelRecord is the separate cancellation ledger entry for one order.
type CancelRecord struct {
	OrderID    string
	Reason     string
	OccurredAt int64
	Generation int64
}

// StaleRecord is the separate stale-generation rejection ledger entry.
type StaleRecord struct {
	OrderID           string
	TokenID           string
	TokenGeneration   int64
	CurrentGeneration int64
}

// tokenRecord stores the public token copy plus internal consumption bookkeeping.
type tokenRecord struct {
	token         Token
	consumeMarked bool
}

// orderLedger holds the serial adjudication state of a single order.
type orderLedger struct {
	id            string
	generation    int64
	issued        int
	tokens        map[string]*tokenRecord
	currentID     string
	acceptance    *Acceptance
	cancelled     bool
	cancellations int
	cancelLog     []CancelRecord
	staleLog      []StaleRecord
}

// DispatchToken is the per-order dispatch board that issues and validates tokens.
// A single mutex serializes every adjudication of the board; all state of one
// order is therefore decided atomically, which guarantees one current token
// and at most one winning acceptance per order.
type DispatchToken struct {
	mu     sync.Mutex
	orders map[string]*orderLedger
	idSeq  uint64
}

// NewDispatchBoard builds an empty dispatch board.
func NewDispatchBoard() *DispatchToken {
	return &DispatchToken{orders: make(map[string]*orderLedger)}
}

// orderLocked returns the ledger of orderID, creating it on first issue.
// The caller must hold d.mu.
func (d *DispatchToken) orderLocked(orderID string) *orderLedger {
	if d.orders == nil {
		d.orders = make(map[string]*orderLedger)
	}
	order := d.orders[orderID]
	if order == nil {
		order = &orderLedger{
			id:     orderID,
			tokens: make(map[string]*tokenRecord),
		}
		d.orders[orderID] = order
	}
	return order
}

// stateCopy builds a value copy of the order state. Cancellation is terminal for
// the reported state and never rolls the generation counter back.
func (o *orderLedger) stateCopy() OrderState {
	state := OrderDispatched
	switch {
	case o.cancelled:
		state = OrderCancelled
	case o.acceptance != nil:
		state = OrderAccepted
	}
	return OrderState{
		OrderID:       o.id,
		State:         state,
		Generation:    o.generation,
		Cancellations: o.cancellations,
		CurrentToken:  o.currentID,
	}
}

func rejectedResult(reason string, generation int64, acceptance *Acceptance) AcceptResult {
	result := AcceptResult{
		Accepted:   false,
		Reason:     reason,
		Generation: generation,
	}
	if acceptance != nil {
		result.Acceptance = *acceptance
	}
	return result
}

// IssueToken issues a new dispatch token for one order. Every issue moves the
// order generation strictly forward; a still-active current token is superseded
// so that exactly one token is current at any moment.
func (d *DispatchToken) IssueToken(orderID string, now, ttl int64) (Token, error) {
	if orderID == "" {
		return Token{}, ErrInvalidOrderID
	}
	if ttl <= 0 {
		return Token{}, ErrInvalidTTL
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	order := d.orderLocked(orderID)

	if order.currentID != "" {
		if current := order.tokens[order.currentID]; current != nil && current.token.State == TokenActive {
			current.token.State = TokenSuperseded
		}
	}

	order.generation++
	d.idSeq++
	tokenID := fmt.Sprintf("tok-%s-g%d-%d", orderID, order.generation, d.idSeq)
	token := Token{
		TokenID:    tokenID,
		OrderID:    orderID,
		Generation: order.generation,
		ExpiresAt:  now + ttl,
		State:      TokenActive,
	}
	order.tokens[tokenID] = &tokenRecord{token: token}
	order.currentID = tokenID
	order.issued++

	return token, nil
}

// Accept records one driver acceptance with the current generation token.
// The first valid acceptance is the only winning one and is written once; the
// generation advances immediately and the winning token becomes consumed.
func (d *DispatchToken) Accept(orderID, driverID, tokenID string, now int64) (AcceptResult, error) {
	if driverID == "" {
		return AcceptResult{}, ErrInvalidDriverID
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	order := d.orders[orderID]
	if order == nil {
		return AcceptResult{}, ErrOrderNotFound
	}
	record := order.tokens[tokenID]
	if record == nil {
		return AcceptResult{}, ErrTokenNotFound
	}
	token := record.token

	// The unique winning acceptance is immutable. Repeating the exact winning
	// call returns the same result; any other attempt is already taken.
	if order.acceptance != nil {
		winner := *order.acceptance
		if winner.DriverID == driverID && winner.TokenID == tokenID {
			return AcceptResult{
				Accepted:   true,
				Reason:     AcceptOK,
				Generation: winner.Generation,
				Acceptance: winner,
			}, nil
		}
		return rejectedResult(AcceptAlready, winner.Generation, order.acceptance), nil
	}

	// Acceptance requires the token bound to the current generation and active.
	if tokenID != order.currentID || token.Generation != order.generation {
		return rejectedResult(AcceptAlready, token.Generation, nil), nil
	}

	// The boundary is inclusive: accept at exactly ExpiresAt is expired.
	if now >= token.ExpiresAt {
		if record.token.State == TokenActive {
			record.token.State = TokenExpired
		}
		return rejectedResult(AcceptExpired, token.Generation, nil), nil
	}

	if record.token.State != TokenActive {
		return rejectedResult(AcceptAlready, token.Generation, nil), nil
	}

	acceptance := Acceptance{
		OrderID:    orderID,
		DriverID:   driverID,
		TokenID:    tokenID,
		Generation: token.Generation,
		AcceptedAt: now,
	}
	order.acceptance = &acceptance
	record.token.State = TokenConsumed
	order.generation++

	return AcceptResult{
		Accepted:   true,
		Reason:     AcceptOK,
		Generation: acceptance.Generation,
		Acceptance: acceptance,
	}, nil
}

// RejectStale registers a refused old-generation token in the separate stale
// ledger and reports stale_generation. It never touches the winning acceptance.
func (d *DispatchToken) RejectStale(orderID, tokenID string) (AcceptResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	order := d.orders[orderID]
	if order == nil {
		return AcceptResult{}, ErrOrderNotFound
	}
	record := order.tokens[tokenID]
	if record == nil {
		return AcceptResult{}, ErrTokenNotFound
	}

	stale := StaleRecord{
		OrderID:           orderID,
		TokenID:           tokenID,
		TokenGeneration:   record.token.Generation,
		CurrentGeneration: order.generation,
	}
	order.staleLog = append(order.staleLog, stale)

	return rejectedResult(AcceptStale, stale.TokenGeneration, nil), nil
}

// ConsumeToken consumes the token bound to the unique winning acceptance.
// It is valid exactly once for the winning token; any other state returns
// ErrTokenState.
func (d *DispatchToken) ConsumeToken(orderID, tokenID string) (Token, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	order := d.orders[orderID]
	if order == nil {
		return Token{}, ErrOrderNotFound
	}
	record := order.tokens[tokenID]
	if record == nil {
		return Token{}, ErrTokenNotFound
	}

	if order.acceptance == nil || order.acceptance.TokenID != tokenID || record.consumeMarked {
		return Token{}, ErrTokenState
	}

	record.consumeMarked = true
	record.token.State = TokenConsumed
	return record.token, nil
}

// CancelOrder appends a cancellation record with reason and occurrence moment,
// marks the order cancelled and increments the cancellation count. The
// generation counter is intentionally untouched.
func (d *DispatchToken) CancelOrder(orderID, reason string) (OrderState, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	order := d.orders[orderID]
	if order == nil {
		return OrderState{}, ErrOrderNotFound
	}
	if order.cancelled {
		return OrderState{}, ErrOrderCancelled
	}

	order.cancelled = true
	order.cancellations++
	order.cancelLog = append(order.cancelLog, CancelRecord{
		OrderID:    orderID,
		Reason:     reason,
		OccurredAt: time.Now().Unix(),
		Generation: order.generation,
	})

	return order.stateCopy(), nil
}

// CurrentGeneration returns the current dispatch generation of one order.
func (d *DispatchToken) CurrentGeneration(orderID string) (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	order := d.orders[orderID]
	if order == nil {
		return 0, ErrOrderNotFound
	}
	return order.generation, nil
}

// ResultOf returns the single acceptance of one order together with existence.
func (d *DispatchToken) ResultOf(orderID string) (Acceptance, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()

	order := d.orders[orderID]
	if order == nil || order.acceptance == nil {
		return Acceptance{}, false
	}
	return *order.acceptance, true
}

// TokenOf returns a copy of the current token of one order.
func (d *DispatchToken) TokenOf(orderID string) (Token, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	order := d.orders[orderID]
	if order == nil {
		return Token{}, ErrOrderNotFound
	}
	return order.tokens[order.currentID].token, nil
}

// OrderStateOf returns a copy of the dispatch state of one order.
func (d *DispatchToken) OrderStateOf(orderID string) (OrderState, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	order := d.orders[orderID]
	if order == nil {
		return OrderState{}, ErrOrderNotFound
	}
	return order.stateCopy(), nil
}

// DispatchCount returns how many tokens have been issued for one order. It is
// a monotonic ledger count and never decreases.
func (d *DispatchToken) DispatchCount(orderID string) int {
	d.mu.Lock()
	defer d.mu.Unlock()

	if order := d.orders[orderID]; order != nil {
		return order.issued
	}
	return 0
}
