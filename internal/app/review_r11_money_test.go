package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review R11 (main 21f1e0c), batch 1: money and cash. Every number below is
// worked by hand (docs/PRICING_CHECK.md §4).

// jobCash is what the courier's job of the order says it handed the store.
func jobCash(t *testing.T, orderID int64) int64 {
	t.Helper()
	var cash int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT cash FROM courier_jobs WHERE order_id=$1 ORDER BY id DESC LIMIT 1`,
		orderID).Scan(&cash))
	return cash
}

// PS-S15 (rules PS5, PS6, P1, GZ9; review 21f1e0c B34+B35-7): a fee typed
// after the outside courier left is handed over when it is delivered.
// E 251.00 + 49.00 = 300.00 cash on delivery: the courier hands over 300.00
// as it leaves; the address moves at a fee typed 80.00: 331.00, unpaid for
// 31.00 only; delivered, the courier hands over 31.00: paid, 331.00 in cash.
// K 159.00 + 49.00 = 208.00 paid by GCash, F 251.00 added: 459.00, the
// courier hands over 251.00; 80.00 typed on the way: 490.00, 31.00 more;
// delivered: GCash 208.00, cash 251.00 + 31.00 = 282.00.
// G as E, the courier called off after the fee was typed: 300.00 back to the
// courier, 331.00 at the door for the rider that takes it.
func TestPricingSamplePSS15_CourierFeeOnTheWay(t *testing.T) {
	g := newGZShop(t, nil)
	ctx, a := context.Background(), mapsOn()
	gcash := payPH(t, g.store)
	f := g.item(t, "f251", 25100)
	before := g.recon(t)

	oe := g.packed(t, g.staffOrder(t, g.cbd(), 0, app.StaffLine{ItemID: f, Qty: 1}))
	if oe.Totals.Total != 30000 || oe.PaymentStatus != "unpaid" || oe.Due != 30000 {
		t.Fatalf("E: %d %s due %d; hand-worked 251.00 + 49.00 = 300.00 unpaid", oe.Totals.Total, oe.PaymentStatus, oe.Due)
	}
	oe, err := withCourier(t, a, oe.ID, 30000, "Rico", 9000, g.staff)
	noErr(t, err)
	if oe.PaymentStatus != "paid" || oe.PayType != "cash" || jobCash(t, oe.ID) != 30000 {
		t.Fatalf("E handed: %s %s, the courier handed %d; hand-worked paid in cash, 300.00", oe.PaymentStatus, oe.PayType, jobCash(t, oe.ID))
	}
	checked(t, "PS-S15 E with the courier, paid", oe.ID)
	// on the way: the address moves at 80.00 typed, 31.00 more than was handed over
	oe, err = a.EditOrderDetails(ctx, oe.ID, "", moveIn(g.salcedoAt(), "Salcedo Tower", i64(8000)), g.staff)
	noErr(t, err)
	if oe.Totals.Total != 33100 || oe.Totals.DeliveryFee != 8000 || oe.PaymentStatus != "unpaid" || oe.Due != 3100 {
		t.Fatalf("E moved on the way: %d fee %d %s due %d; hand-worked 251.00 + 80.00 = 331.00, unpaid, 331.00 − 300.00 = 31.00 to hand over",
			oe.Totals.Total, oe.Totals.DeliveryFee, oe.PaymentStatus, oe.Due)
	}
	checked(t, "PS-S15 E, a fee typed on the way", oe.ID)
	oe, err = a.CourierDone(ctx, oe.ID, g.staff)
	noErr(t, err)
	if oe.FulfillmentStatus != "delivered" || oe.PaymentStatus != "paid" || oe.PayType != "cash" || oe.Totals.Total != 33100 ||
		jobCash(t, oe.ID) != 33100 {
		t.Fatalf("E delivered: %s %s %s %d, the courier handed %d; hand-worked paid in cash 331.00, 300.00 + 31.00 = 331.00 handed over",
			oe.FulfillmentStatus, oe.PaymentStatus, oe.PayType, oe.Totals.Total, jobCash(t, oe.ID))
	}
	if d := auditOf(t, oe.ID, "delivery.delivered"); d["courier"] != true || d["amount_collected"] != float64(3100) {
		t.Fatalf("the delivery's audit: %+v; a courier, 31.00 handed over", d)
	}
	if c := cashOf(t, g.branchID, oe.ID); c != nil {
		t.Fatalf("a rider's cash recorded for E: %+v", c)
	}
	checked(t, "PS-S15 E delivered by the courier", oe.ID)
	mid := g.recon(t)
	if mid.Total != before.Total+33100 || mid.Cash.Counter != before.Cash.Counter+33100 || mid.Cash.TopUp != before.Cash.TopUp ||
		mid.Cash.Expected != before.Cash.Expected+33100 {
		t.Fatalf("takings %d → %d, counter %d → %d, cash difference %d → %d, drawer %d → %d; hand-worked +331.00, +331.00, the same, +331.00",
			before.Total, mid.Total, before.Cash.Counter, mid.Cash.Counter, before.Cash.TopUp, mid.Cash.TopUp,
			before.Cash.Expected, mid.Cash.Expected)
	}

	// K: paid in advance, F added, the difference in cash as it leaves and again on the way
	ok := g.staffOrder(t, g.cbd(), gcash, app.StaffLine{ItemID: g.rice, Qty: 1})
	if ok.Totals.Total != 20800 || ok.PaymentStatus != "paid" {
		t.Fatalf("K: %d %s; hand-worked 159.00 + 49.00 = 208.00 paid", ok.Totals.Total, ok.PaymentStatus)
	}
	r, err := a.StaffAddon(ctx, ok.ID, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: f, Qty: 1}}}, g.staff)
	noErr(t, err)
	ok = g.packed(t, r.Order)
	if ok.Totals.Total != 45900 || ok.PaymentStatus != "unpaid" || ok.Due != 25100 {
		t.Fatalf("K with F: %d %s due %d; hand-worked 208.00 + 251.00 = 459.00, unpaid, 251.00 at the door", ok.Totals.Total,
			ok.PaymentStatus, ok.Due)
	}
	ok, err = withCourier(t, a, ok.ID, 25100, "Rico", 0, g.staff)
	noErr(t, err)
	checked(t, "PS-S15 K with the courier, paid", ok.ID)
	ok, err = a.EditOrderDetails(ctx, ok.ID, "", moveIn(g.salcedoAt(), "Salcedo Tower", i64(8000)), g.staff)
	noErr(t, err)
	if ok.Totals.Total != 49000 || ok.PaymentStatus != "unpaid" || ok.Due != 3100 || ok.PayType != "online" {
		t.Fatalf("K moved on the way: %d %s due %d %s; hand-worked 459.00 + 31.00 = 490.00, unpaid, 31.00 to hand over, GCash",
			ok.Totals.Total, ok.PaymentStatus, ok.Due, ok.PayType)
	}
	checked(t, "PS-S15 K, a fee typed on the way", ok.ID)
	ok, err = a.CourierDone(ctx, ok.ID, g.staff)
	noErr(t, err)
	if ok.PaymentStatus != "paid" || ok.PayType != "online" || ok.Totals.Total != 49000 || jobCash(t, ok.ID) != 28200 {
		t.Fatalf("K delivered: %s %s %d, the courier handed %d; hand-worked paid, GCash, 490.00, 251.00 + 31.00 = 282.00 in cash",
			ok.PaymentStatus, ok.PayType, ok.Totals.Total, jobCash(t, ok.ID))
	}
	checked(t, "PS-S15 K delivered by the courier", ok.ID)
	done := g.recon(t)
	if done.Total != mid.Total+49000 || reconRow(done, "online") != reconRow(mid, "online")+20800 ||
		done.Cash.TopUp != mid.Cash.TopUp+28200 || done.Cash.Counter != mid.Cash.Counter+28200 {
		t.Fatalf("takings %d → %d, GCash %d → %d, cash difference %d → %d, counter %d → %d; hand-worked +490.00, +208.00, +282.00, +282.00",
			mid.Total, done.Total, reconRow(mid, "online"), reconRow(done, "online"), mid.Cash.TopUp, done.Cash.TopUp,
			mid.Cash.Counter, done.Cash.Counter)
	}

	// G: the courier called off after the fee was typed has back the 300.00 it handed over
	og := g.packed(t, g.staffOrder(t, g.cbd(), 0, app.StaffLine{ItemID: f, Qty: 1}))
	og, err = withCourier(t, a, og.ID, 30000, "Ben", 0, g.staff)
	noErr(t, err)
	og, err = a.EditOrderDetails(ctx, og.ID, "", moveIn(g.salcedoAt(), "Salcedo Tower", i64(8000)), g.staff)
	noErr(t, err)
	checked(t, "PS-S15 G, a fee typed on the way", og.ID)
	og, err = a.CourierCancel(ctx, og.ID, nil, "", g.staff)
	noErr(t, err)
	if og.PaymentStatus != "unpaid" || og.PayType != "" || og.Totals.Total != 33100 || og.Due != 33100 || og.AmountReceived != nil {
		t.Fatalf("G back: %s pay %q %d due %d received %v; hand-worked unpaid, no way of paying, 331.00, 331.00 at the door, nothing received",
			og.PaymentStatus, og.PayType, og.Totals.Total, og.Due, og.AmountReceived)
	}
	if d := auditOf(t, og.ID, "courier.cancelled"); d["paid_back"] != float64(30000) {
		t.Fatalf("the audit of the courier called off: %+v; 300.00 back to the courier", d)
	}
	checked(t, "PS-S15 G back at the counter", og.ID)
	if r := g.recon(t); r.Total != done.Total || r.Cash.Counter != done.Cash.Counter {
		t.Fatalf("G back: takings %d → %d, counter %d → %d; hand-worked the same (G took nothing)", done.Total, r.Total,
			done.Cash.Counter, r.Cash.Counter)
	}
	og, err = a.AssignRider(ctx, og.ID, g.rider1, g.staff)
	noErr(t, err)
	og, err = checkedPickup(a, ctx, og.Delivery.ID, g.rider1)
	noErr(t, err)
	og, err = a.RiderDeliver(ctx, og.Delivery.ID, g.rider1, 33100)
	noErr(t, err)
	if og.PaymentStatus != "paid" || og.Totals.Total != 33100 {
		t.Fatalf("G delivered by the rider: %s %d; hand-worked paid 331.00", og.PaymentStatus, og.Totals.Total)
	}
	checked(t, "PS-S15 G delivered by the rider", og.ID)
}

// floatRows is how many rows of change the order has, by status.
func floatRows(t *testing.T, orderID int64, status string) int {
	t.Helper()
	var n int
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*) FROM rider_floats WHERE order_id=$1 AND status=$2`,
		orderID, status).Scan(&n))
	return n
}

