package task

import (
	"errors"
	"sync"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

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

// GeoGeometryVersionPin stores fence geometry versions and pins every verdict
// to the version that was effective at the original judgement time.
type GeoGeometryVersionPin struct {
	mu          sync.Mutex
	nextRecord  int64
	versions    map[string]map[string]*GeometryVersion
	records     map[string]*Verdict
	pinnedCount map[string]map[string]int
}

// NewGeoGeometryVersionPin builds an empty geometry version store.
func NewGeoGeometryVersionPin() *GeoGeometryVersionPin {
	return &GeoGeometryVersionPin{}
}

// PublishGeometry stores one immutable draft geometry version for a fence.
func (g *GeoGeometryVersionPin) PublishGeometry(fenceID, versionID string, shape Polygon) (GeometryVersion, error) {
	return GeometryVersion{}, errNotImplemented
}

// PinVersion binds a draft version to an effective time and makes it current
// from that instant.
func (g *GeoGeometryVersionPin) PinVersion(fenceID, versionID string, effectiveAt time.Time) (GeometryVersion, error) {
	return GeometryVersion{}, errNotImplemented
}

// ActiveVersion returns the version effective at the given instant.
func (g *GeoGeometryVersionPin) ActiveVersion(fenceID string, at time.Time) (string, error) {
	return "", errNotImplemented
}

// EvaluateAt judges one point against the version effective at the judgement
// instant and records the pinned version number.
func (g *GeoGeometryVersionPin) EvaluateAt(fenceID string, point Point, at time.Time) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

// GetPinnedVerdict returns one stored verdict by record id.
func (g *GeoGeometryVersionPin) GetPinnedVerdict(recordID string) (Verdict, bool) {
	return Verdict{}, false
}

// ReplayHistorical recomputes one historical verdict with the version that was
// effective at the original judgement instant.
func (g *GeoGeometryVersionPin) ReplayHistorical(fenceID, recordID string, replayAt time.Time) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

// ListVersions lists the geometry versions of one fence ordered by effective
// time.
func (g *GeoGeometryVersionPin) ListVersions(fenceID string) []GeometryVersion {
	return nil
}

// RetireVersion marks one non-current version read-only.
func (g *GeoGeometryVersionPin) RetireVersion(fenceID, versionID string) error {
	return errNotImplemented
}

// ExplainVersion describes one version and its pinned verdict count.
func (g *GeoGeometryVersionPin) ExplainVersion(fenceID, versionID string) VersionExplanation {
	return VersionExplanation{}
}

// VersionPinCount counts the verdicts pinned to one version.
func (g *GeoGeometryVersionPin) VersionPinCount(fenceID, versionID string) int {
	return 0
}

// RecordCount counts the verdicts stored for one fence.
func (g *GeoGeometryVersionPin) RecordCount(fenceID string) int {
	return 0
}
