package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 跑腿来取 (docs/COURIER_PICKUP_DESIGN.md, brian 2026-12-31; rules PS5, PS6,
// PS13 in docs/PRICING_CHECK.md §2.2l, sample PS-S21 in §4): an outside
// courier is written down on the order first and handed the bag when it
// comes. Every number here was worked out by hand in PS-S21; never copy a
// number from the program's output into this file. Every step is checked.

// PS-S21: E (F 251.00 + 49.00 = 300.00, cash on delivery) gets Lalamove booked
// while it is still in the kitchen: nothing moves, not the order, the money
// or the drawer (the fee 90.00 only on the reference line). It cannot go
// before it is packed, and the store's riders cannot have it. B 207.00 is
// added on: 251 + 207 + 49 = 507.00 (no second delivery fee). The driver is
// written down again. The courier comes: 300.00 is not what is due now;
// 507.00 is handed over, E is paid in cash then (takings, counter and drawer
// +507.00). Delivered: nothing more. G (300.00) gets a courier booked that
// never came: taken off, nothing paid back since nothing was paid, the
// order waits as it was and goes to Jun. H (B 207.00 + 49.00 = 256.00 paid by
// GCash) gets a courier booked in the kitchen and handed over from the
// courier's sheet once packed; K's courier goes with its order closed.
func TestPricingSamplePSS21_CourierBookedFirst(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	before := reconToday(t, p.store)

	oe := p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1})
	if oe.Totals.Total != 30000 || oe.PaymentStatus != "unpaid" || oe.FulfillmentStatus != "none" {
		t.Fatalf("E: %d %s %s; hand-worked 300.00 unpaid, in the kitchen", oe.Totals.Total, oe.PaymentStatus, oe.FulfillmentStatus)
	}
	checked(t, "PS-S21 E in the kitchen", oe.ID)
	in := lalamove("Rico 0917 555 0101", 9000)
	oe, err := a.BookCourier(ctx, oe.ID, in, p.staff)
	noErr(t, err)
	if c := oe.Courier; c == nil || c.Status != "booked" || c.Fee != 9000 || c.FeeBy != "store_cash" || c.HandedAt != nil || c.PaidIn ||
		c.BookedBy == "" || oe.FulfillmentStatus != "none" || oe.PaymentStatus != "unpaid" || oe.Totals.Total != 30000 {
		t.Fatalf("E booked: %+v %s %s %d; booked, still in the kitchen, unpaid 300.00", oe.Courier, oe.FulfillmentStatus,
			oe.PaymentStatus, oe.Totals.Total)
	}
	checked(t, "PS-S21 E booked in the kitchen", oe.ID)
	if d := auditOf(t, oe.ID, "courier.booked"); d["service"] != "Lalamove" || d["fee_by"] != "store_cash" {
		t.Fatalf("the booking's audit %+v", d)
	}
	booked := reconToday(t, p.store)
	if booked.Total != before.Total || booked.Cash.Counter != before.Cash.Counter || booked.Cash.Expected != before.Cash.Expected ||
		booked.Couriers.Count != before.Couriers.Count+1 || booked.Couriers.Fee != before.Couriers.Fee+9000 {
		t.Fatalf("booked: takings %d → %d, counter %d → %d, drawer %d → %d, couriers %+v → %+v; hand-worked the same three, 1 more at 90.00",
			before.Total, booked.Total, before.Cash.Counter, booked.Cash.Counter, before.Cash.Expected, booked.Cash.Expected,
			before.Couriers, booked.Couriers)
	}
	// the same tap again writes nothing more; another courier is not taken
	_, err = a.BookCourier(ctx, oe.ID, in, p.staff)
	noErr(t, err)
	_, err = a.BookCourier(ctx, oe.ID, lalamove("Ben", 9000), p.staff)
	wantCode(t, err, "COURIER_ALREADY")
	// not packed: it cannot go yet, delivered or failed it cannot be
	_, err = a.HandCourier(ctx, oe.ID, app.CourierHandInput{JobID: oe.Courier.ID}, p.staff)
	wantCode(t, err, "ITEMS_NOT_READY")
	_, err = a.CourierDone(ctx, oe.ID, p.staff, oe.Courier.ID)
	wantCode(t, err, "COURIER_NOT_HANDED")
	_, err = a.CourierFail(ctx, oe.ID, app.CourierFailInput{JobID: oe.Courier.ID, Code: "refused"}, p.staff)
	wantCode(t, err, "COURIER_NOT_HANDED")

	oe = p.packed(t, oe)
	checked(t, "PS-S21 E packed, the courier on its way", oe.ID)
	// the store's riders cannot have it while the courier is booked (§4)
	_, err = a.AssignRider(ctx, oe.ID, p.rider1, p.staff)
	wantCode(t, err, "HAS_COURIER")
	b, err := a.Dispatch(ctx, p.branchID)
	noErr(t, err)
	if j := b.Couriers[oe.ID]; j == nil || j.Status != "booked" {
		t.Fatalf("the board's courier for E: %+v; booked", j)
	}
	if b.DueMid != 30000 {
		t.Fatalf("waiting at the door: %d; hand-worked 300.00 (E unpaid)", b.DueMid)
	}
	if _, ok := b.Near[oe.ID]; ok {
		t.Fatalf("E is on the same way as another while a courier comes for it: %+v", b.Near[oe.ID])
	}

	// B 207.00 added on: 251 + 207 + 49 = 507.00, made and packed again
	_, err = a.StaffAddon(ctx, oe.ID, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: p.b, Qty: 1}}}, p.staff)
	noErr(t, err)
	oe, err = a.GetOrder(ctx, oe.ID)
	noErr(t, err)
	if oe.Totals.Total != 50700 || oe.PaymentStatus != "unpaid" || oe.Courier == nil || oe.Courier.Status != "booked" {
		t.Fatalf("E with B: %d %s %+v; hand-worked 507.00 unpaid, the courier still booked", oe.Totals.Total, oe.PaymentStatus, oe.Courier)
	}
	checked(t, "PS-S21 E with B added, the courier booked", oe.ID)
	oe = p.packedAgain(t, oe)
	checked(t, "PS-S21 E packed again", oe.ID)

	// the platform changed the driver
	job := oe.Courier.ID
	oe, err = a.EditCourier(ctx, oe.ID, app.CourierEditInput{JobID: job, Service: str("Lalamove"), Rider: str("Rico 0917 555 0101 · NBC 1234"),
		TrackURL: str("https://share.lalamove.com/x"), Fee: i64(9000), FeeBy: str("store_cash")}, p.staff)
	noErr(t, err)
	if c := oe.Courier; c.Rider != "Rico 0917 555 0101 · NBC 1234" || c.Status != "booked" || oe.PaymentStatus != "unpaid" {
		t.Fatalf("E's courier written again: %+v %s", c, oe.PaymentStatus)
	}
	if d := auditOf(t, oe.ID, "courier.edited"); d["rider"] != "Rico 0917 555 0101 · NBC 1234" ||
		d["was"].(map[string]any)["rider"] != "Rico 0917 555 0101" {
		t.Fatalf("the edit's audit %+v", d)
	}
	checked(t, "PS-S21 E's courier written again", oe.ID)

	// it comes: 300.00 was before B; 507.00 is due and handed over now
	due := int64(30000)
	_, err = a.HandCourier(ctx, oe.ID, app.CourierHandInput{JobID: job, Due: &due}, p.staff)
	wantCode(t, err, "AMOUNT_CHANGED")
	if o, _ := a.GetOrder(ctx, oe.ID); o.FulfillmentStatus != "awaiting_handoff" || o.PaymentStatus != "unpaid" || o.Courier.Status != "booked" {
		t.Fatalf("E after the old amount: %s %s %+v", o.FulfillmentStatus, o.PaymentStatus, o.Courier)
	}
	due = 50700
	oe, err = a.HandCourier(ctx, oe.ID, app.CourierHandInput{JobID: job, Due: &due}, p.staff)
	noErr(t, err)
	if c := oe.Courier; oe.FulfillmentStatus != "out_for_delivery" || oe.PaymentStatus != "paid" || oe.PayType != "cash" ||
		oe.Totals.Total != 50700 || c == nil || c.Status != "active" || c.HandedAt == nil || !c.PaidIn || c.Cash != 50700 {
		t.Fatalf("E handed: %s %s %s %d %+v; on the road, paid in cash 507.00, the courier paid in 507.00", oe.FulfillmentStatus,
			oe.PaymentStatus, oe.PayType, oe.Totals.Total, oe.Courier)
	}
	checked(t, "PS-S21 E handed to the courier, paid", oe.ID)
	// the same tap again: nothing more taken
	_, err = a.HandCourier(ctx, oe.ID, app.CourierHandInput{JobID: job, Due: &due}, p.staff)
	noErr(t, err)
	if d := auditOf(t, oe.ID, "courier.handed"); d["paid_in"] != float64(50700) {
		t.Fatalf("the hand-over's audit %+v; 507.00 paid in", d)
	}
	handed := reconToday(t, p.store)
	if handed.Total != before.Total+50700 || handed.Cash.Counter != before.Cash.Counter+50700 ||
		handed.Cash.Expected != before.Cash.Expected+50700 || handed.Couriers.Count != before.Couriers.Count+1 {
		t.Fatalf("handed: takings %d → %d, counter %d → %d, drawer %d → %d, couriers %d → %d; hand-worked +507.00 three times, 1 courier",
			before.Total, handed.Total, before.Cash.Counter, handed.Cash.Counter, before.Cash.Expected, handed.Cash.Expected,
			before.Couriers.Count, handed.Couriers.Count)
	}
	oe, err = a.CourierDone(ctx, oe.ID, p.staff, job)
	noErr(t, err)
	if oe.FulfillmentStatus != "delivered" || oe.PaymentStatus != "paid" || oe.Totals.Total != 50700 || oe.Courier != nil {
		t.Fatalf("E delivered: %s %s %d %+v", oe.FulfillmentStatus, oe.PaymentStatus, oe.Totals.Total, oe.Courier)
	}
	checked(t, "PS-S21 E delivered by the courier", oe.ID)
	if done := reconToday(t, p.store); done.Total != handed.Total || done.Cash.Expected != handed.Cash.Expected {
		t.Fatalf("delivered: takings %d → %d, drawer %d → %d; hand-worked the same", handed.Total, done.Total,
			handed.Cash.Expected, done.Cash.Expected)
	}

	// G 300.00: the courier booked never came. Taken off, nothing paid back
	// (nothing was paid), the order waits as it was; Jun takes it.
	og := p.packed(t, p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1}))
	og, err = a.BookCourier(ctx, og.ID, app.CourierInput{Service: "GrabExpress", Fee: i64(6000), FeeBy: "customer"}, p.staff)
	noErr(t, err)
	if c := og.Courier; c == nil || c.Status != "booked" || c.FeeBy != "customer" || c.Rider != "" {
		t.Fatalf("G booked: %+v", og.Courier)
	}
	checked(t, "PS-S21 G booked, nobody known yet", og.ID)
	beforeG := reconToday(t, p.store)
	job = og.Courier.ID
	og, err = a.CourierCancel(ctx, og.ID, i64(0), "司机一直没来", p.staff, job)
	noErr(t, err)
	if og.Courier != nil || og.FulfillmentStatus != "awaiting_handoff" || og.PaymentStatus != "unpaid" || og.Totals.Total != 30000 {
		t.Fatalf("G's courier off: %+v %s %s %d; none, waiting unpaid 300.00", og.Courier, og.FulfillmentStatus, og.PaymentStatus, og.Totals.Total)
	}
	if d := auditOf(t, og.ID, "courier.cancelled"); d["booked"] != true || d["paid_back"] != nil || d["fee"] != float64(0) {
		t.Fatalf("the call-off's audit %+v; booked, nothing paid back, the fee 0", d)
	}
	checked(t, "PS-S21 G's courier did not come", og.ID)
	// the same tap again: nothing more
	_, err = a.CourierCancel(ctx, og.ID, i64(0), "司机一直没来", p.staff, job)
	noErr(t, err)
	if afterG := reconToday(t, p.store); afterG.Total != beforeG.Total || afterG.Cash.Expected != beforeG.Cash.Expected ||
		afterG.Couriers.Count != beforeG.Couriers.Count || afterG.Couriers.Fee != beforeG.Couriers.Fee-6000 {
		t.Fatalf("G called off: takings %d → %d, drawer %d → %d, couriers %+v → %+v; hand-worked the same, the same, 60.00 typed down to 0",
			beforeG.Total, afterG.Total, beforeG.Cash.Expected, afterG.Cash.Expected, beforeG.Couriers, afterG.Couriers)
	}
	og, err = a.AssignRider(ctx, og.ID, p.rider1, p.staff)
	noErr(t, err)
	if og.Delivery == nil || og.Delivery.RiderID != p.rider1 {
		t.Fatalf("G to Jun: %+v", og.Delivery)
	}
	checked(t, "PS-S21 G to Jun", og.ID)
	// a rider has it: no courier booked over them
	_, err = a.BookCourier(ctx, og.ID, lalamove("Ben", 0), p.staff)
	wantCode(t, err, "HAS_RIDER")

	// H 256.00 paid by GCash: booked in the kitchen, handed from the
	// courier's sheet once packed (the same courier: it goes as booked)
	oh := p.staffOrder(t, p.cbd(), p.gcash, app.StaffLine{ItemID: p.b, Qty: 1})
	if oh.Totals.Total != 25600 || oh.PaymentStatus != "paid" {
		t.Fatalf("H: %d %s; hand-worked 256.00 paid", oh.Totals.Total, oh.PaymentStatus)
	}
	_, err = a.HandToCourier(ctx, oh.ID, lalamove("Mark", 8000), p.staff)
	wantCode(t, err, "ITEMS_NOT_READY")
	oh, err = a.BookCourier(ctx, oh.ID, lalamove("Mark", 8000), p.staff)
	noErr(t, err)
	checked(t, "PS-S21 H booked in the kitchen", oh.ID)
	oh = p.packed(t, oh)
	oh, err = a.HandToCourier(ctx, oh.ID, lalamove("Mark", 8000), p.staff)
	noErr(t, err)
	if c := oh.Courier; oh.FulfillmentStatus != "out_for_delivery" || oh.PaymentStatus != "paid" || oh.PayType != "online" ||
		c == nil || c.Status != "active" || c.PaidIn || c.Cash != 0 {
		t.Fatalf("H handed: %s %s %s %+v; on the road, paid by GCash, nothing handed over", oh.FulfillmentStatus, oh.PaymentStatus,
			oh.PayType, oh.Courier)
	}
	checked(t, "PS-S21 H handed to the courier", oh.ID)

	// K: its order closed with the courier booked; the courier goes with it
	ok := p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1})
	ok, err = a.BookCourier(ctx, ok.ID, lalamove("Ana", 7000), p.staff)
	noErr(t, err)
	job = ok.Courier.ID
	ok, err = a.CloseForTest(ctx, ok.ID, "customer_cancel", p.staff)
	noErr(t, err)
	if ok.Courier != nil || ok.PaymentStatus != "unpaid" {
		t.Fatalf("K closed: %+v %s", ok.Courier, ok.PaymentStatus)
	}
	checked(t, "PS-S21 K closed with its courier", ok.ID)
	_, err = a.HandCourier(ctx, ok.ID, app.CourierHandInput{JobID: job}, p.staff)
	wantCode(t, err, "INVALID_STATE")
}

