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
// E 251.00 + 49.00 = 300.00 cash on delivery waits in the middle (a courier
// collecting it is PS-S13). The order, the takings and the drawer stay as
// they were; the reconciliation lists 95.00 apart. A courier that did not
// come: back at the counter, its fee typed as 0.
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

// courierDue is what the desk shows the courier hands over: the cash due at
// the door (PS1, LQ4).
func courierDue(t *testing.T, id int64) int64 {
	t.Helper()
	o, err := testApp.GetOrder(context.Background(), id)
	noErr(t, err)
	if o.CashDue != nil {
		return *o.CashDue
	}
	return o.Due
}

// withCourier hands the order to Lalamove, the desk saying the courier
// hands over due.
func withCourier(t *testing.T, a *app.App, id, due int64, rider string, fee int64, actor app.Actor) (*app.Order, error) {
	t.Helper()
	in := lalamove(rider, fee)
	in.Due = &due
	return checkedCourier(a, context.Background(), id, in, actor)
}

// PS-S13 (rules PS5, PS6, LQ5; brian 2026-12-21: a courier's order is no
// matter of what is to collect at the door, and the courier hands the store
// the money as it leaves): E 251.00 + 49.00 = 300.00 cash on delivery goes
// with Lalamove for 90.00, the courier hands over 300.00: E is paid in cash
// then, the drawer +300.00 at the counter, the takings +300.00, nobody's
// cash_collections. Delivered: nothing more. The courier sent it by GCash
// after all: the order page says so, the drawer −300.00, the online row
// +300.00.
func TestPricingSamplePSS13_CourierPaysAsItLeaves(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	before := reconToday(t, p.store)

	oe := p.packed(t, p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1}))
	if oe.Totals.Total != 30000 || oe.PaymentStatus != "unpaid" || oe.Due != 30000 || courierDue(t, oe.ID) != 30000 {
		t.Fatalf("E: %d %s due %d; hand-worked 300.00 unpaid, 300.00 at the door", oe.Totals.Total, oe.PaymentStatus, oe.Due)
	}
	checked(t, "PS-S13 E packed", oe.ID)
	if _, mid, _ := boardCash(t, p.branchID, p.rider1); mid != 30000 {
		t.Fatalf("waiting: %d at the door, hand-worked 300.00", mid)
	}
	// the desk showed 299.00: not what is due now, nothing recorded
	_, err := withCourier(t, a, oe.ID, 29900, "Rico", 9000, p.staff)
	wantCode(t, err, "AMOUNT_CHANGED")
	if o, _ := a.GetOrder(ctx, oe.ID); o.FulfillmentStatus != "awaiting_handoff" || o.PaymentStatus != "unpaid" {
		t.Fatalf("E after a wrong amount: %s %s", o.FulfillmentStatus, o.PaymentStatus)
	}
	oe, err = withCourier(t, a, oe.ID, 30000, "Rico", 9000, p.staff)
	noErr(t, err)
	if oe.FulfillmentStatus != "out_for_delivery" || oe.Delivery != nil || oe.PaymentStatus != "paid" || oe.PayType != "cash" ||
		oe.Totals.Total != 30000 || oe.Totals.CashRound != 0 {
		t.Fatalf("E handed: %s rider %+v %s %s %d round %d; on the road, no rider, paid in cash 300.00, nothing rounded",
			oe.FulfillmentStatus, oe.Delivery, oe.PaymentStatus, oe.PayType, oe.Totals.Total, oe.Totals.CashRound)
	}
	checked(t, "PS-S13 E with the courier, paid", oe.ID)
	b, err := a.Dispatch(ctx, p.branchID)
	noErr(t, err)
	if j := b.Couriers[oe.ID]; j == nil || !j.PaidIn || j.Cash != 30000 || j.Fee != 9000 {
		t.Fatalf("the courier: %+v; paid in 300.00, fee 90.00", b.Couriers[oe.ID])
	}
	if b.DueMid != 0 || b.DueRight != 0 {
		t.Fatalf("at the door: waiting %d, on the road %d; hand-worked 0, 0 (paid)", b.DueMid, b.DueRight)
	}
	if held, _, _ := boardCash(t, p.branchID, p.rider1); held != 0 {
		t.Fatalf("Jun holds %d, hand-worked 0", held)
	}
	if c := cashOf(t, p.branchID, oe.ID); c != nil {
		t.Fatalf("a rider's cash recorded for E: %+v", c)
	}
	if d := auditOf(t, oe.ID, "courier.handed"); d["paid_in"] != float64(30000) {
		t.Fatalf("the hand-over's audit: %+v; 300.00 paid in", d)
	}
	mid := reconToday(t, p.store)
	if mid.Total != before.Total+30000 || mid.Cash.Counter != before.Cash.Counter+30000 ||
		mid.Cash.Expected != before.Cash.Expected+30000 || mid.Cash.RiderCollected != before.Cash.RiderCollected {
		t.Fatalf("takings %d → %d, counter %d → %d, drawer %d → %d, riders %d → %d; hand-worked +300.00, +300.00, +300.00, the same",
			before.Total, mid.Total, before.Cash.Counter, mid.Cash.Counter, before.Cash.Expected, mid.Cash.Expected,
			before.Cash.RiderCollected, mid.Cash.RiderCollected)
	}
	if mid.Couriers.Count != before.Couriers.Count+1 || mid.Couriers.Fee != before.Couriers.Fee+9000 {
		t.Fatalf("couriers %+v → %+v; hand-worked 1 more, 90.00", before.Couriers, mid.Couriers)
	}

	// delivered: nothing more is taken
	oe, err = a.CourierDone(ctx, oe.ID, p.staff)
	noErr(t, err)
	if oe.FulfillmentStatus != "delivered" || oe.PaymentStatus != "paid" || oe.PayType != "cash" || oe.Totals.Total != 30000 {
		t.Fatalf("E delivered: %s %s %s %d", oe.FulfillmentStatus, oe.PaymentStatus, oe.PayType, oe.Totals.Total)
	}
	if d := auditOf(t, oe.ID, "delivery.delivered"); d["courier"] != true || d["amount_collected"] != float64(0) {
		t.Fatalf("the delivery's audit: %+v; a courier, nothing taken at the door", d)
	}
	checked(t, "PS-S13 E delivered by the courier", oe.ID)
	if done := reconToday(t, p.store); done.Total != mid.Total || done.Cash.Counter != mid.Cash.Counter || done.Cash.Expected != mid.Cash.Expected {
		t.Fatalf("delivered: takings %d → %d, counter %d → %d, drawer %d → %d; hand-worked the same", mid.Total, done.Total,
			mid.Cash.Counter, done.Cash.Counter, mid.Cash.Expected, done.Cash.Expected)
	}

	// the courier sent the 300.00 by GCash: the drawer gives it to the online row
	oe, err = a.SetOrderPayment(ctx, oe.ID, app.PayInput{Type: "online", ChannelID: p.gcash}, p.staff)
	noErr(t, err)
	if oe.PayType != "online" || oe.PaymentStatus != "paid" || oe.Totals.Total != 30000 {
		t.Fatalf("E by GCash: %s %s %d", oe.PayType, oe.PaymentStatus, oe.Totals.Total)
	}
	checked(t, "PS-S13 E corrected to GCash", oe.ID)
	after := reconToday(t, p.store)
	if after.Total != before.Total+30000 || after.Cash.Counter != before.Cash.Counter || after.Cash.Expected != before.Cash.Expected ||
		reconRow(after, "online") != reconRow(before, "online")+30000 {
		t.Fatalf("takings %d → %d, counter %d → %d, drawer %d → %d, online %d → %d; hand-worked +300.00, the same, the same, +300.00",
			before.Total, after.Total, before.Cash.Counter, after.Cash.Counter, before.Cash.Expected, after.Cash.Expected,
			reconRow(before, "online"), reconRow(after, "online"))
	}
}

