package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Disposition tiers derived from the current credit score.
const (
	TierTrusted    = "trusted"
	TierNormal     = "normal"
	TierRestricted = "restricted"
)

// Errors returned by ModerationCreditDailyCap.
var (
	ErrDayClosed     = errors.New("day is settled and closed")
	ErrEmptyEventKey = errors.New("event key is empty")
)

// LedgerEntry is the immutable record of one credit event.
type LedgerEntry struct {
	EventKey string
	AuthorID string
	Delta    int
	Applied  int
	Pooled   int
	Day      time.Time
}

type poolChunk struct {
	Remaining int
}

type manualEntry struct {
	Delta int
	At    time.Time
}

type dayAccount struct {
	Day        time.Time
	UsedAdd    int
	UsedDeduct int
	Closed     bool
	Settled    bool
	SettledNet int
}

type authorAccount struct {
	credit     int
	pool       []poolChunk
	ledger     []LedgerEntry
	eventIndex map[string]LedgerEntry
	days       map[string]*dayAccount
	manual     []manualEntry
}

// ModerationCreditDailyCap tracks daily credit changes and the pending pool of
// one moderation service.
type ModerationCreditDailyCap struct {
	mu             sync.Mutex
	startCredit    int
	dailyDeductCap int
	dailyAddCap    int
	authors        map[string]*authorAccount
}

// NewModerationCreditDailyCap creates a credit book with the given starting
// credit and the two daily net-change caps.
func NewModerationCreditDailyCap(startCredit, dailyDeductCap, dailyAddCap int) *ModerationCreditDailyCap {
	if dailyDeductCap < 0 {
		dailyDeductCap = 0
	}
	if dailyAddCap < 0 {
		dailyAddCap = 0
	}
	return &ModerationCreditDailyCap{
		startCredit:    startCredit,
		dailyDeductCap: dailyDeductCap,
		dailyAddCap:    dailyAddCap,
		authors:        make(map[string]*authorAccount),
	}
}

