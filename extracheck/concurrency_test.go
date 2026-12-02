package extracheck

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	impl "gsb/batch56-go-app-filevault-05"
)

// TestExtraConcurrentReadsWritesCompaction verifies requirements 11 and 12 under
// the race detector: readers always observe complete states with equivalent
// content, and writes landing around Compact keep independent identities and
// exact contents while never entering the frozen candidate set.
func TestExtraConcurrentReadsWritesCompaction(t *testing.T) {
	c := impl.NewFilevaultVersionCompactor(64)
	const baseCount = 24
	baseContent := make(map[string]string, baseCount)
	baseIDs := make([]string, 0, baseCount)
	for i := 0; i < baseCount; i++ {
		id := fmt.Sprintf("base-%02d", i)
		content := fmt.Sprintf("name=cfg-%d\nvalue=%d\nshared=keep\n", i, i*10)
		baseIDs = append(baseIDs, id)
		baseContent[id] = content
		mustAdd(t, c, id, content)
	}
	plan, err := c.PlanCompaction(baseIDs)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if len(plan.Versions) != baseCount {
		t.Fatalf("plan candidates = %d", len(plan.Versions))
	}

	errCh := make(chan error, 64)
	var readerWG, writerWG sync.WaitGroup
	var readerChecks atomic.Int64

	const readerCount = 8
	const readerRounds = 40
	for r := 0; r < readerCount; r++ {
		readerWG.Add(1)
		go func() {
			defer readerWG.Done()
			for round := 0; round < readerRounds; round++ {
				for _, id := range baseIDs {
					resolved, rerr := c.ResolveOldVersion(id)
					if rerr != nil {
						errCh <- fmt.Errorf("resolve %s: %w", id, rerr)
						return
					}
					if resolved.Content != baseContent[id] {
						errCh <- fmt.Errorf("resolve %s content drifted: got %q want %q (view=%s)", id, resolved.Content, baseContent[id], resolved.View)
						return
					}
					switch resolved.View {
					case impl.ViewOriginal:
						if resolved.BaselineID != "" {
							errCh <- fmt.Errorf("original view %s has baseline %q", id, resolved.BaselineID)
							return
						}
					case impl.ViewCompacted:
						if resolved.BaselineID != plan.BaselineID {
							errCh <- fmt.Errorf("compacted %s baseline = %q want %q", id, resolved.BaselineID, plan.BaselineID)
							return
						}
						diff, derr := c.DiffSummary(id)
						if derr != nil || diff.BaselineID != plan.BaselineID {
							errCh <- fmt.Errorf("diff %s: %+v err=%v", id, diff, derr)
							return
						}
					default:
						errCh <- fmt.Errorf("unexpected view %q", resolved.View)
						return
					}
					readerChecks.Add(1)
				}
				_ = c.ListCompacted()
				_ = c.Versions()
			}
		}()
	}

	var writeMu sync.Mutex
	type written struct {
		id      string
		content string
	}
	var writtenVersions []written
	const writers = 4
	const perWriter = 40
	for w := 0; w < writers; w++ {
		writerWG.Add(1)
		go func(w int) {
			defer writerWG.Done()
			for i := 0; i < perWriter; i++ {
				id := fmt.Sprintf("live-%d-%03d", w, i)
				content := fmt.Sprintf("owner=writer-%d\nseq=%d\npayload=xyz\n", w, i)
				if _, aerr := c.AddVersion(id, content); aerr != nil {
					errCh <- fmt.Errorf("AddVersion %s: %w", id, aerr)
					return
				}
				writeMu.Lock()
				writtenVersions = append(writtenVersions, written{id: id, content: content})
				writeMu.Unlock()
			}
		}(w)
	}

	result, cerr := c.Compact(plan)
	if cerr != nil {
		t.Fatalf("Compact: %v", cerr)
	}
	readerWG.Wait()
	writerWG.Wait()
	close(errCh)
	for e := range errCh {
		t.Fatalf("concurrent invariant violation: %v", e)
	}

	if result.Total != baseCount || result.BaselineID != plan.BaselineID {
		t.Fatalf("result = %+v", result)
	}
	if readerChecks.Load() == 0 {
		t.Fatalf("readers performed no checks")
	}

	listed := c.ListCompacted()
	if len(listed) != baseCount {
		t.Fatalf("ListCompacted = %d, want %d base mappings only", len(listed), baseCount)
	}
	for _, m := range listed {
		if m.BaselineID != plan.BaselineID {
			t.Fatalf("mapping %+v points at wrong baseline", m)
		}
	}

	writeMu.Lock()
	defer writeMu.Unlock()
	if len(writtenVersions) != writers*perWriter {
		t.Fatalf("written count = %d", len(writtenVersions))
	}
	for _, wv := range writtenVersions {
		resolved, err := c.ResolveOldVersion(wv.id)
		if err != nil {
			t.Fatalf("writer version %s missing: %v", wv.id, err)
		}
		if resolved.View != impl.ViewOriginal || resolved.Content != wv.content {
			t.Fatalf("writer version %s = %+v, want independent original content", wv.id, resolved)
		}
	}

	wantVersions := baseCount + 1 + writers*perWriter
	if got := len(c.Versions()); got != wantVersions {
		t.Fatalf("Versions count = %d, want %d", got, wantVersions)
	}
}

