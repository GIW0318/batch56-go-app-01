// Command evidencechain 是 batch56-go-app-catalog-09 资格门禁的交付核对工具：
// 复现三条客服投诉、输出失效下架证据链清单、重新上架前后绑定版本对照，
// 并执行并发绑定/校验不变量核对。它只通过 task 包的导出 API 驱动门禁。
package main

import (
	"errors"
	"fmt"
	"math/rand"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	impl "gsb/batch56-go-app-catalog-09"
)

const (
	priceID     = "price-main-8801"
	compID      = "comp-cert-8801"
	channelID   = "channel-map-cn"
	productID   = "P-8801"
	oldListing  = "L-2026-0001"
	newListing  = "L-2026-0002"
	chainNowOld = int64(1000)
	chainNowNew = int64(7000)
)

var kindOrder = []string{impl.EvidencePrice, impl.EvidenceCompliance, impl.EvidenceChannel}

type reporter struct {
	mu       sync.Mutex
	failures []string
}

func (r *reporter) fail(format string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
	fmt.Printf("  [CHECK-FAIL] "+format+"\n", args...)
}

func (r *reporter) check(cond bool, format string, args ...any) {
	if cond {
		fmt.Printf("  [OK] "+format+"\n", args...)
		return
	}
	r.fail(format, args...)
}

func must(err error, context string) {
	if err != nil {
		fmt.Printf("  [FATAL] %s: %v\n", context, err)
		os.Exit(1)
	}
}

func main() {
	rep := &reporter{}

	fmt.Println("==============================================================")
	fmt.Println("batch56-go-app-catalog-09 ListingEvidenceGate 交付核对")
	fmt.Println("==============================================================")

	runComplaintRepro(rep)
	runEvidenceChain(rep)
	runIsolationDemo(rep)
	concurrencyReport := runConcurrencyCheck(rep)

	fmt.Println()
	fmt.Println("==============================================================")
	if len(rep.failures) == 0 && concurrencyReport.passed {
		fmt.Println("总体核对结论: 全部断言通过 (chain + complaints + isolation + concurrency)")
		fmt.Println("==============================================================")
		os.Exit(0)
	}
	fmt.Printf("总体核对结论: 存在 %d 条失败, 并发核对 passed=%v\n", len(rep.failures), concurrencyReport.passed)
	for _, f := range rep.failures {
		fmt.Println("  -", f)
	}
	fmt.Println("==============================================================")
	os.Exit(1)
}

