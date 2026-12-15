package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, batch 3 (stock quantities and cost): the store's own
// stock (B06, B11-5). The numbers were worked by hand.

// B06-1: a batch made says which semi-finished item: none named made the
// first by name.
func TestMakeBatchSaysWhichOne(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	_, err := a.SaveStockItem(ctx, s.branchID, s.ids["pearl"], app.StockItemInput{Class: "semi", Name: "t-pearl", Unit: "g",
		SemiMode: "stock", BatchQty: 2000 * milli, Parts: []app.StockPart{{StockItemID: s.ids["rawPearl"], Qty: 900 * milli},
			{StockItemID: s.ids["sugar"], Qty: 120 * milli}}}, sys)
	noErr(t, err)
	s.receive(t, "rawPearl", 1000, 12000, "sugar", 1000, 10000)
	_, err = a.MakeBatch(ctx, nil, s.branchID, app.MakeInput{Batches: 1000}, uniq("mk"), sys)
	wantCode(t, err, "VALIDATION")
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stock_moves WHERE branch_id=$1 AND kind IN ('make_in', 'make_out')`, s.branchID).Scan(&n))
	if n != 0 {
		t.Fatalf("a batch of nothing named took %d moves", n)
	}
	wantCode(t, a.MakeEnough(ctx, nil, s.branchID, 0), "NOT_FOUND")
	// named, it is made
	d, err := a.MakeBatch(ctx, nil, s.branchID, app.MakeInput{StockItemID: s.ids["pearl"], Batches: 1000}, uniq("mk"), sys)
	noErr(t, err)
	if d.Status != "posted" {
		t.Fatalf("the batch named: %+v", d)
	}
	if q, v := s.level(t, "pearl"); q != 2000*milli || v != 12000 {
		t.Fatalf("熟珍珠 %d / %d, want 2,000 g / 120.00 (900 g × 0.12 + 120 g × 0.10)", q, v)
	}
	s.clean(t, "a batch")
}

// B06-2: an opening row with a quantity and no price comes in as given: the
// last price paid stays.
//
//	milk 1,000 ml for 95.00 (0.095 / ml); the opening sheet adds 10 盒 of
//	1,000 ml with the price left blank: 11,000 ml worth 95.00, the last
//	price still 95.00 for 1,000 ml
//	12,000 ml used: the 11,000 on the book go at all they are worth, 95.00,
//	the 1,000 beyond the book at the last price, 95.00: 190.00; the book
//	−1,000 ml, −95.00 (docs/PRICING_CHECK.md KC-S33)
func TestOpeningRowWithoutPrice(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	b.receive(t, "milk", 1000, 9500)
	sheet := sheetOf(t, openingHead,
		[]any{"t-milk", "", "", "", "", "", "", 10, "盒", "", "", ""},
		[]any{"t-新货", "原料", "", "g", "", "", "", 500, "", "", "", ""},
	)
	done, err := a.ImportStockOpening(ctx, b.owner, b.branchID, sheet, true, uniq("op"), b.oa)
	noErr(t, err)
	if !done.Done || done.Doc == nil || *done.Doc.Total != 0 {
		t.Fatalf("the sheet taken: %+v", done)
	}
	if q, v := b.level(t, "milk"); q != 11000*milli || v != 9500 {
		t.Fatalf("milk %d / %d, want 11,000 ml / 95.00", q, v)
	}
	var lastAmt, lastQty int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT last_amt, last_qty FROM stock_levels WHERE branch_id=$1 AND stock_item_id=$2`,
		b.branchID, b.ids["milk"]).Scan(&lastAmt, &lastQty))
	if lastAmt != 9500 || lastQty != 1000*milli {
		t.Fatalf("the last price paid for milk: %d for %d, want 95.00 for 1,000 ml", lastAmt, lastQty)
	}
	// the new one was never bought: it has no last price
	noErr(t, a.DB.QueryRow(ctx, `SELECT l.last_amt, l.last_qty FROM stock_levels l JOIN stock_items s ON s.id = l.stock_item_id
		WHERE l.branch_id=$1 AND s.name='t-新货'`, b.branchID).Scan(&lastAmt, &lastQty))
	if lastAmt != 0 || lastQty != 0 {
		t.Fatalf("the new stock item given with no price has a last price: %d for %d", lastAmt, lastQty)
	}
	if cost := b.use(t, "milk", 12000); cost != 19000 {
		t.Fatalf("12,000 ml used cost %d, want 190.00", cost)
	}
	if q, v := b.level(t, "milk"); q != -1000*milli || v != -9500 {
		t.Fatalf("milk %d / %d, want −1,000 ml / −95.00", q, v)
	}
	b.clean(t, "an opening row without a price")
}