// finishBack is what the desk says the rider on the road brings back.
func finishBack(t *testing.T, g *gzShop, riderID int64) int64 {
	t.Helper()
	b, err := mapsOn().Dispatch(context.Background(), g.branchID)
	noErr(t, err)
	return b.Finish[riderID].Back
}

// PS-S16 (rules PS8, PS9, PS10, LQ8; review 21f1e0c B34+B35-1, -2, -5): the
// change of an order is what was written down for it, no more.
// A 380.00 − 30.00 + 49.00 = 399.00 cash, the customer pays with 449.00:
// given to Rommel with no change typed 0, then 50.00 typed as he sets off:
// 50.00 out of the drawer in his name, 399.00 + 50.00 = 449.00 back.
// B 399.00, the customer pays with 500.00, given with 0 typed and on the
// road: no change was given, 399.00 back (not 500.00).
// C 399.00, the customer pays with 599.00: given with 200.00, taken back
// (200.00 in the drawer again), given again with 0 typed: no change, on the
// road 399.00 back (not 599.00).
func TestPricingSamplePSS16_ChangeWrittenDown(t *testing.T) {
	g := newLQShop(t)
	ctx, a := context.Background(), mapsOn()
	give := func(o *app.Order, was, change int64, handoff bool) *app.Order {
		t.Helper()
		l, err := a.BatchAssign(ctx, g.branchID, uniq("k"), app.DispatchAssign{RiderID: g.rider1, Handoff: handoff,
			Orders: []app.DispatchPick{{ID: o.ID, Was: was, Change: i64(change), Due: i64(39900), CheckDigits: tailOf(o)}}}, g.staff)
		noErr(t, err)
		return l[0]
	}
	r0 := g.recon(t)

	// A: the change typed the second time, the order his already
	oa := g.packed(t, cashOrder(t, g, 44900, app.StaffLine{ItemID: g.set, Qty: 1}))
	if oa.Totals.Total != 39900 || oa.Due != 39900 {
		t.Fatalf("A: %d due %d; hand-worked 380.00 − 30.00 + 49.00 = 399.00", oa.Totals.Total, oa.Due)
	}
	give(oa, 0, 0, false)
	if c, ok := g.board(t, oa.ID); !ok || c.Change != 5000 || c.Given || c.Back != 44900 {
		t.Fatalf("A given with none: %+v; hand-worked 449.00 − 399.00 = 50.00 still to give, 449.00 back", c)
	}
	if n := floatRows(t, oa.ID, "out"); n != 0 {
		t.Fatalf("A given with none has %d rows of change", n)
	}
	checked(t, "PS-S16 A given, no change", oa.ID)
	give(oa, g.rider1, 5000, false)
	// the same tap again as he sets off writes nothing more
	oa = give(oa, g.rider1, 5000, true)
	if n := floatRows(t, oa.ID, "out"); n != 1 {
		t.Fatalf("A: %d rows of change out; hand-worked 1, the 50.00 the desk handed over", n)
	}
	if c := g.held(t, g.rider1); c.Float != 5000 {
		t.Fatalf("Rommel holds %+v; hand-worked 50.00 of change", c)
	}
	if c, ok := g.board(t, oa.ID); !ok || c.Change != 5000 || !c.Given || c.Back != 44900 {
		t.Fatalf("A on the road: %+v; hand-worked 50.00 given, 399.00 + 50.00 = 449.00 back", c)
	}
	if r := g.recon(t); r.Cash.FloatOut != r0.Cash.FloatOut+5000 || r.Cash.Expected != r0.Cash.Expected-5000 {
		t.Fatalf("change out %d → %d, drawer %d → %d; hand-worked +50.00, −50.00", r0.Cash.FloatOut, r.Cash.FloatOut,
			r0.Cash.Expected, r.Cash.Expected)
	}
	checked(t, "PS-S16 A on the road with 50.00", oa.ID)
	if back := finishBack(t, g, g.rider1); back != 44900 {
		t.Fatalf("Rommel brings back %d; hand-worked 449.00", back)
	}
	oa, err := a.RiderDeliverChecked(ctx, oa.Delivery.ID, g.rider1, 39900, nil, 39900)
	noErr(t, err)
	checked(t, "PS-S16 A delivered", oa.ID)
	_, err = a.HandIn(ctx, g.branchID, g.rider1, uniq("k"), app.HandInInput{Returned: 44900}, g.staff)
	noErr(t, err)

	// B: none given, none to bring back
	ob := g.packed(t, cashOrder(t, g, 50000, app.StaffLine{ItemID: g.set, Qty: 1}))
	ob = give(ob, 0, 0, true)
	if n := floatRows(t, ob.ID, "out"); n != 0 {
		t.Fatalf("B has %d rows of change", n)
	}
	if c, ok := g.board(t, ob.ID); !ok || c.Change != 0 || c.Given || c.Guess || c.Back != 39900 {
		t.Fatalf("B on the road: %+v; hand-worked no change, 399.00 back", c)
	}
	if back := finishBack(t, g, g.rider1); back != 39900 {
		t.Fatalf("Rommel brings back %d; hand-worked 399.00 (none was given for B)", back)
	}
	checked(t, "PS-S16 B on the road, no change", ob.ID)
	ob, err = a.RiderDeliverChecked(ctx, ob.Delivery.ID, g.rider1, 39900, nil, 39900)
	noErr(t, err)
	checked(t, "PS-S16 B delivered", ob.ID)
	_, err = a.HandIn(ctx, g.branchID, g.rider1, uniq("k"), app.HandInInput{Returned: 39900}, g.staff)
	noErr(t, err)

	// C: the change that came back to the drawer is not his any more
	oc := g.packed(t, cashOrder(t, g, 59900, app.StaffLine{ItemID: g.set, Qty: 1}))
	give(oc, 0, 20000, false)
	if c := g.held(t, g.rider1); c.Float != 20000 {
		t.Fatalf("C given: %+v; hand-worked 200.00 of change", c)
	}
	oc, err = a.UnassignRider(ctx, oc.ID, g.staff)
	noErr(t, err)
	if floatRows(t, oc.ID, "returned") != 1 || g.held(t, g.rider1).Float != 0 {
		t.Fatalf("C taken back: %d rows returned, he holds %d; hand-worked the 200.00 back in the drawer",
			floatRows(t, oc.ID, "returned"), g.held(t, g.rider1).Float)
	}
	give(oc, 0, 0, false)
	oc, err = a.GetOrder(ctx, oc.ID)
	noErr(t, err)
	if oc.Delivery == nil || oc.Delivery.Change != 0 {
		t.Fatalf("C given again with none: the task says %+v; hand-worked no change", oc.Delivery)
	}
	tasks, err := a.RiderTasks(ctx, g.rider1)
	noErr(t, err)
	for _, o := range tasks {
		if o.ID == oc.ID && o.Delivery.Change != 0 {
			t.Fatalf("the rider's phone says %d of change for C; hand-worked none", o.Delivery.Change)
		}
	}
	if c, ok := g.board(t, oc.ID); !ok || c.Change != 20000 || c.Given || c.Back != 59900 {
		t.Fatalf("C at the store again: %+v; hand-worked 599.00 − 399.00 = 200.00 still to give", c)
	}
	oc, err = checkedPickup(a, ctx, oc.Delivery.ID, g.rider1)
	noErr(t, err)
	if c, ok := g.board(t, oc.ID); !ok || c.Change != 0 || c.Given || c.Back != 39900 {
		t.Fatalf("C on the road: %+v; hand-worked no change, 399.00 back", c)
	}
	if back := finishBack(t, g, g.rider1); back != 39900 {
		t.Fatalf("Rommel brings back %d; hand-worked 399.00 (C's 200.00 is in the drawer)", back)
	}
	checked(t, "PS-S16 C on the road, no change", oc.ID)
	oc, err = a.RiderDeliverChecked(ctx, oc.Delivery.ID, g.rider1, 39900, nil, 39900)
	noErr(t, err)
	checked(t, "PS-S16 C delivered", oc.ID)
	_, err = a.HandIn(ctx, g.branchID, g.rider1, uniq("k"), app.HandInInput{Returned: 39900}, g.staff)
	noErr(t, err)
	// the day: 50.00 out and back, 200.00 out and back, 3 × 399.00 taken
	if r := g.recon(t); r.Cash.FloatOut != r0.Cash.FloatOut+25000 || r.Cash.FloatIn != r0.Cash.FloatIn+25000 ||
		r.Cash.Expected != r0.Cash.Expected+119700 {
		t.Fatalf("change out %d → %d, back %d → %d, drawer %d → %d; hand-worked +250.00, +250.00, +1,197.00", r0.Cash.FloatOut,
			r.Cash.FloatOut, r0.Cash.FloatIn, r.Cash.FloatIn, r0.Cash.Expected, r.Cash.Expected)
	}
}

