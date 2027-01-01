package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// secondStore opens another store of the test store's merchant, with
// inventory on: the stock items are the merchant's, the books its own.
func (s *stockStore) secondStore(t *testing.T, name string) int64 {
	t.Helper()
	ctx := context.Background()
	mid, _ := merchantOf(t, s.branchID)
	b, err := testApp.CreateBranch(ctx, adminActor(t), mid, app.BranchInput{Name: name, Slug: uniq("b")})
	noErr(t, err)
	switchStock(t, b, true)
	_, err = testApp.SaveInventorySettings(ctx, b, app.InventorySettings{LeftHint: 5}, app.Actor{Type: "system"})
	noErr(t, err)
	return b
}

// levelAt is the book of a stock item at a store.
func levelAt(t *testing.T, branchID, itemID int64) (int64, int64) {
	t.Helper()
	var q, amt int64
	err := testApp.DB.QueryRow(context.Background(), `SELECT qty, amount FROM stock_levels WHERE branch_id=$1 AND stock_item_id=$2`,
		branchID, itemID).Scan(&q, &amt)
	if err != nil {
		return 0, 0
	}
	return q, amt
}

// heldAt is what transfers on the way hold of a stock item at the store
// sending them (待扣减).
func heldAt(t *testing.T, branchID, itemID int64) int64 {
	t.Helper()
	var h int64
	err := testApp.DB.QueryRow(context.Background(), `SELECT held FROM stock_levels WHERE branch_id=$1 AND stock_item_id=$2`,
		branchID, itemID).Scan(&h)
	if err != nil {
		return 0
	}
	return h
}

func cleanAt(t *testing.T, step string, branchID int64) {
	t.Helper()
	bad, err := testApp.CheckStock(context.Background(), branchID)
	noErr(t, err)
	if len(bad) > 0 {
		t.Fatalf("%s: the stock check of store %d\n  %v", step, branchID, bad)
	}
}

