package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 商家端普通版和进阶功能第一批上 (docs/MERCHANT_FEATURES_DESIGN.md §14).

func featureState(t *testing.T, f *app.Features, key string) app.FeatureState {
	t.Helper()
	for _, s := range f.Features {
		if s.Key == key {
			return s
		}
	}
	t.Fatalf("no feature %s in %+v", key, f.Features)
	return app.FeatureState{}
}

// A store that signs up has the basic back office (GJ1): every feature off,
// the check of 3 digits too (Q8); the features of the second batch are not
// on the page yet (§17).
func TestFeaturesOfASignedUpStore(t *testing.T) {
	a, ctx := need(t), context.Background()
	out := signup(t, signupInput(signupPhone()))
	bid, owner := out.BranchID, out.User
	// a tea shop that delivers: 7 of 点单和订单, 5 of 配送, 6 of 员工 (申请审批、
	// 班次 come later, 业绩提成 is a service store's), 库存, 3 of 会员和营销
	// (the rest touch money), 5 of 广场, 5 of 店铺和接入
	f, err := a.FeaturesOf(ctx, bid)
	noErr(t, err)
	if f.Total != 32 || f.On != 0 || len(f.Log) != 0 {
		t.Fatalf("a new store has %d of %d on, %d switches", f.On, f.Total, len(f.Log))
	}
	if !slices.Equal(f.Groups, []string{"order", "delivery", "staff", "stock", "members", "plaza", "store"}) {
		t.Fatalf("groups %v", f.Groups)
	}
	for _, k := range []string{"promos", "stored", "requests", "work_shifts", "commission", "packs"} {
		if slices.ContainsFunc(f.Features, func(s app.FeatureState) bool { return s.Key == k }) {
			t.Fatalf("%s is on the page", k)
		}
		_, err := a.SetFeature(ctx, owner, bid, k, true)
		wantCode(t, err, "NOT_FOUND")
	}
	r := out.User.Roles[0]
	if r.Features == nil || r.Features.Total != 32 || r.Features.On != 0 || len(r.Features.Off) != 32 ||
		!slices.Contains(r.Features.Off, "handoff_check") || !slices.Contains(r.Features.Off, "members") {
		t.Fatalf("the sign-in says %+v", r.Features)
	}
	d, err := a.Dispatch(ctx, bid)
	noErr(t, err)
	if d.HandoffCheck {
		t.Fatal("a new store checks 3 digits")
	}
	b, err := a.BranchByID(ctx, bid)
	noErr(t, err)
	if b.BasketsEnabled || b.SchedulingEnabled || b.MeetSpot {
		t.Fatalf("a new store has baskets %v, scheduled %v, meet spot %v", b.BasketsEnabled, b.SchedulingEnabled, b.MeetSpot)
	}

	// 定向发送 needs 会员管理: it comes on with it (GJ23), and keeps it on
	f, err = a.SetFeature(ctx, owner, bid, "card_sends", true)
	noErr(t, err)
	if f.On != 2 || !featureState(t, f, "members").On || featureState(t, f, "card_sends").Source != "owner" ||
		!slices.Equal(featureState(t, f, "card_sends").Requires, []string{"members"}) {
		t.Fatalf("on: %d, %+v", f.On, featureState(t, f, "card_sends"))
	}
	if len(f.Log) != 2 || f.Log[0].Feature != "card_sends" || f.Log[1].Feature != "members" || !f.Log[0].On || f.Log[0].By == "" {
		t.Fatalf("log %+v", f.Log)
	}
	c, err := a.FeatureOffCheck(ctx, bid, "members")
	noErr(t, err)
	if !slices.Equal(c.NeededBy, []string{"card_sends"}) || !c.Stops() {
		t.Fatalf("off check %+v", c)
	}
	_, err = a.SetFeature(ctx, owner, bid, "members", false)
	wantCode(t, err, "FEATURE_NEEDED")
	_, err = a.SetFeature(ctx, owner, bid, "card_sends", false)
	noErr(t, err)
	f, err = a.SetFeature(ctx, owner, bid, "members", false)
	noErr(t, err)
	if f.On != 0 || len(f.Log) != 4 || f.Log[0].On {
		t.Fatalf("off: %d on, log %+v", f.On, f.Log)
	}
	// the same again does nothing
	f, err = a.SetFeature(ctx, owner, bid, "members", false)
	noErr(t, err)
	if len(f.Log) != 4 {
		t.Fatalf("log %d", len(f.Log))
	}

	// 库存 on: the stock of the inventory page, from now
	_, err = a.SetFeature(ctx, owner, bid, "stock", true)
	noErr(t, err)
	inv, err := a.InventorySettings(ctx, bid)
	noErr(t, err)
	if !inv.Enabled || inv.EnabledAt == nil {
		t.Fatalf("inventory %+v", inv)
	}
	// 核对后 3 位 on: the dispatch desk checks
	_, err = a.SetFeature(ctx, owner, bid, "handoff_check", true)
	noErr(t, err)
	d, err = a.Dispatch(ctx, bid)
	noErr(t, err)
	if !d.HandoffCheck {
		t.Fatal("the check is not on")
	}
	// the sign-in counts them
	_, u, err := a.Login(ctx, owner.Username, "password1")
	noErr(t, err)
	if r := u.Roles[0].Features; r.On != 2 || slices.Contains(r.Off, "stock") || !slices.Contains(r.Off, "members") ||
		!slices.Contains(r.Fresh, "stock") || !slices.Contains(r.Fresh, "handoff_check") {
		t.Fatalf("the sign-in says %+v", r)
	}
	// what no person turned on (the demo data, a task) is not 新 on the menu
	_, err = a.SetFeature(ctx, &app.User{}, bid, "queue", true)
	noErr(t, err)
	_, u, err = a.Login(ctx, owner.Username, "password1")
	noErr(t, err)
	if r := u.Roles[0].Features; r.On != 3 || slices.Contains(r.Off, "queue") || slices.Contains(r.Fresh, "queue") || !slices.Contains(r.Fresh, "stock") {
		t.Fatalf("the system's switch: %+v", r)
	}
}