// S75 (review 21f1e0c B01-1, brian 2026-12-22): a table's promotion kept
// through the store's fault stays at least what was kept when a round is
// added, as an add-on to a delivery keeps it. Tax 12% in the prices,
// service 5%; 满300减30 at the table; chicken 169.00, tea 69.00, water 30.00.
//
//	round 1: chicken × 2 + tea = 407.00 − 30.00 = 377.00, service 18.85: 395.85
//	the kitchen is out of one chicken: 238.00, kept 30.00 × 238 ÷ 407 = 17.5429 → 17.54:
//	  220.46, service 11.023 → 11.02: 231.48
//	a water added: 268.00 < 300.00, at least the 17.54 kept: 250.46, service
//	  12.523 → 12.52: 262.98 (before: nothing off, 268.00 + 13.40 = 281.40,
//	  49.92 more for a water of 31.50)
//	a tea added: 337.00 ≥ 300.00, 30.00 off again: 307.00, service 15.35: 322.35
//	the guests send the tea back: 268.00 < 300.00, priced on what is left as
//	  before: 268.00 + 13.40 = 281.40
func TestPricingSampleS75_TableKeptPromotionAddRound(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `UPDATE menu_items SET dine_in_available = true WHERE branch_id=$1`, s.branchID)
	noErr(t, err)
	promo := s.promo(t, app.PromotionInput{Scope: "dine_in", Name: "满300减30", Kind: "amount_off", Threshold: 30000, Value: 3000})
	tbl, _ := s.table(t, "S75")
	bill, err := a.OpenTable(ctx, tbl, 2, nil, s.staff)
	noErr(t, err)
	want := func(step string, o *app.Order, total, off, promoID int64) {
		t.Helper()
		checked(t, step, o.ID)
		if o.Totals.Total != total || o.Totals.Discount != off || o.Totals.PromotionID != promoID {
			t.Fatalf("%s: total %d, %d off, promotion %d; hand-worked %d with %d off", step, o.Totals.Total, o.Totals.Discount,
				o.Totals.PromotionID, total, off)
		}
	}
	line := func(o *app.Order, name string) int64 {
		var id int64
		for _, it := range live(o) {
			if it.Name == name {
				id = it.ID
			}
		}
		return id
	}
	bill, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), batch(
		app.QuoteLineInput{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}}, app.QuoteLineInput{ItemID: s.tea, Qty: 1}), s.staff)
	noErr(t, err)
	want("S75 round 1", bill.Order, 39585, 3000, promo)
	r, err := a.VoidLine(ctx, line(bill.Order, "chicken"), app.VoidInput{Qty: 1, Reason: "卖完了", ReasonKind: "store"}, s.staff, true)
	noErr(t, err)
	want("S75 out of one chicken", r.Order, 23148, 1754, promo)
	bill, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: s.water, Qty: 1}), s.staff)
	noErr(t, err)
	want("S75 a water added", bill.Order, 26298, 1754, promo)
	bill, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: s.tea, Qty: 1}), s.staff)
	noErr(t, err)
	want("S75 a tea added", bill.Order, 32235, 3000, promo)
	var tea int64
	for _, it := range live(bill.Order) {
		if it.Name == "tea" {
			tea = it.ID // the last tea line
		}
	}
	r, err = a.VoidLine(ctx, tea, app.VoidInput{Qty: 1, Reason: "不要了", ReasonKind: "customer"}, s.staff, true)
	noErr(t, err)
	want("S75 the tea sent back", r.Order, 28140, 0, 0)
}

