package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The customer changes their own order, batch 2 middle
// (docs/ORDER_EDIT_DESIGN.md §7; docs/PRICING_CHECK.md GZ4, GZ10, sample
// GZ-S9): at once before the store accepts it, a request after; the store
// says yes (priced as the order is then) or no; a request ends when it is
// taken back, when its time passes, when the rider takes the order. Every
// number was worked out by hand; every step is checked.

// customerOrder is the customer's own delivery of items to a saved address.
func (g *gzShop) customerOrder(t *testing.T, phone string, addressID int64, lines ...app.QuoteLineInput) (*app.Order, string) {
	t.Helper()
	a, ctx := mapsOn(), context.Background()
	q, err := a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "delivery", AddressID: &addressID, Items: lines}, phone)
	noErr(t, err)
	out, err := a.PlaceOrder(ctx, g.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, out.AccessToken)
	noErr(t, err)
	return o, out.AccessToken
}

func (g *gzShop) saveAt(t *testing.T, customerID int64, phone, name string, at app.LatLng) int64 {
	t.Helper()
	return g.save(t, customerID, phone, name, name+" Street, Makati", "", at)
}

// customerMessages counts the customer's messages of a kind about orders.
func customerMessages(t *testing.T, customerID int64, key string) int {
	t.Helper()
	var n int
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*) FROM customer_messages WHERE customer_id=$1 AND msg_key=$2`,
		customerID, key).Scan(&n))
	return n
}

// GZ-S9: the customer moves their order before the store accepts it, then
// asks to move it back; the store adds a dish before it says yes, so the
// order is priced as it is then (GZ10).
func TestPricingSampleGZS9_CustomerRequest(t *testing.T) {
	g := newGZShop(t, &app.PromotionInput{Name: "满300减30", Kind: "amount_off", Threshold: 30000, Value: 3000})
	ctx, a := context.Background(), mapsOn()
	cust, phone := customer(t)
	home := g.saveAt(t, cust, phone, "Home", g.cbd())
	office := g.saveAt(t, cust, phone, "Office", g.salcedoAt())
	far := g.saveAt(t, cust, phone, "Far", g.bgcAt())
	o, token := g.customerOrder(t, phone, home, app.QuoteLineInput{ItemID: g.set, Qty: 1})
	if o.Totals.Total != 39900 || o.Totals.DeliveryFee != 4900 {
		t.Fatalf("placed: total %d fee %d, hand-worked 380 − 30 + 49 = 399.00", o.Totals.Total, o.Totals.DeliveryFee)
	}
	checked(t, "GZ-S9 placed", o.ID)

	// only the customer who placed it, logged in
	_, err := a.CustomerEditWindow(ctx, token, "")
	wantCode(t, err, "PHONE_NOT_VERIFIED")
	_, other := customer(t)
	_, err = a.CustomerEditWindow(ctx, token, other)
	wantCode(t, err, "NOT_YOUR_ORDER")
	w, err := a.CustomerEditWindow(ctx, token, phone)
	noErr(t, err)
	if w.Mode != "direct" || w.Why != "" || w.Left != 2 || w.Fields[app.FieldAddress] != "" || w.Fields[app.FieldNote] != "" ||
		w.AddressID == nil || *w.AddressID != home {
		t.Fatalf("window %+v", w)
	}

	// before the store accepts it: the office, at once; the quote names no
	// area (the store's business)
	move := app.CustomerDetailsInput{AddressID: &office}
	q, err := a.QuoteCustomerDetails(ctx, token, phone, move)
	noErr(t, err)
	if m := q.Money; m == nil || m.ZoneFrom != "" || m.ZoneTo != "" || m.FeeFrom != 4900 || m.FeeTo != 6900 ||
		m.TotalFrom != 39900 || m.TotalTo != 41900 || m.Short != 0 {
		t.Fatalf("quote %+v", q.Money)
	}
	checked(t, "GZ-S9 quoted", o.ID)
	move.ExpectedTotal = i64(41800)
	_, err = a.CustomerEditDetails(ctx, token, phone, uniq("k"), move)
	wantCode(t, err, "QUOTE_CHANGED")
	move.ExpectedTotal = i64(41900)
	r, err := a.CustomerEditDetails(ctx, token, phone, uniq("k"), move)
	noErr(t, err)
	o = r.Order
	if r.Mode != "direct" || o.Totals.Total != 41900 || o.Totals.DeliveryFee != 6900 || o.Totals.Discount != 3000 ||
		o.AddressLine != "Office Street, Makati" || o.AddressUnit != "18F Unit 1803" || o.CustomerEdits != 1 ||
		o.Changed == nil || o.OldAddress == nil || o.OldAddress.RiderID != 0 {
		t.Fatalf("moved: %s total %d fee %d line %q unit %q edits %d", r.Mode, o.Totals.Total, o.Totals.DeliveryFee,
			o.AddressLine, o.AddressUnit, o.CustomerEdits)
	}
	if kind, delta := lastMoney(t, o.ID); kind != "address" || delta != 2000 {
		t.Fatalf("ledger %s %d, hand-worked address +20.00", kind, delta)
	}
	var addressID *int64
	var byType, reason string
	noErr(t, a.DB.QueryRow(ctx, `SELECT o.address_id, c.actor_type, c.reason FROM orders o JOIN order_changes c ON c.order_id = o.id
		WHERE o.id=$1 ORDER BY c.id DESC LIMIT 1`, o.ID).Scan(&addressID, &byType, &reason))
	if addressID == nil || *addressID != office || byType != "customer" || reason != "customer" {
		t.Fatalf("written down: address %v by %s why %s", addressID, byType, reason)
	}
	// their own change is not news to them
	if n := customerMessages(t, cust, "order.details_changed"); n != 0 {
		t.Fatalf("told of their own change %d times", n)
	}
	checked(t, "GZ-S9 moved by the customer", o.ID)

	// the customer's own change meets the new area's minimum (GZ4) and is
	// somewhere the store delivers
	_, err = a.CustomerEditDetails(ctx, token, phone, uniq("k"), app.CustomerDetailsInput{AddressID: &far})
	wantCode(t, err, "BELOW_MINIMUM")
	nowhere := g.saveAt(t, cust, phone, "Nowhere", g.nowhere())
	_, err = a.CustomerEditDetails(ctx, token, phone, uniq("k"), app.CustomerDetailsInput{AddressID: &nowhere})
	wantCode(t, err, "OUT_OF_ZONE")
	checked(t, "GZ-S9 refused", o.ID)

	// the store accepts it: the note and the time are the store's now, the
	// rest a request
	o, err = a.Accept(ctx, o.ID, 0, g.staff)
	noErr(t, err)
	w, err = a.CustomerEditWindow(ctx, token, phone)
	noErr(t, err)
	if w.Mode != "request" || w.Left != 1 || w.Fields[app.FieldNote] != "accepted" || w.Fields[app.FieldTime] == "" ||
		w.Fields[app.FieldPhone] != "" || w.ConfirmMinutes < 1 {
		t.Fatalf("accepted window %+v", w)
	}
	_, err = a.CustomerEditDetails(ctx, token, phone, uniq("k"), app.CustomerDetailsInput{Note: str("no onions")})
	wantCode(t, err, "EDIT_CLOSED")
	back := app.CustomerDetailsInput{AddressID: &home, ContactPhone: str("+639171234567"), ExpectedTotal: i64(39900)}
	r, err = a.CustomerEditDetails(ctx, token, phone, uniq("k"), back)
	noErr(t, err)
	o = r.Order
	cr := o.ChangeRequest
	if r.Mode != "request" || o.Totals.Total != 41900 || o.Totals.DeliveryFee != 6900 || cr == nil || cr.Status != "pending" ||
		cr.Money == nil || cr.Money.FeeFrom != 6900 || cr.Money.FeeTo != 4900 || cr.Money.TotalFrom != 41900 ||
		cr.Money.TotalTo != 39900 || cr.ZoneFrom != "萨尔塞多村" || cr.ZoneTo != "马卡蒂 CBD" || len(cr.Fields) != 2 ||
		cr.ExpiresAt.Before(time.Now()) {
		t.Fatalf("request: %s total %d %+v", r.Mode, o.Totals.Total, cr)
	}
	// one waits at a time
	_, err = a.CustomerEditDetails(ctx, token, phone, uniq("k"), app.CustomerDetailsInput{AddressUnit: str("3F")})
	wantCode(t, err, "EDIT_CLOSED")
	checked(t, "GZ-S9 asked", o.ID)

	// the store adds a dish before it answers: 380 + 159 − 30 + 69 = 578.00
	added, err := a.StaffAddon(ctx, o.ID, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: g.rice, Qty: 1}}}, g.staff)
	noErr(t, err)
	o = added.Order
	if o.Totals.Total != 57800 {
		t.Fatalf("add-on: total %d, hand-worked 578.00", o.Totals.Total)
	}
	checked(t, "GZ-S9 add-on", o.ID)

	// yes, priced as the order is now (GZ10): 539 − 30 + 49 = 558.00, not
	// the 399.00 quoted to the customer; the store looks again first
	_, err = a.AcceptChangeRequest(ctx, o.ID, cr.ID, nil, false, g.staff)
	wantCode(t, err, "QUOTE_CHANGED")
	o, err = a.AcceptChangeRequest(ctx, o.ID, cr.ID, i64(55800), false, g.staff)
	noErr(t, err)
	if o.Totals.Total != 55800 || o.Totals.DeliveryFee != 4900 || o.ContactPhone != "+639171234567" ||
		o.ChangeRequest.Status != "accepted" || o.ChangeRequest.DecidedBy == "" || o.CustomerEdits != 2 ||
		o.AddressLine != "Home Street, Makati" {
		t.Fatalf("accepted: total %d fee %d phone %s %+v edits %d", o.Totals.Total, o.Totals.DeliveryFee, o.ContactPhone,
			o.ChangeRequest, o.CustomerEdits)
	}
	if kind, delta := lastMoney(t, o.ID); kind != "address" || delta != -2000 {
		t.Fatalf("ledger %s %d, hand-worked address −20.00", kind, delta)
	}
	var reqID *int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT request_id FROM order_changes WHERE order_id=$1 ORDER BY id DESC LIMIT 1`, o.ID).Scan(&reqID))
	if reqID == nil || *reqID != cr.ID {
		t.Fatalf("the change names request %v, want %d", reqID, cr.ID)
	}
	if n := customerMessages(t, cust, "order.change_accepted"); n != 1 {
		t.Fatalf("told of the yes %d times", n)
	}
	_, err = a.AcceptChangeRequest(ctx, o.ID, cr.ID, nil, false, g.staff)
	wantCode(t, err, "REQUEST_DECIDED")
	checked(t, "GZ-S9 said yes", o.ID)

	// two of their own changes: none left, contact the store
	w, err = a.CustomerEditWindow(ctx, token, phone)
	noErr(t, err)
	if w.Mode != "" || w.Why != "limit" || w.Left != 0 {
		t.Fatalf("spent window %+v", w)
	}
	_, err = a.CustomerEditDetails(ctx, token, phone, uniq("k"), app.CustomerDetailsInput{AddressUnit: str("3F")})
	wantCode(t, err, "EDIT_CLOSED")
	checked(t, "GZ-S9 spent", o.ID)
}

