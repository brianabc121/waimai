package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Inventory, first batch, last part (docs/INVENTORY_DESIGN.md §6.1, §6.2,
// §7.1; docs/PRICING_CHECK.md KC-S12, KC-S13). The numbers were worked by
// hand.

// templateOf is the store's option template of that title.
func templateOf(t *testing.T, branchID int64, title string) int64 {
	t.Helper()
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT id FROM option_templates WHERE branch_id=$1 AND title=$2`,
		branchID, title).Scan(&id))
	return id
}

// KC-S12: an item's own 用料 of a template choice (个别商品单独改). 鲜奶茶
// takes the template's: 加珍珠 +40 g cooked pearls, 少糖 syrup −50%. 奶绿
// (tea 8 g, milk 100 ml, syrup 20 ml, a medium cup) has its own: 加珍珠
// +60 g, and 少糖 changes nothing (its syrup is light already).
//
//	奶绿 · 加珍珠 · 少糖: tea 8 g 6.40 + milk 100 ml 9.50 + syrup 20 ml 1.20 + cup 2.80
//	                  + 60 g cooked pearls = 27 g raw 3.24 + 3.6 g sugar 0.36 = 23.50
//	鲜奶茶 中杯 · 加珍珠 · 少糖: tea 8 g 6.40 + milk 80 ml 7.60 + syrup 10 ml 0.60 + cup 2.80
//	                  + lid 0.90 + straw 0.30 + 40 g cooked pearls = 18 g raw 2.16 + 2.4 g sugar 0.24 = 21.00
func TestStockSampleKCS12_ItemOwnChoice(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	tea := s.milkTea(t, false)
	top, sweet := templateOf(t, s.branchID, "加料"), templateOf(t, s.branchID, "甜度")
	cat := findItem(mustStorefront(t, s.slug), s.tea).CategoryID
	order := []int64{sweet, top}
	green, err := a.SaveItem(ctx, s.branchID, 0, app.ItemInput{CategoryID: cat, Name: "奶绿", Price: 9000, Published: true,
		PickupAvailable: true, DeliveryAvailable: true, TemplateIDs: &order})
	noErr(t, err)
	row := func(key string, qty int64) app.RecipeRow {
		return app.RecipeRow{StockItemID: s.ids[key], Qty: qty * milli}
	}
	recipe := []app.RecipeRow{row("tea", 8), row("milk", 100), row("syrup", 20), row("cupM", 1)}
	noErr(t, a.SaveItemStock(ctx, s.branchID, green, app.ItemStockInput{Mode: "recipe", Lines: recipe,
		Choices: []app.ItemChoiceInput{
			{ID: tea.tplPearl, Own: true, Lines: []app.OptionStockRow{{StockItemID: s.ids["pearl"], Mode: "add", Qty: 60 * milli}}},
			{ID: tea.less, Own: true}}}, sys))
	// a choice of a template the item does not use is refused
	sizes := tplItems(t, s.branchID, templateOf(t, s.branchID, "杯型"))
	err = a.SaveItemStock(ctx, s.branchID, green, app.ItemStockInput{Mode: "recipe", Lines: recipe,
		Choices: []app.ItemChoiceInput{{ID: sizes["大杯"], Own: true}}}, sys)
	wantCode(t, err, "VALIDATION")
	// writing the template again leaves the item's own rows alone
	tops := tplItems(t, s.branchID, top)
	noErr(t, a.SaveTemplateStock(ctx, s.branchID, top, []app.TemplateStockChoice{
		{ID: tops["加珍珠"], Lines: []app.OptionStockRow{{StockItemID: s.ids["pearl"], Mode: "add", Qty: 40 * milli}}}}))
	s.receiveKCS1(t)

	var greenPearl int64
	for _, g := range findItem(mustStorefront(t, s.slug), green).Groups {
		for _, o := range g.Options {
			if o.Name == "加珍珠" {
				greenPearl = o.ID
			}
		}
	}
	o := s.place(t, "pickup", []app.QuoteLineInput{
		{ItemID: green, Qty: 1, OptionIDs: []int64{greenPearl}, NoteTagIDs: []int64{tea.less}},
		{ItemID: tea.id, Qty: 1, OptionIDs: []int64{tea.medium, tea.pearl}, NoteTagIDs: []int64{tea.less}}})
	checked(t, "KC-S12 placed", o.ID)
	var gLine, tLine int64
	for _, it := range o.Items {
		if it.ItemID == green {
			gLine = it.ID
		} else {
			tLine = it.ID
		}
	}
	g, m := s.moves(t, gLine, "sale"), s.moves(t, tLine, "sale")
	if sumAmt(g) != -2350 || sumAmt(m) != -2100 {
		t.Fatalf("KC-S12 奶绿 took %d, want 23.50; 鲜奶茶 %d, want 21.00: %v / %v", -sumAmt(g), -sumAmt(m), g, m)
	}
	if g["rawPearl"] != [2]int64{-27 * milli, -324} || g["sugar"] != [2]int64{-3600, -36} || g["syrup"] != [2]int64{-20 * milli, -120} {
		t.Fatalf("KC-S12 奶绿 %v", g)
	}
	if m["rawPearl"] != [2]int64{-18 * milli, -216} || m["syrup"] != [2]int64{-10 * milli, -60} {
		t.Fatalf("KC-S12 鲜奶茶 %v", m)
	}
	s.clean(t, "KC-S12 sold")

	// the 用料 tab: the item's own rows with the template's beside them
	tab, err := a.ItemStockTab(ctx, nil, s.branchID, green)
	noErr(t, err)
	seen := 0
	for _, c := range tab.Choices {
		switch c.ID {
		case tea.tplPearl:
			seen++
			if !c.Own || len(c.Lines) != 1 || c.Lines[0].Qty != 60*milli || len(c.Base) != 1 || c.Base[0].Qty != 40*milli ||
				c.Cost == nil || *c.Cost != 360 {
				t.Fatalf("奶绿 加珍珠 own 60 g (3.60), template 40 g: %+v", c)
			}
		case tea.less:
			seen++
			if !c.Own || len(c.Lines) != 0 || len(c.Base) != 1 {
				t.Fatalf("奶绿 少糖 own nothing: %+v", c)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("奶绿 choices %+v", tab.Choices)
	}
	// back to the template's: 加珍珠 40 g again (2.40)
	noErr(t, a.SaveItemStock(ctx, s.branchID, green, app.ItemStockInput{Mode: "recipe", Lines: recipe,
		Choices: []app.ItemChoiceInput{{ID: tea.tplPearl}}}, sys))
	tab, err = a.ItemStockTab(ctx, nil, s.branchID, green)
	noErr(t, err)
	for _, c := range tab.Choices {
		if c.ID == tea.tplPearl && (c.Own || len(c.Lines) != 1 || c.Lines[0].Qty != 40*milli || *c.Cost != 240) {
			t.Fatalf("奶绿 加珍珠 back to the template's: %+v", c)
		}
		if c.ID == tea.less && !c.Own {
			t.Fatalf("奶绿 少糖 left as it was: %+v", c)
		}
	}
	// the order holds what it took, as it was taken (KC6)
	_, err = a.Reject(ctx, o.ID, 0, "x", s.staff)
	noErr(t, err)
	checked(t, "KC-S12 rejected", o.ID)
	s.clean(t, "KC-S12 rejected")
}

// KC-S13: a service's consumables, taken when it is paid (§7.1): 染发 takes
// 60 g of dye (卖完就停 on) and 2 gloves. 100 g of dye came in for 120.00
// (1.20 / g), 100 gloves for 50.00.
//
//	first colour paid: dye 60 g 72.00, gloves 2 1.00 → dye 40 g / 48.00
//	second, 60 g of 40 g: 48.00 − (−20 g at the last price 1.20 = −24.00) = 72.00 → −20 g / −24.00
//
// Neither stops the booking or the bill; a cancelled and a missed booking
// take nothing. The bills are the services' own (KC7).
func TestStockSampleKCS13_ServiceConsumables(t *testing.T) {
	s := newHairShop(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	switchStock(t, s.branchID, true)
	_, err := a.SaveInventorySettings(ctx, s.branchID, app.InventorySettings{LeftHint: 5}, sys)
	noErr(t, err)
	on := true
	dye, err := a.SaveStockItem(ctx, s.branchID, 0, app.StockItemInput{Class: "supply", Name: "染发膏", Unit: "g", Stop: &on}, sys)
	noErr(t, err)
	gloves, err := a.SaveStockItem(ctx, s.branchID, 0, app.StockItemInput{Class: "supply", Name: "手套", Unit: "pc"}, sys)
	noErr(t, err)
	amt := func(n int64) *int64 { return &n }
	_, err = a.PostReceipt(ctx, nil, s.branchID, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{
		{StockItemID: dye, UnitQty: 100 * milli, Amount: amt(12000)}, {StockItemID: gloves, UnitQty: 100 * milli, Amount: amt(5000)}}},
		uniq("r"), sys)
	noErr(t, err)
	// a service takes a recipe of consumables, never by the piece
	err = a.SaveItemStock(ctx, s.branchID, s.colour, app.ItemStockInput{Mode: "count"}, sys)
	wantCode(t, err, "VALIDATION")
	noErr(t, a.SaveItemStock(ctx, s.branchID, s.colour, app.ItemStockInput{Mode: "recipe", Lines: []app.RecipeRow{
		{StockItemID: dye, Qty: 60 * milli}, {StockItemID: gloves, Qty: 2 * milli}}}, sys))
	took := func(orderID int64) map[int64][2]int64 {
		out := map[int64][2]int64{}
		rows, err := a.DB.Query(ctx, `SELECT stock_item_id, sum(qty), sum(amount), bool_or(forced) FROM stock_moves WHERE order_id=$1
			GROUP BY stock_item_id`, orderID)
		noErr(t, err)
		defer rows.Close()
		for rows.Next() {
			var id, q, v int64
			var forced bool
			noErr(t, rows.Scan(&id, &q, &v, &forced))
			if forced {
				t.Fatalf("order %d: a service's consumables are never 仍然卖", orderID)
			}
			out[id] = [2]int64{q, v}
		}
		return out
	}
	day := 0
	book := func() *app.Order {
		_, phone := customer(t)
		day++
		return s.book(t, phone, s.at(day, 10, 0), app.ServiceLineInput{Guest: 1, ItemID: s.colour})
	}
	serve := func(o *app.Order) *app.Order {
		noErr(t, a.ArriveService(ctx, o.ID, s.staff0()))
		if n := len(took(o.ID)); n != 0 {
			t.Fatalf("booked and arrived, nothing is taken yet: %v", took(o.ID))
		}
		o = s.pay(t, o)
		checked(t, "KC-S13 paid", o.ID)
		return o
	}
	o1 := serve(book())
	if got := took(o1.ID); got[dye] != [2]int64{-60 * milli, -7200} || got[gloves] != [2]int64{-2 * milli, -100} {
		t.Fatalf("KC-S13 the first colour took %v", got)
	}
	// 40 g left of a 卖完就停 item the colour needs 60 g of: it is still on
	// offer and still booked
	if it := adminItem(t, s.branchID, s.colour); it.AutoOut || it.SoldOut {
		t.Fatalf("a service is never sold out by its consumables: %+v", it)
	}
	o2 := serve(book())
	if got := took(o2.ID); got[dye] != [2]int64{-60 * milli, -7200} {
		t.Fatalf("KC-S13 the second colour took %v", got)
	}
	var q, v int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT qty, amount FROM stock_levels WHERE branch_id=$1 AND stock_item_id=$2`, s.branchID, dye).Scan(&q, &v))
	if q != -20*milli || v != -2400 {
		t.Fatalf("KC-S13 dye left %d / %d, want −20 g / −24.00", q, v)
	}
	// cancelled, or nobody came: nothing taken
	o3 := book()
	noErr(t, a.CustomerCancelService(ctx, s.tokens[o3.ID], "有事"))
	o4 := book()
	_, err = a.DB.Exec(ctx, `UPDATE orders SET starts_at = now() - interval '20 minutes' WHERE id=$1`, o4.ID)
	noErr(t, err)
	noErr(t, a.NoShowService(ctx, o4.ID, s.staff0()))
	if len(took(o3.ID))+len(took(o4.ID)) != 0 {
		t.Fatalf("a cancelled or missed booking took %v / %v", took(o3.ID), took(o4.ID))
	}
	bad, err := a.CheckStock(ctx, s.branchID)
	noErr(t, err)
	if len(bad) > 0 {
		t.Fatalf("KC-S13 the stock check\n  %v", bad)
	}
}