// B06-5: how much is used a day counts what was written off and what
// batches made took, not what went to another store.
//
//	stock on for 40 days: over 28 days
//	milk: 560 ml written off                560 ÷ 28 = 20 ml a day
//	生珍珠: 10 batches take 9,000 g       9,000 ÷ 28 = 321.4285… g a day
//	黑糖: 10 batches take 1,200 g         1,200 ÷ 28 = 42.857… g a day
//	tea: 500 g sent to another store       0
func TestDailyUseCountsWasteAndBatches(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	_, err := a.SaveStockItem(ctx, b.branchID, b.ids["pearl"], app.StockItemInput{Class: "semi", Name: "t-pearl", Unit: "g",
		SemiMode: "stock", BatchQty: 2000 * milli, Parts: []app.StockPart{{StockItemID: b.ids["rawPearl"], Qty: 900 * milli},
			{StockItemID: b.ids["sugar"], Qty: 120 * milli}}}, sys)
	noErr(t, err)
	b.receive(t, "milk", 1000, 9500, "rawPearl", 10000, 120000, "sugar", 2000, 20000, "tea", 1000, 80000)
	_, err = a.DB.Exec(ctx, `UPDATE inventory_settings SET enabled_at = now() - interval '40 days' WHERE branch_id=$1`, b.branchID)
	noErr(t, err)
	b.use(t, "milk", 560)
	_, err = a.MakeBatch(ctx, nil, b.branchID, app.MakeInput{StockItemID: b.ids["pearl"], Batches: 10 * 1000}, uniq("mk"), sys)
	noErr(t, err)
	other := b.secondStore(t, "BGC")
	d, err := a.SendTransfer(ctx, nil, b.branchID, app.TransferInput{ToBranch: other,
		Lines: []app.TransferLineInput{{StockItemID: b.ids["tea"], UnitQty: 500 * milli}}}, uniq("tr"), sys)
	noErr(t, err)
	_, err = a.ReceiveTransfer(ctx, nil, other, d.ID, app.TransferReceiveInput{}, sys)
	noErr(t, err)
	if q, _ := b.level(t, "tea"); q != 500*milli {
		t.Fatalf("tea after the transfer: %d", q)
	}
	_, err = a.StockDailyAt(ctx, time.Now())
	noErr(t, err)
	for key, want := range map[string]int64{"milk": 20 * milli, "rawPearl": 321429, "sugar": 42857, "tea": 0} {
		if l := b.stockLevel(t, key); l.DailyUse == nil || *l.DailyUse != want {
			t.Fatalf("%s a day: %v, want %d", key, val(l.DailyUse), want)
		}
	}
	b.clean(t, "the daily use")
}

// B06-6: the platform's list of goods counts what is left to sell as the
// store's pages do: what a transfer on its way holds is not left.
func TestPlatformListLeftLessHeld(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	sid, box, item := s.coconut(t)
	noErr(t, a.SaveItemStock(ctx, s.branchID, item, app.ItemStockInput{Mode: "count", StockItemID: sid}, sys))
	amt := int64(120000)
	_, err := a.PostReceipt(ctx, nil, s.branchID, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{
		{StockItemID: sid, UnitID: &box, UnitQty: 2 * milli, Amount: &amt}}}, uniq("r"), sys)
	noErr(t, err)
	left := func() (*int64, bool) {
		t.Helper()
		l, err := a.SearchItems(ctx, app.ItemFilter{BranchID: s.branchID, Q: "椰子水"})
		noErr(t, err)
		if len(l.Items) != 1 {
			t.Fatalf("the platform's list: %+v", l.Items)
		}
		out, err := a.SearchItems(ctx, app.ItemFilter{BranchID: s.branchID, Q: "椰子水", Status: "sold_out"})
		noErr(t, err)
		return l.Items[0].Left, len(out.Items) == 1
	}
	if l, out := left(); l == nil || *l != 48 || out {
		t.Fatalf("48 瓶 in: left %v, sold out %v", val(l), out)
	}
	other := s.secondStore(t, "BGC")
	_, err = a.SendTransfer(ctx, nil, s.branchID, app.TransferInput{ToBranch: other,
		Lines: []app.TransferLineInput{{StockItemID: sid, UnitQty: 48 * milli}}}, uniq("tr"), sys)
	noErr(t, err)
	if it := findItem(mustStorefront(t, s.slug), item); !it.AutoOut {
		t.Fatalf("all 48 held for the transfer: the store's page still sells it %+v", it)
	}
	if l, out := left(); l == nil || *l != 0 || !out {
		t.Fatalf("all 48 held for the transfer: the platform's list says left %v, sold out %v", val(l), out)
	}
}

