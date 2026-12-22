package app_test

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// TestChainBrandPage is the customer's side of a head office brand
// (docs/CHAIN_DESIGN.md §8.3, §24.13): 一品湘 has outlets at three stores —
// 马卡蒂 (T, 500 m away, does not deliver to the customer), BGC (S, 1 km
// away, delivers) and 宿务 (U, 200 km away). The brand page lists BGC then
// 马卡蒂 and leaves 宿务 out as too far, picking BGC; the mall shows one card,
// BGC's, with one more outlet. The cart at 马卡蒂 goes to BGC line by line —
// the head office good by its copy, a good by its code, a good and its choice
// by their names; a good BGC does not sell and a choice it does not offer are
// dropped — and is priced at BGC as any cart there (checked).
func TestChainBrandPage(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	tID, sID := c.branchID, c.b2
	uID, err := a.CreateBranch(ctx, adminActor(t), c.mid, app.BranchInput{Name: "宿务", Slug: uniq("b")})
	noErr(t, err)
	c.boss = c.login(t, c.ownerName)
	boss := c.scope(t, c.boss)
	// far out at sea, where no other test puts a store
	base := app.LatLng{-35 - float64(seq.Add(1)%50)/10, 160 + float64(time.Now().UnixNano()%100000)/10000}
	at := func(north float64) app.LatLng {
		return app.LatLng{base[0] + north/111320.0, base[1]}
	}
	east := func(p app.LatLng, m float64) app.LatLng {
		return app.LatLng{p[0], p[1] + m/(111320.0*math.Cos(p[0]*math.Pi/180))}
	}
	for _, x := range []struct {
		id    int64
		north float64
	}{{tID, -500}, {sID, 1000}, {uID, 200000}} {
		if x.id != tID {
			_, err := a.SaveSettings(ctx, x.id, app.SettingsInput{Name: uniq("store"), AcceptTimeoutMinutes: 10, PickupEnabled: true,
				DeliveryEnabled: true, OpenTime: "00:00", CloseTime: "00:00"})
			noErr(t, err)
		}
		p := at(x.north)
		_, err := a.DB.Exec(ctx, `UPDATE branches SET mall_listed=true, mall_hidden=false, opened_at=coalesce(opened_at, now()),
			lat=$2, lng=$3 WHERE id=$1`, x.id, p[0], p[1])
		noErr(t, err)
	}
	// BGC delivers within 3 km of the customer
	sq := func(m float64) app.Polygon {
		c := base
		return app.Polygon{east(app.LatLng{c[0] - m/111320.0, c[1]}, -m), east(app.LatLng{c[0] - m/111320.0, c[1]}, m),
			east(app.LatLng{c[0] + m/111320.0, c[1]}, m), east(app.LatLng{c[0] + m/111320.0, c[1]}, -m)}
	}
	_, err = a.SaveZone(ctx, sID, 0, app.ZoneInput{Name: "BGC", Fee: 4900, MinOrder: 30000, Active: true, Polygon: sq(3000)})
	noErr(t, err)

	// the goods: the head office's 小炒黄牛肉; each store's 卤蛋 E1 and chicken (spice: mild, hot); 马卡蒂's 凉茶
	cat, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "招牌"})
	noErr(t, err)
	beef, err := a.HQSaveItem(ctx, boss, c.boss, 0, app.HQItemInput{CategoryID: cat, Code: "B01", Name: "小炒黄牛肉", Price: 38000,
		DeliveryAvailable: true, PickupAvailable: true, Scope: app.HQItemScope{All: true}})
	noErr(t, err)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	good := func(branch int64, code, name string, price int64, groups ...app.OptionGroupInput) int64 {
		t.Helper()
		cid, err := a.SaveCategory(ctx, branch, 0, app.CategoryInput{Name: uniq("本店")})
		noErr(t, err)
		id, err := a.SaveItem(ctx, branch, 0, app.ItemInput{CategoryID: cid, Code: code, Name: name, Price: price, Published: true,
			DeliveryAvailable: true, PickupAvailable: true, Groups: groups})
		noErr(t, err)
		return id
	}
	spice := func(hot int64, more ...string) app.OptionGroupInput {
		g := app.OptionGroupInput{Name: "spice", MinSelect: 1, MaxSelect: 1, Options: []app.OptionInput{{Name: "mild"}, {Name: "hot", PriceDelta: hot}}}
		for _, m := range more {
			g.Options = append(g.Options, app.OptionInput{Name: m, PriceDelta: 2000})
		}
		return g
	}
	tEgg := good(tID, "E1", "卤蛋", 1200)
	tChicken := good(tID, "", "辣子鸡", 16900, spice(1000, "extra hot"))
	tTea := good(tID, "", "凉茶", 4000)
	sEgg := good(sID, "E1", "茶叶蛋", 1500)
	sChicken := good(sID, "", "辣子鸡", 17900, spice(1200))
	// 米饭: at BGC one has to choose how much
	tRice := good(tID, "", "米饭", 200)
	good(sID, "", "米饭", 200, app.OptionGroupInput{Name: "份量", MinSelect: 1, MaxSelect: 1, Options: []app.OptionInput{{Name: "小"}, {Name: "大", PriceDelta: 100}}})

	// 一品湘: 马卡蒂's own brand goes up, BGC and 宿务 open it as themselves
	var mainT int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, tID).Scan(&mainT))
	chainID, err := a.SaveChainBrand(ctx, boss, 0, app.ChainBrandInput{Name: "一品湘", NameEn: "Yi Pin Xiang " + uniq(""), Code: brandCode("Y"),
		FromBrandID: mainT})
	noErr(t, err)
	for _, b := range []int64{sID, uID} {
		_, err := a.OpenChainOutlet(ctx, boss, chainID, app.OutletInput{BranchID: b, How: "main", Name: "一品湘", Delivery: true, DineIn: true})
		noErr(t, err)
	}
	var slug, tSlug, sSlug, uSlug string
	noErr(t, a.DB.QueryRow(ctx, `SELECT slug FROM chain_brands WHERE id=$1`, chainID).Scan(&slug))
	for _, x := range []struct {
		id int64
		s  *string
	}{{tID, &tSlug}, {sID, &sSlug}, {uID, &uSlug}} {
		noErr(t, a.DB.QueryRow(ctx, `SELECT slug FROM branches WHERE id=$1`, x.id).Scan(x.s))
	}

	// the brand page: BGC (delivers, ₱49, from ₱300), then 马卡蒂 (500 m, no delivery); 宿务 too far
	cust := base
	p, err := a.MallBrand(ctx, slug, &cust, "zh")
	noErr(t, err)
	if len(p.Outlets) != 2 || p.Outlets[0].Slug != sSlug || p.Outlets[1].Slug != tSlug || p.Far != 1 || p.Pick != sSlug ||
		p.Outlets[0].Delivery == nil || p.Outlets[0].Delivery.Fee != 4900 || p.Outlets[0].Delivery.MinOrder != 30000 ||
		!p.Outlets[1].NoDelivery || *p.Outlets[1].DistanceM < 490 || *p.Outlets[1].DistanceM > 510 || p.Outlets[0].Store == "" ||
		// no review yet: the platform's default score (docs/RATING_DESIGN.md)
		p.Rating == nil || *p.Rating != 5 || !p.RatingDefault {
		t.Fatalf("the brand page: %+v", p)
	}
	// without a spot: every outlet
	if all, err := a.MallBrand(ctx, slug, nil, "zh"); err != nil || len(all.Outlets) != 3 || all.Far != 0 || all.Pick == "" {
		t.Fatalf("the brand page without a spot: %+v %v", all, err)
	}
	_, err = a.MallBrand(ctx, "no-such-brand-"+uniq(""), nil, "zh")
	wantCode(t, err, "BRAND_UNKNOWN")

	// the mall: one card, BGC's, one more outlet listed
	list, err := a.MallStores(ctx, app.MallQuery{At: &cust})
	noErr(t, err)
	cards := 0
	for _, s := range list.Stores {
		if s.Chain != nil && s.Chain.ID == chainID {
			cards++
			if s.Slug != sSlug || s.Chain.More != 1 || s.Chain.Slug != slug || s.Store == "" {
				t.Fatalf("the brand's card: %+v %+v", s, s.Chain)
			}
		}
	}
	if cards != 1 {
		t.Fatalf("one card for the brand, got %d in %+v", cards, list.Stores)
	}

	// BGC paused: the page picks 马卡蒂, open, for pickup
	_, err = a.DB.Exec(ctx, `UPDATE branches SET paused=true WHERE id=$1`, sID)
	noErr(t, err)
	if p, err := a.MallBrand(ctx, slug, &cust, "zh"); err != nil || p.Pick != tSlug {
		t.Fatalf("BGC paused: %+v %v", p, err)
	}
	_, err = a.DB.Exec(ctx, `UPDATE branches SET paused=false WHERE id=$1`, sID)
	noErr(t, err)

	// the outlet's page knows its brand, and the store it is at
	sf, err := a.StorefrontOf(ctx, tSlug, 0)
	noErr(t, err)
	var tName string
	noErr(t, a.DB.QueryRow(ctx, `SELECT name FROM branches WHERE id=$1`, tID).Scan(&tName))
	if sf.Chain == nil || sf.Chain.Slug != slug || sf.Chain.Outlets != 3 || sf.Chain.Store != tName {
		t.Fatalf("马卡蒂's page: %+v", sf.Chain)
	}

	// the cart from 马卡蒂 to BGC
	hot := func(item int64, name string) int64 {
		t.Helper()
		var id int64
		noErr(t, a.DB.QueryRow(ctx, `SELECT o.id FROM options o JOIN option_groups g ON g.id = o.group_id WHERE g.item_id=$1 AND o.name=$2`,
			item, name).Scan(&id))
		return id
	}
	tBeef, sBeef := hqCopy(t, tID, beef).ID, hqCopy(t, sID, beef).ID
	got, err := a.CarryCart(ctx, slug, app.CarryInput{From: tSlug, To: sSlug, Lines: []app.CarryLine{
		{ItemID: tBeef}, {ItemID: tEgg}, {ItemID: tChicken, OptionIDs: []int64{hot(tChicken, "hot")}},
		{ItemID: tTea}, {ItemID: tChicken, OptionIDs: []int64{hot(tChicken, "extra hot")}}}})
	noErr(t, err)
	want := []app.CarriedLine{{ItemID: sBeef}, {ItemID: sEgg}, {ItemID: sChicken, OptionIDs: []int64{hot(sChicken, "hot")}},
		{Missing: "item"}, {Missing: "option"}}
	if len(got.Lines) != len(want) {
		t.Fatalf("carried: %+v", got.Lines)
	}
	for i, w := range want {
		g := got.Lines[i]
		if g.ItemID != w.ItemID || g.Missing != w.Missing || len(g.OptionIDs) != len(w.OptionIDs) || (len(w.OptionIDs) == 1 && g.OptionIDs[0] != w.OptionIDs[0]) {
			t.Fatalf("line %d: got %+v, want %+v", i, g, w)
		}
	}
	// at BGC: 小炒黄牛肉 380.00 + 茶叶蛋 15.00 + 辣子鸡 hot 179.00 + 12.00 = 586.00, pickup, no tax or fees there
	lines := []app.QuoteLineInput{}
	for _, l := range got.Lines[:3] {
		lines = append(lines, app.QuoteLineInput{ItemID: l.ItemID, Qty: 1, OptionIDs: l.OptionIDs})
	}
	q, err := a.CreateQuote(ctx, sSlug, app.QuoteInput{ServiceType: "pickup", Items: lines}, "+639170000001")
	noErr(t, err)
	placed, err := a.PlaceOrder(ctx, sSlug, "+639170000001", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	checked(t, "换到 BGC 以后下单 586.00", o.ID)
	if o.Totals.Total != 58600 {
		t.Fatalf("at BGC: %d, want 58600", o.Totals.Total)
	}

	// the other way, and what may not be asked
	back, err := a.CarryCart(ctx, slug, app.CarryInput{From: sSlug, To: tSlug, Lines: []app.CarryLine{{ItemID: sEgg}}})
	noErr(t, err)
	if back.Lines[0].ItemID != tEgg {
		t.Fatalf("茶叶蛋 E1 back at 马卡蒂 is 卤蛋 E1: %+v", back.Lines)
	}
	// 米饭 needs a choice at BGC that 马卡蒂's has not: dropped, not sent to be refused at checkout
	rice, err := a.CarryCart(ctx, slug, app.CarryInput{From: tSlug, To: sSlug, Lines: []app.CarryLine{{ItemID: tRice}}})
	noErr(t, err)
	if rice.Lines[0].Missing != "option" || rice.Lines[0].ItemID != 0 {
		t.Fatalf("米饭 without a 份量 at BGC: %+v", rice.Lines)
	}
	_, err = a.CarryCart(ctx, slug, app.CarryInput{From: tSlug, To: tSlug})
	wantCode(t, err, "VALIDATION")
	other := newStore(t, false)
	_, err = a.CarryCart(ctx, slug, app.CarryInput{From: tSlug, To: other.slug})
	wantCode(t, err, "BRAND_UNKNOWN")
	_ = uSlug
}
