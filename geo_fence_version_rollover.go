package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var (
	ErrInvalidVersion  = errors.New("fence rule version is invalid")
	ErrVersionExists   = errors.New("fence rule version already exists")
	ErrVersionNotFound = errors.New("fence rule version not found")
	ErrVersionState    = errors.New("fence rule version state does not allow the operation")
	ErrInvalidPoint    = errors.New("fence point is invalid")
	ErrFenceUnknown    = errors.New("fence has no rule version for the device time")
	ErrOutOfOrder      = errors.New("fence point is older than the device timeline")
	ErrInvalidSnapshot = errors.New("fence rollover snapshot is invalid")
)

const (
	VersionDraft   = "draft"
	VersionActive  = "active"
	VersionRetired = "retired"

	DirectionEnter   = "enter"
	DirectionExit    = "exit"
	DirectionSegment = "segment"

	KindPrimary = "primary"
	KindBypass  = "bypass"

	EventConfirmed = "confirmed"
	EventBypassed  = "bypassed"
	EventDiscarded = "discarded"
)

const (
	snapshotMagic  = "gsb-batch56-go-app-geo-10/geo-fence-version-rollover"
	snapshotFormat = 1

	keySeparator = "\x00"
)

// FenceRuleVersion 是某个围栏的一条规则版本。
type FenceRuleVersion struct {
	VersionID   string
	FenceID     string
	Priority    int
	EffectiveAt int64
	State       string
}

// Point 是设备上报的一个位置点，FenceIDs 是落在其中的围栏集合。
type Point struct {
	DeviceID    string
	FenceIDs    []string
	DeviceTime  int64
	ReceiveTime int64
	Inside      bool
	Evidence    string
}

// FenceEvent 是围栏进出或版本拆段产生的一条归属记录。
type FenceEvent struct {
	EventID     string
	DeviceID    string
	FenceID     string
	VersionID   string
	Direction   string
	Kind        string
	State       string
	DeviceTime  int64
	ReceiveTime int64
	Segment     int
	Evidence    string
}

// IngestResult 描述单点接收的结果。
type IngestResult struct {
	Events    []FenceEvent
	Created   int
	Duplicate bool
	Late      bool
}

// BackfillResult 描述一批离线补点合并后的结果。
type BackfillResult struct {
	DeviceID    string
	Received    int
	Sorted      []int64
	Events      []FenceEvent
	Created     int
	Duplicates  int
	Late        int
	OutOfWindow int
	Evidence    []Point
}

// AttributionSegment 是一段归属于同一版本的连续在场。
type AttributionSegment struct {
	VersionID string
	FenceID   string
	From      int64
	To        int64
	Segment   int
	Primary   bool
}

// AttributionExplanation 解释某设备时刻的版本归属。
type AttributionExplanation struct {
	DeviceID     string
	FenceID      string
	DeviceTime   int64
	VersionID    string
	VersionState string
	Priority     int
	Segments     []AttributionSegment
	Reason       string
}

// snapshotDoc 是台账的确定性序列化形状。
type snapshotDoc struct {
	Magic      string             `json:"magic"`
	Format     int                `json:"format"`
	LateWindow int64              `json:"late_window"`
	NextSeq    int                `json:"next_seq"`
	Versions   []FenceRuleVersion `json:"versions"`
	Events     []FenceEvent       `json:"events"`
	Presence   map[string]bool    `json:"presence"`
	Current    map[string]string  `json:"current"`
	SegmentNo  map[string]int     `json:"segment_no"`
	LastTime   map[string]int64   `json:"last_time"`
	PointSeen  map[string]bool    `json:"point_seen"`
	Evidence   []Point            `json:"evidence"`
}