// B06-7: a semi-finished item made of others goes two levels deep at most,
// counted from every one made of it too.
func TestSemiDepthCountedFromAbove(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	semi := func(id int64, name string, part int64) (int64, error) {
		return a.SaveStockItem(ctx, s.branchID, id, app.StockItemInput{Class: "semi", Name: name, Unit: "g", BatchQty: 1000 * milli,
			Parts: []app.StockPart{{StockItemID: part, Qty: 800 * milli}}}, sys)
	}
	c, err := semi(0, "zz-C", s.ids["rice"])
	noErr(t, err)
	bb, err := semi(0, "zz-B", s.ids["rice"])
	noErr(t, err)
	_, err = semi(0, "zz-A", bb)
	noErr(t, err)
	// B made of C would make A three deep
	_, err = semi(bb, "zz-B", c)
	wantCode(t, err, "STOCK_SEMI_LOOP")
	var part int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT part_id FROM stock_semi_parts WHERE semi_id=$1`, bb).Scan(&part))
	if part != s.ids["rice"] {
		t.Fatalf("B's parts changed though it was refused")
	}
	// B made of another raw item is as deep as before
	_, err = semi(bb, "zz-B", s.ids["sugar"])
	noErr(t, err)
}

// B06-8: the quick 限量 leaves an item taken by its recipe alone: its
// recipe stays.
func TestQuickLimitKeepsTheRecipe(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	tea := s.milkTea(t, false)
	rows := func() int {
		t.Helper()
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM recipe_lines WHERE item_id=$1`, tea.id).Scan(&n))
		return n
	}
	if rows() != 10 {
		t.Fatalf("鲜奶茶's recipe: %d rows", rows())
	}
	thirty := int64(30)
	wantCode(t, a.PatchItem(ctx, s.branchID, tea.id, app.ItemPatch{LimitSet: true, Limit: &thirty}, s.staff), "STOCK_LIMIT_RECIPE")
	// 不限 on it changes nothing
	noErr(t, a.PatchItem(ctx, s.branchID, tea.id, app.ItemPatch{LimitSet: true}, s.staff))
	cat := ""
	menu, err := a.AdminMenu(ctx, s.branchID)
	noErr(t, err)
	for _, c := range menu.Categories {
		for _, it := range c.Items {
			if it.ID == tea.id {
				cat = c.Name
			}
		}
	}
	m := runImport(t, s.branchID, sheet(t, [][]any{
		{"分类", "菜名", "价格", "限量库存"},
		{cat, "鲜奶茶", 100, 30},
	}))
	if m.Status != "parsed" || m.ErrorRows != 1 || len(m.Rows) != 1 || len(m.Rows[0].Errors) != 1 || m.Rows[0].Errors[0] != "stock_recipe" {
		t.Fatalf("a number in 限量库存 of a recipe item: %s %+v", m.Status, m.Rows)
	}
	// blank or 不限 in the cell: taken as before
	m = runImport(t, s.branchID, sheet(t, [][]any{
		{"分类", "菜名", "价格", "限量库存"},
		{cat, "鲜奶茶", 100, "不限"},
	}))
	if m.ErrorRows != 0 {
		t.Fatalf("不限 on a recipe item: %+v", m.Rows)
	}
	_, err = a.ApplyMenuImport(ctx, s.branchID, m.ID, app.Actor{Type: "staff"})
	noErr(t, err)
	var mode string
	noErr(t, a.DB.QueryRow(ctx, `SELECT mode FROM menu_item_stock WHERE item_id=$1`, tea.id).Scan(&mode))
	if rows() != 10 || mode != "recipe" {
		t.Fatalf("the recipe after all that: %d rows, %s", rows(), mode)
	}
}

