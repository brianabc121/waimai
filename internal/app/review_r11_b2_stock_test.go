package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 21f1e0c (R11), batch 2: stock. Each test is the case its finding
// gives, failing before the fix. The numbers were worked by hand.

// B05+B06+B07+B08-5: a good sold by the piece whose choice adds a stock item
// takes that item with every one sold with the choice (need), and is listed
// with the goods using it: under "only when a choice is picked".
func TestReviewR11GoodsUsingListsPieceGoodsByChoice(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	sid, _, _ := s.coconut(t)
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

	// the cooked pearls the choice adds, and the raw pearls they are made of
	for _, key := range []string{"pearl", "rawPearl"} {
		got, names := s.goodsUsing(t, key)
		g := got["椰子水加料"]
		if g == nil || len(names) != 1 || !g.ChoiceOnly || len(g.Uses) != 1 || g.Uses[0].How != "choice" || g.Uses[0].Via != "加珍珠" ||
			g.Uses[0].StockItemID != s.ids[key] {
			t.Fatalf("goods taking %s: %v %+v", key, names, g)
		}
	}
	// its own bottle: as before, whatever is chosen
	got, _ := s.goodsUsing(t, "coconut")
	if g := got["椰子水加料"]; g == nil || g.ChoiceOnly || g.Uses[0].How != "count" {
		t.Fatalf("goods taking the bottle: %+v", got)
	}
}

