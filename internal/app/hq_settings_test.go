package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 设置下发 (docs/CHAIN_DESIGN.md §13, §24.20; rule LS14, sample LS-S4 of
// docs/PRICING_CHECK.md): the head office's template, who may write it, the
// preview and the hand-down, a locked setting the store cannot change, a
// suggestion the store changed kept and then overridden, a setting released,
// a store of another currency, a new store given the last hand-down, the
// orders priced by what was handed down and the old ones unchanged, and the
// check catching a locked setting changed behind the head office's back.
func TestHQSettings(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	makati, bgc := c.branchID, c.b2
	boss := c.scope(t, c.boss)
	cebu, err := a.CreateBranch(ctx, adminActor(t), c.mid, app.BranchInput{Name: "Cebu", Slug: uniq("b")})
	noErr(t, err)
	base := app.SettingsInput{Name: "S", AcceptTimeoutMinutes: 10, PickupEnabled: true, DeliveryEnabled: true,
		OpenTime: "00:00", CloseTime: "00:00"}
	for _, id := range []int64{makati, bgc, cebu} {
		in := base
		if id == bgc {
			in.OpenTime, in.CloseTime = "08:00", "20:00"
		}
		_, err := a.SaveSettings(ctx, id, in)
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `UPDATE branches SET country_code='PH', currency='PHP' WHERE id=$1`, id)
		noErr(t, err)
	}
	cat, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "设置"})
	noErr(t, err)
	good, err := a.HQSaveItem(ctx, boss, c.boss, 0, app.HQItemInput{CategoryID: cat, Code: "W01", Name: "三百三套餐", Price: 33000,
		DeliveryAvailable: true, PickupAvailable: true, Scope: app.HQItemScope{All: true}})
	noErr(t, err)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	slug := func(id int64) string {
		var s string
		noErr(t, a.DB.QueryRow(ctx, `SELECT slug FROM branches WHERE id=$1`, id).Scan(&s))
		return s
	}
	order := func(id int64, step string, want app.Totals) *app.Order {
		t.Helper()
		_, phone := customer(t)
		q, err := a.CreateQuote(ctx, slug(id), app.QuoteInput{ServiceType: "pickup",
			Items: []app.QuoteLineInput{{ItemID: hqCopy(t, id, good).ID, Qty: 1}}}, phone)
		noErr(t, err)
		x := q.Totals
		if x.Subtotal != want.Subtotal || x.PackagingFee != want.PackagingFee || x.ServiceCharge != want.ServiceCharge ||
			x.TaxAmount != want.TaxAmount || x.TaxInclusive != want.TaxInclusive || x.Total != want.Total {
			t.Fatalf("%s: %+v, hand-worked %+v", step, x, want)
		}
		p, err := a.PlaceOrder(ctx, slug(id), phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
		noErr(t, err)
		o, err := a.OrderByToken(ctx, p.AccessToken)
		noErr(t, err)
		checked(t, step, o.ID)
		return o
	}
	before := order(makati, "LS-S4 before any hand-down", app.Totals{Subtotal: 33000, Total: 33000})

	// the page before a template: each setting as the stores have it, nothing to hand down
	p, err := a.HQSettingsOf(ctx, boss)
	noErr(t, err)
	if p.Currency != "PHP" || len(slices.DeleteFunc(slices.Clone(p.Rows), func(r app.HQSettingRow) bool { return strings.HasPrefix(r.Key, "f.") })) != 15 || p.Unpublished || !p.CanEdit || len(p.Stores) != 3 || p.Country != "PH" {
		t.Fatalf("the page: %+v", p)
	}
	for _, r := range p.Rows {
		if r.Key == "hours" && (r.Mode != "" || len(r.Stores) != 2 || r.Value.Open != "00:00") {
			t.Fatalf("the hours as the stores have them: %+v", r)
		}
	}
	_, err = a.HQPublishSettings(ctx, boss, c.boss, false)
	wantCode(t, err, "HQ_SETTINGS_EMPTY")

	// who may: finance not at all; an administrator of one store not write; the platform read only
	finance := &app.HQScope{MerchantID: c.mid, Role: app.HQFinance, Perms: []string{app.PermHQFinance}, All: true}
	_, err = a.HQSettingsOf(ctx, finance)
	wantCode(t, err, "FORBIDDEN")
	part := &app.HQScope{MerchantID: c.mid, Role: app.HQAdmin, Perms: []string{app.PermHQSettings}, Branches: []int64{makati}}
	if p, err := a.HQSettingsOf(ctx, part); err != nil || p.CanEdit {
		t.Fatalf("an administrator of one store reads, does not write: %v %+v", err, p)
	}
	wantCode(t, a.HQSaveSettings(ctx, part, c.boss, nil), "FORBIDDEN")
	platform := &app.HQScope{MerchantID: c.mid, Role: app.HQBoss, Perms: app.HQPermCatalog, All: true, ReadOnly: true}
	wantCode(t, a.HQSaveSettings(ctx, platform, c.boss, nil), "READ_ONLY")
	_, err = a.HQPublishSettings(ctx, platform, c.boss, false)
	wantCode(t, err, "READ_ONLY")

	// what is refused
	i := func(v int) *int { return &v }
	m := func(v int64) *int64 { return &v }
	b := func(v bool) *bool { return &v }
	for _, bad := range [][]app.HQSettingInput{
		{{Key: "hours", Mode: "lock", Value: app.SettingValue{Open: "10:00", Close: "22:00"}}},
		{{Key: "tax", Mode: "lock", Value: app.SettingValue{RateBP: i(6000)}}},
		{{Key: "accept", Mode: "suggest", Value: app.SettingValue{Minutes: i(0)}}},
		{{Key: "colour", Mode: "lock"}},
		{{Key: "tax", Mode: "always", Value: app.SettingValue{RateBP: i(1200)}}},
		{{Key: "pay", Mode: "lock", Value: app.SettingValue{Off: []int64{-7, 999999999}}}},
	} {
		wantCode(t, a.HQSaveSettings(ctx, boss, c.boss, bad), "VALIDATION")
	}

	// the template: tax 12% included, packaging 15.00, minimum 200.00 and cash, no card
	// locked; a 5% service charge, cooking in 20 minutes and open all day suggested
	tmpl := []app.HQSettingInput{
		{Key: "tax", Mode: "lock", Value: app.SettingValue{RateBP: i(1200), Inclusive: b(true)}},
		{Key: "service", Mode: "suggest", Value: app.SettingValue{RateBP: i(500)}},
		{Key: "packaging", Mode: "lock", Value: app.SettingValue{Amount: m(1500)}},
		{Key: "min_order", Mode: "lock", Value: app.SettingValue{Amount: m(20000)}},
		{Key: "cook_target", Mode: "suggest", Value: app.SettingValue{Minutes: i(20)}},
		{Key: "hours", Mode: "suggest", Value: app.SettingValue{Open: "00:00", Close: "00:00"}},
		{Key: "pay", Mode: "lock", Value: app.SettingValue{Cash: b(true), Card: b(false)}},
		{Key: "prep", Mode: ""},
	}
	noErr(t, a.HQSaveSettings(ctx, boss, c.boss, tmpl))
	if v := settingsOf(t, makati); v.tax != 0 || v.packaging != 0 {
		t.Fatalf("saving the template changes no store: %+v", v)
	}
	p, err = a.HQSettingsOf(ctx, boss)
	noErr(t, err)
	if !p.Unpublished {
		t.Fatal("a template not handed down yet")
	}

	// the preview: 2 stores, Makati 6 changed (the hours the same), BGC 7 (its hours too)
	plan, err := a.HQSettingsPreview(ctx, boss, false)
	noErr(t, err)
	if plan.Stores != 3 || plan.Changed != 6+7+6 || plan.Kept != 0 || len(plan.Away) != 0 {
		t.Fatalf("the preview: %d stores, %d changed, %d kept, away %+v", plan.Stores, plan.Changed, plan.Kept, plan.Away)
	}
	want := map[string]string{"tax": "set", "service": "set", "packaging": "set", "min_order": "set", "cook_target": "set",
		"hours": "same", "pay": "set"}
	for _, l := range plan.Lines {
		if l.BranchID == makati && want[l.Key] != l.Action {
			t.Fatalf("Makati's %s: %s, want %s", l.Key, l.Action, want[l.Key])
		}
		if l.BranchID == bgc && l.Key == "hours" && (l.Action != "set" || l.Before.Open != "08:00" || l.After.Open != "00:00") {
			t.Fatalf("BGC's hours: %+v", l)
		}
	}
	out, err := a.HQPublishSettings(ctx, boss, c.boss, false)
	noErr(t, err)
	if out.Changed != 19 || out.Stores != 3 {
		t.Fatalf("handed down: %+v", out)
	}
	for _, id := range []int64{makati, bgc, cebu} {
		if v := settingsOf(t, id); v != (storeVals{tax: 1200, incl: true, service: 500, packaging: 1500, minOrder: 20000, cook: 20,
			open: "00:00", pay: `{"off": [], "card": false, "cash": true}`}) {
			t.Fatalf("store %d after the hand-down: %+v", id, v)
		}
	}
	s, err := a.StoreHQSettingsOf(ctx, makati)
	noErr(t, err)
	if len(s.Locks) != 4 || len(s.Suggested) != 3 || *s.Locks["tax"].RateBP != 1200 || *s.Suggested["service"].RateBP != 500 {
		t.Fatalf("what Makati is handed: %+v", s)
	}
	var logged int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE branch_id = ANY($1) AND action='settings.hq_published'`,
		[]int64{makati, bgc, cebu}).Scan(&logged))
	if logged != 3 {
		t.Fatalf("the stores' logs: %d", logged)
	}

	// LS-S4: pickup of the 330.00 good at Makati: service 16.50, packaging 15.00, tax 38.73
	// included, 361.50; the order before the hand-down replays as it was (LS7)
	first := order(makati, "LS-S4 the first hand-down", app.Totals{Subtotal: 33000, PackagingFee: 1500, ServiceCharge: 1650,
		TaxAmount: 3873, TaxInclusive: true, Total: 36150})
	checked(t, "LS-S4 the order before the hand-down, after it", before.ID)

	// the store: a locked setting refused, a suggested one its own
	mine := base
	mine.TaxRateBP, mine.TaxInclusive, mine.ServiceChargeBP, mine.PackagingFee, mine.MinOrderAmount = 1200, true, 500, 1500, 20000
	mine.TaxRateBP = 0
	_, err = a.SaveSettings(ctx, makati, mine)
	wantCode(t, err, "HQ_SETTING")
	mine.TaxRateBP, mine.PackagingFee = 1200, 1000
	_, err = a.SaveSettings(ctx, makati, mine)
	wantCode(t, err, "HQ_SETTING")
	mine.PackagingFee, mine.ServiceChargeBP, mine.CookTargetMinutes = 1500, 800, 25
	_, err = a.SaveSettings(ctx, makati, mine)
	noErr(t, err)
	owner := ownerOf(t, makati)
	wantCode(t, a.SavePaySettings(ctx, makati, app.PaySettingsInput{Cash: true, Card: true}, owner), "HQ_SETTING")
	noErr(t, a.SavePaySettings(ctx, makati, app.PaySettingsInput{Cash: true, Card: false, Reasons: []string{"老顾客"}}, owner))

	// the head office: tax on top now, handed down without overriding: Makati keeps its 8%
	tmpl[0].Value.Inclusive = b(false)
	noErr(t, a.HQSaveSettings(ctx, boss, c.boss, tmpl))
	plan, err = a.HQSettingsPreview(ctx, boss, false)
	noErr(t, err)
	if plan.Changed != 3 || plan.Kept != 2 {
		t.Fatalf("the second preview: %d changed, %d kept (Makati's service and cooking time)", plan.Changed, plan.Kept)
	}
	_, err = a.HQPublishSettings(ctx, boss, c.boss, false)
	noErr(t, err)
	if v := settingsOf(t, makati); v.incl || v.service != 800 || v.cook != 25 {
		t.Fatalf("Makati keeps its own service charge and cooking time: %+v", v)
	}
	order(makati, "LS-S4 the second hand-down, Makati's 8% kept", app.Totals{Subtotal: 33000, PackagingFee: 1500,
		ServiceCharge: 2640, TaxAmount: 4457, Total: 41597})
	// overridden: the 5% again
	plan, err = a.HQSettingsPreview(ctx, boss, true)
	noErr(t, err)
	if plan.Changed != 2 || plan.Kept != 0 {
		t.Fatalf("the preview overriding: %d changed, %d kept", plan.Changed, plan.Kept)
	}
	_, err = a.HQPublishSettings(ctx, boss, c.boss, true)
	noErr(t, err)
	order(makati, "LS-S4 overridden", app.Totals{Subtotal: 33000, PackagingFee: 1500, ServiceCharge: 1650, TaxAmount: 4338,
		Total: 40488})
	checked(t, "LS-S4 the first order, after two more hand-downs", first.ID)

	// the minimum let go, Cebu to another currency: its settings all released
	_, err = a.DB.Exec(ctx, `UPDATE branches SET currency='SGD' WHERE id=$1`, cebu)
	noErr(t, err)
	noErr(t, a.HQSaveSettings(ctx, boss, c.boss, append(tmpl[:3:3], tmpl[4:]...)))
	plan, err = a.HQSettingsPreview(ctx, boss, false)
	noErr(t, err)
	released := map[int64]int{}
	for _, l := range plan.Lines {
		if l.Action == "released" {
			released[l.BranchID]++
		}
	}
	if released[makati] != 1 || released[bgc] != 1 || released[cebu] != 7 || len(plan.Away) != 1 || plan.Away[0].BranchID != cebu {
		t.Fatalf("released %v, away %+v", released, plan.Away)
	}
	_, err = a.HQPublishSettings(ctx, boss, c.boss, false)
	noErr(t, err)
	if s, err := a.StoreHQSettingsOf(ctx, cebu); err != nil || len(s.Locks)+len(s.Suggested) != 0 {
		t.Fatalf("Cebu is handed nothing now: %v %+v", err, s)
	}
	mine.MinOrderAmount, mine.TaxInclusive = 30000, false
	_, err = a.SaveSettings(ctx, makati, mine)
	noErr(t, err)

	// a new store gets the last hand-down
	ortigas, err := a.CreateBranch(ctx, adminActor(t), c.mid, app.BranchInput{Name: "Ortigas", Slug: uniq("b")})
	noErr(t, err)
	if v := settingsOf(t, ortigas); v.tax != 1200 || v.incl || v.packaging != 1500 || v.service != 500 || v.cook != 20 {
		t.Fatalf("the new store: %+v", v)
	}
	p, err = a.HQSettingsOf(ctx, boss)
	noErr(t, err)
	if p.Unpublished || len(p.Publishes) != 5 || p.Publishes[0].ForBranch == nil || *p.Publishes[0].ForBranch != ortigas {
		t.Fatalf("the records: %+v", p.Publishes)
	}
	r, err := a.HQSettingsPublished(ctx, boss, p.Publishes[0].ID)
	noErr(t, err)
	if len(r.Lines) != 6 || r.ForName != "Ortigas" {
		t.Fatalf("the new store's record: %+v", r)
	}

	// LS14 catches a locked setting changed behind the head office's back
	_, err = a.DB.Exec(ctx, `UPDATE branches SET tax_rate_bp=0 WHERE id=$1`, bgc)
	noErr(t, err)
	bad, err := a.CheckHQPrices(ctx)
	noErr(t, err)
	caught := false
	for _, s := range bad {
		caught = caught || strings.HasPrefix(s, "LS14 store "+itoa(bgc)+" ")
	}
	if !caught {
		t.Fatalf("LS14 missed the tax: %v", bad)
	}
	_, err = a.DB.Exec(ctx, `UPDATE branches SET tax_rate_bp=1200 WHERE id=$1`, bgc)
	noErr(t, err)
}

type storeVals struct {
	tax, service int
	incl         bool
	packaging    int64
	minOrder     int64
	cook         int
	open         string
	pay          string
}

func settingsOf(t *testing.T, id int64) storeVals {
	t.Helper()
	var v storeVals
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT tax_rate_bp, tax_inclusive, service_charge_bp, packaging_fee,
		min_order_amount, cook_target_minutes, open_time, pay_settings::text FROM branches WHERE id=$1`, id).
		Scan(&v.tax, &v.incl, &v.service, &v.packaging, &v.minOrder, &v.cook, &v.open, &v.pay))
	return v
}
