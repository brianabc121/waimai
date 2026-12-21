package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 送不到的外卖单第二批下 (docs/DELIVERY_FAIL_DESIGN.md §4.5, §8; rules SB1,
// SB2 and PS5, PS6 in docs/PRICING_CHECK.md, sample SB-S7; B-S69 in
// docs/BALANCE_CHECK.md): an outside courier that could not deliver brings
// the order back ("送失败带回"), and a failed delivery goes with a courier
// straight away. Every number here was worked out by hand in those
// sections; never copy a number from the program's output into this file.
// Every step is checked.

// SB-S7: E 251.00 + 49.00 = 300.00 cash on delivery goes with Lalamove for
// 90.00, the courier hands over 300.00 (PS-S13). It cannot reach the
// customer and brings it back: the 300.00 goes back to it, E is unpaid
// with no way of paying, 300.00 at the door, the takings, the counter's
// cash and the drawer as before it left, the fee 90.00 as typed; E is a
// failed delivery like a rider's, the customer told. Sent again with Jun:
// 300.00 at the door, the takings +300.00 once delivered (in Jun's hands).
func TestPricingSampleSBS7_CourierFailed(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	cust, _ := customer(t)
	before := reconToday(t, p.store)

	oe := p.packed(t, p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1}))
	_, err := a.DB.Exec(ctx, `UPDATE orders SET customer_id=$2 WHERE id=$1`, oe.ID, cust)
	noErr(t, err)
	if oe.Totals.Total != 30000 || oe.PaymentStatus != "unpaid" || oe.Due != 30000 {
		t.Fatalf("E: %d %s due %d; hand-worked 300.00 unpaid, 300.00 at the door", oe.Totals.Total, oe.PaymentStatus, oe.Due)
	}
	checked(t, "SB-S7 E packed", oe.ID)
	oe, err = withCourier(t, a, oe.ID, 30000, "Mark", 9000, p.staff)
	noErr(t, err)
	if oe.PaymentStatus != "paid" || oe.PayType != "cash" || oe.FulfillmentStatus != "out_for_delivery" {
		t.Fatalf("E handed: %s %s %s; paid in cash, on the road", oe.PaymentStatus, oe.PayType, oe.FulfillmentStatus)
	}
	checked(t, "SB-S7 E with the courier, paid", oe.ID)
	mid := reconToday(t, p.store)
	if mid.Total != before.Total+30000 || mid.Cash.Counter != before.Cash.Counter+30000 || mid.Cash.Expected != before.Cash.Expected+30000 {
		t.Fatalf("takings %d → %d, counter %d → %d, drawer %d → %d; hand-worked +300.00 each", before.Total, mid.Total,
			before.Cash.Counter, mid.Cash.Counter, before.Cash.Expected, mid.Cash.Expected)
	}

	// the courier could not reach the customer and brought it back
	oe, err = a.CourierFail(ctx, oe.ID, app.CourierFailInput{Code: "unreachable", Reason: "按门铃没人"}, p.staff)
	noErr(t, err)
	if oe.FulfillmentStatus != "delivery_failed" || oe.PaymentStatus != "unpaid" || oe.PayType != "" || oe.Due != 30000 ||
		oe.Totals.Total != 30000 || oe.FailFault != "customer" || oe.Delivery != nil {
		t.Fatalf("E back: %s %s pay %q due %d %d fault %q rider %+v; hand-worked a failed delivery, unpaid, no way of paying, "+
			"300.00 at the door, the customer's side, no rider", oe.FulfillmentStatus, oe.PaymentStatus, oe.PayType, oe.Due,
			oe.Totals.Total, oe.FailFault, oe.Delivery)
	}
	f := oe.CourierFail
	if f == nil || f.Service != "Lalamove" || f.Rider != "Mark" || f.Code != "unreachable" || f.Reason != "按门铃没人" || f.Fee != 9000 ||
		f.FailedAt == nil || f.RemindAt == nil || f.RemindAt.Sub(*f.FailedAt) != 15*time.Minute || f.FailedBy == "" {
		t.Fatalf("what the store sees: %+v; Lalamove, Mark, cannot reach, the words, 90.00, reminded 15 minutes after, who said so", f)
	}
	if d := auditOf(t, oe.ID, "courier.failed"); d["paid_back"] != float64(30000) || d["fee"] != float64(9000) || d["code"] != "unreachable" {
		t.Fatalf("the audit: %+v; 300.00 back to the courier, fee 90.00, cannot reach", d)
	}
	if k, args := orderMessage(t, oe.ID); k != "order.delivery_failed" || args["code"] != "unreachable" {
		t.Fatalf("the customer told %q %v", k, args)
	}
	checked(t, "SB-S7 E back, the money back to the courier", oe.ID)
	back := reconToday(t, p.store)
	if back.Total != before.Total || back.Cash.Counter != before.Cash.Counter || back.Cash.Expected != before.Cash.Expected {
		t.Fatalf("takings %d → %d, counter %d → %d, drawer %d → %d; hand-worked all as before it left", before.Total, back.Total,
			before.Cash.Counter, back.Cash.Counter, before.Cash.Expected, back.Cash.Expected)
	}
	if back.Couriers.Count != before.Couriers.Count+1 || back.Couriers.Fee != before.Couriers.Fee+9000 {
		t.Fatalf("couriers %+v → %+v; hand-worked 1 more, 90.00", before.Couriers, back.Couriers)
	}
	b, err := a.Dispatch(ctx, p.branchID)
	noErr(t, err)
	if b.Couriers[oe.ID] != nil || b.DueMid != 30000 {
		t.Fatalf("the desk: courier %+v, waiting %d at the door; hand-worked none, 300.00", b.Couriers[oe.ID], b.DueMid)
	}
	// the same tap again: nothing more
	again, err := a.CourierFail(ctx, oe.ID, app.CourierFailInput{Code: "unreachable"}, p.staff)
	noErr(t, err)
	if again.Version != oe.Version || again.PaymentStatus != "unpaid" {
		t.Fatalf("again: version %d → %d, %s", oe.Version, again.Version, again.PaymentStatus)
	}
	q, err := a.FailCloseQuote(ctx, nil, oe.ID)
	noErr(t, err)
	if q.Code != "unreachable" || q.Fault != "customer" || q.Paid != 0 {
		t.Fatalf("the close dialog: %+v; cannot reach, the customer's side, nothing paid", q)
	}
	sheet, err := a.ShiftCountSheet(ctx, p.branchID, "")
	noErr(t, err)
	if len(sheet.Failed) != 1 || sheet.Failed[0].Code != "unreachable" || sheet.Failed[0].Rider != "Lalamove" || sheet.Failed[0].FailedAt == nil {
		t.Fatalf("the counting sheet's failed deliveries: %+v; E, cannot reach, Lalamove", sheet.Failed)
	}

	// sent again with Jun: 300.00 at the door
	oe, err = a.Redeliver(ctx, oe.ID, p.rider1, p.staff)
	noErr(t, err)
	if oe.FulfillmentStatus != "awaiting_handoff" || oe.Delivery == nil || oe.Delivery.RiderID != p.rider1 || oe.Delivery.Status != "assigned" ||
		oe.CourierFail != nil || oe.Due != 30000 || oe.PaymentStatus != "unpaid" {
		t.Fatalf("E to Jun: %s %+v courier %+v due %d %s; hand-worked waiting for Jun, 300.00 at the door", oe.FulfillmentStatus,
			oe.Delivery, oe.CourierFail, oe.Due, oe.PaymentStatus)
	}
	checked(t, "SB-S7 E sent again with Jun", oe.ID)
	oe, err = checkedPickup(a, ctx, oe.Delivery.ID, p.rider1)
	noErr(t, err)
	oe, err = a.RiderDeliver(ctx, oe.Delivery.ID, p.rider1, 30000)
	noErr(t, err)
	if c := cashOf(t, p.branchID, oe.ID); oe.PaymentStatus != "paid" || c == nil || c.AmountCollected != 30000 {
		t.Fatalf("E by Jun: %s %+v; paid, Jun took 300.00", oe.PaymentStatus, c)
	}
	checked(t, "SB-S7 E delivered by Jun", oe.ID)
	if done := reconToday(t, p.store); done.Total != before.Total+30000 || done.Cash.RiderCollected != before.Cash.RiderCollected+30000 ||
		done.Cash.Counter != before.Cash.Counter {
		t.Fatalf("takings %d → %d, riders %d → %d, counter %d → %d; hand-worked +300.00, +300.00, the same", before.Total, done.Total,
			before.Cash.RiderCollected, done.Cash.RiderCollected, before.Cash.Counter, done.Cash.Counter)
	}
}

