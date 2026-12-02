package task

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidVersion  = errors.New("invalid geometry version")
	ErrInvalidShape    = errors.New("invalid geometry shape")
	ErrVersionExists   = errors.New("geometry version already exists")
	ErrVersionNotFound = errors.New("geometry version not found")
	ErrFenceNotFound   = errors.New("fence not found")
	ErrEffectiveOrder  = errors.New("effective time must increase")
	ErrNoActiveVersion = errors.New("no active geometry version at the given time")
	ErrVersionRetired  = errors.New("geometry version is retired")
	ErrVersionActive   = errors.New("cannot retire the active geometry version")
	ErrRecordNotFound  = errors.New("verdict record not found")
	ErrInvalidReplay   = errors.New("replay time predates the original verdict")
)

const (
	VersionDraft      = "draft"
	VersionPublished  = "published"
	VersionSuperseded = "superseded"
	VersionRetired    = "retired"

	VerdictPinned   = "pinned"
	VerdictReplayed = "replayed"
)

// Point is one point on the plane used by fence geometry.
type Point struct {
	X float64
	Y float64
}

// Polygon is the immutable ring of one fence geometry version.
type Polygon struct {
	Points []Point
}

// GeometryVersion is one immutable geometry revision of a fence.
type GeometryVersion struct {
	VersionID    string
	FenceID      string
	Shape        Polygon
	EffectiveAt  time.Time
	State        string
	SupersededBy string
}

// Verdict is one pinned point-in-fence judgement.
type Verdict struct {
	RecordID    string
	FenceID     string
	Point       Point
	VersionID   string
	Inside      bool
	EvaluatedAt time.Time
	Replayed    bool
	ReplayAt    time.Time
}

// VersionExplanation describes one geometry version and its usage.
type VersionExplanation struct {
	VersionID    string
	FenceID      string
	State        string
	EffectiveAt  time.Time
	SupersededBy string
	PinnedCount  int
}

type storedGeometryVersion struct {
	GeometryVersion
	sequence int64
	bound    bool
}

// GeoGeometryVersionPin stores fence geometry versions and pins every verdict
// to the version that was effective at the original judgement time.
type GeoGeometryVersionPin struct {
	mu          sync.Mutex
	nextRecord  int64
	nextVersion int64
	versions    map[string]map[string]*storedGeometryVersion
	records     map[string]*Verdict
	pinnedCount map[string]map[string]int
}

// NewGeoGeometryVersionPin builds an empty geometry version store.
func NewGeoGeometryVersionPin() *GeoGeometryVersionPin {
	return &GeoGeometryVersionPin{
		versions:    make(map[string]map[string]*storedGeometryVersion),
		records:     make(map[string]*Verdict),
		pinnedCount: make(map[string]map[string]int),
	}
}

// PublishGeometry stores one immutable draft geometry version for a fence.
func (g *GeoGeometryVersionPin) PublishGeometry(fenceID, versionID string, shape Polygon) (GeometryVersion, error) {
	if strings.TrimSpace(fenceID) == "" || strings.TrimSpace(versionID) == "" {
		return GeometryVersion{}, ErrInvalidVersion
	}
	if len(shape.Points) < 3 {
		return GeometryVersion{}, ErrInvalidShape
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureMapsLocked()

	fenceVersions, exists := g.versions[fenceID]
	if !exists {
		fenceVersions = make(map[string]*storedGeometryVersion)
		g.versions[fenceID] = fenceVersions
	}
	if _, exists := fenceVersions[versionID]; exists {
		return GeometryVersion{}, ErrVersionExists
	}

	g.nextVersion++
	version := &storedGeometryVersion{
		GeometryVersion: GeometryVersion{
			VersionID: versionID,
			FenceID:   fenceID,
			Shape:     clonePolygon(shape),
			State:     VersionDraft,
		},
		sequence: g.nextVersion,
	}
	fenceVersions[versionID] = version
	return cloneVersion(version), nil
}

// PinVersion binds a draft version to an effective time and makes it current
// from that instant.
func (g *GeoGeometryVersionPin) PinVersion(fenceID, versionID string, effectiveAt time.Time) (GeometryVersion, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureMapsLocked()

	fenceVersions, exists := g.versions[fenceID]
	if !exists {
		return GeometryVersion{}, ErrFenceNotFound
	}
	version, exists := fenceVersions[versionID]
	if !exists {
		return GeometryVersion{}, ErrVersionNotFound
	}
	if version.State == VersionRetired {
		return GeometryVersion{}, ErrVersionRetired
	}
	if version.bound {
		return GeometryVersion{}, ErrVersionExists
	}

	latest := latestBoundLocked(fenceVersions)
	if latest != nil && !effectiveAt.After(latest.EffectiveAt) {
		return GeometryVersion{}, ErrEffectiveOrder
	}

	if latest != nil {
		latest.State = VersionSuperseded
		latest.SupersededBy = versionID
	}
	version.EffectiveAt = effectiveAt
	version.State = VersionPublished
	version.SupersededBy = ""
	version.bound = true
	return cloneVersion(version), nil
}

// ActiveVersion returns the version effective at the given instant.
func (g *GeoGeometryVersionPin) ActiveVersion(fenceID string, at time.Time) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	version, err := activeVersionLocked(g.versions[fenceID], at)
	if err != nil {
		return "", err
	}
	return version.VersionID, nil
}