// GeoFenceVersionRollover 维护围栏规则版本、点位归属、进出事件与补点合并。
//
// 所有公开方法都在同一把互斥锁内完成“校验 / 版本选择 / 幂等登记 / 状态推进 /
// 快照导出”，因此并发重复上报只可能落一条事件，快照也不会读到半更新台账。
type GeoFenceVersionRollover struct {
	mu sync.Mutex

	lateWindow int64

	// versions 以 VersionID 为键。
	versions map[string]*FenceRuleVersion
	// events 按落账顺序保存全部记录（含旁路与拆段）。
	events []*FenceEvent
	// eventIndex 以 (deviceID, fenceID, deviceTime) 三元组为键，是幂等索引。
	eventIndex map[string]*FenceEvent

	// presence 以 presenceKey 为键记录设备是否仍在围栏内。
	presence map[string]bool
	// current 以 presenceKey 为键记录当前在场段命中的版本 ID；不在场为空串。
	current map[string]string
	// segmentNo 以 presenceKey 为键记录当前在场段序号（从 1 递增）。
	segmentNo map[string]int

	// lastTime 以 DeviceID 为键记录该设备已推进到的最大设备时刻。
	lastTime map[string]int64
	// pointSeen 记录已并入的点位内容指纹，保证同一批补点重复到达不再驱动状态机。
	pointSeen map[string]bool
	// evidence 登记超窗点位证据。
	evidence []Point

	nextSeq int
}

// NewGeoFenceVersionRollover 建立围栏版本归属台账，lateWindow 为迟到判定窗口（秒）。
func NewGeoFenceVersionRollover(lateWindow int64) *GeoFenceVersionRollover {
	return &GeoFenceVersionRollover{
		lateWindow: lateWindow,
		versions:   make(map[string]*FenceRuleVersion),
		events:     make([]*FenceEvent, 0),
		eventIndex: make(map[string]*FenceEvent),
		presence:   make(map[string]bool),
		current:    make(map[string]string),
		segmentNo:  make(map[string]int),
		lastTime:   make(map[string]int64),
		pointSeen:  make(map[string]bool),
		evidence:   make([]Point, 0),
	}
}

func tripleKey(deviceID, fenceID string, deviceTime int64) string {
	return deviceID + keySeparator + fenceID + keySeparator + strconv.FormatInt(deviceTime, 10)
}

func presenceKey(deviceID, fenceID string) string {
	return deviceID + keySeparator + fenceID
}

func pointFingerprint(p Point) string {
	fences := append([]string(nil), p.FenceIDs...)
	sort.Strings(fences)
	return strings.Join([]string{
		p.DeviceID,
		strconv.FormatInt(p.DeviceTime, 10),
		strconv.FormatInt(p.ReceiveTime, 10),
		strconv.FormatBool(p.Inside),
		strings.Join(fences, ","),
		p.Evidence,
	}, keySeparator)
}

func uniqueSortedFences(fences []string) []string {
	seen := make(map[string]struct{}, len(fences))
	out := make([]string, 0, len(fences))
	for _, fence := range fences {
		if _, ok := seen[fence]; ok {
			continue
		}
		seen[fence] = struct{}{}
		out = append(out, fence)
	}
	sort.Strings(out)
	return out
}

func clonePoint(p Point) Point {
	p.FenceIDs = append([]string(nil), p.FenceIDs...)
	return p
}

func validatePoint(p Point) error {
	if p.DeviceID == "" {
		return ErrInvalidPoint
	}
	if p.DeviceTime <= 0 {
		return ErrInvalidPoint
	}
	if p.ReceiveTime < p.DeviceTime {
		return ErrInvalidPoint
	}
	if p.Inside && len(p.FenceIDs) == 0 {
		return ErrInvalidPoint
	}
	return nil
}