// runComplaintRepro 逐条复现工单上的三条投诉，并证明门禁在对应控制点拦截。
func runComplaintRepro(rep *reporter) {
	fmt.Println()
	fmt.Println("########## 一、三条投诉复现与门禁拦截 ##########")

	// 投诉 1：合规证书过期后仍在售 —— 过期版本在资格校验时被逐条拦截，申请停在待审。
	fmt.Println("\n[投诉1] 合规证书 comp-exp@v1 validUntil=100，运营在 now=200 提交校验")
	g1 := impl.NewListingEvidenceGate()
	must(g1.RegisterEvidence(impl.EvidencePrice, "price-ok", 1, 1000), "register price")
	must(g1.RegisterEvidence(impl.EvidenceCompliance, "comp-exp", 1, 100), "register comp")
	must(g1.RegisterEvidence(impl.EvidenceChannel, "channel-ok", 1, 1000), "register channel")
	_, err := g1.SubmitListing("L-C1-EXPIRED", "P-C1")
	must(err, "submit C1")
	must(g1.BindEvidence("L-C1-EXPIRED", impl.EvidencePrice, "price-ok", 1), "bind price C1")
	must(g1.BindEvidence("L-C1-EXPIRED", impl.EvidenceCompliance, "comp-exp", 1), "bind comp C1")
	must(g1.BindEvidence("L-C1-EXPIRED", impl.EvidenceChannel, "channel-ok", 1), "bind channel C1")
	res1, err := g1.EvaluateEligibility("L-C1-EXPIRED", 200)
	must(err, "evaluate C1")
	fmt.Printf("  Eligible=%v Missing=%v\n", res1.Eligible, res1.Missing)
	for _, line := range g1.ExplainBlock("L-C1-EXPIRED", 200) {
		fmt.Println("  explain:", line)
	}
	state1, _ := g1.ListingState("L-C1-EXPIRED")
	rep.check(!res1.Eligible, "投诉1: 过期合规证书必须判定不合格")
	rep.check(state1 == impl.ListingPending, "投诉1: 校验不通过申请停在 pending (实际 %s)", state1)
	rep.check(containsJoined(res1.Blocked, impl.EvidenceCompliance), "投诉1: 阻塞原因逐条点名 compliance")

	// 投诉 2：重新上架沿用旧证书 —— 旧申请停售后 Relist 必须拒绝，换绑新版本被锁。
	fmt.Println("\n[投诉2] 旧申请 L-C2 绑定 comp-old@v1 被撤销后试图 Relist / 偷换 v2")
	g2 := impl.NewListingEvidenceGate()
	must(g2.RegisterEvidence(impl.EvidencePrice, "price-ok", 1, 1000), "register price C2")
	must(g2.RegisterEvidence(impl.EvidenceCompliance, "comp-old", 1, 1000), "register comp-old")
	must(g2.RegisterEvidence(impl.EvidenceCompliance, "comp-old", 2, 2000), "register comp-old v2")
	must(g2.RegisterEvidence(impl.EvidenceChannel, "channel-ok", 1, 1000), "register channel C2")
	_, err = g2.SubmitListing("L-C2-OLD", "P-C2")
	must(err, "submit C2")
	must(g2.BindEvidence("L-C2-OLD", impl.EvidencePrice, "price-ok", 1), "bind price C2")
	must(g2.BindEvidence("L-C2-OLD", impl.EvidenceCompliance, "comp-old", 1), "bind comp-old v1")
	must(g2.BindEvidence("L-C2-OLD", impl.EvidenceChannel, "channel-ok", 1), "bind channel C2")
	_, err = g2.EvaluateEligibility("L-C2-OLD", 100)
	must(err, "evaluate C2")
	must(g2.ExpireEvidence(impl.EvidenceCompliance, "comp-old", 1), "expire comp-old v1")
	_, err = g2.Relist("L-C2-OLD")
	rep.check(errors.Is(err, impl.ErrNewListingRequired), "投诉2: Relist 已停售申请返回 ErrNewListingRequired (实际 %v)", err)
	err = g2.BindEvidence("L-C2-OLD", impl.EvidenceCompliance, "comp-old", 2)
	rep.check(errors.Is(err, impl.ErrListingLocked), "投诉2: 停售旧申请换绑 v2 被 ErrListingLocked 拒绝 (实际 %v)", err)
	snap2, _ := g2.EvidenceSnapshot("L-C2-OLD")
	rep.check(snap2[impl.EvidenceCompliance].Version == 1, "投诉2: 旧申请快照仍钉住 comp-old@v1 (实际 v%d)", snap2[impl.EvidenceCompliance].Version)

	// 投诉 3：没有有效价格版本也上了架 —— 缺价格类 / 价格版本过期均被拦截。
	fmt.Println("\n[投诉3] 商品 P-C3 缺少有效价格版本（情形 A: 未绑定 price；情形 B: price@v1 已过期）")
	g3a := impl.NewListingEvidenceGate()
	must(g3a.RegisterEvidence(impl.EvidenceCompliance, "comp-ok", 1, 1000), "register comp C3a")
	must(g3a.RegisterEvidence(impl.EvidenceChannel, "channel-ok", 1, 1000), "register channel C3a")
	_, err = g3a.SubmitListing("L-C3-NO-PRICE", "P-C3")
	must(err, "submit C3a")
	must(g3a.BindEvidence("L-C3-NO-PRICE", impl.EvidenceCompliance, "comp-ok", 1), "bind comp C3a")
	must(g3a.BindEvidence("L-C3-NO-PRICE", impl.EvidenceChannel, "channel-ok", 1), "bind channel C3a")
	res3a, err := g3a.EvaluateEligibility("L-C3-NO-PRICE", 100)
	must(err, "evaluate C3a")
	fmt.Printf("  A 未绑价格: Eligible=%v Missing=%v\n", res3a.Eligible, res3a.Missing)
	for _, line := range g3a.ExplainBlock("L-C3-NO-PRICE", 100) {
		fmt.Println("  explain:", line)
	}
	rep.check(!res3a.Eligible && len(res3a.Missing) == 1 && res3a.Missing[0] == impl.EvidencePrice,
		"投诉3A: 缺价格类时 Missing=[price] (实际 %v)", res3a.Missing)

	g3b := impl.NewListingEvidenceGate()
	must(g3b.RegisterEvidence(impl.EvidencePrice, "price-stale", 1, 50), "register stale price")
	must(g3b.RegisterEvidence(impl.EvidenceCompliance, "comp-ok", 1, 1000), "register comp C3b")
	must(g3b.RegisterEvidence(impl.EvidenceChannel, "channel-ok", 1, 1000), "register channel C3b")
	_, err = g3b.SubmitListing("L-C3-STALE-PRICE", "P-C3")
	must(err, "submit C3b")
	must(g3b.BindEvidence("L-C3-STALE-PRICE", impl.EvidencePrice, "price-stale", 1), "bind stale price")
	must(g3b.BindEvidence("L-C3-STALE-PRICE", impl.EvidenceCompliance, "comp-ok", 1), "bind comp C3b")
	must(g3b.BindEvidence("L-C3-STALE-PRICE", impl.EvidenceChannel, "channel-ok", 1), "bind channel C3b")
	res3b, err := g3b.EvaluateEligibility("L-C3-STALE-PRICE", 200)
	must(err, "evaluate C3b")
	fmt.Printf("  B 价格过期: Eligible=%v Blocked=%v\n", res3b.Eligible, res3b.Blocked)
	rep.check(!res3b.Eligible && containsJoined(res3b.Blocked, impl.EvidencePrice),
		"投诉3B: 过期价格版本被逐条点名")
}

