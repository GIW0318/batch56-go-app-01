// Command verify-scenario 复现题面第二件判定标准：
// 同一批点位乱序补传（两次独立乱序运行 + 同台账重复补传），再八路并发重复
// 上报同一时刻，比较两次得到的事件条数与主事件归属是否完全一致。
package main

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"sort"
	"strings"
	"sync"

	impl "gsb/batch56-go-app-geo-10"
)

const deviceID = "dev-scn"

type roundResult struct {
	g          *impl.GeoFenceVersionRollover
	count      int
	signature  []string
	primaries  []string
	bypasses   []string
	backfill   impl.BackfillResult
	concurrent int
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "FATAL:", err)
		os.Exit(2)
	}
}

func buildRollover() *impl.GeoFenceVersionRollover {
	g := impl.NewGeoFenceVersionRollover(10000)
	must(create(g, "vm-old", "fence-main", 10, 1000))
	must(create(g, "vm-new", "fence-main", 20, 5000))
	must(create(g, "vo-low", "fence-ovl", 5, 1000))
	must(activate(g, "vm-old"))
	must(activate(g, "vm-new"))
	must(activate(g, "vo-low"))
	return g
}

func create(g *impl.GeoFenceVersionRollover, id, fence string, priority int, effectiveAt int64) error {
	_, err := g.CreateVersion(id, fence, priority, effectiveAt)
	return err
}

func activate(g *impl.GeoFenceVersionRollover, id string) error {
	_, err := g.ActivateVersion(id)
	return err
}

// canonicalBatch 覆盖四类事故：超窗证据、重叠围栏主/旁路、跨版本拆段、批次内重复。
func canonicalBatch() []impl.Point {
	mk := func(fences []string, inside bool, deviceTime, receiveTime int64, evidence string) impl.Point {
		return impl.Point{
			DeviceID:    deviceID,
			FenceIDs:    fences,
			DeviceTime:  deviceTime,
			ReceiveTime: receiveTime,
			Inside:      inside,
			Evidence:    evidence,
		}
	}
	return []impl.Point{
		mk([]string{"fence-main"}, true, 1500, 200000, "late-evidence-1500"),
		mk([]string{"fence-main", "fence-ovl"}, true, 2000, 2000, "base-overlap-2000"),
		mk([]string{"fence-main", "fence-ovl"}, true, 2000, 2005, "dup-overlap-2000"),
		mk([]string{"fence-main", "fence-ovl"}, true, 3000, 3000, "stay-before-boundary-3000"),
		mk([]string{"fence-main", "fence-ovl"}, true, 6000, 6000, "cross-version-stay-6000"),
		mk([]string{"fence-main", "fence-ovl"}, true, 6000, 6007, "dup-segment-6000"),
		mk([]string{"fence-main", "fence-ovl"}, true, 7000, 7000, "stay-both-7000"),
		mk(nil, false, 8000, 8000, "exit-all-8000"),
	}
}

func shuffled(points []impl.Point, seed int64) []impl.Point {
	out := append([]impl.Point(nil), points...)
	rng := rand.New(rand.NewSource(seed))
	rng.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

func eventLine(e impl.FenceEvent) string {
	return fmt.Sprintf("%d|%s|%s|%s|%s|seg=%d|kind=%s|state=%s|recv=%d|evidence=%s",
		e.DeviceTime, e.FenceID, e.VersionID, e.Direction, e.EventID, e.Segment, e.Kind, e.State, e.ReceiveTime, e.Evidence)
}

func attributionLine(e impl.FenceEvent) string {
	return fmt.Sprintf("t=%d fence=%s version=%s dir=%s seg=%d",
		e.DeviceTime, e.FenceID, e.VersionID, e.Direction, e.Segment)
}

func snapshotSignature(g *impl.GeoFenceVersionRollover) []string {
	events := g.ListEvents(deviceID)
	lines := make([]string, 0, len(events))
	for _, e := range events {
		lines = append(lines, eventLine(e))
	}
	sort.Strings(lines)
	return lines
}

func primaryLines(g *impl.GeoFenceVersionRollover) []string {
	var lines []string
	for _, e := range g.ListEvents(deviceID) {
		if e.Kind == impl.KindPrimary {
			lines = append(lines, "PRIMARY "+attributionLine(e))
		}
	}
	sort.Strings(lines)
	return lines
}

func bypassLines(g *impl.GeoFenceVersionRollover) []string {
	var lines []string
	for _, e := range g.ListEvents(deviceID) {
		if e.Kind == impl.KindBypass {
			lines = append(lines, "BYPASS  "+attributionLine(e))
		}
	}
	sort.Strings(lines)
	return lines
}

func runRound(seed int64) roundResult {
	g := buildRollover()
	batch := canonicalBatch()
	backfill, err := g.BackfillPoints(deviceID, shuffled(batch, seed))
	must(err)

	target := impl.Point{
		DeviceID:    deviceID,
		FenceIDs:    []string{"fence-main", "fence-ovl"},
		DeviceTime:  2000,
		ReceiveTime: 2000,
		Inside:      true,
		Evidence:    "concurrent-2000",
	}
	const workers = 8
	start := make(chan struct{})
	errCh := make(chan error, workers)
	dupCh := make(chan bool, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			result, err := g.IngestPoint(target)
			if err != nil {
				errCh <- err
				return
			}
			dupCh <- result.Duplicate
		}()
	}
	close(start)
	wg.Wait()
	close(errCh)
	close(dupCh)
	for err := range errCh {
		must(err)
	}
	duplicateReports := 0
	for dup := range dupCh {
		if dup {
			duplicateReports++
		}
	}

	return roundResult{
		g:          g,
		count:      g.EventCount(),
		signature:  snapshotSignature(g),
		primaries:  primaryLines(g),
		bypasses:   bypassLines(g),
		backfill:   backfill,
		concurrent: duplicateReports,
	}
}

