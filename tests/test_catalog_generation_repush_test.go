package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch56-go-app-catalog-10"
)

func newCatalogRepusher(t *testing.T, channels ...string) *impl.CatalogGenerationRepusher {
	t.Helper()
	repusher := impl.NewCatalogRepusher(channels)
	if repusher == nil {
		t.Fatalf("NewCatalogRepusher(%v) returned nil", channels)
	}
	return repusher
}

func mustCreateGeneration(t *testing.T, repusher *impl.CatalogGenerationRepusher, items ...impl.Item) impl.Generation {
	t.Helper()
	generation, err := repusher.CreateGeneration(items)
	if err != nil {
		t.Fatalf("CreateGeneration failed: %v", err)
	}
	return generation
}

func mustStartRepush(t *testing.T, repusher *impl.CatalogGenerationRepusher, target int) impl.RepushTask {
	t.Helper()
	task, err := repusher.StartRepush(target)
	if err != nil {
		t.Fatalf("StartRepush(%d) failed: %v", target, err)
	}
	return task
}

func pushWholePlan(t *testing.T, repusher *impl.CatalogGenerationRepusher, taskID int, channel string) {
	t.Helper()
	plan, err := repusher.PlanRepush(taskID, channel)
	if err != nil {
		t.Fatalf("PlanRepush(%d,%q) failed: %v", taskID, channel, err)
	}
	for _, change := range plan {
		var pushErr error
		switch change.Kind {
		case impl.ChangeDelete:
			pushErr = repusher.PushRemoval(taskID, channel, change.SKU)
		case impl.ChangeUpdate:
			pushErr = repusher.PushChange(taskID, channel, change.SKU)
		case impl.ChangeAdd:
			pushErr = repusher.PushAddition(taskID, channel, change.SKU)
		default:
			t.Fatalf("unexpected change kind %q", change.Kind)
		}
		if pushErr != nil {
			t.Fatalf("push %s %q on %q failed: %v", change.Kind, change.SKU, channel, pushErr)
		}
	}
}

func ackWholePlan(t *testing.T, repusher *impl.CatalogGenerationRepusher, taskID int, channel string) {
	t.Helper()
	cursor, err := repusher.CursorOf(taskID, channel)
	if err != nil {
		t.Fatalf("CursorOf(%d,%q) failed: %v", taskID, channel, err)
	}
	if _, err := repusher.AckPerChannel(taskID, channel, cursor.Total); err != nil {
		t.Fatalf("AckPerChannel(%d,%q,%d) failed: %v", taskID, channel, cursor.Total, err)
	}
}

func rollbackPair(t *testing.T) (*impl.CatalogGenerationRepusher, impl.RepushTask) {
	t.Helper()
	repusher := newCatalogRepusher(t, "web", "app")
	mustCreateGeneration(t, repusher,
		impl.Item{SKU: "A", Title: "A1", Price: 100},
		impl.Item{SKU: "B", Title: "B1", Price: 100},
	)
	mustCreateGeneration(t, repusher,
		impl.Item{SKU: "B", Title: "B2", Price: 200},
		impl.Item{SKU: "C", Title: "C1", Price: 50},
	)
	task := mustStartRepush(t, repusher, 1)
	return repusher, task
}

func TestCreateGenerationRejectsDuplicateSKU(t *testing.T) {
	repusher := newCatalogRepusher(t, "web")
	_, err := repusher.CreateGeneration([]impl.Item{
		{SKU: "A", Title: "A1", Price: 100},
		{SKU: "A", Title: "A2", Price: 120},
	})
	if !errors.Is(err, impl.ErrInvalidGeneration) {
		t.Fatalf("duplicate SKU error = %v, want ErrInvalidGeneration", err)
	}
}