// PostEvent records one credit event and applies as much of it as the daily cap
// allows.
func (m *ModerationCreditDailyCap) PostEvent(authorID, eventKey string, delta int, at time.Time) (LedgerEntry, error) {
	if eventKey == "" {
		return LedgerEntry{}, fmt.Errorf("moderation credit: %w", ErrEmptyEventKey)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	author := m.author(authorID)
	if entry, ok := author.eventIndex[eventKey]; ok {
		return entry, nil
	}

	dayKey := dateKey(at)
	day, ok := author.days[dayKey]
	if !ok {
		day = &dayAccount{Day: normalizeDay(at)}
		author.days[dayKey] = day
	}
	if day.Closed {
		return LedgerEntry{}, fmt.Errorf("moderation credit: %w: author=%s day=%s", ErrDayClosed, authorID, dayKey)
	}

	applied := m.applyWithinQuota(day, delta)
	pooled := delta - applied
	author.credit += applied
	day.SettledNet += applied

	if pooled != 0 {
		author.pool = append(author.pool, poolChunk{Remaining: pooled})
	}

	entry := LedgerEntry{
		EventKey: eventKey,
		AuthorID: authorID,
		Delta:    delta,
		Applied:  applied,
		Pooled:   pooled,
		Day:      normalizeDay(at),
	}
	author.ledger = append(author.ledger, entry)
	author.eventIndex[eventKey] = entry
	return entry, nil
}

// SettleDay closes a natural day and returns the net change applied that day.
func (m *ModerationCreditDailyCap) SettleDay(authorID string, day time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	author := m.author(authorID)

	dayKey := dateKey(day)
	account, ok := author.days[dayKey]
	if !ok {
		account = &dayAccount{Day: normalizeDay(day)}
		author.days[dayKey] = account
	}
	if account.Settled {
		return account.SettledNet, nil
	}

	account.Settled = true
	account.Closed = true
	return account.SettledNet, nil
}

// ReleasePool releases pooled credit against the remaining daily quota.
func (m *ModerationCreditDailyCap) ReleasePool(authorID string, day time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	author, ok := m.authors[authorID]
	if !ok || len(author.pool) == 0 {
		return 0, nil
	}

	dayKey := dateKey(day)
	account, ok := author.days[dayKey]
	if !ok {
		account = &dayAccount{Day: normalizeDay(day)}
		author.days[dayKey] = account
	}

	released := 0
	for len(author.pool) > 0 {
		chunk := &author.pool[0]
		if chunk.Remaining == 0 {
			author.pool = author.pool[1:]
			continue
		}

		if chunk.Remaining > 0 {
			room := m.dailyAddCap - account.UsedAdd
			if room <= 0 {
				break
			}
			amount := chunk.Remaining
			if amount > room {
				amount = room
			}
			account.UsedAdd += amount
			released += amount
			author.credit += amount
			chunk.Remaining -= amount
		} else {
			room := m.dailyDeductCap - account.UsedDeduct
			if room <= 0 {
				break
			}
			amount := -chunk.Remaining
			if amount > room {
				amount = room
			}
			account.UsedDeduct += amount
			released -= amount
			author.credit -= amount
			chunk.Remaining += amount
		}

		if chunk.Remaining == 0 {
			author.pool = author.pool[1:]
			continue
		}
		break
	}
	return released, nil
}

// CreditOf returns the current credit score of an author.
func (m *ModerationCreditDailyCap) CreditOf(authorID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()

	if author, ok := m.authors[authorID]; ok {
		return author.credit
	}
	return m.startCredit
}

// PendingPool returns the credit still waiting in the pending pool.
func (m *ModerationCreditDailyCap) PendingPool(authorID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()

	author, ok := m.authors[authorID]
	if !ok {
		return 0
	}
	total := 0
	for _, chunk := range author.pool {
		total += chunk.Remaining
	}
	return total
}

// AdjustManual records a manual adjustment.
func (m *ModerationCreditDailyCap) AdjustManual(authorID string, delta int, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	author := m.author(authorID)
	author.credit += delta
	author.manual = append(author.manual, manualEntry{Delta: delta, At: at})
	return nil
}

// Ledger returns the event entries of an author in submission order.
func (m *ModerationCreditDailyCap) Ledger(authorID string) []LedgerEntry {
	m.mu.Lock()
	defer m.mu.Unlock()

	author, ok := m.authors[authorID]
	if !ok || len(author.ledger) == 0 {
		return nil
	}
	entries := make([]LedgerEntry, len(author.ledger))
	copy(entries, author.ledger)
	return entries
}

// TierOf returns the disposition tier implied by the current credit score.
func (m *ModerationCreditDailyCap) TierOf(authorID string) string {
	m.mu.Lock()
	defer m.mu.Unlock()

	credit := m.startCredit
	if author, ok := m.authors[authorID]; ok {
		credit = author.credit
	}
	switch {
	case credit >= 80:
		return TierTrusted
	case credit >= 50:
		return TierNormal
	default:
		return TierRestricted
	}
}

type snapshotChunk struct {
	Remaining int `json:"remaining"`
}

type snapshotManual struct {
	Delta int       `json:"delta"`
	At    time.Time `json:"at"`
}

type snapshotDay struct {
	Day        time.Time `json:"day"`
	UsedAdd    int       `json:"used_add"`
	UsedDeduct int       `json:"used_deduct"`
	Closed     bool      `json:"closed"`
	Settled    bool      `json:"settled"`
	SettledNet int       `json:"settled_net"`
}

type snapshotAuthor struct {
	Credit int                    `json:"credit"`
	Pool   []snapshotChunk        `json:"pool"`
	Ledger []LedgerEntry          `json:"ledger"`
	Days   map[string]snapshotDay `json:"days"`
	Manual []snapshotManual       `json:"manual"`
}

type snapshotState struct {
	Version        int                       `json:"version"`
	StartCredit    int                       `json:"start_credit"`
	DailyDeductCap int                       `json:"daily_deduct_cap"`
	DailyAddCap    int                       `json:"daily_add_cap"`
	Authors        map[string]snapshotAuthor `json:"authors"`
}

// Snapshot serializes credit, pending pool and ledger.
func (m *ModerationCreditDailyCap) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	state := snapshotState{
		Version:        1,
		StartCredit:    m.startCredit,
		DailyDeductCap: m.dailyDeductCap,
		DailyAddCap:    m.dailyAddCap,
		Authors:        make(map[string]snapshotAuthor, len(m.authors)),
	}
	for authorID, author := range m.authors {
		snapshot := snapshotAuthor{
			Credit: author.credit,
			Pool:   make([]snapshotChunk, len(author.pool)),
			Ledger: append([]LedgerEntry(nil), author.ledger...),
			Days:   make(map[string]snapshotDay, len(author.days)),
			Manual: make([]snapshotManual, len(author.manual)),
		}
		for i, chunk := range author.pool {
			snapshot.Pool[i] = snapshotChunk{Remaining: chunk.Remaining}
		}
		for key, day := range author.days {
			snapshot.Days[key] = snapshotDay{
				Day:        day.Day,
				UsedAdd:    day.UsedAdd,
				UsedDeduct: day.UsedDeduct,
				Closed:     day.Closed,
				Settled:    day.Settled,
				SettledNet: day.SettledNet,
			}
		}
		for i, adjustment := range author.manual {
			snapshot.Manual[i] = snapshotManual{Delta: adjustment.Delta, At: adjustment.At}
		}
		state.Authors[authorID] = snapshot
	}

	data, err := json.Marshal(state)
	if err != nil {
		return nil, fmt.Errorf("moderation credit: snapshot: %w", err)
	}
	return data, nil
}