// PS-S14 (rules PS5, PS6, LQ5, P1): a courier called off has back what it
// handed over. G 251.00 + 49.00 = 300.00 cash on delivery: the courier hands
// over 300.00, then does not come: G unpaid again, 300.00 at the door, the
// drawer and the takings as before; Jun takes it and collects 300.00.
// K 207.00 + 49.00 = 256.00 paid by GCash, F 251.00 added: 507.00, 251.00
// at the door: the courier hands over 251.00 (the difference, in cash), is
// called off (256.00 paid in advance stays, 251.00 at the door again), goes
// again and delivers it. C 199.50 + 49.00 = 248.50 with 248.20 of balance,
// cash to ₱1 down: 0.30 left, 0.00 in cash: the courier hands over 0.00,
// 0.30 rounded off, 248.20 paid (review 4985cb9 C-4 kept it from a courier;
// no more); called off: 248.50 again, 0.30 left.
func TestPricingSamplePSS14_CourierCalledOff(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	before := reconToday(t, p.store)

	og := p.packed(t, p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1}))
	og, err := withCourier(t, a, og.ID, 30000, "Ben", 0, p.staff)
	noErr(t, err)
	if og.PaymentStatus != "paid" || og.PayType != "cash" {
		t.Fatalf("G handed: %s %s; paid in cash", og.PaymentStatus, og.PayType)
	}
	checked(t, "PS-S14 G with the courier, paid", og.ID)
	if r := reconToday(t, p.store); r.Cash.Counter != before.Cash.Counter+30000 {
		t.Fatalf("counter %d → %d; hand-worked +300.00", before.Cash.Counter, r.Cash.Counter)
	}
	og, err = a.CourierCancel(ctx, og.ID, nil, "司机没来", p.staff)
	noErr(t, err)
	if og.FulfillmentStatus != "awaiting_handoff" || og.PaymentStatus != "unpaid" || og.PayType != "" || og.Due != 30000 ||
		og.Totals.Total != 30000 {
		t.Fatalf("G back: %s %s pay %q due %d %d; hand-worked waiting, unpaid, no way of paying, 300.00 at the door",
			og.FulfillmentStatus, og.PaymentStatus, og.PayType, og.Due, og.Totals.Total)
	}
	if d := auditOf(t, og.ID, "courier.cancelled"); d["paid_back"] != float64(30000) {
		t.Fatalf("the call-off's audit: %+v; 300.00 back to the courier", d)
	}
	checked(t, "PS-S14 G back, the money back to the courier", og.ID)
	if r := reconToday(t, p.store); r.Total != before.Total || r.Cash.Counter != before.Cash.Counter || r.Cash.Expected != before.Cash.Expected {
		t.Fatalf("takings %d → %d, counter %d → %d, drawer %d → %d; hand-worked all as before", before.Total, r.Total,
			before.Cash.Counter, r.Cash.Counter, before.Cash.Expected, r.Cash.Expected)
	}
	// Jun takes it: 300.00 at the door, in his hands
	og, err = a.AssignRider(ctx, og.ID, p.rider1, p.staff)
	noErr(t, err)
	og, err = checkedPickup(a, ctx, og.Delivery.ID, p.rider1)
	noErr(t, err)
	og, err = a.RiderDeliver(ctx, og.Delivery.ID, p.rider1, 30000)
	noErr(t, err)
	if c := cashOf(t, p.branchID, og.ID); og.PaymentStatus != "paid" || c == nil || c.AmountCollected != 30000 {
		t.Fatalf("G by Jun: %s %+v; paid, Jun took 300.00", og.PaymentStatus, c)
	}
	checked(t, "PS-S14 G delivered by Jun", og.ID)

	// K: paid in advance, F added: the difference in cash
	ok := p.staffOrder(t, p.cbd(), p.gcash, app.StaffLine{ItemID: p.b, Qty: 1})
	if ok.Totals.Total != 25600 || ok.PaymentStatus != "paid" {
		t.Fatalf("K: %d %s; hand-worked 256.00 paid", ok.Totals.Total, ok.PaymentStatus)
	}
	r, err := a.StaffAddon(ctx, ok.ID, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: p.f, Qty: 1}}}, p.staff)
	noErr(t, err)
	ok = p.packed(t, r.Order)
	if ok.Totals.Total != 50700 || ok.PaymentStatus != "unpaid" || ok.Due != 25100 || ok.AmountReceived == nil || *ok.AmountReceived != 25600 {
		t.Fatalf("K with F: %d %s due %d received %v; hand-worked 507.00, unpaid, 251.00 at the door, 256.00 in advance",
			ok.Totals.Total, ok.PaymentStatus, ok.Due, ok.AmountReceived)
	}
	checked(t, "PS-S14 K packed", ok.ID)
	kBefore := reconToday(t, p.store)
	ok, err = withCourier(t, a, ok.ID, 25100, "Rico", 0, p.staff)
	noErr(t, err)
	if ok.PaymentStatus != "paid" || ok.PayType != "online" || ok.AmountReceived == nil || *ok.AmountReceived != 50700 {
		t.Fatalf("K handed: %s %s received %v; paid, GCash, 507.00", ok.PaymentStatus, ok.PayType, ok.AmountReceived)
	}
	checked(t, "PS-S14 K with the courier, paid", ok.ID)
	kMid := reconToday(t, p.store)
	if kMid.Total != kBefore.Total+50700 || kMid.Cash.TopUp != kBefore.Cash.TopUp+25100 || kMid.Cash.Counter != kBefore.Cash.Counter+25100 {
		t.Fatalf("takings %d → %d, cash difference %d → %d, counter %d → %d; hand-worked +507.00, +251.00, +251.00", kBefore.Total,
			kMid.Total, kBefore.Cash.TopUp, kMid.Cash.TopUp, kBefore.Cash.Counter, kMid.Cash.Counter)
	}
	ok, err = a.CourierCancel(ctx, ok.ID, nil, "", p.staff)
	noErr(t, err)
	if ok.PaymentStatus != "unpaid" || ok.PayType != "online" || ok.Due != 25100 || ok.AmountReceived == nil || *ok.AmountReceived != 25600 {
		t.Fatalf("K back: %s %s due %d received %v; hand-worked unpaid, GCash, 251.00 at the door, 256.00 in advance", ok.PaymentStatus,
			ok.PayType, ok.Due, ok.AmountReceived)
	}
	checked(t, "PS-S14 K back", ok.ID)
	if r := reconToday(t, p.store); r.Total != kBefore.Total || r.Cash.TopUp != kBefore.Cash.TopUp || r.Cash.Counter != kBefore.Cash.Counter {
		t.Fatalf("takings %d → %d, cash difference %d → %d, counter %d → %d; hand-worked as before", kBefore.Total, r.Total,
			kBefore.Cash.TopUp, r.Cash.TopUp, kBefore.Cash.Counter, r.Cash.Counter)
	}
	ok, err = withCourier(t, a, ok.ID, 25100, "Rico", 0, p.staff)
	noErr(t, err)
	ok, err = a.CourierDone(ctx, ok.ID, p.staff)
	noErr(t, err)
	if ok.FulfillmentStatus != "delivered" || ok.PaymentStatus != "paid" || *ok.AmountReceived != 50700 {
		t.Fatalf("K delivered: %s %s %v", ok.FulfillmentStatus, ok.PaymentStatus, ok.AmountReceived)
	}
	checked(t, "PS-S14 K delivered by the courier", ok.ID)
	if r := reconToday(t, p.store); r.Total != kMid.Total || r.Cash.TopUp != kMid.Cash.TopUp || r.Cash.Counter != kMid.Cash.Counter {
		t.Fatalf("takings %d → %d, cash difference %d → %d, counter %d → %d; hand-worked +507.00, +251.00, +251.00 from before K left",
			kMid.Total, r.Total, kMid.Cash.TopUp, r.Cash.TopUp, kMid.Cash.Counter, r.Cash.Counter)
	}

	// C: 0.30 left after the balance, 0.00 in cash to ₱1 down
	cashRuleOn(t, 100, "down")
	cust, phone := p.withBalanceOf(t, 24820)
	at := p.cbd()
	q, err := a.CreateQuote(ctx, p.slug, app.QuoteInput{ServiceType: "delivery", Lat: &at[0], Lng: &at[1],
		Items: []app.QuoteLineInput{{ItemID: p.c, Qty: 1}}}, phone)
	noErr(t, err)
	placed, err := a.PlaceOrder(ctx, p.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann",
		AddressLine: "Ayala Tower", UseCredit: true})
	noErr(t, err)
	c, err := a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	c, err = a.Accept(ctx, c.ID, 0, p.staff)
	noErr(t, err)
	c = p.packed(t, c)
	if c.Totals.Total != 24850 || c.CreditPaid != 24820 || c.Due != 30 || courierDue(t, c.ID) != 0 {
		t.Fatalf("C: %d, balance %d, due %d, cash %d; hand-worked 248.50, 248.20, 0.30, 0.00", c.Totals.Total, c.CreditPaid,
			c.Due, courierDue(t, c.ID))
	}
	checked(t, "PS-S14 C packed", c.ID)
	c, err = withCourier(t, a, c.ID, 0, "Rico", 9000, p.staff)
	noErr(t, err)
	if c.PaymentStatus != "paid" || c.Totals.Total != 24820 || c.Totals.CashRound != 30 || c.CreditPaid != 24820 {
		t.Fatalf("C handed: %s %d round %d balance %d; hand-worked paid, 248.20, 0.30, 248.20", c.PaymentStatus, c.Totals.Total,
			c.Totals.CashRound, c.CreditPaid)
	}
	checked(t, "PS-S14 C with the courier, paid", c.ID)
	c, err = a.CourierCancel(ctx, c.ID, nil, "", p.staff)
	noErr(t, err)
	if c.PaymentStatus != "unpaid" || c.Totals.Total != 24850 || c.Totals.CashRound != 0 || c.Due != 30 || c.PayType != "" {
		t.Fatalf("C back: %s %d round %d due %d pay %q; hand-worked unpaid, 248.50, nothing rounded, 0.30, no way of paying",
			c.PaymentStatus, c.Totals.Total, c.Totals.CashRound, c.Due, c.PayType)
	}
	checked(t, "PS-S14 C back", c.ID)
	c, err = withCourier(t, a, c.ID, 0, "Rico", 9000, p.staff)
	noErr(t, err)
	c, err = a.CourierDone(ctx, c.ID, p.staff)
	noErr(t, err)
	if c.FulfillmentStatus != "delivered" || c.PaymentStatus != "paid" || c.Totals.Total != 24820 || c.Totals.CashRound != 30 {
		t.Fatalf("C delivered: %s %s %d round %d; hand-worked delivered, paid, 248.20, 0.30", c.FulfillmentStatus, c.PaymentStatus,
			c.Totals.Total, c.Totals.CashRound)
	}
	if cc := cashOf(t, p.branchID, c.ID); cc != nil || creditAt(t, cust, p.branchID) != 0 {
		t.Fatalf("C: a rider's cash %+v, balance %d; hand-worked none, 0", cc, creditAt(t, cust, p.branchID))
	}
	checked(t, "PS-S14 C delivered by the courier", c.ID)
	walletClean(t)
}