// packedAgain packs an order sent back to the kitchen by an add-on: its new
// dishes made, the order packed with what it has now.
func (p *psShop) packedAgain(t *testing.T, o *app.Order) *app.Order {
	t.Helper()
	ctx, a := context.Background(), mapsOn()
	var err error
	for _, it := range o.Items {
		if it.PrepStatus == "ready" || it.PrepStatus == "cancelled" || it.PrepStatus == "voided" {
			continue
		}
		o, err = a.SetItemStatus(ctx, o.ID, it.ID, "ready", app.Actor{Type: "system"})
		noErr(t, err)
	}
	if o.FulfillmentStatus == "awaiting_handoff" {
		return o
	}
	o, err = a.Pack(ctx, o.ID, 1, o.ManifestVersion, p.staff)
	noErr(t, err)
	return o
}

// PS-S21 (v0.2, docs/COURIER_PICKUP_DESIGN.md §14, brian 2026-12-31 Q9–Q11
// A): what the store pays a courier in cash at the counter. E2 (F 251.00 +
// 49.00 = 300.00, cash on delivery), Lalamove's 90.00 paid by the store in
// cash: the courier hands over 300 − 90 = 210.00. E2 is paid 300.00 in cash
// all the same (takings and counter +300.00), 90.00 goes out of the drawer
// on its own line: the drawer +210.00. H2 (B 207.00 + 49.00 = 256.00 paid by
// GCash): the store pays 80.00 → the drawer −80.00, nothing else. L (300.00,
// 90.00 in cash, 210.00 handed over) comes back undelivered: the order is
// unpaid again (takings and counter back where they were), the courier
// keeps its 90.00 (Q11) and has 300.00 back from the store: the drawer
// −90.00 in all. L2 the same, the courier keeping 60.00: it gives 30.00 back,
// the store hands it 300 − 30 = 270.00, the drawer −60.00 in all. M (300.00,
// 60.00 paid by the customer at the door) hands over 280.00 only: the 20.00
// it kept is the store's, paid at the counter; the fee stays 60.00.
func TestPricingSamplePSS21_CourierFeeCash(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	start := reconToday(t, p.store)

	// E2: 300.00 at the door, 90.00 paid in cash, 210.00 handed over
	oe := p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1})
	oe, err := a.BookCourier(ctx, oe.ID, lalamove("Rico", 9000), p.staff)
	noErr(t, err)
	if c := oe.Courier; c == nil || c.FeeCash != 0 || c.FeeBack != 0 {
		t.Fatalf("E2 booked: %+v; nothing paid yet", oe.Courier)
	}
	oe = p.packed(t, oe)
	checked(t, "PS-S21 E2 booked and packed", oe.ID)
	job := oe.Courier.ID
	_, err = a.HandCourier(ctx, oe.ID, app.CourierHandInput{JobID: job, Due: i64(30000), FeeCash: i64(-1)}, p.staff)
	wantCode(t, err, "VALIDATION")
	oe, err = a.HandCourier(ctx, oe.ID, app.CourierHandInput{JobID: job, Due: i64(30000), FeeCash: i64(9000)}, p.staff)
	noErr(t, err)
	if c := oe.Courier; oe.PaymentStatus != "paid" || oe.PayType != "cash" || oe.Totals.Total != 30000 || c == nil ||
		c.Status != "active" || !c.PaidIn || c.Cash != 30000 || c.FeeCash != 9000 || c.Fee != 9000 || c.FeeBack != 0 {
		t.Fatalf("E2 handed: %s %s %d %+v; paid 300.00 in cash, the courier's 300.00 in, 90.00 paid to it", oe.PaymentStatus,
			oe.PayType, oe.Totals.Total, oe.Courier)
	}
	checked(t, "PS-S21 E2 handed, 90.00 paid to the courier", oe.ID)
	if d := auditOf(t, oe.ID, "courier.handed"); d["paid_in"] != float64(30000) || d["fee_cash"] != float64(9000) {
		t.Fatalf("E2's hand-over audit %+v; 300.00 paid in, 90.00 paid out", d)
	}
	e2 := reconToday(t, p.store)
	if e2.Total != start.Total+30000 || e2.Cash.Counter != start.Cash.Counter+30000 || e2.Cash.CourierFee != start.Cash.CourierFee+9000 ||
		e2.Cash.Expected != start.Cash.Expected+21000 || e2.Couriers.Fee != start.Couriers.Fee+9000 {
		t.Fatalf("E2: takings %d → %d, counter %d → %d, courier fees in cash %d → %d, drawer %d → %d, reference %d → %d; "+
			"hand-worked +300.00, +300.00, +90.00, +210.00, +90.00", start.Total, e2.Total, start.Cash.Counter, e2.Cash.Counter,
			start.Cash.CourierFee, e2.Cash.CourierFee, start.Cash.Expected, e2.Cash.Expected, start.Couriers.Fee, e2.Couriers.Fee)
	}
	// paid at the counter: its fee stays as paid; the driver may be written again
	_, err = a.EditCourier(ctx, oe.ID, app.CourierEditInput{JobID: job, Service: str("Lalamove"), Rider: str("Rico"), Fee: i64(7000), FeeBy: str("store_cash")}, p.staff)
	wantCode(t, err, "COURIER_FEE_PAID")
	_, err = a.EditCourier(ctx, oe.ID, app.CourierEditInput{JobID: job, Service: str("Lalamove"), Rider: str("Rico"), Fee: i64(9000), FeeBy: str("store_app")}, p.staff)
	wantCode(t, err, "COURIER_FEE_PAID")
	oe, err = a.EditCourier(ctx, oe.ID, app.CourierEditInput{JobID: job, Service: str("Lalamove"), Rider: str("Rico · NBC 1234"), Fee: i64(9000),
		FeeBy: str("store_cash")}, p.staff)
	noErr(t, err)
	checked(t, "PS-S21 E2's driver written again", oe.ID)
	oe, err = a.CourierDone(ctx, oe.ID, p.staff, job)
	noErr(t, err)
	checked(t, "PS-S21 E2 delivered", oe.ID)
	if d := reconToday(t, p.store); d.Total != e2.Total || d.Cash.Expected != e2.Cash.Expected || d.Cash.CourierFee != e2.Cash.CourierFee {
		t.Fatalf("E2 delivered: takings %d → %d, drawer %d → %d, fees in cash %d → %d; hand-worked the same three", e2.Total, d.Total,
			e2.Cash.Expected, d.Cash.Expected, e2.Cash.CourierFee, d.Cash.CourierFee)
	}

	// H2: 256.00 paid by GCash; the store pays the courier 80.00
	oh := p.staffOrder(t, p.cbd(), p.gcash, app.StaffLine{ItemID: p.b, Qty: 1})
	if oh.Totals.Total != 25600 || oh.PaymentStatus != "paid" {
		t.Fatalf("H2: %d %s; hand-worked 256.00 paid", oh.Totals.Total, oh.PaymentStatus)
	}
	oh = p.packed(t, oh)
	h0 := reconToday(t, p.store)
	in := lalamove("Mark", 8000)
	in.FeeCash = i64(8000)
	oh, err = a.HandToCourier(ctx, oh.ID, in, p.staff)
	noErr(t, err)
	if c := oh.Courier; oh.PaymentStatus != "paid" || oh.PayType != "online" || c == nil || c.PaidIn || c.Cash != 0 || c.FeeCash != 8000 {
		t.Fatalf("H2 handed: %s %s %+v; paid by GCash, nothing handed over, 80.00 paid to the courier", oh.PaymentStatus, oh.PayType, oh.Courier)
	}
	checked(t, "PS-S21 H2 handed, 80.00 paid to the courier", oh.ID)
	if h := reconToday(t, p.store); h.Total != h0.Total || h.Cash.Counter != h0.Cash.Counter || h.Cash.CourierFee != h0.Cash.CourierFee+8000 ||
		h.Cash.Expected != h0.Cash.Expected-8000 {
		t.Fatalf("H2: takings %d → %d, counter %d → %d, fees in cash %d → %d, drawer %d → %d; hand-worked the same, the same, +80.00, −80.00",
			h0.Total, h.Total, h0.Cash.Counter, h.Cash.Counter, h0.Cash.CourierFee, h.Cash.CourierFee, h0.Cash.Expected, h.Cash.Expected)
	}

	// L: 300.00, 90.00 paid in cash, 210.00 handed over; back undelivered,
	// the courier keeps its fee
	l0 := reconToday(t, p.store)
	ol := p.packed(t, p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1}))
	in = lalamove("Ana", 9000)
	in.Due, in.FeeCash = i64(30000), i64(9000)
	ol, err = a.HandToCourier(ctx, ol.ID, in, p.staff)
	noErr(t, err)
	checked(t, "PS-S21 L handed, 90.00 paid to the courier", ol.ID)
	if l := reconToday(t, p.store); l.Cash.Expected != l0.Cash.Expected+21000 {
		t.Fatalf("L handed: drawer %d → %d; hand-worked +210.00", l0.Cash.Expected, l.Cash.Expected)
	}
	job = ol.Courier.ID
	ol, err = a.CourierFail(ctx, ol.ID, app.CourierFailInput{JobID: job, Code: "refused", Fee: i64(9000)}, p.staff)
	noErr(t, err)
	if ol.FulfillmentStatus != "delivery_failed" || ol.PaymentStatus != "unpaid" || ol.Courier != nil {
		t.Fatalf("L back: %s %s %+v; failed, unpaid again", ol.FulfillmentStatus, ol.PaymentStatus, ol.Courier)
	}
	checked(t, "PS-S21 L back, the courier keeps 90.00", ol.ID)
	if d := auditOf(t, ol.ID, "courier.failed"); d["paid_back"] != float64(30000) || d["fee_back"] != nil {
		t.Fatalf("L's audit %+v; 300.00 back to the courier, none of its fee back", d)
	}
	l := reconToday(t, p.store)
	if l.Total != l0.Total || l.Cash.Counter != l0.Cash.Counter || l.Cash.CourierFee != l0.Cash.CourierFee+9000 ||
		l.Cash.Expected != l0.Cash.Expected-9000 {
		t.Fatalf("L back: takings %d → %d, counter %d → %d, fees in cash %d → %d, drawer %d → %d; hand-worked the same, the same, +90.00, −90.00",
			l0.Total, l.Total, l0.Cash.Counter, l.Cash.Counter, l0.Cash.CourierFee, l.Cash.CourierFee, l0.Cash.Expected, l.Cash.Expected)
	}

	// L2: the same, the courier keeping 60.00: 30.00 of its fee back
	ol2 := p.packed(t, p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1}))
	in = lalamove("Ana", 9000)
	in.Due, in.FeeCash = i64(30000), i64(9000)
	ol2, err = a.HandToCourier(ctx, ol2.ID, in, p.staff)
	noErr(t, err)
	checked(t, "PS-S21 L2 handed, 90.00 paid to the courier", ol2.ID)
	ol2, err = a.CourierFail(ctx, ol2.ID, app.CourierFailInput{JobID: ol2.Courier.ID, Code: "unreachable", Fee: i64(6000)}, p.staff)
	noErr(t, err)
	checked(t, "PS-S21 L2 back, the courier keeps 60.00", ol2.ID)
	if d := auditOf(t, ol2.ID, "courier.failed"); d["paid_back"] != float64(30000) || d["fee_back"] != float64(3000) || d["fee"] != float64(6000) {
		t.Fatalf("L2's audit %+v; 300.00 back to the courier, 30.00 of its fee back, 60.00 kept", d)
	}
	l2 := reconToday(t, p.store)
	if l2.Total != l.Total || l2.Cash.CourierFee != l.Cash.CourierFee+6000 || l2.Cash.Expected != l.Cash.Expected-6000 {
		t.Fatalf("L2 back: takings %d → %d, fees in cash %d → %d, drawer %d → %d; hand-worked the same, +60.00, −60.00",
			l.Total, l2.Total, l.Cash.CourierFee, l2.Cash.CourierFee, l.Cash.Expected, l2.Cash.Expected)
	}

	// M: 300.00, the customer pays the courier's 60.00 at the door; it hands
	// over 280.00, the 20.00 it kept the store's at the counter
	om := p.packed(t, p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1}))
	om, err = a.BookCourier(ctx, om.ID, app.CourierInput{Service: "GrabExpress", Rider: "Leo", Fee: i64(6000), FeeBy: "customer"}, p.staff)
	noErr(t, err)
	m0 := reconToday(t, p.store)
	om, err = a.HandCourier(ctx, om.ID, app.CourierHandInput{JobID: om.Courier.ID, Due: i64(30000), FeeCash: i64(2000)}, p.staff)
	noErr(t, err)
	if c := om.Courier; om.PaymentStatus != "paid" || c == nil || c.Cash != 30000 || c.FeeCash != 2000 || c.Fee != 6000 || c.FeeBy != "customer" {
		t.Fatalf("M handed: %s %+v; paid 300.00, 20.00 kept by the courier, its fee 60.00 the customer's", om.PaymentStatus, om.Courier)
	}
	checked(t, "PS-S21 M handed, 280.00 handed over", om.ID)
	if m := reconToday(t, p.store); m.Total != m0.Total+30000 || m.Cash.CourierFee != m0.Cash.CourierFee+2000 ||
		m.Cash.Expected != m0.Cash.Expected+28000 {
		t.Fatalf("M: takings %d → %d, fees in cash %d → %d, drawer %d → %d; hand-worked +300.00, +20.00, +280.00", m0.Total, m.Total,
			m0.Cash.CourierFee, m.Cash.CourierFee, m0.Cash.Expected, m.Cash.Expected)
	}
	// called off once it had it: it keeps the 20.00, none comes back (not
	// a fee the store paid in cash)
	om, err = a.CourierCancel(ctx, om.ID, i64(0), "", p.staff, om.Courier.ID)
	noErr(t, err)
	checked(t, "PS-S21 M called off on the way", om.ID)
	if m := reconToday(t, p.store); m.Total != m0.Total || m.Cash.CourierFee != m0.Cash.CourierFee+2000 || m.Cash.Expected != m0.Cash.Expected-2000 {
		t.Fatalf("M off: takings %d → %d, fees in cash %d → %d, drawer %d → %d; hand-worked the same, +20.00, −20.00", m0.Total, m.Total,
			m0.Cash.CourierFee, m.Cash.CourierFee, m0.Cash.Expected, m.Cash.Expected)
	}
}