func TestCreateGenerationRejectsEmptySKUAndItems(t *testing.T) {
	repusher := newCatalogRepusher(t, "web")
	if _, err := repusher.CreateGeneration([]impl.Item{{SKU: "", Title: "x", Price: 1}}); !errors.Is(err, impl.ErrInvalidGeneration) {
		t.Fatalf("empty SKU error = %v, want ErrInvalidGeneration", err)
	}
	if _, err := repusher.CreateGeneration(nil); !errors.Is(err, impl.ErrInvalidGeneration) {
		t.Fatalf("empty item list error = %v, want ErrInvalidGeneration", err)
	}
	generation := mustCreateGeneration(t, repusher, impl.Item{SKU: "A", Title: "A1", Price: 100})
	if generation.ID != 1 || repusher.VisibleGeneration() != 1 {
		t.Fatalf("first generation = %+v visible = %d, want id 1 visible 1", generation, repusher.VisibleGeneration())
	}
}

func TestGenerationsAreImmutable(t *testing.T) {
	repusher := newCatalogRepusher(t, "web")
	mustCreateGeneration(t, repusher,
		impl.Item{SKU: "A", Title: "A1", Price: 100},
		impl.Item{SKU: "B", Title: "B1", Price: 100},
	)
	mustCreateGeneration(t, repusher, impl.Item{SKU: "A", Title: "A2", Price: 500})
	generation, err := repusher.GetGeneration(1)
	if err != nil {
		t.Fatalf("GetGeneration(1) failed: %v", err)
	}
	if len(generation.Items) != 2 || generation.Items[0].SKU != "A" || generation.Items[0].Price != 100 || generation.Items[0].Title != "A1" {
		t.Fatalf("generation 1 items = %+v, want untouched A1 at 100", generation.Items)
	}
}

func TestDiffPlansDeleteChangeAddInOrder(t *testing.T) {
	repusher, task := rollbackPair(t)
	if task.From != 2 || task.To != 1 {
		t.Fatalf("task = %+v, want from 2 to 1", task)
	}
	plan, err := repusher.PlanRepush(task.ID, "web")
	if err != nil {
		t.Fatalf("PlanRepush failed: %v", err)
	}
	if len(plan) != 3 {
		t.Fatalf("plan length = %d, want 3: %+v", len(plan), plan)
	}
	if plan[0].Kind != impl.ChangeDelete || plan[0].SKU != "C" || plan[0].From.Price != 50 {
		t.Fatalf("first change = %+v, want delete of C", plan[0])
	}
	if plan[1].Kind != impl.ChangeUpdate || plan[1].SKU != "B" || plan[1].From.Price != 200 || plan[1].To.Price != 100 {
		t.Fatalf("second change = %+v, want update of B from 200 to 100", plan[1])
	}
	if plan[2].Kind != impl.ChangeAdd || plan[2].SKU != "A" || plan[2].To.Price != 100 {
		t.Fatalf("third change = %+v, want addition of A", plan[2])
	}
	appPlan, err := repusher.PlanRepush(task.ID, "app")
	if err != nil {
		t.Fatalf("PlanRepush for app failed: %v", err)
	}
	if len(appPlan) != len(plan) || appPlan[0].SKU != "C" || appPlan[2].SKU != "A" {
		t.Fatalf("app plan = %+v, want same ordered plan as web", appPlan)
	}
}

func TestRepushLookupsRejectUnknownTargetAndChannel(t *testing.T) {
	repusher := newCatalogRepusher(t, "web")
	mustCreateGeneration(t, repusher, impl.Item{SKU: "A", Title: "A1", Price: 100})
	mustCreateGeneration(t, repusher, impl.Item{SKU: "B", Title: "B1", Price: 100})
	if _, err := repusher.StartRepush(99); !errors.Is(err, impl.ErrGenerationNotFound) {
		t.Fatalf("unknown target error = %v, want ErrGenerationNotFound", err)
	}
	task := mustStartRepush(t, repusher, 1)
	if _, err := repusher.PlanRepush(task.ID, "kiosk"); !errors.Is(err, impl.ErrChannelNotFound) {
		t.Fatalf("unknown channel error = %v, want ErrChannelNotFound", err)
	}
	if _, err := repusher.PlanRepush(99, "web"); !errors.Is(err, impl.ErrRepushNotFound) {
		t.Fatalf("unknown task error = %v, want ErrRepushNotFound", err)
	}
}

