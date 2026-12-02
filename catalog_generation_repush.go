package task

import (
	"errors"
	"sort"
	"sync"
)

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
//
// All state is guarded by mu so that concurrent publish/start/push/ack calls
// are serialized; in particular only one repush task can ever be active.
type CatalogGenerationRepusher struct {
	mu          sync.Mutex
	channels    []string
	generations map[int]Generation
	nextGenID   int
	visible     int
	tasks       map[int]*RepushTask
	nextTaskID  int
	activeTask  int
}

// NewCatalogRepusher registers the channels that take part in repushes.
func NewCatalogRepusher(channels []string) *CatalogGenerationRepusher {
	repusher := &CatalogGenerationRepusher{
		channels:    make([]string, 0, len(channels)),
		generations: make(map[int]Generation),
		tasks:       make(map[int]*RepushTask),
	}
	registered := make(map[string]struct{}, len(channels))
	for _, channel := range channels {
		if _, seen := registered[channel]; seen {
			continue
		}
		registered[channel] = struct{}{}
		repusher.channels = append(repusher.channels, channel)
	}
	return repusher
}

// CreateGeneration publishes one immutable generation.
func (r *CatalogGenerationRepusher) CreateGeneration(items []Item) (Generation, error) {
	if len(items) == 0 {
		return Generation{}, ErrInvalidGeneration
	}
	copied := make([]Item, len(items))
	seenSKU := make(map[string]struct{}, len(items))
	for index, item := range items {
		if item.SKU == "" {
			return Generation{}, ErrInvalidGeneration
		}
		if _, duplicate := seenSKU[item.SKU]; duplicate {
			return Generation{}, ErrInvalidGeneration
		}
		seenSKU[item.SKU] = struct{}{}
		copied[index] = item
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.activeTask != 0 {
		return Generation{}, ErrRepushPending
	}

	r.nextGenID++
	generation := Generation{ID: r.nextGenID, Items: copied}
	r.generations[generation.ID] = generation
	r.visible = generation.ID
	return cloneGeneration(generation), nil
}

// GetGeneration returns one generation by id, visible or not.
func (r *CatalogGenerationRepusher) GetGeneration(id int) (Generation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	generation, ok := r.generations[id]
	if !ok {
		return Generation{}, ErrGenerationNotFound
	}
	return cloneGeneration(generation), nil
}

// VisibleGeneration returns the id of the generation currently shown.
func (r *CatalogGenerationRepusher) VisibleGeneration() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.visible
}

// LookupVisible looks one SKU up in the visible generation.
func (r *CatalogGenerationRepusher) LookupVisible(sku string) (Item, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	generation, ok := r.generations[r.visible]
	if !ok {
		return Item{}, false
	}
	for _, item := range generation.Items {
		if item.SKU == sku {
			return item, true
		}
	}
	return Item{}, false
}

// StartRepush plans a rollback from the visible generation to one target.
func (r *CatalogGenerationRepusher) StartRepush(target int) (RepushTask, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.activeTask != 0 {
		return RepushTask{}, ErrRepushPending
	}
	targetGeneration, ok := r.generations[target]
	if !ok {
		return RepushTask{}, ErrGenerationNotFound
	}
	fromGeneration := r.generations[r.visible]
	plan := buildRepushPlan(fromGeneration, targetGeneration)

	r.nextTaskID++
	task := &RepushTask{
		ID:      r.nextTaskID,
		From:    r.visible,
		To:      target,
		Status:  RepushPushing,
		Plan:    make(map[string][]Change, len(r.channels)),
		Cursors: make(map[string]ChannelCursor, len(r.channels)),
	}
	for _, channel := range r.channels {
		task.Plan[channel] = append([]Change(nil), plan...)
		task.Cursors[channel] = ChannelCursor{
			Channel: channel,
			Pushed:  0,
			Acked:   0,
			Total:   len(plan),
		}
	}

	r.tasks[task.ID] = task
	r.activeTask = task.ID
	return *task, nil
}

// PlanRepush returns the ordered plan of one channel.
func (r *CatalogGenerationRepusher) PlanRepush(taskID int, channel string) ([]Change, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	task, ok := r.tasks[taskID]
	if !ok {
		return nil, ErrRepushNotFound
	}
	plan, ok := task.Plan[channel]
	if !ok {
		return nil, ErrChannelNotFound
	}
	return append([]Change(nil), plan...), nil
}

// PushRemoval pushes the next planned deletion of one channel.
func (r *CatalogGenerationRepusher) PushRemoval(taskID int, channel, sku string) error {
	return r.pushNext(taskID, channel, sku, ChangeDelete)
}

// PushChange pushes the next planned update of one channel.
func (r *CatalogGenerationRepusher) PushChange(taskID int, channel, sku string) error {
	return r.pushNext(taskID, channel, sku, ChangeUpdate)
}

// PushAddition pushes the next planned addition of one channel.
func (r *CatalogGenerationRepusher) PushAddition(taskID int, channel, sku string) error {
	return r.pushNext(taskID, channel, sku, ChangeAdd)
}

