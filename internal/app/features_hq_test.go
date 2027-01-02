package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 总部设置下发“进阶功能” (商家端普通版和进阶功能第二批④,
// docs/MERCHANT_FEATURES_DESIGN.md §10, GJ16): a template that turns a
// feature on and what it needs off refused; a hand-down that turns features
// on and off at both stores, skips BGC's 库存 while a count goes round there
// (GJ6) and 会员管理 while 定向发送 on needs it (GJ23), passes over a feature
// the stores do not have; what it locks the owner cannot switch; the page's
// rows with their groups and the stores skipped; a store added later and
// one the head office opens (the basics, then the template); a feature let
// go of; the check of what the head office locks (LS14) clean.
func TestHQFeatures(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	makati, bgc := c.branchID, c.b2
	boss := c.scope(t, c.boss)
	for _, id := range []int64{makati, bgc} {
		_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH', currency='PHP' WHERE id=$1`, id)
		noErr(t, err)
	}
	// BGC counts its stock
	setFeature(t, bgc, "stock", true)
	_, err := a.DB.Exec(ctx, `INSERT INTO stock_docs (branch_id, kind, seq, status) VALUES ($1, 'count', 108, 'counting')`, bgc)
	noErr(t, err)
	on := func(v bool) app.SettingValue { return app.SettingValue{On: &v} }
	state := func(id int64, key string) app.FeatureState {
		t.Helper()
		f, err := a.FeaturesOf(ctx, id)
		noErr(t, err)
		return featureState(t, f, key)
	}

	// refused: 充值送 on with 会员管理 off; a feature there is not
	for _, bad := range [][]app.HQSettingInput{
		{{Key: "f.stored", Mode: "suggest", Value: on(true)}, {Key: "f.members", Mode: "lock", Value: on(false)}},
		{{Key: "f.nothing", Mode: "lock", Value: on(true)}},
	} {
		wantCode(t, a.HQSaveSettings(ctx, boss, c.boss, bad), "VALIDATION")
	}

	tmpl := []app.HQSettingInput{
		{Key: "f.queue", Mode: "lock", Value: on(false)},
		{Key: "f.scheduled", Mode: "suggest", Value: on(true)},
		{Key: "f.handoff_check", Mode: "lock", Value: on(false)},
		{Key: "f.stock", Mode: "lock", Value: on(false)},
		{Key: "f.stored", Mode: "suggest", Value: on(false)},
		{Key: "f.members", Mode: "suggest", Value: on(false)},
		// a store that sells goods has no commission (F16): passed over
		{Key: "f.commission", Mode: "suggest", Value: on(true)},
	}
	noErr(t, a.HQSaveSettings(ctx, boss, c.boss, tmpl))

	// the preview, store by store in the page's order
	plan, err := a.HQSettingsPreview(ctx, boss, false)
	noErr(t, err)
	got := map[int64][]string{}
	for _, l := range plan.Lines {
		got[l.BranchID] = append(got[l.BranchID], l.Key+" "+l.Action+" "+l.Why)
		switch {
		case l.Key == "f.stock" && l.BranchID == bgc:
			if l.Check == nil || len(l.Check.Blocks) != 1 || l.Check.Blocks[0].Kind != "stock_counts" ||
				!slices.Equal(l.Check.Blocks[0].Items, []string{"PD-0108"}) {
				t.Fatalf("BGC's stock: %+v", l.Check)
			}
		case l.Key == "f.members":
			if l.Check == nil || !slices.Equal(l.Check.NeededBy, []string{"card_sends"}) {
				t.Fatalf("members at %d: %+v", l.BranchID, l.Check)
			}
		}
	}
	want := func(stock string) []string {
		return []string{stock, "f.queue set ", "f.scheduled set ", "f.handoff_check set ", "f.members skipped needed", "f.stored set "}
	}
	if !slices.Equal(got[makati], want("f.stock same ")) || !slices.Equal(got[bgc], want("f.stock skipped in_use")) ||
		plan.Stores != 2 || plan.Changed != 8 {
		t.Fatalf("the preview: %d stores, %d changed\nMakati %q\nBGC %q", plan.Stores, plan.Changed, got[makati], got[bgc])
	}

	out, err := a.HQPublishSettings(ctx, boss, c.boss, false)
	noErr(t, err)
	if out.Changed != 8 {
		t.Fatalf("handed down: %+v", out)
	}
	for _, x := range []struct {
		id     int64
		key    string
		on     bool
		locked bool
	}{
		{makati, "queue", false, true}, {makati, "scheduled", true, false}, {makati, "handoff_check", false, true},
		{makati, "stock", false, true}, {makati, "stored", false, false}, {makati, "members", true, false},
		{makati, "card_sends", true, false},
		// BGC's stock skipped: on, and not locked
		{bgc, "queue", false, true}, {bgc, "stock", true, false}, {bgc, "stored", false, false},
	} {
		if s := state(x.id, x.key); s.On != x.on || s.Locked != x.locked {
			t.Fatalf("store %d %s after the hand-down: %+v", x.id, x.key, s)
		}
	}
	if s := state(makati, "queue"); s.Source != "hq" || s.ChangedBy == "" {
		t.Fatalf("switched by the head office, by its boss: %+v", s)
	}

	// what is locked the owner cannot switch; what is suggested the store's own
	_, err = a.SetFeature(ctx, c.boss, makati, "queue", true)
	wantCode(t, err, "FEATURE_LOCKED")
	_, err = a.SetFeature(ctx, c.boss, makati, "handoff_check", true)
	wantCode(t, err, "FEATURE_LOCKED")
	_, err = a.SetFeature(ctx, c.boss, makati, "scheduled", false)
	noErr(t, err)
	if s, err := a.StoreHQSettingsOf(ctx, makati); err != nil || s.Locks["f.queue"].On == nil || *s.Locks["f.queue"].On ||
		s.Suggested["f.scheduled"].On == nil {
		t.Fatalf("what Makati is handed: %+v %v", s, err)
	}

	// the page: the features with their groups, BGC's stock and both stores' members skipped
	p, err := a.HQSettingsOf(ctx, boss)
	noErr(t, err)
	rows := map[string]app.HQSettingRow{}
	for _, r := range p.Rows {
		rows[r.Key] = r
	}
	if r := rows["f.stock"]; r.Group != "main" || r.Mode != "lock" || len(r.Skipped) != 1 || r.Skipped[0].BranchID != bgc ||
		r.Skipped[0].Check == nil || r.Skipped[0].Check.Blocks[0].Items[0] != "PD-0108" {
		t.Fatalf("the stock row: %+v", r)
	}
	if r := rows["f.members"]; len(r.Skipped) != 2 || r.Group != "members" {
		t.Fatalf("the members row: %+v", r)
	}
	if r := rows["f.queue"]; len(r.Stores) != 1 || *r.Stores[0].Value.On || len(r.Stores[0].Branches) != 2 {
		t.Fatalf("the queue as the stores have it: %+v", r)
	}
	if _, ok := rows["handoff_check"]; ok || p.Rows[len(p.Rows)-1].Key != "assist" {
		t.Fatalf("the check of 3 digits is a feature now, the assistant last: %v", ok)
	}
	rec, err := a.HQSettingsPublished(ctx, boss, p.Publishes[0].ID)
	noErr(t, err)
	if i := slices.IndexFunc(rec.Lines, func(l app.HQSettingLine) bool { return l.BranchID == bgc && l.Key == "f.stock" }); i < 0 ||
		rec.Lines[i].Action != "skipped" || rec.Lines[i].Check == nil {
		t.Fatalf("the record: %+v", rec.Lines)
	}

	// a store added later: the last hand-down, over what a store added has
	cebu, err := a.CreateBranch(ctx, adminActor(t), c.mid, app.BranchInput{Name: "Cebu", Slug: uniq("b")})
	noErr(t, err)
	if s := state(cebu, "queue"); s.On || !s.Locked {
		t.Fatalf("Cebu's queue: %+v", s)
	}
	if s := state(cebu, "stored"); s.On {
		t.Fatalf("Cebu's stored: %+v", s)
	}
	// one the head office opens: the basics, then the template
	opened, err := a.HQOpenStore(ctx, boss, app.HQOpenInput{Name: "Ortigas 店", Modes: []string{"pickup", "delivery"}, Place: manila(), From: makati})
	noErr(t, err)
	f, err := a.FeaturesOf(ctx, opened.BranchID)
	noErr(t, err)
	// 堂食、扫码、外卖下单 and 配送、客户端下单、员工 open with a new store that sells goods and delivers (§22.2–§22.5)
	if f.On != 7 || !featureState(t, f, "scheduled").On || !featureState(t, f, "own_riders").On || !featureState(t, f, "delivery_orders").On || !featureState(t, f, "dine_orders").On || !featureState(t, f, "scan_orders").On || !featureState(t, f, "queue").Locked {
		ons := []string{}
		for _, x := range f.Features {
			if x.On {
				ons = append(ons, x.Key)
			}
		}
		t.Fatalf("the store opened: %d on %v", f.On, ons)
	}

	// 排队叫号 no longer handed down: let go of, as it is
	noErr(t, a.HQSaveSettings(ctx, boss, c.boss, tmpl[1:]))
	plan, err = a.HQSettingsPreview(ctx, boss, false)
	noErr(t, err)
	if i := slices.IndexFunc(plan.Lines, func(l app.HQSettingLine) bool { return l.BranchID == makati && l.Key == "f.queue" }); i < 0 ||
		plan.Lines[i].Action != "released" {
		t.Fatalf("the queue let go of: %+v", plan.Lines)
	}
	_, err = a.HQPublishSettings(ctx, boss, c.boss, false)
	noErr(t, err)
	if s := state(makati, "queue"); s.On || s.Locked {
		t.Fatalf("Makati's queue let go of: %+v", s)
	}
	_, err = a.SetFeature(ctx, c.boss, makati, "queue", true)
	noErr(t, err)

	// what the head office locks is what the stores have (LS14)
	bad, err := a.CheckHQPrices(ctx)
	noErr(t, err)
	for _, b := range bad {
		if strings.HasPrefix(b, "LS14") {
			t.Fatalf("LS14: %s", b)
		}
	}
}
