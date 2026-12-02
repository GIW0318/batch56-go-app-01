package task

import (
	"errors"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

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

// GeoFenceVersionRollover 维护围栏规则版本、点位归属、进出事件与补点合并。
type GeoFenceVersionRollover struct {
	mu sync.Mutex

	lateWindow int64
	versions   map[string]*FenceRuleVersion
	events     []*FenceEvent
	eventIndex map[string]*FenceEvent
	presence   map[string]bool
	lastTime   map[string]int64
	current    map[string]string
	evidence   []Point
	nextSeq    int
}

// NewGeoFenceVersionRollover 建立围栏版本归属台账，lateWindow 为迟到判定窗口（秒）。
func NewGeoFenceVersionRollover(lateWindow int64) *GeoFenceVersionRollover {
	return &GeoFenceVersionRollover{}
}

// CreateVersion 建立一条草稿规则版本。
func (g *GeoFenceVersionRollover) CreateVersion(versionID, fenceID string, priority int, effectiveAt int64) (FenceRuleVersion, error) {
	return FenceRuleVersion{}, errNotImplemented
}

// ActivateVersion 把草稿版本转为生效，并退役同一围栏原生效版本。
func (g *GeoFenceVersionRollover) ActivateVersion(versionID string) (FenceRuleVersion, error) {
	return FenceRuleVersion{}, errNotImplemented
}

// RetireVersion 把生效中的版本转为退役。
func (g *GeoFenceVersionRollover) RetireVersion(versionID string) (FenceRuleVersion, error) {
	return FenceRuleVersion{}, errNotImplemented
}

// IngestPoint 接收一个实时点位并按设备时刻判定版本归属。
func (g *GeoFenceVersionRollover) IngestPoint(p Point) (IngestResult, error) {
	return IngestResult{}, errNotImplemented
}

// BackfillPoints 合并一批离线补点，先按设备时刻排序再逐点判定。
func (g *GeoFenceVersionRollover) BackfillPoints(deviceID string, points []Point) (BackfillResult, error) {
	return BackfillResult{}, errNotImplemented
}

// EvaluateCrossing 返回指定区间内的进出与拆段记录。
func (g *GeoFenceVersionRollover) EvaluateCrossing(deviceID, fenceID string, from, to int64) ([]FenceEvent, error) {
	return nil, errNotImplemented
}

// ListEvents 返回设备的全部归属记录。
func (g *GeoFenceVersionRollover) ListEvents(deviceID string) []FenceEvent {
	return nil
}

// ExplainAttribution 解释某设备时刻命中的版本与归属段。
func (g *GeoFenceVersionRollover) ExplainAttribution(deviceID, fenceID string, deviceTime int64) (AttributionExplanation, error) {
	return AttributionExplanation{}, errNotImplemented
}

// ListVersions 返回某围栏的规则版本，按生效时刻与版本号稳定排序。
func (g *GeoFenceVersionRollover) ListVersions(fenceID string) []FenceRuleVersion {
	return nil
}

// EventCount 返回台账内的事件总数，含旁路证据与拆段记录。
func (g *GeoFenceVersionRollover) EventCount() int {
	return 0
}

// Snapshot 导出可恢复的台账快照。
func (g *GeoFenceVersionRollover) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore 校验快照载荷后整体替换台账状态。
func (g *GeoFenceVersionRollover) Restore(data []byte) error {
	return errNotImplemented
}
