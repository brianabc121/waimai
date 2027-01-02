package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 商家端普通版和进阶功能第三批① (docs/MERCHANT_FEATURES_DESIGN.md §8, GJ9,
// GJ10, §21.9): the system's one suggestion a day and the common sets.

func TestFeatureTips(t *testing.T) {
	a, ctx := need(t), context.Background()
	tea := signup(t, signupInput(signupPhone()))
	bid := tea.BranchID
	owner := tea.User
	signIn := func() *app.RoleFeatures {
		t.Helper()
		_, u, err := a.Login(ctx, owner.Username, "password1")
		noErr(t, err)
		return u.Roles[0].Features
	}
	nextDay := func() {
		t.Helper()
		_, err := a.DB.Exec(ctx, `UPDATE branch_feature_tips SET day = day - 1 WHERE branch_id = $1`, bid)
		noErr(t, err)
	}

	// every rule is a query that runs
	for _, k := range app.TipRuleKeys() {
		if _, why, nums, err := a.TryTipRule(ctx, bid, k); err != nil || why == "" || nums == nil {
			t.Fatalf("rule %s: %q %v %v", k, why, nums, err)
		}
	}

	// none worked out today: the sign-in says so, the back office asks
	if f := signIn(); !f.TipDue || f.Tip != nil {
		t.Fatalf("before the first of the day: due %v, tip %+v", f.TipDue, f.Tip)
	}
	// a tea shop, not taking orders yet: 排队叫号 (§8.1), told on 全部订单
	tip, err := a.WorkFeatureTip(ctx, bid)
	noErr(t, err)
	if tip == nil || tip.Feature != "queue" || tip.Page != "orders" || tip.Why != "tea" || !slices.Equal(tip.Nums, []int{0}) {
		t.Fatalf("a tea shop's tip %+v", tip)
	}
	if f := signIn(); f.TipDue || f.Tip == nil || f.Tip.Feature != "queue" || f.Tip.Page != "orders" || f.Tip.Why != "tea" {
		t.Fatalf("the sign-in after: due %v, tip %+v", f.TipDue, f.Tip)
	}
	// once a day: the same again, even if the numbers changed meanwhile
	_, err = a.DB.Exec(ctx, `UPDATE branches SET business_type = 'quick' WHERE id = $1`, bid)
	noErr(t, err)
	again, err := a.WorkFeatureTip(ctx, bid)
	noErr(t, err)
	if again == nil || again.Feature != "queue" {
		t.Fatalf("worked out twice a day: %+v", again)
	}

	// told on its page: not again there, still on 进阶功能
	noErr(t, a.FeatureTipAct(ctx, owner, bid, "seen"))
	if f := signIn(); f.Tip != nil {
		t.Fatalf("told on its page twice: %+v", f.Tip)
	}
	if again, err = a.WorkFeatureTip(ctx, bid); err != nil || again == nil || !again.PageSeen {
		t.Fatalf("进阶功能 keeps it: %+v %v", again, err)
	}
	// 不用了: nothing else today, not 排队叫号 for 30 days
	noErr(t, a.FeatureTipAct(ctx, owner, bid, "no"))
	if again, err = a.WorkFeatureTip(ctx, bid); err != nil || again != nil {
		t.Fatalf("after 不用了: %+v %v", again, err)
	}
	wantCode(t, a.FeatureTipAct(ctx, owner, bid, "look"), "NO_TIP")
	wantCode(t, a.FeatureTipAct(ctx, owner, bid, "later"), "NOT_FOUND")
	_, err = a.DB.Exec(ctx, `UPDATE branches SET business_type = 'tea' WHERE id = $1`, bid)
	noErr(t, err)
	nextDay()
	if again, err = a.WorkFeatureTip(ctx, bid); err != nil || again != nil {
		t.Fatalf("the next day, 排队叫号 said no to and not taking orders: %+v %v", again, err)
	}

	// taking orders: 优惠活动和券; 看看, then turned on: gone
	_, err = a.DB.Exec(ctx, `UPDATE branches SET opened_at = now() WHERE id = $1`, bid)
	noErr(t, err)
	nextDay()
	if tip, err = a.WorkFeatureTip(ctx, bid); err != nil || tip == nil || tip.Feature != "promos" {
		t.Fatalf("taking orders: %+v %v", tip, err)
	}
	noErr(t, a.FeatureTipAct(ctx, owner, bid, "look"))
	if f := signIn(); f.Tip != nil {
		t.Fatalf("looked at, still told on its page: %+v", f.Tip)
	}
	_, err = a.SetFeature(ctx, owner, bid, "promos", true)
	noErr(t, err)
	if again, err = a.WorkFeatureTip(ctx, bid); err != nil || again != nil {
		t.Fatalf("turned on, still suggested: %+v %v", again, err)
	}

	// five people working there: 培训手册 (the staff page)
	for i := 0; i < 5; i++ {
		_, err := a.DB.Exec(ctx, `WITH u AS (INSERT INTO users (username, password_hash, display_name) VALUES ($1, 'x', 'S') RETURNING id)
			INSERT INTO user_branch_roles (user_id, branch_id, role) SELECT id, $2, 'cashier' FROM u`, uniq("tipstaff"), bid)
		noErr(t, err)
	}
	if yes, why, nums, err := a.TryTipRule(ctx, bid, "training"); err != nil || !yes || why != "staff" || !slices.Equal(nums, []int{5}) {
		t.Fatalf("five people: %v %q %v %v", yes, why, nums, err)
	}
	nextDay()
	if tip, err = a.WorkFeatureTip(ctx, bid); err != nil || tip == nil || tip.Feature != "training" || tip.Page != "staff" {
		t.Fatalf("five people: %+v %v", tip, err)
	}

	// what the platform sees (§11)
	p, err := a.PlatformFeaturesOf(ctx)
	noErr(t, err)
	if q := platformLine(t, p, "queue"); q.Tips30 < 1 || q.Nos30 < 1 {
		t.Fatalf("the platform's line of 排队叫号 %+v", q)
	}
	if q := platformLine(t, p, "promos"); q.Tips30 < 1 || q.Looks30 < 1 {
		t.Fatalf("the platform's line of 优惠活动和券 %+v", q)
	}
}

func TestFeatureCombos(t *testing.T) {
	a, ctx := need(t), context.Background()
	admin := adminActor(t)
	t.Cleanup(func() {
		resetPlatformFeatures(ctx, a)
	})
	tea := signup(t, signupInput(signupPhone()))
	bid, owner := tea.BranchID, tea.User
	f, err := a.FeaturesOf(ctx, bid)
	noErr(t, err)
	keys := []string{}
	for _, c := range f.Combos {
		keys = append(keys, c.Key)
		if c.On {
			t.Fatalf("a new store has a set on: %+v", c)
		}
	}
	// a shop that delivers: no packs (a service store's)
	if !slices.Equal(keys, []string{"riders", "staff", "stock", "regulars"}) {
		t.Fatalf("the sets of a tea shop: %v", keys)
	}
	hair := signupInput(signupPhone())
	hair.BusinessType, hair.Modes = "hair", []string{"visit"}
	salon := signup(t, hair)
	sf, err := a.FeaturesOf(ctx, salon.BranchID)
	noErr(t, err)
	keys = keys[:0]
	for _, c := range sf.Combos {
		keys = append(keys, c.Key)
	}
	if !slices.Equal(keys, []string{"staff", "stock", "regulars", "packs"}) {
		t.Fatalf("the sets of a salon: %v", keys)
	}

	// 员工多了要管, with 员工排班 not offered by the platform: the rest on
	_, err = a.SavePlatformFeatures(ctx, admin, []app.PlatformFeatureInput{{Key: "rota", Closed: true}})
	noErr(t, err)
	r, err := a.TurnOnCombo(ctx, owner, bid, "staff")
	noErr(t, err)
	// with 堂食、扫码、外卖、客户端下单 and 配送, which the store opened with (§22.2–§22.4)
	if len(r.Skipped) != 0 || r.On != 10 {
		t.Fatalf("the staff set: %d on, skipped %+v", r.On, r.Skipped)
	}
	for _, k := range []string{"training", "checklists", "requests", "attendance", "roles"} {
		if s := featureState(t, r.Features, k); !s.On || s.Source != "combo" {
			t.Fatalf("%s %+v", k, s)
		}
	}
	if featureListed(r.Features, "rota") {
		t.Fatal("one not offered is listed")
	}
	if i := slices.IndexFunc(r.Combos, func(c app.FeatureCombo) bool { return c.Key == "staff" }); i < 0 || !r.Combos[i].On ||
		slices.Contains(r.Combos[i].Features, "rota") {
		t.Fatalf("the set after: %+v", r.Combos)
	}
	if l := r.Log[0]; l.Source != "combo" || l.By == "" {
		t.Fatalf("the history %+v", l)
	}
	// 想多做回头客: 充值送 needs 会员管理, on with it; again, nothing more
	r, err = a.TurnOnCombo(ctx, owner, bid, "regulars")
	noErr(t, err)
	if r.On != 15 || len(r.Skipped) != 0 {
		t.Fatalf("the regulars set: %d on, skipped %+v", r.On, r.Skipped)
	}
	r, err = a.TurnOnCombo(ctx, owner, bid, "regulars")
	noErr(t, err)
	if r.On != 15 {
		t.Fatalf("again: %d on", r.On)
	}
	_, err = a.TurnOnCombo(ctx, owner, bid, "everything")
	wantCode(t, err, "NOT_FOUND")
}
