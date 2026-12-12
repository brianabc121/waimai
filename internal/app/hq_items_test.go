package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// hqCopy finds a store's copy of a head office good in its back office menu.
func hqCopy(t *testing.T, branchID, hqItemID int64) *app.Item {
	t.Helper()
	m, err := testApp.AdminMenu(context.Background(), branchID)
	noErr(t, err)
	for _, c := range m.Categories {
		for i := range c.Items {
			if it := &c.Items[i]; it.HQ != nil && it.HQ.ItemID == hqItemID {
				return it
			}
		}
	}
	return nil
}

func hqClean(t *testing.T) {
	t.Helper()
	bad, err := testApp.CheckHQPrices(context.Background())
	noErr(t, err)
	if len(bad) > 0 {
		t.Fatalf("LS1: %v", bad)
	}
}

func lineOf(p *app.HQPublishPlan, branchID int64) *app.HQPublishLine {
	for i := range p.Lines {
		if p.Lines[i].BranchID == branchID {
			return &p.Lines[i]
		}
	}
	return nil
}

// TestHQItems is LS-S1 of docs/PRICING_CHECK.md §4 on a real database: a head
// office good handed down to an airport store (+15%, up to ₱5), a Cebu store
// (−5%, up to ₱5) that already sold it as its own, and a store with no plan;
// the store's own price, the head office's change that keeps it (Q9), an
// override, must sell, the scope narrowed, a store opened later, a store in
// another currency, and every step's order still adds up (LS7).
func TestHQItems(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	t3, cebu := c.branchID, c.b2 // the first store is the airport store
	bgc, err := a.CreateBranch(ctx, adminActor(t), c.mid, app.BranchInput{Name: "BGC", Slug: uniq("b")})
	noErr(t, err)
	sg, err := a.CreateBranch(ctx, adminActor(t), c.mid, app.BranchInput{Name: "Singapore", Slug: uniq("b"), Currency: "SGD"})
	noErr(t, err)
	// no tax, service charge or packaging at the airport store: only the chain's rules
	_, err = a.SaveSettings(ctx, t3, app.SettingsInput{Name: "T3", AcceptTimeoutMinutes: 10, PickupEnabled: true, DeliveryEnabled: true,
		OpenTime: "00:00", CloseTime: "00:00"})
	noErr(t, err)

	// the stores' groups and their plans
	airport, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: uniq("机场店"), Branches: []int64{t3}})
	noErr(t, err)
	south, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: uniq("宿务区"), Branches: []int64{cebu}})
	noErr(t, err)
	_, err = a.HQSavePlan(ctx, boss, c.boss, 0, app.HQPlanInput{GroupID: airport, PctBP: 1500, RoundTo: 500})
	noErr(t, err)
	_, err = a.HQSavePlan(ctx, boss, c.boss, 0, app.HQPlanInput{GroupID: south, PctBP: -500, RoundTo: 500})
	noErr(t, err)
	_, err = a.HQSavePlan(ctx, boss, c.boss, 0, app.HQPlanInput{GroupID: south, PctBP: 100})
	wantCode(t, err, "PLAN_TAKEN")

	// Cebu already sells it as its own, code A02
	cebuCat, err := a.SaveCategory(ctx, cebu, 0, app.CategoryInput{Name: "本店"})
	noErr(t, err)
	own, err := a.SaveItem(ctx, cebu, 0, app.ItemInput{CategoryID: cebuCat, Code: "a02", Name: "牛肉", Price: 35000, Published: true, PickupAvailable: true})
	noErr(t, err)

	// the head office's good
	cat, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "招牌"})
	noErr(t, err)
	in := app.HQItemInput{CategoryID: cat, Code: "A02", Name: "小炒黄牛肉", Price: 38000, NeedsPrep: true, DineInAvailable: true,
		DeliveryAvailable: true, PickupAvailable: true, Scope: app.HQItemScope{All: true},
		Groups: []app.OptionGroupInput{{Name: "辣度", MinSelect: 1, MaxSelect: 1, Options: []app.OptionInput{{Name: "微辣"}, {Name: "特辣"}}}}}
	beef, err := a.HQSaveItem(ctx, boss, c.boss, 0, in)
	noErr(t, err)
	if hqCopy(t, t3, beef) != nil {
		t.Fatal("nothing reaches a store before the hand-down")
	}
	// an area manager does not hand goods down
	areaName := uniq("am")
	area, err := a.CreateStaff(ctx, cebu, app.NewUser{Username: areaName, Password: "password1", DisplayName: "Area", Role: "cashier"})
	noErr(t, err)
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: area, Role: app.HQArea, GroupIDs: []int64{south}})
	noErr(t, err)
	_, err = a.HQItems(ctx, c.scope(t, c.login(t, areaName)))
	wantCode(t, err, "FORBIDDEN")

	// the preview, hand-worked: T3 380.00 × 1.15 = 437.00 → 440.00; Cebu 380.00 × 0.95 =
	// 361.00 → 365.00, taking over its own A02 (350.00); BGC 380.00; Singapore another currency
	p, err := a.HQPublishPreview(ctx, boss, app.HQPublishInput{})
	noErr(t, err)
	if l := lineOf(p, t3); l == nil || l.Action != "add" || l.Price != 44000 || l.PlanPrice != 44000 {
		t.Fatalf("T3: %+v", l)
	}
	if l := lineOf(p, cebu); l == nil || l.Action != "link" || l.MenuItemID != own || l.Price != 36500 || *l.OldPrice != 35000 {
		t.Fatalf("Cebu: %+v", l)
	}
	if l := lineOf(p, bgc); l == nil || l.Action != "add" || l.Price != 38000 {
		t.Fatalf("BGC: %+v", l)
	}
	if l := lineOf(p, sg); l == nil || l.Action != "currency" {
		t.Fatalf("Singapore: %+v", l)
	}
	if p.Items != 1 || p.Stores != 3 {
		t.Fatalf("1 good, 3 stores: %+v", p)
	}
	key := uniq("pub")
	done, err := a.HQPublish(ctx, boss, c.boss, key, app.HQPublishInput{})
	noErr(t, err)
	again, err := a.HQPublish(ctx, boss, c.boss, key, app.HQPublishInput{})
	noErr(t, err)
	if done.Lines != 3 || again.ID != done.ID {
		t.Fatalf("hand-down %+v, replayed %+v", done, again)
	}
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	wantCode(t, err, "NOTHING_TO_PUBLISH")
	hqClean(t)
	x := hqCopy(t, t3, beef)
	if x == nil || x.Price != 44000 || x.HQ.Low != 39600 || x.HQ.High != 48400 || !x.Published || x.Code != "A02" {
		t.Fatalf("T3's copy: %+v %+v", x, x.HQ)
	}
	if y := hqCopy(t, cebu, beef); y == nil || y.ID != own || y.Name != "小炒黄牛肉" || y.Price != 36500 {
		t.Fatalf("Cebu's own good taken over: %+v", y)
	}
	if hqCopy(t, sg, beef) != nil {
		t.Fatal("not into another currency")
	}

	// the store changes only its price, on sale and sold out
	_, err = a.SaveItem(ctx, t3, x.ID, app.ItemInput{CategoryID: x.CategoryID, Name: "改名", Price: 1})
	wantCode(t, err, "HQ_ITEM")
	yes := true
	wantCode(t, a.PatchItem(ctx, t3, x.ID, app.ItemPatch{Archived: &yes}, c.staff), "HQ_ITEM")
	noErr(t, a.PatchItem(ctx, t3, x.ID, app.ItemPatch{SoldOut: &yes}, c.staff))
	no := false
	noErr(t, a.PatchItem(ctx, t3, x.ID, app.ItemPatch{SoldOut: &no}, c.staff))
	p490, p470, p320 := int64(49000), int64(47000), int64(32000)
	_, err = a.SetLocalPrice(ctx, t3, x.ID, app.LocalPriceInput{Price: &p490}, c.staff)
	wantCode(t, err, "HQ_PRICE_RANGE") // over 484.00
	_, err = a.SetLocalPrice(ctx, cebu, own, app.LocalPriceInput{Price: &p320}, c.staff)
	wantCode(t, err, "HQ_PRICE_RANGE") // under 328.50
	h, err := a.SetLocalPrice(ctx, t3, x.ID, app.LocalPriceInput{Price: &p470}, c.staff)
	noErr(t, err)
	if *h.LocalPrice != 47000 || h.PlanPrice != 44000 {
		t.Fatalf("T3's own price: %+v", h)
	}
	hqClean(t)
	// the database holds LS1 whatever writes the row
	_, err = a.DB.Exec(ctx, `UPDATE menu_items SET price=1 WHERE id=$1`, x.ID)
	if err == nil {
		t.Fatal("a copy's price off its own or plan price must not be written")
	}

	// T3 sells two at its own price: 2 × 470.00 = 940.00
	q, err := a.CreateQuote(ctx, c.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{
		{ItemID: x.ID, Qty: 2, OptionIDs: []int64{optionOf(groupOf(hqCopy(t, t3, beef), "辣度"), "特辣").ID}}}}, "+639170000001")
	noErr(t, err)
	if q.Totals.Subtotal != 94000 || q.Totals.Total != 94000 {
		t.Fatalf("2 × 470.00 = 940.00: %+v", q.Totals)
	}
	placed, err := a.PlaceOrder(ctx, c.slug, "+639170000001", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	checked(t, "LS-S1 T3 本店价下单", placed.OrderID)

	// a store opened now takes the good at once (scope: every store; no plan: 380.00)
	late, err := a.CreateBranch(ctx, adminActor(t), c.mid, app.BranchInput{Name: "Late", Slug: uniq("b")})
	noErr(t, err)
	if z := hqCopy(t, late, beef); z == nil || z.Price != 38000 {
		t.Fatalf("a new store's copy: %+v", z)
	}
	// the record says which store it was for, and it is nothing to go back on
	if recs, err := a.HQPublishes(ctx, boss, 0); err != nil || recs[0].ForStore != "Late" || recs[0].CanGoBack {
		t.Fatalf("the new store's hand-down: %+v %v", recs, err)
	}

	// the head office's price becomes 400.00: BGC 400.00, Cebu 380.00, T3's plan 460.00 with
	// its range 414.00–506.00, so its own 470.00 stays (Q9)
	in.Price = 40000
	_, err = a.HQSaveItem(ctx, boss, c.boss, beef, in)
	noErr(t, err)
	p, err = a.HQPublishPreview(ctx, boss, app.HQPublishInput{ItemIDs: []int64{beef}})
	noErr(t, err)
	if l := lineOf(p, t3); l == nil || l.Action != "update" || l.LocalNext != "keep" || l.PlanPrice != 46000 || l.Price != 47000 {
		t.Fatalf("T3 keeps its price: %+v", l)
	}
	if l := lineOf(p, cebu); l == nil || l.Price != 38000 {
		t.Fatalf("Cebu 380.00: %+v", l)
	}
	if l := lineOf(p, bgc); l == nil || l.Price != 40000 {
		t.Fatalf("BGC 400.00: %+v", l)
	}
	if p.Kept != 1 || p.Reset != 0 {
		t.Fatalf("kept %d reset %d", p.Kept, p.Reset)
	}
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{ItemIDs: []int64{beef}})
	noErr(t, err)
	hqClean(t)
	if x = hqCopy(t, t3, beef); x.Price != 47000 || x.HQ.PlanPrice != 46000 {
		t.Fatalf("T3 after: %+v %+v", x, x.HQ)
	}
	// LS7: the order placed before replays to the same 940.00
	checked(t, "LS-S1 总部改价下发后旧单不变", placed.OrderID)

	// the boss overrides T3's price this once: back to the plan price 460.00
	p, err = a.HQPublishPreview(ctx, boss, app.HQPublishInput{ItemIDs: []int64{beef}, Overrides: []app.HQOverride{{BranchID: t3, ItemID: beef}}})
	noErr(t, err)
	if l := lineOf(p, t3); l == nil || l.LocalNext != "override" || l.Price != 46000 || len(p.Lines) != 2 || lineOf(p, sg).Action != "currency" {
		t.Fatalf("override: %+v", p.Lines)
	}
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{ItemIDs: []int64{beef}, Overrides: []app.HQOverride{{BranchID: t3, ItemID: beef}}})
	noErr(t, err)
	if x = hqCopy(t, t3, beef); x.Price != 46000 || x.HQ.LocalPrice != nil {
		t.Fatalf("T3 overridden: %+v", x.HQ)
	}

	// locked and must sell: no price of the store's own, never off sale
	_, err = a.SetLocalPrice(ctx, t3, x.ID, app.LocalPriceInput{Price: &p470}, c.staff)
	noErr(t, err)
	in.PriceRule, in.MustSell = "locked", true
	_, err = a.HQSaveItem(ctx, boss, c.boss, beef, in)
	noErr(t, err)
	p, err = a.HQPublishPreview(ctx, boss, app.HQPublishInput{ItemIDs: []int64{beef}})
	noErr(t, err)
	if l := lineOf(p, t3); l == nil || l.LocalNext != "locked" || l.Price != 46000 || p.Reset != 1 {
		t.Fatalf("locked: %+v", l)
	}
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{ItemIDs: []int64{beef}})
	noErr(t, err)
	_, err = a.SetLocalPrice(ctx, t3, x.ID, app.LocalPriceInput{Price: &p470}, c.staff)
	wantCode(t, err, "HQ_PRICE_LOCKED")
	wantCode(t, a.PatchItem(ctx, t3, x.ID, app.ItemPatch{Published: &no}, c.staff), "HQ_MUST_SELL")
	hqClean(t)

	// only the airport stores now: the others take it off sale and keep it for the old orders
	in.Scope = app.HQItemScope{Groups: []int64{airport}}
	_, err = a.HQSaveItem(ctx, boss, c.boss, beef, in)
	noErr(t, err)
	p, err = a.HQPublishPreview(ctx, boss, app.HQPublishInput{ItemIDs: []int64{beef}})
	noErr(t, err)
	if l := lineOf(p, cebu); l == nil || l.Action != "off" {
		t.Fatalf("Cebu off: %+v", p.Lines)
	}
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{ItemIDs: []int64{beef}})
	noErr(t, err)
	if hqCopy(t, cebu, beef) != nil || hqCopy(t, bgc, beef) != nil || hqCopy(t, t3, beef) == nil {
		t.Fatal("only T3 sells it")
	}
	hqClean(t)

	// only the head office's goods: a store adds none of its own
	noErr(t, a.HQSaveItemsSettings(ctx, boss, c.boss, app.HQItemsSettingsInput{LocalItems: false}))
	_, err = a.SaveItem(ctx, t3, 0, app.ItemInput{CategoryID: x.CategoryID, Name: "本地", Price: 100})
	wantCode(t, err, "HQ_LOCAL_OFF")
	noErr(t, a.HQSaveItemsSettings(ctx, boss, c.boss, app.HQItemsSettingsInput{LocalItems: true}))

	// archived at the head office: off at T3 with the next hand-down
	noErr(t, a.HQArchiveItem(ctx, boss, c.boss, beef))
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	if hqCopy(t, t3, beef) != nil {
		t.Fatal("archived: off sale everywhere")
	}
	recs, err := a.HQPublishes(ctx, boss, 0)
	noErr(t, err)
	if len(recs) < 6 {
		t.Fatalf("records: %d", len(recs))
	}
	one, err := a.HQPublishes(ctx, boss, recs[len(recs)-1].ID)
	noErr(t, err)
	if len(one[0].Detail) != 3 {
		t.Fatalf("the first hand-down's lines: %+v", one[0].Detail)
	}
	hqClean(t)
	checked(t, "LS-S1 收尾旧单不变", placed.OrderID)
}