// A store made before keeps what it had (§15): every feature on but those
// whose old switch was off by default (库存, 预约单, 见面点).
func TestFeaturesOfAStoreMadeBefore(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	owner := hireOwner(t, s)
	f, err := a.FeaturesOf(ctx, s.branchID)
	noErr(t, err)
	if f.Total != 32 || f.On != 29 {
		t.Fatalf("%d of %d on", f.On, f.Total)
	}
	for _, k := range []string{"stock", "scheduled", "meet_spot"} {
		if featureState(t, f, k).On {
			t.Fatalf("%s is on", k)
		}
	}
	if r := owner.Roles[0].Features; r == nil || r.On != 29 || !slices.Equal(r.Off, []string{"scheduled", "stock", "meet_spot"}) {
		t.Fatalf("the sign-in says %+v", r)
	}
	// 见面点 only where the store is on the map
	_, err = a.SetFeature(ctx, owner, s.branchID, "meet_spot", true)
	wantCode(t, err, "MEET_SPOT_NO_PLACE")

	// 后厨分工: not while a station is in use (GJ6)
	_, err = a.DB.Exec(ctx, `INSERT INTO kitchen_stations (branch_id, name, active) VALUES ($1, '炸台', true)`, s.branchID)
	noErr(t, err)
	c, err := a.FeatureOffCheck(ctx, s.branchID, "kitchen_plus")
	noErr(t, err)
	if len(c.Blocks) != 1 || c.Blocks[0].Kind != "stations_active" || c.Blocks[0].Count != 1 || !slices.Equal(c.Blocks[0].Items, []string{"炸台"}) {
		t.Fatalf("off check %+v", c)
	}
	_, err = a.SetFeature(ctx, owner, s.branchID, "kitchen_plus", false)
	wantCode(t, err, "FEATURE_IN_USE")
	_, err = a.DB.Exec(ctx, `UPDATE kitchen_stations SET active = false WHERE branch_id = $1`, s.branchID)
	noErr(t, err)
	_, err = a.SetFeature(ctx, owner, s.branchID, "kitchen_plus", false)
	noErr(t, err)

	// 角色权限: the roles the owner changed go back to the defaults first
	rp, err := a.RolePerms(ctx, s.branchID)
	noErr(t, err)
	_, err = a.SaveRolePerms(ctx, owner.ID, s.branchID, app.RolePermsInput{Cashier: rp.Cashier, Manager: rp.Cashier})
	noErr(t, err)
	_, err = a.SetFeature(ctx, owner, s.branchID, "roles", false)
	wantCode(t, err, "FEATURE_IN_USE")
	c, err = a.FeatureOffCheck(ctx, s.branchID, "roles")
	noErr(t, err)
	if len(c.Blocks) != 1 || !slices.Equal(c.Blocks[0].Items, []string{"manager"}) {
		t.Fatalf("roles %+v", c)
	}
	_, err = a.SaveRolePerms(ctx, owner.ID, s.branchID, app.RolePermsInput{Cashier: app.DefaultPerms("cashier"), Manager: app.DefaultPerms("manager")})
	noErr(t, err)
	_, err = a.SetFeature(ctx, owner, s.branchID, "roles", false)
	noErr(t, err)

	// 库存: not while a count goes round
	_, err = a.SetFeature(ctx, owner, s.branchID, "stock", true)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO stock_docs (branch_id, kind, seq, status) VALUES ($1, 'count', 108, 'counting')`, s.branchID)
	noErr(t, err)
	c, err = a.FeatureOffCheck(ctx, s.branchID, "stock")
	noErr(t, err)
	if len(c.Blocks) != 1 || c.Blocks[0].Kind != "stock_counts" || !slices.Equal(c.Blocks[0].Items, []string{"PD-0108"}) {
		t.Fatalf("stock %+v", c)
	}
	// the inventory page's switch waits the same
	inv, err := a.InventorySettings(ctx, s.branchID)
	noErr(t, err)
	inv.Enabled = false
	_, err = a.SaveInventorySettings(ctx, s.branchID, inv, app.Actor{Type: "staff", ID: owner.ID})
	wantCode(t, err, "FEATURE_IN_USE")

	// what the head office set, the store cannot switch (GJ16)
	_, err = a.DB.Exec(ctx, `INSERT INTO branch_features (branch_id, feature, enabled, locked, source) VALUES ($1, 'queue', true, true, 'hq')`, s.branchID)
	noErr(t, err)
	_, err = a.SetFeature(ctx, owner, s.branchID, "queue", false)
	wantCode(t, err, "FEATURE_LOCKED")
	f, err = a.FeaturesOf(ctx, s.branchID)
	noErr(t, err)
	if q := featureState(t, f, "queue"); !q.On || !q.Locked || q.Source != "hq" {
		t.Fatalf("queue %+v", q)
	}
}

// 招聘 off closes the store's jobs hiring: the card says so, it does not stop
// the switch (F15).
func TestFeatureHiringOffClosesJobs(t *testing.T) {
	a, ctx := need(t), context.Background()
	channelRules(t, nil)
	s := hiringStore(t, newHirePlace(), uniq("city"))
	owner := hireOwner(t, s)
	job := postJob(t, s, waiterJob())
	c, err := a.FeatureOffCheck(ctx, s.branchID, "hiring")
	noErr(t, err)
	if len(c.Blocks) != 1 || c.Blocks[0].Kind != "jobs_hiring" || c.Blocks[0].Count != 1 || !c.Blocks[0].Notice || c.Stops() {
		t.Fatalf("off check %+v", c)
	}
	_, err = a.SetFeature(ctx, owner, s.branchID, "hiring", false)
	noErr(t, err)
	if _, phase := jobStatus(t, job.ID); phase != "closed" {
		t.Fatalf("the job is %s", phase)
	}
}
