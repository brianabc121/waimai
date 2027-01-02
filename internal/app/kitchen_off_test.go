package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

func switchKitchen(t *testing.T, branchID int64, on bool) {
	t.Helper()
	ctx := context.Background()
	if !on {
		// 后厨分工 needs it: off first (GJ23)
		_, err := testApp.SetFeature(ctx, &app.User{}, branchID, "kitchen_plus", false)
		noErr(t, err)
	}
	_, err := testApp.SetFeature(ctx, &app.User{}, branchID, "kitchen", on)
	noErr(t, err)
}

// 厨房 off (docs/MERCHANT_FEATURES_DESIGN.md §22): the order page's 做好了
// makes and packs a takeaway order (GJ25); a table's dishes are being made
// once sent, are served from the table and are made by the time it pays, and
// a void of one is a dish already started that no kitchen has to see (GJ26).
// The money is the order's as before: checked after every step
// (docs/PRICING_CHECK.md §3 row 199).
func TestKitchenOff(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)

	// with the kitchen on, 做好了 is the kitchen screen's
	o := s.place(t, "pickup", s.cart()) // 2 x chicken, tea, water
	o, err := a.Accept(ctx, o.ID, o.Version, s.staff)
	noErr(t, err)
	_, err = a.MadeHere(ctx, o.ID, 1, s.staff)
	wantCode(t, err, "KITCHEN_ON")

	// 后厨分工 needs the kitchen: it is turned off after it, and on with it
	_, err = a.SetFeature(ctx, &app.User{}, s.branchID, "kitchen", false)
	wantCode(t, err, "FEATURE_NEEDED")
	switchKitchen(t, s.branchID, false)

	// pickup: accepted, the dishes wait as for a kitchen that did not start
	// them; 做好了 makes and packs, the customer takes it and pays at the counter
	if itemByName(o, "chicken").PrepStatus != "pending" || o.PackingStatus != "waiting_items" {
		t.Fatalf("accepted: chicken %s packing %s", itemByName(o, "chicken").PrepStatus, o.PackingStatus)
	}
	_, err = a.StaffHandoff(ctx, o.ID, s.staff)
	wantCode(t, err, "ITEMS_NOT_READY")
	checked(t, "pickup accepted", o.ID)
	_, err = a.MadeHere(ctx, o.ID, 0, s.staff)
	wantCode(t, err, "VALIDATION")
	o, err = a.MadeHere(ctx, o.ID, 1, s.staff)
	noErr(t, err)
	if itemByName(o, "chicken").PrepStatus != "ready" || itemByName(o, "tea").PrepStatus != "ready" || o.PackingStatus != "packed" ||
		o.FulfillmentStatus != "awaiting_pickup" || o.Bags == nil || *o.Bags != 1 {
		t.Fatalf("made: chicken %s tea %s packing %s fulfilment %s", itemByName(o, "chicken").PrepStatus, itemByName(o, "tea").PrepStatus,
			o.PackingStatus, o.FulfillmentStatus)
	}
	checked(t, "pickup made", o.ID)
	// twice is harmless
	v := o.Version
	o, err = a.MadeHere(ctx, o.ID, 1, s.staff)
	noErr(t, err)
	if o.Version != v {
		t.Fatalf("made again moved the version %d -> %d", v, o.Version)
	}
	o, err = a.StaffHandoff(ctx, o.ID, s.staff)
	noErr(t, err)
	if o.FulfillmentStatus != "picked_up" || o.PaymentStatus != "paid" {
		t.Fatalf("picked up: %s %s", o.FulfillmentStatus, o.PaymentStatus)
	}
	checked(t, "pickup taken", o.ID)

	// delivery: a rider only once it is made; a dish voided before is not
	// lost (the kitchen had not said it started it)
	d := s.place(t, "delivery", s.cart())
	d, err = a.Accept(ctx, d.ID, d.Version, s.staff)
	noErr(t, err)
	_, err = a.AssignRider(ctx, d.ID, s.rider1, s.staff)
	wantCode(t, err, "ITEMS_NOT_READY")
	q, err := a.QuoteVoid(ctx, itemByName(d, "tea").ID, app.VoidInput{}, false)
	noErr(t, err)
	if q.Wasted || q.NeedsApproval || q.WasStatus != "pending" {
		t.Fatalf("void before made: %+v", q)
	}
	_, err = a.VoidLine(ctx, itemByName(d, "tea").ID, app.VoidInput{Reason: "顾客不要了", ReasonKind: "customer"}, s.staff, false)
	noErr(t, err)
	checked(t, "delivery tea voided", d.ID)
	d, err = a.MadeHere(ctx, d.ID, 2, s.staff)
	noErr(t, err)
	if d.FulfillmentStatus != "awaiting_handoff" || *d.Bags != 2 {
		t.Fatalf("delivery made: %s bags %v", d.FulfillmentStatus, d.Bags)
	}
	d, err = a.AssignRider(ctx, d.ID, s.rider1, s.staff)
	noErr(t, err)
	checked(t, "delivery made and given a rider", d.ID)

	// the kitchen screen and the workbench write nothing while it is off
	// (the routes are held, internal/httpapi); 退回后厨 neither. Reading the
	// board stays.
	if _, err := a.KitchenBoard(ctx, s.branchID); err != nil {
		t.Fatal(err)
	}

	// a table: what is sent is being made at once
	tableID, _ := s.table(t, "K1")
	bill, err := a.OpenTable(ctx, tableID, 2, nil, s.staff)
	noErr(t, err)
	bill, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"),
		batch(app.QuoteLineInput{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}}, app.QuoteLineInput{ItemID: s.tea, Qty: 1},
			app.QuoteLineInput{ItemID: s.water, Qty: 1}), s.staff)
	noErr(t, err)
	to := bill.Order
	if itemByName(to, "chicken").PrepStatus != "preparing" || itemByName(to, "tea").PrepStatus != "preparing" || itemByName(to, "water").PrepStatus != "ready" {
		t.Fatalf("sent: chicken %s tea %s water %s", itemByName(to, "chicken").PrepStatus, itemByName(to, "tea").PrepStatus, itemByName(to, "water").PrepStatus)
	}
	checked(t, "table sent", to.ID)
	// served from the table, made as it goes
	bill, err = a.ServeItem(ctx, itemByName(to, "chicken").ID, s.staff)
	noErr(t, err)
	if c := itemByName(bill.Order, "chicken"); c.PrepStatus != "ready" || c.ServedAt == nil {
		t.Fatalf("served: %s %v", c.PrepStatus, c.ServedAt)
	}
	// the tea voided: started, so lost and for someone who may void what
	// is made; no kitchen has to see it
	q, err = a.QuoteVoid(ctx, itemByName(to, "tea").ID, app.VoidInput{}, false)
	noErr(t, err)
	if !q.Wasted || !q.NeedsApproval || q.WasStatus != "preparing" {
		t.Fatalf("void of a sent dish: %+v", q)
	}
	_, err = a.VoidTableLine(ctx, itemByName(to, "tea").ID, app.VoidInput{Reason: "上错了"}, s.staff, true)
	noErr(t, err)
	var ack bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT needs_ack FROM order_voids WHERE order_id = $1`, to.ID).Scan(&ack))
	if ack {
		t.Fatal("a void waits for a kitchen that is off")
	}
	checked(t, "table tea voided", to.ID)
	// another round, not served: the table pays without waiting for it
	bill, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}}), s.staff)
	noErr(t, err)
	checked(t, "table second round", to.ID)
	bill, err = a.CloseTable(ctx, bill.SessionID, app.CloseInput{ExpectedManifest: bill.Order.ManifestVersion, AmountReceived: bill.Order.Totals.Total}, s.staff)
	noErr(t, err)
	for _, it := range bill.Order.Items {
		if it.PrepStatus != "cancelled" && (it.PrepStatus != "ready" || it.ServedAt == nil) {
			t.Fatalf("paid: %s is %s, served %v", it.Name, it.PrepStatus, it.ServedAt)
		}
	}
	checked(t, "table paid", to.ID)

	// on again: the kitchen marks the dishes, a table waits for it
	switchKitchen(t, s.branchID, true)
	tb2, _ := s.table(t, "K2")
	bill, err = a.OpenTable(ctx, tb2, 2, nil, s.staff)
	noErr(t, err)
	bill, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: s.tea, Qty: 1}), s.staff)
	noErr(t, err)
	if itemByName(bill.Order, "tea").PrepStatus != "pending" {
		t.Fatalf("kitchen on: tea %s", itemByName(bill.Order, "tea").PrepStatus)
	}
	_, err = a.ServeItem(ctx, itemByName(bill.Order, "tea").ID, s.staff)
	wantCode(t, err, "INVALID_STATE")
	_, err = a.CloseTable(ctx, bill.SessionID, app.CloseInput{ExpectedManifest: bill.Order.ManifestVersion, AmountReceived: bill.Order.Totals.Total}, s.staff)
	wantCode(t, err, "ITEMS_IN_PROGRESS")
	checked(t, "kitchen on again", bill.Order.ID)
}
