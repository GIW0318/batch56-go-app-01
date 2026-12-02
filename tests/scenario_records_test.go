package task

import (
	"testing"
	"time"

	impl "gsb/batch56-go-app-billing-06"
)

// TestScenarioCrossMonth 复跑跨月账期：十一月余量不结转、跨月补录按所属账期
// 入账、月中价目版本切换前后的超额分别按当时价保留。
func TestScenarioCrossMonth(t *testing.T) {
	b := impl.NewAllowanceBook()
	if err := b.SetPriceVersion("v-old", time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), 4); err != nil {
		t.Fatalf("SetPriceVersion(v-old): %v", err)
	}
	if err := b.SetPriceVersion("v-new", time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC), 8); err != nil {
		t.Fatalf("SetPriceVersion(v-new): %v", err)
	}

	if err := b.OpenMonthlyPool("acct-x", "2026-11", 100, 0); err != nil {
		t.Fatalf("OpenMonthlyPool(2026-11): %v", err)
	}
	novUsed, err := b.ConsumeAllowance("acct-x", "2026-11", 40,
		time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("ConsumeAllowance(nov): %v", err)
	}
	t.Logf("[跨月] 十一月消费 40：扣池 %d、超额 %d、金额 %d、价目 %q",
		novUsed.PoolUsed, novUsed.OverageUnits, novUsed.OverageAmount, novUsed.PriceVersion)

	expired, err := b.ExpireUnused("acct-x", "2026-11")
	if err != nil {
		t.Fatalf("ExpireUnused(nov): %v", err)
	}
	t.Logf("[跨月] 十一月月末作废未用额度 %d 并关闭池", expired)
	if expired != 60 {
		t.Fatalf("expired = %d, want 60", expired)
	}

	if err := b.OpenMonthlyPool("acct-x", "2026-12", 0, 20); err != nil {
		t.Fatalf("OpenMonthlyPool(2026-12): %v", err)
	}
	gift, paid, err := b.RemainingBySource("acct-x", "2026-12")
	if err != nil {
		t.Fatalf("RemainingBySource(dec): %v", err)
	}
	t.Logf("[跨月] 十二月开池后余额：赠送 %d、付费 %d（十一月余量未结转）", gift, paid)
	if gift != 0 || paid != 20 {
		t.Fatalf("dec remaining gift=%d paid=%d, want 0/20", gift, paid)
	}

	beforeSwitch, err := b.ConsumeAllowance("acct-x", "2026-12", 30,
		time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("ConsumeAllowance(dec-before): %v", err)
	}
	t.Logf("[跨月] 12-05 消费 30：扣池 %d、超额 %d、金额 %d、价目 %q（旧价 4）",
		beforeSwitch.PoolUsed, beforeSwitch.OverageUnits, beforeSwitch.OverageAmount, beforeSwitch.PriceVersion)
	if beforeSwitch.PoolUsed != 20 || beforeSwitch.OverageUnits != 10 ||
		beforeSwitch.OverageAmount != 40 || beforeSwitch.PriceVersion != "v-old" {
		t.Fatalf("before switch result = %+v", beforeSwitch)
	}

	afterSwitch, err := b.ConsumeAllowance("acct-x", "2026-12", 5,
		time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("ConsumeAllowance(dec-after): %v", err)
	}
	t.Logf("[跨月] 12-20 消费 5：扣池 %d、超额 %d、金额 %d、价目 %q（新价 8）",
		afterSwitch.PoolUsed, afterSwitch.OverageUnits, afterSwitch.OverageAmount, afterSwitch.PriceVersion)
	if afterSwitch.PoolUsed != 0 || afterSwitch.OverageUnits != 5 ||
		afterSwitch.OverageAmount != 40 || afterSwitch.PriceVersion != "v-new" {
		t.Fatalf("after switch result = %+v", afterSwitch)
	}

	total, err := b.OverageTotal("acct-x", "2026-12")
	if err != nil {
		t.Fatalf("OverageTotal(dec): %v", err)
	}
	t.Logf("[跨月] 十二月超额累计 %d（40+40，未按月末新价整单重算）", total)
	if total != 80 {
		t.Fatalf("overage total = %d, want 80", total)
	}

	// 跨月补录：12 月开池后补记 11 月用量，必须由十一月已关闭的池承接，不挤进十二月。
	if _, err := b.ConsumeAllowance("acct-x", "2026-11", 1,
		time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)); err != impl.ErrPoolClosed {
		t.Fatalf("backdated consume on closed nov pool: want ErrPoolClosed, got %v", err)
	}
	t.Logf("[跨月] 跨月补录 11 月用量命中已关闭的十一月池：ErrPoolClosed，未挤进十二月池")

	if _, err := b.ConsumeAllowance("acct-x", "2026-12", 1,
		time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)); err != impl.ErrPeriodMismatch {
		t.Fatalf("mismatched usage time: want ErrPeriodMismatch, got %v", err)
	}
	t.Logf("[跨月] 用量时刻与账期不符：ErrPeriodMismatch")
}

