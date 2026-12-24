package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The money findings of the second code review (CODEX_REVIEW_979ad91), as
// hand-worked samples of docs/PRICING_CHECK.md §4 on the real database.
// Every number here was worked out by hand; never copy one from the
// program's output. H3 and N1 are sample S23 / B-S11 in
// balance_check_test.go.

// S24 (M2): a dish taken off an order before the store accepts it stays off
// once the store does. Delivery as in S16, tax 12% on top, service 5%,
// packaging 10.00, delivery 69.00 untaxed:
//
//	tea + water: 196.62; the water is taken off while the order waits: 161.34
//	accepted: still 161.34, the water still off
//	another tea added: 138.00, service 6.90, packaging 10.00,
//	  tax 154.90 × 12% = 18.588 → 18.59, delivery 69.00: 242.49
//
// The old code made the water ready again on accepting: the order replayed
// at 196.62 against 161.34 stored, and the add-on came to 277.77 with it.
func TestPricingSampleS24_VoidBeforeAccept(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	o := s.place(t, "delivery", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}, {ItemID: s.water, Qty: 1}})
	if o.Totals.Total != 19662 || o.AcceptanceStatus != "pending" {
		t.Fatalf("placed: %d %s, hand-worked 196.62 waiting", o.Totals.Total, o.AcceptanceStatus)
	}
	r, err := a.VoidLine(ctx, itemByName(o, "water").ID, app.VoidInput{ReasonKind: "customer", Reason: "不要了",
		ExpectedVersion: o.Version}, s.staff, true)
	noErr(t, err)
	if r.Order.Totals.Total != 16134 {
		t.Fatalf("water off: %d, hand-worked 161.34", r.Order.Totals.Total)
	}
	checked(t, "S24 water off", o.ID)
	o, err = a.Accept(ctx, o.ID, 0, s.staff)
	noErr(t, err)
	if w := itemByName(o, "water"); w.PrepStatus != "cancelled" || o.Totals.Total != 16134 {
		t.Fatalf("accepted: water %s, total %d; hand-worked still off, 161.34", w.PrepStatus, o.Totals.Total)
	}
	checked(t, "S24 accepted", o.ID)
	ad, err := a.StaffAddon(ctx, o.ID, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}}}, s.staff)
	noErr(t, err)
	if t2 := ad.Order.Totals; t2.Subtotal != 13800 || t2.ServiceCharge != 690 || t2.TaxAmount != 1859 || t2.Total != 24249 {
		t.Fatalf("another tea: %+v, hand-worked 138.00, 6.90, 18.59, 242.49", t2)
	}
	checked(t, "S24 another tea", o.ID)
}

// S25 (M3): a pickup paid online in advance (92.34), a water added (127.62),
// the 35.28 taken in cash at the counter; then the staff put it right: the
// whole order was paid in cash.
//
//	before: online 92.34, cash 35.28, at the counter 35.28
//	after:  cash 127.62, at the counter 127.62, the drawer 127.62
//
// The old code counted the counter's cash as 127.62 + 35.28 = 162.90: the
// 35.28 twice.
func TestPricingSampleS25_CorrectedToCash(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	gcash := payPH(t, s)
	out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{
		Member:      app.MemberInput{Phone: "+639181120001", Source: "wechat"},
		ServiceType: "pickup", Accept: true, Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}},
		Pay: &app.PayInput{Type: "online", ChannelID: gcash}})
	noErr(t, err)
	o := out.Order
	ad, err := a.StaffAddon(ctx, o.ID, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: s.water, Qty: 1}}}, s.staff)
	noErr(t, err)
	o = ad.Order
	if o.Totals.Total != 12762 || o.Due != 3528 {
		t.Fatalf("add-on: %d due %d, hand-worked 127.62, 35.28", o.Totals.Total, o.Due)
	}
	for _, it := range o.Items {
		if it.PrepStatus != "ready" {
			o, err = a.SetItemStatus(ctx, o.ID, it.ID, "ready", app.Actor{Type: "system"})
			noErr(t, err)
		}
	}
	o, err = a.Pack(ctx, o.ID, 1, o.ManifestVersion, s.staff)
	noErr(t, err)
	o, err = checkedHandoff(a, ctx, o.ID, s.staff)
	noErr(t, err)
	checked(t, "S25 picked up", o.ID)
	rc := reconToday(t, s)
	if reconRow(rc, "online") != 9234 || reconRow(rc, "cash") != 3528 || rc.Cash.Counter != 3528 || rc.Total != 12762 {
		t.Fatalf("before: rows %+v counter %d total %d; hand-worked online 92.34, cash 35.28, counter 35.28", rc.Rows,
			rc.Cash.Counter, rc.Total)
	}
	o, err = a.SetOrderPayment(ctx, o.ID, app.PayInput{Type: "cash"}, s.staff)
	noErr(t, err)
	checked(t, "S25 corrected to cash", o.ID)
	rc = reconToday(t, s)
	if reconRow(rc, "online") != 0 || reconRow(rc, "cash") != 12762 || rc.Cash.Counter != 12762 || rc.Cash.Expected != 12762 ||
		rc.Total != 12762 {
		t.Fatalf("after: rows %+v cash %+v total %d; hand-worked cash 127.62, counter 127.62, drawer 127.62", rc.Rows,
			rc.Cash, rc.Total)
	}
}

