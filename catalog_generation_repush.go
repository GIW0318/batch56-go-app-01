package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidGeneration  = errors.New("invalid catalog generation")
	ErrGenerationNotFound = errors.New("catalog generation not found")
	ErrChannelNotFound    = errors.New("channel not registered")
	ErrRepushPending      = errors.New("another repush is still half applied")
	ErrRepushNotFound     = errors.New("repush task not found")
	ErrPushOrder          = errors.New("change pushed out of plan order")
	ErrCursorRegression   = errors.New("channel cursor cannot move backwards")
	ErrCursorAhead        = errors.New("channel cursor beyond pushed changes")
	ErrRepushIncomplete   = errors.New("repush is not acknowledged by every channel")
)

// Change kinds of one repush plan, always planned in this order.
const (
	ChangeDelete = "delete"
	ChangeUpdate = "change"
	ChangeAdd    = "add"
)

// Repush task lifecycle states.
const (
	RepushPushing  = "pushing"
	RepushComplete = "complete"
	RepushAborted  = "aborted"
)

// Item is one catalog entry inside a generation.
type Item struct {
	SKU   string
	Title string
	Price int64
}

// Generation is one immutable catalog generation.
type Generation struct {
	ID    int
	Items []Item
}

// Change is one planned channel-side difference between two generations.
type Change struct {
	Kind string
	SKU  string
	From Item
	To   Item
}

// ChannelCursor tracks how far one channel has pushed and acknowledged.
type ChannelCursor struct {
	Channel string
	Pushed  int
	Acked   int
	Total   int
}

// RepushTask is one rollback repush from the visible generation to a target.
type RepushTask struct {
	ID      int
	From    int
	To      int
	Status  string
	Plan    map[string][]Change
	Cursors map[string]ChannelCursor
}

// CatalogGenerationRepusher keeps immutable generations and channel cursors.
type CatalogGenerationRepusher struct {
}

// NewCatalogRepusher registers the channels that take part in repushes.
func NewCatalogRepusher(channels []string) *CatalogGenerationRepusher {
	return nil
}

// CreateGeneration publishes one immutable generation.
func (r *CatalogGenerationRepusher) CreateGeneration(items []Item) (Generation, error) {
	return Generation{}, errNotImplemented
}

// GetGeneration returns one generation by id, visible or not.
func (r *CatalogGenerationRepusher) GetGeneration(id int) (Generation, error) {
	return Generation{}, errNotImplemented
}

// VisibleGeneration returns the id of the generation currently shown.
func (r *CatalogGenerationRepusher) VisibleGeneration() int {
	return 0
}

// LookupVisible looks one SKU up in the visible generation.
func (r *CatalogGenerationRepusher) LookupVisible(sku string) (Item, bool) {
	return Item{}, false
}

// StartRepush plans a rollback from the visible generation to one target.
func (r *CatalogGenerationRepusher) StartRepush(target int) (RepushTask, error) {
	return RepushTask{}, errNotImplemented
}

// PlanRepush returns the ordered plan of one channel.
func (r *CatalogGenerationRepusher) PlanRepush(taskID int, channel string) ([]Change, error) {
	return nil, errNotImplemented
}

// PushRemoval pushes the next planned deletion of one channel.
func (r *CatalogGenerationRepusher) PushRemoval(taskID int, channel, sku string) error {
	return errNotImplemented
}

// PushChange pushes the next planned update of one channel.
func (r *CatalogGenerationRepusher) PushChange(taskID int, channel, sku string) error {
	return errNotImplemented
}

// PushAddition pushes the next planned addition of one channel.
func (r *CatalogGenerationRepusher) PushAddition(taskID int, channel, sku string) error {
	return errNotImplemented
}

// AckPerChannel moves one channel acknowledgement cursor forward.
func (r *CatalogGenerationRepusher) AckPerChannel(taskID int, channel string, acked int) (ChannelCursor, error) {
	return ChannelCursor{}, errNotImplemented
}

// CursorOf returns one channel cursor of a repush task.
func (r *CatalogGenerationRepusher) CursorOf(taskID int, channel string) (ChannelCursor, error) {
	return ChannelCursor{}, errNotImplemented
}

// ListIncomplete returns the channels that have not acknowledged everything.
func (r *CatalogGenerationRepusher) ListIncomplete(taskID int) []string {
	return nil
}

// CompleteRepush switches the visible pointer once every channel acked.
func (r *CatalogGenerationRepusher) CompleteRepush(taskID int) (RepushTask, error) {
	return RepushTask{}, errNotImplemented
}

// AbortRepush drops one repush and keeps the visible pointer untouched.
func (r *CatalogGenerationRepusher) AbortRepush(taskID int) (RepushTask, error) {
	return RepushTask{}, errNotImplemented
}

// TaskCount returns how many repush tasks have been started.
func (r *CatalogGenerationRepusher) TaskCount() int {
	return 0
}
