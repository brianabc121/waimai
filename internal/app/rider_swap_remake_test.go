package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 店里重做 (docs/RIDER_SWAP_DESIGN.md §4.9, rule JJ6, sample JJ-S4): the
// food of an order the rider who broke down carries was spoiled, the store
// makes it again. The hand-worked figures are in the comments and the
// messages; none is copied from what the program printed.

// remakeWasteOf is the waste of 换骑手重做 written for the order (one at most).
func remakeWasteOf(t *testing.T, branchID int64, o *app.Order) *app.Waste {
	t.Helper()
	l, err := mapsOn().StockWastes(context.Background(), nil, branchID, false)
	noErr(t, err)
	var w *app.Waste
	for i := range l.Wastes {
		if s := l.Wastes[i].Swap; s != nil && s.OrderID == o.ID {
			if w != nil {
				t.Fatalf("two wastes of %s made again", o.PublicNo)
			}
			w = &l.Wastes[i]
		}
	}
	return w
}

// remade checks an order made again is back in the kitchen as when it was
// accepted: no rider, what is made to be made again (what is not, a bottle,
// stays ready: then it waits to be packed), its money as it was.
func remade(t *testing.T, o *app.Order, total int64, pay string) {
	t.Helper()
	packing := "ready_to_pack"
	for _, it := range o.Items {
		want := "ready"
		if it.NeedsPrep {
			want, packing = "pending", "waiting_items"
		}
		if it.PrepStatus != want {
			t.Fatalf("%s made again: %s is %s, not %s", o.PublicNo, it.Name, it.PrepStatus, want)
		}
	}
	if o.FulfillmentStatus != "none" || o.PackingStatus != packing || o.Delivery != nil || o.HandedOffAt != nil ||
		o.TicketPrintedAt != nil {
		t.Fatalf("%s made again: %s %s rider %v; back in the kitchen (%s), no rider, no ticket", o.PublicNo, o.FulfillmentStatus,
			o.PackingStatus, o.Delivery, packing)
	}
	if o.Totals.Total != total || o.PaymentStatus != pay {
		t.Fatalf("%s made again: %d %s; hand-worked %d %s, no money moves (JJ1)", o.PublicNo, o.Totals.Total, o.PaymentStatus, total, pay)
	}
	if o.Swap == nil || o.Swap.Mode != "remake" || o.Swap.Status != "done" {
		t.Fatalf("%s made again: its change of rider %+v", o.PublicNo, o.Swap)
	}
}

