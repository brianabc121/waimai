package app_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// A pushed order the store delivers itself
// (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §5, rules KF8 and KF9, sample
// KF-S9): the platform says who delivers, gives the address, the number to
// call and the delivery fee the customer paid; the order goes to one of the
// store's riders, and the platform hears how far they are.

// kfs9 is sample KF-S9's push: milk tea 120.00 × 2 and a cake 90.00 at the
// platform's prices, the store's offer 30.00, the platform's 20.00, the
// delivery fee 49.00 the customer paid the platform, 329.00 paid in all.
func (f *pushFixture) kfs9(no string) app.PushInput {
	lat, lng := 14.5547, 121.0244
	by := time.Now().Add(50 * time.Minute).Truncate(time.Second)
	return app.PushInput{PlatformOrderNo: no, Platform: "grab", ShopRef: f.shop, Currency: "PHP",
		Customer: app.PushCustomer{Name: "J*** D.", Phone: "+63 917 *** 4567"},
		Items: []app.PushLine{{Ref: "g-778", Code: "A12", Name: "珍珠奶茶", Qty: 2, UnitPrice: i64p(12000)},
			{Ref: "g-901", Code: "D03", Name: "芒果蛋糕", Qty: 1, UnitPrice: i64p(9000)}},
		MerchantPromo: 3000, PlatformPromo: 2000, CustomerPaid: i64p(32900),
		Delivery: &app.PushDelivery{By: "store",
			Address:   app.PushAddress{Line: "Ayala Ave 6789, Makati", Unit: "12F-B", Note: "保安处登记后上楼", Lat: &lat, Lng: &lng},
			Recipient: app.PushRecipient{Name: "Juan Dela Cruz", Phone: "+63 2 8888 0142", PhonePin: "5521"},
			Fee:       i64p(4900), DeliverBy: &by}}
}

// storeDelivers turns the fixture's shop into one that takes the orders the
// store delivers itself, at a commission of 20% of the goods less the
// store's own offer (the samples' terms).
func (f *pushFixture) storeDelivers(t *testing.T) {
	t.Helper()
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `UPDATE branch_platforms SET commission_bp = 2000 WHERE branch_id=$1 AND platform_id=$2`,
		f.s.branchID, f.grab)
	noErr(t, err)
	noErr(t, a.SetStoreDelivery(ctx, ownerUser(t, f.s.ownerName), f.s.branchID, 0, f.grab, true))
}

