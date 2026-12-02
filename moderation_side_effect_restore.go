package task

import (
	"encoding/json"
	"errors"
)

var (
	ErrInvalidEffect       = errors.New("invalid side effect")
	ErrEffectExists        = errors.New("side effect already exists")
	ErrEffectNotFound      = errors.New("side effect not found")
	ErrInvalidKind         = errors.New("invalid side effect kind")
	ErrInvalidDisposition  = errors.New("invalid disposition")
	ErrDispositionExists   = errors.New("disposition already exists")
	ErrDispositionNotFound = errors.New("disposition not found")
	ErrRestorationExists   = errors.New("restoration already open for disposition")
	ErrRestorationNotFound = errors.New("restoration not found")
	ErrEffectClaimed       = errors.New("side effect already claimed by another restoration")
	ErrItemNotInScope      = errors.New("side effect is not in restoration scope")
	ErrAlreadyRestored     = errors.New("side effect already restored")
	ErrNotIrreversible     = errors.New("side effect is not irreversible")
	ErrExpired             = errors.New("side effect restore window expired")
	ErrNotExpired          = errors.New("side effect is not expired")
	ErrBadSnapshot         = errors.New("malformed moderation snapshot")
)

// Side effect kinds.
const (
	EffectVisibility   = "visibility"
	EffectFeature      = "feature"
	EffectQuota        = "quota"
	EffectNotification = "notification"
)

// Side effect statuses.
const (
	EffectApplied  = "applied"
	EffectRestored = "restored"
	EffectSkipped  = "skipped"
	EffectResidual = "residual"
	EffectExpired  = "expired"
	EffectManual   = "manual"
)

// Restoration states.
const (
	RestorationOpen    = "open"
	RestorationPartial = "partial"
	RestorationDone    = "done"
	RestorationManual  = "manual"
)

// RestorationWindowSeconds is the absolute restore window from disposition time.
const RestorationWindowSeconds int64 = 72 * 3600

// SideEffect is one effect applied by a disposition.
type SideEffect struct {
	ID            string
	Kind          string
	AppliedAt     int64
	Status        string
	Covered       bool
	RestorationID string
	DispositionID string
}

// RestorationItem is one side effect line inside a restoration.
type RestorationItem struct {
	EffectID string
	Kind     string
	Status   string
}

// Restoration is one restoration order rooted at a disposition.
type Restoration struct {
	ID            string
	DispositionID string
	OpenedAt      int64
	Deadline      int64
	State         string
	Items         []RestorationItem
}

// Disposition is one moderation disposition and the effects it applied.
type Disposition struct {
	ID        string
	At        int64
	EffectIDs []string
}

// ModerationSideEffectRestore owns dispositions, effects and restorations.
type ModerationSideEffectRestore struct {
	effects                  map[string]*SideEffect
	dispositions             map[string]*Disposition
	restorations             map[string]*Restoration
	restorationByDisposition map[string]string
}

// NewModerationSideEffectRestore builds an empty moderation book.
func NewModerationSideEffectRestore() *ModerationSideEffectRestore {
	return &ModerationSideEffectRestore{
		effects:                  make(map[string]*SideEffect),
		dispositions:             make(map[string]*Disposition),
		restorations:             make(map[string]*Restoration),
		restorationByDisposition: make(map[string]string),
	}
}

// DefineEffect records one side effect that a disposition may apply.
func (m *ModerationSideEffectRestore) DefineEffect(effectID, kind string, appliedAt int64) error {
	if effectID == "" {
		return ErrInvalidEffect
	}
	if !validEffectKind(kind) {
		return ErrInvalidKind
	}
	if _, ok := m.effects[effectID]; ok {
		return ErrEffectExists
	}
	m.effects[effectID] = &SideEffect{
		ID:        effectID,
		Kind:      kind,
		AppliedAt: appliedAt,
		Status:    EffectApplied,
	}
	return nil
}