// runEvidenceChain 构造并打印“证据失效 -> 立即停售 -> 新建申请换版重上架”的完整证据链。
func runEvidenceChain(rep *reporter) {
	fmt.Println()
	fmt.Println("########## 二、失效下架证据链清单（L-2026-0001 / P-8801） ##########")

	g := impl.NewListingEvidenceGate()

	type chainEvent struct {
		Step    int
		Tick    int64
		Action  string
		Detail  string
		State   string
		Blocked string
	}
	events := make([]chainEvent, 0, 12)
	record := func(step int, tick int64, action, detail, state, blocked string) {
		events = append(events, chainEvent{step, tick, action, detail, state, blocked})
		fmt.Printf("  #%02d t=%-5d %-28s | %s | state=%s blocked=%s\n", step, tick, action, detail, state, blocked)
	}

	must(g.RegisterEvidence(impl.EvidencePrice, priceID, 1, 10000), "register price v1")
	must(g.RegisterEvidence(impl.EvidenceCompliance, compID, 1, 5000), "register comp v1")
	must(g.RegisterEvidence(impl.EvidenceChannel, channelID, 1, 10000), "register channel v1")
	record(1, 0, "REGISTER", "price "+priceID+"@v1 validUntil=10000; compliance "+compID+"@v1 validUntil=5000; channel "+channelID+"@v1 validUntil=10000", "-", "-")

	err := g.RegisterEvidence(impl.EvidenceCompliance, compID, 1, 9999)
	rep.check(errors.Is(err, impl.ErrEvidenceImmutable), "证据链: 同版本不同有效期登记被 ErrEvidenceImmutable 拒绝")
	must(g.RegisterEvidence(impl.EvidenceCompliance, compID, 1, 5000), "idempotent re-register")
	record(2, 0, "REGISTER-GUARD", "comp "+compID+"@v1 改有效期重登被拒; 同值重登幂等", "-", "-")

	_, err = g.SubmitListing(oldListing, productID)
	must(err, "submit old listing")
	record(3, 0, "SUBMIT", oldListing+" product="+productID+" -> pending", impl.ListingPending, "[]")

	must(g.BindEvidence(oldListing, impl.EvidencePrice, priceID, 1), "bind old price")
	must(g.BindEvidence(oldListing, impl.EvidenceCompliance, compID, 1), "bind old comp v1")
	must(g.BindEvidence(oldListing, impl.EvidenceChannel, channelID, 1), "bind old channel")
	record(4, 1000, "BIND", oldListing+" 绑定 price@v1 / compliance@v1 / channel@v1 (私有快照)", impl.ListingPending, "[]")

	res, err := g.EvaluateEligibility(oldListing, chainNowOld)
	must(err, "evaluate old")
	stateOld, _ := g.ListingState(oldListing)
	rep.check(res.Eligible && stateOld == impl.ListingListed, "证据链: t=1000 三类证据有效, 旧申请转为 listed (eligible=%v state=%s)", res.Eligible, stateOld)
	record(5, chainNowOld, "EVALUATE-PASS", "三类证据均有效 (1000<=5000/10000)", stateOld, "[]")

	// 合规证书换版：v1 有效期 5000 已过且被运营宣告撤销，门禁在同一锁内立即停售。
	must(g.ExpireEvidence(impl.EvidenceCompliance, compID, 1), "expire comp v1")
	stateAfterExpire, _ := g.ListingState(oldListing)
	blockedAfterExpire := g.ListBlocked()
	reason, _ := g.SuspensionReason(oldListing)
	rep.check(stateAfterExpire == impl.ListingSuspended, "证据链: ExpireEvidence 后旧申请立即 suspended (实际 %s)", stateAfterExpire)
	rep.check(len(blockedAfterExpire) == 1 && blockedAfterExpire[0] == oldListing, "证据链: 停售清单同步包含 %s (实际 %v)", oldListing, blockedAfterExpire)
	rep.check(strings.Contains(reason, compID), "证据链: 停售原因可复核且含证据坐标: %s", reason)
	record(6, 6000, "EXPIRE-EVIDENCE", "撤销 compliance "+compID+"@v1 (validUntil=5000 已过, 证书换版作废)", stateAfterExpire, fmt.Sprintf("%v", blockedAfterExpire))
	fmt.Println("       停售原因:", reason)

	err = g.ExpireEvidence(impl.EvidenceCompliance, compID, 1)
	rep.check(errors.Is(err, impl.ErrEvidenceRevoked), "证据链: 重复撤销同一版本返回 ErrEvidenceRevoked (实际 %v)", err)

	must(g.RegisterEvidence(impl.EvidenceCompliance, compID, 2, 20000), "register comp v2")
	record(7, 6500, "REGISTER-NEW-VERSION", "compliance "+compID+"@v2 validUntil=20000 另起记录; v1 旧记录保留", "-", "-")

	oldSnap, err := g.EvidenceSnapshot(oldListing)
	must(err, "old snapshot")
	rep.check(oldSnap[impl.EvidenceCompliance].Version == 1 && oldSnap[impl.EvidenceCompliance].ValidUntil == 5000,
		"证据链: 新版本登记后旧申请快照仍为 comp@v1/validUntil=5000 (实际 v%d vu=%d)",
		oldSnap[impl.EvidenceCompliance].Version, oldSnap[impl.EvidenceCompliance].ValidUntil)
	record(8, 6500, "SNAPSHOT-FROZEN", oldListing+" EvidenceSnapshot 仍钉住 compliance@v1", impl.ListingSuspended, fmt.Sprintf("%v", blockedAfterExpire))

	_, err = g.Relist(oldListing)
	rep.check(errors.Is(err, impl.ErrNewListingRequired), "证据链: Relist 旧申请被拒并要求新建申请 (实际 %v)", err)
	record(9, 6800, "RELIST-REJECTED", "Relist("+oldListing+") -> ErrNewListingRequired, 不复用旧申请/旧绑定", impl.ListingSuspended, fmt.Sprintf("%v", blockedAfterExpire))

	_, err = g.SubmitListing(newListing, productID)
	must(err, "submit new listing")
	must(g.BindEvidence(newListing, impl.EvidencePrice, priceID, 1), "bind new price")
	must(g.BindEvidence(newListing, impl.EvidenceCompliance, compID, 2), "bind new comp v2")
	must(g.BindEvidence(newListing, impl.EvidenceChannel, channelID, 1), "bind new channel")
	record(10, 7000, "SUBMIT-AND-BIND", newListing+" 新建申请, 绑定当时有效证据 compliance@v2", impl.ListingPending, fmt.Sprintf("%v", blockedAfterExpire))

	resNew, err := g.EvaluateEligibility(newListing, chainNowNew)
	must(err, "evaluate new")
	stateNew, _ := g.ListingState(newListing)
	rep.check(resNew.Eligible && stateNew == impl.ListingListed, "证据链: 新申请绑定 v2 后在 t=7000 校验通过并 listed (eligible=%v state=%s)", resNew.Eligible, stateNew)
	record(11, chainNowNew, "EVALUATE-PASS", newListing+" 三类证据在 t=7000 均有效 (comp@v2 vu=20000)", stateNew, fmt.Sprintf("%v", g.ListBlocked()))

	resOldRecheck, err := g.EvaluateEligibility(oldListing, chainNowNew)
	must(err, "re-evaluate old")
	stateOldFinal, _ := g.ListingState(oldListing)
	rep.check(!resOldRecheck.Eligible && stateOldFinal == impl.ListingSuspended, "证据链: 旧申请重校验仍不合格且保持 suspended, 不自动恢复")
	record(12, chainNowNew, "OLD-NO-RECOVER", oldListing+" 重校验 Blocked="+fmt.Sprintf("%d 条", len(resOldRecheck.Blocked)), stateOldFinal, fmt.Sprintf("%v", g.ListBlocked()))

	newSnap, err := g.EvidenceSnapshot(newListing)
	must(err, "new snapshot")

	fmt.Println("\n  证据链事件清单:")
	fmt.Println("  step | tick | action                 | detail")
	for _, e := range events {
		fmt.Printf("  %4d | %4d | %-22s | %s\n", e.Step, e.Tick, e.Action, e.Detail)
	}

	printBindingComparison(oldListing, oldSnap, stateOldFinal, newListing, newSnap, stateNew)
}

