package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
)

var (
	ErrInvalidFence  = errors.New("invalid fence definition")
	ErrFenceExists   = errors.New("fence already registered")
	ErrFenceNotFound = errors.New("fence not found")
	ErrFenceInactive = errors.New("fence is already inactive")
	ErrFenceActive   = errors.New("fence is already active")
	ErrNoFenceOwner  = errors.New("no active fence covers the point")
	ErrPointNotFound = errors.New("point ownership not found")
	ErrInvalidPoint  = errors.New("invalid point")
)

const (
	ReasonSingle   = "single"
	ReasonLevel    = "level"
	ReasonPriority = "priority"
	ReasonSequence = "sequence"
)

// Fence is one rectangular geographic zone with an arbitration rank.
type Fence struct {
	FenceID  string
	Level    int
	Priority int
	Seq      int64
	MinX     float64
	MinY     float64
	MaxX     float64
	MaxY     float64
	Active   bool
}

// Ownership is the unique award of one point to one fence.
type Ownership struct {
	PointID          string
	OwnerFenceID     string
	Candidates       []string
	Associated       []string
	ResolvedLevel    int
	ResolvedPriority int
	Reason           string
	Archived         bool
}

// OwnershipExplanation explains how one ownership award was decided.
type OwnershipExplanation struct {
	PointID      string
	OwnerFenceID string
	Reason       string
	Candidates   []string
	Associated   []string
}

// GeoFenceOwnershipArbiter owns fence registration and point ownership awards.
type GeoFenceOwnershipArbiter struct {
	mu        sync.Mutex
	fences    map[string]Fence
	fenceList []Fence
	ownership map[string]Ownership
	nextSeq   int64
}

// NewGeoFenceOwnershipArbiter builds an empty arbiter.
func NewGeoFenceOwnershipArbiter() *GeoFenceOwnershipArbiter {
	return &GeoFenceOwnershipArbiter{
		fences:    make(map[string]Fence),
		ownership: make(map[string]Ownership),
	}
}

