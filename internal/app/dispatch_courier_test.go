package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The dispatch desk, second batch, second half (docs/DISPATCH_DESIGN.md §13,
// §20; docs/PRICING_CHECK.md PS5–PS7, sample PS-S4; docs/BALANCE_CHECK.md
// B-S60): an outside courier, the orders on the same way, how busy the store
// is. Every number here was worked out by hand in those sections; never copy
// a number from the program's output into this file. Every step is checked.

// packed has the order made and packed, waiting for a rider nobody gave it.
func (p *psShop) packed(t *testing.T, o *app.Order) *app.Order {
	t.Helper()
	ctx, a := context.Background(), mapsOn()
	var err error
	for _, it := range o.Items {
		o, err = a.SetItemStatus(ctx, o.ID, it.ID, "ready", app.Actor{Type: "system"})
		noErr(t, err)
	}
	o, err = a.Pack(ctx, o.ID, 1, o.ManifestVersion, p.staff)
	noErr(t, err)
	return o
}

// lalamove: the staff type the platform's name, who came for the bag and the
// tracking link (§23).
func lalamove(rider string, fee int64) app.CourierInput {
	return app.CourierInput{Service: "Lalamove", Rider: rider, TrackURL: "https://share.lalamove.com/x", Fee: i64(fee)}
}

// PS-S4: D 371.00 + 49.00 = 420.00 paid online goes with Lalamove for 95.00;
// E 251.00 + 49.00 = 300.00 cash on delivery cannot (NOT_PAID). The order,
// the takings and the drawer stay as they were; the reconciliation lists
// 95.00 apart. A courier that did not come: back at the counter, its fee
// typed as 0.
func TestPricingSamplePSS4_Courier(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	var cat int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM menu_categories WHERE branch_id=$1 ORDER BY id LIMIT 1`, p.branchID).Scan(&cat))
	dItem, err := a.SaveItem(ctx, p.branchID, 0, app.ItemInput{Name: "D", Price: 37100, CategoryID: cat, Published: true,
		DeliveryAvailable: true, PickupAvailable: true})
	noErr(t, err)

	od := p.packed(t, p.staffOrder(t, p.cbd(), p.gcash, app.StaffLine{ItemID: dItem, Qty: 1}))
	oe := p.packed(t, p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1}))
	if od.Totals.Total != 42000 || od.Totals.DeliveryFee != 4900 || od.PaymentStatus != "paid" {
		t.Fatalf("D: %d fee %d %s; hand-worked 420.00, 49.00, paid", od.Totals.Total, od.Totals.DeliveryFee, od.PaymentStatus)
	}
	if oe.Totals.Total != 30000 || oe.PaymentStatus != "unpaid" || oe.Due != 30000 {
		t.Fatalf("E: %d %s due %d; hand-worked 300.00 unpaid, 300.00 at the door", oe.Totals.Total, oe.PaymentStatus, oe.Due)
	}
	checked(t, "PS-S4 D packed", od.ID)
	checked(t, "PS-S4 E packed", oe.ID)
	// at the door: D nothing (paid), E 300.00
	if _, mid, _ := boardCash(t, p.branchID, p.rider1); mid != 30000 {
		t.Fatalf("waiting: %d at the door, hand-worked 300.00", mid)
	}
	before := reconToday(t, p.store)

	// E: the courier would have to collect 300.00 for the store
	_, err = checkedCourier(a, ctx, oe.ID, lalamove("Rico", 9500), p.staff)
	wantCode(t, err, "NOT_PAID")
	if o, _ := a.GetOrder(ctx, oe.ID); o.FulfillmentStatus != "awaiting_handoff" {
		t.Fatalf("E moved: %s", o.FulfillmentStatus)
	}
	// what was typed is checked first: a platform's name, a rider of 100 characters at most, a fee of 0 or
	// more, a link that is a web page
	for _, in := range []app.CourierInput{{Rider: "x", Fee: i64(1)}, {Service: "  ", Fee: i64(1)},
		{Service: "Lalamove", Rider: strings.Repeat("骑", 101)}, {Service: "Lalamove", Fee: i64(-1)},
		{Service: "Lalamove", Fee: i64(1), TrackURL: "javascript:alert(1)"}} {
		_, err = checkedCourier(a, ctx, od.ID, in, p.staff)
		wantCode(t, err, "VALIDATION")
	}

	// the bag's ticket is checked as it goes to the courier (docs/HANDOFF_CHECK_DESIGN.md §6.1)
	_, err = a.HandToCourier(ctx, od.ID, lalamove("Rico 0917 555 0101", 9500), p.staff)
	wantCode(t, err, "CHECK_REQUIRED")
	// D goes with Lalamove for 95.00
	od, err = checkedCourier(a, ctx, od.ID, lalamove("Rico 0917 555 0101", 9500), p.staff)
	noErr(t, err)
	if od.FulfillmentStatus != "out_for_delivery" || od.Delivery != nil || od.Totals.Total != 42000 || od.PaymentStatus != "paid" {
		t.Fatalf("D handed: %s rider %+v %d %s; on the road, no rider, 420.00 paid", od.FulfillmentStatus, od.Delivery,
			od.Totals.Total, od.PaymentStatus)
	}
	checked(t, "PS-S4 D with the courier", od.ID)
	// the same tap again; another courier for it
	_, err = checkedCourier(a, ctx, od.ID, lalamove("Rico 0917 555 0101", 9500), p.staff)
	noErr(t, err)
	_, err = checkedCourier(a, ctx, od.ID, lalamove("Ben", 9500), p.staff)
	wantCode(t, err, "COURIER_ALREADY")
	b, err := a.Dispatch(ctx, p.branchID)
	noErr(t, err)
	if j := b.Couriers[od.ID]; j == nil || j.Fee != 9500 || j.Service != "Lalamove" || j.Rider != "Rico 0917 555 0101" || len(b.Couriers) != 1 {
		t.Fatalf("the board's couriers: %+v", b.Couriers)
	}
	if b.DueRight != 0 || b.DueMid != 30000 {
		t.Fatalf("at the door: waiting %d, on the road %d; hand-worked 300.00 (E) and 0 (D paid)", b.DueMid, b.DueRight)
	}

	// Lalamove delivered it: no cash, nobody's
	od, err = a.CourierDone(ctx, od.ID, p.staff)
	noErr(t, err)
	if od.FulfillmentStatus != "delivered" || od.PaymentStatus != "paid" || od.Totals.Total != 42000 {
		t.Fatalf("D delivered: %s %s %d", od.FulfillmentStatus, od.PaymentStatus, od.Totals.Total)
	}
	if c := cashOf(t, p.branchID, od.ID); c != nil {
		t.Fatalf("cash recorded for D: %+v", c)
	}
	var courier bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT (detail->>'courier')::bool FROM audit_logs WHERE order_id=$1 AND action='delivery.delivered'`,
		od.ID).Scan(&courier))
	if !courier {
		t.Fatal("the delivery's audit does not say a courier took it")
	}
	checked(t, "PS-S4 D delivered by the courier", od.ID)
	_, err = a.CourierDone(ctx, od.ID, p.staff)
	noErr(t, err)

	// G 256.00 paid: GrabExpress for 80.00 that never came; typed as 0
	og := p.packed(t, p.staffOrder(t, p.cbd(), p.gcash, app.StaffLine{ItemID: p.b, Qty: 1}))
	og, err = checkedCourier(a, ctx, og.ID, app.CourierInput{Service: "GrabExpress", Fee: i64(8000)}, p.staff)
	noErr(t, err)
	og, err = a.CourierCancel(ctx, og.ID, i64(0), "司机没来", p.staff)
	noErr(t, err)
	if og.FulfillmentStatus != "awaiting_handoff" || og.Delivery != nil || og.HandedOffAt != nil {
		t.Fatalf("G back: %s %+v", og.FulfillmentStatus, og.Delivery)
	}
	var gFee int64
	var gStatus string
	noErr(t, a.DB.QueryRow(ctx, `SELECT fee, status FROM courier_jobs WHERE order_id=$1`, og.ID).Scan(&gFee, &gStatus))
	if gFee != 0 || gStatus != "cancelled" {
		t.Fatalf("G's courier: %d %s; typed 0, cancelled", gFee, gStatus)
	}
	checked(t, "PS-S4 G back at the counter", og.ID)
	// it goes with one of the store's riders now; a courier cannot take it from them
	og, err = a.AssignRider(ctx, og.ID, p.rider1, p.staff)
	noErr(t, err)
	_, err = checkedCourier(a, ctx, og.ID, lalamove("Ben", 9000), p.staff)
	wantCode(t, err, "HAS_RIDER")
	checked(t, "PS-S4 G with Jun", og.ID)

	// the takings and the drawer as they were; the couriers apart: D 95.00 + G 0
	after := reconToday(t, p.store)
	if after.Total != before.Total+25600 || after.Net != before.Net+25600 || after.Cash != before.Cash {
		t.Fatalf("takings %d → %d, drawer %+v → %+v; hand-worked +256.00 (G paid online), the drawer the same",
			before.Total, after.Total, before.Cash, after.Cash)
	}
	if before.Couriers.Count != 0 || after.Couriers.Count != 2 || after.Couriers.Fee != 9500 {
		t.Fatalf("couriers %+v → %+v; hand-worked 2, 95.00", before.Couriers, after.Couriers)
	}
}

