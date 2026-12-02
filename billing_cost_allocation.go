package task

import "errors"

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
}

// NewCostPool 建立一个待分摊的成本池。
func NewCostPool(poolID, period string, totalCents int64) (*CostAllocation, error) {
	return &CostAllocation{}, nil
}

// AddProject 把项目及其当期用量加入成本池。
func (c *CostAllocation) AddProject(projectID string, usageUnits int64) error {
	return errNotImplemented
}

// WeightByUsage 返回当期各项目的权重。
func (c *CostAllocation) WeightByUsage() (map[string]int64, error) {
	return nil, errNotImplemented
}

// Allocate 按权重分摊成本池总额。
func (c *CostAllocation) Allocate() ([]ProjectShare, error) {
	return nil, errNotImplemented
}

// Shares 返回最近一次分摊的结果。
func (c *CostAllocation) Shares() []ProjectShare { return nil }

// ApplyRoundingAdjustment 把分币差并入权重最大的项目并单列调整行。
func (c *CostAllocation) ApplyRoundingAdjustment(shares []ProjectShare) ([]ProjectShare, error) {
	return nil, errNotImplemented
}

// CloseProject 登记项目从某个账期起关闭。
func (c *CostAllocation) CloseProject(projectID, fromPeriod string) error {
	return errNotImplemented
}

// ReallocateRemaining 只把剩余项目按权重重分摊到指定账期。
func (c *CostAllocation) ReallocateRemaining(period string) ([]ProjectShare, error) {
	return nil, errNotImplemented
}

// LockPeriodRule 把规则版本绑定到账期。
func (c *CostAllocation) LockPeriodRule(period, ruleVersion string) error {
	return errNotImplemented
}

// RuleVersion 返回账期绑定的规则版本。
func (c *CostAllocation) RuleVersion(period string) string { return "" }

// Seal 封存当前账期。
func (c *CostAllocation) Seal() error { return errNotImplemented }

// Sealed 返回指定账期是否已封存。
func (c *CostAllocation) Sealed(period string) bool { return false }

// State 返回成本池状态。
func (c *CostAllocation) State() string { return "" }

// Total 返回成本池总额。
func (c *CostAllocation) Total() int64 { return 0 }
