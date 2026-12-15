package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// keyActor is an open API key's hidden account as the door makes its actor
// (docs/OPEN_API_DESIGN.md §5.2, httpapi staffActor): a staff actor that is
// never at a station.
func keyActor(t *testing.T) app.Actor {
	t.Helper()
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `INSERT INTO users (username, password_hash, display_name, kind)
		VALUES ($1, '!', '接口：ERP', 'api') RETURNING id`, uniq("api-")).Scan(&id))
	return app.Actor{Type: "staff", ID: id, Via: "api"}
}

// The open API's order writes, batch 2 (docs/OPEN_API_DESIGN.md §6.2, §11
// 第二批): accept, ready, hand over and cancel through the functions the desk
// calls, with the key as the actor; the money of every order is checked
// after every step (docs/PRICING_CHECK.md §5), the balances at the end
// (docs/BALANCE_CHECK.md §6).
func TestOpenOrderWrites(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	key := keyActor(t)
	cust, phone := customer(t)

	// A: paid at the counter; the kitchen started one dish, the key says
	// the whole order is ready, in two bags, and that it was picked up
	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}},
		{ItemID: s.tea, Qty: 1}, {ItemID: s.water, Qty: 1}}, false, nil)
	noErr(t, err)
	checked(t, "A placed", o.ID)
	_, err = a.ReadyAll(ctx, o.ID, 1, key)
	wantCode(t, err, "INVALID_STATE")
	o, err = a.Accept(ctx, o.ID, 0, key)
	noErr(t, err)
	checked(t, "A accepted by the key", o.ID)
	o, err = a.SetItemStatus(ctx, o.ID, itemByName(o, "tea").ID, "start", s.staff)
	noErr(t, err)
	_, err = a.ReadyAll(ctx, o.ID, 0, key)
	wantCode(t, err, "VALIDATION")
	before := o.Totals.Total
	o, err = a.ReadyAll(ctx, o.ID, 2, key)
	noErr(t, err)
	for _, it := range o.Items {
		if it.PrepStatus != "ready" {
			t.Fatalf("not ready: %+v", it)
		}
	}
	if o.PackingStatus != "packed" || o.Bags == nil || *o.Bags != 2 || o.FulfillmentStatus != "awaiting_pickup" || o.Totals.Total != before {
		t.Fatalf("ready: packing %s bags %v fulfilment %s total %d (was %d)", o.PackingStatus, o.Bags, o.FulfillmentStatus, o.Totals.Total, before)
	}
	checked(t, "A ready by the key", o.ID)
	ver := o.Version
	o, err = a.ReadyAll(ctx, o.ID, 2, key)
	noErr(t, err)
	if o.Version != ver {
		t.Fatalf("ready again changed the order: %d → %d", ver, o.Version)
	}
	var via []string
	noErr(t, a.DB.QueryRow(ctx, `SELECT array_agg(DISTINCT ready_via) FROM order_items WHERE order_id=$1 AND ready_by=$2`,
		o.ID, key.ID).Scan(&via))
	if len(via) != 1 || via[0] != "api" {
		t.Fatalf("ready via: %v", via)
	}
	var clocked bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_shifts WHERE user_id=$1)`, key.ID).Scan(&clocked))
	if clocked {
		t.Fatal("the key was clocked on")
	}
	o, err = a.StaffHandoff(ctx, o.ID, key)
	noErr(t, err)
	if o.FulfillmentStatus != "picked_up" || o.PaymentStatus != "paid" {
		t.Fatalf("picked up: %s %s", o.FulfillmentStatus, o.PaymentStatus)
	}
	checked(t, "A picked up, by the key", o.ID)

	// the kitchen report shows the key's dishes under its name, not as
	// someone who left
	day := time.Now()
	rep, err := a.KitchenReport(ctx, s.branchID, day.AddDate(0, 0, -1).Format("2006-01-02"), day.AddDate(0, 0, 1).Format("2006-01-02"), "")
	noErr(t, err)
	found := false
	for _, p := range rep.People {
		if p.ID == key.ID {
			found = true
			if p.Gone || p.DisplayName != "接口：ERP" || p.Qty != 3 {
				t.Fatalf("the key in the kitchen report: %+v", p)
			}
		}
	}
	if !found {
		t.Fatalf("the key is not in the kitchen report: %+v", rep.People)
	}

	// B: part of A goes into the customer's balance, B spends it; the key
	// accepts B and cancels it: everything paid from the balance comes back
	in := app.RefundInput{Lines: refundLines(itemByName(o, "chicken").ID, 1), Reason: "凉了", ToCredit: true, Amount: i64(5000),
		Consent: "in_person", IdemKey: uniq("idem")}
	_, _, err = a.Refund(ctx, o.ID, in, s.staff)
	noErr(t, err)
	checked(t, "A refunded into the balance", o.ID)
	if creditAt(t, cust, s.branchID) != 5000 {
		t.Fatalf("balance %d", creditAt(t, cust, s.branchID))
	}
	b, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 2}}, true, i64(5000))
	noErr(t, err)
	if b.CreditPaid != 5000 || creditAt(t, cust, s.branchID) != 0 {
		t.Fatalf("B paid %d from the balance, %d left", b.CreditPaid, creditAt(t, cust, s.branchID))
	}
	checked(t, "B placed with the balance", b.ID)
	b, err = a.Accept(ctx, b.ID, 0, key)
	noErr(t, err)
	checked(t, "B accepted by the key", b.ID)
	_, err = a.StaffCancel(ctx, b.ID, b.Version+1, "没货了", key)
	wantCode(t, err, "VERSION_CONFLICT")
	b, err = a.StaffCancel(ctx, b.ID, b.Version, "没货了", key)
	noErr(t, err)
	if b.AcceptanceStatus != "cancelled" || creditAt(t, cust, s.branchID) != 5000 {
		t.Fatalf("B cancelled: %s, balance %d", b.AcceptanceStatus, creditAt(t, cust, s.branchID))
	}
	checked(t, "B cancelled by the key", b.ID)

	// C: the key rejects a pending order paid from the balance
	c, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}}, true, nil)
	noErr(t, err)
	checked(t, "C placed with the balance", c.ID)
	paid := c.CreditPaid
	if paid == 0 {
		t.Fatal("C paid nothing from the balance")
	}
	_, err = a.Reject(ctx, c.ID, 0, " ", key)
	wantCode(t, err, "VALIDATION")
	c, err = a.Reject(ctx, c.ID, 0, "太忙", key)
	noErr(t, err)
	if c.AcceptanceStatus != "rejected" || creditAt(t, cust, s.branchID) != 5000 {
		t.Fatalf("C rejected: %s, balance %d", c.AcceptanceStatus, creditAt(t, cust, s.branchID))
	}
	checked(t, "C rejected by the key", c.ID)
	walletClean(t)
}
