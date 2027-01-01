package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// hqLineMoves sums what an order's lines of a good took from stock, by stock
// item: quantity and amount.
func hqLineMoves(t *testing.T, orderID, itemID int64) map[int64][2]int64 {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), `SELECT m.stock_item_id, sum(m.qty), sum(m.amount) FROM stock_moves m
		JOIN order_items oi ON oi.id = m.order_item_id WHERE oi.order_id=$1 AND oi.item_id=$2 AND m.kind='sale' GROUP BY 1`, orderID, itemID)
	noErr(t, err)
	defer rows.Close()
	out := map[int64][2]int64{}
	for rows.Next() {
		var id, q, amt int64
		noErr(t, rows.Scan(&id, &q, &amt))
		out[id] = [2]int64{q, amt}
	}
	return out
}

// hqRecipeQty is how much of a stock item a store's copy takes for a spec
// (named as the head office names it; "" for every spec), -1 for none.
func hqRecipeQty(t *testing.T, itemID, stockID int64, spec string) int64 {
	t.Helper()
	var q int64
	err := testApp.DB.QueryRow(context.Background(), `SELECT r.qty FROM recipe_lines r LEFT JOIN option_template_items x ON x.id = r.spec_id
		WHERE r.item_id=$1 AND r.stock_item_id=$2 AND COALESCE(x.name, '')=$3`, itemID, stockID, spec).Scan(&q)
	if err != nil {
		return -1
	}
	return q
}

func hqStockMode(t *testing.T, itemID int64) (string, int64) {
	t.Helper()
	var mode string
	var sid int64
	err := testApp.DB.QueryRow(context.Background(), `SELECT mode, COALESCE(stock_item_id, 0) FROM menu_item_stock WHERE item_id=$1`, itemID).
		Scan(&mode, &sid)
	if err != nil {
		return "", 0
	}
	return mode, sid
}