// An order closed while a courier that paid for it has it (§26, like
// review 4985cb9 C-5): the courier has its 300.00 back, the order is closed
// unpaid, the takings and the drawer as before.
func TestCourierPaidInClosed(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	before := reconToday(t, p.store)
	o := p.packed(t, p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1}))
	o, err := withCourier(t, a, o.ID, 30000, "Rico", 9000, p.staff)
	noErr(t, err)
	checked(t, "closed: with the courier, paid", o.ID)
	o, err = a.CloseForTest(ctx, o.ID, "parcel_lost", p.staff)
	noErr(t, err)
	if o.AcceptanceStatus != "cancelled" || o.PaymentStatus != "unpaid" || o.PayType != "" || o.Totals.Total != 30000 {
		t.Fatalf("closed: %s %s %q %d; hand-worked cancelled, unpaid, no way of paying, 300.00", o.AcceptanceStatus,
			o.PaymentStatus, o.PayType, o.Totals.Total)
	}
	if d := auditOf(t, o.ID, "order.cancelled"); d["courier_cancelled"] != true || d["courier_paid_back"] != true {
		t.Fatalf("the close: %+v; the courier called off, its money back", d)
	}
	checked(t, "closed: the courier's money back", o.ID)
	if r := reconToday(t, p.store); r.Total != before.Total || r.Cash.Counter != before.Cash.Counter || r.Cash.Expected != before.Cash.Expected {
		t.Fatalf("takings %d → %d, counter %d → %d, drawer %d → %d; hand-worked as before", before.Total, r.Total,
			before.Cash.Counter, r.Cash.Counter, before.Cash.Expected, r.Cash.Expected)
	}
}

