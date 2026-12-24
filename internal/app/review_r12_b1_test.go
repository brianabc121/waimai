package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The review of the new code at main d70f746 (R12), batch 1: money and
// cash. Every number is worked by hand (docs/PRICING_CHECK.md §4); each
// test failed before its fix.

// PS-S19 (PS5, PS6, LQ5; review d70f746 B35+B41-5): 251.40 + 49.00 = 300.40
// cash on delivery, the country's cash to ₱1 down: the courier hands over
// 300.00 as it leaves, 0.40 rounded off. It was GCash after all: the
// rounding is taken back, 300.40 came in, and the courier paid 300.40. The
// courier never came, or brought it back: all of it goes back, nothing was
// received (0.40 looked paid by the customer in advance, and the next door
// took 300.00 only), 300.40 is due again, 300.00 in cash. The same for an
// order closed on the way.
func TestPricingSamplePSS19_CourierPaidByGCashCalledOff(t *testing.T) {
	g := newGZShop(t, nil)
	ctx, a := context.Background(), mapsOn()
	gcash := payPH(t, g.store)
	cashRuleOn(t, 100, "down")
	f := g.item(t, "f251.40", 25140)
	before := g.recon(t)

	out := func(who string) *app.Order {
		t.Helper()
		o := g.packed(t, g.staffOrder(t, g.cbd(), 0, app.StaffLine{ItemID: f, Qty: 1}))
		if o.Totals.Total != 30040 || o.Due != 30040 || courierDue(t, o.ID) != 30000 {
			t.Fatalf("%s: %d due %d cash %d; hand-worked 251.40 + 49.00 = 300.40, 300.00 in cash", who, o.Totals.Total, o.Due, courierDue(t, o.ID))
		}
		o, err := withCourier(t, a, o.ID, 30000, "Rico", 9000, g.staff)
		noErr(t, err)
		if o.Totals.Total != 30000 || o.Totals.CashRound != 40 || jobCash(t, o.ID) != 30000 {
			t.Fatalf("%s handed: %d rounded %d, the courier %d; hand-worked 300.00, 0.40, 300.00", who, o.Totals.Total, o.Totals.CashRound, jobCash(t, o.ID))
		}
		checked(t, "PS-S19 "+who+" with the courier, cash", o.ID)
		o, err = a.SetOrderPayment(ctx, o.ID, app.PayInput{Type: "online", ChannelID: gcash}, g.staff)
		noErr(t, err)
		if o.Totals.Total != 30040 || o.Totals.CashRound != 0 || o.AmountReceived == nil || *o.AmountReceived != 30040 || jobCash(t, o.ID) != 30040 {
			t.Fatalf("%s by GCash: %d rounded %d received %v, the courier %d; hand-worked 300.40, 0, 300.40, 300.40", who, o.Totals.Total,
				o.Totals.CashRound, o.AmountReceived, jobCash(t, o.ID))
		}
		checked(t, "PS-S19 "+who+" by GCash after all", o.ID)
		return o
	}
	clean := func(who string, o *app.Order) {
		t.Helper()
		if o.PaymentStatus != "unpaid" || o.PayType != "" || o.Totals.Total != 30040 || o.AmountReceived != nil {
			t.Fatalf("%s: %s %q %d received %v; hand-worked unpaid, no way of paying, 300.40, nothing received", who, o.PaymentStatus,
				o.PayType, o.Totals.Total, o.AmountReceived)
		}
		checked(t, "PS-S19 "+who, o.ID)
		if r := g.recon(t); r.Total != before.Total || r.Cash.Expected != before.Cash.Expected {
			t.Fatalf("%s: takings %d → %d, drawer %d → %d; hand-worked as before", who, before.Total, r.Total, before.Cash.Expected, r.Cash.Expected)
		}
	}

	// never came
	og, err := a.CourierCancel(ctx, out("G").ID, nil, "", g.staff)
	noErr(t, err)
	clean("G called off", og)
	if d := auditOf(t, og.ID, "courier.cancelled"); d["paid_back"] != float64(30040) {
		t.Fatalf("the call-off's audit: %+v; 300.40 back to the courier", d)
	}
	if og.Due != 30040 || courierDue(t, og.ID) != 30000 {
		t.Fatalf("G at the door: %d, cash %d; hand-worked 300.40, 300.00", og.Due, courierDue(t, og.ID))
	}
	// brought back
	oh, err := a.CourierFail(ctx, out("H").ID, app.CourierFailInput{Code: "unreachable"}, g.staff)
	noErr(t, err)
	clean("H brought back", oh)
	// closed on the way
	oj, err := a.CloseForTest(ctx, out("J").ID, "parcel_lost", g.staff)
	noErr(t, err)
	clean("J closed", oj)
	if oj.AcceptanceStatus != "cancelled" {
		t.Fatalf("J closed: %s", oj.AcceptanceStatus)
	}
	// delivered: GCash 300.40, no more to give back
	ok, err := a.CourierDone(ctx, out("K").ID, g.staff)
	noErr(t, err)
	checked(t, "PS-S19 K delivered", ok.ID)
	if r := g.recon(t); r.Total != before.Total+30040 || r.Cash.Expected != before.Cash.Expected || r.Overpaid.CourierOwed != before.Overpaid.CourierOwed {
		t.Fatalf("K delivered: takings +%d, drawer +%d, owed the courier +%d; hand-worked +300.40, 0, 0", r.Total-before.Total,
			r.Cash.Expected-before.Cash.Expected, r.Overpaid.CourierOwed-before.Overpaid.CourierOwed)
	}
}