// B-S55: the customer's own change of an order paid from the store balance
// takes the same vouchers as the store's (B-S54): cheaper gives the balance
// back at once; dearer, accepted later, is not paid from the balance again
// but at the door (P4).
func TestBalanceSampleGZS9b_CustomerChangeBalance(t *testing.T) {
	g := newGZShop(t, &app.PromotionInput{Name: "满300减30", Kind: "amount_off", Threshold: 30000, Value: 3000})
	ctx, a := context.Background(), mapsOn()
	cust, phone := customer(t)
	// 500.00 in the balance from a refund of an earlier pickup
	q, err := a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: g.set, Qty: 2}}}, phone)
	noErr(t, err)
	placed, err := a.PlaceOrder(ctx, g.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	first, err := a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	first = finishPickup(t, first, g.staff)
	_, _, err = a.Refund(ctx, first.ID, app.RefundInput{Lines: refundLines(itemByName(first, "set").ID, 2), Reason: "x",
		ToCredit: true, Consent: "phone", Amount: i64(50000)}, g.staff)
	noErr(t, err)

	home := g.saveAt(t, cust, phone, "Home", g.cbd())
	office := g.saveAt(t, cust, phone, "Office", g.salcedoAt())
	q, err = a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "delivery", AddressID: &office,
		Items: []app.QuoteLineInput{{ItemID: g.set, Qty: 1}}}, phone)
	noErr(t, err)
	placed, err = a.PlaceOrder(ctx, g.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, UseCredit: true})
	noErr(t, err)
	token := placed.AccessToken
	o, err := a.OrderByToken(ctx, token)
	noErr(t, err)
	if o.Totals.Total != 41900 || o.CreditPaid != 41900 || creditAt(t, cust, g.branchID) != 8100 {
		t.Fatalf("placed: total %d paid from the balance %d, left %d; hand-worked 419.00, 419.00, 81.00", o.Totals.Total,
			o.CreditPaid, creditAt(t, cust, g.branchID))
	}
	checked(t, "B-S55 placed", o.ID)

	// before the store accepts it, home: 380 − 30 + 49 = 399.00, 20.00 back
	r, err := a.CustomerEditDetails(ctx, token, phone, uniq("k"), app.CustomerDetailsInput{AddressID: &home, ExpectedTotal: i64(39900)})
	noErr(t, err)
	o = r.Order
	if r.Mode != "direct" || o.Totals.Total != 39900 || o.CreditPaid != 39900 || o.Due != 0 || creditAt(t, cust, g.branchID) != 10100 {
		t.Fatalf("moved: total %d paid from the balance %d due %d, left %d; hand-worked 399.00, 399.00, 0, 101.00",
			o.Totals.Total, o.CreditPaid, o.Due, creditAt(t, cust, g.branchID))
	}
	checked(t, "B-S55 moved by the customer", o.ID)
	walletClean(t)

	// accepted, then asked back to the office and said yes: 419.00, the
	// balance pays what it paid, the door the 20.00 more (P4)
	o, err = a.Accept(ctx, o.ID, 0, g.staff)
	noErr(t, err)
	r, err = a.CustomerEditDetails(ctx, token, phone, uniq("k"), app.CustomerDetailsInput{AddressID: &office, ExpectedTotal: i64(41900)})
	noErr(t, err)
	if r.Mode != "request" || r.Order.ChangeRequest == nil || creditAt(t, cust, g.branchID) != 10100 {
		t.Fatalf("asked: %s %+v", r.Mode, r.Order.ChangeRequest)
	}
	o, err = a.AcceptChangeRequest(ctx, o.ID, r.Order.ChangeRequest.ID, nil, false, g.staff)
	noErr(t, err)
	if o.Totals.Total != 41900 || o.CreditPaid != 39900 || o.Due != 2000 || creditAt(t, cust, g.branchID) != 10100 {
		t.Fatalf("said yes: total %d paid from the balance %d due %d, left %d; hand-worked 419.00, 399.00, 20.00, 101.00",
			o.Totals.Total, o.CreditPaid, o.Due, creditAt(t, cust, g.branchID))
	}
	var spent, back int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT
			COALESCE(sum(-p.amount) FILTER (WHERE j.kind = 'spend'), 0), COALESCE(sum(p.amount) FILTER (WHERE j.kind = 'return'), 0)
		FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id JOIN wallet_accounts w ON w.id = p.account_id
		WHERE j.order_id=$1 AND w.customer_id IS NOT NULL`, o.ID).Scan(&spent, &back))
	if spent != 41900 || back != 2000 {
		t.Fatalf("vouchers: spent %d back %d, hand-worked 419.00 and 20.00", spent, back)
	}
	checked(t, "B-S55 asked back and said yes", o.ID)
	walletClean(t)
}

// A request ends: the store says no, the customer takes it back, its time
// passes, the rider takes the order. None of those counts against the
// customer's two changes (Q11), and the money never moves.
func TestOrderEditCustomerRequestEnds(t *testing.T) {
	g := newGZShop(t, nil)
	ctx, a := context.Background(), mapsOn()
	cust, phone := customer(t)
	home := g.saveAt(t, cust, phone, "Home", g.cbd())
	office := g.saveAt(t, cust, phone, "Office", g.salcedoAt())
	o, token := g.customerOrder(t, phone, home, app.QuoteLineInput{ItemID: g.set, Qty: 1})
	o, err := a.Accept(ctx, o.ID, 0, g.staff)
	noErr(t, err)
	if o.Totals.Total != 42900 {
		t.Fatalf("placed %d, hand-worked 380 + 49 = 429.00", o.Totals.Total)
	}
	checked(t, "placed", o.ID)
	ask := func(in app.CustomerDetailsInput) *app.OrderChangeRequest {
		t.Helper()
		r, err := a.CustomerEditDetails(ctx, token, phone, uniq("k"), in)
		noErr(t, err)
		if r.Mode != "request" || r.Order.ChangeRequest == nil || r.Order.ChangeRequest.Status != "pending" ||
			r.Order.Totals.Total != 42900 {
			t.Fatalf("asked: %s %+v total %d", r.Mode, r.Order.ChangeRequest, r.Order.Totals.Total)
		}
		return r.Order.ChangeRequest
	}

	// no: a reason; "other" says it in a word
	cr := ask(app.CustomerDetailsInput{AddressID: &office})
	_, err = a.RejectChangeRequest(ctx, o.ID, cr.ID, "", "", g.staff)
	wantCode(t, err, "REASON_REQUIRED")
	_, err = a.RejectChangeRequest(ctx, o.ID, cr.ID, "other", " ", g.staff)
	wantCode(t, err, "REASON_REQUIRED")
	o, err = a.RejectChangeRequest(ctx, o.ID, cr.ID, "far", "", g.staff)
	noErr(t, err)
	if o.ChangeRequest.Status != "rejected" || o.ChangeRequest.RejectReason != "far" || o.Totals.Total != 42900 ||
		o.CustomerEdits != 0 || o.DetailsChangedAt != nil {
		t.Fatalf("no: %+v total %d", o.ChangeRequest, o.Totals.Total)
	}
	var body string
	noErr(t, a.DB.QueryRow(ctx, `SELECT body FROM customer_messages WHERE customer_id=$1 AND msg_key='order.change_rejected'`,
		cust).Scan(&body))
	if body == "" || !strings.Contains(body, "太远了") {
		t.Fatalf("told why: %q", body)
	}
	checked(t, "said no", o.ID)

	// taken back
	ask(app.CustomerDetailsInput{AddressUnit: str("12A")})
	o, err = a.WithdrawChangeRequest(ctx, token, phone)
	noErr(t, err)
	if o.ChangeRequest.Status != "withdrawn" || o.AddressUnit == "12A" {
		t.Fatalf("taken back %+v unit %q", o.ChangeRequest, o.AddressUnit)
	}
	_, err = a.WithdrawChangeRequest(ctx, token, phone)
	wantCode(t, err, "INVALID_STATE")
	checked(t, "taken back", o.ID)

	// its time passes
	cr = ask(app.CustomerDetailsInput{CustomerName: str("Ben")})
	_, err = a.DB.Exec(ctx, `UPDATE order_change_requests SET expires_at = now() - interval '1 second' WHERE id=$1`, cr.ID)
	noErr(t, err)
	n, err := a.ExpireChangeRequests(ctx)
	noErr(t, err)
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	if n < 1 || o.ChangeRequest.Status != "expired" || o.ChangeRequest.EndReason != "timeout" || o.CustomerName == "Ben" {
		t.Fatalf("time passed: %d %+v", n, o.ChangeRequest)
	}
	if customerMessages(t, cust, "order.change_expired") != 1 {
		t.Fatal("not told it lapsed")
	}
	_, err = a.AcceptChangeRequest(ctx, o.ID, cr.ID, nil, false, g.staff)
	wantCode(t, err, "REQUEST_DECIDED")
	checked(t, "lapsed", o.ID)

	// the rider takes the order: the request ends, the rider is who to tell
	cr = ask(app.CustomerDetailsInput{AddressNote: str("blue gate")})
	o, err = a.SetItemStatus(ctx, o.ID, o.Items[0].ID, "ready", app.Actor{Type: "system"})
	noErr(t, err)
	o, err = a.Pack(ctx, o.ID, 1, o.ManifestVersion, g.staff)
	noErr(t, err)
	o, err = a.AssignRider(ctx, o.ID, g.rider1, g.staff)
	noErr(t, err)
	_, err = checkedPickup(a, ctx, o.Delivery.ID, g.rider1)
	noErr(t, err)
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	if o.ChangeRequest.ID != cr.ID || o.ChangeRequest.Status != "expired" || o.ChangeRequest.EndReason != "picked_up" ||
		o.AddressNote == "blue gate" {
		t.Fatalf("picked up: %+v", o.ChangeRequest)
	}
	w, err := a.CustomerEditWindow(ctx, token, phone)
	noErr(t, err)
	if w.Why != "on_the_way" || w.Left != 2 {
		t.Fatalf("on the way %+v", w)
	}
	checked(t, "picked up", o.ID)

	// the change log has each of them
	log, err := a.OrderChangeLog(ctx, o.ID)
	noErr(t, err)
	seen := map[string]int{}
	for _, e := range log {
		seen[e.Action]++
	}
	if seen["order.change_requested"] != 4 || seen["order.change_rejected"] != 1 || seen["order.change_withdrawn"] != 1 ||
		seen["order.change_expired"] != 2 {
		t.Fatalf("log %v", seen)
	}
}