// RecordDisposition records one disposition with its applied effects.
func (m *ModerationSideEffectRestore) RecordDisposition(dispositionID string, at int64, effectIDs []string) error {
	if dispositionID == "" || len(effectIDs) == 0 {
		return ErrInvalidDisposition
	}
	if _, ok := m.dispositions[dispositionID]; ok {
		return ErrDispositionExists
	}

	seen := make(map[string]bool, len(effectIDs))
	for _, effectID := range effectIDs {
		if effectID == "" || seen[effectID] {
			return ErrInvalidDisposition
		}
		seen[effectID] = true
		if _, ok := m.effects[effectID]; !ok {
			return ErrEffectNotFound
		}
	}

	m.dispositions[dispositionID] = &Disposition{
		ID:        dispositionID,
		At:        at,
		EffectIDs: append([]string(nil), effectIDs...),
	}
	for _, effectID := range effectIDs {
		effect := m.effects[effectID]
		if effect.DispositionID != "" {
			// A later disposition re-applies an effect already owned by an
			// earlier disposition, so the earlier restoration must skip it.
			effect.Covered = true
		}
		effect.DispositionID = dispositionID
	}
	return nil
}

// OpenRestoration opens one restoration rooted at a disposition.
func (m *ModerationSideEffectRestore) OpenRestoration(restorationID, dispositionID string, at int64) error {
	if restorationID == "" {
		return ErrInvalidDisposition
	}
	disposition, ok := m.dispositions[dispositionID]
	if !ok {
		return ErrDispositionNotFound
	}
	if _, ok := m.restorations[restorationID]; ok {
		return ErrRestorationExists
	}
	if _, ok := m.restorationByDisposition[dispositionID]; ok {
		return ErrRestorationExists
	}

	// Claim every effect before mutating anything: a second restoration that
	// touches even one already-claimed effect is rejected as a whole.
	for _, effectID := range disposition.EffectIDs {
		effect, ok := m.effects[effectID]
		if !ok {
			return ErrEffectNotFound
		}
		if effect.RestorationID != "" {
			return ErrEffectClaimed
		}
	}

	restoration := &Restoration{
		ID:            restorationID,
		DispositionID: dispositionID,
		OpenedAt:      at,
		Deadline:      disposition.At + RestorationWindowSeconds,
		State:         RestorationOpen,
		Items:         make([]RestorationItem, 0, len(disposition.EffectIDs)),
	}
	for _, effectID := range disposition.EffectIDs {
		effect := m.effects[effectID]
		status := effect.Status
		if effect.Covered && status == EffectApplied {
			status = EffectSkipped
		}
		restoration.Items = append(restoration.Items, RestorationItem{
			EffectID: effectID,
			Kind:     effect.Kind,
			Status:   status,
		})
		effect.RestorationID = restorationID
	}

	m.restorations[restorationID] = restoration
	m.restorationByDisposition[dispositionID] = restorationID
	m.refreshState(restoration)
	return nil
}

// ListSideEffects lists the restoration scope with current statuses.
func (m *ModerationSideEffectRestore) ListSideEffects(restorationID string) ([]RestorationItem, error) {
	return m.Items(restorationID)
}

// RestoreItem restores one side effect and returns its resulting status.
func (m *ModerationSideEffectRestore) RestoreItem(restorationID, effectID string) (string, error) {
	restoration, err := m.restoration(restorationID)
	if err != nil {
		return "", err
	}
	item := findItem(restoration, effectID)
	if item == nil {
		return "", ErrItemNotInScope
	}

	switch item.Status {
	case EffectRestored:
		return "", ErrAlreadyRestored
	case EffectResidual, EffectSkipped:
		// These items are already settled; return the status without doing any
		// further restore action.
		return item.Status, nil
	case EffectExpired, EffectManual:
		return "", ErrExpired
	}

	effect := m.effects[effectID]
	if effect == nil {
		return "", ErrEffectNotFound
	}
	if effect.Covered {
		item.Status = EffectSkipped
		effect.Status = EffectSkipped
		m.refreshState(restoration)
		return EffectSkipped, nil
	}

	if effect.Kind == EffectNotification {
		// An already-sent external notification is irreversible: register it
		// as residual and never recreate or resend the notification.
		item.Status = EffectResidual
		effect.Status = EffectResidual
		m.refreshState(restoration)
		return EffectResidual, nil
	}

	item.Status = EffectRestored
	effect.Status = EffectRestored
	m.refreshState(restoration)
	return EffectRestored, nil
}