// S76 (review 21f1e0c B01-8): a table's promotion whose quota another table
// used up is gone from the bill at the next round, whatever the store did to
// its threshold since; the bill can be paid. Tax 12% in the prices, service
// 5%; 满100减10 at the table, 1 use in all; water 30.00.
//
//	tables A and B: water × 4 = 120.00 − 10.00 = 110.00, service 5.50: 115.50
//	B pays 115.50: the 1 use is taken. The store makes it 满300减10.
//	A adds a water: 150.00, the promotion is no longer offered: service 7.50:
//	  157.50 (before: still 10.00 off, 140.00 + 7.00 = 147.00, and paying
//	  failed every time)
func TestPricingSampleS76_TablePromotionQuotaGone(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `UPDATE menu_items SET dine_in_available = true WHERE branch_id=$1`, s.branchID)
	noErr(t, err)
	one := 1
	in := app.PromotionInput{Scope: "dine_in", Name: "满100减10", Kind: "amount_off", Threshold: 10000, Value: 1000, TotalQuota: &one}
	promo := s.promo(t, in)
	open := func(name string) *app.Bill {
		t.Helper()
		tbl, _ := s.table(t, name)
		bill, err := a.OpenTable(ctx, tbl, 2, nil, s.staff)
		noErr(t, err)
		bill, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: s.water, Qty: 4}), s.staff)
		noErr(t, err)
		if tt := bill.Order.Totals; tt.Total != 11550 || tt.Discount != 1000 || tt.PromotionID != promo {
			t.Fatalf("table %s: %+v; hand-worked 120.00 − 10.00 + 5.50 = 115.50", name, tt)
		}
		checked(t, "S76 table "+name, bill.Order.ID)
		return bill
	}
	pay := func(b *app.Bill, total int64) (*app.Bill, error) {
		return a.CloseTable(ctx, b.SessionID, app.CloseInput{ExpectedManifest: b.Order.ManifestVersion, ExpectedTotal: &total,
			PayType: "cash", AmountReceived: total}, s.staff)
	}
	ba, bb := open("S76A"), open("S76B")
	bb, err = pay(bb, 11550)
	noErr(t, err)
	checked(t, "S76 B paid", bb.Order.ID)
	in.Threshold = 30000
	_, err = a.SavePromotion(ctx, s.branchID, promo, in, s.staff)
	noErr(t, err)
	ba, err = a.AddBatch(ctx, ba.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: s.water, Qty: 1}), s.staff)
	noErr(t, err)
	if tt := ba.Order.Totals; tt.Total != 15750 || tt.Discount != 0 || tt.PromotionID != 0 {
		t.Fatalf("A with a water more: %+v; hand-worked 150.00 + 7.50 = 157.50, the promotion's 1 use is B's", tt)
	}
	checked(t, "S76 A, a water more", ba.Order.ID)
	ba, err = pay(ba, 15750)
	noErr(t, err)
	if ba.Order.PaymentStatus != "paid" || ba.Order.Totals.Total != 15750 {
		t.Fatalf("A paid: %s %d; hand-worked paid 157.50", ba.Order.PaymentStatus, ba.Order.Totals.Total)
	}
	checked(t, "S76 A paid", ba.Order.ID)
}

// Review 21f1e0c B37-3 (rule TJ2): a failed delivery closed for a reason the
// staff wrote themselves ("other") is a closed one too. A store without
// stock, rice 159.00: A 2 (unreachable), B 3 (other: 顾客搬走了), C 1 (the
// address). 3 closed; what came back: 3 orders, 2 + 3 + 1 = 6 portions,
// 318.00 + 477.00 + 159.00 = 954.00 (before: 2 closed, 2 orders, 3
// portions, 477.00: B was left out).
func TestReviewR11FailedClosedOther(t *testing.T) {
	g := newGZShop(t, nil)
	ctx, a := context.Background(), mapsOn()
	for _, c := range []struct {
		qty          int
		code, reason string
	}{{2, "unreachable", ""}, {3, "other", "顾客搬走了"}, {1, "address", ""}} {
		o := g.readyAndOut(t, cashOrder(t, g, 0, app.StaffLine{ItemID: g.rice, Qty: c.qty}))
		o, err := a.StaffFail(ctx, o.ID, app.FailInput{Code: c.code, Reason: c.reason}, g.staff)
		noErr(t, err)
		o, err = a.CloseFailed(ctx, o.ID, app.CloseFailInput{Code: c.code, Reason: c.reason, Fault: "customer", ExpectPaid: i64(0)}, g.staff)
		noErr(t, err)
		checked(t, "closed "+c.code, o.ID)
	}
	var tz string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, g.branchID).Scan(&tz))
	loc, _ := time.LoadLocation(tz)
	today := time.Now().In(loc)
	from, to := today.AddDate(0, 0, -1).Format("2006-01-02"), today.AddDate(0, 0, 1).Format("2006-01-02")
	f, err := a.StoreFailedStats(ctx, nil, g.branchID, "custom", from, to)
	noErr(t, err)
	if f.Fails != 3 || f.Orders != 3 || f.Closed != 3 || f.Delivered != 0 || f.Open != 0 || f.Again != 0 {
		t.Fatalf("what became of them: %d fails of %d orders, %d closed, %d delivered, %d waiting, %d out again; hand-worked 3, 3, 3, 0, 0, 0",
			f.Fails, f.Orders, f.Closed, f.Delivered, f.Open, f.Again)
	}
	w, err := a.StoreWasteStats(ctx, nil, g.branchID, "custom", from, to)
	noErr(t, err)
	if w.Goods == nil || w.Goods.FailOrders != 3 || w.Goods.FailPortions != 6 || w.Goods.FailValue == nil || *w.Goods.FailValue != 95400 {
		t.Fatalf("what came back: %+v; hand-worked 3 orders, 6 portions, 954.00", w.Goods)
	}
}

