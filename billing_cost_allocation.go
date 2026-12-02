package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidPool      = errors.New("invalid cost pool")
	ErrInvalidUsage     = errors.New("usage units must be positive")
	ErrDuplicateProject = errors.New("project already in pool")
	ErrProjectUnknown   = errors.New("project not found in pool")
	ErrNoProjects       = errors.New("cost pool has no projects")
	ErrAlreadyAllocated = errors.New("period already allocated")
	ErrPeriodSealed     = errors.New("period is sealed")
	ErrNotAllocated     = errors.New("period not allocated")
	ErrRuleLocked       = errors.New("period rule version already locked")
	ErrInvalidShares    = errors.New("shares are invalid")
)

const (
	RoundingRowID = "ROUNDING_ADJUSTMENT"

	PoolPending   = "pending"
	PoolAllocated = "allocated"
	PoolSealed    = "sealed"
)

// CostPool 是某个账期的共享成本池。
type CostPool struct {
	PoolID     string
	Period     string
	TotalCents int64
}

// ProjectUsage 是项目当期计量用量。
type ProjectUsage struct {
	ProjectID string
	Units     int64
}

// ProjectShare 是某个项目在某次分摊中的份额。
type ProjectShare struct {
	ProjectID            string
	Weight               int64
	AmountCents          int64
	IsRoundingAdjustment bool
}

// CostAllocation 负责按用量权重分摊共享成本并保证合计守恒。
type CostAllocation struct {
	Pool CostPool

	mu               sync.Mutex
	usages           map[string]int64
	closures         map[string]string
	rules            map[string]string
	shares           []ProjectShare
	periodShares     map[string][]ProjectShare
	allocatedPeriods map[string]bool
	sealedPeriods    map[string]bool
	state            string
}

// NewCostPool 建立一个待分摊的成本池。
func NewCostPool(poolID, period string, totalCents int64) (*CostAllocation, error) {
	if poolID == "" || period == "" || totalCents <= 0 {
		return nil, ErrInvalidPool
	}
	return &CostAllocation{
		Pool: CostPool{
			PoolID:     poolID,
			Period:     period,
			TotalCents: totalCents,
		},
		usages:           make(map[string]int64),
		closures:         make(map[string]string),
		rules:            make(map[string]string),
		periodShares:     make(map[string][]ProjectShare),
		allocatedPeriods: make(map[string]bool),
		sealedPeriods:    make(map[string]bool),
		state:            PoolPending,
	}, nil
}

// AddProject 把项目及其当期用量加入成本池。
func (c *CostAllocation) AddProject(projectID string, usageUnits int64) error {
	if projectID == "" || usageUnits <= 0 {
		return ErrInvalidUsage
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.usages[projectID]; ok {
		return ErrDuplicateProject
	}
	c.usages[projectID] = usageUnits
	return nil
}

// WeightByUsage 返回当期各项目的权重。
func (c *CostAllocation) WeightByUsage() (map[string]int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.usages) == 0 {
		return nil, ErrNoProjects
	}
	weights := make(map[string]int64, len(c.usages))
	for id, units := range c.usages {
		weights[id] = units
	}
	return weights, nil
}

// Allocate 按权重分摊成本池总额。
func (c *CostAllocation) Allocate() ([]ProjectShare, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sealedPeriods[c.Pool.Period] {
		return nil, ErrPeriodSealed
	}
	if c.allocatedPeriods[c.Pool.Period] {
		return nil, ErrAlreadyAllocated
	}
	if len(c.usages) == 0 {
		return nil, ErrNoProjects
	}
	active := make([]ProjectUsage, 0, len(c.usages))
	for id, units := range c.usages {
		active = append(active, ProjectUsage{ProjectID: id, Units: units})
	}
	shares, err := splitByWeight(c.Pool.TotalCents, active)
	if err != nil {
		return nil, err
	}
	c.allocatedPeriods[c.Pool.Period] = true
	c.periodShares[c.Pool.Period] = cloneShares(shares)
	c.shares = shares
	c.state = PoolAllocated
	return cloneShares(shares), nil
}

// Shares 返回最近一次分摊的结果。
func (c *CostAllocation) Shares() []ProjectShare {
	c.mu.Lock()
	defer c.mu.Unlock()
	return cloneShares(c.shares)
}

// ApplyRoundingAdjustment 把分币差并入权重最大的项目并单列调整行。
func (c *CostAllocation) ApplyRoundingAdjustment(shares []ProjectShare) ([]ProjectShare, error) {
	var projects []ProjectShare
	var totalWeight int64
	var sum int64
	for _, share := range shares {
		if share.IsRoundingAdjustment {
			continue
		}
		if share.ProjectID == "" || share.Weight < 0 {
			return nil, ErrInvalidShares
		}
		totalWeight += share.Weight
		sum += share.AmountCents
		projects = append(projects, share)
	}
	if len(projects) == 0 || totalWeight <= 0 {
		return nil, ErrInvalidShares
	}
	diff := c.Pool.TotalCents - sum
	heaviest := heaviestIndex(projects)
	projects[heaviest].AmountCents += diff
	result := append(cloneShares(projects), ProjectShare{
		ProjectID:            RoundingRowID,
		AmountCents:          diff,
		IsRoundingAdjustment: true,
	})
	if sumProjectAmounts(result) != c.Pool.TotalCents {
		return nil, ErrInvalidShares
	}
	return result, nil
}