// B-S62 (PS5, PS6): an order the store balance paid in part goes with a
// courier, who hands over the rest as it leaves. Refund 100.00 into the
// balance; C 199.50 + 49.00 = 248.50, 100.00 from it, 148.50 at the door.
// Handed: paid, 148.50 in cash at the counter, the balance untouched;
// called off: unpaid again, 100.00 still from the balance; handed again and
// delivered. The books: store_refund −100.00, store_sales +100.00, the
// customer 0, at every step.
func TestBalanceSampleBS62_CourierPartBalance(t *testing.T) {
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
	if o.Totals.Total != 24850 || o.CreditPaid != 10000 || o.Due != 14850 || creditAt(t, cust, p.branchID) != 0 {
		t.Fatalf("C: %d, balance %d, due %d, left %d; hand-worked 248.50, 100.00, 148.50, 0", o.Totals.Total, o.CreditPaid, o.Due,
			creditAt(t, cust, p.branchID))
	}
	o = p.packed(t, o)
	checked(t, "B-S62 packed", o.ID)
	books := map[string]int64{"store_refund": -10000, "store_sales": 10000}
	wantBooks(t, "B-S62 placed", storeBooks(t, p.branchID), books)
	o, err = withCourier(t, a, o.ID, 14850, "Rico", 7000, p.staff)
	noErr(t, err)
	if o.PaymentStatus != "paid" || o.PayType != "cash" || o.CreditPaid != 10000 || o.Totals.Total != 24850 {
		t.Fatalf("C handed: %s %s balance %d %d; paid, cash, 100.00 from the balance, 248.50", o.PaymentStatus, o.PayType,
			o.CreditPaid, o.Totals.Total)
	}
	checked(t, "B-S62 with the courier, paid", o.ID)
	wantBooks(t, "B-S62 handed", storeBooks(t, p.branchID), books)
	r := reconToday(t, p.store)
	if r.Cash.Counter != before.Cash.Counter+14850 || reconRow(r, "store_credit") != reconRow(before, "store_credit")+10000 {
		t.Fatalf("counter %d → %d, balance row %d → %d; hand-worked +148.50, +100.00", before.Cash.Counter, r.Cash.Counter,
			reconRow(before, "store_credit"), reconRow(r, "store_credit"))
	}
	o, err = a.CourierCancel(ctx, o.ID, nil, "", p.staff)
	noErr(t, err)
	if o.PaymentStatus != "unpaid" || o.CreditPaid != 10000 || o.Due != 14850 || creditAt(t, cust, p.branchID) != 0 {
		t.Fatalf("C back: %s balance %d due %d left %d; hand-worked unpaid, 100.00, 148.50, 0", o.PaymentStatus, o.CreditPaid, o.Due,
			creditAt(t, cust, p.branchID))
	}
	checked(t, "B-S62 back", o.ID)
	wantBooks(t, "B-S62 back", storeBooks(t, p.branchID), books)
	o, err = withCourier(t, a, o.ID, 14850, "Rico", 7000, p.staff)
	noErr(t, err)
	o, err = a.CourierDone(ctx, o.ID, p.staff)
	noErr(t, err)
	if o.FulfillmentStatus != "delivered" || o.PaymentStatus != "paid" || o.PayType != "cash" || o.CreditPaid != 10000 {
		t.Fatalf("C delivered: %s %s %s balance %d", o.FulfillmentStatus, o.PaymentStatus, o.PayType, o.CreditPaid)
	}
	if c := cashOf(t, p.branchID, o.ID); c != nil {
		t.Fatalf("a rider's cash recorded: %+v", c)
	}
	checked(t, "B-S62 delivered", o.ID)
	r = reconToday(t, p.store)
	if r.Cash.Counter != before.Cash.Counter+14850 || reconRow(r, "store_credit") != reconRow(before, "store_credit")+10000 {
		t.Fatalf("counter %d → %d, balance row %d → %d; hand-worked +148.50, +100.00", before.Cash.Counter, r.Cash.Counter,
			reconRow(before, "store_credit"), reconRow(r, "store_credit"))
	}
	wantBooks(t, "B-S62", storeBooks(t, p.branchID), books)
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