// EvaluateAt judges one point against the version effective at the judgement
// instant and records the pinned version number.
func (g *GeoGeometryVersionPin) EvaluateAt(fenceID string, point Point, at time.Time) (Verdict, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureMapsLocked()

	version, err := activeVersionLocked(g.versions[fenceID], at)
	if err != nil {
		return Verdict{}, err
	}

	g.nextRecord++
	record := &Verdict{
		RecordID:    fmt.Sprintf("rec-%d", g.nextRecord),
		FenceID:     fenceID,
		Point:       point,
		VersionID:   version.VersionID,
		Inside:      pointInPolygon(point, version.Shape),
		EvaluatedAt: at,
	}
	g.records[record.RecordID] = record

	fenceCounts, exists := g.pinnedCount[fenceID]
	if !exists {
		fenceCounts = make(map[string]int)
		g.pinnedCount[fenceID] = fenceCounts
	}
	fenceCounts[version.VersionID]++
	return *record, nil
}

// GetPinnedVerdict returns one stored verdict by record id.
func (g *GeoGeometryVersionPin) GetPinnedVerdict(recordID string) (Verdict, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, exists := g.records[recordID]
	if !exists {
		return Verdict{}, false
	}
	return *record, true
}

// ReplayHistorical recomputes one historical verdict with the version that was
// effective at the original judgement instant.
func (g *GeoGeometryVersionPin) ReplayHistorical(fenceID, recordID string, replayAt time.Time) (Verdict, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureMapsLocked()

	record, exists := g.records[recordID]
	if !exists || record.FenceID != fenceID {
		return Verdict{}, ErrRecordNotFound
	}
	if replayAt.Before(record.EvaluatedAt) {
		return Verdict{}, ErrInvalidReplay
	}

	version, err := activeVersionLocked(g.versions[fenceID], record.EvaluatedAt)
	if err != nil {
		return Verdict{}, err
	}

	record.VersionID = version.VersionID
	record.Inside = pointInPolygon(record.Point, version.Shape)
	record.Replayed = true
	record.ReplayAt = replayAt
	return *record, nil
}

// ListVersions lists the geometry versions of one fence ordered by effective
// time.
func (g *GeoGeometryVersionPin) ListVersions(fenceID string) []GeometryVersion {
	g.mu.Lock()
	defer g.mu.Unlock()

	fenceVersions, exists := g.versions[fenceID]
	if !exists {
		return []GeometryVersion{}
	}

	ordered := make([]*storedGeometryVersion, 0, len(fenceVersions))
	for _, version := range fenceVersions {
		ordered = append(ordered, version)
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		left, right := ordered[i], ordered[j]
		if left.bound != right.bound {
			return left.bound
		}
		if left.bound && !left.EffectiveAt.Equal(right.EffectiveAt) {
			return left.EffectiveAt.Before(right.EffectiveAt)
		}
		return left.sequence < right.sequence
	})

	versions := make([]GeometryVersion, 0, len(ordered))
	for _, version := range ordered {
		versions = append(versions, cloneVersion(version))
	}
	return versions
}

// RetireVersion marks one non-current version read-only.
func (g *GeoGeometryVersionPin) RetireVersion(fenceID, versionID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	fenceVersions, exists := g.versions[fenceID]
	if !exists {
		return ErrFenceNotFound
	}
	version, exists := fenceVersions[versionID]
	if !exists {
		return ErrVersionNotFound
	}
	if version.State == VersionRetired {
		return nil
	}
	if latest := latestBoundLocked(fenceVersions); latest != nil && latest.VersionID == versionID {
		return ErrVersionActive
	}
	version.State = VersionRetired
	return nil
}

