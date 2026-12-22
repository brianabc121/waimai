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
	// 概况: the loss is TJ2's 76.00 and the 3 orders that failed; the
	// takings are the takings page's (TJ3)
	ov, err := a.StoreOverview(ctx, nil, s.branchID, "custom", from, to)
	noErr(t, err)
	rec, err := a.Reconciliation(ctx, s.branchID, nil, from, to)
	noErr(t, err)
	if !ov.Stock || got64(ov.Lost) != 7600 || ov.FailOrders != 3 || ov.Count != rec.Count || got64(ov.Total) != rec.Total ||
		got64(ov.Refunds) != rec.Refunds.Total {
		t.Fatalf("TJ overview: lost %v, failed %d, %d orders %v; the takings page %d/%d", got64(ov.Lost), ov.FailOrders, ov.Count,
			got64(ov.Total), rec.Count, rec.Total)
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

// 店铺统计 · 概况 (docs/FAIL_WASTE_STATS_DESIGN.md §4.4, rule TJ3): store T
// of a chain, no tax and no fees, worked by hand.
//
//   - O1, a table: water × 2 at 30.00 + tea × 1 at 69.00 = 129.00 in cash,
//     paid today.
//   - O2, a pickup: tea × 2 = 138.00, picked up and paid; its payment moved
//     to yesterday.
//   - O3, a pickup of a water not picked up: not paid, not counted.
//
// Today: 129.00 from 1 order against yesterday's 138.00 from 1. Yesterday
// and today: 267.00 from 2, 133.50 an order; the days 138.00 and 129.00;
// dine-in 129.00, pickup 138.00; tea 3 portions 207.00, water 2 portions
// 60.00. Each is what the takings page and the head office's sales report
// give for T (TJ3).
func TestStoreStatsOverview(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	tt := c.branchID
	_, err := a.SaveSettings(ctx, tt, app.SettingsInput{Name: uniq("T"), AcceptTimeoutMinutes: 10, PickupEnabled: true, DeliveryEnabled: true,
		OpenTime: "00:00", CloseTime: "00:00"})
	noErr(t, err)

	tbl, err := a.SaveTable(ctx, tt, 0, app.TableInput{Name: "TJ1", Active: true})
	noErr(t, err)
	bill, err := a.OpenTable(ctx, tbl, 1, nil, c.staff)
	noErr(t, err)
	bill, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: c.water, Qty: 2},
		app.QuoteLineInput{ItemID: c.tea, Qty: 1}), c.staff)
	noErr(t, err)
	bill = finishKitchen(t, bill)
	bill, err = a.CloseTable(ctx, bill.SessionID, app.CloseInput{PayType: "cash", AmountReceived: bill.Order.Totals.Total,
		ExpectedManifest: bill.Order.ManifestVersion}, c.staff)
	noErr(t, err)
	o1 := bill.Order
	checked(t, "TJ3 O1 桌", o1.ID)
	pickup := func(done bool, lines ...app.QuoteLineInput) *app.Order {
		t.Helper()
		q, err := a.CreateQuote(ctx, c.slug, app.QuoteInput{ServiceType: "pickup", Items: lines}, "+639170000002")
		noErr(t, err)
		p, err := a.PlaceOrder(ctx, c.slug, "+639170000002", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Cy"})
		noErr(t, err)
		o, err := a.OrderByToken(ctx, p.AccessToken)
		noErr(t, err)
		if done {
			o = pickupDone(t, o)
		}
		checked(t, "TJ3 自取", o.ID)
		return o
	}
	o2 := pickup(true, app.QuoteLineInput{ItemID: c.tea, Qty: 2})
	o3 := pickup(false, app.QuoteLineInput{ItemID: c.water, Qty: 1})
	for _, x := range []struct {
		o    *app.Order
		want int64
	}{{o1, 12900}, {o2, 13800}, {o3, 3000}} {
		if x.o.Totals.Total != x.want {
			t.Fatalf("TJ3 order %d: %d, hand-worked %d", x.o.ID, x.o.Totals.Total, x.want)
		}
	}
	if o2.PaymentStatus != "paid" || o3.PaymentStatus == "paid" {
		t.Fatalf("TJ3 O2 paid, O3 not: %s %s", o2.PaymentStatus, o3.PaymentStatus)
	}
	_, err = a.DB.Exec(ctx, `UPDATE orders SET paid_at = paid_at - interval '1 day' WHERE id=$1`, o2.ID)
	noErr(t, err)

	b, err := a.BranchByID(ctx, tt)
	noErr(t, err)
	loc, _ := time.LoadLocation(b.Timezone)
	now := time.Now().In(loc)
	today, yesterday := now.Format(time.DateOnly), now.AddDate(0, 0, -1).Format(time.DateOnly)

	// today against yesterday
	v, err := a.StoreOverview(ctx, nil, tt, "custom", today, today)
	noErr(t, err)
	if !v.Money || v.Count != 1 || got64(v.Total) != 12900 || v.PrevCount != 1 || got64(v.PrevTotal) != 13800 || got64(v.Average) != 12900 ||
		v.Period.PrevFrom != yesterday || len(v.Days) != 1 {
		t.Fatalf("TJ3 today: %d orders %v, before %d %v, per order %v, %+v", v.Count, got64(v.Total), v.PrevCount, got64(v.PrevTotal),
			got64(v.Average), v.Period)
	}

	// yesterday and today
	v, err = a.StoreOverview(ctx, nil, tt, "custom", yesterday, today)
	noErr(t, err)
	if v.Count != 2 || got64(v.Total) != 26700 || got64(v.Average) != 13350 || got64(v.Refunds) != 0 || got64(v.Net) != 26700 {
		t.Fatalf("TJ3 two days: %d orders %v, per order %v, refunds %v, net %v", v.Count, got64(v.Total), got64(v.Average),
			got64(v.Refunds), got64(v.Net))
	}
	if len(v.Days) != 2 || v.Days[0].Key != yesterday || v.Days[0].Count != 1 || got64(v.Days[0].Amount) != 13800 ||
		v.Days[1].Key != today || v.Days[1].Count != 1 || got64(v.Days[1].Amount) != 12900 {
		t.Fatalf("TJ3 each day: %+v", v.Days)
	}
	if len(v.Serves) != 2 || v.Serves[0].Key != "dine_in" || got64(v.Serves[0].Amount) != 12900 || v.Serves[1].Key != "pickup" ||
		got64(v.Serves[1].Amount) != 13800 {
		t.Fatalf("TJ3 served: %+v", v.Serves)
	}
	if len(v.Channels) != 2 || v.Channels[0].Key != "dine_in" || v.Channels[1].Key != "pickup" || v.Channels[1].Count != 1 {
		t.Fatalf("TJ3 channels: %+v", v.Channels)
	}
	if len(v.Items) != 2 || v.Items[0].ItemID != c.tea || v.Items[0].Qty != 3 || got64(v.Items[0].Amount) != 20700 ||
		v.Items[1].ItemID != c.water || v.Items[1].Qty != 2 || got64(v.Items[1].Amount) != 6000 {
		t.Fatalf("TJ3 goods: %+v", v.Items)
	}
	if v.Stock || v.Lost != nil || v.FailOrders != 0 {
		t.Fatalf("TJ3 no stock, nothing failed: stock %v lost %v failed %d", v.Stock, v.Lost, v.FailOrders)
	}
	// the days, the ways served and the channels each add up to the takings
	for name, cells := range map[string][]app.StatsCell{"days": v.Days, "served": v.Serves, "channels": v.Channels} {
		var n int
		var sum int64
		for _, x := range cells {
			n += x.Count
			sum += got64(x.Amount)
		}
		if n != v.Count || sum != got64(v.Total) {
			t.Fatalf("TJ3 %s add up to %d/%d, not %d/%d", name, n, sum, v.Count, got64(v.Total))
		}
	}

	// TJ3: the takings page for these days, the head office's sales report for T
	r, err := a.Reconciliation(ctx, tt, nil, yesterday, today)
	noErr(t, err)
	rep, err := a.HQSalesOf(ctx, boss, 0, []int64{tt}, yesterday, today, "", 0)
	noErr(t, err)
	if len(rep.Stores) != 1 || r.Total != 26700 || r.Count != 2 || rep.Stores[0].Recon.Total != 26700 || rep.Stores[0].Recon.Count != 2 ||
		rep.Stores[0].Recon.Average() != got64(v.Average) {
		t.Fatalf("TJ3 the takings page %d/%d, the sales report %+v", r.Total, r.Count, rep.Stores)
	}
	var sum int64
	for _, d := range []string{yesterday, today} {
		day, err := a.Reconciliation(ctx, tt, nil, d, d)
		noErr(t, err)
		sum += day.Total
	}
	if sum != 26700 {
		t.Fatalf("TJ3 the takings page day by day: %d", sum)
	}

	// who may see the statistics but not reconcile: counts, no money
	mgr := &app.User{Roles: []app.BranchRole{{BranchID: tt, Role: "manager", Perms: []string{app.PermReportView}}}}
	v, err = a.StoreOverview(ctx, mgr, tt, "custom", yesterday, today)
	noErr(t, err)
	if v.Money || v.Count != 2 || v.Total != nil || v.PrevTotal != nil || v.Average != nil || v.Days[0].Amount != nil ||
		v.Days[0].Count != 1 || v.Items[0].Amount != nil || v.Items[0].Qty != 3 {
		t.Fatalf("TJ3 without money: %+v", v)
	}
	checked(t, "TJ3 O1 重放", o1.ID)
}