// M3-8: a book changes only with a move, and by what the move says, also
// from inside a trigger: one written later that sets a book, puts a move
// on it a second time or deletes it is refused.
func TestReviewR11StockBookGuardReadsTheMove(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	s.receive(t, "tea", 1000, 12000)
	tea := s.ids["tea"]
	tx, err := a.DB.Begin(ctx)
	noErr(t, err)
	defer tx.Rollback(ctx)
	try := func(step, body, want string) {
		t.Helper()
		sp, err := tx.Begin(ctx)
		noErr(t, err)
		defer sp.Rollback(ctx)
		_, err = sp.Exec(ctx, `CREATE FUNCTION zz_r11_book() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN `+body+` RETURN NULL; END $$`)
		noErr(t, err)
		_, err = sp.Exec(ctx, `CREATE TRIGGER zz_r11_book AFTER UPDATE ON stock_items FOR EACH ROW EXECUTE FUNCTION zz_r11_book()`)
		noErr(t, err)
		_, err = sp.Exec(ctx, `UPDATE stock_items SET name = name WHERE id=$1`, tea)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: a trigger wrote the book: %v", step, err)
		}
	}
	try("set to nothing", `UPDATE stock_levels SET qty = 0, amount = 0 WHERE stock_item_id = NEW.id;`, "a book changes only with a move")
	try("the last move again", `UPDATE stock_levels l SET qty = l.qty + m.qty, amount = l.amount + m.amount
		FROM stock_moves m WHERE m.id = l.last_move AND l.stock_item_id = NEW.id;`, "a book changes only with a move")
	try("another move's name, any amount", `UPDATE stock_levels l SET qty = 1, last_move = l.last_move + 1000000 WHERE l.stock_item_id = NEW.id;`,
		"a book changes only with a move")
	try("deleted", `DELETE FROM stock_levels WHERE stock_item_id = NEW.id;`, "a book is never deleted")
	noErr(t, tx.Rollback(ctx))
	// a move still writes it: 1,000 g at 120.00 and 500 g at 60.00
	s.receive(t, "tea", 500, 6000)
	if q, v := s.level(t, "tea"); q != 1500*milli || v != 18000 {
		t.Fatalf("tea %d / %d", q, v)
	}
	var last, newest int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT l.last_move, (SELECT max(m.id) FROM stock_moves m WHERE m.branch_id = l.branch_id
		AND m.stock_item_id = l.stock_item_id) FROM stock_levels l WHERE l.branch_id=$1 AND l.stock_item_id=$2`, s.branchID, tea).Scan(&last, &newest))
	if last != newest {
		t.Fatalf("the book names move %d, its newest is %d", last, newest)
	}
	s.clean(t, "the guard")
}

// F05a+F05b-3: a document's key sent again with what was sent then is the
// same document (the answer was lost); with other lines it is refused and
// says which document went in. Fresh milk at 95.00 a litre: 10 l came on
// Monday (950.00), 4 l on Tuesday (380.00): 14 l, 1,330.00.
func TestReviewR11StockDocKeyWithOtherLines(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	milk := s.ids["milk"]
	receipt := func(litres, amount int64) app.ReceiptInput {
		return app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{{StockItemID: milk, UnitQty: litres * 1000 * milli, Amount: &amount}}}
	}
	key := uniq("r")
	mon, err := a.PostReceipt(ctx, nil, s.branchID, receipt(10, 95000), key, sys)
	noErr(t, err)
	again, err := a.PostReceipt(ctx, nil, s.branchID, receipt(10, 95000), key, sys)
	noErr(t, err)
	if again.ID != mon.ID {
		t.Fatalf("the same receipt sent again is %s, the first was %s", again.No, mon.No)
	}
	_, err = a.PostReceipt(ctx, nil, s.branchID, receipt(4, 38000), key, sys)
	wantCode(t, err, "STOCK_DOC_SENT")
	if no := details(t, err)["no"]; no != mon.No {
		t.Fatalf("the document named: %v, want %s", no, mon.No)
	}
	if q, v := s.level(t, "milk"); q != 10000*milli || v != 95000 {
		t.Fatalf("after Monday's key again: %d / %d", q, v)
	}
	_, err = a.PostReceipt(ctx, nil, s.branchID, receipt(4, 38000), uniq("r"), sys)
	noErr(t, err)
	if q, v := s.level(t, "milk"); q != 14000*milli || v != 133000 {
		t.Fatalf("both deliveries: %d / %d, hand-worked 14 l 1,330.00", q, v)
	}

	// a write-off: 1 l out at 95.00, the key again with 2 l refused
	waste := func(litres int64) app.WasteInput {
		return app.WasteInput{ReasonID: s.wasteReason(t, "botched"), Lines: []app.WasteLineInput{{StockItemID: milk, UnitQty: litres * 1000 * milli}}}
	}
	key = uniq("w")
	w1, err := a.CreateWaste(ctx, nil, s.branchID, waste(1), key, sys)
	noErr(t, err)
	w2, err := a.CreateWaste(ctx, nil, s.branchID, waste(1), key, sys)
	noErr(t, err)
	if w1.ID != w2.ID {
		t.Fatalf("the same write-off again: %d / %d", w1.ID, w2.ID)
	}
	_, err = a.CreateWaste(ctx, nil, s.branchID, waste(2), key, sys)
	wantCode(t, err, "STOCK_DOC_SENT")
	if q, v := s.level(t, "milk"); q != 13000*milli || v != 123500 {
		t.Fatalf("after the write-off: %d / %d, hand-worked 13 l 1,235.00", q, v)
	}

	// a transfer: 2 l held for the other store, the key again with 3 l refused
	other := s.secondStore(t, "分店")
	send := func(litres int64) app.TransferInput {
		return app.TransferInput{ToBranch: other, Lines: []app.TransferLineInput{{StockItemID: milk, UnitQty: litres * 1000 * milli}}}
	}
	key = uniq("t")
	t1, err := a.SendTransfer(ctx, nil, s.branchID, send(2), key, sys)
	noErr(t, err)
	t2, err := a.SendTransfer(ctx, nil, s.branchID, send(2), key, sys)
	noErr(t, err)
	if t1.ID != t2.ID {
		t.Fatalf("the same transfer again: %d / %d", t1.ID, t2.ID)
	}
	_, err = a.SendTransfer(ctx, nil, s.branchID, send(3), key, sys)
	wantCode(t, err, "STOCK_DOC_SENT")
	if h := heldAt(t, s.branchID, milk); h != 2000*milli {
		t.Fatalf("held for the other store: %d, want 2 l", h)
	}
	s.clean(t, "keys")
}

// F05a+F05b-14: a batch on a write-off that waits for a manager is spoken
// for. Milk: 1 l expired yesterday (bought at 1,200.00) and 1 l good for ten
// days (100.00): 2 l at 1,300.00, 650.00 a litre on average, over the
// store's line of 500.00. The worker writes the expired litre off: it waits.
// The overview says the batch waits whole, a second write-off of it is
// refused, and approved the book is the good litre, 650.00.
func TestReviewR11ExpiredBatchWaitsOnce(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	on := true
	milk := s.ids["milk"]
	_, err := a.SaveStockItem(ctx, s.branchID, milk, app.StockItemInput{Class: "raw", Name: "t-milk", Unit: "ml", Expiry: &on}, sys)
	noErr(t, err)
	var tz string
	noErr(t, a.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, s.branchID).Scan(&tz))
	loc, _ := time.LoadLocation(tz)
	today := time.Now().In(loc)
	day := func(n int) string { return today.AddDate(0, 0, n).Format(time.DateOnly) }
	for _, x := range []struct {
		amt     int64
		expires string
	}{{120000, day(3)}, {10000, day(10)}} {
		_, err := a.PostReceipt(ctx, nil, s.branchID, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{
			{StockItemID: milk, UnitQty: 1000 * milli, Amount: &x.amt, ExpiresOn: x.expires}}}, uniq("r"), sys)
		noErr(t, err)
	}
	// the first batch's date has passed
	_, err = a.DB.Exec(ctx, `UPDATE stock_batches SET expires_on=$3 WHERE branch_id=$1 AND stock_item_id=$2 AND expires_on=$4`,
		s.branchID, milk, day(-1), day(3))
	noErr(t, err)
	expired := func(step string, left, waiting int64) app.StockBatch {
		t.Helper()
		ov, err := a.StockOverview(ctx, nil, s.branchID)
		noErr(t, err)
		for _, b := range ov.Expiring {
			if b.StockItemID == milk && b.Status == "expired" {
				if b.Left != left*milli || b.Waiting != waiting*milli {
					t.Fatalf("%s: the expired batch has %d left, %d waiting; want %d, %d", step, b.Left/milli, b.Waiting/milli, left, waiting)
				}
				return b
			}
		}
		t.Fatalf("%s: no expired batch in %+v", step, ov.Expiring)
		return app.StockBatch{}
	}
	b := expired("before", 1000, 0)

	name := uniq("w")
	wid, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: name, Password: "password1", DisplayName: "小林", Role: "rider"})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE user_branch_roles SET stock_acts='{view,receive,waste,count,make,return}' WHERE user_id=$1 AND branch_id=$2`, wid, s.branchID)
	noErr(t, err)
	_, worker, err := a.LoginTo(ctx, name, "password1", app.EntryWork)
	noErr(t, err)
	_, owner, err := a.LoginTo(ctx, s.ownerName, "password1", app.EntryOffice)
	noErr(t, err)
	wa, oa := app.Actor{Type: "staff", ID: worker.ID}, app.Actor{Type: "staff", ID: owner.ID}
	off := func(qty int64) app.WasteInput {
		return app.WasteInput{ReasonID: s.wasteReason(t, "botched"), Lines: []app.WasteLineInput{{StockItemID: milk, UnitQty: qty * milli, BatchID: &b.ID}}}
	}
	w1, err := a.CreateWaste(ctx, worker, s.branchID, off(1000), uniq("k"), wa)
	noErr(t, err)
	if w1.Status != "waiting" {
		t.Fatalf("650.00 over a line of 500.00 by someone who does not manage the stock: %s", w1.Status)
	}
	expired("one waiting", 1000, 1000)
	// the same batch again, all of it or a part: refused, naming the write-off it waits on
	for _, q := range []int64{1000, 1} {
		_, err = a.CreateWaste(ctx, worker, s.branchID, off(q), uniq("k"), wa)
		wantCode(t, err, "BATCH_HELD")
		if d := details(t, err); d["no"] != w1.No || d["left"] != "0 ml" {
			t.Fatalf("the write-off named and what is free of the batch: %v, want %s and 0 ml", d, w1.No)
		}
	}
	if q, _ := s.level(t, "milk"); q != 2000*milli {
		t.Fatalf("nothing moved while it waits: %d", q)
	}
	_, err = a.ApproveWaste(ctx, owner, s.branchID, w1.ID, oa)
	noErr(t, err)
	if q, v := s.level(t, "milk"); q != 1000*milli || v != 65000 {
		t.Fatalf("approved: %d / %d, hand-worked 1 l at 650.00 (the good batch, at the average)", q, v)
	}
	bs, err := a.StockItemBatches(ctx, nil, s.branchID, milk)
	noErr(t, err)
	if len(bs) != 1 || bs[0].ExpiresOn != day(10) || bs[0].Left != 1000*milli {
		t.Fatalf("the batches left: %+v", bs)
	}
	s.clean(t, "the expired batch")
}