// PS-S8 (rule PS5, §23): the staff type any platform's name, who came for
// the bag and the link; the fee may be left out. H 207.00 + 49.00 = 256.00
// paid online goes with "Move It" (a name no list has), Rico on a
// motorbike, no fee: on the road, 256.00 paid; delivered, no cash. K, the
// same 256.00 paid, goes with Lalamove for 60.00. The takings +512.00 (H, K
// paid online today), the drawer the same; the reconciliation lists 2
// couriers, 0 + 60.00 = 60.00, in no total. The form offers the names typed
// before, the last first: Lalamove, Move It.
func TestPricingSamplePSS8_CourierTyped(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	before := reconToday(t, p.store)
	oh := p.packed(t, p.staffOrder(t, p.cbd(), p.gcash, app.StaffLine{ItemID: p.b, Qty: 1}))
	if oh.Totals.Total != 25600 || oh.Totals.DeliveryFee != 4900 || oh.PaymentStatus != "paid" {
		t.Fatalf("H: %d fee %d %s; hand-worked 256.00, 49.00, paid", oh.Totals.Total, oh.Totals.DeliveryFee, oh.PaymentStatus)
	}
	checked(t, "PS-S8 H packed", oh.ID)
	// at the door: nothing (paid)
	if _, mid, _ := boardCash(t, p.branchID, p.rider1); mid != 0 {
		t.Fatalf("waiting: %d at the door, hand-worked 0", mid)
	}
	moveIt := app.CourierInput{Service: " Move It ", Rider: " Rico · 0917 555 0101 · ABC 1234 ", TrackURL: "https://moveit.ph/t/x"}
	oh, err := checkedCourier(a, ctx, oh.ID, moveIt, p.staff)
	noErr(t, err)
	if oh.FulfillmentStatus != "out_for_delivery" || oh.Delivery != nil || oh.Totals.Total != 25600 || oh.PaymentStatus != "paid" {
		t.Fatalf("H handed: %s rider %+v %d %s; on the road, no rider, 256.00 paid", oh.FulfillmentStatus, oh.Delivery,
			oh.Totals.Total, oh.PaymentStatus)
	}
	checked(t, "PS-S8 H with Move It", oh.ID)
	// the same tap again: nothing more; the same platform with another rider is another courier
	_, err = checkedCourier(a, ctx, oh.ID, moveIt, p.staff)
	noErr(t, err)
	_, err = checkedCourier(a, ctx, oh.ID, app.CourierInput{Service: "Move It", Rider: "Ben"}, p.staff)
	wantCode(t, err, "COURIER_ALREADY")
	b, err := a.Dispatch(ctx, p.branchID)
	noErr(t, err)
	if j := b.Couriers[oh.ID]; j == nil || j.Service != "Move It" || j.Rider != "Rico · 0917 555 0101 · ABC 1234" ||
		j.TrackURL != "https://moveit.ph/t/x" || j.Fee != 0 {
		t.Fatalf("the board's courier: %+v; Move It, Rico as typed, the link, no fee", b.Couriers[oh.ID])
	}
	if b.DueRight != 0 {
		t.Fatalf("on the road at the door %d, hand-worked 0 (paid)", b.DueRight)
	}
	oh, err = a.CourierDone(ctx, oh.ID, p.staff)
	noErr(t, err)
	if oh.FulfillmentStatus != "delivered" || oh.PaymentStatus != "paid" || oh.Totals.Total != 25600 {
		t.Fatalf("H delivered: %s %s %d", oh.FulfillmentStatus, oh.PaymentStatus, oh.Totals.Total)
	}
	if c := cashOf(t, p.branchID, oh.ID); c != nil {
		t.Fatalf("cash recorded for H: %+v", c)
	}
	checked(t, "PS-S8 H delivered", oh.ID)

	ok := p.packed(t, p.staffOrder(t, p.cbd(), p.gcash, app.StaffLine{ItemID: p.b, Qty: 1}))
	ok, err = checkedCourier(a, ctx, ok.ID, lalamove("", 6000), p.staff)
	noErr(t, err)
	checked(t, "PS-S8 K with Lalamove", ok.ID)
	b, err = a.Dispatch(ctx, p.branchID)
	noErr(t, err)
	if len(b.CourierNames) != 2 || b.CourierNames[0] != "Lalamove" || b.CourierNames[1] != "Move It" {
		t.Fatalf("the names typed before %v; hand-worked Lalamove, Move It", b.CourierNames)
	}
	after := reconToday(t, p.store)
	if after.Total != before.Total+51200 || after.Cash != before.Cash {
		t.Fatalf("takings %d → %d, drawer %+v → %+v; hand-worked +512.00 (H, K paid online), the drawer the same",
			before.Total, after.Total, before.Cash, after.Cash)
	}
	if after.Couriers.Count != before.Couriers.Count+2 || after.Couriers.Fee != before.Couriers.Fee+6000 {
		t.Fatalf("couriers %+v → %+v; hand-worked 2 more, 0 + 60.00", before.Couriers, after.Couriers)
	}
}