// KC-S6 (docs/PRICING_CHECK.md, KC10): 生珍珠 from 总店 to BGC 店.
//
//	总店 10,000 g for 1,200.00 (0.12 / g); BGC 店 2,000 g for 260.00
//	DB-0001 (总店 writes it, no request: 要货单 was taken away
//	2026-12-13): 5,000 g held (待扣减), the book still 10,000 g /
//	1,200.00, 5,000 g there to use; about 600.00 (5,000 × 0.12)
//	BGC 店 takes in 4,800 g: only now 总店's book gives 5,000 g at its
//	average then, 600.00 (2026-12-13, brian: 对方确认收货才扣减):
//	5,000 g / 600.00 left, nothing held; BGC 店 600.00 × 4,800 ÷ 5,000 =
//	576.00, lost 24.00 (the sender's): 6,800 g / 836.00; 600.00 = 576.00
//	+ 24.00
//
// DB-0002 (1,000 g, about 120.00) is called back: the hold let go, no move.
// 黑糖 kept by its expiry goes with its date.
func TestStockSampleKCS6_Transfer(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	hq := s.branchID
	bgc := s.secondStore(t, "BGC")
	pearl, sugar := s.ids["rawPearl"], s.ids["sugar"]
	level := func(step string, b, item, qty, amt int64) {
		t.Helper()
		if q, v := levelAt(t, b, item); q != qty*milli || v != amt {
			t.Fatalf("KC-S6 %s: store %d item %d %d / %d, want %d / %d", step, b, item, q, v, qty*milli, amt)
		}
	}
	s.receive(t, "rawPearl", 10000, 120000)
	amt := int64(26000)
	_, err := a.PostReceipt(ctx, nil, bgc, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{{StockItemID: pearl,
		UnitQty: 2000 * milli, Amount: &amt}}}, uniq("r"), sys)
	noErr(t, err)

	// a store of another merchant, or nothing to send, is not a transfer
	other := stocked(t)
	_, err = a.SendTransfer(ctx, nil, hq, app.TransferInput{ToBranch: other.branchID,
		Lines: []app.TransferLineInput{{StockItemID: pearl, UnitQty: 5000 * milli}}}, "", sys)
	wantCode(t, err, "VALIDATION")
	_, err = a.SendTransfer(ctx, nil, hq, app.TransferInput{ToBranch: bgc}, "", sys)
	wantCode(t, err, "VALIDATION")

	// 总店 sends it: held, nothing out yet; the same key, the same transfer
	key := uniq("db")
	d, err := a.SendTransfer(ctx, nil, hq, app.TransferInput{ToBranch: bgc, Note: "周末要多",
		Lines: []app.TransferLineInput{{StockItemID: pearl, UnitQty: 5000 * milli}}}, key, sys)
	noErr(t, err)
	// (sent again as it was sent: under the same key anything else is refused, review 21f1e0c F05a+F05b-3)
	again, err := a.SendTransfer(ctx, nil, hq, app.TransferInput{ToBranch: bgc, Note: "周末要多",
		Lines: []app.TransferLineInput{{StockItemID: pearl, UnitQty: 5000 * milli}}}, key, sys)
	noErr(t, err)
	if again.ID != d.ID {
		t.Fatalf("KC-S6 the same key, another transfer")
	}
	list, err := a.StockTransfers(ctx, nil, hq)
	noErr(t, err)
	if len(list.Stores) != 1 || list.Stores[0].ID != bgc || len(list.Docs) != 1 || list.Docs[0].ID != d.ID {
		t.Fatalf("KC-S6 总店's transfers %+v", list)
	}
	d = &list.Docs[0]
	if d.No != "DB-0001" || d.Status != "sent" || !d.Mine || d.FromID != hq || d.ToID != bgc || d.Note != "周末要多" ||
		d.Total == nil || *d.Total != 60000 || !d.Estimated || len(d.Lines) != 1 || *d.Lines[0].Amount != 60000 || d.Lines[0].Got != nil {
		t.Fatalf("KC-S6 DB-0001 %+v", d)
	}
	ov, err := a.StockOverview(ctx, nil, hq)
	noErr(t, err)
	if ov.Stores != 1 || ov.Counts["transfer_in"] != 0 {
		t.Fatalf("KC-S6 总店 sent it, has none to take in: %v, %d other stores", ov.Counts, ov.Stores)
	}
	level("DB-0001 sent", hq, pearl, 10000, 120000)
	level("DB-0001 sent", bgc, pearl, 2000, 26000)
	var moved int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stock_moves WHERE doc_id=$1`, d.ID).Scan(&moved))
	if h := heldAt(t, hq, pearl); h != 5000*milli || moved != 0 {
		t.Fatalf("KC-S6 DB-0001 sent: %d held, %d moves", h, moved)
	}
	// the stock list: the book, 待扣减, and what is there by it
	listed := false
	for _, it := range ov.Items {
		if it.ID == pearl {
			listed = it.Level.Qty == 10000*milli && it.Level.Held == 5000*milli && *it.Level.Amount == 120000
		}
	}
	if !listed {
		t.Fatalf("KC-S6 总店's 生珍珠 in the stock list")
	}
	cleanAt(t, "KC-S6 DB-0001 sent", hq)
	ov, err = a.StockOverview(ctx, nil, bgc)
	noErr(t, err)
	if ov.Counts["transfer_in"] != 1 {
		t.Fatalf("KC-S6 BGC 店 has one to take in: %v", ov.Counts)
	}
	// only the other store takes it in; only the sender calls it back
	_, err = a.ReceiveTransfer(ctx, nil, hq, d.ID, app.TransferReceiveInput{}, sys)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.CallBackTransfer(ctx, nil, bgc, d.ID, sys)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.ReceiveTransfer(ctx, nil, bgc, d.ID, app.TransferReceiveInput{Lines: []app.TransferGot{{LineID: d.Lines[0].ID,
		Got: 5001 * milli}}}, sys)
	wantCode(t, err, "VALIDATION")

	// short: taken in with a photo of what came (G1)
	_, err = a.ReceiveTransfer(ctx, nil, bgc, d.ID, app.TransferReceiveInput{Lines: []app.TransferGot{{LineID: d.Lines[0].ID,
		Got: 4800 * milli}}}, sys)
	wantCode(t, err, "TRANSFER_PHOTO")
	photo, err := a.AddStockPhoto(ctx, nil, bgc, fakeJPEG("4800 g"))
	noErr(t, err)
	got, err := a.ReceiveTransfer(ctx, nil, bgc, d.ID, app.TransferReceiveInput{Lines: []app.TransferGot{{LineID: d.Lines[0].ID,
		Got: 4800 * milli}}, PhotoIDs: []int64{photo}}, sys)
	noErr(t, err)
	if got.LossState != "asked" || len(got.Photos) != 1 || got.Photos[0] != photo {
		t.Fatalf("KC-S6 DB-0001: 总店 is asked to agree %+v", got)
	}
	if got.Status != "done" || got.Mine || got.LossBy != "from" || got.GotTotal == nil || *got.GotTotal != 57600 ||
		*got.LossTotal != 2400 || *got.Lines[0].Got != 4800*milli || *got.Lines[0].GotAmount != 57600 || got.ReceivedAt == nil {
		t.Fatalf("KC-S6 DB-0001 taken in %+v", got)
	}
	if got.Estimated || *got.Total != 60000 || *got.Lines[0].Amount != 60000 {
		t.Fatalf("KC-S6 DB-0001 taken in, its amount %+v", got)
	}
	level("DB-0001 taken in", hq, pearl, 5000, 60000)
	level("DB-0001 taken in", bgc, pearl, 6800, 83600)
	if h := heldAt(t, hq, pearl); h != 0 {
		t.Fatalf("KC-S6 DB-0001 taken in: still %d held", h)
	}
	cleanAt(t, "KC-S6 DB-0001 taken in", hq)
	cleanAt(t, "KC-S6 DB-0001 taken in", bgc)
	_, err = a.ReceiveTransfer(ctx, nil, bgc, d.ID, app.TransferReceiveInput{}, sys)
	wantCode(t, err, "TRANSFER_CLOSED")
	_, err = a.CallBackTransfer(ctx, nil, hq, d.ID, sys)
	wantCode(t, err, "TRANSFER_CLOSED")
	// the last price at BGC 店 is the transfer's (KC3)
	var la, lq int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT last_amt, last_qty FROM stock_levels WHERE branch_id=$1 AND stock_item_id=$2`, bgc, pearl).
		Scan(&la, &lq))
	if la != 57600 || lq != 4800*milli {
		t.Fatalf("KC-S6 BGC 店's last price %d for %d", la, lq)
	}

	// lost on the way is 总店's waste, not BGC 店's
	w, err := a.WasteReport(ctx, nil, hq, time.Now().Add(time.Minute))
	noErr(t, err)
	var transit *app.WasteReportRow
	for i, r := range w.Reasons {
		if r.Reason.Code == "transit" {
			transit = &w.Reasons[i]
		}
	}
	if transit == nil || transit.N != 1 || *transit.Amount != 2400 || *w.Total != 2400 {
		t.Fatalf("KC-S6 总店's waste %+v", w)
	}
	w, err = a.WasteReport(ctx, nil, bgc, time.Now().Add(time.Minute))
	noErr(t, err)
	if *w.Total != 0 || len(w.Reasons) != 0 {
		t.Fatalf("KC-S6 BGC 店's waste %+v", w)
	}
	// 进销存: the transfer column (KC13)
	for _, x := range []struct {
		b        int64
		qty, amt int64
	}{{hq, -5000, -60000}, {bgc, 4800, 57600}} {
		from, to, err := a.StockReportDays(ctx, x.b, "", "", "this_week", time.Now())
		noErr(t, err)
		f, err := a.StockFlowReport(ctx, nil, x.b, from, to)
		noErr(t, err)
		ok := false
		for _, r := range f.Rows {
			if r.StockItemID == pearl {
				c := r.Cols["transfer"]
				ok = c.Qty == x.qty*milli && c.Amount != nil && *c.Amount == x.amt
			}
		}
		if !ok {
			t.Fatalf("KC-S6 进销存 of store %d %+v", x.b, f.Rows)
		}
	}

	// DB-0002 is called back before it is taken in: the hold let go
	d2, err := a.SendTransfer(ctx, nil, hq, app.TransferInput{ToBranch: bgc,
		Lines: []app.TransferLineInput{{StockItemID: pearl, UnitQty: 1000 * milli}}}, uniq("db"), sys)
	noErr(t, err)
	if d2.No != "DB-0002" || *d2.Total != 12000 || !d2.Estimated {
		t.Fatalf("KC-S6 DB-0002 %+v", d2)
	}
	level("DB-0002 sent", hq, pearl, 5000, 60000)
	if h := heldAt(t, hq, pearl); h != 1000*milli {
		t.Fatalf("KC-S6 DB-0002 sent: %d held", h)
	}
	cleanAt(t, "KC-S6 DB-0002 sent", hq)
	back, err := a.CallBackTransfer(ctx, nil, hq, d2.ID, sys)
	noErr(t, err)
	if back.Status != "voided" || back.Total != nil || back.Estimated {
		t.Fatalf("KC-S6 DB-0002 called back %+v", back)
	}
	level("DB-0002 called back", hq, pearl, 5000, 60000)
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM stock_moves WHERE doc_id=$1`, d2.ID).Scan(&moved))
	if h := heldAt(t, hq, pearl); h != 0 || moved != 0 {
		t.Fatalf("KC-S6 DB-0002 called back: %d held, %d moves", h, moved)
	}
	_, err = a.ReceiveTransfer(ctx, nil, bgc, d2.ID, app.TransferReceiveInput{}, sys)
	wantCode(t, err, "TRANSFER_CLOSED")
	cleanAt(t, "KC-S6 DB-0002 called back", hq)

	// 黑糖 kept by its expiry: it goes with the earliest date there is, and
	// comes in as a batch of that date
	on := true
	_, err = a.SaveStockItem(ctx, hq, sugar, app.StockItemInput{Class: "raw", Name: "t-sugar", Unit: "g", Expiry: &on}, sys)
	noErr(t, err)
	day := time.Now().AddDate(0, 0, 20).Format(time.DateOnly)
	_, err = a.PostReceipt(ctx, nil, hq, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{{StockItemID: sugar,
		UnitQty: 1000 * milli, Amount: &amt, ExpiresOn: day}}}, uniq("r"), sys)
	noErr(t, err)
	d3, err := a.SendTransfer(ctx, nil, hq, app.TransferInput{ToBranch: bgc,
		Lines: []app.TransferLineInput{{StockItemID: sugar, UnitQty: 300 * milli}}}, "", sys)
	noErr(t, err)
	if d3.Lines[0].ExpiresOn != day || *d3.Total != 7800 || !d3.Estimated {
		t.Fatalf("KC-S6 DB-0003 %+v", d3)
	}
	// on the way over 3 days: both stores told, once a day
	later := time.Now().Add(4 * 24 * time.Hour)
	n, err := a.TransitAlertsAt(ctx, later)
	noErr(t, err)
	if n < 1 {
		t.Fatalf("KC-S6 on the way 4 days: %d told", n)
	}
	n, err = a.TransitAlertsAt(ctx, later)
	noErr(t, err)
	if n != 0 {
		t.Fatalf("KC-S6 told twice the same day: %d", n)
	}
	_, err = a.ReceiveTransfer(ctx, nil, bgc, d3.ID, app.TransferReceiveInput{LossBy: "to"}, sys)
	noErr(t, err)
	bs, err := a.StockItemBatches(ctx, nil, bgc, sugar)
	noErr(t, err)
	if len(bs) != 1 || bs[0].ExpiresOn != day || bs[0].Left != 300*milli {
		t.Fatalf("KC-S6 BGC 店's 黑糖 batches %+v", bs)
	}
	level("DB-0003 taken in", bgc, sugar, 300, 7800)
	cleanAt(t, "KC-S6 the end", hq)
	cleanAt(t, "KC-S6 the end", bgc)

	// 全部门店: both stores, 总店 first
	st, err := a.StockStores(ctx, nil, hq, "", time.Now())
	noErr(t, err)
	if len(st.Stores) != 2 || !st.Stores[0].Here || st.Stores[1].ID != bgc || *st.Stores[0].Amount != 60000+26000-7800 ||
		*st.Stores[1].Amount != 83600+7800 || *st.Stores[0].Waste != 2400 || *st.Stores[0].Purchases != 120000+26000 {
		t.Fatalf("KC-S6 全部门店 %+v", st.Stores)
	}
}

// KC-S24 (docs/PRICING_CHECK.md, KC10): 生珍珠 on the way while 总店 buys
// and counts (2026-12-13, brian: 对方确认收货才扣减, 库存上显示待扣减).
//
//	总店 5,000 g for 600.00 (0.12 / g)
//	DB-0001 2,000 g to BGC 店: held 2,000 g, the book 5,000 g / 600.00,
//	3,000 g there to use; about 240.00 (2,000 × 600.00 ÷ 5,000)
//	buys 5,000 g for 750.00: 10,000 g / 1,350.00 (0.135 / g); about
//	270.00 now (2,000 × 1,350.00 ÷ 10,000)
//	counts 7,900 g on the shelf: there should be 10,000 − 2,000 = 8,000,
//	short 100 g at 1,350.00 ÷ 10,000 = 13.50: 9,900 g / 1,336.50
//	BGC 店 takes all 2,000 g in: out at 2,000 × 1,336.50 ÷ 9,900 = 270.00;
//	总店 7,900 g / 1,066.50, nothing held; BGC 店 2,000 g / 270.00
//
// 鲜奶 stops what is sold when it runs out (卖完就停): 1,000 ml makes 12 cups
// of 80 ml; 500 ml sent leaves 500 ml there to use, 6 cups (7 are refused);
// called back, 12 again.
func TestStockSampleKCS24_HeldOnTheWay(t *testing.T) {
	s := stocked(t)
	ctx, a := context.Background(), testApp
	sys := app.Actor{Type: "system"}
	hq := s.branchID
	bgc := s.secondStore(t, "BGC")
	pearl, milk := s.ids["rawPearl"], s.ids["milk"]
	level := func(step string, b, item, qty, amt int64) {
		t.Helper()
		if q, v := levelAt(t, b, item); q != qty*milli || v != amt {
			t.Fatalf("KC-S24 %s: store %d item %d %d / %d, want %d / %d", step, b, item, q, v, qty*milli, amt)
		}
	}
	there := func(step string, item, book, held int64) {
		t.Helper()
		ov, err := a.StockOverview(ctx, nil, hq)
		noErr(t, err)
		for _, it := range ov.Items {
			if it.ID == item {
				if it.Level.Qty != book*milli || it.Level.Held != held*milli {
					t.Fatalf("KC-S24 %s: the stock list %+v", step, it.Level)
				}
				return
			}
		}
		t.Fatalf("KC-S24 %s: item %d not listed", step, item)
	}
	s.receive(t, "rawPearl", 5000, 60000)

	d, err := a.SendTransfer(ctx, nil, hq, app.TransferInput{ToBranch: bgc,
		Lines: []app.TransferLineInput{{StockItemID: pearl, UnitQty: 2000 * milli}}}, uniq("db"), sys)
	noErr(t, err)
	if !d.Estimated || *d.Total != 24000 {
		t.Fatalf("KC-S24 DB-0001 sent %+v", d)
	}
	level("sent", hq, pearl, 5000, 60000)
	there("sent", pearl, 5000, 2000)
	cleanAt(t, "KC-S24 sent", hq)

	s.receive(t, "rawPearl", 5000, 75000)
	level("bought", hq, pearl, 10000, 135000)
	d, err = a.TransferOne(ctx, nil, hq, d.ID)
	noErr(t, err)
	if !d.Estimated || *d.Total != 27000 || *d.Lines[0].Amount != 27000 {
		t.Fatalf("KC-S24 about, after buying %+v", d)
	}
	cleanAt(t, "KC-S24 bought", hq)

	// the count: what should be on the shelf is the book less what is held
	no := false
	sheet, err := a.SaveCountSheet(ctx, hq, 0, app.CountSheetInput{Name: "珍珠", Blind: &no, AutoPost: true,
		ItemIDs: []int64{pearl}}, sys)
	noErr(t, err)
	c, err := a.StartCount(ctx, nil, hq, sheet.ID, s.staff)
	noErr(t, err)
	if l := countLine(t, c, pearl); l.Book == nil || *l.Book != 8000*milli {
		t.Fatalf("KC-S24 the book to count by %+v", l)
	}
	c, err = a.CountLine(ctx, nil, hq, c.ID, pearl, app.CountLineInput{Qty: ptr64(7900 * milli)}, s.staff)
	noErr(t, err)
	if l := countLine(t, c, pearl); *l.Book != 8000*milli || *l.Diff != -100*milli {
		t.Fatalf("KC-S24 counted %+v", l)
	}
	c, err = a.SubmitCount(ctx, nil, hq, c.ID, s.staff)
	noErr(t, err)
	if c.Status != "posted" {
		c, err = a.PostCount(ctx, nil, hq, c.ID, s.staff)
		noErr(t, err)
	}
	if l := countLine(t, c, pearl); c.Status != "posted" || *l.Diff != -100*milli || *l.Amount != -1350 {
		t.Fatalf("KC-S24 the count taken %s %+v", c.Status, l)
	}
	level("counted", hq, pearl, 9900, 133650)
	there("counted", pearl, 9900, 2000)
	cleanAt(t, "KC-S24 counted", hq)

	got, err := a.ReceiveTransfer(ctx, nil, bgc, d.ID, app.TransferReceiveInput{}, sys)
	noErr(t, err)
	if got.Status != "done" || got.Estimated || *got.Total != 27000 || *got.GotTotal != 27000 || *got.LossTotal != 0 {
		t.Fatalf("KC-S24 taken in %+v", got)
	}
	level("taken in", hq, pearl, 7900, 106650)
	level("taken in", bgc, pearl, 2000, 27000)
	there("taken in", pearl, 7900, 0)
	cleanAt(t, "KC-S24 taken in", hq)
	cleanAt(t, "KC-S24 taken in", bgc)

	// 卖完就停 by what is there
	cup := s.recipeItem(t, "热牛奶", 5000, app.RecipeRow{StockItemID: milk, Qty: 80 * milli})
	s.receive(t, "milk", 1000, 9500)
	s.setStop(t, "milk", "raw", "ml", true)
	if l := adminLeft(t, hq, cup); l == nil || *l != 12 {
		t.Fatalf("KC-S24 还能做 %v, want 12", l)
	}
	d2, err := a.SendTransfer(ctx, nil, hq, app.TransferInput{ToBranch: bgc,
		Lines: []app.TransferLineInput{{StockItemID: milk, UnitQty: 500 * milli}}}, uniq("db"), sys)
	noErr(t, err)
	if l := adminLeft(t, hq, cup); l == nil || *l != 6 {
		t.Fatalf("KC-S24 还能做 with 500 ml held %v, want 6", l)
	}
	err = s.tryPlace(t, []app.QuoteLineInput{{ItemID: cup, Qty: 7}})
	wantCode(t, err, "ITEM_UNAVAILABLE")
	level("milk held", hq, milk, 1000, 9500)
	_, err = a.CallBackTransfer(ctx, nil, hq, d2.ID, sys)
	noErr(t, err)
	if l := adminLeft(t, hq, cup); l == nil || *l != 12 || heldAt(t, hq, milk) != 0 {
		t.Fatalf("KC-S24 called back: 还能做 %v", l)
	}
	level("milk called back", hq, milk, 1000, 9500)
	cleanAt(t, "KC-S24 the end", hq)
}