// F05a+F05b-6: a receipt line that came as something else carries the unit
// its order line was ordered in, so a correction that unticks "来的是别的东西"
// goes back to 24 瓶, not 24 of the item's buying unit (箱 of 12).
func TestReviewR11ReceiptLineCarriesTheOrderUnit(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	// syrup: base ml, 瓶 of 1,000 ml, 箱 of 12 瓶 the buying unit
	_, err := a.SaveStockItem(ctx, b.branchID, b.ids["syrup"], app.StockItemInput{Class: "raw", Name: "t-syrup", Unit: "ml",
		Units: []app.StockUnit{{Name: "瓶", Factor: 1000 * milli}, {Name: "箱", Factor: 12000 * milli, BuyDefault: true}}}, b.oa)
	noErr(t, err)
	var bottle int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM stock_units WHERE stock_item_id=$1 AND name='瓶'`, b.ids["syrup"]).Scan(&bottle))
	sup := b.supplier(t, app.SupplierInput{Name: "糖浆行", Terms: "cash"})
	d, err := a.SaveOrder(ctx, b.owner, b.branchID, 0, app.OrderInput{SupplierID: sup, Lines: []app.OrderLineInput{
		{StockItemID: b.ids["syrup"], UnitID: &bottle, UnitQty: 24 * milli, Price: i64p(800)}}}, b.oa)
	noErr(t, err)
	d, err = a.OrderAct(ctx, b.owner, b.branchID, d.ID, "send")
	noErr(t, err)
	// cups came instead: 24 of them, 192.00
	r, err := a.PostReceipt(ctx, b.owner, b.branchID, app.ReceiptInput{OrderID: &d.ID, Lines: []app.ReceiptLineInput{
		{StockItemID: b.ids["cupL"], UnitQty: 24 * milli, Amount: i64p(19200), OrderLine: &d.Lines[0].ID}}}, uniq("r"), b.oa)
	noErr(t, err)
	got, err := a.StockDocOne(ctx, b.owner, b.branchID, r.ID)
	noErr(t, err)
	l := got.Lines[0]
	if l.SubFor == nil || *l.SubFor != b.ids["syrup"] || l.OrderUnitID == nil || *l.OrderUnitID != bottle {
		t.Fatalf("the line that came as something else: sub_for %v, order unit %v, want syrup by the 瓶 (%d)", l.SubFor, l.OrderUnitID, bottle)
	}
}