// TestExtraConcurrentReadersAcrossRounds hammers read APIs while several
// sequential compaction rounds advance the table, exercising the lock paths
// and the race detector over multiple state transitions.
func TestExtraConcurrentReadersAcrossRounds(t *testing.T) {
	c := impl.NewFilevaultVersionCompactor(16)
	errCh := make(chan error, 32)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for r := 0; r < 6; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				all := c.Versions()
				for _, v := range all {
					resolved, err := c.ResolveOldVersion(v.ID)
					if err != nil {
						errCh <- err
						return
					}
					if resolved.Content != v.Content {
						errCh <- fmt.Errorf("content mismatch for %s", v.ID)
						return
					}
					switch resolved.View {
					case impl.ViewOriginal:
						if resolved.BaselineID != "" {
							errCh <- fmt.Errorf("original %s carries baseline %q", v.ID, resolved.BaselineID)
							return
						}
					case impl.ViewCompacted:
						if resolved.BaselineID == "" {
							errCh <- fmt.Errorf("compacted %s missing baseline", v.ID)
							return
						}
						diff, derr := c.DiffSummary(v.ID)
						if derr != nil || diff.BaselineID != resolved.BaselineID {
							errCh <- fmt.Errorf("diff mismatch for %s: %+v err=%v", v.ID, diff, derr)
							return
						}
					default:
						errCh <- fmt.Errorf("unexpected view %q for %s", resolved.View, v.ID)
						return
					}
				}
				for _, m := range c.ListCompacted() {
					diff, err := c.DiffSummary(m.OldVersionID)
					if err != nil {
						errCh <- err
						return
					}
					if diff.BaselineID != m.BaselineID {
						errCh <- fmt.Errorf("diff baseline mismatch for %s", m.OldVersionID)
						return
					}
				}
			}
		}()
	}

	for round := 0; round < 5; round++ {
		ids := make([]string, 0, 4)
		for i := 0; i < 4; i++ {
			id := fmt.Sprintf("r%d-v%d", round, i)
			mustAdd(t, c, id, fmt.Sprintf("round=%d\nidx=%d\n", round, i))
			ids = append(ids, id)
		}
		plan, err := c.PlanCompaction(ids)
		if err != nil {
			t.Fatalf("round %d plan: %v", round, err)
		}
		if _, err := c.Compact(plan); err != nil {
			t.Fatalf("round %d compact: %v", round, err)
		}
	}

	close(stop)
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("reader invariant violation: %v", err)
	}

	if got := len(c.ListCompacted()); got != 20 {
		t.Fatalf("ListCompacted = %d, want 20", got)
	}
	if got := len(c.Versions()); got != 25 {
		t.Fatalf("Versions = %d, want 20 old + 5 baselines", got)
	}
}