// B-S60: an order the store balance paid in full has nothing to collect at
// the door: it goes with a courier although it shows unpaid till delivered
// (PS5), and is delivered paid by the balance, the balance untouched.
// Refund 300.00 into the balance; C 199.50 + 49.00 = 248.50 all from it,
// 51.50 left; the books: store_refund −300.00, store_sales +248.50, the
// customer 51.50; −300.00 + 248.50 + 51.50 = 0.
func TestBalanceSampleBS60_CourierBalancePaid(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	cust, phone := p.withBalanceOf(t, 30000)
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
	if o.Totals.Total != 24850 || o.CreditPaid != 24850 || o.Due != 0 || creditAt(t, cust, p.branchID) != 5150 {
		t.Fatalf("C: %d, balance %d, due %d, left %d; hand-worked 248.50, 248.50, 0, 51.50", o.Totals.Total, o.CreditPaid, o.Due,
			creditAt(t, cust, p.branchID))
	}
	o = p.packed(t, o)
	checked(t, "B-S60 packed", o.ID)
	o, err = checkedCourier(a, ctx, o.ID, lalamove("Rico", 7000), p.staff)
	noErr(t, err)
	checked(t, "B-S60 with the courier", o.ID)
	o, err = a.CourierDone(ctx, o.ID, p.staff)
	noErr(t, err)
	if o.FulfillmentStatus != "delivered" || o.PaymentStatus != "paid" || o.PayType != "credit" || o.CreditPaid != 24850 {
		t.Fatalf("C delivered: %s %s %s %d; paid by the balance, 248.50", o.FulfillmentStatus, o.PaymentStatus, o.PayType, o.CreditPaid)
	}
	if c := cashOf(t, p.branchID, o.ID); c != nil {
		t.Fatalf("cash recorded: %+v", c)
	}
	if c := creditAt(t, cust, p.branchID); c != 5150 {
		t.Fatalf("balance %d, hand-worked 51.50", c)
	}
	checked(t, "B-S60 delivered", o.ID)
	wantBooks(t, "B-S60", storeBooks(t, p.branchID), map[string]int64{"store_refund": -30000, "store_sales": 24850})
	walletClean(t)
}

