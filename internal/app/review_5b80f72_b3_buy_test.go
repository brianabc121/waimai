package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, batch 3 (stock quantities and cost): buying, counting,
// the head office (B07, B08, B10-6, M3-8). The numbers were worked by hand.

// B07-2: the least a supplier takes an order of, written in the base unit,
// is so many whole buying units on a line in the buying unit.
//
//	可乐 by the 箱 of 24, 5.00 each; none left, filled up to 20
//	the supplier's least 10 个: 20 short is 1 箱 (24), 120.00; the least is
//	1 箱 too (it was held to be 10 箱: 240 个, 1,200.00)
//	the least 30 个: 2 箱 (48), 240.00
func TestOrderSuggestLeastInTheBuyingUnit(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	cola, err := a.SaveStockItem(ctx, b.branchID, 0, app.StockItemInput{Class: "product", Name: "t-可乐", Unit: "pc",
		Units: []app.StockUnit{{Name: "箱", Factor: 24 * milli, BuyDefault: true}}, AlertQty: i64p(5 * milli), ParQty: i64p(20 * milli)}, b.oa)
	noErr(t, err)
	b.ids["cola"] = cola
	b.receive(t, "cola", 24, 12000)
	b.use(t, "cola", 24)
	items := func(least int64) []app.SupplierItemInput {
		return []app.SupplierItemInput{{StockItemID: cola, MinQty: least * milli, Main: true}}
	}
	sup := b.supplier(t, app.SupplierInput{Name: "汽水行", Terms: "cash", Items: items(10)})
	line := func() app.SuggestLine {
		t.Helper()
		groups, err := a.OrderSuggest(ctx, b.owner, b.branchID, time.Now())
		noErr(t, err)
		for _, g := range groups {
			if g.Supplier != nil && g.Supplier.ID == sup && len(g.Lines) == 1 {
				return g.Lines[0]
			}
		}
		t.Fatalf("no suggestion for the supplier: %+v", groups)
		return app.SuggestLine{}
	}
	if l := line(); l.UnitName != "箱" || l.UnitQty != 1*milli || l.Amount == nil || *l.Amount != 12000 {
		t.Fatalf("20 short, the least 10 个: %+v (amount %v), want 1 箱, 120.00", l, val(l.Amount))
	}
	_, err = a.SaveSupplier(ctx, b.branchID, sup, app.SupplierInput{Name: "汽水行", Terms: "cash", Items: items(30)}, b.oa)
	noErr(t, err)
	if l := line(); l.UnitQty != 2*milli || *l.Amount != 24000 {
		t.Fatalf("the least 30 个: %+v (amount %v), want 2 箱, 240.00", l, val(l.Amount))
	}
}

