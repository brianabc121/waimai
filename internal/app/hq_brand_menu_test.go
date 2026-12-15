package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// TestChainBrandMenu is LS-S1f of docs/PRICING_CHECK.md §4 on a real
// database (rule LS13, docs/CHAIN_DESIGN.md §8.2, §24.12): the head office
// writes 好吃党's menu once — 招牌黄牛肉 at a brand price of 350.00, 米饭 2.00
// (no plan), 柠檬茶 at each store's price — and hands it down to its outlets
// at Makati (no plan) and T3 (+15%, up to ₱5). The brand prices go through
// the plan each store's copy was handed down with; the store's own goods stay
// on the outlet's menu, the head office's rows are locked; a new brand price,
// a new plan handed down good by good, a new outlet, and the menu switched
// off. Every order is checked and replays unchanged (LS7).
func TestChainBrandMenu(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	t3, mk := c.branchID, c.b2
	for _, b := range []int64{t3, mk} {
		_, err := a.SaveSettings(ctx, b, app.SettingsInput{Name: uniq("store"), AcceptTimeoutMinutes: 10, PickupEnabled: true,
			DeliveryEnabled: true, OpenTime: "00:00", CloseTime: "00:00"})
		noErr(t, err)
	}
	airport, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: uniq("机场店"), Branches: []int64{t3}})
	noErr(t, err)
	plan, err := a.HQSavePlan(ctx, boss, c.boss, 0, app.HQPlanInput{GroupID: airport, PctBP: 1500, RoundTo: 500})
	noErr(t, err)
	cat, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "招牌"})
	noErr(t, err)
	good := func(code, name string, price int64, noPlan bool, scope app.HQItemScope) int64 {
		t.Helper()
		id, err := a.HQSaveItem(ctx, boss, c.boss, 0, app.HQItemInput{CategoryID: cat, Code: code, Name: name, Price: price, NoPlan: noPlan,
			DineInAvailable: true, DeliveryAvailable: true, PickupAvailable: true, Scope: scope})
		noErr(t, err)
		return id
	}
	all := app.HQItemScope{All: true}
	beef := good("B01", "小炒黄牛肉", 38000, false, all)
	rice := good("R01", "米饭", 300, true, all)
	tea := good("D01", "柠檬茶", 4200, false, all)
	cola := good("D02", "可乐", 3000, false, all)
	set := good("S01", "机场套餐", 50000, false, app.HQItemScope{Groups: []int64{airport}})
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	// T3 sells 柠檬茶 at its own 52.00: its plan price 42.00 × 1.15 = 48.30 → 50.00, range 45.00–55.00
	p52 := int64(5200)
	_, err = a.SetLocalPrice(ctx, t3, hqCopy(t, t3, tea).ID, app.LocalPriceInput{Price: &p52}, c.staff)
	noErr(t, err)
	if x := hqCopy(t, t3, beef); x.Price != 44000 {
		t.Fatalf("T3 sells 小炒黄牛肉 at 440.00: %d", x.Price)
	}

	// 好吃党, one more brand at each store
	hcd, err := a.SaveChainBrand(ctx, boss, 0, app.ChainBrandInput{Name: "好吃党", Code: brandCode("H"), Color: "#c0392b"})
	noErr(t, err)
	oT3, err := a.OpenChainOutlet(ctx, boss, hcd, app.OutletInput{BranchID: t3, How: "new", Name: "好吃党（T3）", Delivery: true})
	noErr(t, err)
	oMk, err := a.OpenChainOutlet(ctx, boss, hcd, app.OutletInput{BranchID: mk, How: "new", Name: "好吃党（马卡蒂）", Delivery: true})
	noErr(t, err)

	// Makati wrote the outlet's menu itself first: 小炒黄牛肉 at 345.00 (its 380.00 ±10% is
	// 342.00–418.00, LS13) and its own 卤蛋, in 本店
	ownCat, err := a.SaveCategory(ctx, mk, 0, app.CategoryInput{Name: "本店"})
	noErr(t, err)
	egg, err := a.SaveItem(ctx, mk, 0, app.ItemInput{CategoryID: ownCat, Name: "卤蛋", Price: 1500, Published: true,
		DeliveryAvailable: true, PickupAvailable: true})
	noErr(t, err)
	var mkMenu app.BrandMenuInput
	noErr(t, jsonInto(`{"own_menu": true, "categories": [{"key": "a", "name": "本店"}],
		"items": [{"item_id": `+itoa(hqCopy(t, mk, beef).ID)+`, "category_key": "a", "price": 34500, "published": true},
			{"item_id": `+itoa(egg)+`, "category_key": "a", "price": 1200, "published": true}]}`, &mkMenu))
	_, err = a.SaveBrandMenu(ctx, mk, oMk, c.staff, mkMenu)
	noErr(t, err)
	// the head office starts from it: the head office good at its price, the store's own left out
	from, err := a.HQBrandMenuFromOutlet(ctx, boss, hcd, oMk)
	noErr(t, err)
	if len(from.Items) != 1 || from.Items[0].HQItemID != beef || *from.Items[0].Price != 34500 || from.Skipped != 1 || len(from.Categories) != 1 {
		t.Fatalf("Makati's menu as a draft: %+v", from)
	}

	// the head office's menu, saved: nothing reaches the outlets yet
	b350, b200 := int64(35000), int64(200)
	var in app.HQBrandMenuInput
	noErr(t, jsonInto(`{"own_menu": true, "outlet_local": true,
		"categories": [{"key": "a", "name": "招牌"}, {"key": "b", "name": "主食饮品"}],
		"items": [{"hq_item_id": `+itoa(beef)+`, "category_key": "a", "name": "招牌黄牛肉", "price": 35000, "published": true},
			{"hq_item_id": `+itoa(set)+`, "category_key": "a", "published": true},
			{"hq_item_id": `+itoa(rice)+`, "category_key": "b", "price": 200, "published": true},
			{"hq_item_id": `+itoa(tea)+`, "category_key": "b", "published": true}]}`, &in))
	areaName := uniq("am")
	area, err := a.CreateStaff(ctx, mk, app.NewUser{Username: areaName, Password: "password1", DisplayName: "Area", Role: "cashier"})
	noErr(t, err)
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: area, Role: app.HQArea, GroupIDs: []int64{airport}})
	noErr(t, err)
	_, err = a.HQSaveBrandMenu(ctx, c.scope(t, c.login(t, areaName)), hcd, in)
	wantCode(t, err, "FORBIDDEN")
	m, err := a.HQSaveBrandMenu(ctx, boss, hcd, in)
	noErr(t, err)
	if !m.Unpublished || len(m.Items) != 4 || len(m.Categories) != 2 || len(m.Outlets) != 2 || m.PublishedAt != nil {
		t.Fatalf("the draft: %+v", m)
	}
	if bm, err := a.GetBrandMenu(ctx, t3, oT3); err != nil || bm.HQ || bm.OwnMenu {
		t.Fatalf("T3's outlet before the hand-down sells the store's menu: %+v %v", bm, err)
	}

	// the preview, hand-worked: T3 405.00, 500.00 × 1.15 = 575.00, 2.00, its own 52.00; Makati 350.00,
	// 2.00, 42.00 and no 机场套餐 (not one of its goods)
	p, err := a.HQBrandMenuPreview(ctx, boss, hcd)
	noErr(t, err)
	at := func(p *app.BrandMenuPlan, brandID int64) *app.BrandMenuOutletPlan {
		for i := range p.Outlets {
			if p.Outlets[i].BrandID == brandID {
				return &p.Outlets[i]
			}
		}
		t.Fatalf("no outlet %d in %+v", brandID, p)
		return nil
	}
	price := func(op *app.BrandMenuOutletPlan, item string) int64 {
		for _, ch := range op.Changes {
			if ch.Item == item && ch.To != nil {
				return *ch.To
			}
		}
		return -1
	}
	pt, pm := at(p, oT3), at(p, oMk)
	if len(pt.Changes) != 4 || price(pt, "招牌黄牛肉") != 40500 || price(pt, "机场套餐") != 57500 || price(pt, "米饭") != 200 ||
		price(pt, "柠檬茶") != 5200 || len(pt.Missing) != 0 {
		t.Fatalf("T3: %+v", pt)
	}
	if len(pm.Changes) != 3 || price(pm, "招牌黄牛肉") != 35000 || price(pm, "米饭") != 200 || price(pm, "柠檬茶") != 4200 ||
		!slices.Equal(pm.Missing, []string{"机场套餐"}) {
		t.Fatalf("Makati: %+v", pm)
	}
	if !p.Menu || p.Changes != 7 {
		t.Fatalf("the preview: %+v", p)
	}
	key := uniq("bm")
	done, err := a.HQPublishBrandMenu(ctx, boss, key, hcd)
	noErr(t, err)
	again, err := a.HQPublishBrandMenu(ctx, boss, key, hcd)
	noErr(t, err)
	if done.Outlets != 2 || done.Changes != 7 || *again != *done {
		t.Fatalf("handed down %+v, replayed %+v", done, again)
	}
	_, err = a.HQPublishBrandMenu(ctx, boss, uniq("bm"), hcd)
	wantCode(t, err, "NOTHING_TO_PUBLISH")
	hqClean(t)

	// T3's outlet: the head office's rows, locked
	bm, err := a.GetBrandMenu(ctx, t3, oT3)
	noErr(t, err)
	if !bm.HQ || !bm.OwnMenu || !bm.OutletLocal || len(bm.Items) != 4 || len(bm.Categories) != 2 || !bm.Categories[0].HQ ||
		!bm.Items[0].HQ || bm.Items[0].Name != "招牌黄牛肉" || *bm.Items[0].Price != 40500 || *bm.Items[0].HQPrice != b350 ||
		bm.Items[2].Price == nil || *bm.Items[2].Price != b200 || bm.Items[3].Price != nil {
		t.Fatalf("T3's outlet menu: %+v", bm)
	}
	// Makati's: the head office's rows, then its own 卤蛋 in 本店; its own 小炒黄牛肉 row is the head office's now
	bm, err = a.GetBrandMenu(ctx, mk, oMk)
	noErr(t, err)
	if len(bm.Items) != 4 || bm.Items[3].ItemID != egg || bm.Items[3].HQ || *bm.Items[3].Price != 1200 ||
		*bm.Items[0].Price != 35000 || len(bm.Categories) != 3 || bm.Categories[2].Name != "本店" || bm.Categories[2].HQ {
		t.Fatalf("Makati's outlet menu: %+v", bm)
	}

	// T3 好吃党: 2 × 招牌黄牛肉 + 米饭 + 柠檬茶 = 2 × 405.00 + 2.00 + 52.00 = 864.00; the same cart at T3 = 935.00
	order := func(step string, branchID, brandID int64, want int64, lines ...app.StaffLine) *app.Order {
		t.Helper()
		out, err := a.PlaceStaffOrder(ctx, branchID, c.staff, uniq("k"), app.StaffOrderInput{BrandID: brandID,
			Member: app.MemberInput{Phone: "+639171234567", Source: "wechat", Contact: "w1"}, ServiceType: "pickup", Items: lines})
		noErr(t, err)
		checked(t, step, out.Order.ID)
		if out.Order.Totals.Total != want {
			t.Fatalf("%s: total %d, want %d", step, out.Order.Totals.Total, want)
		}
		return out.Order
	}
	cart := func(branchID int64, beefN int) []app.StaffLine {
		return []app.StaffLine{{ItemID: hqCopy(t, branchID, beef).ID, Qty: beefN}, {ItemID: hqCopy(t, branchID, rice).ID, Qty: 1},
			{ItemID: hqCopy(t, branchID, tea).ID, Qty: 1}}
	}
	first := order("T3 好吃党 864.00", t3, oT3, 86400, cart(t3, 2)...)
	var beefLine *app.OrderItem
	for i := range first.Items {
		if first.Items[i].ItemID == hqCopy(t, t3, beef).ID {
			beefLine = &first.Items[i]
		}
	}
	if beefLine == nil || beefLine.Name != "招牌黄牛肉" || beefLine.BaseName != "小炒黄牛肉" || beefLine.UnitPrice != 40500 {
		t.Fatalf("the brand's line: %+v", beefLine)
	}
	order("T3 自己 935.00", t3, 0, 93500, cart(t3, 2)...)
	// Makati 好吃党: 招牌黄牛肉 350.00 + 米饭 2.00 + 柠檬茶 42.00 + its own 卤蛋 12.00 = 406.00
	order("马卡蒂 好吃党 406.00", mk, oMk, 40600, append(cart(mk, 1), app.StaffLine{ItemID: egg, Qty: 1})...)

	// the store keeps its part only: the head office's rows stay whatever it sends, a head office good
	// the menu leaves out is not the store's to add, its own goods are
	var save app.BrandMenuInput
	noErr(t, jsonInto(`{"own_menu": false, "categories": [{"key": "c`+itoa(bm.Categories[0].ID)+`", "name": "改了"}, {"key": "n", "name": "本店"}],
		"items": [{"item_id": `+itoa(hqCopy(t, mk, beef).ID)+`, "category_key": "n", "price": 100, "published": true},
			{"item_id": `+itoa(egg)+`, "category_key": "c`+itoa(bm.Categories[0].ID)+`", "price": 1300, "published": true}]}`, &save))
	bm, err = a.SaveBrandMenu(ctx, mk, oMk, c.staff, save)
	noErr(t, err)
	if !bm.OwnMenu || len(bm.Items) != 4 || *bm.Items[0].Price != 35000 || bm.Items[0].Name != "招牌黄牛肉" || bm.Categories[0].Name != "招牌" ||
		bm.Items[3].ItemID != egg || *bm.Items[3].Price != 1300 || *bm.Items[3].CategoryID != bm.Categories[0].ID {
		t.Fatalf("the store's part saved, the head office's kept: %+v", bm)
	}
	save = app.BrandMenuInput{}
	noErr(t, jsonInto(`{"own_menu": true, "categories": [], "items": [{"item_id": `+itoa(hqCopy(t, mk, cola).ID)+`, "published": true}]}`, &save))
	_, err = a.SaveBrandMenu(ctx, mk, oMk, c.staff, save)
	wantCode(t, err, "HQ_BRAND_MENU")
	hqClean(t)

	// the database holds LS13 whatever writes the row
	_, err = a.DB.Exec(ctx, `UPDATE brand_items SET price = price + 100 WHERE brand_id=$1 AND hq AND hq_price IS NOT NULL`, oT3)
	if err == nil {
		t.Fatal("a brand price off the plan is refused")
	}
	_, err = a.DB.Exec(ctx, `UPDATE brand_items SET hq_price = 1, pct_bp = 0, round_to = 1, price = 1 WHERE brand_id=$1 AND item_id=$2`,
		oT3, hqCopy(t, t3, rice).ID)
	noErr(t, err)
	if bad, err := a.CheckHQPrices(ctx); err != nil || len(bad) != 1 {
		t.Fatalf("a brand price that is not the menu's: %v %v", bad, err)
	}
	_, err = a.DB.Exec(ctx, `UPDATE brand_items SET hq_price = 200, price = 200 WHERE brand_id=$1 AND item_id=$2`, oT3, hqCopy(t, t3, rice).ID)
	noErr(t, err)
	hqClean(t)

	// the brand price 360.00: Makati 360.00, T3 360.00 × 1.15 = 414.00 → 415.00; the first order replays unchanged
	in = app.HQBrandMenuInput{}
	noErr(t, jsonInto(`{"own_menu": true, "outlet_local": true,
		"categories": [{"key": "c`+itoa(m.Categories[0].ID)+`", "name": "招牌"}, {"key": "c`+itoa(m.Categories[1].ID)+`", "name": "主食饮品"}],
		"items": [{"hq_item_id": `+itoa(beef)+`, "category_key": "c`+itoa(m.Categories[0].ID)+`", "name": "招牌黄牛肉", "price": 36000, "published": true},
			{"hq_item_id": `+itoa(set)+`, "category_key": "c`+itoa(m.Categories[0].ID)+`", "published": true},
			{"hq_item_id": `+itoa(rice)+`, "category_key": "c`+itoa(m.Categories[1].ID)+`", "price": 200, "published": true},
			{"hq_item_id": `+itoa(tea)+`, "category_key": "c`+itoa(m.Categories[1].ID)+`", "published": true}]}`, &in))
	m2, err := a.HQSaveBrandMenu(ctx, boss, hcd, in)
	noErr(t, err)
	if m2.Categories[0].ID != m.Categories[0].ID || !m2.Unpublished {
		t.Fatalf("the categories kept: %+v", m2)
	}
	p, err = a.HQBrandMenuPreview(ctx, boss, hcd)
	noErr(t, err)
	if pt, pm := at(p, oT3), at(p, oMk); len(pt.Changes) != 1 || *pt.Changes[0].From != 40500 || *pt.Changes[0].To != 41500 ||
		len(pm.Changes) != 1 || *pm.Changes[0].To != 36000 {
		t.Fatalf("the new brand price: %+v %+v", pt, pm)
	}
	_, err = a.HQPublishBrandMenu(ctx, boss, uniq("bm"), hcd)
	noErr(t, err)
	hqClean(t)
	checked(t, "改品牌价以后第一张单重放", first.ID)

	// the airport plan +20%, only 柠檬茶 handed down: 42.00 × 1.2 = 50.40 → 55.00, the store's own 52.00
	// stays (49.50–60.50); 招牌黄牛肉 stays 415.00, its copy still at +15%
	_, err = a.HQSavePlan(ctx, boss, c.boss, plan, app.HQPlanInput{GroupID: airport, PctBP: 2000, RoundTo: 500})
	noErr(t, err)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{ItemIDs: []int64{tea}})
	noErr(t, err)
	hqClean(t)
	if x := hqCopy(t, t3, tea); x.Price != 5200 || x.HQ.PlanPrice != 5500 {
		t.Fatalf("T3's 柠檬茶: %+v %+v", x, x.HQ)
	}
	brandPrice := func(branchID, brandID, hqItem int64) *int64 {
		t.Helper()
		bm, err := a.GetBrandMenu(ctx, branchID, brandID)
		noErr(t, err)
		id := hqCopy(t, branchID, hqItem).ID
		for _, it := range bm.Items {
			if it.ItemID == id {
				return it.Price
			}
		}
		t.Fatalf("%d not on the menu", hqItem)
		return nil
	}
	if p := brandPrice(t3, oT3, beef); *p != 41500 {
		t.Fatalf("招牌黄牛肉 still 415.00: %d", *p)
	}
	// 小炒黄牛肉 handed down: T3 380.00 × 1.2 = 456.00 → 460.00, the brand 360.00 × 1.2 = 432.00 → 435.00
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{ItemIDs: []int64{beef}})
	noErr(t, err)
	hqClean(t)
	if x := hqCopy(t, t3, beef); x.Price != 46000 {
		t.Fatalf("T3's 小炒黄牛肉 460.00: %d", x.Price)
	}
	if p := brandPrice(t3, oT3, beef); *p != 43500 {
		t.Fatalf("招牌黄牛肉 435.00: %d", *p)
	}
	order("T3 好吃党 487.00", t3, oT3, 48700, app.StaffLine{ItemID: hqCopy(t, t3, beef).ID, Qty: 1},
		app.StaffLine{ItemID: hqCopy(t, t3, tea).ID, Qty: 1})
	checked(t, "改方案以后第一张单重放", first.ID)

	// a store opened later and given the brand: its outlet takes the menu as it was handed down
	u, err := a.CreateBranch(ctx, adminActor(t), c.mid, app.BranchInput{Name: "Ortigas", Slug: uniq("b")})
	noErr(t, err)
	boss = c.scope(t, c.login(t, c.ownerName))
	oU, err := a.OpenChainOutlet(ctx, boss, hcd, app.OutletInput{BranchID: u, How: "main", Name: "好吃党（Ortigas）", Delivery: true, DineIn: true})
	noErr(t, err)
	bm, err = a.GetBrandMenu(ctx, u, oU)
	noErr(t, err)
	if !bm.HQ || len(bm.Items) != 3 || *bm.Items[0].Price != 36000 || *bm.Items[1].Price != 200 || bm.Items[2].Price != nil {
		t.Fatalf("the new outlet's menu: %+v", bm)
	}
	hqClean(t)

	// the outlets may not add their own: Makati's 卤蛋 goes
	in.OutletLocal = false
	_, err = a.HQSaveBrandMenu(ctx, boss, hcd, in)
	noErr(t, err)
	_, err = a.HQPublishBrandMenu(ctx, boss, uniq("bm"), hcd)
	noErr(t, err)
	bm, err = a.GetBrandMenu(ctx, mk, oMk)
	noErr(t, err)
	if bm.OutletLocal || len(bm.Items) != 3 || len(bm.Categories) != 2 {
		t.Fatalf("Makati's own goods gone: %+v", bm)
	}
	save = app.BrandMenuInput{}
	noErr(t, jsonInto(`{"own_menu": true, "categories": [], "items": [{"item_id": `+itoa(egg)+`, "published": true}]}`, &save))
	_, err = a.SaveBrandMenu(ctx, mk, oMk, c.staff, save)
	wantCode(t, err, "HQ_BRAND_MENU")

	// the head office stops writing the menu: the outlets sell their stores' menus again
	in.OwnMenu = false
	_, err = a.HQSaveBrandMenu(ctx, boss, hcd, in)
	noErr(t, err)
	p, err = a.HQBrandMenuPreview(ctx, boss, hcd)
	noErr(t, err)
	if pt := at(p, oT3); !pt.Off || len(pt.Changes) != 4 {
		t.Fatalf("switched off at T3: %+v", pt)
	}
	_, err = a.HQPublishBrandMenu(ctx, boss, uniq("bm"), hcd)
	noErr(t, err)
	bm, err = a.GetBrandMenu(ctx, t3, oT3)
	noErr(t, err)
	if bm.HQ || bm.OwnMenu || len(bm.Items) != 0 {
		t.Fatalf("T3's outlet sells the store's menu: %+v", bm)
	}
	order("关掉以后 T3 好吃党 460.00", t3, oT3, 46000, app.StaffLine{ItemID: hqCopy(t, t3, beef).ID, Qty: 1})
	hqClean(t)
	checked(t, "关掉以后第一张单重放", first.ID)
}