// CreateVersion 建立一条草稿规则版本。
func (g *GeoFenceVersionRollover) CreateVersion(versionID, fenceID string, priority int, effectiveAt int64) (FenceRuleVersion, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if versionID == "" || priority < 0 || effectiveAt <= 0 {
		return FenceRuleVersion{}, ErrInvalidVersion
	}
	if _, exists := g.versions[versionID]; exists {
		return FenceRuleVersion{}, ErrVersionExists
	}
	version := &FenceRuleVersion{
		VersionID:   versionID,
		FenceID:     fenceID,
		Priority:    priority,
		EffectiveAt: effectiveAt,
		State:       VersionDraft,
	}
	g.versions[versionID] = version
	return *version, nil
}

// ActivateVersion 把草稿版本转为生效，并退役同一围栏原生效版本。
func (g *GeoFenceVersionRollover) ActivateVersion(versionID string) (FenceRuleVersion, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	version, ok := g.versions[versionID]
	if !ok {
		return FenceRuleVersion{}, ErrVersionNotFound
	}
	if version.State != VersionDraft {
		return FenceRuleVersion{}, ErrVersionState
	}
	version.State = VersionActive
	for _, other := range g.versions {
		if other.VersionID != version.VersionID &&
			other.FenceID == version.FenceID &&
			other.State == VersionActive {
			other.State = VersionRetired
		}
	}
	return *version, nil
}

// RetireVersion 把生效中的版本转为退役。
func (g *GeoFenceVersionRollover) RetireVersion(versionID string) (FenceRuleVersion, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	version, ok := g.versions[versionID]
	if !ok {
		return FenceRuleVersion{}, ErrVersionNotFound
	}
	if version.State != VersionActive {
		return FenceRuleVersion{}, ErrVersionState
	}
	version.State = VersionRetired
	return *version, nil
}

// selectVersionLocked 按设备时刻选择不晚于它的最新非草稿版本。
// 退役版本仍参与历史归属；接收时刻不参与选择。调用方须持有 g.mu。
func (g *GeoFenceVersionRollover) selectVersionLocked(fenceID string, deviceTime int64) *FenceRuleVersion {
	var best *FenceRuleVersion
	for _, version := range g.versions {
		if version.FenceID != fenceID || version.State == VersionDraft {
			continue
		}
		if version.EffectiveAt > deviceTime {
			continue
		}
		if best == nil ||
			version.EffectiveAt > best.EffectiveAt ||
			(version.EffectiveAt == best.EffectiveAt && version.VersionID > best.VersionID) {
			best = version
		}
	}
	return best
}

// resolvePointVersionsLocked 为点位声明的每个围栏解析设备时刻命中的版本。
func (g *GeoFenceVersionRollover) resolvePointVersionsLocked(p Point) (map[string]*FenceRuleVersion, error) {
	resolved := make(map[string]*FenceRuleVersion)
	if !p.Inside {
		return resolved, nil
	}
	for _, fenceID := range uniqueSortedFences(p.FenceIDs) {
		version := g.selectVersionLocked(fenceID, p.DeviceTime)
		if version == nil {
			return nil, ErrFenceUnknown
		}
		resolved[fenceID] = version
	}
	return resolved, nil
}

func (g *GeoFenceVersionRollover) priorityOfVersionLocked(versionID string) int {
	if version, ok := g.versions[versionID]; ok {
		return version.Priority
	}
	return 0
}

// newEventLocked 生成一条事件、追加台账并登记三元组幂等索引。调用方须持有锁。
func (g *GeoFenceVersionRollover) newEventLocked(p Point, fenceID string, version *FenceRuleVersion, direction string, segmentNo int) *FenceEvent {
	g.nextSeq++
	event := &FenceEvent{
		EventID:     fmt.Sprintf("evt-%010d", g.nextSeq),
		DeviceID:    p.DeviceID,
		FenceID:     fenceID,
		VersionID:   version.VersionID,
		Direction:   direction,
		DeviceTime:  p.DeviceTime,
		ReceiveTime: p.ReceiveTime,
		Segment:     segmentNo,
		Evidence:    p.Evidence,
	}
	g.events = append(g.events, event)
	g.eventIndex[tripleKey(p.DeviceID, fenceID, p.DeviceTime)] = event
	return event
}