// B11-5: the sheet of the goods given out leaves 限量库存 blank: brought
// back as it is, it sets nothing back to the number of that moment.
//
//	tea limited to 20; the sheet given out; 15 sold: 5 left; the sheet
//	brought back: still 5
func TestGoodsSheetBackKeepsWhatIsLeft(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	twenty := int64(20)
	noErr(t, a.PatchItem(ctx, s.branchID, s.tea, app.ItemPatch{LimitSet: true, Limit: &twenty}, s.staff))
	file, err := a.MenuTemplate(ctx, s.branchID, true)
	noErr(t, err)
	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 15}})
	checked(t, "15 of 20", o.ID)
	m := runImport(t, s.branchID, file)
	if m.Status != "parsed" || m.ErrorRows != 0 {
		t.Fatalf("the sheet back: %s %+v", m.Status, m.Rows)
	}
	for _, r := range m.Rows {
		if r.StockSet || r.Stock != nil {
			t.Fatalf("the sheet given out says how many are left: %+v", r)
		}
	}
	_, err = a.ApplyMenuImport(ctx, s.branchID, m.ID, app.Actor{Type: "staff"})
	noErr(t, err)
	if l := adminLeft(t, s.branchID, s.tea); l == nil || *l != 5 {
		t.Fatalf("left after the sheet came back: %v, want 5", val(l))
	}
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stock_moves m JOIN stock_items i ON i.id = m.stock_item_id
		WHERE i.for_item=$1 AND m.kind='adjust'`, s.tea).Scan(&n))
	if n != 1 {
		t.Fatalf("the sheet back wrote an adjustment: %d, want only the limit's own", n)
	}
	s.clean(t, "the sheet back")
}

// B06-11: of two stock items of one name an opening row goes to the one
// that stands for no good, whichever was saved last; a row with a code
// goes to the stock item of that code.
func TestOpeningRowOfANameTwice(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	sid, _, item := s.coconut(t)
	// the good 椰子水 counts its own: a second stock item of the name
	noErr(t, a.SaveItemStock(ctx, s.branchID, item, app.ItemStockInput{Mode: "count"}, sys))
	own, _ := ownOf(t, item)
	if own == 0 || own == sid {
		t.Fatalf("the good's own stock item: %d", own)
	}
	row := sheetOf(t, openingHead, []any{"椰子水", "", "", "", "", "", "", 10, "", 20, "", ""})
	for _, last := range []int64{sid, own} {
		// saved last, it is read last
		_, err := a.DB.Exec(ctx, `UPDATE stock_items SET updated_at = now() WHERE id=$1`, last)
		noErr(t, err)
		read, err := a.ImportStockOpening(ctx, nil, s.branchID, row, false, "", sys)
		noErr(t, err)
		if got := openingResults(read); got[0] != "exists" {
			t.Fatalf("with %d saved last the row is %v", last, got)
		}
	}
	done, err := a.ImportStockOpening(ctx, nil, s.branchID, row, true, uniq("op"), sys)
	noErr(t, err)
	if !done.Done {
		t.Fatalf("the row taken: %+v", done)
	}
	if q, v := levelAt(t, s.branchID, sid); q != 10*milli || v != 20000 {
		t.Fatalf("the stock item 椰子水: %d / %d, want 10 瓶 / 200.00", q, v)
	}
	if q, _ := levelAt(t, s.branchID, own); q != 0 {
		t.Fatalf("the good's own count took the row: %d", q)
	}

	// two of one name, each with its code: the row's code says which
	code1, code2 := "DUP1", "DUP2"
	first, err := a.SaveStockItem(ctx, s.branchID, 0, app.StockItemInput{Class: "raw", Name: "t-同名", Unit: "g", Code: &code1}, sys)
	noErr(t, err)
	second, err := a.SaveStockItem(ctx, s.branchID, 0, app.StockItemInput{Class: "raw", Name: "t-同名", Unit: "g", Code: &code2}, sys)
	noErr(t, err)
	head := append([]any{"编号 Code"}, openingHead...)
	coded := sheetOf(t, head, []any{"DUP2", "t-同名", "", "", "", "", "", "", 300, "", 0.1, "", ""})
	done, err = a.ImportStockOpening(ctx, nil, s.branchID, coded, true, uniq("op"), sys)
	noErr(t, err)
	if !done.Done {
		t.Fatalf("the coded row: %v", openingResults(done))
	}
	if q, v := levelAt(t, s.branchID, second); q != 300*milli || v != 3000 {
		t.Fatalf("the stock item of the code: %d / %d, want 300 g / 30.00", q, v)
	}
	if q, _ := levelAt(t, s.branchID, first); q != 0 {
		t.Fatalf("the other one of the name took the coded row: %d", q)
	}
	s.clean(t, "opening rows of a name twice")
}

// B06-13: a good sold by the piece takes what its choices add, as the page
// says a choice has run out by it; a store with no recipe item too.
//
//	椰子水 48 瓶 for 1,200.00 (25.00 each); 生珍珠 1,000 g for 120.00,
//	黑糖 1,000 g for 100.00; 加珍珠 adds 40 g of 熟珍珠, made as it is used:
//	18 g of 生珍珠 and 2.4 g of 黑糖 (900 g + 120 g a 2,000 g batch)
//	10 × 椰子水 · 加珍珠: 椰子水 −10 瓶 250.00; 生珍珠 −180 g 21.60;
//	黑糖 −24 g 2.40; rejected: all back (docs/PRICING_CHECK.md KC-S34)
func TestPieceGoodTakesItsChoices(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	sid, box, _ := s.coconut(t)
	top, err := a.SaveOptionTemplate(ctx, s.branchID, 0, app.OptionTemplateInput{Purpose: app.PurposeAddon, Name: "加料", Title: "加料",
		Priced: true, AllowQty: true, Items: []app.OptionItemInput{{Name: "加珍珠", Price: 1500}}})
	noErr(t, err)
	tops := tplItems(t, s.branchID, top)
	noErr(t, a.SaveTemplateStock(ctx, s.branchID, top, []app.TemplateStockChoice{
		{ID: tops["加珍珠"], Lines: []app.OptionStockRow{{StockItemID: s.ids["pearl"], Mode: "add", Qty: 40 * milli}}}}))
	cat := findItem(mustStorefront(t, s.slug), s.water).CategoryID
	order := []int64{top}
	item, err := a.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: cat, Name: "椰子水加料", Price: 4500, Published: true,
		PickupAvailable: true, DeliveryAvailable: true, TemplateIDs: &order})
	noErr(t, err)
	noErr(t, a.SaveItemStock(ctx, s.branchID, item, app.ItemStockInput{Mode: "count", StockItemID: sid}, sys))
	var recipes int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM menu_item_stock m JOIN menu_items i ON i.id = m.item_id
		WHERE i.branch_id=$1 AND m.mode='recipe'`, s.branchID).Scan(&recipes))
	if recipes != 0 {
		t.Fatalf("the store has %d recipe items: the test is of a store with none", recipes)
	}
	amt := int64(120000)
	_, err = a.PostReceipt(ctx, nil, s.branchID, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{
		{StockItemID: sid, UnitID: &box, UnitQty: 2 * milli, Amount: &amt}}}, uniq("r"), sys)
	noErr(t, err)
	var pearl int64
	option := func() *app.Option {
		t.Helper()
		for _, g := range findItem(mustStorefront(t, s.slug), item).Groups {
			for i := range g.Options {
				if g.Options[i].Name == "加珍珠" {
					pearl = g.Options[i].ID
					return &g.Options[i]
				}
			}
		}
		t.Fatalf("no 加珍珠 on the page")
		return nil
	}
	// no pearls yet: the choice has run out (生珍珠 stops selling at 0)
	s.setStop(t, "rawPearl", "raw", "g", true)
	if o := option(); !o.AutoOut {
		t.Fatalf("no 生珍珠: 加珍珠 still offered %+v", o)
	}
	s.receive(t, "rawPearl", 1000, 12000, "sugar", 1000, 10000)
	if o := option(); o.AutoOut {
		t.Fatalf("生珍珠 in: 加珍珠 still out %+v", o)
	}
	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: item, Qty: 10, OptionIDs: []int64{pearl}}})
	checked(t, "ten with pearls", o.ID)
	// the money is what it is with the stock off (KC7): 10 × (45.00 + 15.00)
	// = 600.00, 5% service 30.00, packaging 10.00, 12% tax on 640.00 = 76.80
	if o.Totals.Subtotal != 60000 || o.Totals.Total != 71680 {
		t.Fatalf("KC-S34 the order: %+v", o.Totals)
	}
	want := func(step, key string, qty, amount int64) {
		t.Helper()
		if q, v := s.level(t, key); q != qty || v != amount {
			t.Fatalf("%s: %s %d / %d, want %d / %d", step, key, q, v, qty, amount)
		}
	}
	want("sold", "coconut", 38*milli, 95000)
	want("sold", "rawPearl", 820*milli, 9840)
	want("sold", "sugar", 976*milli, 9760)
	s.clean(t, "ten with pearls")
	_, err = a.Reject(ctx, o.ID, 0, "x", s.staff)
	noErr(t, err)
	checked(t, "rejected", o.ID)
	want("back", "coconut", 48*milli, 120000)
	want("back", "rawPearl", 1000*milli, 12000)
	want("back", "sugar", 1000*milli, 10000)
	s.clean(t, "rejected")
}