func fail(format string, args ...any) {
	fmt.Printf("FAIL: "+format+"\n", args...)
	os.Exit(1)
}

func main() {
	fmt.Println("== geo_fence_version_rollover 乱序补传 + 八路并发 一致性核验 ==")

	roundA := runRound(101)
	roundB := runRound(202)

	fmt.Printf("round A: EventCount=%d backfillCreated=%d duplicates=%d outOfWindow=%d concurrentDuplicateReports=%d\n",
		roundA.count, roundA.backfill.Created, roundA.backfill.Duplicates, roundA.backfill.OutOfWindow, roundA.concurrent)
	fmt.Printf("round B: EventCount=%d backfillCreated=%d duplicates=%d outOfWindow=%d concurrentDuplicateReports=%d\n",
		roundB.count, roundB.backfill.Created, roundB.backfill.Duplicates, roundB.backfill.OutOfWindow, roundB.concurrent)

	fmt.Println("\n-- 事件台账（round A，落账顺序）--")
	for _, e := range roundA.g.ListEvents(deviceID) {
		fmt.Printf("  %s\n", eventLine(e))
	}
	fmt.Println("\n-- 主事件归属 --")
	for _, line := range roundA.primaries {
		fmt.Println("  " + line)
	}
	fmt.Println("-- 旁路记录 --")
	for _, line := range roundA.bypasses {
		fmt.Println("  " + line)
	}

	if roundA.count != roundB.count {
		fail("两次独立乱序运行事件条数不一致: %d vs %d", roundA.count, roundB.count)
	}
	if strings.Join(roundA.signature, "\n") != strings.Join(roundB.signature, "\n") {
		fail("两次运行事件明细不一致:\nA=\n%s\nB=\n%s", strings.Join(roundA.signature, "\n"), strings.Join(roundB.signature, "\n"))
	}
	if strings.Join(roundA.primaries, "\n") != strings.Join(roundB.primaries, "\n") {
		fail("两次运行主事件归属不一致:\nA=\n%s\nB=\n%s", strings.Join(roundA.primaries, "\n"), strings.Join(roundB.primaries, "\n"))
	}
	if roundA.concurrent != 8 || roundB.concurrent != 8 {
		fail("八路并发重复上报必须全部识别为 Duplicate, got A=%d B=%d", roundA.concurrent, roundB.concurrent)
	}

	// 口径断言：本场景的确定性期望。
	wantSorted := []int64{1500, 2000, 2000, 3000, 6000, 6000, 7000, 8000}
	if !equalInt64(roundA.backfill.Sorted, wantSorted) {
		fail("排序时刻不符: got %v want %v", roundA.backfill.Sorted, wantSorted)
	}
	if roundA.backfill.Created != 5 || roundA.backfill.Duplicates != 3 || roundA.backfill.OutOfWindow != 1 {
		fail("首批补点口径不符: created=%d duplicates=%d oow=%d",
			roundA.backfill.Created, roundA.backfill.Duplicates, roundA.backfill.OutOfWindow)
	}
	if roundA.count != 5 {
		fail("期望台账 5 条事件（3 主 + 2 旁路），got %d", roundA.count)
	}
	wantPrimaries := []string{
		"PRIMARY t=2000 fence=fence-main version=vm-old dir=enter seg=1",
		"PRIMARY t=6000 fence=fence-main version=vm-new dir=segment seg=2",
		"PRIMARY t=8000 fence=fence-main version=vm-new dir=exit seg=2",
	}
	if strings.Join(roundA.primaries, "\n") != strings.Join(wantPrimaries, "\n") {
		fail("主事件归属与期望不符:\ngot:\n%s\nwant:\n%s",
			strings.Join(roundA.primaries, "\n"), strings.Join(wantPrimaries, "\n"))
	}

	// 同一台账上把同一批点位换一种乱序再补传一遍：台账必须零增长、归属不变。
	replay, err := roundA.g.BackfillPoints(deviceID, shuffled(canonicalBatch(), 777))
	must(err)
	if replay.Created != 0 {
		fail("同批乱序二次补传不得新建事件, created=%d events=%+v", replay.Created, replay.Events)
	}
	if after := roundA.g.EventCount(); after != roundA.count {
		fail("二次补传后事件条数增长: %d -> %d", roundA.count, after)
	}
	replaySig := snapshotSignature(roundA.g)
	if strings.Join(replaySig, "\n") != strings.Join(roundA.signature, "\n") {
		fail("二次补传后事件明细发生变化")
	}
	if strings.Join(primaryLines(roundA.g), "\n") != strings.Join(roundA.primaries, "\n") {
		fail("二次补传后主事件归属发生变化")
	}

	// 快照/恢复一致性与逐字节稳定。
	first, err := roundA.g.Snapshot()
	must(err)
	must(roundA.g.Restore(first))
	second, err := roundA.g.Snapshot()
	must(err)
	if !bytes.Equal(first, second) {
		fail("恢复后两次快照逐字节不一致")
	}
	if strings.Join(snapshotSignature(roundA.g), "\n") != strings.Join(roundA.signature, "\n") {
		fail("恢复后事件明细与导出时不一致")
	}
	if err := roundA.g.Restore([]byte("{not-a-snapshot")); !errors.Is(err, impl.ErrInvalidSnapshot) {
		fail("非法快照载荷应返回 ErrInvalidSnapshot, got %v", err)
	}

	fmt.Println("\nPASS: 两次乱序运行事件条数(5)与主事件归属完全一致；")
	fmt.Println("      同批二次补传零增长；八路并发全部幂等；快照恢复与逐字节一致性通过。")
}

func equalInt64(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