// MarkResidual registers one irreversible effect as residual only.
func (m *ModerationSideEffectRestore) MarkResidual(restorationID, effectID string) error {
	restoration, err := m.restoration(restorationID)
	if err != nil {
		return err
	}
	item := findItem(restoration, effectID)
	if item == nil {
		return ErrItemNotInScope
	}
	effect := m.effects[effectID]
	if effect == nil {
		return ErrEffectNotFound
	}
	if effect.Kind != EffectNotification {
		return ErrNotIrreversible
	}

	switch item.Status {
	case EffectRestored:
		return ErrAlreadyRestored
	case EffectSkipped:
		return nil
	}
	item.Status = EffectResidual
	effect.Status = EffectResidual
	m.refreshState(restoration)
	return nil
}

// Expire moves unfinished effects to manual handling after the window.
func (m *ModerationSideEffectRestore) Expire(restorationID string, now int64) (int, error) {
	restoration, err := m.restoration(restorationID)
	if err != nil {
		return 0, err
	}
	if now <= restoration.Deadline {
		return 0, nil
	}

	expired := 0
	for i := range restoration.Items {
		item := &restoration.Items[i]
		if item.Status != EffectApplied {
			continue
		}
		item.Status = EffectExpired
		if effect := m.effects[item.EffectID]; effect != nil {
			effect.Status = EffectExpired
		}
		expired++
	}
	m.refreshState(restoration)
	return expired, nil
}

// AssignManual assigns one expired effect to manual handling.
func (m *ModerationSideEffectRestore) AssignManual(restorationID, effectID string) error {
	restoration, err := m.restoration(restorationID)
	if err != nil {
		return err
	}
	item := findItem(restoration, effectID)
	if item == nil {
		return ErrItemNotInScope
	}

	switch item.Status {
	case EffectApplied:
		return ErrNotExpired
	case EffectRestored, EffectResidual:
		return ErrAlreadyRestored
	case EffectSkipped:
		return ErrNotExpired
	case EffectExpired:
		effect := m.effects[effectID]
		if effect == nil {
			return ErrEffectNotFound
		}
		if effect.Kind == EffectNotification {
			// Manual release still cannot resend an irreversible notification;
			// it remains a residual-only item.
			item.Status = EffectResidual
			effect.Status = EffectResidual
		} else {
			item.Status = EffectManual
			effect.Status = EffectManual
		}
		m.refreshState(restoration)
		return nil
	case EffectManual:
		return nil
	}
	return ErrNotExpired
}

// RestorationState returns the state of one restoration.
func (m *ModerationSideEffectRestore) RestorationState(restorationID string) (string, error) {
	restoration, err := m.restoration(restorationID)
	if err != nil {
		return "", err
	}
	return restoration.State, nil
}

// Items lists one restoration scope.
func (m *ModerationSideEffectRestore) Items(restorationID string) ([]RestorationItem, error) {
	restoration, err := m.restoration(restorationID)
	if err != nil {
		return nil, err
	}
	return append([]RestorationItem(nil), restoration.Items...), nil
}

// Residuals lists the residual-only entries of one restoration.
func (m *ModerationSideEffectRestore) Residuals(restorationID string) ([]RestorationItem, error) {
	items, err := m.Items(restorationID)
	if err != nil {
		return nil, err
	}
	residuals := make([]RestorationItem, 0)
	for _, item := range items {
		if item.Status == EffectResidual {
			residuals = append(residuals, item)
		}
	}
	return residuals, nil
}

// Deadline returns the absolute restore deadline of one restoration.
func (m *ModerationSideEffectRestore) Deadline(restorationID string) (int64, error) {
	restoration, err := m.restoration(restorationID)
	if err != nil {
		return 0, err
	}
	return restoration.Deadline, nil
}

// CoverEffect marks one effect as covered by a later disposition.
func (m *ModerationSideEffectRestore) CoverEffect(effectID string) error {
	effect, ok := m.effects[effectID]
	if !ok {
		return ErrEffectNotFound
	}
	effect.Covered = true
	return nil
}

// Snapshot exports the whole moderation book.
func (m *ModerationSideEffectRestore) Snapshot() ([]byte, error) {
	snapshot := moderationSnapshot{
		Effects:                  cloneEffects(m.effects),
		Dispositions:             cloneDispositions(m.dispositions),
		Restorations:             cloneRestorations(m.restorations),
		RestorationByDisposition: cloneStringMap(m.restorationByDisposition),
	}
	return json.Marshal(snapshot)
}