// Barcodes (§5.5): a product has its codes, a packing unit its own (扫箱码
// 就是 1 箱); one code is one thing in a merchant, any merchant may use it.
func TestStockBarcodes(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	in := app.StockItemInput{Class: "product", Name: "t-water", Unit: "pc", Barcodes: []string{"4800016644290", " 480001664429 "},
		Units: []app.StockUnit{{Name: "箱", Factor: 24 * milli, BuyDefault: true, Barcode: "14800016644297"}}}
	water, err := a.SaveStockItem(ctx, s.branchID, 0, in, sys)
	noErr(t, err)
	it, err := a.StockItemOne(ctx, nil, s.branchID, water)
	noErr(t, err)
	if len(it.Barcodes) != 2 || it.Barcodes[1] != "480001664429" || len(it.Units) != 1 || it.Units[0].Barcode != "14800016644297" {
		t.Fatalf("the codes read back: %v %+v", it.Barcodes, it.Units)
	}
	hit, err := a.StockBarcode(ctx, s.branchID, "14800016644297")
	noErr(t, err)
	if hit.StockItemID != water || hit.UnitID == nil || *hit.UnitID != it.Units[0].ID || hit.Factor != 24*milli || hit.UnitName != "箱" {
		t.Fatalf("the case code: %+v", hit)
	}
	hit, err = a.StockBarcode(ctx, s.branchID, "4800016644290")
	noErr(t, err)
	if hit.StockItemID != water || hit.UnitID != nil || hit.Factor != milli {
		t.Fatalf("the piece code: %+v", hit)
	}
	_, err = a.StockBarcode(ctx, s.branchID, "0000")
	wantCode(t, err, "NOT_FOUND")
	// another stock item of the merchant cannot have it
	_, err = a.SaveStockItem(ctx, s.branchID, 0, app.StockItemInput{Class: "product", Name: "t-cola", Unit: "pc",
		Barcodes: []string{"4800016644290"}}, sys)
	wantCode(t, err, "BARCODE_TAKEN")
	_, err = a.SaveStockItem(ctx, s.branchID, 0, app.StockItemInput{Class: "product", Name: "t-cola", Unit: "pc",
		Barcodes: []string{"48 00"}}, sys)
	wantCode(t, err, "VALIDATION")
	// saving the item again keeps a unit's code on the unit
	in.Units[0].ID = it.Units[0].ID
	in.Barcodes = []string{"4800016644290"}
	_, err = a.SaveStockItem(ctx, s.branchID, water, in, sys)
	noErr(t, err)
	it, err = a.StockItemOne(ctx, nil, s.branchID, water)
	noErr(t, err)
	if len(it.Barcodes) != 1 || it.Units[0].Barcode != "14800016644297" {
		t.Fatalf("saved again: %v %+v", it.Barcodes, it.Units)
	}
	// another merchant has its own codes
	other := stocked(t)
	_, err = a.SaveStockItem(ctx, other.branchID, 0, app.StockItemInput{Class: "product", Name: "t-water", Unit: "pc",
		Barcodes: []string{"4800016644290"}}, sys)
	noErr(t, err)
}