// B35+B41-2 (docs/COUPON_DESIGN.md §13.2): the new customers' platform coupon
// goes to who signs in for the first time, also when staff made their row
// before: keeping the change of an order, a top-up, a pack. Once only.
func TestReviewR12B1NewCustomerGiftAfterStaffMadeTheRow(t *testing.T) {
	s := newGZShop(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	prov := uniq("Province ")
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH', country='Philippines', province=$2, currency='PHP' WHERE id=$1`, s.branchID, prov)
	noErr(t, err)
	nc, err := a.SavePlatformBatch(ctx, admin, 0, app.CouponBatchInput{Name: "新人礼", Value: 1000, ValidDays: 14,
		Source: "new_customer", CountryCode: "PH", Province: prov})
	noErr(t, err)
	defer func() { _ = a.SetPlatformBatchStatus(ctx, admin, nc, "ended") }()

	// a phone order of a number without an account keeps its change: the row is made
	o := s.staffOrder(t, s.cbd(), 0, app.StaffLine{ItemID: s.item(t, "f251", 25100), Qty: 1})
	phone := o.CustomerPhone
	cust, err := a.ChangeCustomerForTest(ctx, o.ID)
	noErr(t, err)
	if cust == 0 {
		t.Fatal("no customer for the change")
	}
	list, err := a.AdminCustomers(ctx, phone, app.Page{})
	noErr(t, err)
	if len(list.Items) != 1 || list.Items[0].LastLoginAt != nil {
		t.Fatalf("a customer who never signed in: %+v", list.Items)
	}
	login := func() {
		t.Helper()
		code, err := a.RequestOTP(ctx, phone, "")
		noErr(t, err)
		_, _, err = a.VerifyOTP(ctx, phone, code)
		noErr(t, err)
	}
	gifts := func() (n int) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM customer_coupons WHERE batch_id=$1 AND customer_id=$2`, nc, cust).Scan(&n))
		return n
	}
	if n := gifts(); n != 0 {
		t.Fatalf("a coupon before they signed in: %d", n)
	}
	login()
	if n := gifts(); n != 1 {
		t.Fatalf("signed in for the first time: %d new customers' coupons, want 1", n)
	}
	_, err = a.DB.Exec(ctx, `UPDATE phone_verifications SET created_at = created_at - interval '10 minutes' WHERE phone=$1`, phone)
	noErr(t, err)
	login()
	if n := gifts(); n != 1 {
		t.Fatalf("signed in again: %d new customers' coupons, want 1", n)
	}
	list, err = a.AdminCustomers(ctx, phone, app.Page{})
	noErr(t, err)
	if len(list.Items) != 1 || list.Items[0].LastLoginAt == nil {
		t.Fatalf("a customer who signed in: %+v", list.Items)
	}
}

// B42-6 (HD2, docs/USER_GROUP_DESIGN.md §12): a placed group order outlives
// its message. 330.00 of goods and 49.00 of delivery: Ann 174.50, Bob
// 204.50, Bob paid. The daily clean-up takes the group's words of 181 days
// ago; who owed what, who paid and who added which line stay, and the
// order checks. A group order that was never placed goes with its message.
func TestReviewR12B1PlacedGroupOrderOutlivesItsMessage(t *testing.T) {
	g := newGShop(t, 4900, nil)
	ctx, a := context.Background(), testApp
	rice, noodles := g.goods(t, "卤肉饭", 15000), g.goods(t, "牛肉面", 18000)
	cart := g.start(t)
	g.add(t, g.ann, cart, one(rice))
	g.add(t, g.bob, cart, one(noodles))
	o := g.order(t, cart)
	if o.Totals.Total != 37900 {
		t.Fatalf("total %d; hand-worked 150.00 + 180.00 + 49.00 = 379.00", o.Totals.Total)
	}
	g.want(t, "placed", cart, 17450, 20450)
	_, err := a.GroupOrderPaid(ctx, g.ann, cart, 1, true, "zh")
	noErr(t, err)
	left := g.start(t)
	_, err = a.GroupOrderCancel(ctx, g.ann, left, "zh")
	noErr(t, err)

	_, err = a.DB.Exec(ctx, `UPDATE chat_group_messages SET created_at = now() - interval '181 days' WHERE group_id=$1`, g.gid)
	noErr(t, err)
	noErr(t, a.Cleanup(ctx))
	var msgs, carts int
	noErr(t, a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM chat_group_messages WHERE group_id=$1),
		(SELECT count(*) FROM group_carts WHERE id = ANY($2))`, g.gid, []int64{cart, left}).Scan(&msgs, &carts))
	if msgs != 0 || carts != 1 {
		t.Fatalf("after the clean-up: %d messages, %d of the two group orders; want none and the placed one", msgs, carts)
	}
	g.want(t, "its message gone", cart, 17450, 20450)
	v := g.page(t, g.ann, cart)
	if v.State != "ordered" || v.Store == "" || len(v.People) != 2 || v.People[1].Paid == nil || !*v.People[1].Paid {
		t.Fatalf("the starter's page: %s", toJSON(t, v))
	}
	checked(t, "its message gone", o.ID)
}
