package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 商家端普通版和进阶功能第二批⑤ (docs/MERCHANT_FEATURES_DESIGN.md §11, GJ18,
// §21.8): what the platform has new stores of each kind open with, a feature
// it does not offer (不开放) kept or turned off for the stores that have it,
// and how many stores use each.

func platformLine(t *testing.T, p *app.PlatformFeatures, key string) app.PlatformFeature {
	t.Helper()
	for _, f := range p.Features {
		if f.Key == key {
			return f
		}
	}
	t.Fatalf("no line %s", key)
	return app.PlatformFeature{}
}

func onKeys(t *testing.T, a *app.App, branchID int64) []string {
	t.Helper()
	f, err := a.FeaturesOf(context.Background(), branchID)
	noErr(t, err)
	out := []string{}
	for _, s := range f.Features {
		if s.On {
			out = append(out, s.Key)
		}
	}
	return out
}

// resetPlatformFeatures puts the platform's block back as the migrations
// left it, for the tests that follow: 配送 opens with new stores that
// deliver, 堂食、扫码、外卖下单 with new stores that sell goods (docs/MERCHANT_FEATURES_DESIGN.md
// §22.2, §22.3)
func resetPlatformFeatures(ctx context.Context, a *app.App) {
	_, _ = a.DB.Exec(ctx, `DELETE FROM platform_features WHERE feature NOT IN ('own_riders', 'dine_orders', 'scan_orders', 'delivery_orders', 'online_orders', 'staff')`)
	_, _ = a.DB.Exec(ctx, `INSERT INTO platform_features (feature, new_for) VALUES ('own_riders', '{goods,parcel}'),
		('dine_orders', '{goods}'), ('scan_orders', '{goods}'), ('delivery_orders', '{goods}'), ('online_orders', '{goods}'), ('staff', '{goods,services,parcel}')
		ON CONFLICT (feature) DO UPDATE SET new_for = EXCLUDED.new_for, closed = false, closed_off = false`)
	a.ForgetPlatformFeatures()
}

func featureListed(f *app.Features, key string) bool {
	return slices.ContainsFunc(f.Features, func(s app.FeatureState) bool { return s.Key == key })
}

func TestPlatformFeatures(t *testing.T) {
	a, ctx := need(t), context.Background()
	admin := adminActor(t)
	t.Cleanup(func() {
		resetPlatformFeatures(ctx, a)
	})
	save := func(in ...app.PlatformFeatureInput) *app.PlatformFeatures {
		t.Helper()
		p, err := a.SavePlatformFeatures(ctx, admin, in)
		noErr(t, err)
		return p
	}

	// refused: a feature a kind of store does not have (业绩提成 is a service
	// store's), a closed one new stores open with, a closed one that one
	// they open with needs (GJ23), an unknown one
	for _, in := range [][]app.PlatformFeatureInput{
		{{Key: "commission", NewFor: []string{"goods"}}},
		{{Key: "queue", NewFor: []string{"goods"}, Closed: true}},
		{{Key: "card_sends", NewFor: []string{"goods"}}, {Key: "members", Closed: true}},
		{{Key: "nothing"}},
	} {
		_, err := a.SavePlatformFeatures(ctx, admin, in)
		wantCode(t, err, "VALIDATION")
	}

	before, err := a.PlatformFeaturesOf(ctx)
	noErr(t, err)
	if q := platformLine(t, before, "queue"); !slices.Equal(q.Kinds, []string{"goods", "services"}) || len(q.NewFor) != 0 || q.Closed {
		t.Fatalf("queue %+v", q)
	}
	if c := platformLine(t, before, "commission"); !slices.Equal(c.Kinds, []string{"services"}) {
		t.Fatalf("commission %+v", c)
	}
	// 配送: new stores that deliver open with their own riders (§22.3)
	if r := platformLine(t, before, "own_riders"); !slices.Equal(r.NewFor, []string{"goods", "parcel"}) || r.Closed {
		t.Fatalf("own riders %+v", r)
	}
	// 堂食下单, 扫码下单, 外卖下单: new stores that sell goods open with all three (§22.2)
	for _, k := range []string{"dine_orders", "scan_orders", "delivery_orders", "online_orders"} {
		if o := platformLine(t, before, k); !slices.Equal(o.NewFor, []string{"goods"}) || o.Closed {
			t.Fatalf("%s %+v", k, o)
		}
	}

	// new goods stores open with 排队叫号 and 定向发送 (and 会员管理, which it
	// needs) and 见面点, service stores with 业绩提成; 见面点 is not ready in a
	// store with no place on the map yet, so it stays off there
	p := save(app.PlatformFeatureInput{Key: "queue", NewFor: []string{"goods"}},
		app.PlatformFeatureInput{Key: "card_sends", NewFor: []string{"goods"}},
		app.PlatformFeatureInput{Key: "commission", NewFor: []string{"services"}},
		app.PlatformFeatureInput{Key: "meet_spot", NewFor: []string{"goods"}})
	if !slices.Equal(platformLine(t, p, "queue").NewFor, []string{"goods"}) || p.UpdatedBy == "" || p.TurnedOff != 0 {
		t.Fatalf("saved %+v", platformLine(t, p, "queue"))
	}

	tea := signup(t, signupInput(signupPhone()))
	if got := onKeys(t, a, tea.BranchID); !slices.Equal(got, []string{"dine_orders", "scan_orders", "delivery_orders", "online_orders", "own_riders", "staff", "queue", "members", "card_sends", "meet_spot"}) {
		t.Fatalf("a new tea shop has %v", got)
	}
	f, err := a.FeaturesOf(ctx, tea.BranchID)
	noErr(t, err)
	if s := featureState(t, f, "queue"); s.Source != "platform" || s.ChangedBy != "" || len(f.Log) != 10 || f.Log[0].Source != "platform" {
		t.Fatalf("queue %+v, log %+v", s, f.Log)
	}
	if r := tea.User.Roles[0].Features; r.On != 10 || len(r.Fresh) != 0 {
		t.Fatalf("the sign-in: %d on, %v marked new", r.On, r.Fresh)
	}
	// one that only hired and starts selling gets them too, with 招聘
	hirer := signup(t, hireOnlyInput(signupPhone()))
	if got := onKeys(t, a, hirer.BranchID); len(got) != 0 {
		t.Fatalf("a store that only hires has %v", got)
	}
	noErr(t, a.OpenOrdering(ctx, hirer.BranchID, []string{"pickup"}, app.Actor{Type: "user", ID: hirer.User.ID}))
	if got := onKeys(t, a, hirer.BranchID); !slices.Contains(got, "hiring") || !slices.Contains(got, "queue") || !slices.Contains(got, "card_sends") {
		t.Fatalf("it opened ordering with %v", got)
	}
	hair := signupInput(signupPhone())
	hair.BusinessType, hair.Modes = "hair", []string{"visit"}
	salon := signup(t, hair)
	if got := onKeys(t, a, salon.BranchID); !slices.Equal(got, []string{"staff", "commission"}) {
		t.Fatalf("a new salon has %v", got)
	}
	// a merchant and a store the platform adds with 从普通版开始 ticked begin
	// the same way (no place yet: no 见面点); the seed's and the tests'
	// stores, and the platform's with it left out, have every feature (§21.8)
	m, err := a.AdminCreateMerchant(ctx, admin, app.NewMerchant{MerchantName: "P", BranchName: "P", Slug: uniq("pf"), Basic: true,
		Owner: app.NewUser{Username: uniq("pfo"), Password: "password1", DisplayName: "Owner"}})
	noErr(t, err)
	full, err := a.AdminCreateMerchant(ctx, admin, app.NewMerchant{MerchantName: "PF", BranchName: "PF", Slug: uniq("pff"),
		Owner: app.NewUser{Username: uniq("pffo"), Password: "password1", DisplayName: "Owner"}})
	noErr(t, err)
	if got := onKeys(t, a, full.BranchID); len(got) < 30 {
		t.Fatalf("the platform's merchant not begun basic has %d on", len(got))
	}
	if got := onKeys(t, a, m.BranchID); !slices.Equal(got, []string{"dine_orders", "scan_orders", "delivery_orders", "online_orders", "own_riders", "staff", "queue", "members", "card_sends"}) {
		t.Fatalf("the platform's merchant has %v", got)
	}
	two, err := a.CreateBranch(ctx, admin, m.MerchantID, app.BranchInput{Name: "P2", Slug: uniq("pf2"), Basic: true})
	noErr(t, err)
	if got := onKeys(t, a, two); !slices.Equal(got, []string{"dine_orders", "scan_orders", "delivery_orders", "online_orders", "own_riders", "staff", "queue", "members", "card_sends"}) {
		t.Fatalf("the platform's second store has %v", got)
	}
	old := newStore(t, false)
	if got := onKeys(t, a, old.branchID); len(got) < 30 || !slices.Contains(got, "yp") {
		t.Fatalf("a store made before has %d on", len(got))
	}

	// the merchant's page of the platform: its store's 进阶功能
	d, err := a.GetMerchant(ctx, m.MerchantID)
	noErr(t, err)
	if b := d.Branches[0]; !slices.Equal(b.FeaturesOn, []string{"dine_orders", "scan_orders", "delivery_orders", "online_orders", "own_riders", "staff", "queue", "members", "card_sends"}) || b.Features == nil || b.Features.On != 9 {
		t.Fatalf("the merchant's page: %v %+v", b.FeaturesOn, b.Features)
	}

	// how many use each: the owner's switches count, the platform's do not
	p0, err := a.PlatformFeaturesOf(ctx)
	noErr(t, err)
	_, err = a.SetFeature(ctx, tea.User, tea.BranchID, "rota", true)
	noErr(t, err)
	p1, err := a.PlatformFeaturesOf(ctx)
	noErr(t, err)
	if x, y := platformLine(t, p0, "rota"), platformLine(t, p1, "rota"); y.On != x.On+1 || y.Opened30 != x.Opened30+1 || y.Stores != x.Stores {
		t.Fatalf("rota before %+v after %+v", x, y)
	}
	if q := platformLine(t, p1, "queue"); q.Opened30 != platformLine(t, before, "queue").Opened30 || q.On < 3 || q.Stores < q.On {
		t.Fatalf("queue %+v", q)
	}

	// 黄页 not offered, the stores that have it keep it: a store without it
	// does not see it and cannot turn it on; one with it sees it, turns it
	// off, and then cannot turn it on again
	p = save(app.PlatformFeatureInput{Key: "yp", Closed: true})
	if p.TurnedOff != 0 || !platformLine(t, p, "yp").Closed {
		t.Fatalf("closed %+v", p)
	}
	f, err = a.FeaturesOf(ctx, tea.BranchID)
	noErr(t, err)
	if featureListed(f, "yp") {
		t.Fatal("a store without it sees 黄页")
	}
	_, err = a.SetFeature(ctx, tea.User, tea.BranchID, "yp", true)
	wantCode(t, err, "FEATURE_CLOSED")
	if u := login(t, tea.User.Username); !slices.Contains(u.Roles[0].Features.None, "yp") {
		t.Fatalf("the sign-in lists %v", u.Roles[0].Features.None)
	}
	if !slices.Contains(a.FeatureHidden(), "yp") {
		t.Fatal("hidden")
	}
	oldOwner := login(t, old.ownerName)
	f, err = a.FeaturesOf(ctx, old.branchID)
	noErr(t, err)
	if !featureState(t, f, "yp").On || slices.Contains(oldOwner.Roles[0].Features.None, "yp") {
		t.Fatal("the store that has it lost 黄页")
	}
	f, err = a.SetFeature(ctx, oldOwner, old.branchID, "yp", false)
	noErr(t, err)
	if featureListed(f, "yp") {
		t.Fatal("turned off, still listed")
	}
	_, err = a.SetFeature(ctx, oldOwner, old.branchID, "yp", true)
	wantCode(t, err, "FEATURE_CLOSED")

	// 会员管理 not offered and turned off for the stores that have it: the
	// new tea shop is skipped while 定向发送 needs it (GJ23); the platform's
	// merchant turned 定向发送 off first, so its store is turned off
	_, err = a.SetFeature(ctx, userByLogin(t, d.Users[0].Username), m.BranchID, "card_sends", false)
	noErr(t, err)
	p = save(app.PlatformFeatureInput{Key: "card_sends"}, app.PlatformFeatureInput{Key: "members", Closed: true, ClosedOff: true})
	i := slices.IndexFunc(p.Skipped, func(s app.PlatformSkip) bool { return s.BranchID == tea.BranchID })
	if i < 0 || p.Skipped[i].Why != "needed" || !slices.Equal(p.Skipped[i].Check.NeededBy, []string{"card_sends"}) || p.TurnedOff < 1 {
		t.Fatalf("turned off %d, skipped %+v", p.TurnedOff, p.Skipped)
	}
	if got := onKeys(t, a, m.BranchID); !slices.Equal(got, []string{"dine_orders", "scan_orders", "delivery_orders", "online_orders", "own_riders", "staff", "queue"}) {
		t.Fatalf("the platform's merchant has %v", got)
	}
	if got := onKeys(t, a, tea.BranchID); !slices.Contains(got, "members") {
		t.Fatalf("the tea shop has %v", got)
	}
	f, err = a.FeaturesOf(ctx, m.BranchID)
	noErr(t, err)
	if featureListed(f, "members") || f.Log[0].Source != "platform" || f.Log[0].On || f.Log[0].By != "" {
		t.Fatalf("members listed %v, log %+v", featureListed(f, "members"), f.Log[0])
	}
	// saved again: the stores skipped are tried again (the tea shop turned
	// 定向发送 off meanwhile)
	_, err = a.SetFeature(ctx, tea.User, tea.BranchID, "card_sends", false)
	noErr(t, err)
	p = save(app.PlatformFeatureInput{Key: "members", Closed: true, ClosedOff: true})
	if slices.ContainsFunc(p.Skipped, func(s app.PlatformSkip) bool { return s.BranchID == tea.BranchID }) ||
		slices.Contains(onKeys(t, a, tea.BranchID), "members") {
		t.Fatalf("the tea shop skipped again: %+v", p.Skipped)
	}

	// offered again: the stores the platform turned off have it back; the
	// store whose owner turned 黄页 off does not
	p = save(app.PlatformFeatureInput{Key: "members"}, app.PlatformFeatureInput{Key: "yp"})
	if p.TurnedOn < 2 {
		t.Fatalf("turned back on %d", p.TurnedOn)
	}
	if got := onKeys(t, a, m.BranchID); !slices.Equal(got, []string{"dine_orders", "scan_orders", "delivery_orders", "online_orders", "own_riders", "staff", "queue", "members"}) {
		t.Fatalf("the platform's merchant has %v", got)
	}
	if got := onKeys(t, a, tea.BranchID); !slices.Contains(got, "members") || slices.Contains(got, "card_sends") {
		t.Fatalf("the tea shop has %v", got)
	}
	if slices.Contains(onKeys(t, a, old.branchID), "yp") || slices.Contains(a.FeatureHidden(), "yp") {
		t.Fatal("黄页 came back where its owner turned it off")
	}
	_, err = a.SetFeature(ctx, oldOwner, old.branchID, "yp", true)
	noErr(t, err)
}