// CloseProject 登记项目从某个账期起关闭。
func (c *CostAllocation) CloseProject(projectID, fromPeriod string) error {
	if projectID == "" || fromPeriod == "" {
		return ErrProjectUnknown
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.usages[projectID]; !ok {
		return ErrProjectUnknown
	}
	c.closures[projectID] = fromPeriod
	return nil
}

// ReallocateRemaining 只把剩余项目按权重重分摊到指定账期。
func (c *CostAllocation) ReallocateRemaining(period string) ([]ProjectShare, error) {
	if period == "" {
		return nil, ErrInvalidPool
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state == PoolSealed || c.sealedPeriods[period] {
		return nil, ErrPeriodSealed
	}
	if c.allocatedPeriods[period] {
		return nil, ErrAlreadyAllocated
	}
	var active []ProjectUsage
	for id, units := range c.usages {
		if from, closed := c.closures[id]; closed && period >= from {
			continue
		}
		active = append(active, ProjectUsage{ProjectID: id, Units: units})
	}
	if len(active) == 0 {
		return nil, ErrNoProjects
	}
	shares, err := splitByWeight(c.Pool.TotalCents, active)
	if err != nil {
		return nil, err
	}
	c.allocatedPeriods[period] = true
	c.periodShares[period] = cloneShares(shares)
	return shares, nil
}

// LockPeriodRule 把规则版本绑定到账期。
func (c *CostAllocation) LockPeriodRule(period, ruleVersion string) error {
	if period == "" || ruleVersion == "" {
		return ErrInvalidPool
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if existing, ok := c.rules[period]; ok && existing != ruleVersion {
		return ErrRuleLocked
	}
	c.rules[period] = ruleVersion
	return nil
}

// RuleVersion 返回账期绑定的规则版本。
func (c *CostAllocation) RuleVersion(period string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rules[period]
}

// Seal 封存当前账期。
func (c *CostAllocation) Seal() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state == PoolSealed {
		return ErrPeriodSealed
	}
	if c.state != PoolAllocated {
		return ErrNotAllocated
	}
	c.state = PoolSealed
	c.sealedPeriods[c.Pool.Period] = true
	return nil
}

// Sealed 返回指定账期是否已封存。
func (c *CostAllocation) Sealed(period string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sealedPeriods[period]
}

// State 返回成本池状态。
func (c *CostAllocation) State() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// Total 返回成本池总额。
func (c *CostAllocation) Total() int64 { return c.Pool.TotalCents }

// splitByWeight 先按权重向下取整拆分，再把分币差并入权重最大的项目，
// 最后追加一行舍入调整审计记录。合计不守恒时整次作废。
func splitByWeight(totalCents int64, projects []ProjectUsage) ([]ProjectShare, error) {
	sort.Slice(projects, func(i, j int) bool {
		return projects[i].ProjectID < projects[j].ProjectID
	})
	var totalWeight int64
	for _, p := range projects {
		totalWeight += p.Units
	}
	if totalWeight <= 0 {
		return nil, ErrNoProjects
	}
	shares := make([]ProjectShare, 0, len(projects)+1)
	var sum int64
	for _, p := range projects {
		amount := totalCents * p.Units / totalWeight
		shares = append(shares, ProjectShare{
			ProjectID:   p.ProjectID,
			Weight:      p.Units,
			AmountCents: amount,
		})
		sum += amount
	}
	diff := totalCents - sum
	heaviest := heaviestIndex(shares)
	shares[heaviest].AmountCents += diff
	shares = append(shares, ProjectShare{
		ProjectID:            RoundingRowID,
		AmountCents:          diff,
		IsRoundingAdjustment: true,
	})
	if sumProjectAmounts(shares) != totalCents {
		return nil, ErrInvalidShares
	}
	return shares, nil
}

// heaviestIndex 选出权重最大的项目，权重相同时按项目标识字典序取最小者。
func heaviestIndex(shares []ProjectShare) int {
	best := 0
	for i := 1; i < len(shares); i++ {
		if shares[i].Weight > shares[best].Weight ||
			(shares[i].Weight == shares[best].Weight && shares[i].ProjectID < shares[best].ProjectID) {
			best = i
		}
	}
	return best
}

func sumProjectAmounts(shares []ProjectShare) int64 {
	var total int64
	for _, share := range shares {
		if share.IsRoundingAdjustment {
			continue
		}
		total += share.AmountCents
	}
	return total
}

func cloneShares(shares []ProjectShare) []ProjectShare {
	if shares == nil {
		return nil
	}
	out := make([]ProjectShare, len(shares))
	copy(out, shares)
	return out
}