// ExplainVersion describes one version and its pinned verdict count.
func (g *GeoGeometryVersionPin) ExplainVersion(fenceID, versionID string) VersionExplanation {
	g.mu.Lock()
	defer g.mu.Unlock()

	fenceVersions, exists := g.versions[fenceID]
	if !exists {
		return VersionExplanation{}
	}
	version, exists := fenceVersions[versionID]
	if !exists {
		return VersionExplanation{}
	}
	return VersionExplanation{
		VersionID:    version.VersionID,
		FenceID:      version.FenceID,
		State:        version.State,
		EffectiveAt:  version.EffectiveAt,
		SupersededBy: version.SupersededBy,
		PinnedCount:  g.pinnedCount[fenceID][versionID],
	}
}

// VersionPinCount counts the verdicts pinned to one version.
func (g *GeoGeometryVersionPin) VersionPinCount(fenceID, versionID string) int {
	g.mu.Lock()
	defer g.mu.Unlock()

	return g.pinnedCount[fenceID][versionID]
}

// RecordCount counts the verdicts stored for one fence.
func (g *GeoGeometryVersionPin) RecordCount(fenceID string) int {
	g.mu.Lock()
	defer g.mu.Unlock()

	count := 0
	for _, record := range g.records {
		if record.FenceID == fenceID {
			count++
		}
	}
	return count
}

func (g *GeoGeometryVersionPin) ensureMapsLocked() {
	if g.versions == nil {
		g.versions = make(map[string]map[string]*storedGeometryVersion)
	}
	if g.records == nil {
		g.records = make(map[string]*Verdict)
	}
	if g.pinnedCount == nil {
		g.pinnedCount = make(map[string]map[string]int)
	}
}

func activeVersionLocked(fenceVersions map[string]*storedGeometryVersion, at time.Time) (*storedGeometryVersion, error) {
	if fenceVersions == nil {
		return nil, ErrFenceNotFound
	}

	var active *storedGeometryVersion
	for _, version := range fenceVersions {
		if !version.bound || version.EffectiveAt.After(at) {
			continue
		}
		if active == nil || version.EffectiveAt.After(active.EffectiveAt) ||
			(version.EffectiveAt.Equal(active.EffectiveAt) && version.sequence > active.sequence) {
			active = version
		}
	}
	if active == nil {
		return nil, ErrNoActiveVersion
	}
	return active, nil
}

func latestBoundLocked(fenceVersions map[string]*storedGeometryVersion) *storedGeometryVersion {
	var latest *storedGeometryVersion
	for _, version := range fenceVersions {
		if !version.bound {
			continue
		}
		if latest == nil || version.EffectiveAt.After(latest.EffectiveAt) ||
			(version.EffectiveAt.Equal(latest.EffectiveAt) && version.sequence > latest.sequence) {
			latest = version
		}
	}
	return latest
}

func cloneVersion(version *storedGeometryVersion) GeometryVersion {
	cloned := version.GeometryVersion
	cloned.Shape = clonePolygon(version.Shape)
	return cloned
}

func clonePolygon(shape Polygon) Polygon {
	points := make([]Point, len(shape.Points))
	copy(points, shape.Points)
	return Polygon{Points: points}
}

func pointInPolygon(point Point, polygon Polygon) bool {
	inside := false
	previous := len(polygon.Points) - 1
	for current := 0; current < len(polygon.Points); current++ {
		start := polygon.Points[previous]
		end := polygon.Points[current]
		if pointOnSegment(point, start, end) {
			return true
		}
		if (start.Y > point.Y) != (end.Y > point.Y) {
			axisX := (end.X-start.X)*(point.Y-start.Y)/(end.Y-start.Y) + start.X
			if point.X < axisX {
				inside = !inside
			}
		}
		previous = current
	}
	return inside
}

func pointOnSegment(point, start, end Point) bool {
	cross := (point.X-start.X)*(end.Y-start.Y) - (point.Y-start.Y)*(end.X-start.X)
	if math.Abs(cross) > 1e-9 {
		return false
	}
	return point.X >= math.Min(start.X, end.X)-1e-9 &&
		point.X <= math.Max(start.X, end.X)+1e-9 &&
		point.Y >= math.Min(start.Y, end.Y)-1e-9 &&
		point.Y <= math.Max(start.Y, end.Y)+1e-9
}