// JJ-S4 (JJ6, KC4): D, two 珍珠奶茶 paid by GCash when ordered, 165.50 × 2 +
// 49.00 = 380.00; it took 29.00 × 2 + 2.00 (the bag) = 60.00 of stock. Jun
// (rider1) breaks down on the way and the tea spilled: the store makes it
// again. The portion Jun carries is wasted, on a waste of 换骑手重做 of
// 60.00 (milk 400 ml 40.00, pearl 100 g 12.00, cup 2 6.00, bag 1 2.00, all
// at the average cost they came in at); the order's own take stays 60.00:
// the book is 60.00 + 60.00 = 120.00 down, the order's stock 120.00 of which
// 60.00 wasted. 380.00 still paid, the takings 380.00 once; no change, none
// given. Rommel (rider2) takes it from the store when made and delivers it.
func TestPricingSampleJJS4_Remake(t *testing.T) {
	s := newSBShop(t)
	ctx, a := context.Background(), mapsOn()
	moneyKey(t, s.branchID, 100000) // someone listens: the events are written
	// the kitchen makes the tea: made again it waits for the kitchen
	_, err := a.DB.Exec(ctx, `UPDATE menu_items SET needs_prep=true WHERE id=$1`, s.tea)
	noErr(t, err)
	_, amt0 := s.stockBook(t)
	o := told(t, s.staffOrder(t, s.cbd(), s.gcash, app.StaffLine{ItemID: s.tea, Qty: 2}))
	if o.Totals.Total != 38000 || o.PaymentStatus != "paid" {
		t.Fatalf("JJ-S4 D: %d %s; hand-worked 165.50 × 2 + 49.00 = 380.00 paid", o.Totals.Total, o.PaymentStatus)
	}
	if _, amt := stockOf(t, o.ID, "sale"); amt != -6000 {
		t.Fatalf("JJ-S4 D took %d of stock; hand-worked 29.00 × 2 + 2.00 = 60.00", -amt)
	}
	checked(t, "JJ-S4 placed", o.ID)
	r0 := s.recon(t)
	o = s.packed(t, o)
	for _, id := range []int64{s.rider1, s.rider2} {
		_, err := a.SetDuty(ctx, id, true, "")
		noErr(t, err)
	}
	_, err = a.BatchAssign(ctx, s.branchID, uniq("k"), app.DispatchAssign{RiderID: s.rider1, Orders: []app.DispatchPick{{ID: o.ID}}}, s.staff)
	noErr(t, err)
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	o, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	checked(t, "JJ-S4 on the way", o.ID)
	meet := s.at(0, 1500)
	tr, err := a.ReportTrouble(ctx, s.rider1, uniq("k"), app.TroubleInput{Kind: "vehicle", Food: "damaged", Lat: &meet[0], Lng: &meet[1]})
	noErr(t, err)
	opts, err := a.SwapOptions(ctx, s.branchID, s.rider1, nil)
	noErr(t, err)
	if len(opts.Orders) != 1 || !opts.Orders[0].Remake {
		t.Fatalf("JJ-S4 the sheet %+v; D can be made again", opts.Orders)
	}

	// made again: the rider throws the spilled tea away there
	tr, err = a.ArrangeSwap(ctx, s.branchID, s.rider1, uniq("k"), app.SwapArrange{TroubleID: tr.ID, MeetLat: &meet[0], MeetLng: &meet[1],
		Tell: true, Orders: []app.SwapPlan{{OrderID: o.ID, Mode: "remake", Old: "toss"}}}, s.staff)
	noErr(t, err)
	if tr.Status != "done" || len(tr.Carried) != 0 {
		t.Fatalf("JJ-S4 the breakdown %s carrying %v; dealt with, Jun carries nothing", tr.Status, tr.Carried)
	}
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	remade(t, o, 38000, "paid")
	checked(t, "JJ-S4 made again", o.ID)
	if sw := swapOf(t, tr, o.ID); sw.RemakeOld != "toss" || sw.WasteNo == "" || sw.ToRiderID != 0 {
		t.Fatalf("JJ-S4 D's record %+v; thrown away, on a waste, no rider yet", sw)
	}
	w := remakeWasteOf(t, s.branchID, o)
	if w == nil || w.Status != "posted" || w.Reason.Code != "swap_remake" || w.Total == nil || *w.Total != 6000 ||
		w.Swap.No != o.PublicNo || w.Swap.Old != "toss" || len(w.Goods) != 1 || w.Goods[0].Name != "珍珠奶茶" || w.Goods[0].Qty != 2 {
		t.Fatalf("JJ-S4 the waste %+v; 换骑手重做, 60.00, two 珍珠奶茶 thrown away", w)
	}
	want := map[int64][2]int64{s.stock["milk"]: {400 * milli, 4000}, s.stock["pearl"]: {100 * milli, 1200},
		s.stock["cup"]: {2 * milli, 600}, s.stock["bag"]: {milli, 200}}
	if len(w.Lines) != len(want) {
		t.Fatalf("JJ-S4 the waste's lines %+v", w.Lines)
	}
	for _, l := range w.Lines {
		if x := want[l.StockItemID]; l.Qty != x[0] || l.Amount == nil || *l.Amount != x[1] {
			t.Fatalf("JJ-S4 the waste's %s: %d %v; hand-worked %d, %d", l.Name, l.Qty, l.Amount, x[0], x[1])
		}
	}
	if _, amt := stockOf(t, o.ID, "sale"); amt != -6000 {
		t.Fatalf("JJ-S4 D's own take now %d; hand-worked still 60.00", -amt)
	}
	if _, amt := s.stockBook(t); amt != amt0-12000 {
		t.Fatalf("JJ-S4 the book %d → %d; hand-worked 60.00 + 60.00 = 120.00 down", amt0, amt)
	}
	s.stockClean(t, "JJ-S4 made again")
	rep, err := a.WasteReport(ctx, nil, s.branchID, time.Now())
	noErr(t, err)
	found := false
	for _, x := range rep.Reasons {
		if x.Reason.Code == "swap_remake" {
			found = x.N == 1 && x.Amount != nil && *x.Amount == 6000
		}
	}
	if !found {
		t.Fatalf("JJ-S4 the waste report %+v; 换骑手重做 one waste, 60.00", rep.Reasons)
	}
	if r := s.recon(t); r.Total != r0.Total || r.Cash.Expected != r0.Cash.Expected {
		t.Fatalf("JJ-S4 made again: takings %d → %d, drawer %d → %d; hand-worked no change", r0.Total, r.Total, r0.Cash.Expected, r.Cash.Expected)
	}
	if k, args := orderMessage(t, o.ID); k != "order.rider_swap_remake" || args["trouble"] != "vehicle" || args["time"] == "" {
		t.Fatalf("JJ-S4 the customer was told %s %v", k, args)
	}
	var mode, from string
	noErr(t, a.DB.QueryRow(ctx, `SELECT previous->>'mode', previous->>'from_rider_id' FROM open_events
		WHERE type='order.rider_swapped' AND object_id=$1`, o.ID).Scan(&mode, &from))
	if mode != "remake" || from != itoa(s.rider1) {
		t.Fatalf("JJ-S4 order.rider_swapped: %s from %s", mode, from)
	}

	// made, packed with a new ticket, out with Rommel from the store: no change
	o = s.packed(t, o)
	_, err = a.BatchAssign(ctx, s.branchID, uniq("k"), app.DispatchAssign{RiderID: s.rider2, Orders: []app.DispatchPick{{ID: o.ID}}}, s.staff)
	noErr(t, err)
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	if o.Delivery.Change != 0 {
		t.Fatalf("JJ-S4 change %d; paid, none", o.Delivery.Change)
	}
	checked(t, "JJ-S4 sent again", o.ID)
	o, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider2)
	noErr(t, err)
	o, err = a.RiderDeliverChecked(ctx, o.Delivery.ID, s.rider2, 0, nil, 0)
	noErr(t, err)
	checked(t, "JJ-S4 delivered", o.ID)
	if r := s.recon(t); r.Total != r0.Total || r.Cash.Expected != r0.Cash.Expected || o.Totals.Total != 38000 {
		t.Fatalf("JJ-S4 delivered: takings %d → %d, drawer %d → %d, D %d; hand-worked 380.00 once", r0.Total, r.Total,
			r0.Cash.Expected, r.Cash.Expected, o.Totals.Total)
	}
	if _, amt := s.stockBook(t); amt != amt0-12000 {
		t.Fatalf("JJ-S4 the book %d → %d; hand-worked 120.00 down, nothing more taken when sent again", amt0, amt)
	}
	s.stockClean(t, "JJ-S4 delivered")

	// the day's deliveries: D changed rider (made again), Jun broke down
	l, err := a.DispatchDelivered(ctx, s.branchID, "", "swapped")
	noErr(t, err)
	if l.Swapped != 1 || len(l.Orders) != 1 || l.Orders[0].OrderID != o.ID || len(l.Orders[0].Swaps) != 1 ||
		l.Orders[0].Swaps[0] != "remake" || l.Orders[0].Rider == "" || l.Orders[0].SwapFrom == "" {
		t.Fatalf("JJ-S4 delivered today %+v", l)
	}
	walletClean(t)
}