// TestHQStock is LS-S1c of docs/PRICING_CHECK.md §4 on a real database: what
// the head office's goods take from stock (用料, §7.7) written at the head
// office, on the good and on its templates' choices, handed down with the
// good and locked at the stores; what a T3 order takes at T3's average costs,
// worked by hand; the store's own 仅剩 N 份 where the head office's recipe is
// not taken (BGC, not managing inventory), the recipe back when it does; a
// good sold by the piece as its own stock item, each store with its own
// quantity; going back to the 用料 before. Stock does not touch an order's
// money (KC7): every order is checked.
func TestHQStock(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	t3, bgc := c.branchID, c.b2
	sys := app.Actor{Type: "system"}
	for _, b := range []int64{t3, bgc} {
		_, err := a.SaveSettings(ctx, b, app.SettingsInput{Name: "T", AcceptTimeoutMinutes: 10, PickupEnabled: true, DeliveryEnabled: true,
			OpenTime: "00:00", CloseTime: "00:00"})
		noErr(t, err)
	}
	var bgcSlug string
	noErr(t, a.DB.QueryRow(ctx, `SELECT slug FROM branches WHERE id=$1`, bgc).Scan(&bgcSlug))
	switchStock(t, t3, true)
	_, err := a.SaveInventorySettings(ctx, t3, app.InventorySettings{}, sys)
	noErr(t, err)

	// the merchant's stock items (one list for the chain)
	ids := map[string]int64{}
	for _, x := range [][3]string{{"tea", "raw", "g"}, {"milk", "raw", "ml"}, {"pearl", "raw", "g"}, {"cupM", "pack", "pc"},
		{"cupL", "pack", "pc"}, {"lid", "pack", "pc"}} {
		ids[x[0]], err = a.SaveStockItem(ctx, t3, 0, app.StockItemInput{Class: x[1], Name: "hq-" + x[0], Unit: x[2]}, sys)
		noErr(t, err)
	}

	// the head office's templates: 杯型 (中杯, 大杯 +5.00) and 加料 (珍珠 +10.00, which adds 40 g of pearls)
	size, err := a.HQSaveOptionTemplate(ctx, boss, c.boss, 0, app.OptionTemplateInput{Purpose: "spec", Name: "杯型", Title: "杯型", Priced: true,
		MinSelect: 1, MaxSelect: 1, Items: []app.OptionItemInput{{Name: "中杯"}, {Name: "大杯", Price: 500}}})
	noErr(t, err)
	add, err := a.HQSaveOptionTemplate(ctx, boss, c.boss, 0, app.OptionTemplateInput{Purpose: "addon", Name: "加料", Title: "加料", Priced: true,
		Items: []app.OptionItemInput{{Name: "珍珠", Price: 1000}}})
	noErr(t, err)
	tpls, err := a.HQOptionTemplates(ctx, boss)
	noErr(t, err)
	mid, big, pearl := hqTplItem(t, tpls, "杯型", "中杯"), hqTplItem(t, tpls, "杯型", "大杯"), hqTplItem(t, tpls, "加料", "珍珠")
	noErr(t, a.HQSaveTemplateStock(ctx, boss, c.boss, add, []app.TemplateStockChoice{
		{ID: pearl, Lines: []app.OptionStockRow{{StockItemID: ids["pearl"], Mode: "add", Qty: 40 * milli}}}}))
	// a store cannot take out a stock item the head office's template takes
	wantCode(t, a.ArchiveStockItem(ctx, t3, ids["pearl"]), "STOCK_ITEM_USED")
	ts, err := a.HQTemplateStock(ctx, boss, add)
	noErr(t, err)
	if len(ts) != 1 || len(ts[0].Lines) != 1 || ts[0].Lines[0].Name != "hq-pearl" || ts[0].Lines[0].Qty != 40*milli {
		t.Fatalf("珍珠 adds 40 g: %+v", ts)
	}
	// a template's rows are stock items of the merchant's that stand for no good
	var limitedStock int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM stock_items WHERE for_item=$1`, c.limited).Scan(&limitedStock))
	err = a.HQSaveTemplateStock(ctx, boss, c.boss, add, []app.TemplateStockChoice{
		{ID: pearl, Lines: []app.OptionStockRow{{StockItemID: limitedStock, Mode: "add", Qty: milli}}}})
	wantCode(t, err, "VALIDATION")

	// 珍珠奶茶 120.00: tea 8 / 10 g, milk 80 / 120 ml, a cup of its size, a lid; its own 珍珠 is 50 g.
	// 红茶 80.00: tea 5 g, a 中杯 cup, a lid; 珍珠 the template's 40 g.
	cat, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "奶茶"})
	noErr(t, err)
	row := func(key string, spec *int64, qty int64) app.RecipeRow {
		return app.RecipeRow{StockItemID: ids[key], SpecID: spec, Qty: qty * milli}
	}
	both := app.HQItemScope{Stores: []int64{t3, bgc}}
	milkTea := app.HQItemInput{CategoryID: cat, Name: "珍珠奶茶", Price: 12000, NeedsPrep: true, DineInAvailable: true, DeliveryAvailable: true,
		PickupAvailable: true, Scope: both, Templates: []int64{size, add},
		Stock: app.HQStock{Mode: "recipe", Lines: []app.RecipeRow{row("tea", &mid, 8), row("tea", &big, 10), row("milk", &mid, 80),
			row("milk", &big, 120), row("cupM", &mid, 1), row("cupL", &big, 1), row("lid", nil, 1)},
			Choices: []app.HQChoiceStock{{ID: pearl, Lines: []app.OptionStockRow{{StockItemID: ids["pearl"], Mode: "add", Qty: 50 * milli}}}}}}
	bad := milkTea
	bad.Stock.Lines = []app.RecipeRow{row("tea", &pearl, 8)} // 珍珠 is no spec
	_, err = a.HQSaveItem(ctx, boss, c.boss, 0, bad)
	wantCode(t, err, "VALIDATION")
	bad.Stock.Lines = []app.RecipeRow{{StockItemID: limitedStock, Qty: milli}} // a store good's own stock item
	_, err = a.HQSaveItem(ctx, boss, c.boss, 0, bad)
	wantCode(t, err, "VALIDATION")
	bad.Stock.Lines = []app.RecipeRow{row("tea", nil, 8), row("tea", nil, 9)}
	_, err = a.HQSaveItem(ctx, boss, c.boss, 0, bad)
	wantCode(t, err, "VALIDATION")
	milkID, err := a.HQSaveItem(ctx, boss, c.boss, 0, milkTea)
	noErr(t, err)
	wantCode(t, a.ArchiveStockItem(ctx, t3, ids["milk"]), "STOCK_ITEM_USED") // nor one a good takes, handed down or not
	blackTea := app.HQItemInput{CategoryID: cat, Name: "红茶", Price: 8000, NeedsPrep: true, DineInAvailable: true, DeliveryAvailable: true,
		PickupAvailable: true, Scope: both, Templates: []int64{add},
		Stock: app.HQStock{Mode: "recipe", Lines: []app.RecipeRow{row("tea", nil, 5), row("cupM", nil, 1), row("lid", nil, 1)}}}
	teaID, err := a.HQSaveItem(ctx, boss, c.boss, 0, blackTea)
	noErr(t, err)
	// 瓶装水 30.00 by the piece, as its own stock item (one for the chain; each store its own quantity)
	water := app.HQItemInput{CategoryID: cat, Name: "瓶装水", Price: 3000, DineInAvailable: true, DeliveryAvailable: true,
		PickupAvailable: true, Scope: both, Stock: app.HQStock{Mode: "count"}}
	waterID, err := a.HQSaveItem(ctx, boss, c.boss, 0, water)
	noErr(t, err)
	var waterStock int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM stock_items WHERE for_hq_item=$1`, waterID).Scan(&waterStock))
	picks, err := a.HQStockPicks(ctx, boss)
	noErr(t, err)
	n := 0
	for _, p := range picks {
		if p.ID == waterStock || p.ID == limitedStock {
			t.Fatalf("a good's own stock item is no pick: %+v", p)
		}
		if ids[strings.TrimPrefix(p.Name, "hq-")] == p.ID {
			n++
		}
	}
	if n != len(ids) {
		t.Fatalf("the merchant's six stock items: %+v", picks)
	}

	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{})
	noErr(t, err)
	hqClean(t)
	m3, mB := hqCopy(t, t3, milkID), hqCopy(t, bgc, milkID)
	r3, w3, wB := hqCopy(t, t3, teaID), hqCopy(t, t3, waterID), hqCopy(t, bgc, waterID)
	if m3 == nil || mB == nil || r3 == nil || w3 == nil || wB == nil {
		t.Fatal("the three goods at both stores")
	}
	for _, it := range []int64{m3.ID, mB.ID, r3.ID} {
		if mode, _ := hqStockMode(t, it); mode != "recipe" {
			t.Fatalf("a recipe at the stores: %d %s", it, mode)
		}
	}
	if hqRecipeQty(t, m3.ID, ids["milk"], "大杯") != 120*milli || hqRecipeQty(t, mB.ID, ids["tea"], "中杯") != 8*milli ||
		hqRecipeQty(t, m3.ID, ids["lid"], "") != milli || hqRecipeQty(t, r3.ID, ids["tea"], "") != 5*milli {
		t.Fatal("the recipe rows, the specs the stores' copies of 杯型")
	}
	for _, it := range []int64{w3.ID, wB.ID} {
		if mode, sid := hqStockMode(t, it); mode != "count" || sid != waterStock {
			t.Fatalf("瓶装水 by the piece as its own: %s %d", mode, sid)
		}
	}
	// T3's copy of 加料: 珍珠 adds 40 g; 珍珠奶茶's own 50 g
	tab, err := a.ItemStockTab(ctx, nil, t3, m3.ID)
	noErr(t, err)
	if tab.HQ != "recipe" || tab.Mode != "recipe" || len(tab.Lines) != 7 {
		t.Fatalf("T3's 用料 tab of 珍珠奶茶: %+v", tab)
	}
	var own bool
	for _, ch := range tab.Choices {
		if ch.Name == "珍珠" && ch.Own && len(ch.Lines) == 1 && ch.Lines[0].Qty == 50*milli {
			own = true
		}
	}
	if !own {
		t.Fatalf("珍珠奶茶's own 珍珠 50 g: %+v", tab.Choices)
	}
	copyAdd := storeTpl(t, t3, "加料")
	cs, err := a.TemplateStock(ctx, t3, copyAdd.ID)
	noErr(t, err)
	if len(cs) != 1 || len(cs[0].Lines) != 1 || cs[0].Lines[0].Qty != 40*milli || cs[0].Lines[0].StockItemID != ids["pearl"] {
		t.Fatalf("T3's 加料 珍珠 adds 40 g: %+v", cs)
	}
	if tab, err := a.ItemStockTab(ctx, nil, t3, w3.ID); err != nil || tab.HQ != "count" {
		t.Fatalf("瓶装水's tab: %+v %v", tab, err)
	}

	// locked at the stores: the recipe, the copy's 用料, the quick 限量 while T3 takes the recipe
	err = a.SaveItemStock(ctx, t3, m3.ID, app.ItemStockInput{Mode: "recipe", Lines: []app.RecipeRow{row("tea", nil, 1)}}, sys)
	wantCode(t, err, "HQ_STOCK")
	err = a.SaveItemStock(ctx, t3, m3.ID, app.ItemStockInput{Mode: ""}, sys)
	wantCode(t, err, "HQ_STOCK")
	wantCode(t, a.SaveTemplateStock(ctx, t3, copyAdd.ID, nil), "HQ_TEMPLATE")
	five := int64(5)
	wantCode(t, a.PatchItem(ctx, t3, m3.ID, app.ItemPatch{LimitSet: true, Limit: &five}, sys), "HQ_STOCK")
	err = a.SaveItemStock(ctx, t3, w3.ID, app.ItemStockInput{Mode: "recipe", Lines: []app.RecipeRow{row("tea", nil, 1)}}, sys)
	wantCode(t, err, "HQ_STOCK")

	// T3 takes in: tea 1,000 g 800.00 (0.80 / g), milk 10,000 ml 950.00 (0.095 / ml), 大杯 cups 100 320.00,
	// 中杯 cups 100 280.00, lids 100 90.00, pearls 1,000 g 120.00 (0.12 / g)
	in := app.ReceiptInput{SupplierName: "t"}
	for _, x := range []struct {
		key      string
		qty, amt int64
	}{{"tea", 1000, 80000}, {"milk", 10000, 95000}, {"cupL", 100, 32000}, {"cupM", 100, 28000}, {"lid", 100, 9000}, {"pearl", 1000, 12000}} {
		amt := x.amt
		in.Lines = append(in.Lines, app.ReceiptLineInput{StockItemID: ids[x.key], UnitQty: x.qty * milli, Amount: &amt})
	}
	_, err = a.PostReceipt(ctx, nil, t3, in, uniq("r"), sys)
	noErr(t, err)
	cleanAt(t, "LS-S1c 进货", t3)
	// what a cup costs: 大杯 8.00 + 11.40 + 3.20 + 0.90 = 23.50; 中杯 6.40 + 7.60 + 2.80 + 0.90 = 17.70
	tab, err = a.ItemStockTab(ctx, nil, t3, m3.ID)
	noErr(t, err)
	bigT3 := optionOf(groupOf(m3, "杯型"), "大杯")
	var bigSpec, midSpec int64
	for _, x := range storeTpl(t, t3, "杯型").Items {
		switch x.Name {
		case "大杯":
			bigSpec = x.ID
		case "中杯":
			midSpec = x.ID
		}
	}
	if tab.Cost[jsonKey(bigSpec)] != 2350 || tab.Cost[jsonKey(midSpec)] != 1770 {
		t.Fatalf("大杯 23.50, 中杯 17.70: %v", tab.Cost)
	}

	// T3 sells a 珍珠奶茶 大杯 + 珍珠 (120.00 + 5.00 + 10.00 = 135.00) and a 红茶 + 珍珠 (80.00 + 10.00 = 90.00): 225.00.
	// 珍珠奶茶: tea 10 g 8.00, milk 120 ml 11.40, 大杯 cup 3.20, lid 0.90, its own 50 g pearls 6.00 = 29.50;
	// 红茶: tea 5 g 4.00, 中杯 cup 2.80, lid 0.90, the template's 40 g pearls 4.80 = 12.50
	q, err := a.CreateQuote(ctx, c.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{
		{ItemID: m3.ID, Qty: 1, OptionIDs: []int64{bigT3.ID, optionOf(groupOf(m3, "加料"), "珍珠").ID}},
		{ItemID: r3.ID, Qty: 1, OptionIDs: []int64{optionOf(groupOf(r3, "加料"), "珍珠").ID}}}}, "+639170000002")
	noErr(t, err)
	if q.Totals.Subtotal != 22500 || q.Totals.Total != 22500 {
		t.Fatalf("135.00 + 90.00 = 225.00: %+v", q.Totals)
	}
	placed, err := a.PlaceOrder(ctx, c.slug, "+639170000002", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	checked(t, "LS-S1c T3 总部配方下单", placed.OrderID)
	got := hqLineMoves(t, placed.OrderID, m3.ID)
	want := map[int64][2]int64{ids["tea"]: {-10 * milli, -800}, ids["milk"]: {-120 * milli, -1140}, ids["cupL"]: {-milli, -320},
		ids["lid"]: {-milli, -90}, ids["pearl"]: {-50 * milli, -600}}
	if len(got) != len(want) {
		t.Fatalf("珍珠奶茶 took %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("珍珠奶茶 took %v of %d, want %v", got[k], k, v)
		}
	}
	got = hqLineMoves(t, placed.OrderID, r3.ID)
	want = map[int64][2]int64{ids["tea"]: {-5 * milli, -400}, ids["cupM"]: {-milli, -280}, ids["lid"]: {-milli, -90},
		ids["pearl"]: {-40 * milli, -480}}
	if len(got) != len(want) {
		t.Fatalf("红茶 took %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("红茶 took %v of %d, want %v", got[k], k, v)
		}
	}
	if q, amt := levelAt(t, t3, ids["tea"]); q != 985*milli || amt != 78800 {
		t.Fatalf("tea 985 g 788.00: %d %d", q, amt)
	}
	cleanAt(t, "LS-S1c T3 卖了", t3)

	// BGC does not manage inventory: it may still sell only so many (its own 仅剩 5 份); the recipe rows stay
	noErr(t, a.PatchItem(ctx, bgc, mB.ID, app.ItemPatch{LimitSet: true, Limit: &five}, sys))
	mode, sid := hqStockMode(t, mB.ID)
	var forItem int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(for_item, 0) FROM stock_items WHERE id=$1`, sid).Scan(&forItem))
	if mode != "count" || forItem != mB.ID || hqRecipeQty(t, mB.ID, ids["milk"], "大杯") != 120*milli {
		t.Fatalf("BGC's own 仅剩 5 份, the recipe kept: %s %d %d", mode, sid, forItem)
	}
	tab, err = a.ItemStockTab(ctx, nil, bgc, mB.ID)
	noErr(t, err)
	if tab.HQ != "recipe" || tab.Mode != "count" || tab.Qty != 5*milli {
		t.Fatalf("BGC's tab: %+v", tab)
	}
	q, err = a.CreateQuote(ctx, bgcSlug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{
		{ItemID: mB.ID, Qty: 1, OptionIDs: []int64{optionOf(groupOf(mB, "杯型"), "中杯").ID}}}}, "+639170000002")
	noErr(t, err)
	if q.Totals.Total != 12000 {
		t.Fatalf("a 中杯 at BGC 120.00: %+v", q.Totals)
	}
	placedB, err := a.PlaceOrder(ctx, bgcSlug, "+639170000002", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Bea"})
	noErr(t, err)
	checked(t, "LS-S1c BGC 本店仅剩 N 份下单", placedB.OrderID)
	if q, _ := levelAt(t, bgc, sid); q != 4*milli {
		t.Fatalf("BGC has 4 left: %d", q)
	}
	err = a.SaveItemStock(ctx, bgc, mB.ID, app.ItemStockInput{Mode: ""}, sys)
	wantCode(t, err, "HQ_STOCK") // the head office's recipe stays

	// 瓶装水: T3 has 20, sells 2; BGC has 5; neither may stop counting it
	twenty := int64(20)
	noErr(t, a.SaveItemStock(ctx, t3, w3.ID, app.ItemStockInput{Mode: "count", Qty: &twenty}, sys))
	noErr(t, a.PatchItem(ctx, bgc, wB.ID, app.ItemPatch{LimitSet: true, Limit: &five}, sys))
	wantCode(t, a.PatchItem(ctx, bgc, wB.ID, app.ItemPatch{LimitSet: true}, sys), "HQ_STOCK")
	err = a.SaveItemStock(ctx, t3, w3.ID, app.ItemStockInput{Mode: ""}, sys)
	wantCode(t, err, "HQ_STOCK")
	placedW := hqOrderQty(t, c.slug, w3.ID, 2, 6000)
	checked(t, "LS-S1c 瓶装水下单", placedW)
	if q3, _ := levelAt(t, t3, waterStock); q3 != 18*milli {
		t.Fatalf("T3 has 18 瓶装水: %d", q3)
	}
	if qB, _ := levelAt(t, bgc, waterStock); qB != 5*milli {
		t.Fatalf("BGC has 5 瓶装水: %d", qB)
	}
	cleanAt(t, "LS-S1c 瓶装水", t3)

	// the head office makes a 大杯 take 130 ml of milk and hands it down: T3 takes the new recipe, BGC
	// keeps its own 仅剩 N 份 with the new rows under it
	milkTea.Stock.Lines[3].Qty = 130 * milli
	_, err = a.HQSaveItem(ctx, boss, c.boss, milkID, milkTea)
	noErr(t, err)
	p, err := a.HQPublishPreview(ctx, boss, app.HQPublishInput{ItemIDs: []int64{milkID}})
	noErr(t, err)
	if len(p.Lines) != 2 {
		t.Fatalf("珍珠奶茶 at both stores: %+v", p.Lines)
	}
	for _, l := range p.Lines {
		if len(l.Changes) != 1 || l.Changes[0].Field != "stock" {
			t.Fatalf("only its 用料 changes: %+v", l.Changes)
		}
	}
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{ItemIDs: []int64{milkID}})
	noErr(t, err)
	hqClean(t)
	if hqRecipeQty(t, m3.ID, ids["milk"], "大杯") != 130*milli || hqRecipeQty(t, mB.ID, ids["milk"], "大杯") != 130*milli {
		t.Fatal("130 ml at both stores")
	}
	if mode, s := hqStockMode(t, mB.ID); mode != "count" || s != sid {
		t.Fatalf("BGC keeps its own 仅剩 N 份: %s %d", mode, s)
	}
	checked(t, "LS-S1c 改配方下发后旧单不变", placed.OrderID)

	// a 珍珠奶茶 大杯 at T3 (125.00): tea 10 g 8.00 (985 g 788.00: 0.80 / g), milk 130 ml 12.35
	// (9,880 ml 938.60: 0.095 / ml), 大杯 cup 3.20, lid 0.90 = 24.45
	q, err = a.CreateQuote(ctx, c.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{
		{ItemID: m3.ID, Qty: 1, OptionIDs: []int64{bigT3.ID}}}}, "+639170000002")
	noErr(t, err)
	if q.Totals.Total != 12500 {
		t.Fatalf("a 大杯 125.00: %+v", q.Totals)
	}
	placed2, err := a.PlaceOrder(ctx, c.slug, "+639170000002", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	checked(t, "LS-S1c 新配方下单", placed2.OrderID)
	got = hqLineMoves(t, placed2.OrderID, m3.ID)
	want = map[int64][2]int64{ids["tea"]: {-10 * milli, -800}, ids["milk"]: {-130 * milli, -1235}, ids["cupL"]: {-milli, -320},
		ids["lid"]: {-milli, -90}}
	if len(got) != len(want) {
		t.Fatalf("the new 大杯 took %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("the new 大杯 took %v of %d, want %v", got[k], k, v)
		}
	}
	cleanAt(t, "LS-S1c 新配方", t3)

	// BGC starts managing inventory: the head office's recipe is taken there again
	switchStock(t, bgc, true)
	_, err = a.SaveInventorySettings(ctx, bgc, app.InventorySettings{}, sys)
	noErr(t, err)
	if mode, _ := hqStockMode(t, mB.ID); mode != "recipe" || hqRecipeQty(t, mB.ID, ids["milk"], "大杯") != 130*milli {
		t.Fatalf("BGC takes the recipe: %s", mode)
	}
	wantCode(t, a.PatchItem(ctx, bgc, mB.ID, app.ItemPatch{LimitSet: true, Limit: &five}, sys), "HQ_STOCK")
	cleanAt(t, "LS-S1c BGC 开库存", bgc)

	// the template's 珍珠 takes 45 g now: the goods using it wait to be handed down (红茶 and 珍珠奶茶)
	noErr(t, a.HQSaveTemplateStock(ctx, boss, c.boss, add, []app.TemplateStockChoice{
		{ID: pearl, Lines: []app.OptionStockRow{{StockItemID: ids["pearl"], Mode: "add", Qty: 45 * milli}}}}))
	p, err = a.HQPublishPreview(ctx, boss, app.HQPublishInput{ItemIDs: []int64{teaID}})
	noErr(t, err)
	if len(p.Lines) != 4 { // both goods at both stores: one copy of 加料 each
		t.Fatalf("红茶 takes 珍珠奶茶 with it: %+v", p.Lines)
	}
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{ItemIDs: []int64{teaID}})
	noErr(t, err)
	cs, err = a.TemplateStock(ctx, bgc, storeTpl(t, bgc, "加料").ID)
	noErr(t, err)
	if len(cs) != 1 || cs[0].Lines[0].Qty != 45*milli {
		t.Fatalf("BGC's 珍珠 45 g: %+v", cs)
	}
	p, err = a.HQPublishPreview(ctx, boss, app.HQPublishInput{})
	noErr(t, err)
	if len(p.Lines) != 0 {
		t.Fatalf("nothing left to hand down: %+v", p.Lines)
	}

	// going back on the 130 ml: 珍珠奶茶 as it was before (120 ml)
	recs, err := a.HQPublishes(ctx, boss, 0)
	noErr(t, err)
	_, err = a.HQRollback(ctx, boss, c.boss, uniq("rb"), recs[1].ID, nil)
	noErr(t, err)
	hqClean(t)
	if hqRecipeQty(t, m3.ID, ids["milk"], "大杯") != 120*milli || hqRecipeQty(t, mB.ID, ids["milk"], "大杯") != 120*milli {
		t.Fatal("120 ml again at both stores")
	}
	// the head office stops counting 瓶装水: the stores' quantities stay, the good is not counted
	water.Stock = app.HQStock{}
	_, err = a.HQSaveItem(ctx, boss, c.boss, waterID, water)
	noErr(t, err)
	_, err = a.HQPublish(ctx, boss, c.boss, uniq("pub"), app.HQPublishInput{ItemIDs: []int64{waterID}})
	noErr(t, err)
	if mode, _ := hqStockMode(t, w3.ID); mode != "" {
		t.Fatalf("瓶装水 not counted: %s", mode)
	}
	if q3, _ := levelAt(t, t3, waterStock); q3 != 18*milli {
		t.Fatalf("T3 still has 18: %d", q3)
	}
	cleanAt(t, "LS-S1c 收尾", t3)
	cleanAt(t, "LS-S1c 收尾", bgc)
	checked(t, "LS-S1c 收尾旧单不变", placed.OrderID)
	checked(t, "LS-S1c 收尾 BGC 单不变", placedB.OrderID)
	checked(t, "LS-S1c 收尾新单不变", placed2.OrderID)
}

// hqOrderQty places so many of a good for pickup and checks the total.
func hqOrderQty(t *testing.T, slug string, itemID int64, n int, want int64) int64 {
	t.Helper()
	ctx := context.Background()
	q, err := testApp.CreateQuote(ctx, slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: itemID, Qty: n}}},
		"+639170000002")
	noErr(t, err)
	if q.Totals.Total != want {
		t.Fatalf("want %d, got %+v", want, q.Totals)
	}
	placed, err := testApp.PlaceOrder(ctx, slug, "+639170000002", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Cy"})
	noErr(t, err)
	return placed.OrderID
}