// SB2: a delivery that failed goes with a courier straight away. G 300.00
// cash on delivery, Jun cannot find the address and the desk reports it:
// the courier hands over 300.00 as it leaves (PS5), Jun is off it; it
// delivers. H 300.00: the courier brings it back, another courier takes
// it, it delivers. A courier that did not come ("没来取") tells the
// customer another is found. What a courier is told is checked: the four
// reasons, the words for "other", the fee.
func TestCourierFailEdges(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	cust, _ := customer(t)
	before := reconToday(t, p.store)

	og := p.packed(t, p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1}))
	_, err := a.CourierFail(ctx, og.ID, app.CourierFailInput{Code: "unreachable"}, p.staff)
	wantCode(t, err, "NO_COURIER")
	og, err = a.AssignRider(ctx, og.ID, p.rider1, p.staff)
	noErr(t, err)
	og, err = checkedPickup(a, ctx, og.Delivery.ID, p.rider1)
	noErr(t, err)
	og, err = a.StaffFail(ctx, og.ID, app.FailInput{Code: "address"}, p.staff)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE orders SET redeliver_asked_at=now() WHERE id=$1`, og.ID)
	noErr(t, err)
	checked(t, "SB2 G failed with Jun", og.ID)
	og, err = withCourier(t, a, og.ID, 30000, "Rico", 8000, p.staff)
	noErr(t, err)
	if og.FulfillmentStatus != "out_for_delivery" || og.Delivery != nil || og.PaymentStatus != "paid" || og.PayType != "cash" ||
		og.RedeliverAskedAt != nil || og.CourierFail != nil {
		t.Fatalf("G with the courier: %s rider %+v %s %s asked %v; on the road, Jun off it, paid in cash, the ask answered",
			og.FulfillmentStatus, og.Delivery, og.PaymentStatus, og.PayType, og.RedeliverAskedAt)
	}
	if d := auditOf(t, og.ID, "courier.handed"); d["failed_before"] != true || d["failed_rider_id"] != float64(p.rider1) || d["paid_in"] != float64(30000) {
		t.Fatalf("the hand-over: %+v; failed before, Jun's, 300.00 paid in", d)
	}
	checked(t, "SB2 G with the courier, paid", og.ID)
	og, err = a.CourierDone(ctx, og.ID, p.staff)
	noErr(t, err)
	if og.FulfillmentStatus != "delivered" || og.PaymentStatus != "paid" || og.Totals.Total != 30000 {
		t.Fatalf("G delivered: %s %s %d", og.FulfillmentStatus, og.PaymentStatus, og.Totals.Total)
	}
	checked(t, "SB2 G delivered by the courier", og.ID)

	// what is said of a courier that came back is checked
	oh := p.packed(t, p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1}))
	_, err = a.DB.Exec(ctx, `UPDATE orders SET customer_id=$2 WHERE id=$1`, oh.ID, cust)
	noErr(t, err)
	oh, err = withCourier(t, a, oh.ID, 30000, "Ben", 7000, p.staff)
	noErr(t, err)
	for _, in := range []app.CourierFailInput{{Code: "vehicle"}, {Code: ""}, {Code: "other"}, {Code: "other", Reason: "  "},
		{Code: "refused", Fee: i64(-1)}} {
		_, err = a.CourierFail(ctx, oh.ID, in, p.staff)
		wantCode(t, err, "VALIDATION")
	}
	oh, err = a.CourierFail(ctx, oh.ID, app.CourierFailInput{Code: "other", Reason: "楼下保安不让进", Fee: i64(0)}, p.staff)
	noErr(t, err)
	if oh.FailFault != "" || oh.CourierFail == nil || oh.CourierFail.Code != "other" || oh.CourierFail.Fee != 0 || oh.PaymentStatus != "unpaid" {
		t.Fatalf("H back: fault %q %+v %s; not said, other, fee 0, unpaid", oh.FailFault, oh.CourierFail, oh.PaymentStatus)
	}
	checked(t, "SB2 H back with the courier, fee 0", oh.ID)
	_, err = a.CourierDone(ctx, oh.ID, p.staff)
	wantCode(t, err, "NO_COURIER")
	_, err = a.CourierCancel(ctx, oh.ID, nil, "", p.staff)
	wantCode(t, err, "NO_COURIER")
	// another courier takes it straight away and delivers
	oh, err = withCourier(t, a, oh.ID, 30000, "Ana", 6000, p.staff)
	noErr(t, err)
	if oh.FulfillmentStatus != "out_for_delivery" || oh.PaymentStatus != "paid" || oh.CourierFail != nil {
		t.Fatalf("H with another courier: %s %s %+v", oh.FulfillmentStatus, oh.PaymentStatus, oh.CourierFail)
	}
	checked(t, "SB2 H with another courier, paid", oh.ID)
	// the courier does not come: the customer is told another is found
	oh, err = a.CourierCancel(ctx, oh.ID, nil, "", p.staff)
	noErr(t, err)
	if k, _ := orderMessage(t, oh.ID); k != "order.courier_off" {
		t.Fatalf("the customer told %q; another rider is found", k)
	}
	if oh.FulfillmentStatus != "awaiting_handoff" || oh.PaymentStatus != "unpaid" || oh.CourierFail != nil {
		t.Fatalf("H waiting again: %s %s %+v", oh.FulfillmentStatus, oh.PaymentStatus, oh.CourierFail)
	}
	checked(t, "SB2 H the courier did not come", oh.ID)
	oh, err = withCourier(t, a, oh.ID, 30000, "Ana", 6000, p.staff)
	noErr(t, err)
	oh, err = a.CourierDone(ctx, oh.ID, p.staff)
	noErr(t, err)
	checked(t, "SB2 H delivered by the courier", oh.ID)
	after := reconToday(t, p.store)
	if after.Total != before.Total+60000 || after.Cash.Counter != before.Cash.Counter+60000 ||
		after.Couriers.Count != before.Couriers.Count+4 || after.Couriers.Fee != before.Couriers.Fee+8000+0+6000+6000 {
		// G with Rico 80.00; H with Ben, back, fee typed 0; with Ana 60.00, did not come (as typed); with Ana 60.00
		t.Fatalf("takings %d → %d, counter %d → %d, couriers %+v → %+v; hand-worked +600.00, +600.00, 4 more, 200.00",
			before.Total, after.Total, before.Cash.Counter, after.Cash.Counter, before.Couriers, after.Couriers)
	}
}

// B-S69 (SB1, SB3, PS6, W4): an order a store balance paid in part, back
// with its courier and closed for the customer's side. Refund 100.00 into
// the balance; C 199.50 + 49.00 = 248.50, 100.00 from it, 148.50 at the
// door; the courier hands over 148.50 and brings it back: 148.50 back to
// the courier, C unpaid, 100.00 still from the balance; closed for the
// customer's side keeping 50.00: nothing paid in advance, so Kp = 0,
// Kc = 50.00; 50.00 back to the balance (100.00 − 50.00), the balance row
// of the takings +50.00. The books: placed store_refund −100.00 (where the
// balance came from), store_sales +100.00; closed the return of 50.00 takes
// it from store_sales back to the customer: store_refund −100.00,
// store_sales +50.00, the customer 50.00.
func TestBalanceSampleBS69_CourierFailedClosed(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	cust, phone := p.withBalanceOf(t, 10000)
	before := reconToday(t, p.store)
	at := p.cbd()
	q, err := a.CreateQuote(ctx, p.slug, app.QuoteInput{ServiceType: "delivery", Lat: &at[0], Lng: &at[1],
		Items: []app.QuoteLineInput{{ItemID: p.c, Qty: 1}}}, phone)
	noErr(t, err)
	placed, err := a.PlaceOrder(ctx, p.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann",
		AddressLine: "Ayala Tower", UseCredit: true})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	o, err = a.Accept(ctx, o.ID, 0, p.staff)
	noErr(t, err)
	o = p.packed(t, o)
	if o.Totals.Total != 24850 || o.CreditPaid != 10000 || o.Due != 14850 || creditAt(t, cust, p.branchID) != 0 {
		t.Fatalf("C: %d, balance %d, due %d, left %d; hand-worked 248.50, 100.00, 148.50, 0", o.Totals.Total, o.CreditPaid, o.Due,
			creditAt(t, cust, p.branchID))
	}
	checked(t, "B-S69 packed", o.ID)
	wantBooks(t, "B-S69 placed", storeBooks(t, p.branchID), map[string]int64{"store_refund": -10000, "store_sales": 10000})
	o, err = withCourier(t, a, o.ID, 14850, "Rico", 7000, p.staff)
	noErr(t, err)
	checked(t, "B-S69 with the courier, paid", o.ID)
	o, err = a.CourierFail(ctx, o.ID, app.CourierFailInput{Code: "refused"}, p.staff)
	noErr(t, err)
	if o.PaymentStatus != "unpaid" || o.CreditPaid != 10000 || o.Due != 14850 || o.FailFault != "customer" {
		t.Fatalf("C back: %s balance %d due %d fault %q; hand-worked unpaid, 100.00, 148.50, the customer's side", o.PaymentStatus,
			o.CreditPaid, o.Due, o.FailFault)
	}
	checked(t, "B-S69 back with the courier", o.ID)
	wantBooks(t, "B-S69 back", storeBooks(t, p.branchID), map[string]int64{"store_refund": -10000, "store_sales": 10000})
	if r := reconToday(t, p.store); r.Cash.Counter != before.Cash.Counter {
		t.Fatalf("counter %d → %d; hand-worked as before", before.Cash.Counter, r.Cash.Counter)
	}
	fq, err := a.FailCloseQuote(ctx, nil, o.ID)
	noErr(t, err)
	if fq.Paid != 10000 || fq.Prepaid != 0 || fq.Credit != 10000 || fq.Code != "refused" || fq.Fault != "customer" {
		t.Fatalf("the close dialog: %+v; 100.00 paid, all from the balance, refused, the customer's side", fq)
	}
	paid := int64(10000)
	o, err = a.CloseFailed(ctx, o.ID, app.CloseFailInput{Code: "refused", Fault: "customer", Kept: 5000, ExpectPaid: &paid}, p.staff)
	noErr(t, err)
	if o.AcceptanceStatus != "cancelled" || o.FailKept != 5000 || o.CreditPaid != 5000 || creditAt(t, cust, p.branchID) != 5000 {
		t.Fatalf("C closed: %s kept %d balance paid %d left %d; hand-worked cancelled, 50.00, 50.00, 50.00 back", o.AcceptanceStatus,
			o.FailKept, o.CreditPaid, creditAt(t, cust, p.branchID))
	}
	checked(t, "B-S69 closed keeping 50.00", o.ID)
	wantBooks(t, "B-S69 closed", storeBooks(t, p.branchID), map[string]int64{"store_refund": -10000, "store_sales": 5000})
	r := reconToday(t, p.store)
	if r.Total != before.Total+5000 || reconRow(r, "store_credit") != reconRow(before, "store_credit")+5000 || r.FailKept != before.FailKept+5000 ||
		r.Cash.Counter != before.Cash.Counter {
		t.Fatalf("takings %d → %d, balance row %d → %d, kept %d → %d, counter %d → %d; hand-worked +50.00, +50.00, +50.00, the same",
			before.Total, r.Total, reconRow(before, "store_credit"), reconRow(r, "store_credit"), before.FailKept, r.FailKept,
			before.Cash.Counter, r.Cash.Counter)
	}
	walletClean(t)
}