// Made again with change at the door (JJ6, PS8, PS9; the figures of JJ-S1's
// trip): B is handed to Rommel on the road, C (248.00, 148.00 at the door,
// 352.00 of change) is made again and Jun brings his portion back. Jun's
// 352.00 for C is his to hand in at once: 380.00 + 120.00 + 352.00 =
// 852.00. C made again goes out with Rommel from the store, given its
// change anew, 352.00. Rommel takes 148.00 and hands in 500.00. The day's
// drawer −472.00 + 852.00 − 352.00 + 500.00 = +528.00 = 380.00 + 148.00
// taken, as JJ-S3: making it again moves no money. The store keeps no
// stock: no waste.
func TestRiderSwapRemakeChange(t *testing.T) {
	f := newJJTrip(t)
	g := f.gzShop
	ctx, a := context.Background(), mapsOn()
	tr := f.trouble(t)
	// what the sheet takes
	for _, p := range []app.SwapPlan{{OrderID: f.c.ID, Mode: "remake", RiderID: f.rider2}, {OrderID: f.c.ID, Mode: "remake", Old: "lost"},
		{OrderID: f.c.ID, Mode: "meet", RiderID: f.rider2, Old: "toss"}, {OrderID: f.c.ID, Mode: "back", Old: "bring"}} {
		_, err := a.ArrangeSwap(ctx, g.branchID, f.rider1, uniq("k"), app.SwapArrange{TroubleID: tr.ID, MeetLat: &f.meet[0],
			MeetLng: &f.meet[1], Orders: []app.SwapPlan{p}}, g.staff)
		wantCode(t, err, "VALIDATION")
	}
	tr, err := a.ArrangeSwap(ctx, g.branchID, f.rider1, uniq("k"), app.SwapArrange{TroubleID: tr.ID, MeetLat: &f.meet[0],
		MeetLng: &f.meet[1], Orders: []app.SwapPlan{
			{OrderID: f.b.ID, Mode: "meet", RiderID: f.rider2},
			{OrderID: f.c.ID, Mode: "remake"}}}, g.staff)
	noErr(t, err)
	if s := swapOf(t, tr, f.c.ID); s.Mode != "remake" || s.RemakeOld != "bring" || s.WasteNo != "" {
		t.Fatalf("C's record %+v; brought back by default, no stock kept: no waste", s)
	}
	c, err := a.GetOrder(ctx, f.c.ID)
	noErr(t, err)
	remade(t, c, 24800, "unpaid")
	if c.Due != 14800 || c.CreditPaid != 10000 {
		t.Fatalf("C made again: due %d balance %d; hand-worked 148.00 at the door, 100.00 of balance kept", c.Due, c.CreditPaid)
	}
	checked(t, "remake C made again", c.ID)
	if h := g.held(t, f.rider1); h.Owed != 38000 || h.Float != 47200 || h.FloatBack != 47200 || h.Held != 85200 {
		t.Fatalf("Jun %+v; hand-worked 380.00 + 120.00 + 352.00 = 852.00 to hand in", h)
	}
	f.take(t, swapOf(t, tr, f.b.ID), false)
	checked(t, "remake B taken over", f.b.ID)
	_, err = a.HandIn(ctx, g.branchID, f.rider1, uniq("k"), app.HandInInput{Returned: 85200}, g.staff)
	noErr(t, err)

	// made, packed, out with Rommel: its change anew
	c = g.packed(t, c)
	_, err = a.BatchAssign(ctx, g.branchID, uniq("k"), app.DispatchAssign{RiderID: f.rider2, Orders: []app.DispatchPick{{ID: c.ID}}}, g.staff)
	noErr(t, err)
	c, err = a.GetOrder(ctx, c.ID)
	noErr(t, err)
	if c.Delivery.Change != 35200 || c.Totals.DeliveryFee != 4900 {
		t.Fatalf("C again: change %d fee %d; hand-worked its change anew 352.00, one fee of 49.00", c.Delivery.Change, c.Totals.DeliveryFee)
	}
	checked(t, "remake C sent again", c.ID)
	c, err = checkedPickup(a, ctx, c.Delivery.ID, f.rider2)
	noErr(t, err)
	_, err = a.RiderDeliverChecked(ctx, c.Delivery.ID, f.rider2, 14800, nil, 14800)
	noErr(t, err)
	b, err := a.GetOrder(ctx, f.b.ID)
	noErr(t, err)
	_, err = a.RiderDeliverChecked(ctx, b.Delivery.ID, f.rider2, 0, nil, 0)
	noErr(t, err)
	for _, o := range []*app.Order{f.b, f.c} {
		checked(t, "remake delivered", o.ID)
	}
	_, err = a.HandIn(ctx, g.branchID, f.rider2, uniq("k"), app.HandInInput{Returned: 50000}, g.staff)
	noErr(t, err)
	r := g.recon(t)
	if r.Cash.FloatOut != 82400 || r.Cash.FloatIn != 82400 || r.Cash.Expected != f.r0.Cash.Expected+52800 {
		t.Fatalf("the day: out %d in %d expected %d (was %d); hand-worked −472.00 + 852.00 − 352.00 + 500.00 = +528.00",
			r.Cash.FloatOut, r.Cash.FloatIn, r.Cash.Expected, f.r0.Cash.Expected)
	}
	if creditAt(t, f.cust, g.branchID) != 0 {
		t.Fatal("C's balance moved")
	}
	// Jun's trip lost C; the day's list marks B (taken over) and C (made again)
	l, err := a.DispatchDelivered(ctx, g.branchID, "", "")
	noErr(t, err)
	modes := map[int64]string{}
	for _, x := range l.Orders {
		if len(x.Swaps) > 0 {
			modes[x.OrderID] = x.Swaps[0]
		}
	}
	if l.Swapped != 2 || modes[f.b.ID] != "meet" || modes[f.c.ID] != "remake" || l.Total < 3 {
		t.Fatalf("delivered today: %d changed rider %v of %d", l.Swapped, modes, l.Total)
	}
	if _, err := a.DispatchDelivered(ctx, g.branchID, "22-12-2026", ""); err == nil {
		t.Fatal("a day not YYYY-MM-DD was taken")
	}
	walletClean(t)
}
