package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// readHQPictures is readPictures for the head office's goods.
func readHQPictures(t *testing.T, own app.ImportOwner, by *app.User, names ...string) *app.ImageImport {
	t.Helper()
	ctx, a := context.Background(), testApp
	id, err := a.CreateImageImport(ctx, own, app.Actor{Type: "staff", ID: by.ID})
	noErr(t, err)
	for _, n := range names {
		picSeq++
		_, err := a.AddImportImage(ctx, own, id, n, picture(t, picSeq))
		noErr(t, err)
	}
	runReads(t, id)
	m, err := a.GetImageImport(ctx, own, id)
	noErr(t, err)
	return m
}

// optionNamed is a store's option of a good by its name.
func optionNamed(t *testing.T, it *app.Item, name string) int64 {
	t.Helper()
	for _, g := range it.Groups {
		for _, o := range g.Options {
			if o.Name == name {
				return o.ID
			}
		}
	}
	t.Fatalf("no option %q on %s", name, it.Name)
	return 0
}

// TestHQImageImport is LS-S1e of docs/PRICING_CHECK.md §4 on a real
// database: the head office's goods from pictures of a price list (§24.9).
// The rows are compared with the head office's goods (not its first store's),
// a new good is written as the goods page makes one, a matched good takes the
// printed price; nothing reaches a store before the hand-down, after it the
// stores' prices are LS1's (hand-worked, the size's extra not moved by the
// price plan); taking it back keeps the goods handed down and returns the
// price, the next hand-down brings the stores back; a good nobody touched
// goes with its new category; the head office's goods changing in between
// stop the import. The stores' own picture pages never see it. Every order
// is checked (LS7).
func TestHQImageImport(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	t3, second := c.branchID, c.b2
	// no packaging fee or service charge: an order is its goods
	for _, b := range []int64{t3, second} {
		_, err := a.SaveSettings(ctx, b, app.SettingsInput{Name: uniq("店"), AcceptTimeoutMinutes: 10, PickupEnabled: true, DeliveryEnabled: true,
			OpenTime: "00:00", CloseTime: "00:00"})
		noErr(t, err)
	}
	airport, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: uniq("机场店"), Branches: []int64{t3}})
	noErr(t, err)
	south, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: uniq("宿务区"), Branches: []int64{second}})
	noErr(t, err)
	_, err = a.HQSavePlan(ctx, boss, c.boss, 0, app.HQPlanInput{GroupID: airport, PctBP: 1500, RoundTo: 500})
	noErr(t, err)
	_, err = a.HQSavePlan(ctx, boss, c.boss, 0, app.HQPlanInput{GroupID: south, PctBP: -500, RoundTo: 500})
	noErr(t, err)
	// the head office already has 酸梅汤 80.00 (D01), handed down: T3 95.00, Second 80.00
	drinks, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "饮品"})
	noErr(t, err)
	plum, err := a.HQSaveItem(ctx, boss, c.boss, 0, app.HQItemInput{CategoryID: drinks, Code: "D01", Name: "酸梅汤", Price: 8000,
		DineInAvailable: true, DeliveryAvailable: true, PickupAvailable: true, Scope: app.HQItemScope{All: true}})
	noErr(t, err)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	if x := hqCopy(t, t3, plum); x == nil || x.Price != 9500 {
		t.Fatalf("酸梅汤 at T3: %+v", x)
	}

	useReader(t, &fakeReader{pages: map[string]*app.MenuReadResult{
		"hq1.jpg": {Items: []app.ReadItem{
			ri("D01", "饮品", "酸梅汤", "90"), // the head office sells it at 80.00
			noodle,                       // 牛肉面 N1, 小份 180 / 大份 240P
			ri("", "饮品", "柠檬茶", "60"),
			ri("", "C", "tea", "₱74"), // T3's own good, not the head office's: new here
		}},
		"hq2.jpg": {Items: []app.ReadItem{ri("", "早餐", "豆浆", "35"), ri("D01", "饮品", "酸梅汤", "80")}},
	}})
	own, err := a.HQImports(ctx, boss)
	noErr(t, err)
	if own.Branch != t3 || own.HQ != c.mid {
		t.Fatalf("kept with the first store: %+v", own)
	}
	st, err := a.ImageImportStatus(ctx, own)
	noErr(t, err)
	if !st.Enabled || st.Used != 0 {
		t.Fatalf("the first store's allowance: %+v", st)
	}
	m := readHQPictures(t, own, c.boss, "hq1.jpg")
	want := map[string][2]string{"酸梅汤": {"price", "skip"}, "牛肉面": {"new", "create"}, "柠檬茶": {"new", "create"}, "tea": {"new", "create"}}
	for name, w := range want {
		if r := rowByName(t, m, name); r.Status != w[0] || r.Decision != w[1] {
			t.Fatalf("%s: %s / %q, want %v (%+v)", name, r.Status, r.Decision, w, r)
		}
	}
	if r := rowByName(t, m, "酸梅汤"); r.Match == nil || r.Match.ItemID != plum || r.Match.Price != 8000 || !r.Match.Published {
		t.Fatalf("酸梅汤 is the head office's, handed down: %+v", r.Match)
	}
	if r := rowByName(t, m, "牛肉面"); !r.NewCategory {
		t.Fatalf("面 is a new category of the head office: %+v", r)
	}
	if st, _ = a.ImageImportStatus(ctx, app.StoreImports(t3)); st.Used != 1 {
		t.Fatalf("the picture counts against T3's day: %+v", st)
	}

	// the stores' own picture pages never see the head office's import
	_, err = a.GetImageImport(ctx, app.StoreImports(t3), m.ID)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.SaveImportRows(ctx, app.StoreImports(t3), m.ID, app.RowsPatch{})
	wantCode(t, err, "NOT_FOUND")
	_, err = a.ApplyImageImport(ctx, app.StoreImports(t3), m.ID, true, c.staff)
	wantCode(t, err, "NOT_FOUND")
	_, _, err = a.ImportImageContent(ctx, app.StoreImports(t3), m.ID, m.Images[0].ID)
	wantCode(t, err, "NOT_FOUND")
	hist, err := a.ImportHistory(ctx, app.StoreImports(t3))
	noErr(t, err)
	for _, x := range hist {
		if x.ID == m.ID {
			t.Fatal("not in T3's import history")
		}
	}
	if hist, err = a.ImportHistory(ctx, own); err != nil || len(hist) != 1 || hist[0].ID != m.ID || hist[0].Kind != "image" {
		t.Fatalf("the head office's history: %+v %v", hist, err)
	}
	_, _, err = a.ImportImageContent(ctx, own, m.ID, m.Images[0].ID)
	noErr(t, err)
	// an area manager does not change the head office's goods
	areaName := uniq("am")
	area, err := a.CreateStaff(ctx, second, app.NewUser{Username: areaName, Password: "password1", DisplayName: "Area", Role: "cashier"})
	noErr(t, err)
	_, err = a.SaveHQRole(ctx, boss, app.HQRoleInput{UserID: area, Role: app.HQArea, GroupIDs: []int64{south}})
	noErr(t, err)
	_, err = a.HQImports(ctx, c.scope(t, c.login(t, areaName)))
	wantCode(t, err, "FORBIDDEN")

	// the boss: 酸梅汤 takes the printed 90.00, tea is not the head office's
	m, err = a.SaveImportRows(ctx, own, m.ID, app.RowsPatch{Edit: []app.RowEdit{
		{ID: rowByName(t, m, "酸梅汤").ID, Decision: str("update")},
		{ID: rowByName(t, m, "tea").ID, Decision: str("skip")},
	}})
	noErr(t, err)
	if m.Plan != (app.ImportPlan{Create: 2, UpdatePrice: 1, Skip: 1, NewCategories: 1}) {
		t.Fatalf("plan: %+v", m.Plan)
	}
	boss1 := app.Actor{Type: "staff", ID: c.boss.ID}
	m, err = a.ApplyImageImport(ctx, own, m.ID, true, boss1)
	noErr(t, err)
	if m.Status != "applied" || m.CreatedCount != 2 || m.UpdatedCount != 1 || !m.CanUndo {
		t.Fatalf("applied: %+v", m)
	}
	goods, v := hqByName(t, boss)
	noodleHQ, lemon := goods["牛肉面"], goods["柠檬茶"]
	if n := noodleHQ; n.Price != 18000 || n.Code != "N1" || !n.Scope.All || n.PriceRule != "range" || n.RangeBP != 1000 || n.MustSell || n.NoPlan ||
		len(n.Groups) != 1 || n.Groups[0].Name != "份量" || len(n.Groups[0].Options) != 2 || n.Groups[0].Options[1].PriceDelta != 6000 {
		t.Fatalf("牛肉面: %+v", n.HQItemInput)
	}
	if lemon.Price != 6000 || goods["酸梅汤"].Price != 9000 || goods["酸梅汤"].Code != "D01" {
		t.Fatalf("柠檬茶 %d, 酸梅汤 %d", lemon.Price, goods["酸梅汤"].Price)
	}
	if _, ok := goods["tea"]; ok || len(v.Categories) != 2 || v.Pending != 3 {
		t.Fatalf("two goods new, 酸梅汤 changed, all waiting: %+v", v)
	}
	if hqCopy(t, t3, noodleHQ.ID) != nil || hqCopy(t, t3, plum).Price != 9500 {
		t.Fatal("nothing reaches a store before the hand-down")
	}

	// the hand-down, hand-worked: T3 牛肉面 210.00 (大份 +60.00), 柠檬茶 70.00, 酸梅汤 105.00;
	// Second 175.00, 60.00, 90.00
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	hqClean(t)
	prices := map[[2]int64]int64{{t3, noodleHQ.ID}: 21000, {t3, lemon.ID}: 7000, {t3, plum}: 10500,
		{second, noodleHQ.ID}: 17500, {second, lemon.ID}: 6000, {second, plum}: 9000}
	for k, p := range prices {
		if x := hqCopy(t, k[0], k[1]); x == nil || x.Price != p {
			t.Fatalf("store %d good %d: want %d, got %+v", k[0], k[1], p, x)
		}
	}
	noodleT3, lemonT3 := hqCopy(t, t3, noodleHQ.ID), hqCopy(t, t3, lemon.ID)
	q, err := a.CreateQuote(ctx, c.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{
		{ItemID: noodleT3.ID, Qty: 1, OptionIDs: []int64{optionNamed(t, noodleT3, "大份")}}, {ItemID: lemonT3.ID, Qty: 2}}}, "+639170000002")
	noErr(t, err)
	if q.Totals.Total != 41000 {
		t.Fatalf("210.00 + 60.00 + 2 × 70.00 = 410.00: %+v", q.Totals)
	}
	placed, err := a.PlaceOrder(ctx, c.slug, "+639170000002", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Cy"})
	noErr(t, err)
	checked(t, "LS-S1e 识别导入的商品下单", placed.OrderID)
	firstOrder := placed.OrderID

	// taking it back: the two goods are at the stores now and stay, 酸梅汤 is 80.00 again at the head office
	pre, err := a.UndoImagePreview(ctx, own, m.ID)
	noErr(t, err)
	if pre.Removed != 0 || pre.KeptItems != 2 || pre.PricesRestored != 1 || pre.CategoriesRemove != 0 {
		t.Fatalf("undo preview: %+v", pre)
	}
	m, err = a.UndoImageImport(ctx, own, m.ID, boss1)
	noErr(t, err)
	goods, v = hqByName(t, boss)
	if m.Status != "undone" || goods["酸梅汤"].Price != 8000 || goods["牛肉面"].ID != noodleHQ.ID || v.Pending != 1 {
		t.Fatalf("after undo: %+v, 酸梅汤 %d, %d waiting", m.UndoResult, goods["酸梅汤"].Price, v.Pending)
	}
	if hqCopy(t, t3, plum).Price != 10500 {
		t.Fatal("the stores change at the next hand-down")
	}
	// handed down: T3 95.00, Second 80.00 again
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{ItemIDs: []int64{plum}})
	noErr(t, err)
	hqClean(t)
	if hqCopy(t, t3, plum).Price != 9500 || hqCopy(t, second, plum).Price != 8000 {
		t.Fatal("酸梅汤 back to 95.00 and 80.00")
	}
	q, err = a.CreateQuote(ctx, c.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: hqCopy(t, t3, plum).ID, Qty: 1}}},
		"+639170000002")
	noErr(t, err)
	if q.Totals.Total != 9500 {
		t.Fatalf("95.00: %+v", q.Totals)
	}
	placed, err = a.PlaceOrder(ctx, c.slug, "+639170000002", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Cy"})
	noErr(t, err)
	checked(t, "LS-S1e 撤销后再下发下单", placed.OrderID)
	checked(t, "LS-S1e 第一张单重放", firstOrder)

	// a second picture: 豆浆 new in a new category; the head office changes 酸梅汤 to 88.00 before
	// the confirmation, so nothing is written and the row is marked
	m = readHQPictures(t, own, c.boss, "hq2.jpg")
	if r := rowByName(t, m, "酸梅汤"); r.Status != "same" {
		t.Fatalf("酸梅汤 80.00 is the same: %+v", r)
	}
	in := goods["酸梅汤"].HQItemInput
	in.Price, in.PlanPrices = 8800, nil
	_, err = a.HQSaveItem(ctx, boss, c.boss, plum, in)
	noErr(t, err)
	_, err = a.ApplyImageImport(ctx, own, m.ID, false, boss1)
	wantCode(t, err, "CATALOG_CHANGED")
	m, err = a.GetImageImport(ctx, own, m.ID)
	noErr(t, err)
	if r := rowByName(t, m, "酸梅汤"); !r.Changed || r.Status != "price" || r.Decision != "skip" {
		t.Fatalf("酸梅汤 marked: %+v", r)
	}
	m, err = a.ApplyImageImport(ctx, own, m.ID, false, boss1)
	noErr(t, err)
	goods, v = hqByName(t, boss)
	if m.CreatedCount != 1 || goods["豆浆"].Price != 3500 || goods["酸梅汤"].Price != 8800 || len(v.Categories) != 3 {
		t.Fatalf("豆浆 written, 酸梅汤 left at 88.00: %+v", m)
	}
	// taken back before any hand-down: 豆浆 and 早餐 go; 酸梅汤 was not the import's
	pre, err = a.UndoImagePreview(ctx, own, m.ID)
	noErr(t, err)
	if pre.Removed != 1 || pre.KeptItems != 0 || pre.PricesRestored != 0 || pre.CategoriesRemove != 1 {
		t.Fatalf("undo preview: %+v", pre)
	}
	_, err = a.UndoImageImport(ctx, own, m.ID, boss1)
	noErr(t, err)
	goods, v = hqByName(t, boss)
	if _, ok := goods["豆浆"]; ok || goods["酸梅汤"].Price != 8800 || len(v.Categories) != 2 {
		t.Fatalf("after the second undo: %d categories", len(v.Categories))
	}
	checked(t, "LS-S1e 第一张单再重放", firstOrder)
}
