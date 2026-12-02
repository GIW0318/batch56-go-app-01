package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidNaturalKey  = errors.New("invalid natural key")
	ErrInvalidRequired    = errors.New("invalid required material set")
	ErrDossierNotFound    = errors.New("dossier not found")
	ErrInvalidMaterial    = errors.New("invalid material")
	ErrDossierNotReady    = errors.New("dossier is not ready for review")
	ErrConflictNotFound   = errors.New("material conflict not found")
	ErrConflictResolved   = errors.New("material conflict already resolved")
	ErrConflictUnresolved = errors.New("dossier still has unresolved material conflicts")
	ErrDossierState       = errors.New("dossier state does not allow the operation")
	ErrBadSnapshot        = errors.New("malformed dossier snapshot")
)

// Dossier states.
const (
	DossierCollecting = "collecting"
	DossierReady      = "ready"
	DossierInReview   = "in_review"
	DossierApproved   = "approved"
	DossierRejected   = "rejected"
)

// Conflict states.
const (
	ConflictPending  = "pending"
	ConflictResolved = "resolved"
)

const snapshotFormat = 1

// Material is one material item identified by material type plus content digest.
type Material struct {
	MaterialID  string
	Type        string
	Digest      string
	Sources     []string
	Selected    bool
	ConflictRef string
}

// Conflict keeps the competing digests of one material type until the applicant decides.
type Conflict struct {
	ConflictID     string
	Type           string
	Digests        []string
	State          string
	SelectedDigest string
	ResolvedAt     string
}

// Dossier is one onboarding file for a natural key.
type Dossier struct {
	DossierID     string
	NaturalKey    string
	State         string
	Version       int
	Required      []string
	ConflictCount int
}

type materialRecord struct {
	MaterialID string   `json:"material_id"`
	Type       string   `json:"type"`
	Digest     string   `json:"digest"`
	Sources    []string `json:"sources"`
	Sequence   uint64   `json:"sequence"`
}

type conflictRecord struct {
	ConflictID     string   `json:"conflict_id"`
	Type           string   `json:"type"`
	Digests        []string `json:"digests"`
	State          string   `json:"state"`
	SelectedDigest string   `json:"selected_digest,omitempty"`
	ResolvedAt     string   `json:"resolved_at,omitempty"`
	Sequence       uint64   `json:"sequence"`
}

type dossierRecord struct {
	DossierID       string
	NaturalKey      string
	State           string
	Version         int
	Required        []string
	Sequence        uint64
	Materials       []*materialRecord
	ReviewMaterials []*materialRecord
	Supplements     []*materialRecord
	Conflicts       []*conflictRecord

	materialByKey   map[string]*materialRecord
	supplementByKey map[string]*materialRecord
	currentConflict map[string]*conflictRecord
}

// OnboardingIntakeAssembler merges multi-channel material submissions into one dossier.
type OnboardingIntakeAssembler struct {
	mu sync.RWMutex

	dossiers     map[string]*dossierRecord
	byNaturalKey map[string]string

	nextDossier  uint64
	nextMaterial uint64
	nextConflict uint64
}

type snapshotMaterial struct {
	MaterialID string   `json:"material_id"`
	Type       string   `json:"type"`
	Digest     string   `json:"digest"`
	Sources    []string `json:"sources"`
	Sequence   uint64   `json:"sequence"`
}

type snapshotConflict struct {
	ConflictID     string   `json:"conflict_id"`
	Type           string   `json:"type"`
	Digests        []string `json:"digests"`
	State          string   `json:"state"`
	SelectedDigest string   `json:"selected_digest,omitempty"`
	ResolvedAt     string   `json:"resolved_at,omitempty"`
	Sequence       uint64   `json:"sequence"`
}

type snapshotDossier struct {
	DossierID       string             `json:"dossier_id"`
	NaturalKey      string             `json:"natural_key"`
	State           string             `json:"state"`
	Version         int                `json:"version"`
	Required        []string           `json:"required"`
	Sequence        uint64             `json:"sequence"`
	Materials       []snapshotMaterial `json:"materials"`
	ReviewMaterials []snapshotMaterial `json:"review_materials"`
	Supplements     []snapshotMaterial `json:"supplements"`
	Conflicts       []snapshotConflict `json:"conflicts"`
}

