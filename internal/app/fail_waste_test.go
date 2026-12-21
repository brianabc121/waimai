package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 送失败带回走报损 (docs/FAIL_WASTE_STATS_DESIGN.md §3, rule SB5, samples
// SB-S8 and SB-S9): what came back with a failed delivery closed is wasted
// on a waste of its own (reason 送失败带回, tied to the order), but what the
// staff put back into stock.

// withWater adds 瓶装水 30.00 to the SB shop, a bottle a portion; 24
// bottles came in at 144.00, so 6.00 a bottle.
func (s *sbShop) withWater(t *testing.T) int64 {
	t.Helper()
	ctx, a := context.Background(), mapsOn()
	sys := app.Actor{Type: "system"}
	id, err := a.SaveStockItem(ctx, s.branchID, 0, app.StockItemInput{Class: "product", Name: "sb-water", Unit: "pc"}, sys)
	noErr(t, err)
	s.stock["water"] = id
	water := s.item(t, "瓶装水", 3000)
	noErr(t, a.SaveItemStock(ctx, s.branchID, water, app.ItemStockInput{Mode: "recipe", Lines: []app.RecipeRow{
		{StockItemID: id, Qty: milli}}}, sys))
	amt := int64(14400)
	_, err = a.PostReceipt(ctx, nil, s.branchID, app.ReceiptInput{SupplierName: "t", Lines: []app.ReceiptLineInput{
		{StockItemID: id, UnitQty: 24 * milli, Amount: &amt}}}, uniq("r"), sys)
	noErr(t, err)
	return water
}

// level is a stock item's book: so many base thousandths, so much.
func (s *sbShop) level(t *testing.T, item string) (int64, int64) {
	t.Helper()
	var q, amt int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT COALESCE(sum(qty), 0), COALESCE(sum(amount), 0) FROM stock_levels
		WHERE branch_id=$1 AND stock_item_id=$2`, s.branchID, s.stock[item]).Scan(&q, &amt))
	return q, amt
}

func failLine(t *testing.T, o *app.Order, name string) int64 {
	t.Helper()
	for _, l := range o.Items {
		if l.Name == name {
			return l.ID
		}
	}
	t.Fatalf("no %s on %s", name, o.PublicNo)
	return 0
}

// failWastes are the order's wastes (one at most) and the reasons row of the
// waste report for 送失败带回.
func (s *sbShop) failWaste(t *testing.T, o *app.Order) (*app.Waste, *app.WasteReportRow) {
	t.Helper()
	ctx, a := context.Background(), mapsOn()
	l, err := a.StockWastes(ctx, nil, s.branchID, false)
	noErr(t, err)
	var w *app.Waste
	for i := range l.Wastes {
		if l.Wastes[i].Order != nil && l.Wastes[i].Order.ID == o.ID {
			if w != nil {
				t.Fatalf("two wastes of %s", o.PublicNo)
			}
			w = &l.Wastes[i]
		}
	}
	rep, err := a.WasteReport(ctx, nil, s.branchID, time.Now())
	noErr(t, err)
	for i := range rep.Reasons {
		if rep.Reasons[i].Reason.Code == "failed_delivery" {
			return w, &rep.Reasons[i]
		}
	}
	return w, nil
}

// SB-S8 (rules SB5, KC4, KC6, KC14): two 珍珠奶茶 and two 瓶装水 cash on
// delivery, 165.50 × 2 + 30.00 × 2 + 49.00 = 440.00; the order took
// 29.00 × 2 + 6.00 × 2 + 2.00 (the bag) = 72.00 of stock. Undelivered,
// closed; one bottle goes back into stock: a waste of 58.00 + 6.00 + 2.00 =
// 66.00 (milk 400 ml 40.00, pearl 100 g 12.00, cup 2 6.00, water 1 6.00, bag 1
// 2.00), 6.00 back, the takings untouched. Undone: all 72.00 is back.
func TestPricingSampleSBS8_FailBackWasted(t *testing.T) {
	s := newSBShop(t)
	water := s.withWater(t)
	ctx, a := context.Background(), mapsOn()
	q0, amt0 := s.stockBook(t)
	w0, wa0 := s.level(t, "water")
	o := cashOrder(t, s.gzShop, 0, app.StaffLine{ItemID: s.tea, Qty: 2}, app.StaffLine{ItemID: water, Qty: 2})
	if o.Totals.Total != 44000 {
		t.Fatalf("SB-S8: %d; hand-worked 165.50 × 2 + 30.00 × 2 + 49.00 = 440.00", o.Totals.Total)
	}
	if _, amt := stockOf(t, o.ID, "sale"); amt != -7200 {
		t.Fatalf("SB-S8 the order took %d of stock, hand-worked 29.00 × 2 + 6.00 × 2 + 2.00 = 72.00", -amt)
	}
	checked(t, "SB-S8 placed", o.ID)
	o = s.failed(t, o, "unreachable")
	r0 := s.recon(t)
	teaLine, waterLine := failLine(t, o, "珍珠奶茶"), failLine(t, o, "瓶装水")

	// the close dialog: each line, what it took
	quote, err := a.FailCloseQuote(ctx, nil, o.ID)
	noErr(t, err)
	if len(quote.Lines) != 2 || !quote.Extras || quote.Extra == nil || *quote.Extra != 200 || quote.Waste == nil || *quote.Waste != 7200 {
		t.Fatalf("SB-S8 the close dialog %+v; two lines, the bag 2.00, 72.00 in all", quote)
	}
	for _, l := range quote.Lines {
		want := map[int64]int64{teaLine: 5800, waterLine: 1200}[l.ItemID]
		if l.Qty != 2 || !l.Stock || l.Cost == nil || *l.Cost != want {
			t.Fatalf("SB-S8 the close dialog's %s: %+v; 2 of it, %d", l.Name, l, want)
		}
	}
	// what goes back is 0 to the portions of a line that takes stock
	for _, back := range [][]app.FailBackLine{{{ItemID: waterLine, PutBack: 3}}, {{ItemID: waterLine, PutBack: -1}},
		{{ItemID: 1, PutBack: 1}}, {{ItemID: waterLine, PutBack: 1}, {ItemID: waterLine, PutBack: 1}}} {
		in := closeIn("unreachable", 0, i64(0))
		in.Back = back
		_, err = a.CloseFailed(ctx, o.ID, in, s.staff)
		wantCode(t, err, "VALIDATION")
	}
	if q, amt := s.stockBook(t); amt != amt0-7200 || q >= q0 {
		t.Fatalf("SB-S8 refused closes changed the book: %d / %d", q, amt)
	}

	in := closeIn("unreachable", 0, i64(0))
	in.Back = []app.FailBackLine{{ItemID: waterLine, PutBack: 1}, {ItemID: teaLine, PutBack: 0}}
	o, err = a.CloseFailed(ctx, o.ID, in, s.staff)
	noErr(t, err)
	if o.AcceptanceStatus != "cancelled" || o.PaymentStatus != "unpaid" || o.Totals.Total != 44000 {
		t.Fatalf("SB-S8 closed: %s %s %d", o.AcceptanceStatus, o.PaymentStatus, o.Totals.Total)
	}
	checked(t, "SB-S8 closed", o.ID)
	if r := s.recon(t); r.Total != r0.Total || r.Cash.Expected != r0.Cash.Expected {
		t.Fatalf("SB-S8 closed: takings %d → %d, drawer %d → %d; hand-worked no change", r0.Total, r.Total, r0.Cash.Expected, r.Cash.Expected)
	}
	w, row := s.failWaste(t, o)
	if w == nil || w.Status != "posted" || w.Reason.Code != "failed_delivery" || w.Total == nil || *w.Total != 6600 ||
		w.Order.No != o.PublicNo || w.Order.Code != "unreachable" || w.Order.Fault != "customer" || w.Order.Rider == "" {
		t.Fatalf("SB-S8 the waste: %+v; posted, 送失败带回, 66.00, the order, why, Rommel", w)
	}
	if len(w.Goods) != 2 || w.Goods[0] != (app.FailGood{Name: "珍珠奶茶", Qty: 2}) || w.Goods[1] != (app.FailGood{Name: "瓶装水", Qty: 1, Back: 1}) {
		t.Fatalf("SB-S8 the waste's goods: %+v; 奶茶 2 wasted, 水 1 wasted 1 back", w.Goods)
	}
	want := map[string][2]int64{"sb-milk": {400 * milli, 4000}, "sb-pearl": {100 * milli, 1200}, "sb-cup": {2 * milli, 600},
		"sb-water": {milli, 600}, "sb-bag": {milli, 200}}
	if len(w.Lines) != len(want) {
		t.Fatalf("SB-S8 the waste's lines: %+v", w.Lines)
	}
	for _, l := range w.Lines {
		x, ok := want[l.Name]
		if !ok || l.Qty != x[0] || l.UnitQty != x[0] || l.Amount == nil || *l.Amount != x[1] {
			t.Fatalf("SB-S8 the waste's %s: %d / %v; hand-worked %v", l.Name, l.Qty, l.Amount, x)
		}
	}
	if row == nil || row.N != 1 || row.Amount == nil || *row.Amount != 6600 {
		t.Fatalf("SB-S8 the waste report: %+v; 送失败带回 1 waste 66.00", row)
	}
	// a cancelled order's way back for the bottle, the rest back and out again
	if _, amt := stockOf(t, o.ID, "fail_waste"); amt != -6600 {
		t.Fatalf("SB-S8 送失败损耗 %d, hand-worked 66.00", -amt)
	}
	if _, amt := stockOf(t, o.ID, "sale_back"); amt != 7200 {
		t.Fatalf("SB-S8 back %d, hand-worked 66.00 + 6.00 = 72.00", amt)
	}
	if q, amt := s.stockBook(t); amt != amt0-6600 || q >= q0 {
		t.Fatalf("SB-S8 the book %d → %d; hand-worked 72.00 out, 6.00 back: 66.00 less", amt0, amt)
	}
	if q, amt := s.level(t, "water"); q != w0-milli || amt != wa0-600 {
		t.Fatalf("SB-S8 water %d / %d → %d / %d; hand-worked one bottle 6.00 less", w0, wa0, q, amt)
	}
	s.stockClean(t, "SB-S8 closed")
	// the failed delivery is kept (§4.3)
	var fails int
	var rider *int64
	var code string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*), max(rider_id), max(code) FROM delivery_fails WHERE order_id=$1`, o.ID).
		Scan(&fails, &rider, &code))
	if fails != 1 || rider == nil || *rider != s.rider1 || code != "unreachable" {
		t.Fatalf("SB-S8 failed deliveries %d %v %q; one, Rommel's, unreachable", fails, rider, code)
	}
	// the change log names the waste and what went back
	log, err := a.OrderChangeLog(ctx, o.ID)
	noErr(t, err)
	logged := false
	for _, e := range log {
		if e.Action == "order.closed_after_failed_delivery" {
			back, _ := e.Detail["back"].(map[string]any)
			logged = e.Detail["waste_no"] == w.No && back != nil && len(back) == 1
		}
	}
	if !logged {
		t.Fatalf("SB-S8 the change log has no waste %s", w.No)
	}
	// no one's own waste on the workbench
	mine, err := a.StockWastes(ctx, nil, s.branchID, true)
	noErr(t, err)
	for _, x := range mine.Wastes {
		if x.ID == w.ID {
			t.Fatalf("SB-S8 the waste is the desk's own")
		}
	}

	// undone by a manager: what was wasted is back, as if all came back
	w, err = a.UndoWaste(ctx, nil, s.branchID, w.ID, s.staff)
	noErr(t, err)
	if w.Status != "voided" {
		t.Fatalf("SB-S8 undone: %s", w.Status)
	}
	if q, amt := s.stockBook(t); amt != amt0 || q != q0 {
		t.Fatalf("SB-S8 undone: the book %d / %d, hand-worked back to %d / %d", q, amt, q0, amt0)
	}
	s.stockClean(t, "SB-S8 undone")
	checked(t, "SB-S8 undone", o.ID)
	if _, row = s.failWaste(t, o); row != nil && (row.N != 0 || row.Amount == nil || *row.Amount != 0) {
		t.Fatalf("SB-S8 undone: the report %+v; 送失败带回 0", row)
	}
	_, err = a.UndoWaste(ctx, nil, s.branchID, w.ID, s.staff)
	wantCode(t, err, "DOC_UNDONE")
}