// printBindingComparison 输出重新上架前后两张申请的绑定版本对照。
func printBindingComparison(oldID string, oldSnap map[string]impl.EvidenceBinding, oldState string, newID string, newSnap map[string]impl.EvidenceBinding, newState string) {
	fmt.Println()
	fmt.Println("########## 三、重新上架前后绑定版本对照 ##########")
	fmt.Printf("  %-12s | %-28s | %-28s\n", "kind", oldID+" ("+oldState+")", newID+" ("+newState+")")
	fmt.Println("  ------------+------------------------------+------------------------------")
	for _, kind := range kindOrder {
		ob := oldSnap[kind]
		nb := newSnap[kind]
		fmt.Printf("  %-12s | %-28s | %-28s\n", kind,
			fmt.Sprintf("%s@v%d validUntil=%d", ob.EvidenceID, ob.Version, ob.ValidUntil),
			fmt.Sprintf("%s@v%d validUntil=%d", nb.EvidenceID, nb.Version, nb.ValidUntil))
	}
	fmt.Println()
	fmt.Println("  对照结论: 仅 compliance 由旧申请冻结的 v1 切换为新申请绑定的 v2;")
	fmt.Println("  price/channel 两份申请引用同一仍有效版本; 两张快照按申请隔离, 旧申请未被回写。")
}