// presentFencesLocked 返回设备当前仍在内的围栏编号（排序）。
func (g *GeoFenceVersionRollover) presentFencesLocked(deviceID string) []string {
	prefix := deviceID + keySeparator
	fences := make([]string, 0)
	for key, inside := range g.presence {
		if inside && strings.HasPrefix(key, prefix) {
			fences = append(fences, strings.TrimPrefix(key, prefix))
		}
	}
	sort.Strings(fences)
	return fences
}

// applyPointLocked 把一个已通过校验与窗口判定的点位并入状态机，返回本次新建事件。
// 同一三元组已登记时跳过，保证重复到达不二次生成。调用方须持有锁。
func (g *GeoFenceVersionRollover) applyPointLocked(p Point, resolved map[string]*FenceRuleVersion) []*FenceEvent {
	created := make([]*FenceEvent, 0)

	insideFences := []string{}
	if p.Inside {
		insideFences = uniqueSortedFences(p.FenceIDs)
	}
	insideSet := make(map[string]bool, len(insideFences))
	for _, fenceID := range insideFences {
		insideSet[fenceID] = true
	}

	// 本点在内的围栏：首点 / 状态翻转记 enter；连续在场且版本变化补 segment。
	for _, fenceID := range insideFences {
		pk := presenceKey(p.DeviceID, fenceID)
		tk := tripleKey(p.DeviceID, fenceID, p.DeviceTime)
		version := resolved[fenceID]

		if !g.presence[pk] {
			if g.eventIndex[tk] != nil {
				continue
			}
			g.presence[pk] = true
			g.current[pk] = version.VersionID
			g.segmentNo[pk] = 1
			created = append(created, g.newEventLocked(p, fenceID, version, DirectionEnter, 1))
			continue
		}

		currentVersionID := g.current[pk]
		if currentVersionID != version.VersionID {
			if g.eventIndex[tk] != nil {
				continue
			}
			nextSegment := g.segmentNo[pk] + 1
			g.segmentNo[pk] = nextSegment
			g.current[pk] = version.VersionID
			created = append(created, g.newEventLocked(p, fenceID, version, DirectionSegment, nextSegment))
		}
	}

	// 本点不在的围栏：关闭此前在内的每个围栏，逐一生成 exit。
	for _, fenceID := range g.presentFencesLocked(p.DeviceID) {
		if insideSet[fenceID] {
			continue
		}
		pk := presenceKey(p.DeviceID, fenceID)
		tk := tripleKey(p.DeviceID, fenceID, p.DeviceTime)

		if g.eventIndex[tk] != nil {
			g.presence[pk] = false
			g.current[pk] = ""
			continue
		}

		version := g.versions[g.current[pk]]
		if version == nil {
			version = g.selectVersionLocked(fenceID, p.DeviceTime)
		}
		segmentNo := g.segmentNo[pk]
		created = append(created, g.newEventLocked(p, fenceID, version, DirectionExit, segmentNo))

		g.presence[pk] = false
		g.current[pk] = ""
		delete(g.segmentNo, pk)
	}

	return created
}