// TestScenarioMidPeriodUpgrade 复跑账期中途升级：按剩余自然日折算新增付费额度，
// 升级前已计超额不追溯抵扣，价目切换只影响切换之后的用量。
func TestScenarioMidPeriodUpgrade(t *testing.T) {
	b := impl.NewAllowanceBook()
	if err := b.SetPriceVersion("p1", time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), 5); err != nil {
		t.Fatalf("SetPriceVersion(p1): %v", err)
	}
	if err := b.SetPriceVersion("p2", time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC), 9); err != nil {
		t.Fatalf("SetPriceVersion(p2): %v", err)
	}

	if err := b.OpenMonthlyPool("acct-u", "2026-11", 10, 10); err != nil {
		t.Fatalf("OpenMonthlyPool: %v", err)
	}
	first, err := b.ConsumeAllowance("acct-u", "2026-11", 30,
		time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("ConsumeAllowance(first): %v", err)
	}
	t.Logf("[升级] 11-05 消费 30：赠送扣 10、付费扣 10、超额 %d、金额 %d、价目 %q",
		first.OverageUnits, first.OverageAmount, first.PriceVersion)
	if first.PoolUsed != 20 || first.OverageUnits != 10 ||
		first.OverageAmount != 50 || first.PriceVersion != "p1" {
		t.Fatalf("first consume = %+v", first)
	}

	added, err := b.UpgradeProrate("acct-u", "2026-11", 300,
		time.Date(2026, 11, 21, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("UpgradeProrate: %v", err)
	}
	t.Logf("[升级] 11-21 升级追加 300：11 月共 30 天、含当日剩 10 天，折算新增付费额度 %d", added)
	if added != 100 {
		t.Fatalf("prorated addition = %d, want 100", added)
	}

	totalAfterUpgrade, err := b.OverageTotal("acct-u", "2026-11")
	if err != nil {
		t.Fatalf("OverageTotal after upgrade: %v", err)
	}
	t.Logf("[升级] 升级后超额累计仍为 %d，升级不追溯抵扣历史超额", totalAfterUpgrade)
	if totalAfterUpgrade != 50 {
		t.Fatalf("overage after upgrade = %d, want 50", totalAfterUpgrade)
	}

	second, err := b.ConsumeAllowance("acct-u", "2026-11", 40,
		time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("ConsumeAllowance(second): %v", err)
	}
	t.Logf("[升级] 11-25 消费 40：扣新池 %d、超额 %d、金额 %d、价目 %q（p2 新价 9）",
		second.PoolUsed, second.OverageUnits, second.OverageAmount, second.PriceVersion)
	if second.PoolUsed != 40 || second.OverageUnits != 0 || second.PriceVersion != "" {
		t.Fatalf("second consume = %+v", second)
	}

	gift, paid, err := b.RemainingBySource("acct-u", "2026-11")
	if err != nil {
		t.Fatalf("RemainingBySource: %v", err)
	}
	t.Logf("[升级] 升级后余额：赠送 %d、付费 %d（折算额度只进新池，赠送已用尽不补）", gift, paid)
	if gift != 0 || paid != 60 {
		t.Fatalf("remaining gift=%d paid=%d, want 0/60", gift, paid)
	}

	expired, err := b.ExpireUnused("acct-u", "2026-11")
	if err != nil {
		t.Fatalf("ExpireUnused: %v", err)
	}
	total, err := b.OverageTotal("acct-u", "2026-11")
	if err != nil {
		t.Fatalf("OverageTotal(final): %v", err)
	}
	t.Logf("[升级] 月末作废未用额度 %d 并关池；全月超额累计 %d 保持逐笔原价不变", expired, total)
	if expired != 60 || total != 50 {
		t.Fatalf("expired=%d total=%d, want 60/50", expired, total)
	}
}