// B07-3: a row pasted that a name remembered is found for takes the unit
// remembered only when it was remembered for the row's own unit, one for
// one.
//
//	白糖 / kg was taken in as 1,000 g a kg; 鲜奶 / 盒 as the 盒 of 1,000 ml
//	pasted 白糖, 2, kg: the sugar, its unit left to be picked (not 2 g)
//	pasted 鲜奶, 500, ml: the milk, 500 ml (not 500 盒)
//	pasted 鲜奶, 2, 盒: the milk, 2 盒, as remembered
func TestPastedRowUnitRemembered(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	sup := b.supplier(t, app.SupplierInput{Name: "粮油行", Terms: "cash"})
	_, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &sup, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["sugar"], UnitQty: 2000 * milli, Amount: i64p(12000), InvoiceName: "白糖", NoteUnit: "kg", Ratio: 1000 * milli},
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 2 * milli, Amount: i64p(19000), InvoiceName: "鲜奶", NoteUnit: "盒", Ratio: milli},
	}}, uniq("r"), b.oa)
	noErr(t, err)
	var ratio int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT ratio FROM stock_vendor_names WHERE stock_item_id=$1 AND unit_key='kg'`, b.ids["sugar"]).Scan(&ratio))
	if ratio != 1000*milli {
		t.Fatalf("白糖 / kg remembered as %d of a g, want 1,000", ratio)
	}
	got, err := a.PasteRows(ctx, b.branchID, &sup, []app.InvoiceReadLine{{Name: "白糖", Qty: "2", Unit: "kg"},
		{Name: "鲜奶", Qty: "500", Unit: "ml"}, {Name: "鲜奶", Qty: "2", Unit: "盒"}})
	noErr(t, err)
	if l := got[0]; l.StockItemID != b.ids["sugar"] || l.Match != "remembered" || l.UnitSure || l.UnitID != nil {
		t.Fatalf("白糖, 2, kg: %+v: the sugar, the unit not said for sure", l)
	}
	if l := got[1]; l.StockItemID != b.ids["milk"] || l.UnitID != nil || !l.UnitSure || l.UnitQty != 500*milli {
		t.Fatalf("鲜奶, 500, ml: %+v: 500 of the base unit", l)
	}
	if l := got[2]; l.StockItemID != b.ids["milk"] || l.UnitID == nil || *l.UnitID != b.box || !l.UnitSure || l.UnitQty != 2*milli {
		t.Fatalf("鲜奶, 2, 盒: %+v: 2 盒 as remembered", l)
	}
}

// B07-7: a supplier with an order sent and not all in stays in use until
// the order is taken in or closed.
func TestSupplierWithAnOrderOnItsWayStays(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	sup := b.supplier(t, app.SupplierInput{Name: "乳业", Terms: "cash"})
	d, err := a.SaveOrder(ctx, b.owner, b.branchID, 0, app.OrderInput{SupplierID: sup, Lines: []app.OrderLineInput{
		{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 10 * milli, Price: i64p(9500)}}}, b.oa)
	noErr(t, err)
	d, err = a.OrderAct(ctx, b.owner, b.branchID, d.ID, "send")
	noErr(t, err)
	err = a.ArchiveSupplier(ctx, b.branchID, sup)
	wantCode(t, err, "SUPPLIER_ORDERS")
	if nos := details(t, err)["nos"]; nos != d.No {
		t.Fatalf("the orders named: %v, want %s", nos, d.No)
	}
	// the goods still come in against it: 4 盒 at 95.00, 380.00 paid by
	// bank on the spot, nothing owed
	_, err = a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{OrderID: &d.ID, Pay: &app.ReceiptPay{Way: "bank", Amount: 38000, Ref: "GC-1"},
		Lines: []app.ReceiptLineInput{
			{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 4 * milli, OrderLine: &d.Lines[0].ID}}}, uniq("r"), b.oa)
	noErr(t, err)
	if due := b.dues(t)[sup]; due != 0 {
		t.Fatalf("paid on the spot, owed %d", due)
	}
	wantCode(t, a.ArchiveSupplier(ctx, b.branchID, sup), "SUPPLIER_ORDERS") // partly in
	_, err = a.OrderAct(ctx, b.owner, b.branchID, d.ID, "close")
	noErr(t, err)
	noErr(t, a.ArchiveSupplier(ctx, b.branchID, sup)) // closed, nothing owed: it goes
}

// B07-8: a receipt put right is held against the last price still standing,
// not against the receipt it replaces.
//
//	RK-1 一盒 80.00; RK-2 一盒 100.00: +25%, marked
//	RK-2 corrected to 2 盒 at 100.00 (RK-3): against the 80.00, +25%, marked
//	RK-4 一盒 10.00 by mistake, corrected to 100.00 (RK-5): against RK-3's
//	100.00, the same: not marked (it was +900% against its own 10.00)
func TestCorrectedReceiptPriceMark(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	in := func(boxes, price int64) app.ReceiptInput {
		return app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{
			{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: boxes * milli, Price: price}}}
	}
	rk := func(boxes, price int64) *app.StockDoc {
		t.Helper()
		d, err := a.PostReceipt(ctx, b.owner, b.branchID, in(boxes, price), uniq("r"), b.oa)
		noErr(t, err)
		return d
	}
	up := func(d *app.StockDoc) any { return val64(d.Lines[0].PriceUp) }
	rk(1, 8000)
	rk2 := rk(1, 10000)
	if up(rk2) != 25 {
		t.Fatalf("RK-2 at 100.00 after 80.00: %v, want +25%%", up(rk2))
	}
	rk3, err := a.CorrectReceipt(ctx, b.owner, b.branchID, rk2.ID, in(2, 10000), uniq("f"), b.oa)
	noErr(t, err)
	if up(rk3) != 25 {
		t.Fatalf("RK-2 corrected in its quantity only: %v, want +25%% against the 80.00", up(rk3))
	}
	rk4 := rk(1, 1000)
	if up(rk4) != nil {
		t.Fatalf("RK-4 at 10.00: %v", up(rk4))
	}
	rk5, err := a.CorrectReceipt(ctx, b.owner, b.branchID, rk4.ID, in(1, 10000), uniq("f"), b.oa)
	noErr(t, err)
	if up(rk5) != nil {
		t.Fatalf("RK-4 corrected to 100.00, as the receipt before it: %v, want no mark", up(rk5))
	}
	b.books(t, "receipts corrected")
}

func val64(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

// B07-9: an ask to send goods back whose goods-in was corrected since is
// not acted on: said no to, and asked again of the new one.
//
//	RK-1 10 盒 × 95.00 = 950.00 owed; 3 asked back; the receipt corrected
//	to 2 盒 = 190.00 owed, milk 2,000 ml 190.00. Confirming the old ask
//	sent 3 盒 back at 285.00: owed −95.00, milk −1,000 ml.
func TestReturnAskOfACorrectedReceipt(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	sup := b.supplier(t, app.SupplierInput{Name: "鲜奶行", Terms: "month", TermsDays: 30})
	in := func(boxes int64) app.ReceiptInput {
		return app.ReceiptInput{SupplierID: &sup, Lines: []app.ReceiptLineInput{
			{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: boxes * milli, Price: 9500}}}
	}
	rk1, err := a.PostReceipt(ctx, b.owner, b.branchID, in(10), uniq("r"), b.oa)
	noErr(t, err)
	worker, _ := b.worker(t, 0)
	mine, err := a.ReturnAsks(ctx, worker, b.branchID, true, time.Now())
	noErr(t, err)
	ask, err := a.AskReturn(ctx, worker, b.branchID, app.ReturnAskInput{LineID: mine.Receipts[0].Lines[0].ID, UnitQty: 3 * milli,
		Reason: "broken", PhotoIDs: []int64{b.photo(t, worker, "p")}}, uniq("k"), time.Now())
	noErr(t, err)
	rk2, err := a.CorrectReceipt(ctx, b.owner, b.branchID, rk1.ID, in(2), uniq("f"), b.oa)
	noErr(t, err)
	state := func(step string) {
		t.Helper()
		if d := b.dues(t)[sup]; d != 19000 {
			t.Fatalf("%s: owed %d, want 190.00", step, d)
		}
		if q, v := b.level(t, "milk"); q != 2000*milli || v != 19000 {
			t.Fatalf("%s: milk %d / %d, want 2,000 ml / 190.00", step, q, v)
		}
		b.books(t, step)
	}
	state("corrected")
	_, err = a.ReturnAskBack(ctx, b.owner, b.branchID, ask.ID, app.AskBackInput{}, uniq("k"), b.oa)
	wantCode(t, err, "RETURN_ASK_VOIDED")
	_, err = a.ReturnAskWaste(ctx, b.owner, b.branchID, ask.ID, app.AskWasteInput{}, uniq("k"), b.oa)
	wantCode(t, err, "RETURN_ASK_VOIDED")
	state("the old ask not acted on")
	// said no to; the new receipt's line is there to ask of, all 2 of it
	got, err := a.RejectReturnAsk(ctx, b.owner, b.branchID, ask.ID, "入库单更正过，按新的再申请")
	noErr(t, err)
	if got.Status != "rejected" {
		t.Fatalf("the old ask: %+v", got)
	}
	mine, err = a.ReturnAsks(ctx, worker, b.branchID, true, time.Now())
	noErr(t, err)
	if len(mine.Receipts) != 1 || mine.Receipts[0].ID != rk2.ID || mine.Receipts[0].Lines[0].Left != 2*milli {
		t.Fatalf("what may be asked now: %+v", mine.Receipts)
	}
}

// B07-16: a price or an amount beyond what any delivery costs is a slip
// (a barcode scanned into the price): not a receipt, a debt or an order.
func TestReceiptAmountTooBig(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	sup := b.supplier(t, app.SupplierInput{Name: "条码行", Terms: "month", TermsDays: 30})
	try := func(l app.ReceiptLineInput) error {
		l.StockItemID = b.ids["milk"]
		_, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{SupplierID: &sup, Lines: []app.ReceiptLineInput{l}}, uniq("r"), b.oa)
		return err
	}
	// 4800123456789 in the price, 12 of it
	wantCode(t, try(app.ReceiptLineInput{UnitQty: 12 * milli, Price: 4800123456789}), "STOCK_AMOUNT_BIG")
	wantCode(t, try(app.ReceiptLineInput{UnitQty: 12 * milli, Amount: i64p(4800123456789)}), "STOCK_AMOUNT_BIG")
	// each within the line, the line beyond it: 1,000,000 × 20,000.00
	wantCode(t, try(app.ReceiptLineInput{UnitQty: 1_000_000 * milli, Price: 2_000_000}), "STOCK_AMOUNT_BIG")
	_, err := a.SaveOrder(ctx, b.owner, b.branchID, 0, app.OrderInput{SupplierID: sup, Lines: []app.OrderLineInput{
		{StockItemID: b.ids["milk"], UnitQty: 12 * milli, Price: i64p(4800123456789)}}}, b.oa)
	wantCode(t, err, "STOCK_AMOUNT_BIG")
	if d := b.dues(t)[sup]; d != 0 {
		t.Fatalf("owed %d after the slips", d)
	}
	// a dear line is still a line: 100,000,000.00 at most
	noErr(t, try(app.ReceiptLineInput{UnitQty: milli, Amount: i64p(100_000_000_00)}))
}

// B08-1: asked again a second time, only the lines named now are open:
// the ones asked the first time were looked at since.
//
//	tea 1,000 g for 120.00, milk 1,000 ml; both counted as they are;
//	tea asked again, counted 1,000 again; then milk asked again: the tea is
//	closed (it was open, and 950 written into it took 50 g, 6.00, unseen)
func TestRecountOpensOnlyTheLinesNamed(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	s.receive(t, "tea", 1000, 12000, "milk", 1000, 9500)
	sh, err := a.SaveCountSheet(ctx, s.branchID, 0, app.CountSheetInput{Name: "两样", ItemIDs: []int64{s.ids["tea"], s.ids["milk"]}}, sys)
	noErr(t, err)
	c, err := a.StartCount(ctx, nil, s.branchID, sh.ID, s.staff)
	noErr(t, err)
	write := func(key string, qty int64) error {
		_, err := a.CountLine(ctx, nil, s.branchID, c.ID, s.ids[key], app.CountLineInput{Qty: ptr64(qty * milli)}, s.staff)
		return err
	}
	hand := func() {
		t.Helper()
		_, err := a.SubmitCount(ctx, nil, s.branchID, c.ID, s.staff)
		noErr(t, err)
	}
	noErr(t, write("tea", 1000))
	noErr(t, write("milk", 1000))
	hand()
	_, err = a.RecountCount(ctx, nil, s.branchID, c.ID, []int64{s.ids["tea"]}, nil, s.staff)
	noErr(t, err)
	wantCode(t, write("milk", 900), "COUNT_CLOSED")
	noErr(t, write("tea", 1000))
	hand()
	got, err := a.RecountCount(ctx, nil, s.branchID, c.ID, []int64{s.ids["milk"]}, nil, s.staff)
	noErr(t, err)
	if l := countLine(t, got, s.ids["tea"]); l.Recount || val(l.Qty) != int64(1000*milli) {
		t.Fatalf("the tea, asked the first time only: %+v", l)
	}
	if l := countLine(t, got, s.ids["milk"]); !l.Recount || l.Qty != nil {
		t.Fatalf("the milk, asked now: %+v", l)
	}
	wantCode(t, write("tea", 950), "COUNT_CLOSED")
	noErr(t, write("milk", 1000))
	hand()
	_, err = a.PostCount(ctx, nil, s.branchID, c.ID, s.staff)
	noErr(t, err)
	if q, v := s.level(t, "tea"); q != 1000*milli || v != 12000 {
		t.Fatalf("tea %d / %d, want 1,000 g / 120.00", q, v)
	}
	s.clean(t, "counted again twice")
}

// B08-2: a head office good is not sold by the piece out of a semi-finished
// item made as it is used: there is no book of it at any store.
func TestHQPieceNotOfASemiMadeAsUsed(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	sys := app.Actor{Type: "system"}
	switchStock(t, c.branchID, true)
	_, err := a.SaveInventorySettings(ctx, c.branchID, app.InventorySettings{}, sys)
	noErr(t, err)
	rice, err := a.SaveStockItem(ctx, c.branchID, 0, app.StockItemInput{Class: "raw", Name: "hq-米", Unit: "g"}, sys)
	noErr(t, err)
	sauce, err := a.SaveStockItem(ctx, c.branchID, 0, app.StockItemInput{Class: "semi", Name: "hq-酱", Unit: "g", BatchQty: 1000 * milli,
		Parts: []app.StockPart{{StockItemID: rice, Qty: 800 * milli}}}, sys)
	noErr(t, err)
	cat, err := a.HQSaveCategory(ctx, boss, c.boss, 0, app.HQCategoryInput{Name: "酱料"})
	noErr(t, err)
	good := app.HQItemInput{CategoryID: cat, Name: "一份酱", Price: 3000, DineInAvailable: true, DeliveryAvailable: true, PickupAvailable: true,
		Scope: app.HQItemScope{Stores: []int64{c.branchID, c.b2}}, Stock: app.HQStock{Mode: "count", StockItemID: sauce}}
	_, err = a.HQSaveItem(ctx, boss, c.boss, 0, good)
	wantCode(t, err, "STOCK_SEMI_EXPAND")
	// the picks say which cannot be sold by the piece; a recipe still takes it
	picks, err := a.HQStockPicks(ctx, boss)
	noErr(t, err)
	seen := map[int64]bool{}
	for _, p := range picks {
		seen[p.ID] = true
		if p.NoPiece != (p.ID == sauce) {
			t.Fatalf("the pick %+v: only the semi made as it is used is not for the piece", p)
		}
	}
	if !seen[sauce] || !seen[rice] {
		t.Fatalf("the picks %+v", picks)
	}
	good.Stock = app.HQStock{Mode: "recipe", Lines: []app.RecipeRow{{StockItemID: sauce, Qty: 100 * milli}}}
	_, err = a.HQSaveItem(ctx, boss, c.boss, 0, good)
	noErr(t, err)
}

// B08-3: a count line written takes the lock of its stock item's book,
// which a sale takes before it writes: the book and what orders hold are
// read of one moment.
func TestCountLineWaitsForTheBook(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	s.receive(t, "tea", 1000, 12000)
	sh, err := a.SaveCountSheet(ctx, s.branchID, 0, app.CountSheetInput{Name: "茶", ItemIDs: []int64{s.ids["tea"]}}, sys)
	noErr(t, err)
	c, err := a.StartCount(ctx, nil, s.branchID, sh.ID, s.staff)
	noErr(t, err)
	// someone else holds the book, as a sale being written does
	tx, err := a.DB.Begin(ctx)
	noErr(t, err)
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `SELECT 1 FROM stock_levels WHERE branch_id=$1 AND stock_item_id=$2 FOR UPDATE`, s.branchID, s.ids["tea"])
	noErr(t, err)
	done := make(chan error, 1)
	go func() {
		_, err := a.CountLine(ctx, nil, s.branchID, c.ID, s.ids["tea"], app.CountLineInput{Qty: ptr64(1000 * milli)}, s.staff)
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("the line was written while the book was held: %v", err)
	case <-time.After(400 * time.Millisecond):
	}
	noErr(t, tx.Commit(ctx))
	select {
	case err := <-done:
		noErr(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("the line is still not written after the book was let go")
	}
}

// B10-6: all the stock sent away before a store closes: the same key again
// after a call that stopped half way sends the rest; more of a stock item
// than one line holds goes in several transfers.
//
//	BGC 店: 生珍珠 1,200,000 g (a line holds 1,000,000), 黑糖 500 g
//	the first transfer of the key is there already (the sugar), as left by
//	a call that failed after it: the same key sends the pearls, 1,000,000 g
//	and 200,000 g, and returns all three
func TestHQStockOutGoesOn(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	hq := s.branchID
	bgc := s.secondStore(t, "BGC")
	mid, _ := merchantOf(t, hq)
	scope, err := a.HQScopeFor(ctx, ownerUser(t, s.ownerName), mid)
	noErr(t, err)
	for i := 0; i < 2; i++ {
		_, err = a.PostReceipt(ctx, nil, bgc, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{
			{StockItemID: s.ids["rawPearl"], UnitQty: 600_000 * milli, Amount: i64p(7_800_000)}}}, uniq("r"), sys)
		noErr(t, err)
	}
	_, err = a.PostReceipt(ctx, nil, bgc, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{
		{StockItemID: s.ids["sugar"], UnitQty: 500 * milli, Amount: i64p(6500)}}}, uniq("r"), sys)
	noErr(t, err)
	key := uniq("out")
	first, err := a.SendTransfer(ctx, nil, bgc, app.TransferInput{ToBranch: hq, Note: "关店，剩货全部调走",
		Lines: []app.TransferLineInput{{StockItemID: s.ids["sugar"], UnitQty: 500 * milli}}}, "hq-out:"+key+":0", sys)
	noErr(t, err)

	out, err := a.HQStockOut(ctx, scope, bgc, hq, key)
	noErr(t, err)
	if len(out) != 3 || out[0].ID != first.ID {
		t.Fatalf("the same key after the first transfer: %d transfers, want the first and two more", len(out))
	}
	var pearls []int64
	for _, d := range out[1:] {
		if len(d.Lines) != 1 || d.Lines[0].StockItemID != s.ids["rawPearl"] || d.Status != "sent" {
			t.Fatalf("a transfer of the pearls: %+v", d)
		}
		pearls = append(pearls, d.Lines[0].Qty)
	}
	if pearls[0] != 1_000_000*milli || pearls[1] != 200_000*milli {
		t.Fatalf("the pearls went as %v, want 1,000,000 g and 200,000 g", pearls)
	}
	blk, err := a.HQCloseCheck(ctx, scope, bgc)
	noErr(t, err)
	if blk.Movable != 0 || blk.Transfers != 3 {
		t.Fatalf("nothing left that can go, three on the way: %+v", blk)
	}
	// once more: done, the same three
	again, err := a.HQStockOut(ctx, scope, bgc, hq, key)
	noErr(t, err)
	if len(again) != 3 || again[2].ID != out[2].ID {
		t.Fatalf("the same key once all is sent: %d transfers", len(again))
	}
	for _, d := range out {
		_, err = a.ReceiveTransfer(ctx, nil, hq, d.ID, app.TransferReceiveInput{}, sys)
		noErr(t, err)
	}
	if q, v := levelAt(t, hq, s.ids["rawPearl"]); q != 1_200_000*milli || v != 15_600_000 {
		t.Fatalf("总店 took in the pearls: %d / %d, want 1,200,000 g / 156,000.00", q, v)
	}
	if q, v := levelAt(t, bgc, s.ids["rawPearl"]); q != 0 || v != 0 {
		t.Fatalf("BGC 店's pearls: %d / %d", q, v)
	}
	cleanAt(t, "all sent away", hq)
	cleanAt(t, "all sent away", bgc)
	noErr(t, a.HQCloseStore(ctx, scope, bgc))
}

// M3-8: the book of a stock item changes only with a move, whatever a
// session says of itself (KC2).
func TestStockBookGuardTakesNoWord(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	s.receive(t, "tea", 1000, 12000)
	tx, err := a.DB.Begin(ctx)
	noErr(t, err)
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `SELECT set_config('stock.posting', 'on', true)`)
	noErr(t, err)
	_, err = tx.Exec(ctx, `UPDATE stock_levels SET qty = 0, amount = 0 WHERE branch_id=$1 AND stock_item_id=$2`, s.branchID, s.ids["tea"])
	if err == nil || !strings.Contains(err.Error(), "a book changes only with a move") {
		t.Fatalf("the book written straight after stock.posting was set: %v", err)
	}
	noErr(t, tx.Rollback(ctx))
	// a move still writes it
	s.receive(t, "tea", 500, 6000)
	if q, v := s.level(t, "tea"); q != 1500*milli || v != 18000 {
		t.Fatalf("tea %d / %d", q, v)
	}
	s.clean(t, "the guard")
}