// reconcileAllLocked 按 (设备, 设备时刻) 分组裁定主事件：优先级最高者 confirmed/primary，
// 其余 bypassed/bypass；同优先级按围栏编号升序。单事件组的唯一记录即主事件。
// 调用方须持有锁。
func (g *GeoFenceVersionRollover) reconcileAllLocked() {
	groups := make(map[string][]*FenceEvent)
	for _, event := range g.events {
		groupKey := event.DeviceID + keySeparator + strconv.FormatInt(event.DeviceTime, 10)
		groups[groupKey] = append(groups[groupKey], event)
	}
	for _, group := range groups {
		sort.SliceStable(group, func(i, j int) bool {
			pi := g.priorityOfVersionLocked(group[i].VersionID)
			pj := g.priorityOfVersionLocked(group[j].VersionID)
			if pi != pj {
				return pi > pj
			}
			if group[i].FenceID != group[j].FenceID {
				return group[i].FenceID < group[j].FenceID
			}
			return group[i].EventID < group[j].EventID
		})
		for index, event := range group {
			if index == 0 {
				event.Kind = KindPrimary
				event.State = EventConfirmed
			} else {
				event.Kind = KindBypass
				event.State = EventBypassed
			}
		}
	}
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// IngestPoint 接收一个实时点位并按设备时刻判定版本归属。
func (g *GeoFenceVersionRollover) IngestPoint(p Point) (IngestResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if err := validatePoint(p); err != nil {
		return IngestResult{}, err
	}

	resolved, err := g.resolvePointVersionsLocked(p)
	if err != nil {
		return IngestResult{}, err
	}

	// 超窗点位只登记证据，不产生事件、不推进时间线、不登记幂等三元组。
	if p.ReceiveTime-p.DeviceTime > g.lateWindow {
		g.evidence = append(g.evidence, clonePoint(p))
		return IngestResult{Late: true}, nil
	}

	// 幂等优先于乱序：同一三元组即使早于设备最新处理时刻也按重复返回。
	if p.Inside && len(p.FenceIDs) > 0 {
		allDuplicate := true
		for _, fenceID := range uniqueSortedFences(p.FenceIDs) {
			if g.eventIndex[tripleKey(p.DeviceID, fenceID, p.DeviceTime)] == nil {
				allDuplicate = false
				break
			}
		}
		if allDuplicate {
			return IngestResult{Duplicate: true}, nil
		}
	}

	if p.DeviceTime < g.lastTime[p.DeviceID] {
		return IngestResult{}, ErrOutOfOrder
	}

	created := g.applyPointLocked(p, resolved)
	g.lastTime[p.DeviceID] = maxInt64(g.lastTime[p.DeviceID], p.DeviceTime)
	g.reconcileAllLocked()

	events := make([]FenceEvent, 0, len(created))
	for _, event := range created {
		events = append(events, *event)
	}
	return IngestResult{Events: events, Created: len(created)}, nil
}

// backfillPlan 是排序后逐点判定的中间计划。
type backfillPlan struct {
	point    Point
	resolved map[string]*FenceRuleVersion
	late     bool
}

// BackfillPoints 合并一批离线补点，先按设备时刻排序再逐点判定。
func (g *GeoFenceVersionRollover) BackfillPoints(deviceID string, points []Point) (BackfillResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if deviceID == "" {
		return BackfillResult{}, ErrInvalidPoint
	}

	normalized := make([]Point, len(points))
	for index, p := range points {
		p.DeviceID = deviceID
		normalized[index] = clonePoint(p)
	}
	for _, p := range normalized {
		if err := validatePoint(p); err != nil {
			return BackfillResult{}, err
		}
	}

	// 设备时刻升序；同刻用接收时刻、内外状态、围栏集合与证据做确定性兜底，
	// 使结果只取决于点位多重集，与乱序到达顺序无关。
	sort.SliceStable(normalized, func(i, j int) bool {
		a, b := normalized[i], normalized[j]
		if a.DeviceTime != b.DeviceTime {
			return a.DeviceTime < b.DeviceTime
		}
		if a.ReceiveTime != b.ReceiveTime {
			return a.ReceiveTime < b.ReceiveTime
		}
		if a.Inside != b.Inside {
			return a.Inside && !b.Inside
		}
		fa := strings.Join(uniqueSortedFences(a.FenceIDs), ",")
		fb := strings.Join(uniqueSortedFences(b.FenceIDs), ",")
		if fa != fb {
			return fa < fb
		}
		return a.Evidence < b.Evidence
	})

	// 先完成全部版本解析与窗口归类，任一硬性错误都不在台账上留下半批状态。
	plans := make([]backfillPlan, 0, len(normalized))
	for _, p := range normalized {
		resolved, err := g.resolvePointVersionsLocked(p)
		if err != nil {
			return BackfillResult{}, err
		}
		late := p.ReceiveTime-p.DeviceTime > g.lateWindow
		plans = append(plans, backfillPlan{point: p, resolved: resolved, late: late})
	}

	result := BackfillResult{
		DeviceID: deviceID,
		Received: len(normalized),
		Sorted:   make([]int64, 0, len(normalized)),
		Events:   make([]FenceEvent, 0),
		Evidence: make([]Point, 0),
	}
	createdPointers := make([]*FenceEvent, 0)

	for _, plan := range plans {
		p := plan.point
		result.Sorted = append(result.Sorted, p.DeviceTime)

		if plan.late {
			result.OutOfWindow++
			result.Evidence = append(result.Evidence, clonePoint(p))
			fingerprint := pointFingerprint(p)
			if !g.pointSeen[fingerprint] {
				g.pointSeen[fingerprint] = true
				g.evidence = append(g.evidence, clonePoint(p))
			}
			continue
		}

		fingerprint := pointFingerprint(p)
		replayedPoint := g.pointSeen[fingerprint]
		if !replayedPoint {
			g.pointSeen[fingerprint] = true
		}

		// 批次内或台账中已存在的三元组计入重复，不二次生成。
		duplicateTriples := 0
		if p.Inside {
			for _, fenceID := range uniqueSortedFences(p.FenceIDs) {
				if g.eventIndex[tripleKey(deviceID, fenceID, p.DeviceTime)] != nil {
					duplicateTriples++
				}
			}
		}
		result.Duplicates += duplicateTriples

		if replayedPoint {
			continue
		}

		created := g.applyPointLocked(p, plan.resolved)
		createdPointers = append(createdPointers, created...)
		g.lastTime[deviceID] = maxInt64(g.lastTime[deviceID], p.DeviceTime)
	}

	result.Late = result.OutOfWindow

	g.reconcileAllLocked()

	for _, event := range createdPointers {
		result.Events = append(result.Events, *event)
	}
	result.Created = len(createdPointers)
	return result, nil
}

// EvaluateCrossing 返回指定区间内的进出与拆段记录，按设备时刻与事件编号排序。
func (g *GeoFenceVersionRollover) EvaluateCrossing(deviceID, fenceID string, from, to int64) ([]FenceEvent, error) {
	if from > to {
		return nil, ErrInvalidPoint
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	events := make([]FenceEvent, 0)
	for _, event := range g.events {
		if event.DeviceID != deviceID || event.FenceID != fenceID {
			continue
		}
		if event.DeviceTime < from || event.DeviceTime > to {
			continue
		}
		events = append(events, *event)
	}
	sort.SliceStable(events, func(i, j int) bool {
		if events[i].DeviceTime != events[j].DeviceTime {
			return events[i].DeviceTime < events[j].DeviceTime
		}
		return events[i].EventID < events[j].EventID
	})
	return events, nil
}

// ListEvents 返回设备的全部归属记录（落账顺序）。
func (g *GeoFenceVersionRollover) ListEvents(deviceID string) []FenceEvent {
	g.mu.Lock()
	defer g.mu.Unlock()

	events := make([]FenceEvent, 0)
	for _, event := range g.events {
		if event.DeviceID == deviceID {
			events = append(events, *event)
		}
	}
	return events
}

// segmentsContainingLocked 从事件流重建该围栏的连续在场段，并返回包含 deviceTime 的段。
func (g *GeoFenceVersionRollover) segmentsContainingLocked(deviceID, fenceID string, deviceTime int64, hitVersionID string) []AttributionSegment {
	segments := make([]AttributionSegment, 0)
	openIndex := -1

	for _, event := range g.events {
		if event.DeviceID != deviceID || event.FenceID != fenceID {
			continue
		}
		switch event.Direction {
		case DirectionEnter:
			segments = append(segments, AttributionSegment{
				VersionID: event.VersionID,
				FenceID:   fenceID,
				From:      event.DeviceTime,
				Segment:   event.Segment,
			})
			openIndex = len(segments) - 1
		case DirectionSegment:
			if openIndex >= 0 {
				segments[openIndex].To = event.DeviceTime
			}
			segments = append(segments, AttributionSegment{
				VersionID: event.VersionID,
				FenceID:   fenceID,
				From:      event.DeviceTime,
				Segment:   event.Segment,
			})
			openIndex = len(segments) - 1
		case DirectionExit:
			if openIndex >= 0 {
				segments[openIndex].To = event.DeviceTime
				openIndex = -1
			}
		}
	}

	containing := make([]AttributionSegment, 0)
	for _, segment := range segments {
		if segment.From > deviceTime {
			continue
		}
		if segment.To != 0 && deviceTime > segment.To {
			continue
		}
		segment.Primary = segment.VersionID == hitVersionID
		containing = append(containing, segment)
	}
	return containing
}

// ExplainAttribution 解释某设备时刻命中的版本与归属段。
func (g *GeoFenceVersionRollover) ExplainAttribution(deviceID, fenceID string, deviceTime int64) (AttributionExplanation, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	version := g.selectVersionLocked(fenceID, deviceTime)
	if version == nil {
		return AttributionExplanation{}, ErrFenceUnknown
	}

	segments := g.segmentsContainingLocked(deviceID, fenceID, deviceTime, version.VersionID)
	reason := fmt.Sprintf(
		"设备时刻 %d 按设备时间选择不晚于该时刻的最新非草稿版本 %s（围栏 %s，状态 %s，优先级 %d，生效时刻 %d）；退役版本仍服务历史，接收时刻不参与版本选择。",
		deviceTime, version.VersionID, fenceID, version.State, version.Priority, version.EffectiveAt,
	)
	return AttributionExplanation{
		DeviceID:     deviceID,
		FenceID:      fenceID,
		DeviceTime:   deviceTime,
		VersionID:    version.VersionID,
		VersionState: version.State,
		Priority:     version.Priority,
		Segments:     segments,
		Reason:       reason,
	}, nil
}

// ListVersions 返回某围栏的规则版本，按生效时刻与版本号稳定排序。
func (g *GeoFenceVersionRollover) ListVersions(fenceID string) []FenceRuleVersion {
	g.mu.Lock()
	defer g.mu.Unlock()

	versions := make([]FenceRuleVersion, 0)
	for _, version := range g.versions {
		if version.FenceID == fenceID {
			versions = append(versions, *version)
		}
	}
	sort.Slice(versions, func(i, j int) bool {
		if versions[i].EffectiveAt != versions[j].EffectiveAt {
			return versions[i].EffectiveAt < versions[j].EffectiveAt
		}
		return versions[i].VersionID < versions[j].VersionID
	})
	return versions
}

// EventCount 返回台账内的事件总数，含旁路证据与拆段记录。
func (g *GeoFenceVersionRollover) EventCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.events)
}