type snapshotData struct {
	Format       int               `json:"format"`
	NextDossier  uint64            `json:"next_dossier"`
	NextMaterial uint64            `json:"next_material"`
	NextConflict uint64            `json:"next_conflict"`
	Dossiers     []snapshotDossier `json:"dossiers"`
}

// NewOnboardingIntakeAssembler builds an empty intake assembler.
func NewOnboardingIntakeAssembler() *OnboardingIntakeAssembler {
	return &OnboardingIntakeAssembler{
		dossiers:     make(map[string]*dossierRecord),
		byNaturalKey: make(map[string]string),
	}
}

// OpenDossier opens or returns the single dossier of one natural key.
func (a *OnboardingIntakeAssembler) OpenDossier(naturalKey string, required []string) (Dossier, error) {
	if strings.TrimSpace(naturalKey) == "" {
		return Dossier{}, ErrInvalidNaturalKey
	}
	if len(required) == 0 {
		return Dossier{}, ErrInvalidRequired
	}
	seen := make(map[string]struct{}, len(required))
	for _, materialType := range required {
		if strings.TrimSpace(materialType) == "" {
			return Dossier{}, ErrInvalidRequired
		}
		if _, ok := seen[materialType]; ok {
			return Dossier{}, ErrInvalidRequired
		}
		seen[materialType] = struct{}{}
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureInitializedLocked()

	if dossierID, ok := a.byNaturalKey[naturalKey]; ok {
		return dossierView(a.dossiers[dossierID]), nil
	}

	a.nextDossier++
	dossier := &dossierRecord{
		DossierID:       fmt.Sprintf("dossier-%d", a.nextDossier),
		NaturalKey:      naturalKey,
		State:           DossierCollecting,
		Required:        append([]string(nil), required...),
		Sequence:        a.nextDossier,
		materialByKey:   make(map[string]*materialRecord),
		supplementByKey: make(map[string]*materialRecord),
		currentConflict: make(map[string]*conflictRecord),
	}
	a.dossiers[dossier.DossierID] = dossier
	a.byNaturalKey[naturalKey] = dossier.DossierID
	return dossierView(dossier), nil
}

// SubmitMaterial records one material item from one channel.
func (a *OnboardingIntakeAssembler) SubmitMaterial(dossierID, materialType, digest, source string) (Material, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureInitializedLocked()

	dossier, ok := a.dossiers[dossierID]
	if !ok {
		return Material{}, ErrDossierNotFound
	}
	if !validMaterial(materialType, digest, source) {
		return Material{}, ErrInvalidMaterial
	}

	switch dossier.State {
	case DossierCollecting, DossierReady:
		return a.addActiveMaterialLocked(dossier, materialType, digest, source), nil
	case DossierInReview:
		return a.addSupplementLocked(dossier, materialType, digest, source), nil
	default:
		return Material{}, ErrDossierState
	}
}

// ResolveConflict selects the digest kept for one material type.
func (a *OnboardingIntakeAssembler) ResolveConflict(dossierID, materialType, selectedDigest string) (Conflict, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureInitializedLocked()

	dossier, ok := a.dossiers[dossierID]
	if !ok {
		return Conflict{}, ErrDossierNotFound
	}
	conflict := dossier.currentConflict[materialType]
	if conflict == nil {
		return Conflict{}, ErrConflictNotFound
	}
	if conflict.State == ConflictResolved {
		return Conflict{}, ErrConflictResolved
	}
	if !containsString(conflict.Digests, selectedDigest) {
		return Conflict{}, ErrConflictNotFound
	}

	conflict.State = ConflictResolved
	conflict.SelectedDigest = selectedDigest
	conflict.ResolvedAt = time.Now().UTC().Format(time.RFC3339Nano)
	return conflictView(conflict), nil
}

// SealDossier marks a complete dossier as ready for review.
func (a *OnboardingIntakeAssembler) SealDossier(dossierID string) (Dossier, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureInitializedLocked()

	dossier, ok := a.dossiers[dossierID]
	if !ok {
		return Dossier{}, ErrDossierNotFound
	}
	if dossier.State == DossierInReview || dossier.State == DossierApproved || dossier.State == DossierRejected {
		return Dossier{}, ErrDossierState
	}
	if dossierHasPendingConflict(dossier) || !dossierComplete(dossier) {
		return Dossier{}, ErrDossierNotReady
	}

	dossier.State = DossierReady
	return dossierView(dossier), nil
}

// SubmitForReview freezes the current version and moves the dossier into review.
func (a *OnboardingIntakeAssembler) SubmitForReview(dossierID string) (Dossier, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureInitializedLocked()

	dossier, ok := a.dossiers[dossierID]
	if !ok {
		return Dossier{}, ErrDossierNotFound
	}
	if dossierHasPendingConflict(dossier) {
		return Dossier{}, ErrConflictUnresolved
	}
	if dossier.State != DossierReady || !dossierComplete(dossier) {
		return Dossier{}, ErrDossierNotReady
	}

	dossier.Version++
	dossier.State = DossierInReview
	dossier.ReviewMaterials = cloneMaterialRecords(dossier.Materials)
	return dossierView(dossier), nil
}

// AddSupplement parks a new material into the supplement package of a dossier in review.
func (a *OnboardingIntakeAssembler) AddSupplement(dossierID, materialType, digest, source string) (Material, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureInitializedLocked()

	dossier, ok := a.dossiers[dossierID]
	if !ok {
		return Material{}, ErrDossierNotFound
	}
	if dossier.State != DossierInReview {
		return Material{}, ErrDossierState
	}
	if !validMaterial(materialType, digest, source) {
		return Material{}, ErrInvalidMaterial
	}
	return a.addSupplementLocked(dossier, materialType, digest, source), nil
}

// DossierState returns a copy of one dossier.
func (a *OnboardingIntakeAssembler) DossierState(dossierID string) (Dossier, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	dossier, ok := a.dossiers[dossierID]
	if !ok {
		return Dossier{}, ErrDossierNotFound
	}
	return dossierView(dossier), nil
}

// Materials returns the material set of the current dossier version.
func (a *OnboardingIntakeAssembler) Materials(dossierID string) []Material {
	a.mu.RLock()
	defer a.mu.RUnlock()

	dossier, ok := a.dossiers[dossierID]
	if !ok {
		return nil
	}
	materials := dossier.Materials
	if dossier.State == DossierInReview {
		materials = dossier.ReviewMaterials
	}
	return materialViews(materials, dossier.currentConflict, true)
}

// Conflicts lists the material conflicts of one dossier.
func (a *OnboardingIntakeAssembler) Conflicts(dossierID string) []Conflict {
	a.mu.RLock()
	defer a.mu.RUnlock()

	dossier, ok := a.dossiers[dossierID]
	if !ok {
		return nil
	}
	conflicts := make([]Conflict, 0, len(dossier.Conflicts))
	for _, conflict := range dossier.Conflicts {
		conflicts = append(conflicts, conflictView(conflict))
	}
	sort.SliceStable(conflicts, func(i, j int) bool {
		return conflicts[i].Type < conflicts[j].Type
	})
	return conflicts
}

// Snapshot exports all dossiers, materials, conflicts and supplements.
func (a *OnboardingIntakeAssembler) Snapshot() ([]byte, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	snapshot := snapshotData{
		Format:       snapshotFormat,
		NextDossier:  a.nextDossier,
		NextMaterial: a.nextMaterial,
		NextConflict: a.nextConflict,
		Dossiers:     make([]snapshotDossier, 0, len(a.dossiers)),
	}
	for _, dossier := range a.dossiers {
		snapshot.Dossiers = append(snapshot.Dossiers, snapshotDossierFromRecord(dossier))
	}
	sort.SliceStable(snapshot.Dossiers, func(i, j int) bool {
		if snapshot.Dossiers[i].Sequence == snapshot.Dossiers[j].Sequence {
			return snapshot.Dossiers[i].DossierID < snapshot.Dossiers[j].DossierID
		}
		return snapshot.Dossiers[i].Sequence < snapshot.Dossiers[j].Sequence
	})
	return json.Marshal(snapshot)
}

// Restore replaces the assembler state with an exported snapshot.
func (a *OnboardingIntakeAssembler) Restore(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return ErrBadSnapshot
	}

	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var snapshot snapshotData
	if err := decoder.Decode(&snapshot); err != nil {
		return ErrBadSnapshot
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return ErrBadSnapshot
	}
	if snapshot.Format != snapshotFormat {
		return ErrBadSnapshot
	}

	dossiers, byNaturalKey, err := restoreDossiers(snapshot)
	if err != nil {
		return ErrBadSnapshot
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.dossiers = dossiers
	a.byNaturalKey = byNaturalKey
	a.nextDossier = snapshot.NextDossier
	a.nextMaterial = snapshot.NextMaterial
	a.nextConflict = snapshot.NextConflict
	return nil
}

func (a *OnboardingIntakeAssembler) ensureInitializedLocked() {
	if a.dossiers == nil {
		a.dossiers = make(map[string]*dossierRecord)
	}
	if a.byNaturalKey == nil {
		a.byNaturalKey = make(map[string]string)
	}
}

func validMaterial(materialType, digest, source string) bool {
	return strings.TrimSpace(materialType) != "" &&
		strings.TrimSpace(digest) != "" &&
		strings.TrimSpace(source) != ""
}

func materialKey(materialType, digest string) string {
	return materialType + "\x00" + digest
}

func (a *OnboardingIntakeAssembler) addActiveMaterialLocked(dossier *dossierRecord, materialType, digest, source string) Material {
	key := materialKey(materialType, digest)
	material := dossier.materialByKey[key]
	if material == nil {
		a.nextMaterial++
		material = &materialRecord{
			MaterialID: fmt.Sprintf("material-%d", a.nextMaterial),
			Type:       materialType,
			Digest:     digest,
			Sources:    []string{source},
			Sequence:   a.nextMaterial,
		}
		dossier.materialByKey[key] = material
		dossier.Materials = append(dossier.Materials, material)
	} else {
		material.Sources = appendUnique(material.Sources, source)
	}

	a.refreshConflictLocked(dossier, materialType)
	return materialView(material, dossier.currentConflict[materialType], true)
}

func (a *OnboardingIntakeAssembler) addSupplementLocked(dossier *dossierRecord, materialType, digest, source string) Material {
	key := materialKey(materialType, digest)
	material := dossier.supplementByKey[key]
	if material == nil {
		a.nextMaterial++
		material = &materialRecord{
			MaterialID: fmt.Sprintf("material-%d", a.nextMaterial),
			Type:       materialType,
			Digest:     digest,
			Sources:    []string{source},
			Sequence:   a.nextMaterial,
		}
		dossier.supplementByKey[key] = material
		dossier.Supplements = append(dossier.Supplements, material)
	} else {
		material.Sources = appendUnique(material.Sources, source)
	}
	return materialView(material, nil, false)
}

func (a *OnboardingIntakeAssembler) refreshConflictLocked(dossier *dossierRecord, materialType string) {
	digests := dossierDigestsForType(dossier, materialType)
	if len(digests) < 2 {
		return
	}

	current := dossier.currentConflict[materialType]
	if current != nil && current.State == ConflictPending {
		current.Digests = digests
		return
	}
	if current != nil && containsAllStrings(current.Digests, digests) {
		return
	}

	a.nextConflict++
	conflict := &conflictRecord{
		ConflictID: fmt.Sprintf("conflict-%d", a.nextConflict),
		Type:       materialType,
		Digests:    digests,
		State:      ConflictPending,
		Sequence:   a.nextConflict,
	}
	dossier.Conflicts = append(dossier.Conflicts, conflict)
	dossier.currentConflict[materialType] = conflict
	if dossier.State == DossierReady {
		dossier.State = DossierCollecting
	}
}

func dossierDigestsForType(dossier *dossierRecord, materialType string) []string {
	digests := make([]string, 0, 2)
	seen := make(map[string]struct{})
	for _, material := range dossier.Materials {
		if material.Type != materialType {
			continue
		}
		if _, ok := seen[material.Digest]; ok {
			continue
		}
		seen[material.Digest] = struct{}{}
		digests = append(digests, material.Digest)
	}
	return digests
}

func dossierHasPendingConflict(dossier *dossierRecord) bool {
	for _, conflict := range dossier.Conflicts {
		if conflict.State == ConflictPending {
			return true
		}
	}
	return false
}

func dossierComplete(dossier *dossierRecord) bool {
	if dossierHasPendingConflict(dossier) {
		return false
	}
	present := make(map[string]struct{}, len(dossier.Materials))
	for _, material := range dossier.Materials {
		present[material.Type] = struct{}{}
	}
	for _, materialType := range dossier.Required {
		if _, ok := present[materialType]; !ok {
			return false
		}
	}
	return true
}

func dossierView(dossier *dossierRecord) Dossier {
	if dossier == nil {
		return Dossier{}
	}
	conflictCount := 0
	for _, conflict := range dossier.Conflicts {
		if conflict.State == ConflictPending {
			conflictCount++
		}
	}
	return Dossier{
		DossierID:     dossier.DossierID,
		NaturalKey:    dossier.NaturalKey,
		State:         dossier.State,
		Version:       dossier.Version,
		Required:      append([]string(nil), dossier.Required...),
		ConflictCount: conflictCount,
	}
}

func materialViews(materials []*materialRecord, currentConflicts map[string]*conflictRecord, includeConflict bool) []Material {
	views := make([]Material, 0, len(materials))
	for _, material := range materials {
		var conflict *conflictRecord
		if includeConflict {
			conflict = currentConflicts[material.Type]
		}
		views = append(views, materialView(material, conflict, includeConflict))
	}
	sort.SliceStable(views, func(i, j int) bool {
		return views[i].Type < views[j].Type
	})
	return views
}

func materialView(material *materialRecord, conflict *conflictRecord, includeConflict bool) Material {
	if material == nil {
		return Material{}
	}
	view := Material{
		MaterialID: material.MaterialID,
		Type:       material.Type,
		Digest:     material.Digest,
		Sources:    append([]string(nil), material.Sources...),
	}
	if includeConflict && conflict != nil && containsString(conflict.Digests, material.Digest) {
		view.ConflictRef = conflict.ConflictID
		view.Selected = conflict.State == ConflictResolved && conflict.SelectedDigest == material.Digest
	}
	return view
}

func conflictView(conflict *conflictRecord) Conflict {
	if conflict == nil {
		return Conflict{}
	}
	return Conflict{
		ConflictID:     conflict.ConflictID,
		Type:           conflict.Type,
		Digests:        append([]string(nil), conflict.Digests...),
		State:          conflict.State,
		SelectedDigest: conflict.SelectedDigest,
		ResolvedAt:     conflict.ResolvedAt,
	}
}

func cloneMaterialRecords(materials []*materialRecord) []*materialRecord {
	cloned := make([]*materialRecord, 0, len(materials))
	for _, material := range materials {
		cloned = append(cloned, cloneMaterialRecord(material))
	}
	return cloned
}

func cloneMaterialRecord(material *materialRecord) *materialRecord {
	if material == nil {
		return nil
	}
	return &materialRecord{
		MaterialID: material.MaterialID,
		Type:       material.Type,
		Digest:     material.Digest,
		Sources:    append([]string(nil), material.Sources...),
		Sequence:   material.Sequence,
	}
}

func appendUnique(values []string, value string) []string {
	if containsString(values, value) {
		return values
	}
	return append(values, value)
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func containsAllStrings(values, candidates []string) bool {
	for _, candidate := range candidates {
		if !containsString(values, candidate) {
			return false
		}
	}
	return true
}

func snapshotDossierFromRecord(dossier *dossierRecord) snapshotDossier {
	return snapshotDossier{
		DossierID:       dossier.DossierID,
		NaturalKey:      dossier.NaturalKey,
		State:           dossier.State,
		Version:         dossier.Version,
		Required:        append([]string(nil), dossier.Required...),
		Sequence:        dossier.Sequence,
		Materials:       snapshotMaterialsFromRecords(dossier.Materials),
		ReviewMaterials: snapshotMaterialsFromRecords(dossier.ReviewMaterials),
		Supplements:     snapshotMaterialsFromRecords(dossier.Supplements),
		Conflicts:       snapshotConflictsFromRecords(dossier.Conflicts),
	}
}

func snapshotMaterialsFromRecords(materials []*materialRecord) []snapshotMaterial {
	result := make([]snapshotMaterial, 0, len(materials))
	for _, material := range materials {
		result = append(result, snapshotMaterial{
			MaterialID: material.MaterialID,
			Type:       material.Type,
			Digest:     material.Digest,
			Sources:    append([]string(nil), material.Sources...),
			Sequence:   material.Sequence,
		})
	}
	return result
}

func snapshotConflictsFromRecords(conflicts []*conflictRecord) []snapshotConflict {
	result := make([]snapshotConflict, 0, len(conflicts))
	for _, conflict := range conflicts {
		result = append(result, snapshotConflict{
			ConflictID:     conflict.ConflictID,
			Type:           conflict.Type,
			Digests:        append([]string(nil), conflict.Digests...),
			State:          conflict.State,
			SelectedDigest: conflict.SelectedDigest,
			ResolvedAt:     conflict.ResolvedAt,
			Sequence:       conflict.Sequence,
		})
	}
	return result
}

func restoreDossiers(snapshot snapshotData) (map[string]*dossierRecord, map[string]string, error) {
	dossiers := make(map[string]*dossierRecord, len(snapshot.Dossiers))
	byNaturalKey := make(map[string]string, len(snapshot.Dossiers))
	materialIDs := make(map[string]struct{})
	conflictIDs := make(map[string]struct{})

	var maxDossierSequence uint64
	var maxMaterialSequence uint64
	var maxConflictSequence uint64

	for _, item := range snapshot.Dossiers {
		if strings.TrimSpace(item.DossierID) == "" || strings.TrimSpace(item.NaturalKey) == "" {
			return nil, nil, ErrBadSnapshot
		}
		if _, ok := dossiers[item.DossierID]; ok {
			return nil, nil, ErrBadSnapshot
		}
		if _, ok := byNaturalKey[item.NaturalKey]; ok {
			return nil, nil, ErrBadSnapshot
		}
		if !validDossierState(item.State) || item.Version < 0 || len(item.Required) == 0 {
			return nil, nil, ErrBadSnapshot
		}
		requiredSeen := make(map[string]struct{}, len(item.Required))
		for _, materialType := range item.Required {
			if strings.TrimSpace(materialType) == "" {
				return nil, nil, ErrBadSnapshot
			}
			if _, ok := requiredSeen[materialType]; ok {
				return nil, nil, ErrBadSnapshot
			}
			requiredSeen[materialType] = struct{}{}
		}

		dossier := &dossierRecord{
			DossierID:       item.DossierID,
			NaturalKey:      item.NaturalKey,
			State:           item.State,
			Version:         item.Version,
			Required:        append([]string(nil), item.Required...),
			Sequence:        item.Sequence,
			materialByKey:   make(map[string]*materialRecord),
			supplementByKey: make(map[string]*materialRecord),
			currentConflict: make(map[string]*conflictRecord),
		}
		if item.Sequence > maxDossierSequence {
			maxDossierSequence = item.Sequence
		}

		var err error
		dossier.Materials, err = restoreMaterialList(item.Materials, dossier.materialByKey, materialIDs, &maxMaterialSequence)
		if err != nil {
			return nil, nil, err
		}
		dossier.ReviewMaterials, err = restoreMaterialList(item.ReviewMaterials, nil, nil, &maxMaterialSequence)
		if err != nil {
			return nil, nil, err
		}
		dossier.Supplements, err = restoreMaterialList(item.Supplements, dossier.supplementByKey, materialIDs, &maxMaterialSequence)
		if err != nil {
			return nil, nil, err
		}

		for _, conflictItem := range item.Conflicts {
			if strings.TrimSpace(conflictItem.ConflictID) == "" || strings.TrimSpace(conflictItem.Type) == "" {
				return nil, nil, ErrBadSnapshot
			}
			if _, ok := conflictIDs[conflictItem.ConflictID]; ok {
				return nil, nil, ErrBadSnapshot
			}
			if conflictItem.State != ConflictPending && conflictItem.State != ConflictResolved {
				return nil, nil, ErrBadSnapshot
			}
			if len(conflictItem.Digests) < 2 {
				return nil, nil, ErrBadSnapshot
			}
			digestSeen := make(map[string]struct{}, len(conflictItem.Digests))
			for _, digest := range conflictItem.Digests {
				if strings.TrimSpace(digest) == "" {
					return nil, nil, ErrBadSnapshot
				}
				if _, ok := digestSeen[digest]; ok {
					return nil, nil, ErrBadSnapshot
				}
				digestSeen[digest] = struct{}{}
				if !dossierHasDigest(dossier, conflictItem.Type, digest) {
					return nil, nil, ErrBadSnapshot
				}
			}
			if conflictItem.State == ConflictResolved {
				if !containsString(conflictItem.Digests, conflictItem.SelectedDigest) {
					return nil, nil, ErrBadSnapshot
				}
			} else if conflictItem.SelectedDigest != "" || conflictItem.ResolvedAt != "" {
				return nil, nil, ErrBadSnapshot
			}
			if conflictItem.Sequence > maxConflictSequence {
				maxConflictSequence = conflictItem.Sequence
			}
			conflict := &conflictRecord{
				ConflictID:     conflictItem.ConflictID,
				Type:           conflictItem.Type,
				Digests:        append([]string(nil), conflictItem.Digests...),
				State:          conflictItem.State,
				SelectedDigest: conflictItem.SelectedDigest,
				ResolvedAt:     conflictItem.ResolvedAt,
				Sequence:       conflictItem.Sequence,
			}
			conflictIDs[conflict.ConflictID] = struct{}{}
			dossier.Conflicts = append(dossier.Conflicts, conflict)
			dossier.currentConflict[conflict.Type] = conflict
		}

		if dossier.State == DossierReady && dossierHasPendingConflict(dossier) {
			return nil, nil, ErrBadSnapshot
		}
		dossiers[dossier.DossierID] = dossier
		byNaturalKey[dossier.NaturalKey] = dossier.DossierID
	}

	if snapshot.NextDossier < maxDossierSequence ||
		snapshot.NextMaterial < maxMaterialSequence ||
		snapshot.NextConflict < maxConflictSequence {
		return nil, nil, ErrBadSnapshot
	}
	return dossiers, byNaturalKey, nil
}

func restoreMaterialList(items []snapshotMaterial, byKey map[string]*materialRecord, materialIDs map[string]struct{}, maxSequence *uint64) ([]*materialRecord, error) {
	materials := make([]*materialRecord, 0, len(items))
	if materialIDs == nil {
		materialIDs = make(map[string]struct{})
	}
	for _, item := range items {
		if strings.TrimSpace(item.MaterialID) == "" || !validStoredMaterial(item.Type, item.Digest, item.Sources) {
			return nil, ErrBadSnapshot
		}
		if _, ok := materialIDs[item.MaterialID]; ok {
			return nil, ErrBadSnapshot
		}
		materialIDs[item.MaterialID] = struct{}{}
		if item.Sequence > *maxSequence {
			*maxSequence = item.Sequence
		}
		material := &materialRecord{
			MaterialID: item.MaterialID,
			Type:       item.Type,
			Digest:     item.Digest,
			Sources:    append([]string(nil), item.Sources...),
			Sequence:   item.Sequence,
		}
		if byKey != nil {
			key := materialKey(material.Type, material.Digest)
			if _, ok := byKey[key]; ok {
				return nil, ErrBadSnapshot
			}
			byKey[key] = material
		}
		materials = append(materials, material)
	}
	return materials, nil
}

func validDossierState(state string) bool {
	switch state {
	case DossierCollecting, DossierReady, DossierInReview, DossierApproved, DossierRejected:
		return true
	default:
		return false
	}
}

func validStoredMaterial(materialType, digest string, sources []string) bool {
	if strings.TrimSpace(materialType) == "" || strings.TrimSpace(digest) == "" || len(sources) == 0 {
		return false
	}
	seen := make(map[string]struct{}, len(sources))
	for _, source := range sources {
		if strings.TrimSpace(source) == "" {
			return false
		}
		if _, ok := seen[source]; ok {
			return false
		}
		seen[source] = struct{}{}
	}
	return true
}

func dossierHasDigest(dossier *dossierRecord, materialType, digest string) bool {
	for _, material := range dossier.Materials {
		if material.Type == materialType && material.Digest == digest {
			return true
		}
	}
	return false
}