// SB-S9 (rules SB5, KC4): the same order, all of it put back (the staff
// say the tea can still be sold): no waste, all 72.00 back with the bag.
func TestPricingSampleSBS9_FailAllBack(t *testing.T) {
	s := newSBShop(t)
	water := s.withWater(t)
	ctx, a := context.Background(), mapsOn()
	q0, amt0 := s.stockBook(t)
	o := cashOrder(t, s.gzShop, 0, app.StaffLine{ItemID: s.tea, Qty: 2}, app.StaffLine{ItemID: water, Qty: 2})
	o = s.failed(t, o, "refused")
	in := closeIn("refused", 0, i64(0))
	in.Back = []app.FailBackLine{{ItemID: failLine(t, o, "珍珠奶茶"), PutBack: 2}, {ItemID: failLine(t, o, "瓶装水"), PutBack: 2}}
	o, err := a.CloseFailed(ctx, o.ID, in, s.staff)
	noErr(t, err)
	checked(t, "SB-S9 closed", o.ID)
	if w, row := s.failWaste(t, o); w != nil || row != nil {
		t.Fatalf("SB-S9 a waste: %+v %+v", w, row)
	}
	if q, amt := stockOf(t, o.ID, "fail_waste"); q != 0 || amt != 0 {
		t.Fatalf("SB-S9 送失败损耗 %d / %d", q, amt)
	}
	if _, amt := stockOf(t, o.ID, "sale_back"); amt != 7200 {
		t.Fatalf("SB-S9 back %d, hand-worked 72.00", amt)
	}
	if q, amt := s.stockBook(t); amt != amt0 || q != q0 {
		t.Fatalf("SB-S9 the book %d / %d, hand-worked back to %d / %d", q, amt, q0, amt0)
	}
	s.stockClean(t, "SB-S9 closed")
}