func TestPushRejectsChangesOutOfPlanOrder(t *testing.T) {
	repusher, task := rollbackPair(t)
	if err := repusher.PushChange(task.ID, "web", "C"); !errors.Is(err, impl.ErrPushOrder) {
		t.Fatalf("change before delete error = %v, want ErrPushOrder", err)
	}
	if err := repusher.PushRemoval(task.ID, "web", "B"); !errors.Is(err, impl.ErrPushOrder) {
		t.Fatalf("wrong SKU removal error = %v, want ErrPushOrder", err)
	}
	if err := repusher.PushRemoval(task.ID, "web", "C"); err != nil {
		t.Fatalf("planned removal failed: %v", err)
	}
	if err := repusher.PushRemoval(task.ID, "web", "C"); !errors.Is(err, impl.ErrPushOrder) {
		t.Fatalf("repeated removal error = %v, want ErrPushOrder", err)
	}
}

func TestHalfAppliedRepushBlocksNewGenerations(t *testing.T) {
	repusher, task := rollbackPair(t)
	if _, err := repusher.CreateGeneration([]impl.Item{{SKU: "Z", Title: "Z1", Price: 10}}); !errors.Is(err, impl.ErrRepushPending) {
		t.Fatalf("create during repush error = %v, want ErrRepushPending", err)
	}
	if _, err := repusher.StartRepush(1); !errors.Is(err, impl.ErrRepushPending) {
		t.Fatalf("second repush error = %v, want ErrRepushPending", err)
	}
	if err := repusher.PushRemoval(task.ID, "web", "C"); err != nil {
		t.Fatalf("removal during repush failed: %v", err)
	}
}

func TestPushAdvancesEachChannelCursorIndependently(t *testing.T) {
	repusher, task := rollbackPair(t)
	if err := repusher.PushRemoval(task.ID, "web", "C"); err != nil {
		t.Fatalf("web removal failed: %v", err)
	}
	webCursor, err := repusher.CursorOf(task.ID, "web")
	if err != nil {
		t.Fatalf("CursorOf web failed: %v", err)
	}
	if webCursor.Pushed != 1 || webCursor.Acked != 0 || webCursor.Total != 3 {
		t.Fatalf("web cursor = %+v, want pushed 1 acked 0 total 3", webCursor)
	}
	appCursor, err := repusher.CursorOf(task.ID, "app")
	if err != nil {
		t.Fatalf("CursorOf app failed: %v", err)
	}
	if appCursor.Pushed != 0 || appCursor.Total != 3 {
		t.Fatalf("app cursor = %+v, want pushed 0 total 3", appCursor)
	}
	if err := repusher.PushRemoval(task.ID, "app", "C"); err != nil {
		t.Fatalf("app removal failed: %v", err)
	}
	appCursor, err = repusher.CursorOf(task.ID, "app")
	if err != nil {
		t.Fatalf("CursorOf app failed: %v", err)
	}
	if appCursor.Pushed != 1 {
		t.Fatalf("app pushed = %d, want 1", appCursor.Pushed)
	}
}

func TestAckRejectsRegressionAndAhead(t *testing.T) {
	repusher, task := rollbackPair(t)
	if err := repusher.PushRemoval(task.ID, "web", "C"); err != nil {
		t.Fatalf("removal failed: %v", err)
	}
	cursor, err := repusher.AckPerChannel(task.ID, "web", 1)
	if err != nil {
		t.Fatalf("AckPerChannel(1) failed: %v", err)
	}
	if cursor.Acked != 1 {
		t.Fatalf("acked = %d, want 1", cursor.Acked)
	}
	if _, err := repusher.AckPerChannel(task.ID, "web", 0); !errors.Is(err, impl.ErrCursorRegression) {
		t.Fatalf("regression error = %v, want ErrCursorRegression", err)
	}
	if _, err := repusher.AckPerChannel(task.ID, "web", 2); !errors.Is(err, impl.ErrCursorAhead) {
		t.Fatalf("ahead error = %v, want ErrCursorAhead", err)
	}
	if _, err := repusher.AckPerChannel(task.ID, "web", 1); err != nil {
		t.Fatalf("repeated ack failed: %v", err)
	}
}