func cloneStringBoolMap(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func cloneStringStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func cloneStringIntMap(in map[string]int) map[string]int {
	out := make(map[string]int, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func cloneStringInt64Map(in map[string]int64) map[string]int64 {
	out := make(map[string]int64, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

// Snapshot 导出可恢复的台账快照；调用期间持有临界区，导出的是一致状态。
func (g *GeoFenceVersionRollover) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	versions := make([]FenceRuleVersion, 0, len(g.versions))
	for _, version := range g.versions {
		versions = append(versions, *version)
	}
	sort.Slice(versions, func(i, j int) bool {
		return versions[i].VersionID < versions[j].VersionID
	})

	events := make([]FenceEvent, 0, len(g.events))
	for _, event := range g.events {
		events = append(events, *event)
	}
	evidence := make([]Point, 0, len(g.evidence))
	for _, point := range g.evidence {
		evidence = append(evidence, clonePoint(point))
	}

	doc := snapshotDoc{
		Magic:      snapshotMagic,
		Format:     snapshotFormat,
		LateWindow: g.lateWindow,
		NextSeq:    g.nextSeq,
		Versions:   versions,
		Events:     events,
		Presence:   cloneStringBoolMap(g.presence),
		Current:    cloneStringStringMap(g.current),
		SegmentNo:  cloneStringIntMap(g.segmentNo),
		LastTime:   cloneStringInt64Map(g.lastTime),
		PointSeen:  cloneStringBoolMap(g.pointSeen),
		Evidence:   evidence,
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("encode rollover snapshot: %w", err)
	}
	return data, nil
}

// Restore 校验快照载荷后整体替换台账状态；非法载荷返回 ErrInvalidSnapshot 且不改动当前台账。
func (g *GeoFenceVersionRollover) Restore(data []byte) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	var doc snapshotDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return ErrInvalidSnapshot
	}
	if doc.Magic != snapshotMagic || doc.Format != snapshotFormat {
		return ErrInvalidSnapshot
	}

	versionIDs := make(map[string]struct{}, len(doc.Versions))
	for _, version := range doc.Versions {
		if version.VersionID == "" {
			return ErrInvalidSnapshot
		}
		switch version.State {
		case VersionDraft, VersionActive, VersionRetired:
		default:
			return ErrInvalidSnapshot
		}
		if _, exists := versionIDs[version.VersionID]; exists {
			return ErrInvalidSnapshot
		}
		versionIDs[version.VersionID] = struct{}{}
	}

	eventIDs := make(map[string]struct{}, len(doc.Events))
	triples := make(map[string]struct{}, len(doc.Events))
	for _, event := range doc.Events {
		if event.EventID == "" || event.DeviceID == "" || event.FenceID == "" {
			return ErrInvalidSnapshot
		}
		if _, exists := eventIDs[event.EventID]; exists {
			return ErrInvalidSnapshot
		}
		eventIDs[event.EventID] = struct{}{}
		triple := tripleKey(event.DeviceID, event.FenceID, event.DeviceTime)
		if _, exists := triples[triple]; exists {
			return ErrInvalidSnapshot
		}
		if event.VersionID != "" {
			if _, ok := versionIDs[event.VersionID]; !ok {
				return ErrInvalidSnapshot
			}
		}
	}

	// 校验通过，整体替换。
	g.lateWindow = doc.LateWindow
	g.nextSeq = doc.NextSeq

	g.versions = make(map[string]*FenceRuleVersion, len(doc.Versions))
	for index := range doc.Versions {
		version := doc.Versions[index]
		g.versions[version.VersionID] = &version
	}

	g.events = make([]*FenceEvent, 0, len(doc.Events))
	g.eventIndex = make(map[string]*FenceEvent, len(doc.Events))
	for index := range doc.Events {
		event := doc.Events[index]
		eventPointer := &event
		g.events = append(g.events, eventPointer)
		g.eventIndex[tripleKey(event.DeviceID, event.FenceID, event.DeviceTime)] = eventPointer
	}

	g.presence = cloneStringBoolMap(doc.Presence)
	g.current = cloneStringStringMap(doc.Current)
	g.segmentNo = cloneStringIntMap(doc.SegmentNo)
	g.lastTime = cloneStringInt64Map(doc.LastTime)
	g.pointSeen = cloneStringBoolMap(doc.PointSeen)
	g.evidence = make([]Point, 0, len(doc.Evidence))
	for _, point := range doc.Evidence {
		g.evidence = append(g.evidence, clonePoint(point))
	}
	return nil
}