// JJ-S5 (rules JJ1, JJ3, PS9, LQ9; review 21f1e0c B37-2): the rider who
// broke down brings the orders to the door himself after the store sent
// another rider. The JJ-S1 trip: Jun holds 380.00 taken (A) and 472.00 of
// change (A 120.00, C 352.00); B 256.00 paid, C 148.00 at the door. Rommel
// sets off from the store for B and C with C's change anew, 352.00: 824.00
// out of the drawer. Jun delivers B and C on foot and takes 148.00: the two
// changes of rider are called off, the breakdown is done, and Rommel's
// 352.00 is his to hand in (before: 0.00 asked back until someone tapped
// "fixed"). Jun hands in 380.00 + 148.00 + 472.00 = 1,000.00, Rommel
// 352.00: the day's drawer −824.00 + 1,352.00 = +528.00 = 380.00 + 148.00.
func TestPricingSampleJJS5_DeliveredAfterAll(t *testing.T) {
	f := newJJTrip(t)
	g := f.gzShop
	ctx, a := context.Background(), mapsOn()
	tr := f.trouble(t)
	tr, err := a.ArrangeSwap(ctx, g.branchID, f.rider1, uniq("k"), app.SwapArrange{TroubleID: tr.ID, MeetLat: &f.meet[0],
		MeetLng: &f.meet[1], Orders: []app.SwapPlan{
			{OrderID: f.b.ID, Mode: "meet", RiderID: f.rider2},
			{OrderID: f.c.ID, Mode: "meet", RiderID: f.rider2}}}, g.staff)
	noErr(t, err)
	if c := g.held(t, f.rider2); c.Float != 35200 || c.FloatBack != 0 {
		t.Fatalf("Rommel on the way %+v; hand-worked 352.00 to give change with", c)
	}
	sc := swapOf(t, tr, f.c.ID)
	// the change that goes with the bag says its money (F03-5): the card of
	// a rider who carries nothing else has only this to go by
	take, err := a.RiderTakeovers(ctx, f.rider2)
	noErr(t, err)
	if len(take) != 2 || take[0].Currency != "PHP" || take[1].Currency != "PHP" || sc.Currency != "PHP" {
		t.Fatalf("Rommel's takeovers %+v, C's %+v; two, in pesos", take, sc)
	}
	// Jun pushes the motorbike to the doors after all
	_, err = a.RiderDeliverChecked(ctx, f.b.Delivery.ID, f.rider1, 0, nil, 0)
	noErr(t, err)
	checked(t, "JJ-S5 B delivered by Jun", f.b.ID)
	_, err = a.RiderDeliverChecked(ctx, f.c.Delivery.ID, f.rider1, 14800, nil, 14800)
	noErr(t, err)
	checked(t, "JJ-S5 C delivered by Jun", f.c.ID)
	var status string
	var going, left int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT t.status, (SELECT count(*) FROM rider_swaps s WHERE s.trouble_id = t.id AND s.status = 'going'),
			(SELECT count(*) FROM rider_swaps s WHERE s.trouble_id = t.id AND s.status = 'cancelled' AND s.end_note = 'left')
		FROM rider_troubles t WHERE t.id = $1`, tr.ID).Scan(&status, &going, &left))
	if status != "done" || going != 0 || left != 2 {
		t.Fatalf("the breakdown is %s, %d changes of rider going, %d called off; want done, 0, 2", status, going, left)
	}
	// nothing is left to take over
	if _, err := a.TakeSwap(ctx, sc.ID, f.rider2, app.TakeInput{Digits: ticketTail(a, ctx, f.c.ID)}); err == nil {
		t.Fatal("Rommel took over an order that was delivered")
	}
	if h := g.held(t, f.rider2); h.Owed != 0 || h.Float != 35200 || h.FloatBack != 35200 || h.Held != 35200 {
		t.Fatalf("Rommel %+v; hand-worked 352.00 of change, all to hand in", h)
	}
	if h := g.held(t, f.rider1); h.Owed != 52800 || h.Float != 47200 || h.FloatBack != 47200 || h.Held != 100000 {
		t.Fatalf("Jun %+v; hand-worked 380.00 + 148.00 taken, 472.00 of change, 1,000.00 to hand in", h)
	}
	_, err = a.HandIn(ctx, g.branchID, f.rider1, uniq("k"), app.HandInInput{Returned: 100000}, g.staff)
	noErr(t, err)
	_, err = a.HandIn(ctx, g.branchID, f.rider2, uniq("k"), app.HandInInput{Returned: 35200}, g.staff)
	noErr(t, err)
	r := g.recon(t)
	if r.Cash.FloatOut != 82400 || r.Cash.FloatIn != 82400 || r.Cash.Expected != f.r0.Cash.Expected+52800 {
		t.Fatalf("the day: out %d in %d expected %d (was %d); hand-worked −824.00 + 1,352.00 = +528.00", r.Cash.FloatOut,
			r.Cash.FloatIn, r.Cash.Expected, f.r0.Cash.Expected)
	}
	// off for the day and at work again, Jun is in the queue
	for _, on := range []bool{false, true} {
		_, err := a.SetDuty(ctx, f.rider1, on, "")
		noErr(t, err)
	}
	if q := g.queued(t, f.rider1); q.State == "trouble" {
		t.Fatalf("Jun is still %q the next time he comes to work", q.State)
	}
	walletClean(t)
}

// S77 (rules G6, K5; review 21f1e0c B12b+B13+B14+B15a+B15b+B16-8): two
// guests booked one table charged by the time, 90.00 each 30 minutes, for an
// hour: one stretch, 2 × 90.00 = 180.00. The store moves the second guest
// alone to another table: each has a table now, 2 tables × 2 × 90.00 =
// 360.00 booked. They come, both tables open; an hour later both stop:
// 2 × 2 × 90.00 = 360.00 (before: the second table had no stretch, was never
// opened and cost nothing: 180.00).
func TestPricingSampleS77_SharedTableGuestMovedAlone(t *testing.T) {
	now := minuteNow()
	s := newVenueShop(t, now.Add(6*time.Hour))
	s.setPlan(t, &app.TimedPlan{BlockMin: 30, Price: 9000, GraceMin: 5, MinBlocks: 1})
	ctx := context.Background()
	item := tableService(t, s.kind)
	_, phone := customer(t)
	out, err := testApp.StaffBook(ctx, s.branchID, uniq("sb"), app.BookingInput{Start: now.Add(3 * time.Hour), Force: true,
		Member: app.MemberInput{Phone: phone, Name: "Ken", Source: "phone"},
		Lines:  []app.ServiceLineInput{{Guest: 1, ItemID: item, ResourceID: s.rooms["台球2"]}, {Guest: 2, ItemID: item}}}, s.staff0())
	noErr(t, err)
	o := s.order(t, out.OrderID)
	if !eqStrings(tableLines(o), []string{"台费（30 分钟）×2@9000"}) || o.Totals.Total != 18000 {
		t.Fatalf("booked: %v %d; hand-worked 2 × 90.00 = 180.00", tableLines(o), o.Totals.Total)
	}
	checked(t, "S77 两位约一张台", o.ID)
	l1, l2 := lineFor(t, o, item, 1), lineFor(t, o, item, 2)
	noErr(t, testApp.MoveService(ctx, o.ID, app.MoveInput{Force: true, ExpectedVersion: o.Version, Lines: []app.LineMove{
		{LineID: l1.ID, ResourceID: s.rooms["台球2"]}, {LineID: l2.ID, ResourceID: s.rooms["台球3"]}}}, s.staff0()))
	o = s.order(t, o.ID)
	if !eqStrings(stretches(t, o.ID), []string{"台球2 planned", "台球3 planned"}) ||
		!eqStrings(tableLines(o), []string{"台费（30 分钟）×2@9000", "台费（30 分钟）×2@9000"}) || o.Totals.Total != 36000 {
		t.Fatalf("the second guest at table 3: %v %v %d; hand-worked a stretch each, 2 × 180.00 = 360.00", stretches(t, o.ID),
			tableLines(o), o.Totals.Total)
	}
	checked(t, "S77 第二位换到台球3", o.ID)
	noErr(t, testApp.ArriveService(ctx, o.ID, s.staff0()))
	o = s.order(t, o.ID)
	if !eqStrings(stretches(t, o.ID), []string{"台球2 running", "台球3 running"}) {
		t.Fatalf("arrived: %v; both tables open", stretches(t, o.ID))
	}
	checked(t, "S77 到店开台", o.ID)
	backdate(t, o.ID, now.Add(-60*time.Minute))
	noErr(t, s.timed(t, o, "stop", "台球2"))
	noErr(t, s.timed(t, o, "stop", "台球3"))
	o = s.order(t, o.ID)
	if !eqStrings(tableLines(o), []string{"台费（30 分钟）×2@9000", "台费（30 分钟）×2@9000"}) || o.Totals.Total != 36000 {
		t.Fatalf("stopped: %v %d; hand-worked 2 tables × 2 × 90.00 = 360.00", tableLines(o), o.Totals.Total)
	}
	checked(t, "S77 停表", o.ID)
}

// SB-S10 (rules SB3, SB5, KC4, PRICING_CHECK §5 point 6; review 21f1e0c
// F17-16): the close dialog shows the server's plan, and the plan is what
// the close writes. 三拼 90.00 takes one each of three stock items that came
// in at 3 for 0.10; 3 of it and 49.00 of delivery, 319.00 paid by GCash.
// Kept 100.00, one portion back: each stock item's share is 0.10 × 1 ÷ 3 =
// 0.03, so 0.09 goes back and 0.21 is wasted, with the bag's 2.00 a waste of
// 2.21 (the page used to work 0.30 × 1 ÷ 3 = 0.10 back and 2.20 wasted on its
// own); 219.00 to give back.
func TestPricingSampleSBS10_ClosePlanIsTheClose(t *testing.T) {
	s := newSBShop(t)
	ctx, a := context.Background(), mapsOn()
	sys := app.Actor{Type: "system"}
	trio := s.item(t, "三拼", 9000)
	var recipe []app.RecipeRow
	var receipt []app.ReceiptLineInput
	for _, n := range []string{"a", "b", "c"} {
		id, err := a.SaveStockItem(ctx, s.branchID, 0, app.StockItemInput{Class: "raw", Name: "sb-trio-" + n, Unit: "pc"}, sys)
		noErr(t, err)
		s.stock[n] = id
		recipe = append(recipe, app.RecipeRow{StockItemID: id, Qty: milli})
		receipt = append(receipt, app.ReceiptLineInput{StockItemID: id, UnitQty: 3 * milli, Amount: i64(10)})
	}
	noErr(t, a.SaveItemStock(ctx, s.branchID, trio, app.ItemStockInput{Mode: "recipe", Lines: recipe}, sys))
	_, err := a.PostReceipt(ctx, nil, s.branchID, app.ReceiptInput{SupplierName: "t", Lines: receipt}, uniq("r"), sys)
	noErr(t, err)

	o := told(t, s.staffOrder(t, s.cbd(), s.gcash, app.StaffLine{ItemID: trio, Qty: 3}))
	if o.Totals.Total != 31900 || o.PaymentStatus != "paid" {
		t.Fatalf("SB-S10: %d %s; hand-worked 90.00 × 3 + 49.00 = 319.00 paid by GCash", o.Totals.Total, o.PaymentStatus)
	}
	if _, amt := stockOf(t, o.ID, "sale"); amt != -230 {
		t.Fatalf("SB-S10 the order took %d of stock, hand-worked 0.10 × 3 + 2.00 = 2.30", -amt)
	}
	checked(t, "SB-S10 placed", o.ID)
	o = s.failed(t, o, "refused")
	line := failLine(t, o, "三拼")

	// nothing picked: nothing kept, all of it wasted
	q, err := a.FailCloseQuote(ctx, nil, o.ID)
	noErr(t, err)
	p := q.Plan
	if q.Paid != 31900 || q.KeepFee != 4900 || p.Fault != "customer" || !p.KeptOK || p.Kept != 0 || p.GiveBack != 31900 || p.CreditBack != 0 ||
		p.Back != 31900 || p.Wasted != 3 || p.PutBack != 0 || p.BagBack || !p.Wastes || p.Cost == nil || *p.Cost != 230 || *p.CostBack != 0 {
		t.Fatalf("SB-S10 the dialog as it opens: %+v plan %+v; 319.00 paid, 49.00 of it the fee, all back, 3 wasted 2.30", q, p)
	}
	// what the close would refuse, the plan says so and names no money
	for _, pick := range []app.CloseFailInput{{Kept: 31901}, {Kept: -1}, {Fault: "store", Kept: 10000}} {
		q, err = a.FailCloseQuoteFor(ctx, nil, o.ID, pick)
		noErr(t, err)
		if q.Plan.KeptOK || q.Plan.GiveBack != 0 || q.Plan.Back != 0 {
			t.Fatalf("SB-S10 keeping %d on the %s side: %+v; the close refuses it", pick.Kept, q.Plan.Fault, q.Plan)
		}
	}
	for _, back := range [][]app.FailBackLine{{{ItemID: line, PutBack: 4}}, {{ItemID: 1, PutBack: 1}}} {
		_, err = a.FailCloseQuoteFor(ctx, nil, o.ID, app.CloseFailInput{Back: back})
		wantCode(t, err, "VALIDATION")
	}
	_, err = a.FailCloseQuoteFor(ctx, nil, o.ID, app.CloseFailInput{Fault: "nobody"})
	wantCode(t, err, "VALIDATION")
	// all three back: the bag with them, no waste
	q, err = a.FailCloseQuoteFor(ctx, nil, o.ID, app.CloseFailInput{Back: []app.FailBackLine{{ItemID: line, PutBack: 3}}})
	noErr(t, err)
	if p := q.Plan; p.Wastes || !p.BagBack || p.Wasted != 0 || p.PutBack != 3 || *p.Cost != 0 || *p.CostBack != 230 {
		t.Fatalf("SB-S10 all back: %+v; no waste, 2.30 back with the bag", p)
	}
	// the store's side: all of it back, whatever was typed before
	q, err = a.FailCloseQuoteFor(ctx, nil, o.ID, app.CloseFailInput{Fault: "store"})
	noErr(t, err)
	if p := q.Plan; p.Fault != "store" || !p.KeptOK || p.Back != 31900 {
		t.Fatalf("SB-S10 the store's side: %+v; 319.00 back", p)
	}

	// 100.00 kept, one of the three back
	pick := app.CloseFailInput{Fault: "customer", Kept: 10000, Back: []app.FailBackLine{{ItemID: line, PutBack: 1}}}
	q, err = a.FailCloseQuoteFor(ctx, nil, o.ID, pick)
	noErr(t, err)
	p = q.Plan
	if !p.KeptOK || p.Kept != 10000 || p.GiveBack != 21900 || p.CreditBack != 0 || p.Back != 21900 {
		t.Fatalf("SB-S10 keeping 100.00: %+v; hand-worked 319.00 − 100.00 = 219.00 to give back", p)
	}
	if p.Wasted != 2 || p.PutBack != 1 || p.BagBack || !p.Wastes || *p.Cost != 221 || *p.CostBack != 9 || len(p.Lines) != 1 ||
		p.Lines[0].ItemID != line || p.Lines[0].Wasted != 2 || p.Lines[0].Back != 1 || *p.Lines[0].Cost != 21 {
		t.Fatalf("SB-S10 one back: %+v; hand-worked 0.03 × 3 = 0.09 back, 0.21 + 2.00 = 2.21 wasted (not 0.10 and 2.20)", p)
	}

	// the close writes what the plan said
	in := closeIn("refused", 10000, i64(31900))
	in.Back = pick.Back
	o, err = a.CloseFailed(ctx, o.ID, in, s.staff)
	noErr(t, err)
	checked(t, "SB-S10 closed", o.ID)
	w, _ := s.failWaste(t, o)
	if w == nil || w.Total == nil || *w.Total != *p.Cost {
		t.Fatalf("SB-S10 the waste %+v; the dialog said %d", w, *p.Cost)
	}
	var back int64
	for _, n := range []string{"a", "b", "c"} {
		qty, amt := s.level(t, n)
		if qty != milli || amt != 3 {
			t.Fatalf("SB-S10 stock item %s holds %d at %d; hand-worked one back at 0.03", n, qty, amt)
		}
		back += amt
	}
	if back != *p.CostBack {
		t.Fatalf("SB-S10 %d went back into stock; the dialog said %d", back, *p.CostBack)
	}
	au := auditOf(t, o.ID, "order.closed_after_failed_delivery")
	if au["to_give_back"] != float64(p.GiveBack) || au["credit_back"] != float64(p.CreditBack) || au["wasted"] != float64(*p.Cost) {
		t.Fatalf("SB-S10 the close wrote %v; the dialog said %+v", au, p)
	}
	if o.FailKept != 10000 || o.Overpaid != 21900 {
		t.Fatalf("SB-S10 closed: kept %d, to give back %d; hand-worked 100.00 and 219.00", o.FailKept, o.Overpaid)
	}
	s.stockClean(t, "SB-S10")
}

// B-S70 (BALANCE_FIRST_DESIGN §4.6, rules Q3, Q8, LQ4, PRICING_CHECK §5 point
// 6; review 21f1e0c F02-16): the delivery desk shows what the staff quote
// says the balance pays and what is left to collect, and the order placed
// is paid just so. 珍珠奶茶 165.50 + 49.00 of delivery = 214.50; the customer
// holds 100.00. A code typed: the balance pays 100.00, 114.50 is left, the
// rider takes ₱114 in cash (₱1 down). The standing yes capped at 80.00: 80.00
// from the balance, 134.50 left, ₱134 at the door. The code to come: nothing
// now, 100.00 wanted, ₱214 at the door until it comes.
func TestBalanceSampleBS70_DeskQuoteSaysWhatTheBalancePays(t *testing.T) {
	s := newSBShop(t)
	ctx, a := context.Background(), mapsOn()
	cashRuleOn(t, 100, "down")
	cust, phone := s.withBalanceOf(t, 10000)
	at := s.cbd()
	in := func(plan *app.CreditPlan) app.StaffOrderInput {
		return app.StaffOrderInput{Member: app.MemberInput{Phone: phone, Source: "wechat", AddressLine: "1 Ayala Ave", Lat: &at[0], Lng: &at[1],
			PinSource: "staff"}, ServiceType: "delivery", Accept: true, Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}}, CreditPlan: plan}
	}
	desk := func(plan *app.CreditPlan) app.DeskMoney {
		t.Helper()
		q, err := a.StaffQuote(ctx, s.branchID, in(plan))
		noErr(t, err)
		if q.Totals.Total != 21450 || q.Desk == nil {
			t.Fatalf("B-S70 the quote: %d, desk %+v; hand-worked 165.50 + 49.00 = 214.50", q.Totals.Total, q.Desk)
		}
		return *q.Desk
	}
	for _, c := range []struct {
		step string
		plan *app.CreditPlan
		want app.DeskMoney
	}{
		{"no balance used", nil, app.DeskMoney{Collect: 21450, CashCollect: 21400, FeeDue: 4900}},
		{"a code typed", &app.CreditPlan{How: "now", Balance: 10000}, app.DeskMoney{CreditPays: 10000, Collect: 11450, CashCollect: 11400, FeeDue: 4900}},
		{"the standing yes, 80.00 an order", &app.CreditPlan{How: "auto", Balance: 10000, Cap: 8000},
			app.DeskMoney{CreditPays: 8000, Collect: 13450, CashCollect: 13400, FeeDue: 4900}},
		{"the code to come", &app.CreditPlan{How: "later", Balance: 10000},
			app.DeskMoney{CreditWanted: 10000, Collect: 21450, CashCollect: 21400, FeeDue: 4900}},
		{"more held than the order", &app.CreditPlan{How: "now", Balance: 50000}, app.DeskMoney{CreditPays: 21450, FeeDue: 4900}},
	} {
		if got := desk(c.plan); got != c.want {
			t.Fatalf("B-S70 %s: the quote says %+v, hand-worked %+v", c.step, got, c.want)
		}
	}
	paid := in(&app.CreditPlan{How: "now", Balance: 10000})
	paid.Pay = &app.PayInput{Type: "online", ChannelID: s.gcash}
	q, err := a.StaffQuote(ctx, s.branchID, paid)
	noErr(t, err)
	if *q.Desk != (app.DeskMoney{FeeDue: 4900}) {
		t.Fatalf("B-S70 paid by GCash ahead: %+v; nothing from the balance, nothing to collect", q.Desk)
	}
	_, err = a.StaffQuote(ctx, s.branchID, in(&app.CreditPlan{How: "maybe", Balance: 10000}))
	wantCode(t, err, "VALIDATION")

	// placed on the standing yes: paid as the quote said
	_, err = a.SetMyAutoSpend(ctx, cust, s.branchID, true, 8000)
	noErr(t, err)
	bal, err := a.DeskBalance(ctx, s.branchID, phone, s.staff)
	noErr(t, err)
	if bal.Balance != 10000 || bal.AutoCap != 8000 {
		t.Fatalf("B-S70 the desk's look: %+v; 100.00 held, 80.00 an order", bal)
	}
	want := desk(&app.CreditPlan{How: "auto", Balance: bal.Balance, Cap: bal.AutoCap})
	place := in(nil)
	place.ExpectedTotal, place.Credit, place.CreditExpected = i64(21450), &app.CreditVerify{Auto: true}, &want.CreditPays
	out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), place)
	noErr(t, err)
	o := out.Order
	checked(t, "B-S70 placed", o.ID)
	if o.CreditPaid != want.CreditPays || o.Due != want.Collect || o.CashDue == nil || *o.CashDue != want.CashCollect {
		t.Fatalf("B-S70 placed: %d from the balance, %d due, cash %v; the quote said %+v (hand-worked 80.00, 134.50, ₱134)",
			o.CreditPaid, o.Due, o.CashDue, want)
	}
	if c := creditAt(t, cust, s.branchID); c != 2000 {
		t.Fatalf("B-S70 the balance holds %d, hand-worked 100.00 − 80.00 = 20.00", c)
	}
	walletClean(t)
}

// LQ-S13 (rules LQ8, LQ9; review 21f1e0c F03-7): the cash page showed 601.00
// of change to hand in (A delivered, B still on the way); B is delivered
// before the staff press, so 851.00 is to come back. The 601.00 the page
// showed, typed as shown, is held to what the page saw: FLOAT_CHANGED, and
// nothing is written (before: B's 250.00 went short in Rommel's name with
// nobody asked). Read again: 851.00 back, nothing short.
func TestPricingSampleLQS13_FloatSeenChanged(t *testing.T) {
	g := newLQShop(t)
	ctx, a := context.Background(), mapsOn()
	oa := g.readyAndOut(t, cashOrder(t, g, 100000, app.StaffLine{ItemID: g.set, Qty: 1}))
	b201 := g.item(t, "b201", 20100)
	ob := g.readyAndOut(t, cashOrder(t, g, 50000, app.StaffLine{ItemID: b201, Qty: 1}))
	if oa.Delivery.Change != 60100 || ob.Delivery.Change != 25000 {
		t.Fatalf("LQ-S13 change: A %d, B %d; hand-worked 1,000.00 − 399.00 = 601.00 and 500.00 − 250.00 = 250.00", oa.Delivery.Change,
			ob.Delivery.Change)
	}
	oa, err := a.RiderDeliverChecked(ctx, oa.Delivery.ID, g.rider1, 39900, nil, 39900)
	noErr(t, err)
	checked(t, "LQ-S13 A delivered", oa.ID)
	// the cash page as the staff see it: A's change to hand in, B's carried
	seen := func() int64 {
		t.Helper()
		fl, err := a.ListFloats(ctx, g.branchID)
		noErr(t, err)
		var sum int64
		for _, f := range fl {
			if f.RiderID == g.rider1 && f.Status == "out" && !f.Carried {
				sum += f.Amount
			}
		}
		return sum
	}
	page := seen()
	if page != 60100 {
		t.Fatalf("LQ-S13 the cash page shows %d to hand in, hand-worked A's 601.00", page)
	}
	ob, err = a.RiderDeliverChecked(ctx, ob.Delivery.ID, g.rider1, 25000, nil, 25000)
	noErr(t, err)
	checked(t, "LQ-S13 B delivered", ob.ID)

	_, err = a.ReturnFloatSeen(ctx, g.branchID, g.rider1, uniq("k"), page, &page, g.staff)
	wantCode(t, err, "FLOAT_CHANGED")
	if det := detailOf(t, err); det["float"] != int64(85100) || det["seen"] != int64(60100) {
		t.Fatalf("LQ-S13 details %v; hand-worked 851.00 to come back, 601.00 seen", det)
	}
	if floatRows(t, oa.ID, "out") != 1 || floatRows(t, ob.ID, "out") != 1 || floatRows(t, ob.ID, "short") != 0 {
		t.Fatal("LQ-S13 a return refused wrote something: both changes are still out")
	}
	if c := g.held(t, g.rider1); c.Float != 85100 || c.FloatBack != 85100 {
		t.Fatalf("LQ-S13 Rommel after the refusal %+v; hand-worked 851.00 held, all of it to hand in", c)
	}
	// read again: short only when the staff say so
	page = seen()
	if page != 85100 {
		t.Fatalf("LQ-S13 read again: %d, hand-worked 851.00", page)
	}
	fb, err := a.ReturnFloatSeen(ctx, g.branchID, g.rider1, uniq("k"), page, &page, g.staff)
	noErr(t, err)
	if fb.Float != 85100 || fb.Returned != 85100 || fb.Short != 0 || fb.Count != 2 {
		t.Fatalf("LQ-S13 back: %+v; hand-worked 851.00 of two orders, nothing short", fb)
	}
	if floatRows(t, oa.ID, "returned") != 1 || floatRows(t, ob.ID, "returned") != 1 {
		t.Fatal("LQ-S13 both changes are back")
	}
	checked(t, "LQ-S13 A's change back", oa.ID)
	checked(t, "LQ-S13 B's change back", ob.ID)
	// without what the page saw (an older page): as before, shared over what is to come back now
	_, err = a.ReturnFloat(ctx, g.branchID, g.rider1, uniq("k"), 0, g.staff)
	wantCode(t, err, "NOTHING_HELD")
}