// B06-16: a starter set keeps to what a merchant can use: no chain of
// prepared items deeper than a sale takes apart, no batch below nothing.
func TestStarterSetDepthAndBatch(t *testing.T) {
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	item := func(key, class string, batch int64, parts ...string) app.StockStarterItem {
		it := app.StockStarterItem{Key: key, ZH: "起" + key, EN: "S " + key, Class: class, Unit: "g", Batch: batch}
		for _, p := range parts {
			it.Parts = append(it.Parts, app.StockStarterPart{Key: p, Qty: 100 * milli})
		}
		return it
	}
	set := func(items ...app.StockStarterItem) app.StockStarterSet {
		return app.StockStarterSet{Name: uniq("审查"), Items: items}
	}
	_, err := a.AdminSaveStockTemplate(ctx, admin, 0, set(item("raw", "raw", 0), item("c", "semi", 1000*milli, "raw"),
		item("b", "semi", 1000*milli, "c"), item("a", "semi", 1000*milli, "b")))
	wantCode(t, err, "STOCK_SEMI_LOOP")
	_, err = a.AdminSaveStockTemplate(ctx, admin, 0, set(item("raw", "raw", 0), item("x", "semi", -1)))
	wantCode(t, err, "VALIDATION")
	// two deep is fine
	got, err := a.AdminSaveStockTemplate(ctx, admin, 0, set(item("raw", "raw", 0), item("b", "semi", 1000*milli, "raw"),
		item("a", "semi", 1000*milli, "b")))
	noErr(t, err)
	noErr(t, a.AdminDeleteStockTemplate(ctx, admin, got.ID))

	// the store's own form: a prepared item of no parts with a batch below 0
	s := stocked(t)
	_, err = a.SaveStockItem(ctx, s.branchID, 0, app.StockItemInput{Class: "semi", Name: "t-neg", Unit: "g", BatchQty: -1},
		app.Actor{Type: "system"})
	wantCode(t, err, "VALIDATION")
}

