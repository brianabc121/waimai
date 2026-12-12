package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

func hqTplItem(t *testing.T, list []app.OptionTemplate, tpl, name string) int64 {
	t.Helper()
	for _, x := range list {
		if x.Name == tpl {
			for _, i := range x.Items {
				if i.Name == name {
					return i.ID
				}
			}
		}
	}
	t.Fatalf("no choice %s of %s", name, tpl)
	return 0
}

func storeTpl(t *testing.T, branchID int64, name string) *app.OptionTemplate {
	t.Helper()
	l, err := testApp.OptionTemplates(context.Background(), branchID)
	noErr(t, err)
	for i := range l {
		if l[i].Name == name {
			return &l[i]
		}
	}
	return nil
}

func hqOpt(h *app.ItemHQ, name string) *app.ItemHQOption {
	for i := range h.Options {
		if h.Options[i].Name == name {
			return &h.Options[i]
		}
	}
	return nil
}

// TestHQTemplates is LS-S1b of docs/PRICING_CHECK.md §4 on a real database:
// the head office's option templates on its goods (§7.6), handed down to the
// airport store (+15% up to ₱5, which does not touch the choices), a good's own
// price of a choice and a choice left off it, the store's own price of a
// choice within ±10% of the head office's (LS9), the template's price changed
// and handed down with one good only, the other good using it going down too,
// the store's own price out of the new range going back; the store's copy
// locked but for sold out; every order replays to the same (LS7).
func TestHQTemplates(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	t3, cebu := c.branchID, c.b2
	_, err := a.SaveSettings(ctx, t3, app.SettingsInput{Name: "T3", AcceptTimeoutMinutes: 10, PickupEnabled: true, DeliveryEnabled: true,
		OpenTime: "00:00", CloseTime: "00:00"})
	noErr(t, err)
	airport, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: uniq("机场店"), Branches: []int64{t3}})
	noErr(t, err)
	_, err = a.HQSavePlan(ctx, boss, c.boss, 0, app.HQPlanInput{GroupID: airport, PctBP: 1500, RoundTo: 500})
	noErr(t, err)

	// the head office's templates: 杯型 (pick one: 中杯 0.00, 大杯 +5.00), 加料 (珍珠 +10.00,
	// 椰果 +8.00, 芝士奶盖 +15.00), 甜度 (free tags)
	on := true
	size, err := a.HQSaveOptionTemplate(ctx, boss, c.boss, 0, app.OptionTemplateInput{Purpose: "spec", Name: "杯型", Title: "杯型", Priced: true,
		MinSelect: 1, MaxSelect: 1, Items: []app.OptionItemInput{{Name: "中杯", Active: &on}, {Name: "大杯", Price: 500}}})
	noErr(t, err)
	add, err := a.HQSaveOptionTemplate(ctx, boss, c.boss, 0, app.OptionTemplateInput{Purpose: "addon", Name: "加料", Title: "加料", Priced: true,
		Items: []app.OptionItemInput{{Name: "珍珠", Price: 1000}, {Name: "椰果", Price: 800}, {Name: "芝士奶盖", Price: 1500}}})
	noErr(t, err)
	sweet, err := a.HQSaveOptionTemplate(ctx, boss, c.boss, 0, app.OptionTemplateInput{Purpose: "flavor", Name: "甜度", Title: "甜度",
		Items: []app.OptionItemInput{{Name: "少糖"}, {Name: "去冰"}}})
	noErr(t, err)
	_, err = a.HQSaveOptionTemplate(ctx, boss, c.boss, 0, app.OptionTemplateInput{Purpose: "order_note", Name: "整单", Title: "整单",
		Items: []app.OptionItemInput{{Name: "不要餐具"}}})
	wantCode(t, err, "VALIDATION")
	_, err = a.HQSaveOptionTemplate(ctx, boss, c.boss, 0, app.OptionTemplateInput{Purpose: "addon", Name: "加料", Title: "x",
		Items: []app.OptionItemInput{{Name: "x"}}})
	wantCode(t, err, "TEMPLATE_NAME_TAKEN")
	tpls, err := a.HQOptionTemplates(ctx, boss)
	noErr(t, err)
	big, pearl, coco, cheese := hqTplItem(t, tpls, "杯型", "大杯"), hqTplItem(t, tpls, "加料", "珍珠"), hqTplItem(t, tpls, "加料", "椰果"),
		hqTplItem(t, tpls, "加料", "芝士奶盖")

	// 珍珠奶茶 120.00 (±10%) with all three; on it 大杯 is +6.00 and 椰果 is left off.
	// 红茶 80.00 with 加料 only.
	cat, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "奶茶"})
	noErr(t, err)
	p600 := int64(600)
	milk := app.HQItemInput{CategoryID: cat, Name: "珍珠奶茶", Price: 12000, NeedsPrep: true, DineInAvailable: true, DeliveryAvailable: true,
		PickupAvailable: true, Scope: app.HQItemScope{Stores: []int64{t3}}, Templates: []int64{size, add, sweet},
		OptionPrices: []app.OptionOverride{{TemplateItemID: big, Price: &p600}, {TemplateItemID: coco, Hidden: true}}}
	// a good's own change only of a choice of its priced templates
	bad := milk
	bad.OptionPrices = []app.OptionOverride{{TemplateItemID: hqTplItem(t, tpls, "甜度", "少糖"), Hidden: true}}
	_, err = a.HQSaveItem(ctx, boss, c.boss, 0, bad)
	wantCode(t, err, "VALIDATION")
	bad.OptionPrices = []app.OptionOverride{{TemplateItemID: hqTplItem(t, tpls, "杯型", "中杯"), Hidden: true},
		{TemplateItemID: big, Hidden: true}}
	_, err = a.HQSaveItem(ctx, boss, c.boss, 0, bad)
	wantCode(t, err, "TEMPLATE_TOO_FEW")
	milkID, err := a.HQSaveItem(ctx, boss, c.boss, 0, milk)
	noErr(t, err)
	tea := app.HQItemInput{CategoryID: cat, Name: "红茶", Price: 8000, NeedsPrep: true, DineInAvailable: true, DeliveryAvailable: true,
		PickupAvailable: true, Scope: app.HQItemScope{Stores: []int64{t3}}, Templates: []int64{add}}
	teaID, err := a.HQSaveItem(ctx, boss, c.boss, 0, tea)
	noErr(t, err)
	tpls, err = a.HQOptionTemplates(ctx, boss)
	noErr(t, err)
	for _, x := range tpls {
		if x.Name == "加料" && len(x.ItemIDs) != 2 {
			t.Fatalf("加料 on both goods: %+v", x.ItemIDs)
		}
	}

	// the hand-down, hand-worked: 珍珠奶茶 120.00 × 1.15 = 138.00 → 140.00; 红茶 80.00 × 1.15 =
	// 92.00 → 95.00; the choices keep the head office's prices (no plan on choices)
	p, err := a.HQPublishPreview(ctx, boss, app.HQPublishInput{})
	noErr(t, err)
	if l := lineOf(p, t3); l == nil || l.Action != "add" || len(p.Lines) != 2 {
		t.Fatalf("two goods to T3: %+v", p.Lines)
	}
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	hqClean(t)
	m := hqCopy(t, t3, milkID)
	if m == nil || m.Price != 14000 || len(m.HQ.Options) != 4 {
		t.Fatalf("T3's 珍珠奶茶: %+v %+v", m, m.HQ)
	}
	if o := optionOf(groupOf(m, "杯型"), "大杯"); o == nil || o.PriceDelta != 600 {
		t.Fatalf("大杯 +6.00 on 珍珠奶茶: %+v", o)
	}
	if optionOf(groupOf(m, "加料"), "椰果") != nil || optionOf(groupOf(m, "加料"), "珍珠").PriceDelta != 1000 {
		t.Fatalf("椰果 left off, 珍珠 +10.00: %+v", groupOf(m, "加料"))
	}
	if len(m.Notes) == 0 || m.Notes[0].Name != "甜度" {
		t.Fatalf("甜度 as tags: %+v", m.Notes)
	}
	r := hqCopy(t, t3, teaID)
	if r == nil || r.Price != 9500 || optionOf(groupOf(r, "加料"), "椰果").PriceDelta != 800 {
		t.Fatalf("T3's 红茶: %+v", r)
	}
	if hqCopy(t, cebu, milkID) != nil || storeTpl(t, cebu, "加料") != nil {
		t.Fatal("Cebu has neither the goods nor the templates")
	}
	copyAdd := storeTpl(t, t3, "加料")
	if copyAdd == nil || !copyAdd.HQ || len(copyAdd.ItemIDs) != 2 {
		t.Fatalf("T3's copy of 加料: %+v", copyAdd)
	}

	// the store's copy is locked but for sold out; its own goods do not use it
	_, err = a.SaveOptionTemplate(ctx, t3, copyAdd.ID, app.OptionTemplateInput{Name: "改名", Title: "改名", Priced: true,
		Items: []app.OptionItemInput{{ID: copyAdd.Items[0].ID, Name: "珍珠", Price: 1, SoldOut: true}}})
	noErr(t, err)
	if x := storeTpl(t, t3, "加料"); x == nil || x.Title != "加料" || x.Items[0].Price != 1000 || !x.Items[0].SoldOut {
		t.Fatalf("only sold out changes: %+v", x)
	}
	if o := optionOf(groupOf(hqCopy(t, t3, teaID), "加料"), "珍珠"); o == nil || !o.SoldOut {
		t.Fatalf("珍珠 sold out on 红茶: %+v", o)
	}
	wantCode(t, a.DeleteOptionTemplate(ctx, t3, copyAdd.ID), "HQ_TEMPLATE")
	wantCode(t, a.SetOptionTemplateItems(ctx, t3, copyAdd.ID, nil), "HQ_TEMPLATE")
	ownCat, err := a.SaveCategory(ctx, t3, 0, app.CategoryInput{Name: "本店"})
	noErr(t, err)
	ids := []int64{copyAdd.ID}
	_, err = a.SaveItem(ctx, t3, 0, app.ItemInput{CategoryID: ownCat, Name: "本地奶茶", Price: 9000, TemplateIDs: &ids})
	wantCode(t, err, "HQ_TEMPLATE")
	_, err = a.SaveOptionTemplate(ctx, t3, copyAdd.ID, app.OptionTemplateInput{Items: []app.OptionItemInput{{ID: copyAdd.Items[0].ID}}})
	noErr(t, err) // back on sale

	// the store's own price of a choice (±10% of the head office's): 珍珠 10.00 → 9.00–11.00,
	// so 9.50 stands; 芝士奶盖 15.00 → 13.50–16.50, so 17.00 does not and 16.00 does
	pearlT3, cheeseT3 := hqOpt(m.HQ, "珍珠").ChoiceID, hqOpt(m.HQ, "芝士奶盖").ChoiceID
	if o := hqOpt(m.HQ, "芝士奶盖"); o.Low != 1350 || o.High != 1650 || hqOpt(m.HQ, "大杯").HQPrice != 600 {
		t.Fatalf("the ranges: %+v", m.HQ.Options)
	}
	p950, p1600, p1700, p14000 := int64(950), int64(1600), int64(1700), int64(14000)
	_, err = a.SetLocalPrice(ctx, t3, m.ID, app.LocalPriceInput{Price: &p14000, Options: &[]app.LocalOptionPrice{{ChoiceID: cheeseT3, Price: &p1700}}}, c.staff)
	wantCode(t, err, "HQ_PRICE_RANGE")
	h, err := a.SetLocalPrice(ctx, t3, m.ID, app.LocalPriceInput{Price: &p14000, Options: &[]app.LocalOptionPrice{{ChoiceID: pearlT3, Price: &p950},
		{ChoiceID: cheeseT3, Price: &p1600}}}, c.staff)
	noErr(t, err)
	if o := hqOpt(h, "珍珠"); o == nil || *o.Local != 950 || o.HQPrice != 1000 || *hqOpt(h, "芝士奶盖").Local != 1600 {
		t.Fatalf("T3's own 珍珠: %+v", h.Options)
	}
	hqClean(t)
	// the database holds the price of such a choice to its own or the head office's
	_, err = a.DB.Exec(ctx, `UPDATE menu_item_option_overrides SET price=1 WHERE item_id=$1 AND template_item_id=$2`, m.ID, pearlT3)
	if err == nil {
		t.Fatal("a choice's price off its own or the head office's must not be written")
	}

	// T3 sells two 珍珠奶茶 大杯 + 珍珠 + 芝士奶盖: (140.00 + 6.00 + 9.50 + 16.00) × 2 = 343.00,
	// and a 红茶 + 珍珠: 95.00 + 10.00 = 105.00; 448.00 in all
	m = hqCopy(t, t3, milkID)
	r = hqCopy(t, t3, teaID)
	q, err := a.CreateQuote(ctx, c.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{
		{ItemID: m.ID, Qty: 2, OptionIDs: []int64{optionOf(groupOf(m, "杯型"), "大杯").ID, optionOf(groupOf(m, "加料"), "珍珠").ID,
			optionOf(groupOf(m, "加料"), "芝士奶盖").ID}},
		{ItemID: r.ID, Qty: 1, OptionIDs: []int64{optionOf(groupOf(r, "加料"), "珍珠").ID}}}}, "+639170000002")
	noErr(t, err)
	if q.Totals.Subtotal != 44800 || q.Totals.Total != 44800 {
		t.Fatalf("343.00 + 105.00 = 448.00: %+v", q.Totals)
	}
	placed, err := a.PlaceOrder(ctx, c.slug, "+639170000002", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	checked(t, "LS-S1b T3 选项本店价下单", placed.OrderID)

	// the head office makes 珍珠 12.00 and hands down 红茶 only: T3's copy of 加料 changes, so
	// 珍珠奶茶 goes down with it; its own 9.50 is out of 10.80–13.20 and goes back to 12.00,
	// its own 芝士奶盖 16.00 is still within 13.50–16.50 and stays
	tpls, err = a.HQOptionTemplates(ctx, boss)
	noErr(t, err)
	var addIn app.OptionTemplateInput
	for _, x := range tpls {
		if x.ID == add {
			addIn = app.OptionTemplateInput{Name: x.Name, Title: x.Title, Priced: true}
			for _, i := range x.Items {
				price := i.Price
				if i.ID == pearl {
					price = 1200
				}
				addIn.Items = append(addIn.Items, app.OptionItemInput{ID: i.ID, Name: i.Name, Price: price})
			}
		}
	}
	_, err = a.HQSaveOptionTemplate(ctx, boss, c.boss, add, addIn)
	noErr(t, err)
	p, err = a.HQPublishPreview(ctx, boss, app.HQPublishInput{ItemIDs: []int64{teaID}})
	noErr(t, err)
	if len(p.Lines) != 2 || p.Reset != 1 || p.Kept != 1 {
		t.Fatalf("both goods, T3's own 珍珠 goes: %+v", p)
	}
	for _, l := range p.Lines {
		if l.Action != "update" || l.ItemID == milkID && (l.OptReset != 1 || l.OptKept != 1) {
			t.Fatalf("a line: %+v", l)
		}
	}
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{ItemIDs: []int64{teaID}})
	noErr(t, err)
	hqClean(t)
	m = hqCopy(t, t3, milkID)
	if o := hqOpt(m.HQ, "珍珠"); o == nil || o.Local != nil || o.HQPrice != 1200 || optionOf(groupOf(m, "加料"), "珍珠").PriceDelta != 1200 {
		t.Fatalf("珍珠 12.00 on 珍珠奶茶: %+v", m.HQ.Options)
	}
	if o := optionOf(groupOf(m, "杯型"), "大杯"); o.PriceDelta != 600 || optionOf(groupOf(m, "加料"), "芝士奶盖").PriceDelta != 1600 {
		t.Fatalf("大杯 stays +6.00, 芝士奶盖 16.00: %+v", m.Groups)
	}
	checked(t, "LS-S1b 模板改价下发后旧单不变", placed.OrderID)
	// a new order: 140.00 + 6.00 + 12.00 + 16.00 = 174.00
	q, err = a.CreateQuote(ctx, c.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{
		{ItemID: m.ID, Qty: 1, OptionIDs: []int64{optionOf(groupOf(m, "杯型"), "大杯").ID, optionOf(groupOf(m, "加料"), "珍珠").ID,
			optionOf(groupOf(m, "加料"), "芝士奶盖").ID}}}}, "+639170000002")
	noErr(t, err)
	if q.Totals.Subtotal != 17400 {
		t.Fatalf("140.00 + 6.00 + 12.00 + 16.00 = 174.00: %+v", q.Totals)
	}
	placed2, err := a.PlaceOrder(ctx, c.slug, "+639170000002", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	checked(t, "LS-S1b 新价下单", placed2.OrderID)

	// a copy's price changed behind the head office's back is caught (LS9) where it is sold
	// at it: on 红茶 (珍珠奶茶 sells 芝士奶盖 at its own 16.00)
	resync := `UPDATE options o SET price_delta = COALESCE((SELECT v.price FROM menu_item_option_overrides v
		WHERE v.item_id = g.item_id AND v.template_item_id = x.id), x.price)
		FROM option_template_items x, option_groups g WHERE o.template_item_id = x.id AND g.id = o.group_id AND x.template_id=$1 AND x.hq_item_id=$2`
	_, err = a.DB.Exec(ctx, `UPDATE option_template_items SET price=1300 WHERE template_id=$1 AND hq_item_id=$2`, copyAdd.ID, cheese)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, resync, copyAdd.ID, cheese)
	noErr(t, err)
	if bad, err := a.CheckHQPrices(ctx); err != nil || len(bad) != 1 {
		t.Fatalf("LS9 catches 红茶: %v %v", bad, err)
	}
	_, err = a.DB.Exec(ctx, `UPDATE option_template_items SET price=1500 WHERE template_id=$1 AND hq_item_id=$2`, copyAdd.ID, cheese)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, resync, copyAdd.ID, cheese)
	noErr(t, err)
	hqClean(t)

	// locked: no price of the store's own for a choice either
	milk.PriceRule = "locked"
	_, err = a.HQSaveItem(ctx, boss, c.boss, milkID, milk)
	noErr(t, err)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{ItemIDs: []int64{milkID}})
	noErr(t, err)
	// the store's own 芝士奶盖 16.00 goes back to the head office's 15.00
	if m = hqCopy(t, t3, milkID); hqOpt(m.HQ, "芝士奶盖").Local != nil ||
		optionOf(groupOf(m, "加料"), "芝士奶盖").PriceDelta != 1500 {
		t.Fatalf("locked: 芝士奶盖 back to 15.00: %+v", m.HQ.Options)
	}
	hqClean(t)
	p1250 := int64(1250)
	_, err = a.SetLocalPrice(ctx, t3, m.ID, app.LocalPriceInput{Price: &p14000, Options: &[]app.LocalOptionPrice{{ChoiceID: pearlT3, Price: &p1250}}}, c.staff)
	wantCode(t, err, "HQ_PRICE_LOCKED")

	// 甜度 taken out at the head office: 珍珠奶茶 stops using it; T3's copy goes with the hand-down
	noErr(t, a.HQDeleteOptionTemplate(ctx, boss, c.boss, sweet))
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{ItemIDs: []int64{milkID}})
	noErr(t, err)
	if storeTpl(t, t3, "甜度") != nil || len(hqCopy(t, t3, milkID).Notes) != 1 { // the item note only
		t.Fatalf("甜度 gone from T3: %+v", hqCopy(t, t3, milkID).Notes)
	}
	// going back on the locking: 珍珠奶茶 as it was before (±10%, with 甜度), but 甜度 is
	// taken out, so it is left out
	recs, err := a.HQPublishes(ctx, boss, 0)
	noErr(t, err)
	_, err = a.HQRollback(ctx, boss, c.boss, uniq("rb"), recs[1].ID, nil)
	noErr(t, err)
	hqClean(t)
	if m = hqCopy(t, t3, milkID); m.HQ.Rule != "range" || storeTpl(t, t3, "甜度") != nil || len(m.Notes) != 1 {
		t.Fatalf("±10%% again, 甜度 does not come back: %+v %+v", m.HQ, m.Notes)
	}
	checked(t, "LS-S1b 收尾旧单不变", placed.OrderID)
	checked(t, "LS-S1b 收尾新单不变", placed2.OrderID)
}