// runIsolationDemo 验证行为边界 10：多份合规证书与未绑定渠道的状态不影响本申请结论。
func runIsolationDemo(rep *reporter) {
	fmt.Println()
	fmt.Println("########## 四、按申请绑定判定的隔离性核对 ##########")

	g := impl.NewListingEvidenceGate()
	must(g.RegisterEvidence(impl.EvidencePrice, "price-1", 1, 10000), "iso register price")
	must(g.RegisterEvidence(impl.EvidenceCompliance, "comp-A", 1, 10000), "iso register comp-A")
	must(g.RegisterEvidence(impl.EvidenceCompliance, "comp-B", 1, 10000), "iso register comp-B")
	must(g.RegisterEvidence(impl.EvidenceChannel, "channel-cn", 1, 10000), "iso register channel-cn")
	must(g.RegisterEvidence(impl.EvidenceChannel, "channel-other", 1, 10000), "iso register channel-other")

	// 同商品的另一份合规证书 comp-B 先被撤销；本申请只绑定 comp-A。
	must(g.ExpireEvidence(impl.EvidenceCompliance, "comp-B", 1), "expire unbound comp-B")
	// 另一条渠道映射 channel-other 被撤销；本申请只绑定 channel-cn。
	must(g.ExpireEvidence(impl.EvidenceChannel, "channel-other", 1), "expire unbound channel-other")

	_, err := g.SubmitListing("L-ISO-1", "P-9001")
	must(err, "submit iso")
	must(g.BindEvidence("L-ISO-1", impl.EvidencePrice, "price-1", 1), "bind iso price")
	must(g.BindEvidence("L-ISO-1", impl.EvidenceCompliance, "comp-A", 1), "bind iso comp-A")
	must(g.BindEvidence("L-ISO-1", impl.EvidenceChannel, "channel-cn", 1), "bind iso channel-cn")
	res, err := g.EvaluateEligibility("L-ISO-1", 1000)
	must(err, "evaluate iso")
	state, _ := g.ListingState("L-ISO-1")
	rep.check(res.Eligible && state == impl.ListingListed, "隔离: 同商品 comp-B/未绑定 channel-other 撤销不影响绑定 comp-A/channel-cn 的申请 (eligible=%v state=%s)", res.Eligible, state)
	rep.check(len(g.ListBlocked()) == 0, "隔离: 撤销未绑定证据不产生停售记录, ListBlocked=%v", g.ListBlocked())

	// 反向对照：绑定了被撤销版本的申请必须被拦截/停售。
	_, err = g.SubmitListing("L-ISO-2", "P-9002")
	must(err, "submit iso2")
	must(g.BindEvidence("L-ISO-2", impl.EvidencePrice, "price-1", 1), "bind iso2 price")
	must(g.BindEvidence("L-ISO-2", impl.EvidenceCompliance, "comp-B", 1), "bind iso2 comp-B")
	must(g.BindEvidence("L-ISO-2", impl.EvidenceChannel, "channel-cn", 1), "bind iso2 channel")
	res2, err := g.EvaluateEligibility("L-ISO-2", 1000)
	must(err, "evaluate iso2")
	rep.check(!res2.Eligible && containsJoined(res2.Blocked, "comp-B"), "隔离对照: 绑定被撤销 comp-B 的申请被逐条拦截")
}