// Restore loads a snapshot produced by Snapshot.
func (m *ModerationCreditDailyCap) Restore(data []byte) error {
	var state snapshotState
	if err := json.Unmarshal(data, &state); err != nil {
		return fmt.Errorf("moderation credit: restore snapshot: %w", err)
	}

	authors := make(map[string]*authorAccount, len(state.Authors))
	for authorID, snapshot := range state.Authors {
		author := &authorAccount{
			credit:     snapshot.Credit,
			ledger:     append([]LedgerEntry(nil), snapshot.Ledger...),
			eventIndex: make(map[string]LedgerEntry, len(snapshot.Ledger)),
			days:       make(map[string]*dayAccount, len(snapshot.Days)),
			manual:     make([]manualEntry, len(snapshot.Manual)),
			pool:       make([]poolChunk, len(snapshot.Pool)),
		}
		for i, entry := range author.ledger {
			if _, exists := author.eventIndex[entry.EventKey]; !exists {
				author.eventIndex[entry.EventKey] = author.ledger[i]
			}
		}
		for i, chunk := range snapshot.Pool {
			author.pool[i] = poolChunk{Remaining: chunk.Remaining}
		}
		for key, day := range snapshot.Days {
			author.days[key] = &dayAccount{
				Day:        day.Day,
				UsedAdd:    day.UsedAdd,
				UsedDeduct: day.UsedDeduct,
				Closed:     day.Closed,
				Settled:    day.Settled,
				SettledNet: day.SettledNet,
			}
		}
		for i, adjustment := range snapshot.Manual {
			author.manual[i] = manualEntry{Delta: adjustment.Delta, At: adjustment.At}
		}
		authors[authorID] = author
	}

	m.mu.Lock()
	m.authors = authors
	m.mu.Unlock()
	return nil
}

func (m *ModerationCreditDailyCap) author(authorID string) *authorAccount {
	if m.authors == nil {
		m.authors = make(map[string]*authorAccount)
	}
	author, ok := m.authors[authorID]
	if ok {
		return author
	}
	author = &authorAccount{
		credit:     m.startCredit,
		eventIndex: make(map[string]LedgerEntry),
		days:       make(map[string]*dayAccount),
	}
	m.authors[authorID] = author
	return author
}

func (m *ModerationCreditDailyCap) applyWithinQuota(day *dayAccount, delta int) int {
	if delta == 0 {
		return 0
	}
	if delta > 0 {
		room := m.dailyAddCap - day.UsedAdd
		if room <= 0 {
			return 0
		}
		if delta <= room {
			day.UsedAdd += delta
			return delta
		}
		day.UsedAdd += room
		return room
	}

	room := m.dailyDeductCap - day.UsedDeduct
	if room <= 0 {
		return 0
	}
	amount := -delta
	if amount <= room {
		day.UsedDeduct += amount
		return delta
	}
	day.UsedDeduct += room
	return -room
}

func normalizeDay(at time.Time) time.Time {
	year, month, day := at.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, at.Location())
}

func dateKey(at time.Time) string {
	return at.Format("2006-01-02")
}