// The edges of 送失败带回: a line that takes no stock is not put back; a
// store keeping no stock writes no waste; photos go on the waste; the reason
// is no one's to pick; a delivery tried again fails twice on the record.
func TestFailBackEdges(t *testing.T) {
	s := newSBShop(t)
	ctx, a := context.Background(), mapsOn()
	// Q has no recipe: it takes no stock, so nothing of it goes back
	o := cashOrder(t, s.gzShop, 0, app.StaffLine{ItemID: s.tea, Qty: 1}, app.StaffLine{ItemID: s.q, Qty: 1})
	o = s.failed(t, o, "address")
	quote, err := a.FailCloseQuote(ctx, nil, o.ID)
	noErr(t, err)
	for _, l := range quote.Lines {
		if l.Stock != (l.Name == "珍珠奶茶") {
			t.Fatalf("the close dialog's %s takes stock: %v", l.Name, l.Stock)
		}
	}
	in := closeIn("address", 0, i64(0))
	in.Back = []app.FailBackLine{{ItemID: failLine(t, o, "Q"), PutBack: 1}}
	_, err = a.CloseFailed(ctx, o.ID, in, s.staff)
	wantCode(t, err, "VALIDATION")
	// four photos are too many; three of the desk's own go on the waste
	var photos []int64
	for range 4 {
		var id int64
		noErr(t, testApp.DB.QueryRow(ctx, `INSERT INTO stock_photos (branch_id, created_by, image) VALUES ($1, $2, '\x00') RETURNING id`,
			s.branchID, s.staff.ID).Scan(&id))
		photos = append(photos, id)
	}
	in = closeIn("address", 0, i64(0))
	in.Fault, in.PhotoIDs = "customer", photos
	_, err = a.CloseFailed(ctx, o.ID, in, s.staff)
	wantCode(t, err, "VALIDATION")
	in.PhotoIDs = photos[:3]
	o, err = a.CloseFailed(ctx, o.ID, in, s.staff)
	noErr(t, err)
	checked(t, "closed with photos", o.ID)
	w, _ := s.failWaste(t, o)
	if w == nil || len(w.Photos) != 3 || w.Total == nil || *w.Total != 3100 {
		t.Fatalf("the waste: %+v; 3 photos, 29.00 + 2.00", w)
	}
	if len(w.Goods) != 2 || w.Goods[1] != (app.FailGood{Name: "Q", Qty: 1}) {
		t.Fatalf("the waste's goods: %+v; Q listed though it takes no stock", w.Goods)
	}
	s.stockClean(t, "closed with photos")

	// 送失败带回 is no reason to pick on the waste form
	rs, err := a.WasteReasons(ctx, s.branchID, true)
	noErr(t, err)
	for _, r := range rs {
		if r.Code == "failed_delivery" {
			t.Fatalf("the waste form offers 送失败带回")
		}
	}
	_, err = a.CreateWaste(ctx, nil, s.branchID, app.WasteInput{ReasonID: w.Reason.ID, Lines: []app.WasteLineInput{
		{StockItemID: s.stock["milk"], UnitQty: 10 * milli}}}, uniq("w"), s.staff)
	if err == nil {
		t.Fatalf("a waste of 送失败带回 by hand")
	}

	// failed, sent again, failed again: two failed deliveries, one waste
	o = cashOrder(t, s.gzShop, 0, app.StaffLine{ItemID: s.tea, Qty: 1})
	o = s.failed(t, o, "unreachable")
	o, err = a.Redeliver(ctx, o.ID, s.rider1, s.staff)
	noErr(t, err)
	_, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	o, err = a.StaffFail(ctx, o.ID, app.FailInput{Code: "vehicle"}, s.staff)
	noErr(t, err)
	var fails int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM delivery_fails WHERE order_id=$1`, o.ID).Scan(&fails))
	if fails != 2 {
		t.Fatalf("failed twice, %d on the record", fails)
	}
	o, err = a.CloseFailed(ctx, o.ID, closeIn("vehicle", 0, i64(0)), s.staff)
	noErr(t, err)
	if w, _ := s.failWaste(t, o); w == nil || w.Order.Fault != "store" || *w.Total != 3100 {
		t.Fatalf("the waste of the second: %+v", w)
	}
	s.stockClean(t, "failed twice")

	// a store keeping no stock: nothing is wasted
	g := newGZShop(t, nil)
	o = cashOrder(t, g, 0, app.StaffLine{ItemID: g.set, Qty: 1})
	o = g.packed(t, o)
	_, err = a.BatchAssign(ctx, g.branchID, uniq("k"), app.DispatchAssign{RiderID: g.rider1, Orders: []app.DispatchPick{{ID: o.ID}}}, g.staff)
	noErr(t, err)
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	_, err = checkedPickup(a, ctx, o.Delivery.ID, g.rider1)
	noErr(t, err)
	_, err = a.StaffFail(ctx, o.ID, app.FailInput{Code: "unreachable"}, g.staff)
	noErr(t, err)
	quote, err = a.FailCloseQuote(ctx, nil, o.ID)
	noErr(t, err)
	if quote.Stock || quote.Extras || quote.Extra != nil {
		t.Fatalf("no stock kept, the close dialog %+v", quote)
	}
	o, err = a.CloseFailed(ctx, o.ID, closeIn("unreachable", 0, i64(0)), g.staff)
	noErr(t, err)
	var docs int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM stock_docs WHERE fail_order_id=$1`, o.ID).Scan(&docs))
	if docs != 0 {
		t.Fatalf("no stock kept, %d wastes", docs)
	}
}