// AckPerChannel moves one channel acknowledgement cursor forward.
func (r *CatalogGenerationRepusher) AckPerChannel(taskID int, channel string, acked int) (ChannelCursor, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	task, ok := r.tasks[taskID]
	if !ok {
		return ChannelCursor{}, ErrRepushNotFound
	}
	cursor, ok := task.Cursors[channel]
	if !ok {
		return ChannelCursor{}, ErrChannelNotFound
	}
	if acked < cursor.Acked {
		return ChannelCursor{}, ErrCursorRegression
	}
	if acked > cursor.Pushed {
		return ChannelCursor{}, ErrCursorAhead
	}
	cursor.Acked = acked
	task.Cursors[channel] = cursor
	return cursor, nil
}

// CursorOf returns one channel cursor of a repush task.
func (r *CatalogGenerationRepusher) CursorOf(taskID int, channel string) (ChannelCursor, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	task, ok := r.tasks[taskID]
	if !ok {
		return ChannelCursor{}, ErrRepushNotFound
	}
	cursor, ok := task.Cursors[channel]
	if !ok {
		return ChannelCursor{}, ErrChannelNotFound
	}
	return cursor, nil
}

// ListIncomplete returns the channels that have not acknowledged everything.
func (r *CatalogGenerationRepusher) ListIncomplete(taskID int) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	task, ok := r.tasks[taskID]
	if !ok {
		return nil
	}
	incomplete := make([]string, 0, len(r.channels))
	for _, channel := range r.channels {
		cursor := task.Cursors[channel]
		if cursor.Acked != cursor.Total {
			incomplete = append(incomplete, channel)
		}
	}
	sort.Strings(incomplete)
	return incomplete
}

// CompleteRepush switches the visible pointer once every channel acked.
func (r *CatalogGenerationRepusher) CompleteRepush(taskID int) (RepushTask, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	task, ok := r.tasks[taskID]
	if !ok {
		return RepushTask{}, ErrRepushNotFound
	}
	if task.Status == RepushComplete {
		return *task, nil
	}
	if task.Status == RepushAborted {
		return RepushTask{}, ErrRepushIncomplete
	}
	for _, channel := range r.channels {
		cursor := task.Cursors[channel]
		if cursor.Acked != cursor.Total {
			return RepushTask{}, ErrRepushIncomplete
		}
	}

	task.Status = RepushComplete
	r.visible = task.To
	r.activeTask = 0
	return *task, nil
}

// AbortRepush drops one repush and keeps the visible pointer untouched.
func (r *CatalogGenerationRepusher) AbortRepush(taskID int) (RepushTask, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	task, ok := r.tasks[taskID]
	if !ok {
		return RepushTask{}, ErrRepushNotFound
	}
	if task.Status == RepushPushing {
		task.Status = RepushAborted
		if r.activeTask == task.ID {
			r.activeTask = 0
		}
	}
	return *task, nil
}

// TaskCount returns how many repush tasks have been started.
func (r *CatalogGenerationRepusher) TaskCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.tasks)
}

func (r *CatalogGenerationRepusher) pushNext(taskID int, channel, sku, expectedKind string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	task, ok := r.tasks[taskID]
	if !ok {
		return ErrRepushNotFound
	}
	plan, ok := task.Plan[channel]
	if !ok {
		return ErrChannelNotFound
	}
	cursor := task.Cursors[channel]
	if cursor.Pushed >= len(plan) {
		return ErrPushOrder
	}
	next := plan[cursor.Pushed]
	if next.Kind != expectedKind || next.SKU != sku {
		return ErrPushOrder
	}
	cursor.Pushed++
	task.Cursors[channel] = cursor
	return nil
}

func cloneGeneration(generation Generation) Generation {
	clone := generation
	if generation.Items != nil {
		clone.Items = append([]Item(nil), generation.Items...)
	}
	return clone
}

// buildRepushPlan diffs the visible generation against the target and returns
// changes ordered deletes, updates, adds, with SKU ascending inside each kind.
// The same plan content is handed to every channel.
func buildRepushPlan(from, to Generation) []Change {
	fromBySKU := make(map[string]Item, len(from.Items))
	toBySKU := make(map[string]Item, len(to.Items))
	for _, item := range from.Items {
		fromBySKU[item.SKU] = item
	}
	for _, item := range to.Items {
		toBySKU[item.SKU] = item
	}

	var deletes []Change
	var updates []Change
	var adds []Change
	for sku, fromItem := range fromBySKU {
		toItem, exists := toBySKU[sku]
		if !exists {
			deletes = append(deletes, Change{Kind: ChangeDelete, SKU: sku, From: fromItem})
			continue
		}
		if fromItem.Title != toItem.Title || fromItem.Price != toItem.Price {
			updates = append(updates, Change{
				Kind: ChangeUpdate,
				SKU:  sku,
				From: fromItem,
				To:   toItem,
			})
		}
	}
	for sku, toItem := range toBySKU {
		if _, exists := fromBySKU[sku]; !exists {
			adds = append(adds, Change{Kind: ChangeAdd, SKU: sku, To: toItem})
		}
	}

	sortChangesBySKU(deletes)
	sortChangesBySKU(updates)
	sortChangesBySKU(adds)

	plan := make([]Change, 0, len(deletes)+len(updates)+len(adds))
	plan = append(plan, deletes...)
	plan = append(plan, updates...)
	plan = append(plan, adds...)
	return plan
}

func sortChangesBySKU(changes []Change) {
	sort.Slice(changes, func(i, j int) bool {
		return changes[i].SKU < changes[j].SKU
	})
}