// The orders on the same way (Q7): the same area, or pins 1.5 km apart at
// most; an order a rider has is no one's match.
func TestDispatchNearOrders(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	o1 := p.packed(t, p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.a, Qty: 1}))
	o2 := p.packed(t, p.staffOrder(t, p.at(0, 900), 0, app.StaffLine{ItemID: p.a, Qty: 1}))
	// either side of the line between 马卡蒂 CBD and 萨尔塞多村, 400 m apart
	o3 := p.packed(t, p.staffOrder(t, p.at(2800, -2000), 0, app.StaffLine{ItemID: p.a, Qty: 1}))
	o4 := p.packed(t, p.staffOrder(t, p.at(3200, -2000), 0, app.StaffLine{ItemID: p.a, Qty: 1}))
	// far away in BGC
	o5 := p.packed(t, p.staffOrder(t, p.bgcAt(), 0, app.StaffLine{ItemID: p.set, Qty: 2}))
	b, err := a.Dispatch(ctx, p.branchID)
	noErr(t, err)
	// o1 and o2 are 400 m apart in the same area; o3 is in it too, farther
	if n := b.Near[o1.ID]; n.With != o2.ID || !n.Zone || n.Metres < 390 || n.Metres > 410 {
		t.Fatalf("o1: %+v; hand-worked o2, the same area, 400 m", n)
	}
	if n := b.Near[o4.ID]; n.With != o3.ID || n.Zone || n.Metres < 390 || n.Metres > 410 {
		t.Fatalf("o4: %+v; hand-worked o3, another area, 400 m", n)
	}
	if n, ok := b.Near[o5.ID]; ok {
		t.Fatalf("o5 far away: %+v", n)
	}
	// o2 goes with Jun: o1's match is o3 now (the same area)
	_, err = a.AssignRider(ctx, o2.ID, p.rider1, p.staff)
	noErr(t, err)
	b, err = a.Dispatch(ctx, p.branchID)
	noErr(t, err)
	if _, ok := b.Near[o2.ID]; ok {
		t.Fatal("an order a rider has is marked")
	}
	if n := b.Near[o1.ID]; n.With != o3.ID && n.With != o4.ID {
		t.Fatalf("o1 after o2 went: %+v", n)
	}
}