// RegisterFence adds one rectangular fence with its arbitration rank.
func (a *GeoFenceOwnershipArbiter) RegisterFence(fenceID string, level, priority int, minX, minY, maxX, maxY float64) (Fence, error) {
	if strings.TrimSpace(fenceID) == "" || level < 0 || priority < 0 || !(maxX > minX) || !(maxY > minY) {
		return Fence{}, ErrInvalidFence
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, exists := a.fences[fenceID]; exists {
		return Fence{}, ErrFenceExists
	}
	a.nextSeq++
	fence := Fence{
		FenceID:  fenceID,
		Level:    level,
		Priority: priority,
		Seq:      a.nextSeq,
		MinX:     minX,
		MinY:     minY,
		MaxX:     maxX,
		MaxY:     maxY,
		Active:   true,
	}
	a.fences[fenceID] = fence
	a.fenceList = append(a.fenceList, fence)
	return fence, nil
}

// FenceAt returns one registered fence.
func (a *GeoFenceOwnershipArbiter) FenceAt(fenceID string) (Fence, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	fence, ok := a.fences[fenceID]
	return fence, ok
}

// ClassifyPoint lists the active fences covering a point in award order.
func (a *GeoFenceOwnershipArbiter) ClassifyPoint(pointID string, x, y float64) ([]string, error) {
	if strings.TrimSpace(pointID) == "" {
		return nil, ErrInvalidPoint
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	candidates := a.coveringFencesLocked(x, y)
	ids := make([]string, 0, len(candidates))
	for _, fence := range candidates {
		ids = append(ids, fence.FenceID)
	}
	return ids, nil
}

// ResolveOwner awards a point to exactly one active fence.
func (a *GeoFenceOwnershipArbiter) ResolveOwner(pointID string, x, y float64) (Ownership, error) {
	if strings.TrimSpace(pointID) == "" {
		return Ownership{}, ErrInvalidPoint
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if recorded, ok := a.ownership[pointID]; ok {
		a.refreshArchivedLocked(&recorded)
		return recorded, nil
	}
	candidates := a.coveringFencesLocked(x, y)
	if len(candidates) == 0 {
		return Ownership{}, ErrNoFenceOwner
	}
	owner := candidates[0]
	reason := ReasonSingle
	if len(candidates) > 1 {
		runnerUp := candidates[1]
		switch {
		case owner.Level != runnerUp.Level:
			reason = ReasonLevel
		case owner.Priority != runnerUp.Priority:
			reason = ReasonPriority
		default:
			reason = ReasonSequence
		}
	}
	associated := make([]string, 0, len(candidates)-1)
	for _, fence := range candidates[1:] {
		associated = append(associated, fence.FenceID)
	}
	candidateIDs := make([]string, len(candidates))
	for i, fence := range candidates {
		candidateIDs[i] = fence.FenceID
	}
	award := Ownership{
		PointID:          pointID,
		OwnerFenceID:     owner.FenceID,
		Candidates:       candidateIDs,
		Associated:       associated,
		ResolvedLevel:    owner.Level,
		ResolvedPriority: owner.Priority,
		Reason:           reason,
		Archived:         !owner.Active,
	}
	a.ownership[pointID] = award
	return award, nil
}

// ExplainOwner explains a recorded ownership award.
func (a *GeoFenceOwnershipArbiter) ExplainOwner(pointID string) (OwnershipExplanation, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	award, ok := a.ownership[pointID]
	if !ok {
		return OwnershipExplanation{}, ErrPointNotFound
	}
	return OwnershipExplanation{
		PointID:      award.PointID,
		OwnerFenceID: award.OwnerFenceID,
		Reason:       award.Reason,
		Candidates:   append([]string(nil), award.Candidates...),
		Associated:   append([]string(nil), award.Associated...),
	}, nil
}

// QueryOwnership reads a recorded ownership award.
func (a *GeoFenceOwnershipArbiter) QueryOwnership(pointID string) (Ownership, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	award, ok := a.ownership[pointID]
	if !ok {
		return Ownership{}, false
	}
	a.refreshArchivedLocked(&award)
	return award, true
}

// ListOverlaps lists the fences whose rectangles overlap one fence.
func (a *GeoFenceOwnershipArbiter) ListOverlaps(fenceID string) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	target, ok := a.fences[fenceID]
	if !ok {
		return []string{}
	}
	overlaps := make([]string, 0)
	for _, fence := range a.fenceList {
		if fence.FenceID == fenceID {
			continue
		}
		if rectanglesOverlap(target, fence) {
			overlaps = append(overlaps, fence.FenceID)
		}
	}
	return overlaps
}

// DeactivateFence stops a fence from taking new points while keeping history.
func (a *GeoFenceOwnershipArbiter) DeactivateFence(fenceID string) (Fence, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	fence, ok := a.fences[fenceID]
	if !ok {
		return Fence{}, ErrFenceNotFound
	}
	if !fence.Active {
		return Fence{}, ErrFenceInactive
	}
	fence.Active = false
	a.fences[fenceID] = fence
	for i := range a.fenceList {
		if a.fenceList[i].FenceID == fenceID {
			a.fenceList[i] = fence
			break
		}
	}
	for pointID, award := range a.ownership {
		if award.OwnerFenceID == fenceID {
			award.Archived = true
			a.ownership[pointID] = award
		}
	}
	return fence, nil
}

// ReinstateFence returns a fence to service for future points.
func (a *GeoFenceOwnershipArbiter) ReinstateFence(fenceID string) (Fence, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	fence, ok := a.fences[fenceID]
	if !ok {
		return Fence{}, ErrFenceNotFound
	}
	if fence.Active {
		return Fence{}, ErrFenceActive
	}
	fence.Active = true
	a.fences[fenceID] = fence
	for i := range a.fenceList {
		if a.fenceList[i].FenceID == fenceID {
			a.fenceList[i] = fence
			break
		}
	}
	return fence, nil
}

// OwnershipCount counts the points awarded to one fence.
func (a *GeoFenceOwnershipArbiter) OwnershipCount(fenceID string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	count := 0
	for _, award := range a.ownership {
		if award.OwnerFenceID == fenceID {
			count++
		}
	}
	return count
}

// ListOwned lists the points awarded to one fence in identifier order.
func (a *GeoFenceOwnershipArbiter) ListOwned(fenceID string) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	owned := make([]string, 0)
	for _, award := range a.ownership {
		if award.OwnerFenceID == fenceID {
			owned = append(owned, award.PointID)
		}
	}
	sort.Strings(owned)
	return owned
}

// coveringFencesLocked returns the active fences containing (x, y) in
// arbitration precedence: deepest level, then highest priority, then
// earliest creation sequence. Callers must hold a.mu.
func (a *GeoFenceOwnershipArbiter) coveringFencesLocked(x, y float64) []Fence {
	covering := make([]Fence, 0)
	for _, fence := range a.fenceList {
		if fence.Active && fence.contains(x, y) {
			covering = append(covering, fence)
		}
	}
	sort.SliceStable(covering, func(i, j int) bool {
		return fencePrecedes(covering[i], covering[j])
	})
	return covering
}

// refreshArchivedLocked mirrors the current active state of the owner fence
// onto the stored award so deactivation archives history exactly once.
func (a *GeoFenceOwnershipArbiter) refreshArchivedLocked(award *Ownership) {
	owner, ok := a.fences[award.OwnerFenceID]
	if ok && !owner.Active {
		award.Archived = true
	}
}

func (f Fence) contains(x, y float64) bool {
	return x >= f.MinX && x <= f.MaxX && y >= f.MinY && y <= f.MaxY
}

func fencePrecedes(first, second Fence) bool {
	if first.Level != second.Level {
		return first.Level > second.Level
	}
	if first.Priority != second.Priority {
		return first.Priority > second.Priority
	}
	return first.Seq < second.Seq
}

func rectanglesOverlap(first, second Fence) bool {
	return first.MinX < second.MaxX && second.MinX < first.MaxX &&
		first.MinY < second.MaxY && second.MinY < first.MaxY
}
