package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// courierOwes is the cash page's line for what the order's outside courier
// handed over too much, nil when there is none.
func courierOwes(t *testing.T, branchID, orderID int64) *app.OverpaidOrder {
	t.Helper()
	list, err := testApp.OverpaidOrders(context.Background(), branchID)
	noErr(t, err)
	for i := range list {
		if list[i].OrderID == orderID && list[i].To == app.PayeeCourier {
			return &list[i]
		}
	}
	return nil
}

// overRows is how many rows say money of the order went back to the payee.
func overRows(t *testing.T, orderID int64, payee string) (n int, sum int64) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*), COALESCE(sum(amount), 0) FROM order_overpaid_refunds
		WHERE order_id=$1 AND payee=$2`, orderID, payee).Scan(&n, &sum))
	return
}

// PS-S18 (rule PS12; brian 2026-12-23 chose "加提示，记下退款"): what an
// outside courier handed over as it left beyond what the order comes to
// afterwards goes back to the courier, in cash, once it delivered; it is no
// takings and not the customer's.
//
// E  F 251.00 + delivery 49.00 = 300.00, cash on delivery. Rico leaves with
// it and hands over 300.00. On the way the address moves at 20.00 typed:
// 251.00 + 20.00 = 271.00. Rico handed over 300.00 − 271.00 = 29.00 too
// much. Nothing goes back before he delivered. Delivered: 30.00 is refused
// (more than 29.00), 10.00 goes back, then the other 29.00 − 10.00 = 19.00,
// then nothing more.
// The day: takings +271.00, counter +271.00, from couriers too much +29.00,
// drawer +271.00 + 29.00 = +300.00 (what Rico handed over). With the 29.00
// back: drawer +300.00 − 29.00 = +271.00.
//
// K  rice 159.00 + 49.00 = 208.00 paid by GCash; F added: 208.00 + 251.00 =
// 459.00, 251.00 at the door. Rico hands over 251.00. On the way 20.00
// typed: 459.00 − 49.00 + 20.00 = 430.00. In for it 208.00 + 251.00 =
// 459.00, 459.00 − 430.00 = 29.00 too much, all of it Rico's (he handed over
// 251.00); the customer paid nothing too much. GCash +208.00, the cash
// difference 251.00 − 29.00 = +222.00, takings 208.00 + 222.00 = +430.00,
// drawer +222.00 + 29.00 = +251.00; with the 29.00 back +222.00.
//
// L  the same as K before the address moved (459.00: GCash 208.00, Rico
// 251.00). After Rico left the staff make it 159.00 ("补偿"). In for it
// 459.00, 459.00 − 159.00 = 300.00 too much: Rico's 251.00 first, the
// customer's 300.00 − 251.00 = 49.00, by GCash. GCash +159.00 and +49.00 to
// give back, no cash difference, drawer +251.00 until Rico has it back.
//
// G  300.00 cash on delivery, Ben hands over 300.00, 20.00 typed on the way
// (271.00, 29.00 too much), then Ben is called off: all 300.00 he handed
// over goes back (PS6), nothing is too much any more and the order waits
// unpaid at 271.00.
//
// M  the customer has 100.00 in the store balance and orders F: 251.00 +
// 49.00 = 300.00, the balance pays 100.00, 200.00 at the door. Rico hands
// over 200.00. On the way 20.00 typed: 271.00. The balance has its part
// back first (P4): it pays 271.00 − 200.00 = 71.00 and 100.00 − 71.00 =
// 29.00 is in the balance again; 71.00 + 200.00 = 271.00, so Rico handed
// over nothing too much and still takes 200.00 at the door.
func TestPricingSamplePSS18_CourierHandedOverTooMuch(t *testing.T) {
	g := newGZShop(t, nil)
	ctx, a := context.Background(), mapsOn()
	gcash := payPH(t, g.store)
	f := g.item(t, "f251", 25100)
	before := g.recon(t)
	lower := func(id int64) (*app.Order, error) {
		return a.EditOrderDetails(ctx, id, "", moveIn(g.salcedoAt(), "Salcedo Tower", i64(2000)), g.staff)
	}
	back := func(id int64, amount *int64, key string) (*app.Order, error) {
		return a.RefundOverpaid(ctx, id, app.OverpaidInput{To: app.PayeeCourier, Amount: amount, Note: "现金退给跑腿", IdemKey: key}, g.staff)
	}

	// E: cash on delivery
	oe := g.packed(t, g.staffOrder(t, g.cbd(), 0, app.StaffLine{ItemID: f, Qty: 1}))
	if oe.Totals.Total != 30000 || oe.PaymentStatus != "unpaid" || oe.Due != 30000 {
		t.Fatalf("E: %d %s due %d; hand-worked 251.00 + 49.00 = 300.00 unpaid", oe.Totals.Total, oe.PaymentStatus, oe.Due)
	}
	oe, err := withCourier(t, a, oe.ID, 30000, "Rico", 9000, g.staff)
	noErr(t, err)
	if oe.PaymentStatus != "paid" || jobCash(t, oe.ID) != 30000 || oe.CourierOver != 0 || oe.CourierOverOwed != 0 {
		t.Fatalf("E handed: %s, the courier handed %d, too much %d; hand-worked paid, 300.00, nothing too much", oe.PaymentStatus,
			jobCash(t, oe.ID), oe.CourierOver)
	}
	checked(t, "PS-S18 E with the courier, paid", oe.ID)
	// what the edit says before it is saved
	q, err := a.QuoteOrderDetails(ctx, oe.ID, moveIn(g.salcedoAt(), "Salcedo Tower", i64(2000)))
	noErr(t, err)
	if q.Money == nil || q.Money.TotalFrom != 30000 || q.Money.TotalTo != 27100 || q.Money.CourierOverFrom != 0 ||
		q.Money.CourierOverTo != 2900 || q.Money.OverpaidTo != 0 || q.Money.CollectTo != 0 {
		t.Fatalf("E quoted: %+v; hand-worked 300.00 → 271.00, the courier's too much 0 → 29.00, nothing the customer's, nothing to collect", q.Money)
	}
	oe, err = lower(oe.ID)
	noErr(t, err)
	if oe.Totals.Total != 27100 || oe.Totals.DeliveryFee != 2000 || oe.PaymentStatus != "paid" || oe.AmountReceived == nil ||
		*oe.AmountReceived != 30000 || oe.CourierOver != 2900 || oe.CourierOverBack != 0 || oe.CourierOverOwed != 2900 ||
		oe.CourierOverOpen || oe.Overpaid != 0 || oe.OverpaidOwed != 0 {
		t.Fatalf("E lowered on the way: %d fee %d %s received %v, the courier's too much %d back %d owed %d open %v, the customer's %d; "+
			"hand-worked 251.00 + 20.00 = 271.00, paid, 300.00 in, 300.00 − 271.00 = 29.00 the courier's, not to give back yet, "+
			"nothing the customer's", oe.Totals.Total, oe.Totals.DeliveryFee, oe.PaymentStatus, oe.AmountReceived, oe.CourierOver,
			oe.CourierOverBack, oe.CourierOverOwed, oe.CourierOverOpen, oe.Overpaid)
	}
	if oe.CourierOverCash != 30000 || oe.CourierOverBy == "" {
		t.Fatalf("E on the order page: the courier %q handed %d; hand-worked 300.00 and its name", oe.CourierOverBy, oe.CourierOverCash)
	}
	checked(t, "PS-S18 E, a lower fee typed on the way", oe.ID)
	if c := courierOwes(t, g.branchID, oe.ID); c == nil || c.Owed != 2900 || c.Open || c.Received != 30000 || c.Total != 27100 ||
		c.PayType != "cash" || c.Courier == "" {
		t.Fatalf("E on the cash page: %+v; hand-worked the courier handed 300.00, 271.00 needed, 29.00 owed, not yet", c)
	}
	_, err = back(oe.ID, nil, uniq("k"))
	wantCode(t, err, "OVERPAID_NOT_YET")
	// the customer's button is not the courier's
	_, err = a.RefundOverpaid(ctx, oe.ID, app.OverpaidInput{IdemKey: uniq("k")}, g.staff)
	wantCode(t, err, "NOT_OVERPAID")
	mid := g.recon(t)
	if mid.Total != before.Total+27100 || mid.Cash.Counter != before.Cash.Counter+27100 ||
		mid.Overpaid.CourierIn != before.Overpaid.CourierIn+2900 || mid.Overpaid.CourierOut != before.Overpaid.CourierOut ||
		mid.Overpaid.CourierOwed != before.Overpaid.CourierOwed+2900 || mid.Overpaid.CourierOwedOrders != before.Overpaid.CourierOwedOrders+1 ||
		mid.Cash.CourierOver != before.Cash.CourierOver+2900 || mid.Cash.Expected != before.Cash.Expected+30000 ||
		mid.Overpaid.In != before.Overpaid.In || mid.Overpaid.Owed != before.Overpaid.Owed {
		t.Fatalf("E on the way: takings %d → %d, counter %d → %d, couriers' too much in %d → %d owed %d → %d (%d → %d orders), drawer %d → %d, "+
			"customers' too much %d → %d; hand-worked +271.00, +271.00, +29.00, +29.00 (one order), +300.00, the same",
			before.Total, mid.Total, before.Cash.Counter, mid.Cash.Counter, before.Overpaid.CourierIn, mid.Overpaid.CourierIn,
			before.Overpaid.CourierOwed, mid.Overpaid.CourierOwed, before.Overpaid.CourierOwedOrders, mid.Overpaid.CourierOwedOrders,
			before.Cash.Expected, mid.Cash.Expected, before.Overpaid.In, mid.Overpaid.In)
	}
	oe, err = a.CourierDone(ctx, oe.ID, g.staff)
	noErr(t, err)
	if oe.FulfillmentStatus != "delivered" || oe.PaymentStatus != "paid" || oe.Totals.Total != 27100 || jobCash(t, oe.ID) != 30000 ||
		oe.CourierOverOwed != 2900 || !oe.CourierOverOpen {
		t.Fatalf("E delivered: %s %s %d, the courier handed %d, owed %d open %v; hand-worked delivered, paid 271.00, 300.00 handed over, "+
			"29.00 to give back now", oe.FulfillmentStatus, oe.PaymentStatus, oe.Totals.Total, jobCash(t, oe.ID), oe.CourierOverOwed,
			oe.CourierOverOpen)
	}
	if d := auditOf(t, oe.ID, "courier.done"); d["over"] != float64(2900) {
		t.Fatalf("the audit of the courier's delivery: %+v; 29.00 too much", d)
	}
	checked(t, "PS-S18 E delivered by the courier", oe.ID)
	_, err = back(oe.ID, i64(3000), uniq("k"))
	if err == nil || errCode(err) != "VALIDATION" {
		t.Fatalf("30.00 back of 29.00: %v; refused", err)
	}
	_, err = back(oe.ID, i64(0), uniq("k"))
	if err == nil || errCode(err) != "VALIDATION" {
		t.Fatalf("0.00 back: %v; refused", err)
	}
	_, err = a.RefundOverpaid(ctx, oe.ID, app.OverpaidInput{To: "rider", IdemKey: uniq("k")}, g.staff)
	if err == nil || errCode(err) != "VALIDATION" {
		t.Fatalf("back to a payee unknown: %v; refused", err)
	}
	key := uniq("k")
	oe, err = back(oe.ID, i64(1000), key)
	noErr(t, err)
	if oe.CourierOver != 2900 || oe.CourierOverBack != 1000 || oe.CourierOverOwed != 1900 || !oe.CourierOverOpen ||
		len(oe.CourierOverRefunds) != 1 || oe.CourierOverRefunds[0].Amount != 1000 || oe.CourierOverRefunds[0].PayType != "cash" ||
		oe.CourierOverRefunds[0].Note != "现金退给跑腿" || len(oe.OverpaidRefunds) != 0 || oe.OverpaidBack != 0 {
		t.Fatalf("E 10.00 back: too much %d back %d owed %d open %v, rows %+v, the customer's %+v; hand-worked 29.00, 10.00, 19.00, in cash, "+
			"none the customer's", oe.CourierOver, oe.CourierOverBack, oe.CourierOverOwed, oe.CourierOverOpen, oe.CourierOverRefunds,
			oe.OverpaidRefunds)
	}
	// the answer lost, the button pressed again: nothing twice
	oe, err = back(oe.ID, i64(1000), key)
	noErr(t, err)
	if n, sum := overRows(t, oe.ID, "courier"); n != 1 || sum != 1000 || oe.CourierOverOwed != 1900 {
		t.Fatalf("pressed again: %d rows, %d back, owed %d; hand-worked one row of 10.00, 19.00 owed", n, sum, oe.CourierOverOwed)
	}
	if d := auditOf(t, oe.ID, "courier.over_refunded"); d["amount"] != float64(1000) || d["owed"] != float64(2900) {
		t.Fatalf("the audit of the money back: %+v; 10.00 of 29.00", d)
	}
	checked(t, "PS-S18 E, 10.00 back to the courier", oe.ID)
	oe, err = back(oe.ID, nil, uniq("k"))
	noErr(t, err)
	if oe.CourierOverBack != 2900 || oe.CourierOverOwed != 0 || oe.CourierOverOpen || len(oe.CourierOverRefunds) != 2 ||
		oe.CourierOverRefunds[1].Amount != 1900 {
		t.Fatalf("E the rest back: back %d owed %d open %v rows %+v; hand-worked 10.00 + 19.00 = 29.00, nothing owed", oe.CourierOverBack,
			oe.CourierOverOwed, oe.CourierOverOpen, oe.CourierOverRefunds)
	}
	_, err = back(oe.ID, nil, uniq("k"))
	wantCode(t, err, "NOT_OVERPAID")
	if c := courierOwes(t, g.branchID, oe.ID); c != nil {
		t.Fatalf("E still on the cash page: %+v", c)
	}
	if n, _ := overRows(t, oe.ID, "customer"); n != 0 {
		t.Fatalf("%d rows say E's customer had money back; none", n)
	}
	checked(t, "PS-S18 E, all 29.00 back to the courier", oe.ID)
	doneE := g.recon(t)
	if doneE.Total != before.Total+27100 || doneE.Cash.Counter != before.Cash.Counter+27100 ||
		doneE.Overpaid.CourierIn != before.Overpaid.CourierIn+2900 || doneE.Overpaid.CourierOut != before.Overpaid.CourierOut+2900 ||
		doneE.Overpaid.CourierOwed != before.Overpaid.CourierOwed || doneE.Overpaid.CourierOwedOrders != before.Overpaid.CourierOwedOrders ||
		doneE.Cash.CourierOver != before.Cash.CourierOver || doneE.Cash.Expected != before.Cash.Expected+27100 ||
		doneE.Overpaid.Out != before.Overpaid.Out || doneE.Overpaid.CashOut != before.Overpaid.CashOut ||
		doneE.Cash.Overpaid != before.Cash.Overpaid {
		t.Fatalf("E done: takings %d → %d, counter %d → %d, couriers' too much in %d → %d out %d → %d owed %d → %d, drawer %d → %d, "+
			"customers' money back %d → %d; hand-worked +271.00, +271.00, +29.00, +29.00, the same, +271.00, the same",
			before.Total, doneE.Total, before.Cash.Counter, doneE.Cash.Counter, before.Overpaid.CourierIn, doneE.Overpaid.CourierIn,
			before.Overpaid.CourierOut, doneE.Overpaid.CourierOut, before.Overpaid.CourierOwed, doneE.Overpaid.CourierOwed,
			before.Cash.Expected, doneE.Cash.Expected, before.Overpaid.Out, doneE.Overpaid.Out)
	}

	// K: paid in advance, the difference in cash as it leaves, then smaller
	prepaidWithF := func(step string) *app.Order {
		t.Helper()
		o := g.staffOrder(t, g.cbd(), gcash, app.StaffLine{ItemID: g.rice, Qty: 1})
		if o.Totals.Total != 20800 || o.PaymentStatus != "paid" {
			t.Fatalf("%s: %d %s; hand-worked 159.00 + 49.00 = 208.00 paid", step, o.Totals.Total, o.PaymentStatus)
		}
		r, err := a.StaffAddon(ctx, o.ID, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: f, Qty: 1}}}, g.staff)
		noErr(t, err)
		o = g.packed(t, r.Order)
		if o.Totals.Total != 45900 || o.PaymentStatus != "unpaid" || o.Due != 25100 {
			t.Fatalf("%s with F: %d %s due %d; hand-worked 208.00 + 251.00 = 459.00, unpaid, 251.00 at the door", step, o.Totals.Total,
				o.PaymentStatus, o.Due)
		}
		o, err = withCourier(t, a, o.ID, 25100, "Rico", 0, g.staff)
		noErr(t, err)
		if o.PaymentStatus != "paid" || jobCash(t, o.ID) != 25100 || o.CourierOver != 0 || o.Overpaid != 0 {
			t.Fatalf("%s handed: %s, the courier handed %d, too much %d, the customer's %d; hand-worked paid, 251.00, nothing too much",
				step, o.PaymentStatus, jobCash(t, o.ID), o.CourierOver, o.Overpaid)
		}
		checked(t, "PS-S18 "+step+" with the courier, paid", o.ID)
		return o
	}
	ok := prepaidWithF("K")
	ok, err = lower(ok.ID)
	noErr(t, err)
	if ok.Totals.Total != 43000 || ok.PaymentStatus != "paid" || ok.PayType != "online" || ok.CourierOver != 2900 ||
		ok.CourierOverOwed != 2900 || ok.CourierOverOpen || ok.Overpaid != 0 || ok.OverpaidOwed != 0 {
		t.Fatalf("K lowered on the way: %d %s %s, the courier's too much %d owed %d open %v, the customer's %d; hand-worked "+
			"459.00 − 49.00 + 20.00 = 430.00, paid, GCash, 459.00 − 430.00 = 29.00 the courier's, nothing the customer's",
			ok.Totals.Total, ok.PaymentStatus, ok.PayType, ok.CourierOver, ok.CourierOverOwed, ok.CourierOverOpen, ok.Overpaid)
	}
	checked(t, "PS-S18 K, a lower fee typed on the way", ok.ID)
	ok, err = a.CourierDone(ctx, ok.ID, g.staff)
	noErr(t, err)
	if ok.PaymentStatus != "paid" || ok.Totals.Total != 43000 || jobCash(t, ok.ID) != 25100 || !ok.CourierOverOpen {
		t.Fatalf("K delivered: %s %d, the courier handed %d, open %v; hand-worked paid 430.00, 251.00 handed over, 29.00 to give back now",
			ok.PaymentStatus, ok.Totals.Total, jobCash(t, ok.ID), ok.CourierOverOpen)
	}
	checked(t, "PS-S18 K delivered by the courier", ok.ID)
	midK := g.recon(t)
	if midK.Total != doneE.Total+43000 || reconRow(midK, "online") != reconRow(doneE, "online")+20800 ||
		midK.Cash.TopUp != doneE.Cash.TopUp+22200 || midK.Cash.Counter != doneE.Cash.Counter+22200 ||
		midK.Overpaid.CourierIn != doneE.Overpaid.CourierIn+2900 || midK.Cash.Expected != doneE.Cash.Expected+25100 ||
		midK.Overpaid.In != doneE.Overpaid.In || midK.Overpaid.Owed != doneE.Overpaid.Owed {
		t.Fatalf("K delivered: takings %d → %d, GCash %d → %d, cash difference %d → %d, counter %d → %d, couriers' too much %d → %d, "+
			"drawer %d → %d, customers' too much %d → %d; hand-worked +430.00, +208.00, +222.00, +222.00, +29.00, +251.00, the same",
			doneE.Total, midK.Total, reconRow(doneE, "online"), reconRow(midK, "online"), doneE.Cash.TopUp, midK.Cash.TopUp,
			doneE.Cash.Counter, midK.Cash.Counter, doneE.Overpaid.CourierIn, midK.Overpaid.CourierIn, doneE.Cash.Expected,
			midK.Cash.Expected, doneE.Overpaid.In, midK.Overpaid.In)
	}
	ok, err = back(ok.ID, nil, uniq("k"))
	noErr(t, err)
	if ok.CourierOverBack != 2900 || ok.CourierOverOwed != 0 || len(ok.OverpaidRefunds) != 0 {
		t.Fatalf("K back: %d owed %d, the customer's rows %+v; hand-worked 29.00 back, nothing owed, none the customer's",
			ok.CourierOverBack, ok.CourierOverOwed, ok.OverpaidRefunds)
	}
	checked(t, "PS-S18 K, 29.00 back to the courier", ok.ID)
	doneK := g.recon(t)
	if doneK.Total != midK.Total || doneK.Cash.Expected != doneE.Cash.Expected+22200 || doneK.Cash.CourierOver != before.Cash.CourierOver ||
		reconRow(doneK, "online") != reconRow(midK, "online") || doneK.Cash.TopUp != midK.Cash.TopUp {
		t.Fatalf("K done: takings %d → %d, drawer %d → %d, couriers' too much in the drawer %d; hand-worked the same, +222.00, none",
			midK.Total, doneK.Total, doneE.Cash.Expected, doneK.Cash.Expected, doneK.Cash.CourierOver)
	}

	// L: smaller by more than the courier handed over
	ol := prepaidWithF("L")
	pv, err := a.PreviewOrderAdjust(ctx, ol.ID, app.Adjust{Mode: "set_total", Amount: 15900, Reason: "补偿"})
	noErr(t, err)
	if pv.Total != 15900 || pv.Door == nil || pv.Door.CourierOverFrom != 0 || pv.Door.CourierOverTo != 25100 ||
		pv.Door.OverpaidFrom != 0 || pv.Door.OverpaidTo != 4900 {
		t.Fatalf("L previewed: %d, %+v; hand-worked 159.00, the courier's too much 0 → 251.00, the customer's 0 → 49.00", pv.Total, pv.Door)
	}
	ol, err = a.SetOrderAdjust(ctx, ol.ID, 0, app.Adjust{Mode: "set_total", Amount: 15900, Reason: "补偿"}, g.staff)
	noErr(t, err)
	if ol.Totals.Total != 15900 || ol.PaymentStatus != "paid" || ol.CourierOver != 25100 || ol.CourierOverOwed != 25100 ||
		ol.Overpaid != 4900 || ol.OverpaidOwed != 4900 || ol.CourierOverOpen || ol.OverpaidOpen {
		t.Fatalf("L made 159.00 on the way: %d %s, the courier's too much %d owed %d, the customer's %d owed %d, open %v %v; hand-worked "+
			"459.00 − 159.00 = 300.00 too much: the courier's 251.00, the customer's 49.00, neither to give back yet",
			ol.Totals.Total, ol.PaymentStatus, ol.CourierOver, ol.CourierOverOwed, ol.Overpaid, ol.OverpaidOwed, ol.CourierOverOpen,
			ol.OverpaidOpen)
	}
	checked(t, "PS-S18 L, made 159.00 on the way", ol.ID)
	ol, err = a.CourierDone(ctx, ol.ID, g.staff)
	noErr(t, err)
	checked(t, "PS-S18 L delivered by the courier", ol.ID)
	midL := g.recon(t)
	if midL.Total != doneK.Total+15900 || reconRow(midL, "online") != reconRow(doneK, "online")+15900 ||
		midL.Cash.TopUp != doneK.Cash.TopUp || midL.Cash.Counter != doneK.Cash.Counter ||
		midL.Overpaid.CourierIn != doneK.Overpaid.CourierIn+25100 || midL.Overpaid.In != doneK.Overpaid.In+4900 ||
		midL.Overpaid.CashIn != doneK.Overpaid.CashIn || midL.Cash.Expected != doneK.Cash.Expected+25100 {
		t.Fatalf("L delivered: takings %d → %d, GCash %d → %d, cash difference %d → %d, counter %d → %d, couriers' too much %d → %d, "+
			"customers' too much %d → %d (cash %d → %d), drawer %d → %d; hand-worked +159.00, +159.00, the same, the same, +251.00, "+
			"+49.00 (no cash), +251.00", doneK.Total, midL.Total, reconRow(doneK, "online"), reconRow(midL, "online"), doneK.Cash.TopUp,
			midL.Cash.TopUp, doneK.Cash.Counter, midL.Cash.Counter, doneK.Overpaid.CourierIn, midL.Overpaid.CourierIn,
			doneK.Overpaid.In, midL.Overpaid.In, doneK.Overpaid.CashIn, midL.Overpaid.CashIn, doneK.Cash.Expected, midL.Cash.Expected)
	}
	// each has its own back: the courier 251.00 in cash, the customer 49.00 by GCash
	_, err = back(ol.ID, i64(25101), uniq("k"))
	if err == nil || errCode(err) != "VALIDATION" {
		t.Fatalf("251.01 back to the courier of 251.00: %v; refused", err)
	}
	_, err = a.RefundOverpaid(ctx, ol.ID, app.OverpaidInput{Amount: i64(4901), IdemKey: uniq("k")}, g.staff)
	if err == nil || errCode(err) != "VALIDATION" {
		t.Fatalf("49.01 back to the customer of 49.00: %v; refused", err)
	}
	ol, err = back(ol.ID, nil, uniq("k"))
	noErr(t, err)
	ol, err = a.RefundOverpaid(ctx, ol.ID, app.OverpaidInput{IdemKey: uniq("k")}, g.staff)
	noErr(t, err)
	if ol.CourierOverBack != 25100 || ol.CourierOverOwed != 0 || ol.OverpaidBack != 4900 || ol.OverpaidOwed != 0 ||
		len(ol.CourierOverRefunds) != 1 || ol.CourierOverRefunds[0].PayType != "cash" ||
		len(ol.OverpaidRefunds) != 1 || ol.OverpaidRefunds[0].PayType != "online" {
		t.Fatalf("L back: the courier's %d owed %d %+v, the customer's %d owed %d %+v; hand-worked 251.00 in cash, 49.00 by GCash",
			ol.CourierOverBack, ol.CourierOverOwed, ol.CourierOverRefunds, ol.OverpaidBack, ol.OverpaidOwed, ol.OverpaidRefunds)
	}
	checked(t, "PS-S18 L, 251.00 back to the courier and 49.00 to the customer", ol.ID)
	doneL := g.recon(t)
	if doneL.Cash.Expected != doneK.Cash.Expected || doneL.Overpaid.CourierOut != midL.Overpaid.CourierOut+25100 ||
		doneL.Overpaid.Out != midL.Overpaid.Out+4900 || doneL.Overpaid.CashOut != midL.Overpaid.CashOut ||
		doneL.Total != midL.Total {
		t.Fatalf("L done: drawer %d → %d, to couriers %d → %d, to customers %d → %d (cash %d → %d), takings %d → %d; hand-worked the same "+
			"as before L, +251.00, +49.00 (no cash), the same", doneK.Cash.Expected, doneL.Cash.Expected, midL.Overpaid.CourierOut,
			doneL.Overpaid.CourierOut, midL.Overpaid.Out, doneL.Overpaid.Out, midL.Overpaid.CashOut, doneL.Overpaid.CashOut,
			midL.Total, doneL.Total)
	}

	// G: the courier called off has all it handed over back; nothing is too much
	og := g.packed(t, g.staffOrder(t, g.cbd(), 0, app.StaffLine{ItemID: f, Qty: 1}))
	og, err = withCourier(t, a, og.ID, 30000, "Ben", 0, g.staff)
	noErr(t, err)
	og, err = lower(og.ID)
	noErr(t, err)
	if og.CourierOver != 2900 {
		t.Fatalf("G lowered on the way: the courier's too much %d; hand-worked 29.00", og.CourierOver)
	}
	checked(t, "PS-S18 G, a lower fee typed on the way", og.ID)
	og, err = a.CourierCancel(ctx, og.ID, nil, "", g.staff)
	noErr(t, err)
	if og.PaymentStatus != "unpaid" || og.Totals.Total != 27100 || og.Due != 27100 || og.AmountReceived != nil || og.CourierOver != 0 ||
		og.CourierOverOwed != 0 {
		t.Fatalf("G back: %s %d due %d received %v, too much %d; hand-worked unpaid, 271.00, 271.00 at the door, nothing received, "+
			"nothing too much", og.PaymentStatus, og.Totals.Total, og.Due, og.AmountReceived, og.CourierOver)
	}
	if d := auditOf(t, og.ID, "courier.cancelled"); d["paid_back"] != float64(30000) {
		t.Fatalf("the audit of the courier called off: %+v; 300.00 back to the courier", d)
	}
	_, err = back(og.ID, nil, uniq("k"))
	wantCode(t, err, "NOT_OVERPAID")
	checked(t, "PS-S18 G back at the counter", og.ID)
	if r := g.recon(t); r.Total != doneL.Total || r.Cash.Expected != doneL.Cash.Expected ||
		r.Overpaid.CourierIn != doneL.Overpaid.CourierIn || r.Overpaid.CourierOwed != doneL.Overpaid.CourierOwed {
		t.Fatalf("G back: takings %d → %d, drawer %d → %d, couriers' too much %d → %d; hand-worked the same (G took nothing)",
			doneL.Total, r.Total, doneL.Cash.Expected, r.Cash.Expected, doneL.Overpaid.CourierIn, r.Overpaid.CourierIn)
	}

	// M: a store balance has its part back first (P4)
	h := g.item(t, "h100", 10000)
	cust, phone := customer(t)
	q0, err := a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: h, Qty: 1}}}, phone)
	noErr(t, err)
	placed, err := a.PlaceOrder(ctx, g.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q0.ID, CustomerName: "Ann"})
	noErr(t, err)
	first, err := a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	first = finishPickup(t, first, g.staff)
	_, _, err = a.Refund(ctx, first.ID, app.RefundInput{Lines: refundLines(itemByName(first, "h100").ID, 1), Reason: "x",
		ToCredit: true, Consent: "phone", Amount: i64(10000)}, g.staff)
	noErr(t, err)
	if c := creditAt(t, cust, g.branchID); c != 10000 {
		t.Fatalf("M: balance %d; 100.00 given", c)
	}
	at := g.cbd()
	q0, err = a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "delivery", Lat: &at[0], Lng: &at[1],
		Items: []app.QuoteLineInput{{ItemID: f, Qty: 1}}}, phone)
	noErr(t, err)
	placed, err = a.PlaceOrder(ctx, g.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q0.ID, CustomerName: "Ann",
		AddressLine: "Ayala Tower", UseCredit: true})
	noErr(t, err)
	om, err := a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	if om.Totals.Total != 30000 || om.CreditPaid != 10000 || om.Due != 20000 || creditAt(t, cust, g.branchID) != 0 {
		t.Fatalf("M placed: %d, the balance paid %d, due %d, balance left %d; hand-worked 300.00, 100.00, 200.00 at the door, 0",
			om.Totals.Total, om.CreditPaid, om.Due, creditAt(t, cust, g.branchID))
	}
	om, err = a.Accept(ctx, om.ID, 0, g.staff)
	noErr(t, err)
	om = g.packed(t, om)
	om, err = withCourier(t, a, om.ID, 20000, "Rico", 0, g.staff)
	noErr(t, err)
	if om.PaymentStatus != "paid" || jobCash(t, om.ID) != 20000 {
		t.Fatalf("M handed: %s, the courier handed %d; hand-worked paid, 200.00", om.PaymentStatus, jobCash(t, om.ID))
	}
	checked(t, "PS-S18 M with the courier, paid", om.ID)
	om, err = lower(om.ID)
	noErr(t, err)
	if om.Totals.Total != 27100 || om.CreditPaid != 7100 || om.PaymentStatus != "paid" || om.CourierOver != 0 || om.Overpaid != 0 ||
		creditAt(t, cust, g.branchID) != 2900 || jobCash(t, om.ID) != 20000 {
		t.Fatalf("M lowered on the way: %d, the balance paid %d, %s, the courier's too much %d, the customer's %d, balance %d, "+
			"the courier handed %d; hand-worked 271.00, 271.00 − 200.00 = 71.00, paid, nothing too much, 29.00 in the balance again, 200.00",
			om.Totals.Total, om.CreditPaid, om.PaymentStatus, om.CourierOver, om.Overpaid, creditAt(t, cust, g.branchID), jobCash(t, om.ID))
	}
	checked(t, "PS-S18 M, a lower fee typed on the way", om.ID)
	om, err = a.CourierDone(ctx, om.ID, g.staff)
	noErr(t, err)
	if om.CourierOverOpen || om.CourierOverOwed != 0 {
		t.Fatalf("M delivered: the courier's too much %d open %v; none", om.CourierOverOwed, om.CourierOverOpen)
	}
	_, err = back(om.ID, nil, uniq("k"))
	wantCode(t, err, "NOT_OVERPAID")
	checked(t, "PS-S18 M delivered by the courier", om.ID)
	walletClean(t)
}

// The check itself (PS12): money written down as back to a courier beyond
// what it handed over too much, or before it delivered, is reported.
func TestCourierOverCheckReports(t *testing.T) {
	g := newGZShop(t, nil)
	ctx, a := context.Background(), mapsOn()
	f := g.item(t, "f251", 25100)
	o := g.packed(t, g.staffOrder(t, g.cbd(), 0, app.StaffLine{ItemID: f, Qty: 1}))
	o, err := withCourier(t, a, o.ID, 30000, "Rico", 0, g.staff)
	noErr(t, err)
	o, err = a.EditOrderDetails(ctx, o.ID, "", moveIn(g.salcedoAt(), "Salcedo Tower", i64(2000)), g.staff)
	noErr(t, err)
	checked(t, "lowered on the way", o.ID)
	put := func(amount int64) {
		t.Helper()
		_, err := testApp.DB.Exec(ctx, `INSERT INTO order_overpaid_refunds (order_id, branch_id, amount, pay_type, method, payee)
			VALUES ($1,$2,$3,'cash','cash','courier')`, o.ID, g.branchID, amount)
		noErr(t, err)
	}
	has := func(want string) {
		t.Helper()
		bad, err := a.CheckOrderMoney(ctx, o.ID)
		noErr(t, err)
		if !strings.Contains(strings.Join(bad, "\n"), want) {
			t.Fatalf("the check says %q; it has to say %q", bad, want)
		}
	}
	// before the courier delivered
	put(1000)
	has("PS12 gave 1000 back to a courier of an order accepted, out_for_delivery")
	_, err = a.CourierDone(ctx, o.ID, g.staff)
	noErr(t, err)
	checked(t, "delivered, 10.00 back", o.ID)
	// more than the 29.00 it handed over too much
	put(2000)
	has("PS12 gave back 3000 of 2900 a courier handed over beyond the amount")
	// the rows made up here go again: the check over every order at the end
	// of the package (TestPricingCheckOverAllOrders) reads this one too
	tamper(t, `DELETE FROM order_overpaid_refunds WHERE order_id = $1 AND payee = 'courier'`, o.ID)
	checked(t, "the made-up rows taken out", o.ID)
}