func TestCompleteRequiresEveryChannel(t *testing.T) {
	repusher, task := rollbackPair(t)
	pushWholePlan(t, repusher, task.ID, "web")
	ackWholePlan(t, repusher, task.ID, "web")
	incomplete := repusher.ListIncomplete(task.ID)
	if len(incomplete) != 1 || incomplete[0] != "app" {
		t.Fatalf("incomplete channels = %v, want [app]", incomplete)
	}
	if _, err := repusher.CompleteRepush(task.ID); !errors.Is(err, impl.ErrRepushIncomplete) {
		t.Fatalf("complete with pending channel error = %v, want ErrRepushIncomplete", err)
	}
	pushWholePlan(t, repusher, task.ID, "app")
	ackWholePlan(t, repusher, task.ID, "app")
	if got := repusher.ListIncomplete(task.ID); len(got) != 0 {
		t.Fatalf("incomplete channels = %v, want none", got)
	}
	completed, err := repusher.CompleteRepush(task.ID)
	if err != nil {
		t.Fatalf("CompleteRepush failed: %v", err)
	}
	if completed.Status != impl.RepushComplete || completed.To != 1 {
		t.Fatalf("completed task = %+v, want complete to 1", completed)
	}
}

func TestCompleteSwitchesVisiblePointer(t *testing.T) {
	repusher, task := rollbackPair(t)
	pushWholePlan(t, repusher, task.ID, "web")
	ackWholePlan(t, repusher, task.ID, "web")
	pushWholePlan(t, repusher, task.ID, "app")
	ackWholePlan(t, repusher, task.ID, "app")
	if _, err := repusher.CompleteRepush(task.ID); err != nil {
		t.Fatalf("CompleteRepush failed: %v", err)
	}
	if got := repusher.VisibleGeneration(); got != 1 {
		t.Fatalf("visible generation = %d, want 1", got)
	}
	item, ok := repusher.LookupVisible("A")
	if !ok || item.Price != 100 {
		t.Fatalf("visible A = %+v found=%v, want price 100", item, ok)
	}
	item, ok = repusher.LookupVisible("B")
	if !ok || item.Price != 100 || item.Title != "B1" {
		t.Fatalf("visible B = %+v found=%v, want B1 at 100", item, ok)
	}
	if _, ok := repusher.LookupVisible("C"); ok {
		t.Fatalf("deleted SKU C still visible after rollback")
	}
}

func TestRollbackKeepsTheNewerGenerationQueryable(t *testing.T) {
	repusher, task := rollbackPair(t)
	pushWholePlan(t, repusher, task.ID, "web")
	ackWholePlan(t, repusher, task.ID, "web")
	pushWholePlan(t, repusher, task.ID, "app")
	ackWholePlan(t, repusher, task.ID, "app")
	if _, err := repusher.CompleteRepush(task.ID); err != nil {
		t.Fatalf("CompleteRepush failed: %v", err)
	}
	newer, err := repusher.GetGeneration(2)
	if err != nil {
		t.Fatalf("GetGeneration(2) failed: %v", err)
	}
	if len(newer.Items) != 2 || newer.Items[0].SKU != "B" || newer.Items[0].Price != 200 || newer.Items[1].SKU != "C" {
		t.Fatalf("generation 2 items = %+v, want B at 200 and C", newer.Items)
	}
	if got := repusher.VisibleGeneration(); got != 1 {
		t.Fatalf("visible generation = %d, want 1", got)
	}
	if _, err := repusher.GetGeneration(99); !errors.Is(err, impl.ErrGenerationNotFound) {
		t.Fatalf("unknown generation error = %v, want ErrGenerationNotFound", err)
	}
}

