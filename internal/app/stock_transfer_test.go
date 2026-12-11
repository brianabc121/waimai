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
	_, err = testApp.SaveInventorySettings(ctx, b, app.InventorySettings{Enabled: true, LeftHint: 5}, app.Actor{Type: "system"})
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
//	YH-0001: BGC 店 asks for 5,000 g
//	DB-0001 for it: 5,000 g out at 600.00, 总店 5,000 g / 600.00 left
//	BGC 店 takes in 4,800 g: 600.00 × 4,800 ÷ 5,000 = 576.00, lost 24.00
//	(the sender's): 6,800 g / 836.00; 600.00 = 576.00 + 24.00
//
// DB-0002 (1,000 g, 120.00) is called back: 总店 as it was. YH-0002 is said
// no to, YH-0003 withdrawn. 黑糖 kept by its expiry goes with its date.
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

	// the store asked is told; a store of another merchant, or one with no
	// inventory, is not one to ask
	other := stocked(t)
	_, err = a.AskGoods(ctx, nil, bgc, app.GoodsRequestInput{FromBranch: other.branchID,
		Lines: []app.TransferLineInput{{StockItemID: pearl, UnitQty: 5000 * milli}}}, "", sys)
	wantCode(t, err, "VALIDATION")
	_, err = a.AskGoods(ctx, nil, bgc, app.GoodsRequestInput{FromBranch: hq}, "", sys)
	wantCode(t, err, "VALIDATION")
	key := uniq("yh")
	req, err := a.AskGoods(ctx, nil, bgc, app.GoodsRequestInput{FromBranch: hq, Note: "周末要多",
		Lines: []app.TransferLineInput{{StockItemID: pearl, UnitQty: 5000 * milli}}}, key, sys)
	noErr(t, err)
	if req.No != "YH-0001" || req.Kind != "request" || req.Status != "sent" || req.FromID != hq || req.ToID != bgc || !req.Mine ||
		len(req.Lines) != 1 || req.Lines[0].Qty != 5000*milli {
		t.Fatalf("KC-S6 YH-0001 %+v", req)
	}
	again, err := a.AskGoods(ctx, nil, bgc, app.GoodsRequestInput{FromBranch: hq,
		Lines: []app.TransferLineInput{{StockItemID: pearl, UnitQty: 5000 * milli}}}, key, sys)
	noErr(t, err)
	if again.ID != req.ID {
		t.Fatalf("KC-S6 the same key, another request")
	}
	ov, err := a.StockOverview(ctx, nil, hq)
	noErr(t, err)
	if ov.Counts["request_in"] != 1 || ov.Stores != 1 {
		t.Fatalf("KC-S6 总店 is asked: %v, %d other stores", ov.Counts, ov.Stores)
	}

	// 总店 sends it: out at the average
	_, err = a.SendTransfer(ctx, nil, hq, app.TransferInput{ToBranch: bgc, RequestID: &req.ID,
		Lines: []app.TransferLineInput{{StockItemID: pearl, UnitQty: 5000 * milli}}}, "", sys)
	noErr(t, err)
	// (the request was answered by it: no second transfer for it)
	_, err = a.SendTransfer(ctx, nil, hq, app.TransferInput{ToBranch: bgc, RequestID: &req.ID,
		Lines: []app.TransferLineInput{{StockItemID: pearl, UnitQty: 5000 * milli}}}, "", sys)
	wantCode(t, err, "REQUEST_CLOSED")
	list, err := a.StockTransfers(ctx, nil, hq)
	noErr(t, err)
	if len(list.Stores) != 1 || list.Stores[0].ID != bgc || len(list.Docs) != 1 || len(list.Requests) != 1 ||
		list.Requests[0].Status != "done" || list.Requests[0].TransferNo != "DB-0001" {
		t.Fatalf("KC-S6 总店's transfers %+v", list)
	}
	d := list.Docs[0]
	if d.No != "DB-0001" || d.Status != "sent" || !d.Mine || d.FromID != hq || d.ToID != bgc || d.RequestNo != "YH-0001" ||
		d.Total == nil || *d.Total != 60000 || len(d.Lines) != 1 || *d.Lines[0].Amount != 60000 || d.Lines[0].Got != nil {
		t.Fatalf("KC-S6 DB-0001 %+v", d)
	}
	level("DB-0001 sent", hq, pearl, 5000, 60000)
	level("DB-0001 sent", bgc, pearl, 2000, 26000)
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

	got, err := a.ReceiveTransfer(ctx, nil, bgc, d.ID, app.TransferReceiveInput{Lines: []app.TransferGot{{LineID: d.Lines[0].ID,
		Got: 4800 * milli}}}, sys)
	noErr(t, err)
	if got.Status != "done" || got.Mine || got.LossBy != "from" || got.GotTotal == nil || *got.GotTotal != 57600 ||
		*got.LossTotal != 2400 || *got.Lines[0].Got != 4800*milli || *got.Lines[0].GotAmount != 57600 || got.ReceivedAt == nil {
		t.Fatalf("KC-S6 DB-0001 taken in %+v", got)
	}
	level("DB-0001 taken in", hq, pearl, 5000, 60000)
	level("DB-0001 taken in", bgc, pearl, 6800, 83600)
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

	// DB-0002 is called back before it is taken in: 总店 as it was
	d2, err := a.SendTransfer(ctx, nil, hq, app.TransferInput{ToBranch: bgc,
		Lines: []app.TransferLineInput{{StockItemID: pearl, UnitQty: 1000 * milli}}}, uniq("db"), sys)
	noErr(t, err)
	if d2.No != "DB-0002" || *d2.Total != 12000 {
		t.Fatalf("KC-S6 DB-0002 %+v", d2)
	}
	level("DB-0002 sent", hq, pearl, 4000, 48000)
	back, err := a.CallBackTransfer(ctx, nil, hq, d2.ID, sys)
	noErr(t, err)
	if back.Status != "voided" {
		t.Fatalf("KC-S6 DB-0002 called back %+v", back)
	}
	level("DB-0002 called back", hq, pearl, 5000, 60000)
	_, err = a.ReceiveTransfer(ctx, nil, bgc, d2.ID, app.TransferReceiveInput{}, sys)
	wantCode(t, err, "TRANSFER_CLOSED")
	cleanAt(t, "KC-S6 DB-0002 called back", hq)

	// YH-0002 said no to (why is needed), YH-0003 withdrawn
	r2, err := a.AskGoods(ctx, nil, bgc, app.GoodsRequestInput{FromBranch: hq,
		Lines: []app.TransferLineInput{{StockItemID: sugar, UnitQty: 300 * milli}}}, "", sys)
	noErr(t, err)
	_, err = a.CloseRequest(ctx, nil, hq, r2.ID, "", sys)
	wantCode(t, err, "VALIDATION")
	no, err := a.CloseRequest(ctx, nil, hq, r2.ID, "总店也不够", sys)
	noErr(t, err)
	if no.Status != "rejected" || no.RejectNote != "总店也不够" {
		t.Fatalf("KC-S6 YH-0002 %+v", no)
	}
	_, err = a.SendTransfer(ctx, nil, hq, app.TransferInput{ToBranch: bgc, RequestID: &r2.ID,
		Lines: []app.TransferLineInput{{StockItemID: sugar, UnitQty: 300 * milli}}}, "", sys)
	wantCode(t, err, "REQUEST_CLOSED")
	r3, err := a.AskGoods(ctx, nil, bgc, app.GoodsRequestInput{FromBranch: hq,
		Lines: []app.TransferLineInput{{StockItemID: sugar, UnitQty: 300 * milli}}}, "", sys)
	noErr(t, err)
	gone, err := a.CloseRequest(ctx, nil, bgc, r3.ID, "", sys)
	noErr(t, err)
	if gone.Status != "closed" || gone.No != "YH-0003" {
		t.Fatalf("KC-S6 YH-0003 %+v", gone)
	}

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
	if d3.Lines[0].ExpiresOn != day || *d3.Total != 7800 {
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
	bs, err := a.StockItemBatches(ctx, bgc, sugar)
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