// The check over an order (PS13) says so when what the store paid a courier
// at the counter does not add up: a fee paid in cash that is not what was
// paid, more given back than the fee said less.
func TestCourierFeeCashCheckReports(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	o := p.packed(t, p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1}))
	in := lalamove("Rico", 9000)
	in.Due, in.FeeCash = i64(30000), i64(9000)
	o, err := a.HandToCourier(ctx, o.ID, in, p.staff)
	noErr(t, err)
	checked(t, "handed, 90.00 paid to the courier", o.ID)
	job := o.Courier.ID
	has := func(want string) {
		t.Helper()
		bad, err := a.CheckOrderMoney(ctx, o.ID)
		noErr(t, err)
		if !strings.Contains(strings.Join(bad, "\n"), want) {
			t.Fatalf("the check says %q; it has to say %q", bad, want)
		}
	}
	tamper(t, `UPDATE courier_jobs SET fee = 5000 WHERE id = $1`, job)
	has("PS13 courier")
	has("paid 9000 in cash at the counter, its fee says 5000")
	tamper(t, `UPDATE courier_jobs SET fee = 9000 WHERE id = $1`, job)
	checked(t, "the fee as paid again", o.ID)
	_, err = a.CourierFail(ctx, o.ID, app.CourierFailInput{JobID: job, Code: "refused"}, p.staff)
	noErr(t, err)
	checked(t, "back, the courier keeps its 90.00", o.ID)
	tamper(t, `UPDATE courier_jobs SET fee_back = 1000 WHERE id = $1`, job)
	has("paid 9000 in cash, kept 9000 of it, gave back 1000")
	// the made-up figures go again: the check over every order at the end
	// of the package (TestPricingCheckOverAllOrders) reads this one too
	tamper(t, `UPDATE courier_jobs SET fee_back = 0 WHERE id = $1`, job)
	checked(t, "the made-up figures taken out", o.ID)
}