type concurrencyReport struct {
	passed bool
	ops    int64
}

// runConcurrencyCheck 并发执行绑定/快照/校验/失效，核对锁内一致性与快照完整性。
func runConcurrencyCheck(rep *reporter) concurrencyReport {
	fmt.Println()
	fmt.Println("########## 五、并发绑定 + 资格校验核对 ##########")

	g := impl.NewListingEvidenceGate()
	must(g.RegisterEvidence(impl.EvidencePrice, "price-1", 1, 1_000_000), "conc register price")
	must(g.RegisterEvidence(impl.EvidenceCompliance, "comp-1", 1, 1_000_000), "conc register comp v1")
	must(g.RegisterEvidence(impl.EvidenceCompliance, "comp-1", 2, 2_000_000), "conc register comp v2")
	must(g.RegisterEvidence(impl.EvidenceChannel, "channel-1", 1, 1_000_000), "conc register channel")

	const listingCount = 16
	const workerCount = 12
	const iterations = 300
	ids := make([]string, listingCount)
	for i := 0; i < listingCount; i++ {
		ids[i] = fmt.Sprintf("LC-%02d", i)
		_, err := g.SubmitListing(ids[i], "P-CONC")
		must(err, "conc submit")
	}

	expectedValidUntil := map[string]int64{
		"price-1\x001":   1_000_000,
		"comp-1\x001":    1_000_000,
		"comp-1\x002":    2_000_000,
		"channel-1\x001": 1_000_000,
	}

	var ops, bindOK, bindLocked, evalEligible, evalBlocked, snapshotsChecked int64
	var wg sync.WaitGroup

	addFailure := func(format string, args ...any) { rep.fail(format, args...) }

	for w := 0; w < workerCount; w++ {
		wg.Add(1)
		go func(seed int64) {
			defer wg.Done()
			rnd := rand.New(rand.NewSource(seed*1000003 + 17))
			for i := 0; i < iterations; i++ {
				listingID := ids[rnd.Intn(listingCount)]
				atomic.AddInt64(&ops, 1)
				switch rnd.Intn(4) {
				case 0, 1:
					kind := kindOrder[rnd.Intn(3)]
					evidenceID, version := "price-1", 1
					switch kind {
					case impl.EvidenceCompliance:
						if rnd.Intn(2) == 0 {
							evidenceID, version = "comp-1", 1
						} else {
							evidenceID, version = "comp-1", 2
						}
					case impl.EvidenceChannel:
						evidenceID, version = "channel-1", 1
					}
					err := g.BindEvidence(listingID, kind, evidenceID, version)
					switch {
					case err == nil:
						atomic.AddInt64(&bindOK, 1)
					case errors.Is(err, impl.ErrListingLocked):
						atomic.AddInt64(&bindLocked, 1)
					default:
						addFailure("并发绑定出现非预期错误: listing=%s kind=%s %s@v%d err=%v", listingID, kind, evidenceID, version, err)
					}
				case 2:
					snapshot, err := g.EvidenceSnapshot(listingID)
					if err != nil {
						addFailure("并发快照错误: listing=%s err=%v", listingID, err)
						continue
					}
					atomic.AddInt64(&snapshotsChecked, 1)
					for kind, binding := range snapshot {
						if binding.Kind != kind {
							addFailure("快照键与绑定 Kind 不一致: key=%s binding=%+v", kind, binding)
						}
						want, ok := expectedValidUntil[fmt.Sprintf("%s\x00%d", binding.EvidenceID, binding.Version)]
						if !ok || binding.ValidUntil != want {
							addFailure("快照引用了未登记/被改写版本: %+v", binding)
						}
					}
					// 快照必须是副本：调用方改写不得回流台账。
					if len(snapshot) > 0 {
						for k := range snapshot {
							delete(snapshot, k)
						}
						again, err := g.EvidenceSnapshot(listingID)
						if err != nil || len(again) == 0 {
							addFailure("快照副本隔离失败: listing=%s err=%v len=%d", listingID, err, len(again))
						}
					}
				case 3:
					result, err := g.EvaluateEligibility(listingID, 500_000)
					if err != nil {
						addFailure("并发校验错误: listing=%s err=%v", listingID, err)
						continue
					}
					if result.Eligible {
						atomic.AddInt64(&evalEligible, 1)
					} else {
						atomic.AddInt64(&evalBlocked, 1)
					}
					_ = g.ExplainBlock(listingID, 500_000)
					state, err := g.ListingState(listingID)
					if err != nil {
						addFailure("并发状态读取错误: listing=%s err=%v", listingID, err)
					}
					if state != impl.ListingPending && state != impl.ListingListed && state != impl.ListingSuspended {
						addFailure("出现非法状态 %q (listing=%s)", state, listingID)
					}
				}
			}
		}(int64(w))
	}

	// 两个失效协程并发撤销 comp-1@v1：首次成功，其余得到 ErrEvidenceRevoked，均为预期。
	for e := 0; e < 2; e++ {
		wg.Add(1)
		go func(seed int64) {
			defer wg.Done()
			rnd := rand.New(rand.NewSource(seed*7919 + 3))
			for i := 0; i < 40; i++ {
				err := g.ExpireEvidence(impl.EvidenceCompliance, "comp-1", 1)
				if err != nil && !errors.Is(err, impl.ErrEvidenceRevoked) {
					addFailure("并发失效出现非预期错误: %v", err)
				}
				_ = g.ListBlocked()
				if rnd.Intn(3) == 0 {
					_, _ = g.ListingState(ids[rnd.Intn(listingCount)])
				}
			}
		}(int64(100 + e))
	}

	wg.Wait()

	// 收尾顺序核对：每张申请快照完整、状态合法，ListBlocked 与 suspended 状态一致。
	blocked := g.ListBlocked()
	blockedSet := make(map[string]bool, len(blocked))
	for _, id := range blocked {
		blockedSet[id] = true
	}
	for _, id := range ids {
		state, err := g.ListingState(id)
		if err != nil {
			addFailure("收尾状态错误: %v", err)
			continue
		}
		snapshot, err := g.EvidenceSnapshot(id)
		if err != nil {
			addFailure("收尾快照错误: %v", err)
			continue
		}
		for _, kind := range kindOrder {
			if binding, ok := snapshot[kind]; ok {
				if binding.EvidenceID == "" || binding.Version < 1 || binding.ValidUntil <= 0 {
					addFailure("收尾发现半份/不完整绑定: listing=%s kind=%s binding=%+v", id, kind, binding)
				}
			}
		}
		if state == impl.ListingSuspended && !blockedSet[id] {
			addFailure("停售清单遗漏 suspended 申请 %s", id)
		}
		if state != impl.ListingSuspended && blockedSet[id] {
			addFailure("ListBlocked 包含非 suspended 申请 %s (state=%s)", id, state)
		}
		if _, err := g.EvaluateEligibility(id, 500_000); err != nil {
			addFailure("收尾校验错误: %s err=%v", id, err)
		}
	}

	passed := len(rep.failures) == 0
	fmt.Printf("  并发规模: listings=%d workers=%d iters/worker=%d (+2 失效协程 x40)\n", listingCount, workerCount, iterations)
	fmt.Printf("  操作计数: total=%d bindOK=%d bindLocked=%d snapshotChecks=%d evalEligible=%d evalBlocked=%d\n",
		ops, bindOK, bindLocked, snapshotsChecked, evalEligible, evalBlocked)
	fmt.Printf("  收尾: ListBlocked=%v\n", blocked)
	if passed {
		fmt.Println("  并发核对结论: PASS —— 同一把锁内串行化全部变更/校验, 未观察到半份绑定或数据竞争断言失败")
	} else {
		fmt.Printf("  并发核对结论: FAIL —— %d 条失败\n", len(rep.failures))
	}
	return concurrencyReport{passed: passed, ops: ops}
}

func containsJoined(lines []string, needle string) bool {
	for _, line := range lines {
		if strings.Contains(line, needle) {
			return true
		}
	}
	return false
}
