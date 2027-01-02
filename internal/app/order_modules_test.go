package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

func switchModule(t *testing.T, branchID int64, key string, on bool) {
	t.Helper()
	_, err := testApp.SetFeature(context.Background(), &app.User{}, branchID, key, on)
	noErr(t, err)
}

// 堂食下单, 扫码下单 and 外卖下单 each have a switch
// (docs/MERCHANT_FEATURES_DESIGN.md §22.2). With 堂食下单 off the guests order
// at the table by its code and staff open it, serve, void and check it out;
// with 扫码下单 off the code says to ask the staff, who take the order; with
// both off no table opens, and the last of the two waits for the open ones.
// Here without 厨房, as a new store is: a dish is being made once sent. The
// money is the order's as before: checked after every step
// (docs/PRICING_CHECK.md §3 row 201).
func TestOrderModules(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	switchKitchen(t, s.branchID, false)
	guest := app.Actor{Type: "guest"}

	// ---- 堂食下单 off: the guests order, the staff do the rest
	switchModule(t, s.branchID, "dine_orders", false)
	t1, _ := s.table(t, "S1")
	var code string
	noErr(t, a.DB.QueryRow(ctx, `SELECT qr_token FROM dining_tables WHERE id=$1`, t1).Scan(&code))
	bill, err := a.OpenTable(ctx, t1, 3, nil, s.staff)
	noErr(t, err)
	token, err := a.ExchangeTableCode(ctx, code)
	noErr(t, err)
	acc, err := a.AccessByToken(ctx, token)
	noErr(t, err)
	if acc.SessionID != bill.SessionID {
		t.Fatalf("the code leads to sitting %d, not %d", acc.SessionID, bill.SessionID)
	}
	bill, err = a.AddBatch(ctx, bill.SessionID, "qr", uniq("k"),
		batch(app.QuoteLineInput{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}}, app.QuoteLineInput{ItemID: s.tea, Qty: 1}), guest)
	noErr(t, err)
	o := bill.Order
	checked(t, "guests ordered", o.ID)
	_, err = a.ServeItem(ctx, itemByName(o, "chicken").ID, s.staff)
	noErr(t, err)
	checked(t, "chicken served", o.ID)
	_, err = a.VoidTableLine(ctx, itemByName(o, "tea").ID, app.VoidInput{Reason: "客人不要了"}, s.staff, true)
	noErr(t, err)
	checked(t, "tea voided", o.ID)
	bill, err = a.AddBatch(ctx, bill.SessionID, "qr", uniq("k"), batch(app.QuoteLineInput{ItemID: s.water, Qty: 2}), guest)
	noErr(t, err)
	checked(t, "guests' second round", o.ID)

	// 扫码下单 is the only way left: it waits for the open table
	c, err := a.FeatureOffCheck(ctx, s.branchID, "scan_orders")
	noErr(t, err)
	if !c.Stops() || len(c.Blocks) != 1 || c.Blocks[0].Kind != "open_tables" || !slices.Equal(c.Blocks[0].Items, []string{"S1"}) {
		t.Fatalf("turning the last way off with S1 open: %+v", c)
	}
	_, err = a.SetFeature(ctx, &app.User{}, s.branchID, "scan_orders", false)
	wantCode(t, err, "FEATURE_IN_USE")
	bill, err = a.CloseTable(ctx, bill.SessionID, app.CloseInput{ExpectedManifest: bill.Order.ManifestVersion, AmountReceived: bill.Order.Totals.Total}, s.staff)
	noErr(t, err)
	if bill.Status != "closed" || bill.Order.PaymentStatus != "paid" {
		t.Fatalf("paid: %s %s", bill.Status, bill.Order.PaymentStatus)
	}
	checked(t, "table paid", o.ID)

	// ---- both off: no table opens
	switchModule(t, s.branchID, "scan_orders", false)
	_, err = a.OpenTable(ctx, t1, 2, nil, s.staff)
	wantCode(t, err, "FEATURE_OFF")

	// ---- 扫码下单 off: the staff take the order, a phone and a tablet are sent to them
	switchModule(t, s.branchID, "dine_orders", true)
	bill, err = a.OpenTable(ctx, t1, 2, nil, s.staff)
	noErr(t, err)
	_, err = a.ExchangeTableCode(ctx, code)
	wantCode(t, err, "SCAN_OFF")
	pair, err := a.CreateDevicePairing(ctx, t1, "", s.staff)
	noErr(t, err)
	tablet, err := a.PairDevice(ctx, pair)
	noErr(t, err)
	_, err = a.AccessByDevice(ctx, tablet)
	wantCode(t, err, "SCAN_OFF")
	_, err = a.AddBatch(ctx, bill.SessionID, "qr", uniq("k"), batch(app.QuoteLineInput{ItemID: s.water, Qty: 1}), guest)
	wantCode(t, err, "SCAN_OFF")
	bill, err = a.AddBatch(ctx, bill.SessionID, "staff", uniq("k"), batch(app.QuoteLineInput{ItemID: s.tea, Qty: 1}), s.staff)
	noErr(t, err)
	checked(t, "staff ordered", bill.Order.ID)

	// on again in the middle of the sitting: the phone and the tablet order too
	switchModule(t, s.branchID, "scan_orders", true)
	_, err = a.ExchangeTableCode(ctx, code)
	noErr(t, err)
	acc, err = a.AccessByDevice(ctx, tablet)
	noErr(t, err)
	bill, err = a.AddBatch(ctx, acc.SessionID, "ipad", uniq("k"), batch(app.QuoteLineInput{ItemID: s.water, Qty: 1}), guest)
	noErr(t, err)
	checked(t, "the tablet ordered", bill.Order.ID)
	bill, err = a.CloseTable(ctx, bill.SessionID, app.CloseInput{ExpectedManifest: bill.Order.ManifestVersion, AmountReceived: bill.Order.Totals.Total}, s.staff)
	noErr(t, err)
	checked(t, "second table paid", bill.Order.ID)

	// ---- 外卖下单 is not held by anything, and touches no order there is
	c, err = a.FeatureOffCheck(ctx, s.branchID, "delivery_orders")
	noErr(t, err)
	if c.Stops() || len(c.Blocks) != 0 {
		t.Fatalf("off check %+v", c)
	}
	switchModule(t, s.branchID, "delivery_orders", false)
	f, err := a.FeaturesOf(ctx, s.branchID)
	noErr(t, err)
	if featureState(t, f, "delivery_orders").On || !featureState(t, f, "dine_orders").On {
		t.Fatal("外卖下单 went off with 堂食下单, or not at all")
	}
	d := s.place(t, "pickup", s.cart()) // the customer's own order still comes in
	checked(t, "customer's order", d.ID)
}