// Restore replaces the moderation book with an exported snapshot.
func (m *ModerationSideEffectRestore) Restore(data []byte) error {
	var snapshot moderationSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Effects == nil || snapshot.Dispositions == nil ||
		snapshot.RestorationByDisposition == nil {
		return ErrBadSnapshot
	}
	if snapshot.Restorations == nil {
		snapshot.Restorations = make(map[string]*Restoration)
	}
	for id, restoration := range snapshot.Restorations {
		if restoration == nil || restoration.ID != id || restoration.State == "" {
			return ErrBadSnapshot
		}
		for _, item := range restoration.Items {
			effect, ok := snapshot.Effects[item.EffectID]
			if !ok || effect == nil {
				return ErrBadSnapshot
			}
			if effect.RestorationID != restoration.ID {
				return ErrBadSnapshot
			}
		}
	}
	if len(snapshot.RestorationByDisposition) > 0 {
		for dispositionID, restorationID := range snapshot.RestorationByDisposition {
			restoration, ok := snapshot.Restorations[restorationID]
			if !ok || restoration.DispositionID != dispositionID {
				return ErrBadSnapshot
			}
		}
	}

	m.effects = snapshot.Effects
	m.dispositions = snapshot.Dispositions
	m.restorations = snapshot.Restorations
	m.restorationByDisposition = snapshot.RestorationByDisposition
	for _, restoration := range m.restorations {
		m.refreshState(restoration)
	}
	return nil
}

type moderationSnapshot struct {
	Effects                  map[string]*SideEffect  `json:"effects"`
	Dispositions             map[string]*Disposition `json:"dispositions"`
	Restorations             map[string]*Restoration `json:"restorations"`
	RestorationByDisposition map[string]string       `json:"restoration_by_disposition"`
}

func (m *ModerationSideEffectRestore) restoration(restorationID string) (*Restoration, error) {
	restoration, ok := m.restorations[restorationID]
	if !ok {
		return nil, ErrRestorationNotFound
	}
	return restoration, nil
}

func (m *ModerationSideEffectRestore) refreshState(restoration *Restoration) {
	manual := false
	finished := 0
	for _, item := range restoration.Items {
		switch item.Status {
		case EffectRestored, EffectSkipped, EffectResidual:
			finished++
		case EffectExpired, EffectManual:
			manual = true
		}
	}

	next := RestorationOpen
	switch {
	case manual:
		next = RestorationManual
	case finished == len(restoration.Items):
		next = RestorationDone
	case finished > 0:
		next = RestorationPartial
	}

	// State moves only forward; it never falls back to open.
	if restoration.State == "" ||
		restorationStateRank(next) > restorationStateRank(restoration.State) {
		restoration.State = next
	}
}

func restorationStateRank(state string) int {
	switch state {
	case RestorationPartial:
		return 1
	case RestorationDone:
		return 2
	case RestorationManual:
		return 3
	default:
		return 0
	}
}

func findItem(restoration *Restoration, effectID string) *RestorationItem {
	for i := range restoration.Items {
		if restoration.Items[i].EffectID == effectID {
			return &restoration.Items[i]
		}
	}
	return nil
}

func validEffectKind(kind string) bool {
	switch kind {
	case EffectVisibility, EffectFeature, EffectQuota, EffectNotification:
		return true
	default:
		return false
	}
}

func cloneEffects(src map[string]*SideEffect) map[string]*SideEffect {
	dst := make(map[string]*SideEffect, len(src))
	for id, effect := range src {
		copy := *effect
		dst[id] = &copy
	}
	return dst
}

func cloneDispositions(src map[string]*Disposition) map[string]*Disposition {
	dst := make(map[string]*Disposition, len(src))
	for id, disposition := range src {
		copy := *disposition
		copy.EffectIDs = append([]string(nil), disposition.EffectIDs...)
		dst[id] = &copy
	}
	return dst
}

func cloneRestorations(src map[string]*Restoration) map[string]*Restoration {
	dst := make(map[string]*Restoration, len(src))
	for id, restoration := range src {
		copy := *restoration
		copy.Items = append([]RestorationItem(nil), restoration.Items...)
		dst[id] = &copy
	}
	return dst
}

func cloneStringMap(src map[string]string) map[string]string {
	dst := make(map[string]string, len(src))
	for key, value := range src {
		dst[key] = value
	}
	return dst
}