// KF-S9, KF8, KF9: pushed for the store to deliver, packed, given to a
// rider, taken out and delivered; every step checked, and what the platform
// is told at each.
func TestPlatformStoreDelivery(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	p := f.listen(t, "auto")
	no := uniq("KN-")

	// the store has not said it delivers this platform's orders: refused,
	// and its status says so
	_, err := a.PushOrder(ctx, p, f.kfs9(no), nil)
	wantCode(t, err, "STORE_DELIVERY_OFF")
	st, err := a.PartnerShopStatus(ctx, p, app.ShopRef{Ref: f.shop})
	noErr(t, err)
	if st["store_delivery"] != false {
		t.Fatalf("status before the switch: %v", st)
	}
	// only the owner turns it on
	wantCode(t, a.SetStoreDelivery(ctx, &app.User{ID: f.s.staff.ID}, f.s.branchID, 0, f.grab, true), "OWNER_ONLY")
	f.storeDelivers(t)
	st, err = a.PartnerShopStatus(ctx, p, app.ShopRef{Ref: f.shop})
	noErr(t, err)
	if st["store_delivery"] != true {
		t.Fatalf("status after the switch: %v", st)
	}
	l, err := a.PlatformBindings(ctx, f.s.branchID)
	noErr(t, err)
	if len(l) != 1 || !l[0].StoreDelivery {
		t.Fatalf("the owner's list: %+v", l)
	}
	// the platform heard that the store's status changed
	told := callbacksOf(t, p.ID, 0)
	if cbTypes(told) != "store.status_changed" {
		t.Fatalf("told of the switch: %s", cbTypes(told))
	}
	seen := lastCallback(told)

	// what a store-delivered order must say
	for field, spoil := range map[string]func(in *app.PushInput){
		"delivery.address.line":    func(in *app.PushInput) { in.Delivery.Address.Line = " " },
		"delivery.recipient.phone": func(in *app.PushInput) { in.Delivery.Recipient.Phone = "" },
		"delivery.fee":             func(in *app.PushInput) { in.Delivery.Fee = nil },
		"delivery.address.lat":     func(in *app.PushInput) { in.Delivery.Address.Lng = nil },
		"delivery.by":              func(in *app.PushInput) { in.Pickup = "customer" },
	} {
		in := f.kfs9(uniq("KN-"))
		spoil(&in)
		_, err := a.PushOrder(ctx, p, in, nil)
		var ae *app.Error
		if !errors.As(err, &ae) || ae.Code != "VALIDATION" {
			t.Fatalf("%s spoiled: %v", field, err)
		}
		if d, _ := ae.Details.(map[string]any); d["field"] != field {
			t.Fatalf("%s spoiled: said %v", field, ae.Details)
		}
	}

	// KF-S9 by hand: goods 120.00 × 2 + 90.00 = 330.00; total 330.00 − 30.00
	// − 20.00 + 49.00 = 329.00, what the platform says; tax in the prices
	// (12%) on the goods less the store's offer, the delivery fee carries
	// none: 300.00 × 12 / 112 = 32.142… → 32.14; the platform owes 329.00 +
	// 20.00 = 349.00; commission 20% × (330.00 − 30.00) = 60.00, the delivery
	// fee not in it (KF9); payout 349.00 − 60.00 = 289.00
	r, err := a.PushOrder(ctx, p, f.kfs9(no), nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	checked(t, "KF-S9 推单（商家配送）", id)
	if r.Status != "accepted" || r.AmountCheck != "ok" || r.OurTotal != 32900 || r.Total != 32900 || r.Commission != 6000 ||
		r.Payout != 28900 || r.Delivery.By != "store" || r.Delivery.Fee != 4900 || r.Delivery.Status != "waiting" ||
		r.Delivery.DeliverBy == nil || r.Delivery.RiderName != "" {
		t.Fatalf("KF-S9 pushed: %+v", r)
	}
	o, err := a.GetOrder(ctx, id)
	noErr(t, err)
	if o.Totals.Subtotal != 33000 || o.Totals.DeliveryFee != 4900 || o.Totals.MerchantDiscount != 3000 ||
		o.Totals.PlatformSubsidy != 2000 || o.Totals.TaxAmount != 3214 || o.Totals.Total != 32900 ||
		o.ServiceType != "delivery" || o.OrderType != app.TypePlatform || o.PayType != "platform" || o.PaymentStatus != "paid" {
		t.Fatalf("KF-S9 order: %+v %s %s", o.Totals, o.ServiceType, o.OrderType)
	}
	if o.Platform == nil || o.Platform.Pickup != app.PickupStore || o.Platform.Receivable != 34900 || o.Platform.Payout != 28900 {
		t.Fatalf("KF-S9 platform block: %+v", o.Platform)
	}
	// the address and the number to call are the delivery's; the order is
	// nobody's of ours: no customer's number to sign in with, no member, no
	// address of an address book
	var line, unit, note, ph, raw, contact, pin, name string
	var member, address *int64
	var lat *float64
	noErr(t, a.DB.QueryRow(ctx, `SELECT address_line, address_unit, address_note, customer_phone, customer_phone_raw, contact_phone,
		contact_pin, customer_name, member_id, address_id, dest_lat FROM orders WHERE id=$1`, id).
		Scan(&line, &unit, &note, &ph, &raw, &contact, &pin, &name, &member, &address, &lat))
	if line != "Ayala Ave 6789, Makati" || unit != "12F-B" || note != "保安处登记后上楼" || ph != "" || raw != "+63 2 8888 0142" ||
		contact != "+63288880142" || pin != "5521" || name != "Juan Dela Cruz" || member != nil || address != nil || lat == nil {
		t.Fatalf("the delivery kept: %q %q %q phone %q raw %q contact %q pin %q name %q member %v address %v", line, unit, note,
			ph, raw, contact, pin, name, member, address)
	}

	// pushed again: the same order (KF2)
	again, err := a.PushOrder(ctx, p, f.kfs9(no), nil)
	noErr(t, err)
	if !again.Replayed || again.OrderID != r.OrderID {
		t.Fatalf("pushed again: %+v", again)
	}

	// the store's rider is not the platform's to report
	_, err = a.PushRider(ctx, p, app.PushRef{No: no}, app.PushRiderInput{Status: "assigned", RiderName: "Ben"})
	wantCode(t, err, "NOT_PLATFORM_DELIVERY")

	// packed: ready, on the dispatch desk with the store's own deliveries
	o, err = a.ReadyAll(ctx, id, 1, f.s.staff)
	noErr(t, err)
	checked(t, "KF-S9 打包", id)
	if o.FulfillmentStatus != "awaiting_handoff" {
		t.Fatalf("packed: %s", o.FulfillmentStatus)
	}
	board, err := a.Dispatch(ctx, f.s.branchID)
	noErr(t, err)
	onDesk := false
	for _, x := range board.Orders {
		onDesk = onDesk || x.ID == id
	}
	if !onDesk {
		t.Fatal("the order is not on the dispatch desk")
	}

	// given to a rider: the platform hears who, the number hidden in part
	o, err = a.AssignRider(ctx, id, f.s.rider1, f.s.staff)
	noErr(t, err)
	checked(t, "KF-S9 派骑手", id)
	told = callbacksOf(t, p.ID, seen)
	if cbTypes(told) != "order.ready delivery.assigned" {
		t.Fatalf("told when packed and given out: %s", cbTypes(told))
	}
	as := told[1].data
	if as["platform_order_no"] != no || as["rider_name"] == "" || as["rider_name"] == nil {
		t.Fatalf("delivery.assigned: %v", as)
	}
	seen = lastCallback(told)
	r, err = a.PushedOrder(ctx, p, app.PushRef{No: no})
	noErr(t, err)
	if r.Status != "ready" || r.Delivery.Status != "assigned" || r.Delivery.RiderName == "" || r.Delivery.AssignedAt == nil ||
		r.Delivery.PickedUpAt != nil {
		t.Fatalf("given out: %+v", r)
	}
	// nothing to take at the door: the platform has the money
	if board, err = a.Dispatch(ctx, f.s.branchID); err != nil {
		t.Fatal(err)
	}
	for _, x := range board.Orders {
		if x.ID == id && (x.PaymentStatus != "paid" || x.OrderType != app.TypePlatform) {
			t.Fatalf("at the door: %s %s", x.PaymentStatus, x.OrderType)
		}
	}

	// taken out: the platform hears it; from here it cannot call the order off
	o, err = checkedPickup(a, ctx, o.Delivery.ID, f.s.rider1)
	noErr(t, err)
	checked(t, "KF-S9 骑手取餐", id)
	told = callbacksOf(t, p.ID, seen)
	if cbTypes(told) != "delivery.picked_up" {
		t.Fatalf("told when taken out: %s", cbTypes(told))
	}
	seen = lastCallback(told)
	_, err = a.PushCancel(ctx, p, app.PushRef{No: no}, "顾客取消", nil)
	wantCode(t, err, "ALREADY_DELIVERED")
	r, err = a.PushedOrder(ctx, p, app.PushRef{No: no})
	noErr(t, err)
	if r.Status != "delivering" || r.Delivery.Status != "picked_up" || r.Delivery.PickedUpAt == nil {
		t.Fatalf("on the way: %+v", r)
	}

	// delivered, nothing collected
	o, err = a.RiderDeliver(ctx, o.Delivery.ID, f.s.rider1, 0)
	noErr(t, err)
	checked(t, "KF-S9 送达", id)
	told = callbacksOf(t, p.ID, seen)
	if cbTypes(told) != "delivery.delivered" {
		t.Fatalf("told when delivered: %s", cbTypes(told))
	}
	r, err = a.PushedOrder(ctx, p, app.PushRef{No: no})
	noErr(t, err)
	if r.Status != "completed" || r.Delivery.Status != "delivered" || r.Delivery.DeliveredAt == nil || r.Total != 32900 ||
		r.Payout != 28900 {
		t.Fatalf("delivered: %+v", r)
	}
	if o.Totals.Total != 32900 || o.PaymentStatus != "paid" {
		t.Fatalf("the order delivered: %+v %s", o.Totals, o.PaymentStatus)
	}
	// the rider holds no cash of it
	var held int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(sum(amount_collected), 0) FROM cash_collections WHERE order_id=$1`, id).Scan(&held))
	if held != 0 {
		t.Fatalf("the rider holds %d of a platform's order", held)
	}

	// the store's own counts of where it delivers leave the platform's
	// customer out (Q5)
	top, err := a.TopAddresses(ctx, app.DeliveryScope{BranchID: f.s.branchID}, app.DeliveryRange{
		From: time.Now().AddDate(0, 0, -2).Format("2006-01-02"), To: time.Now().AddDate(0, 0, 2).Format("2006-01-02")})
	noErr(t, err)
	if len(top.Items) != 0 {
		t.Fatalf("the platform's customer is in the store's addresses: %+v", top.Items)
	}

	// 30 days after it was delivered who received it is hidden: the number,
	// its extension, the unit and the way in; the street and the money stay
	n, err := a.MaskPushContacts(ctx)
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT contact_phone FROM orders WHERE id=$1`, id).Scan(&contact))
	if contact == "" {
		t.Fatalf("hidden at once (%d orders)", n)
	}
	_, err = a.DB.Exec(ctx, `UPDATE orders SET completed_at = now() - interval '31 days', closed_at = now() - interval '31 days' WHERE id=$1`, id)
	noErr(t, err)
	n, err = a.MaskPushContacts(ctx)
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT address_line, address_unit, address_note, customer_phone_raw, contact_phone, contact_pin,
		customer_name FROM orders WHERE id=$1`, id).Scan(&line, &unit, &note, &raw, &contact, &pin, &name))
	if n < 1 || line != "Ayala Ave 6789, Makati" || unit != "" || note != "" || raw != "" || contact != "" || pin != "" || name != "J**" {
		t.Fatalf("after 30 days (%d hidden): %q %q %q raw %q contact %q pin %q name %q", n, line, unit, note, raw, contact, pin, name)
	}
	checked(t, "KF-S9 30 天后隐去收货人", id)
	if again, err := a.MaskPushContacts(ctx); err != nil || again >= n && n == 1 {
		t.Fatalf("hidden twice: %d %v", again, err)
	}
}

// A store-delivered order that cannot be delivered is brought back: the
// platform hears why, and may then call it off; and an order the platform's
// rider comes for keeps no address even when one was sent (Q5).
func TestPlatformStoreDeliveryFails(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	p := f.listen(t, "auto")
	f.storeDelivers(t)
	seen := lastCallback(callbacksOf(t, p.ID, 0))

	no := uniq("KN-")
	in := f.kfs9(no)
	// outside every delivery area of the store, and without the fee: taken
	// all the same (Q4), at 280.00
	in.Delivery.Address.Lat, in.Delivery.Address.Lng = f64p(1.3521), f64p(103.8198)
	in.Delivery.Fee, in.CustomerPaid = i64p(0), i64p(28000)
	r, err := a.PushOrder(ctx, p, in, nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	checked(t, "商家配送，区外、无配送费", id)
	// 330.00 − 30.00 − 20.00 = 280.00; the platform owes 300.00, commission
	// 60.00, payout 240.00
	if r.Total != 28000 || r.AmountCheck != "ok" || r.Commission != 6000 || r.Payout != 24000 || r.Delivery.Fee != 0 {
		t.Fatalf("pushed: %+v", r)
	}
	var zone *int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT zone_id FROM orders WHERE id=$1`, id).Scan(&zone))
	if zone != nil {
		t.Fatalf("an address in Singapore is in the store's area %d", *zone)
	}

	o, err := a.ReadyAll(ctx, id, 1, f.s.staff)
	noErr(t, err)
	o, err = a.AssignRider(ctx, id, f.s.rider1, f.s.staff)
	noErr(t, err)
	o, err = checkedPickup(a, ctx, o.Delivery.ID, f.s.rider1)
	noErr(t, err)
	seen = lastCallback(callbacksOf(t, p.ID, seen))
	// nobody there: the rider waited, then gives up
	_, err = a.DB.Exec(ctx, `UPDATE delivery_tasks SET wait_started_at = now() - interval '40 minutes', calls = 2 WHERE id=$1`, o.Delivery.ID)
	noErr(t, err)
	_, err = a.RiderFail(ctx, o.Delivery.ID, f.s.rider1, app.FailInput{Code: "unreachable", PhotoLater: true})
	noErr(t, err)
	checked(t, "商家配送，送失败", id)
	told := callbacksOf(t, p.ID, seen)
	if cbTypes(told) != "delivery.failed" || told[0].data["reason"] != "unreachable" {
		t.Fatalf("told when it failed: %s %v", cbTypes(told), told)
	}
	r, err = a.PushedOrder(ctx, p, app.PushRef{No: no})
	noErr(t, err)
	if r.Status != "delivering" || r.Delivery.Status != "failed" || r.Delivery.FailReason != "unreachable" {
		t.Fatalf("failed: %+v", r)
	}
	// back at the store: the platform may call it off now
	r, err = a.PushCancel(ctx, p, app.PushRef{No: no}, "顾客联系不上", nil)
	noErr(t, err)
	checked(t, "商家配送，送失败后平台取消", id)
	if r.Status != "cancelled" {
		t.Fatalf("cancelled: %+v", r)
	}

	// for the platform's rider: the address that came with it is not kept
	no2 := uniq("KN-")
	in = f.kfs9(no2)
	in.Delivery.By, in.Delivery.Fee, in.CustomerPaid = "platform", nil, i64p(28000)
	r, err = a.PushOrder(ctx, p, in, nil)
	noErr(t, err)
	id2 := pushedOrder(t, r.OrderID)
	checked(t, "平台配送的推单带了地址", id2)
	var line, service string
	var fee int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT address_line, service_type, delivery_fee FROM orders WHERE id=$1`, id2).Scan(&line, &service, &fee))
	if line != "" || service != "pickup" || fee != 0 || r.Delivery.By != "platform" || r.Delivery.Status != "" || r.Total != 28000 {
		t.Fatalf("for the platform's rider: address %q %s fee %d %+v", line, service, fee, r.Delivery)
	}
	// and the old field still says it, as before
	in = f.kfs9(uniq("KN-"))
	in.Delivery, in.Pickup, in.CustomerPaid = nil, "customer", i64p(28000)
	r, err = a.PushOrder(ctx, p, in, nil)
	noErr(t, err)
	if r.Delivery.By != "customer" {
		t.Fatalf("pickup customer: %+v", r.Delivery)
	}
}
