package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 店铺统计 · 报损 and 送失败 (docs/FAIL_WASTE_STATS_DESIGN.md §4.2, §4.3,
// rules TJ1, TJ2): three failed deliveries and two wastes of the SB shop,
// worked by hand.
//
//   - A: 珍珠奶茶 × 2 + 瓶装水 × 2, couldn't reach the customer, closed
//     with one bottle put back: a waste of 66.00 (SB-S8), 3 portions wasted,
//     1 back, the customer's side.
//   - B: 瓶装水 × 1, the address not found, sent again and delivered.
//   - C: 瓶装水 × 1, refused, still waiting for the store.
//   - milk spilled, 100 ml at 0.10 = 10.00 (a waste); a staff meal of 50 ml
//     = 5.00 (not a waste: listed apart, TJ2).
//
// 损耗合计 = 66.00 + 10.00 = 76.00; 3 failed deliveries of 3 orders out, 1
// delivered, 1 closed (the customer's side), 1 waiting; nothing kept.
func TestStoreStatsWasteAndFailed(t *testing.T) {
	s := newSBShop(t)
	water := s.withWater(t)
	ctx, a := context.Background(), mapsOn()

	oa := cashOrder(t, s.gzShop, 0, app.StaffLine{ItemID: s.tea, Qty: 2}, app.StaffLine{ItemID: water, Qty: 2})
	oa = s.failed(t, oa, "unreachable")
	in := closeIn("unreachable", 0, i64(0))
	in.Back = []app.FailBackLine{{ItemID: failLine(t, oa, "瓶装水"), PutBack: 1}}
	oa, err := a.CloseFailed(ctx, oa.ID, in, s.staff)
	noErr(t, err)
	checked(t, "TJ A closed", oa.ID)

	ob := cashOrder(t, s.gzShop, 0, app.StaffLine{ItemID: water, Qty: 1})
	ob = s.failed(t, ob, "address")
	ob, err = a.Redeliver(ctx, ob.ID, s.rider1, s.staff)
	noErr(t, err)
	_, err = checkedPickup(a, ctx, ob.Delivery.ID, s.rider1)
	noErr(t, err)
	ob, err = a.RiderDeliver(ctx, ob.Delivery.ID, s.rider1, ob.Totals.Total)
	noErr(t, err)
	checked(t, "TJ B delivered", ob.ID)

	oc := cashOrder(t, s.gzShop, 0, app.StaffLine{ItemID: water, Qty: 1})
	oc = s.failed(t, oc, "refused")

	reason := func(code string) int64 {
		var id int64
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT r.id FROM waste_reasons r JOIN branches b ON b.merchant_id = r.merchant_id
			WHERE b.id=$1 AND r.code=$2`, s.branchID, code).Scan(&id))
		return id
	}
	for _, x := range []struct {
		code string
		ml   int64
	}{{"spilled", 100}, {"staff_meal", 50}} {
		_, err := a.CreateWaste(ctx, nil, s.branchID, app.WasteInput{ReasonID: reason(x.code),
			Lines: []app.WasteLineInput{{StockItemID: s.stock["milk"], UnitQty: x.ml * milli}}}, uniq("k"), s.staff)
		noErr(t, err)
	}
	s.stockClean(t, "TJ wastes")

	// the store's yesterday to tomorrow: a run over midnight stays inside
	var tz, currency string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT timezone, currency FROM branches WHERE id=$1`, s.branchID).Scan(&tz, &currency))
	loc, _ := time.LoadLocation(tz)
	today := time.Now().In(loc)
	from, to := today.AddDate(0, 0, -1).Format("2006-01-02"), today.AddDate(0, 0, 1).Format("2006-01-02")

	w, err := a.StoreWasteStats(ctx, nil, s.branchID, "custom", from, to)
	noErr(t, err)
	if !w.Stock || !w.Costs || w.Period.Days != 3 || len(w.Days) != 3 || w.Period.Currency != currency {
		t.Fatalf("TJ the period: %+v, %d days", w.Period, len(w.Days))
	}
	if got64(w.Total) != 7600 || got64(w.PrevTotal) != 0 || got64(w.Other) != 500 {
		t.Fatalf("TJ2 lost %v (before %v), not counted %v; hand-worked 66.00 + 10.00 = 76.00, 0, 5.00", got64(w.Total), got64(w.PrevTotal), got64(w.Other))
	}
	if w.Fail.N != 1 || w.Fail.Wasted != 3 || w.Fail.Back != 1 || got64(w.Fail.Amount) != 6600 || w.Fail.Customer != 1 || w.Fail.Store != 0 {
		t.Fatalf("送失败带回 %+v; hand-worked 1 waste, 3 wasted, 1 back, 66.00, the customer's side", w.Fail)
	}
	if w.Voids.N != 0 || got64(w.Voids.Amount) != 0 {
		t.Fatalf("voids %+v", w.Voids)
	}
	byReason := map[string][2]int64{}
	for _, x := range w.Reasons {
		byReason[x.Reason.Code] = [2]int64{int64(x.N), got64(x.Amount)}
	}
	if len(w.Reasons) != 2 || byReason["failed_delivery"] != [2]int64{1, 6600} || byReason["spilled"] != [2]int64{1, 1000} ||
		w.Reasons[0].Reason.Code != "failed_delivery" {
		t.Fatalf("by reason %v", byReason)
	}
	if len(w.Others) != 1 || w.Others[0].Reason.Code != "staff_meal" || w.Others[0].N != 1 || got64(w.Others[0].Amount) != 500 {
		t.Fatalf("not counted %+v", w.Others)
	}
	var day app.StatsWasteDay
	for _, d := range w.Days {
		if d.Docs != 0 || d.Fail != 0 {
			day = d
		}
	}
	if day.Day != today.Format("2006-01-02") || day.Docs != 1000 || day.Fail != 6600 || day.Void != 0 || day.Transit != 0 {
		t.Fatalf("each day %+v; hand-worked today 10.00 of wastes, 66.00 of failed deliveries", w.Days)
	}
	// milk 400 + 100 ml 50.00, pearl 100 g 12.00, cups 2 6.00, water 1 6.00, the bag 2.00
	items := []struct {
		name     string
		qty, amt int64
	}{{"sb-milk", 500 * milli, 5000}, {"sb-pearl", 100 * milli, 1200}, {"sb-cup", 2 * milli, 600}, {"sb-water", milli, 600}, {"sb-bag", milli, 200}}
	if len(w.Items) != len(items) {
		t.Fatalf("by stock item %+v", w.Items)
	}
	for i, x := range items {
		if got := w.Items[i]; got.Name != x.name || got.Qty != x.qty || got64(got.Amount) != x.amt {
			t.Fatalf("stock item %d: %+v, hand-worked %+v", i, got, x)
		}
	}
	if len(w.People) != 1 || w.People[0].N != 2 || got64(w.People[0].Amount) != 7600 {
		t.Fatalf("by person %+v; the desk wrote both, 76.00", w.People)
	}
	if w.Goods != nil {
		t.Fatal("a store keeping stock has no goods at their price")
	}
	// the reason's row opened: its waste
	docs, err := a.StoreWasteDocs(ctx, nil, s.branchID, reason("failed_delivery"), "custom", from, to)
	noErr(t, err)
	if len(docs.Wastes) != 1 || docs.Wastes[0].Order == nil || docs.Wastes[0].Order.ID != oa.ID || got64(docs.Wastes[0].Total) != 6600 {
		t.Fatalf("the wastes of 送失败带回 %+v", docs.Wastes)
	}
	// the days before have none of it (TJ1)
	before := today.AddDate(0, 0, -4).Format("2006-01-02")
	w0, err := a.StoreWasteStats(ctx, nil, s.branchID, "custom", before, before)
	noErr(t, err)
	if got64(w0.Total) != 0 || len(w0.Reasons) != 0 || w0.Fail.N != 0 {
		t.Fatalf("days before: %+v", w0)
	}

	f, err := a.StoreFailedStats(ctx, nil, s.branchID, "custom", from, to)
	noErr(t, err)
	if f.Fails != 3 || f.Orders != 3 || f.PrevFails != 0 || f.Out != 3 {
		t.Fatalf("送失败 %d of %d orders (before %d), %d out; hand-worked 3, 3, 0, 3", f.Fails, f.Orders, f.PrevFails, f.Out)
	}
	if f.Delivered != 1 || f.Closed != 1 || f.ClosedCustomer != 1 || f.ClosedStore != 0 || f.Again != 0 || f.Open != 1 {
		t.Fatalf("what became of them %+v", f)
	}
	if !f.Money || got64(f.Kept) != 0 || got64(f.GaveBack) != 0 || got64(f.Wasted) != 6600 {
		t.Fatalf("the closes' money: kept %v, given back %v, wasted %v; hand-worked 0, 0, 66.00", got64(f.Kept), got64(f.GaveBack), got64(f.Wasted))
	}
	codes := map[string]int{}
	for _, x := range f.Reasons {
		codes[x.Code] = x.N
	}
	if len(codes) != 3 || codes["unreachable"] != 1 || codes["address"] != 1 || codes["refused"] != 1 {
		t.Fatalf("by reason %v", codes)
	}
	if len(f.Who) != 1 || f.Who[0].Kind != "rider" || f.Who[0].Fails != 3 || f.Who[0].Out != 3 {
		t.Fatalf("by rider %+v; Rommel failed 3 of the 3 he took out", f.Who)
	}
	if len(f.Rows) != 3 {
		t.Fatalf("each one %+v", f.Rows)
	}
	results := map[int64]app.StatsFailRow{}
	for _, r := range f.Rows {
		results[r.OrderID] = r
	}
	if r := results[oa.ID]; r.Result != "closed" || r.Fault != "customer" || got64(r.Kept) != 0 || r.WasteNo == "" || got64(r.Waste) != 6600 ||
		r.Closed == nil || *r.Closed != "unreachable" {
		t.Fatalf("A %+v", r)
	}
	if r := results[ob.ID]; r.Result != "delivered" || r.Fault != "" || r.WasteID != nil || r.Code != "address" {
		t.Fatalf("B %+v", r)
	}
	if r := results[oc.ID]; r.Result != "open" || r.Code != "refused" {
		t.Fatalf("C %+v", r)
	}
	checked(t, "TJ C waiting", oc.ID)
}

// got64 is an amount shown, -1 when left out.
func got64(p *int64) int64 {
	if p == nil {
		return -1
	}
	return *p
}
