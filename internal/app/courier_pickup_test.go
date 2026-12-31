package app_test

import (
	"context"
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
	oe, err = a.EditCourier(ctx, oe.ID, app.CourierEditInput{JobID: job, Service: "Lalamove", Rider: "Rico 0917 555 0101 · NBC 1234",
		TrackURL: "https://share.lalamove.com/x", Fee: i64(9000), FeeBy: "store_cash"}, p.staff)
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