// PS7: how busy the store is moves time only. Very busy (+30): the same cart
// costs the same, customers are told 25 + 30 = 55 minutes, an order accepted
// from now is promised 30 minutes later than one accepted before.
func TestPricingSamplePS7_BusyMovesTimeOnly(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	_, err := a.DB.Exec(ctx, `UPDATE delivery_zones SET eta_minutes=25 WHERE id=$1`, p.zoneID)
	noErr(t, err)
	at := p.cbd()
	quote := func() *app.Quote {
		t.Helper()
		q, err := a.CreateQuote(ctx, p.slug, app.QuoteInput{ServiceType: "delivery", Lat: &at[0], Lng: &at[1],
			Items: []app.QuoteLineInput{{ItemID: p.a, Qty: 1}}}, "")
		noErr(t, err)
		return q
	}
	eta := func() int {
		t.Helper()
		d, err := a.DeliveryTermsAt(ctx, p.slug, at[0], at[1])
		noErr(t, err)
		if d.EtaMinutes == nil || d.Fee != 4900 {
			t.Fatalf("terms %+v", d)
		}
		return *d.EtaMinutes
	}
	q0 := quote()
	if q0.Totals.Total != 37900 || q0.Totals.DeliveryFee != 4900 || eta() != 25 {
		t.Fatalf("normal: %d fee %d eta %d; hand-worked 379.00, 49.00, 25", q0.Totals.Total, q0.Totals.DeliveryFee, eta())
	}
	before := p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.a, Qty: 1})
	time.Sleep(5 * time.Millisecond)

	busy, err := a.SetBusy(ctx, p.branchID, 3, p.staff)
	noErr(t, err)
	if busy.Level != 3 || len(busy.Minutes) != 4 || busy.Minutes[3] != 30 || busy.Since == nil {
		t.Fatalf("busy %+v", busy)
	}
	q1 := quote()
	if q1.Totals != q0.Totals || eta() != 55 {
		t.Fatalf("very busy: %+v eta %d; hand-worked the same money, 55 minutes", q1.Totals, eta())
	}
	after := p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.a, Qty: 1})
	if after.Totals.Total != 37900 {
		t.Fatalf("very busy order %d, hand-worked 379.00", after.Totals.Total)
	}
	checked(t, "PS7 before", before.ID)
	checked(t, "PS7 after", after.ID)
	br, err := a.BranchByID(ctx, p.branchID)
	noErr(t, err)
	b, err := a.Dispatch(ctx, p.branchID)
	noErr(t, err)
	promised := func(o *app.Order, add int) {
		t.Helper()
		want := o.AcceptedAt.Add(time.Duration(br.PrepMinutes+25+add) * time.Minute)
		if got := b.Promise[o.ID]; !got.Equal(want) {
			t.Fatalf("%s promised %s, hand-worked accepted + %d + 25 + %d minutes = %s", o.PublicNo, got, br.PrepMinutes, add, want)
		}
	}
	promised(before, 0)
	promised(after, 30)
	if b.Busy.Level != 3 {
		t.Fatalf("board busy %+v", b.Busy)
	}

	// quiet: 25 − 15 = 10; an area of 15 minutes is told 5, never less
	_, err = a.SetBusy(ctx, p.branchID, 0, p.staff)
	noErr(t, err)
	if eta() != 10 {
		t.Fatalf("quiet eta %d, hand-worked 10", eta())
	}
	_, err = a.DB.Exec(ctx, `UPDATE delivery_zones SET eta_minutes=15 WHERE id=$1`, p.zoneID)
	noErr(t, err)
	if eta() != 5 {
		t.Fatalf("quiet eta %d, hand-worked 5", eta())
	}
	// the owner's minutes: −60 to 120, a busier level no fewer
	wantCode(t, a.SetBusyMinutes(ctx, p.branchID, []int{-15, 0, 15}, p.staff), "VALIDATION")
	wantCode(t, a.SetBusyMinutes(ctx, p.branchID, []int{-90, 0, 15, 30}, p.staff), "VALIDATION")
	wantCode(t, a.SetBusyMinutes(ctx, p.branchID, []int{0, -5, 15, 30}, p.staff), "VALIDATION")
	_, err = a.SetBusy(ctx, p.branchID, 4, p.staff)
	wantCode(t, err, "VALIDATION")
	noErr(t, a.SetBusyMinutes(ctx, p.branchID, []int{-10, 0, 20, 40}, p.staff))
	if eta() != 5 {
		t.Fatalf("quiet −10 on 15 = %d, hand-worked 5", eta())
	}
	_, err = a.DB.Exec(ctx, `UPDATE delivery_zones SET eta_minutes=25 WHERE id=$1`, p.zoneID)
	noErr(t, err)
	if eta() != 15 {
		t.Fatalf("quiet −10 on 25 = %d, hand-worked 15", eta())
	}
	if q := quote(); q.Totals != q0.Totals {
		t.Fatalf("quiet money %+v", q.Totals)
	}
}