// B06-17: 每天补到 N 份 fills up to N there to sell: what a transfer on
// its way holds is as good as gone.
//
//	椰子水 30 瓶 for 750.00 (25.00), filled up to 30 a day; 10 held for a
//	transfer: 20 to sell; the fill adds 10 at the last price, 250.00:
//	40 瓶 on the book, 1,000.00, 30 to sell (docs/PRICING_CHECK.md KC-S35)
func TestDailyFillLessHeld(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	sid, _, item := s.coconut(t)
	thirty := int64(30)
	noErr(t, a.SaveItemStock(ctx, s.branchID, item, app.ItemStockInput{Mode: "count", StockItemID: sid, RefillTo: &thirty}, sys))
	amt := int64(75000)
	_, err := a.PostReceipt(ctx, nil, s.branchID, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{
		{StockItemID: sid, UnitQty: 30 * milli, Amount: &amt}}}, uniq("r"), sys)
	noErr(t, err)
	other := s.secondStore(t, "BGC")
	_, err = a.SendTransfer(ctx, nil, s.branchID, app.TransferInput{ToBranch: other,
		Lines: []app.TransferLineInput{{StockItemID: sid, UnitQty: 10 * milli}}}, uniq("tr"), sys)
	noErr(t, err)
	// open all day: the fill is due at once
	_, err = a.DB.Exec(ctx, `UPDATE branches SET open_time='00:00', close_time='00:00' WHERE id=$1`, s.branchID)
	noErr(t, err)
	_, err = a.StockDailyAt(ctx, time.Now())
	noErr(t, err)
	if q, v := levelAt(t, s.branchID, sid); q != 40*milli || v != 100000 {
		t.Fatalf("after the fill: %d / %d, want 40 瓶 / 1,000.00", q, v)
	}
	if h := heldAt(t, s.branchID, sid); h != 10*milli {
		t.Fatalf("held %d", h)
	}
	if l := adminLeft(t, s.branchID, item); l == nil || *l != 30 {
		t.Fatalf("left to sell %v, want 30", val(l))
	}
	s.clean(t, "the fill")
}