// H4: what a delivery platform pays towards its own order (Grab's 10.00 off)
// it pays the store itself, so this platform's monthly statement leaves it
// out; a platform coupon of 5.00 on the store's own pickup is in it. Last
// month: one Grab order with Grab's 10.00, one pickup with a 5.00 platform
// coupon:
//
//	the statement: 1 order, 5.00 (the old code: 2 orders, 15.00)
//	this month's platform coupon figures do not move for a Grab order
//	a statement written by the old code (15.00) is listed: 5.00 is right
func TestSettlementLeavesOutDeliveryPlatforms(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	grab := grabFor(t, s)
	cust, phone := customer(t)
	pf := s.give(t, cust, app.CouponPlatformFree, 500, 0, 30)
	q := s.quoteAs(t, phone, "pickup", &[]int64{pf})
	p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	grabOrder := func() *app.Order {
		g, err := a.PlacePlatformOrder(ctx, s.branchID, s.staff, uniq("k"), app.PlatformOrderInput{PlatformID: grab,
			PlatformNo: uniq("GF-"), CustomerName: "Ann", Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}}, PlatformPromo: 1000})
		noErr(t, err)
		if g.Totals.PlatformSubsidy != 1000 {
			t.Fatalf("Grab's offer %d", g.Totals.PlatformSubsidy)
		}
		return g
	}
	done := func(id int64, state, at string) {
		_, err := a.DB.Exec(ctx, `UPDATE orders SET acceptance_status='accepted', fulfillment_status=$2,
			completed_at=`+at+`, created_at=LEAST(created_at, `+at+`) WHERE id=$1`, id, state)
		noErr(t, err)
	}
	const lastMonth = "date_trunc('month', now() AT TIME ZONE 'Asia/Manila') AT TIME ZONE 'Asia/Manila' - interval '5 days'"
	done(p.OrderID, "picked_up", lastMonth)
	done(grabOrder().ID, "delivered", lastMonth)

	spent := func() (int64, int) {
		l, err := a.PlatformCouponSummary(ctx)
		noErr(t, err)
		for _, c := range l {
			if c.Currency == "PHP" {
				return c.MonthSpent, c.MonthOrders
			}
		}
		return 0, 0
	}
	amt, n := spent()
	done(grabOrder().ID, "delivered", "now()")
	if a2, n2 := spent(); a2 != amt || n2 != n {
		t.Fatalf("this month's platform coupons went from %d (%d orders) to %d (%d) for a Grab order", amt, n, a2, n2)
	}

	_, err = a.MakeSettlements(ctx)
	noErr(t, err)
	all, _, err := a.ListSettlements(ctx, "")
	noErr(t, err)
	var st *app.Settlement
	for i := range all {
		if all[i].BranchID == s.branchID {
			st = &all[i]
		}
	}
	if st == nil || st.Orders != 1 || st.Amount != 500 {
		t.Fatalf("statement: %+v, hand-worked 1 order, 5.00", st)
	}
	os, err := a.SettlementOrders(ctx, s.branchID, st.ID, nil)
	noErr(t, err)
	if len(os) != 1 || os[0].ID != p.OrderID {
		t.Fatalf("statement orders: %+v", os)
	}
	audit := func() *app.SettlementAuditRow {
		l, err := a.SettlementAudit(ctx)
		noErr(t, err)
		for i := range l {
			if l[i].SettlementID == st.ID {
				return &l[i]
			}
		}
		return nil
	}
	if r := audit(); r != nil {
		t.Fatalf("a right statement is listed: %+v", r)
	}
	// what the old code wrote
	_, err = a.DB.Exec(ctx, `UPDATE platform_settlements SET orders=2, amount=1500 WHERE id=$1`, st.ID)
	noErr(t, err)
	// (not booked whole: the merchant's balance is kept order by order, and
	// never held what the old statement says too much)
	if r := audit(); r == nil || r.Amount != 1500 || r.Right != 500 || r.Orders != 1 || r.Booked {
		t.Fatalf("the old statement: %+v, hand-worked 15.00 where 5.00 is right, 1 Grab order", r)
	}
	_, err = a.DB.Exec(ctx, `UPDATE platform_settlements SET orders=1, amount=500 WHERE id=$1`, st.ID)
	noErr(t, err)
}