func TestAbortKeepsVisiblePointerAndAllowsPublish(t *testing.T) {
	repusher, task := rollbackPair(t)
	if err := repusher.PushRemoval(task.ID, "web", "C"); err != nil {
		t.Fatalf("removal failed: %v", err)
	}
	aborted, err := repusher.AbortRepush(task.ID)
	if err != nil {
		t.Fatalf("AbortRepush failed: %v", err)
	}
	if aborted.Status != impl.RepushAborted {
		t.Fatalf("aborted task status = %q, want aborted", aborted.Status)
	}
	if got := repusher.VisibleGeneration(); got != 2 {
		t.Fatalf("visible generation after abort = %d, want 2", got)
	}
	if _, ok := repusher.LookupVisible("C"); !ok {
		t.Fatalf("visible generation lost C after abort")
	}
	next := mustCreateGeneration(t, repusher, impl.Item{SKU: "D", Title: "D1", Price: 10})
	if next.ID != 3 || repusher.VisibleGeneration() != 3 {
		t.Fatalf("new generation = %+v visible = %d, want id 3 visible 3", next, repusher.VisibleGeneration())
	}
}

func TestConcurrentStartRepushHasSingleWinner(t *testing.T) {
	repusher := newCatalogRepusher(t, "web", "app")
	mustCreateGeneration(t, repusher, impl.Item{SKU: "A", Title: "A1", Price: 100})
	mustCreateGeneration(t, repusher, impl.Item{SKU: "B", Title: "B1", Price: 100})
	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	winners := 0
	pending := 0
	other := make([]error, 0, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := repusher.StartRepush(1)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				winners++
			case errors.Is(err, impl.ErrRepushPending):
				pending++
			default:
				other = append(other, err)
			}
		}()
	}
	wg.Wait()
	if len(other) != 0 {
		t.Fatalf("unexpected StartRepush errors: %v", other)
	}
	if winners != 1 || pending != workers-1 {
		t.Fatalf("winners = %d pending = %d, want 1 winner and %d pending", winners, pending, workers-1)
	}
	if got := repusher.TaskCount(); got != 1 {
		t.Fatalf("task count = %d, want 1", got)
	}
}

func TestRollForwardAfterRollback(t *testing.T) {
	repusher, first := rollbackPair(t)
	pushWholePlan(t, repusher, first.ID, "web")
	ackWholePlan(t, repusher, first.ID, "web")
	pushWholePlan(t, repusher, first.ID, "app")
	ackWholePlan(t, repusher, first.ID, "app")
	if _, err := repusher.CompleteRepush(first.ID); err != nil {
		t.Fatalf("first CompleteRepush failed: %v", err)
	}
	second := mustStartRepush(t, repusher, 2)
	plan, err := repusher.PlanRepush(second.ID, "web")
	if err != nil {
		t.Fatalf("PlanRepush roll forward failed: %v", err)
	}
	if len(plan) != 3 || plan[0].Kind != impl.ChangeDelete || plan[0].SKU != "A" {
		t.Fatalf("roll forward plan = %+v, want delete A first", plan)
	}
	if plan[2].Kind != impl.ChangeAdd || plan[2].SKU != "C" {
		t.Fatalf("roll forward plan = %+v, want add C last", plan)
	}
	pushWholePlan(t, repusher, second.ID, "web")
	ackWholePlan(t, repusher, second.ID, "web")
	pushWholePlan(t, repusher, second.ID, "app")
	ackWholePlan(t, repusher, second.ID, "app")
	if _, err := repusher.CompleteRepush(second.ID); err != nil {
		t.Fatalf("second CompleteRepush failed: %v", err)
	}
	if got := repusher.VisibleGeneration(); got != 2 {
		t.Fatalf("visible generation = %d, want 2", got)
	}
	if _, ok := repusher.LookupVisible("C"); !ok {
		t.Fatalf("C not visible after rolling forward")
	}
	if _, ok := repusher.LookupVisible("A"); ok {
		t.Fatalf("A still visible after rolling forward")
	}
}
