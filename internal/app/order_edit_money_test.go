package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Changing an order's address moves its money, batch 2 above
// (docs/ORDER_EDIT_DESIGN.md §6, §8, §12; docs/PRICING_CHECK.md GZ1–GZ9,
// samples GZ-S1 to GZ-S8; docs/BALANCE_CHECK.md B-S54). Every number here
// was worked out by hand in those sections; never copy a number from the
// program's output into this file. Every step is checked.

// gzShop is a store that finds its delivery areas on the map: 马卡蒂 CBD
// 49.00 around the store, 萨尔塞多村 69.00 to the east, BGC 99.00 (at least
// 500.00 of goods) to the west. No tax, service charge or packaging unless a
// sample sets them. A 380.00 set, 99.00 sweet potato chips, 159.00 braised
// pork rice.
type gzShop struct {
	*pickShop
	salcedo, bgc      int64
	set, potato, rice int64
}

func newGZShop(t *testing.T, promo *app.PromotionInput) *gzShop {
	t.Helper()
	p := newPickShop(t)
	a, ctx := mapsOn(), context.Background()
	g := &gzShop{pickShop: p}
	_, err := a.SaveZone(ctx, p.branchID, p.zoneID, app.ZoneInput{Name: "马卡蒂 CBD", Fee: 4900, Active: true,
		Polygon: app.Polygon{p.at(-3000, -3000), p.at(3000, -3000), p.at(3000, 3000), p.at(-3000, 3000)}})
	noErr(t, err)
	g.salcedo, err = a.SaveZone(ctx, p.branchID, 0, app.ZoneInput{Name: "萨尔塞多村", Fee: 6900, Active: true,
		Polygon: app.Polygon{p.at(3000, -3000), p.at(6000, -3000), p.at(6000, 3000), p.at(3000, 3000)}})
	noErr(t, err)
	g.bgc, err = a.SaveZone(ctx, p.branchID, 0, app.ZoneInput{Name: "BGC", Fee: 9900, MinOrder: 50000, Active: true,
		Polygon: app.Polygon{p.at(-6000, -3000), p.at(-3000, -3000), p.at(-3000, 3000), p.at(-6000, 3000)}})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET tax_rate_bp=0, service_charge_bp=0, packaging_fee=0 WHERE id=$1`, p.branchID)
	noErr(t, err)
	var cat int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM menu_categories WHERE branch_id=$1 ORDER BY id LIMIT 1`, p.branchID).Scan(&cat))
	mk := func(name string, price int64) int64 {
		id, err := a.SaveItem(ctx, p.branchID, 0, app.ItemInput{Name: name, Price: price, CategoryID: cat, Published: true,
			DeliveryAvailable: true, PickupAvailable: true})
		noErr(t, err)
		return id
	}
	g.set, g.potato, g.rice = mk("set", 38000), mk("potato", 9900), mk("rice", 15900)
	if promo != nil {
		promo.AppliesDelivery, promo.AppliesPickup = true, true
		id, err := a.SavePromotion(ctx, p.branchID, 0, *promo, p.staff)
		noErr(t, err)
		noErr(t, a.SetPromotionStatus(ctx, p.branchID, id, "active", p.staff))
	}
	return g
}

// The places: in each area, and outside all of them.
func (g *gzShop) cbd() app.LatLng       { return g.at(0, 500) }
func (g *gzShop) salcedoAt() app.LatLng { return g.at(4500, 0) }
func (g *gzShop) bgcAt() app.LatLng     { return g.at(-4500, 0) }
func (g *gzShop) nowhere() app.LatLng   { return g.at(20000, 20000) }

// staffOrder is a delivery the desk places at the pin, accepted; pay marks
// it paid in advance by GCash.
func (g *gzShop) staffOrder(t *testing.T, at app.LatLng, pay int64, lines ...app.StaffLine) *app.Order {
	t.Helper()
	phone := fmt.Sprintf("+63917%07d", seq.Add(1)%10000000)
	m := app.MemberInput{Phone: phone, Source: "wechat", AddressLine: "1 Ayala Ave", Lat: &at[0], Lng: &at[1], PinSource: "staff"}
	in := app.StaffOrderInput{Member: m, ServiceType: "delivery", Accept: true, Items: lines}
	if pay != 0 {
		in.Pay = &app.PayInput{Type: "online", ChannelID: pay}
	}
	out, err := mapsOn().PlaceStaffOrder(context.Background(), g.branchID, g.staff, uniq("k"), in)
	noErr(t, err)
	return out.Order
}

// moveTo changes the order's place to at, with a fee typed when fee is set.
func moveIn(at app.LatLng, line string, fee *int64) app.OrderDetailsInput {
	return app.OrderDetailsInput{AddressLine: &line, Lat: &at[0], Lng: &at[1], PinSource: "staff", DeliveryFee: fee,
		Reason: "call"}
}

// lastMoney is the order's latest money ledger row: why and by how much.
func lastMoney(t *testing.T, orderID int64) (string, int64) {
	t.Helper()
	var kind string
	var delta int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT kind, delta_total FROM order_money_events WHERE order_id=$1
		ORDER BY id DESC LIMIT 1`, orderID).Scan(&kind, &delta))
	return kind, delta
}

// GZ-S1: another area, a taxed order (§12.2, picture 04).
func TestPricingSampleGZS1_AnotherArea(t *testing.T) {
	g := newGZShop(t, &app.PromotionInput{Name: "满200减20", Kind: "amount_off", Threshold: 20000, Value: 2000})
	ctx, a := context.Background(), mapsOn()
	_, err := a.DB.Exec(ctx, `UPDATE branches SET tax_rate_bp=1200, tax_inclusive=true, packaging_fee=1000 WHERE id=$1`, g.branchID)
	noErr(t, err)
	o := g.staffOrder(t, g.cbd(), 0, app.StaffLine{ItemID: g.potato, Qty: 2}, app.StaffLine{ItemID: g.rice, Qty: 1})
	if o.Totals.Total != 39600 || o.Totals.TaxAmount != 3718 || o.Totals.DeliveryFee != 4900 {
		t.Fatalf("placed: total %d tax %d fee %d, hand-worked 396.00, 37.18, 49.00", o.Totals.Total, o.Totals.TaxAmount,
			o.Totals.DeliveryFee)
	}
	checked(t, "GZ-S1 placed", o.ID)

	// the quote: the area, the fee and the amount to pay before and after;
	// nothing is kept
	in := moveIn(g.salcedoAt(), "Salcedo Tower", nil)
	q, err := a.QuoteOrderDetails(ctx, o.ID, in)
	noErr(t, err)
	mo := q.Money
	if mo == nil || mo.ZoneFrom != "马卡蒂 CBD" || mo.ZoneTo != "萨尔塞多村" || mo.FeeFrom != 4900 || mo.FeeTo != 6900 || mo.FeeTyped ||
		mo.TotalFrom != 39600 || mo.TotalTo != 41600 || mo.CollectFrom != 39600 || mo.CollectTo != 41600 || mo.CreditBack != 0 ||
		mo.Short != 0 || len(q.Changes) != 1 || q.Changes[0].Field != app.FieldAddress {
		t.Fatalf("quote %+v %+v", mo, q.Changes)
	}
	same, err := a.GetOrder(ctx, o.ID)
	noErr(t, err)
	if same.Version != o.Version || same.Totals.Total != 39600 || same.Totals.DeliveryFee != 4900 {
		t.Fatalf("the quote kept something: v%d→v%d total %d fee %d", o.Version, same.Version, same.Totals.Total,
			same.Totals.DeliveryFee)
	}
	checked(t, "GZ-S1 quoted", o.ID)

	// the amount the quote showed is the one saved; another is refused
	in.ExpectedTotal = i64(41500)
	_, err = a.EditOrderDetails(ctx, o.ID, "", in, g.staff)
	wantCode(t, err, "QUOTE_CHANGED")
	in.ExpectedTotal = i64(41600)
	o, err = a.EditOrderDetails(ctx, o.ID, uniq("k"), in, g.staff)
	noErr(t, err)
	if o.Totals.Total != 41600 || o.Totals.TaxAmount != 3718 || o.Totals.DeliveryFee != 6900 || o.Totals.Discount != 2000 {
		t.Fatalf("moved: total %d tax %d fee %d discount %d, hand-worked 416.00, 37.18, 69.00, 20.00", o.Totals.Total,
			o.Totals.TaxAmount, o.Totals.DeliveryFee, o.Totals.Discount)
	}
	if kind, delta := lastMoney(t, o.ID); kind != "address" || delta != 2000 {
		t.Fatalf("ledger %s %d, hand-worked address +20.00", kind, delta)
	}
	var zone string
	noErr(t, a.DB.QueryRow(ctx, `SELECT zone_name FROM orders WHERE id=$1`, o.ID).Scan(&zone))
	if zone != "萨尔塞多村" {
		t.Fatalf("area %q", zone)
	}
	checked(t, "GZ-S1 moved to 萨尔塞多村", o.ID)

	// the change log says the area and the money before and after
	log, err := a.OrderChangeLog(ctx, o.ID)
	noErr(t, err)
	var ch *app.OrderChange
	for _, e := range log {
		if e.Change != nil {
			ch = e.Change
		}
	}
	if ch == nil || ch.ZoneFrom != "马卡蒂 CBD" || ch.ZoneTo != "萨尔塞多村" || ch.Money == nil || ch.Money.FeeFrom != 4900 ||
		ch.Money.FeeTo != 6900 || ch.Money.TotalFrom != 39600 || ch.Money.TotalTo != 41600 || ch.Money.FeeTyped {
		t.Fatalf("change log %+v %+v", ch, ch.Money)
	}

	// back in the same area elsewhere: nothing of the money moves (GZ2),
	// even when the area costs another amount by now
	_, err = a.SaveZone(ctx, g.branchID, g.salcedo, app.ZoneInput{Name: "萨尔塞多村", Fee: 7500, Active: true,
		Polygon: app.Polygon{g.at(3000, -3000), g.at(6000, -3000), g.at(6000, 3000), g.at(3000, 3000)}})
	noErr(t, err)
	o, err = a.EditOrderDetails(ctx, o.ID, "", moveIn(g.at(4000, 1000), "Salcedo Park", nil), g.staff)
	noErr(t, err)
	if o.Totals.Total != 41600 || o.Totals.DeliveryFee != 6900 {
		t.Fatalf("within the area: total %d fee %d", o.Totals.Total, o.Totals.DeliveryFee)
	}
	if kind, _ := lastMoney(t, o.ID); kind != "address" {
		t.Fatalf("a new ledger row %s", kind)
	}
	checked(t, "GZ-S1 within the area", o.ID)
	// a fee is not typed where the area decides it
	_, err = a.EditOrderDetails(ctx, o.ID, "", moveIn(g.cbd(), "Back", i64(1000)), g.staff)
	wantCode(t, err, "VALIDATION")
}

// GZ-S2: free delivery takes off the new fee whole.
func TestPricingSampleGZS2_FreeDelivery(t *testing.T) {
	g := newGZShop(t, &app.PromotionInput{Name: "满300免配送费", Kind: "free_delivery", Threshold: 30000})
	ctx, a := context.Background(), mapsOn()
	o := g.staffOrder(t, g.cbd(), 0, app.StaffLine{ItemID: g.set, Qty: 1})
	if o.Totals.Total != 38000 || o.Totals.Discount != 4900 {
		t.Fatalf("placed: total %d discount %d, hand-worked 380.00, 49.00", o.Totals.Total, o.Totals.Discount)
	}
	checked(t, "GZ-S2 placed", o.ID)
	o, err := a.EditOrderDetails(ctx, o.ID, "", moveIn(g.salcedoAt(), "Salcedo Tower", nil), g.staff)
	noErr(t, err)
	if o.Totals.Total != 38000 || o.Totals.Discount != 6900 || o.Totals.DeliveryFee != 6900 {
		t.Fatalf("moved: total %d discount %d fee %d, hand-worked 380.00, 69.00, 69.00", o.Totals.Total, o.Totals.Discount,
			o.Totals.DeliveryFee)
	}
	if kind, delta := lastMoney(t, o.ID); kind != "address" || delta != 0 {
		t.Fatalf("ledger %s %d, hand-worked address 0.00", kind, delta)
	}
	checked(t, "GZ-S2 moved", o.ID)
}

// GZ-S3: a delivery coupon takes off no more than it did (Q8 A); the
// customer is told the fee and the amount to pay.
func TestPricingSampleGZS3_DeliveryCoupon(t *testing.T) {
	g := newGZShop(t, nil)
	ctx, a := context.Background(), mapsOn()
	cust, phone := customer(t)
	coupon := g.give(t, cust, app.CouponStoreDelivery, 5000, 0, 10)
	at := g.cbd()
	q, err := a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "delivery", Lat: &at[0], Lng: &at[1],
		Items: []app.QuoteLineInput{{ItemID: g.set, Qty: 1}}, CouponIDs: &[]int64{coupon}}, phone)
	noErr(t, err)
	placed, err := a.PlaceOrder(ctx, g.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann",
		AddressLine: "1 Ayala Ave"})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	if o.Totals.Total != 38000 || o.Totals.Discount != 4900 {
		t.Fatalf("placed: total %d discount %d, hand-worked 380.00, 49.00", o.Totals.Total, o.Totals.Discount)
	}
	o, err = a.Accept(ctx, o.ID, 0, g.staff)
	noErr(t, err)
	checked(t, "GZ-S3 placed", o.ID)
	o, err = a.EditOrderDetails(ctx, o.ID, "", moveIn(g.salcedoAt(), "Salcedo Tower", nil), g.staff)
	noErr(t, err)
	if o.Totals.Total != 40000 || o.Totals.Discount != 4900 {
		t.Fatalf("moved: total %d discount %d, hand-worked 400.00, 49.00", o.Totals.Total, o.Totals.Discount)
	}
	if kind, delta := lastMoney(t, o.ID); kind != "address" || delta != 2000 {
		t.Fatalf("ledger %s %d, hand-worked address +20.00", kind, delta)
	}
	checked(t, "GZ-S3 moved", o.ID)
	var body, args string
	noErr(t, a.DB.QueryRow(ctx, `SELECT body, msg_args::text FROM customer_messages WHERE customer_id=$1
		AND msg_key='order.details_changed' ORDER BY id DESC LIMIT 1`, cust).Scan(&body, &args))
	if !strings.Contains(body, "₱49 → ₱69") || !strings.Contains(body, "₱400") || !strings.Contains(args, `"total": "₱400"`) {
		t.Fatalf("the customer's message %q %s", body, args)
	}
}

// GZ-S4, B-S54: paid from the store balance, the cheaper area gives the
// difference back to the balance (P4).
func TestBalanceSampleGZS4_CheaperAreaGivesBack(t *testing.T) {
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
	if c := creditAt(t, cust, g.branchID); c != 50000 {
		t.Fatalf("balance %d, 500.00 given", c)
	}

	at := g.salcedoAt()
	q, err = a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "delivery", Lat: &at[0], Lng: &at[1],
		Items: []app.QuoteLineInput{{ItemID: g.set, Qty: 1}}}, phone)
	noErr(t, err)
	placed, err = a.PlaceOrder(ctx, g.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann",
		AddressLine: "Salcedo Tower", UseCredit: true})
	noErr(t, err)
	o, err := a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	if o.Totals.Total != 41900 || o.CreditPaid != 41900 || creditAt(t, cust, g.branchID) != 8100 {
		t.Fatalf("placed: total %d paid from the balance %d, left %d; hand-worked 419.00, 419.00, 81.00", o.Totals.Total,
			o.CreditPaid, creditAt(t, cust, g.branchID))
	}
	o, err = a.Accept(ctx, o.ID, 0, g.staff)
	noErr(t, err)
	checked(t, "GZ-S4 placed", o.ID)

	qq, err := a.QuoteOrderDetails(ctx, o.ID, moveIn(g.cbd(), "Ayala Tower", nil))
	noErr(t, err)
	if m := qq.Money; m == nil || m.TotalTo != 39900 || m.CreditBack != 2000 || m.CollectTo != 0 {
		t.Fatalf("quote %+v", qq.Money)
	}
	o, err = a.EditOrderDetails(ctx, o.ID, "", moveIn(g.cbd(), "Ayala Tower", nil), g.staff)
	noErr(t, err)
	if o.Totals.Total != 39900 || o.CreditPaid != 39900 || o.Due != 0 || creditAt(t, cust, g.branchID) != 10100 {
		t.Fatalf("moved: total %d paid from the balance %d due %d, left %d; hand-worked 399.00, 399.00, 0, 101.00",
			o.Totals.Total, o.CreditPaid, o.Due, creditAt(t, cust, g.branchID))
	}
	if kind, delta := lastMoney(t, o.ID); kind != "address" || delta != -2000 {
		t.Fatalf("ledger %s %d, hand-worked address −20.00", kind, delta)
	}
	// the vouchers of the order: spent 419.00, 20.00 back
	var spent, back int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT
			COALESCE(sum(-p.amount) FILTER (WHERE j.kind = 'spend'), 0), COALESCE(sum(p.amount) FILTER (WHERE j.kind = 'return'), 0)
		FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id JOIN wallet_accounts w ON w.id = p.account_id
		WHERE j.order_id=$1 AND w.customer_id IS NOT NULL`, o.ID).Scan(&spent, &back))
	if spent != 41900 || back != 2000 {
		t.Fatalf("vouchers: spent %d back %d, hand-worked 419.00 and 20.00", spent, back)
	}
	checked(t, "GZ-S4 moved to the cheaper area", o.ID)
	walletClean(t)
}

// GZ-S5: a staff order marked as paid; the dearer area leaves 20.00 to
// collect (P1), the cheaper one 20.00 paid too much (P6).
func TestPricingSampleGZS5_PaidInAdvance(t *testing.T) {
	g := newGZShop(t, &app.PromotionInput{Name: "满300减30", Kind: "amount_off", Threshold: 30000, Value: 3000})
	ctx, a := context.Background(), mapsOn()
	gcash := payPH(t, g.store)
	o := g.staffOrder(t, g.cbd(), gcash, app.StaffLine{ItemID: g.set, Qty: 1})
	if o.Totals.Total != 39900 || o.PaymentStatus != "paid" {
		t.Fatalf("placed: %d %s", o.Totals.Total, o.PaymentStatus)
	}
	checked(t, "GZ-S5 paid in advance", o.ID)
	o, err := a.EditOrderDetails(ctx, o.ID, "", moveIn(g.salcedoAt(), "Salcedo Tower", nil), g.staff)
	noErr(t, err)
	if o.Totals.Total != 41900 || o.PaymentStatus != "unpaid" || o.Due != 2000 || *o.AmountReceived != 39900 {
		t.Fatalf("dearer: total %d %s due %d received %d; hand-worked 419.00 unpaid, 20.00 to collect", o.Totals.Total,
			o.PaymentStatus, o.Due, *o.AmountReceived)
	}
	checked(t, "GZ-S5 dearer area", o.ID)

	o = g.staffOrder(t, g.salcedoAt(), gcash, app.StaffLine{ItemID: g.set, Qty: 1})
	if o.Totals.Total != 41900 {
		t.Fatalf("placed at 69: %d", o.Totals.Total)
	}
	o, err = a.EditOrderDetails(ctx, o.ID, "", moveIn(g.cbd(), "Ayala Tower", nil), g.staff)
	noErr(t, err)
	if o.Totals.Total != 39900 || o.PaymentStatus != "paid" || o.Overpaid != 2000 {
		t.Fatalf("cheaper: total %d %s overpaid %d; hand-worked 399.00 paid, 20.00 too much", o.Totals.Total, o.PaymentStatus,
			o.Overpaid)
	}
	checked(t, "GZ-S5 cheaper area", o.ID)
}

// GZ-S6: a typed amount to pay keeps the area; a round-off stays as it is.
func TestPricingSampleGZS6_TypedAmountAndRoundOff(t *testing.T) {
	g := newGZShop(t, &app.PromotionInput{Name: "满300减30", Kind: "amount_off", Threshold: 30000, Value: 3000})
	ctx, a := context.Background(), mapsOn()
	o := g.staffOrder(t, g.cbd(), 0, app.StaffLine{ItemID: g.set, Qty: 1})
	o, err := a.SetOrderAdjust(ctx, o.ID, 0, app.Adjust{Mode: "set_total", Amount: 39000, Reason: "老客"}, g.staff)
	noErr(t, err)
	if o.Totals.Total != 39000 {
		t.Fatalf("typed: %d", o.Totals.Total)
	}
	_, err = a.EditOrderDetails(ctx, o.ID, "", moveIn(g.salcedoAt(), "Salcedo Tower", nil), g.staff)
	wantCode(t, err, "SET_TOTAL")
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	if o.Totals.Total != 39000 || o.Totals.DeliveryFee != 4900 {
		t.Fatalf("refused but moved: %d %d", o.Totals.Total, o.Totals.DeliveryFee)
	}
	checked(t, "GZ-S6 typed amount stays", o.ID)

	o = g.staffOrder(t, g.cbd(), 0, app.StaffLine{ItemID: g.set, Qty: 1})
	o, err = a.SetOrderAdjust(ctx, o.ID, 0, app.Adjust{Mode: "round", Amount: 900}, g.staff)
	noErr(t, err)
	if o.Totals.Total != 39000 {
		t.Fatalf("rounded: %d", o.Totals.Total)
	}
	o, err = a.EditOrderDetails(ctx, o.ID, "", moveIn(g.salcedoAt(), "Salcedo Tower", nil), g.staff)
	noErr(t, err)
	if o.Totals.Total != 41000 || o.Totals.RoundOff != 900 {
		t.Fatalf("moved: total %d round-off %d; hand-worked 410.00, 9.00", o.Totals.Total, o.Totals.RoundOff)
	}
	if kind, delta := lastMoney(t, o.ID); kind != "address" || delta != 2000 {
		t.Fatalf("ledger %s %d, hand-worked address +20.00", kind, delta)
	}
	checked(t, "GZ-S6 round-off stays", o.ID)
}

// readyAndOut packs the order, gives it to rider1 and has them set off.
func (g *gzShop) readyAndOut(t *testing.T, o *app.Order) *app.Order {
	t.Helper()
	ctx, a := context.Background(), mapsOn()
	var err error
	for _, it := range o.Items {
		o, err = a.SetItemStatus(ctx, o.ID, it.ID, "ready", app.Actor{Type: "system"})
		noErr(t, err)
	}
	o, err = a.Pack(ctx, o.ID, 1, o.ManifestVersion, g.staff)
	noErr(t, err)
	o, err = a.AssignRider(ctx, o.ID, g.rider1, g.staff)
	noErr(t, err)
	o, err = checkedPickup(a, ctx, o.Delivery.ID, g.rider1)
	noErr(t, err)
	return o
}

// GZ-S7: a failed delivery goes to a new address in another area; the
// second trip costs nothing more (Q12 A).
func TestPricingSampleGZS7_FailedThenAnotherArea(t *testing.T) {
	g := newGZShop(t, &app.PromotionInput{Name: "满300减30", Kind: "amount_off", Threshold: 30000, Value: 3000})
	ctx, a := context.Background(), mapsOn()
	o := g.readyAndOut(t, g.staffOrder(t, g.cbd(), 0, app.StaffLine{ItemID: g.set, Qty: 1}))
	o, err := a.RiderFail(ctx, o.Delivery.ID, g.rider1, app.FailInput{Code: "other", Reason: "nobody home"})
	noErr(t, err)
	checked(t, "GZ-S7 failed", o.ID)
	w, err := a.OrderEditWindow(ctx, o.ID)
	noErr(t, err)
	if w.Fields[app.FieldAddress] != "" || w.FeeTyped {
		t.Fatalf("after a failed delivery %+v", w)
	}
	o, err = a.EditOrderDetails(ctx, o.ID, "", moveIn(g.salcedoAt(), "Salcedo Tower", nil), g.staff)
	noErr(t, err)
	if o.Totals.Total != 41900 || o.Due != 41900 {
		t.Fatalf("moved: total %d due %d; hand-worked 419.00", o.Totals.Total, o.Due)
	}
	if kind, delta := lastMoney(t, o.ID); kind != "address" || delta != 2000 {
		t.Fatalf("ledger %s %d, hand-worked address +20.00", kind, delta)
	}
	checked(t, "GZ-S7 moved after the failure", o.ID)
	o, err = a.Redeliver(ctx, o.ID, g.rider1, g.staff)
	noErr(t, err)
	_, err = checkedPickup(a, ctx, o.Delivery.ID, g.rider1)
	noErr(t, err)
	o, err = a.RiderDeliver(ctx, o.Delivery.ID, g.rider1, 41900)
	noErr(t, err)
	if o.PaymentStatus != "paid" || o.Totals.Total != 41900 {
		t.Fatalf("delivered: %s %d", o.PaymentStatus, o.Totals.Total)
	}
	checked(t, "GZ-S7 delivered", o.ID)
}

// GZ-S8 (GZ9): after the rider set off the address still changes, at a fee
// staff type; paid in advance, the rider collects the difference.
func TestPricingSampleGZS8_AfterSettingOff(t *testing.T) {
	g := newGZShop(t, &app.PromotionInput{Name: "满300减30", Kind: "amount_off", Threshold: 30000, Value: 3000})
	ctx, a := context.Background(), mapsOn()
	_, err := a.DB.Exec(ctx, `INSERT INTO rider_devices (user_id, platform, token) VALUES ($1, 'web', $2)`, g.rider1, uniq("tok"))
	noErr(t, err)
	o := g.readyAndOut(t, g.staffOrder(t, g.cbd(), 0, app.StaffLine{ItemID: g.set, Qty: 1}))
	w, err := a.OrderEditWindow(ctx, o.ID)
	noErr(t, err)
	if w.Fields[app.FieldAddress] != "" || !w.FeeTyped || w.DeliveryFee != 4900 {
		t.Fatalf("on the way %+v", w)
	}
	_, err = a.EditOrderDetails(ctx, o.ID, "", moveIn(g.salcedoAt(), "Salcedo Tower", nil), g.staff)
	wantCode(t, err, "FEE_REQUIRED")
	q, err := a.QuoteOrderDetails(ctx, o.ID, moveIn(g.salcedoAt(), "Salcedo Tower", i64(8000)))
	noErr(t, err)
	if m := q.Money; m == nil || !m.FeeTyped || m.FeeFrom != 4900 || m.FeeTo != 8000 || m.TotalTo != 43000 || m.CollectTo != 43000 {
		t.Fatalf("quote %+v", q.Money)
	}
	o, err = a.EditOrderDetails(ctx, o.ID, "", moveIn(g.salcedoAt(), "Salcedo Tower", i64(8000)), g.staff)
	noErr(t, err)
	if o.Totals.Total != 43000 || o.Totals.DeliveryFee != 8000 || o.Due != 43000 {
		t.Fatalf("moved on the way: total %d fee %d due %d; hand-worked 430.00, 80.00", o.Totals.Total, o.Totals.DeliveryFee, o.Due)
	}
	if kind, delta := lastMoney(t, o.ID); kind != "address" || delta != 3100 {
		t.Fatalf("ledger %s %d, hand-worked address +31.00", kind, delta)
	}
	checked(t, "GZ-S8 typed fee on the way", o.ID)
	var pushes int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='push' AND (payload->>'user_id')::bigint = $1
		AND payload->'message'->>'body' LIKE '%Salcedo Tower%💵 ₱430'`, g.rider1).Scan(&pushes))
	if pushes != 1 {
		t.Fatalf("the rider was told the new amount %d times", pushes)
	}
	var typed bool
	var feeTo int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT fee_typed, fee_to FROM order_changes WHERE order_id=$1 ORDER BY id DESC LIMIT 1`, o.ID).
		Scan(&typed, &feeTo))
	if !typed || feeTo != 8000 {
		t.Fatalf("change row: typed %v fee %d", typed, feeTo)
	}
	// typing the same fee moves nothing
	o, err = a.EditOrderDetails(ctx, o.ID, "", moveIn(g.at(4000, 500), "Salcedo Park", i64(8000)), g.staff)
	noErr(t, err)
	if o.Totals.Total != 43000 {
		t.Fatalf("same fee: %d", o.Totals.Total)
	}
	o, err = a.RiderDeliver(ctx, o.Delivery.ID, g.rider1, 43000)
	noErr(t, err)
	checked(t, "GZ-S8 delivered", o.ID)

	// paid in advance 399.00, then 80.00 typed on the way: 31.00 at the door
	gcash := payPH(t, g.store)
	o = g.readyAndOut(t, g.staffOrder(t, g.cbd(), gcash, app.StaffLine{ItemID: g.set, Qty: 1}))
	o, err = a.EditOrderDetails(ctx, o.ID, "", moveIn(g.salcedoAt(), "Salcedo Tower", i64(8000)), g.staff)
	noErr(t, err)
	if o.Totals.Total != 43000 || o.PaymentStatus != "unpaid" || o.Due != 3100 || *o.AmountReceived != 39900 {
		t.Fatalf("prepaid on the way: total %d %s due %d received %d; hand-worked 430.00 unpaid, 31.00 to collect",
			o.Totals.Total, o.PaymentStatus, o.Due, *o.AmountReceived)
	}
	checked(t, "GZ-S8 prepaid, typed fee on the way", o.ID)
	o, err = a.RiderDeliver(ctx, o.Delivery.ID, g.rider1, 3100)
	noErr(t, err)
	if o.PaymentStatus != "paid" || *o.AmountReceived != 43000 {
		t.Fatalf("delivered: %s received %d", o.PaymentStatus, *o.AmountReceived)
	}
	checked(t, "GZ-S8 prepaid delivered", o.ID)
}

// Outside every area at a fee typed; the area's minimum against the goods
// (GZ4); an API key moves no money; an area picked from a list.
func TestOrderEditMoneyEdges(t *testing.T) {
	g := newGZShop(t, nil)
	ctx, a := context.Background(), mapsOn()
	o := g.staffOrder(t, g.cbd(), 0, app.StaffLine{ItemID: g.set, Qty: 1})
	checked(t, "placed", o.ID)
	// BGC wants 500.00 of goods: 120.00 short, staff may still save (Q9 A)
	q, err := a.QuoteOrderDetails(ctx, o.ID, moveIn(g.bgcAt(), "BGC Tower", nil))
	noErr(t, err)
	if m := q.Money; m == nil || m.MinOrder != 50000 || m.Short != 12000 || m.TotalTo != 47900 {
		t.Fatalf("BGC quote %+v", q.Money)
	}
	// a key may not move the money
	in := moveIn(g.bgcAt(), "BGC Tower", nil)
	in.NoMoney = true
	_, err = a.EditOrderDetails(ctx, o.ID, "", in, g.staff)
	wantCode(t, err, "ZONE_CHANGE")
	o, err = a.EditOrderDetails(ctx, o.ID, "", moveIn(g.bgcAt(), "BGC Tower", nil), g.staff)
	noErr(t, err)
	if o.Totals.Total != 47900 {
		t.Fatalf("BGC: %d", o.Totals.Total)
	}
	checked(t, "BGC below its minimum", o.ID)
	// outside every area only at a fee typed; the order then has no area
	_, err = a.EditOrderDetails(ctx, o.ID, "", moveIn(g.nowhere(), "Far away", nil), g.staff)
	wantCode(t, err, "OUT_OF_ZONE")
	_, err = a.EditOrderDetails(ctx, o.ID, "", moveIn(g.nowhere(), "Far away", i64(-1)), g.staff)
	wantCode(t, err, "VALIDATION")
	o, err = a.EditOrderDetails(ctx, o.ID, "", moveIn(g.nowhere(), "Far away", i64(15000)), g.staff)
	noErr(t, err)
	var zoneID *int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT zone_id FROM orders WHERE id=$1`, o.ID).Scan(&zoneID))
	if o.Totals.Total != 53000 || o.Totals.DeliveryFee != 15000 || zoneID != nil {
		t.Fatalf("outside: total %d fee %d zone %v", o.Totals.Total, o.Totals.DeliveryFee, zoneID)
	}
	checked(t, "outside at a typed fee", o.ID)
	// only the words of that address change: the fee typed for it stays
	o, err = a.EditOrderDetails(ctx, o.ID, "", moveIn(g.nowhere(), "Far away, gate 2", nil), g.staff)
	noErr(t, err)
	if o.Totals.Total != 53000 || o.Totals.DeliveryFee != 15000 || o.AddressLine != "Far away, gate 2" {
		t.Fatalf("words only: total %d fee %d %q", o.Totals.Total, o.Totals.DeliveryFee, o.AddressLine)
	}
	checked(t, "outside, words only", o.ID)
	// and back into an area: its fee
	o, err = a.EditOrderDetails(ctx, o.ID, "", moveIn(g.cbd(), "Ayala Tower", nil), g.staff)
	noErr(t, err)
	if o.Totals.Total != 42900 {
		t.Fatalf("back: %d", o.Totals.Total)
	}
	checked(t, "back in an area", o.ID)
	// a change that says it moved the money, with no line in the ledger:
	// the check finds it (GZ6)
	var fake int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO order_changes (order_id, branch_id, actor_type, reason, fields, fee_from, fee_to,
			total_from, total_to) VALUES ($1, $2, 'staff', 'call', '[{"field": "address_line", "from": "a", "to": "b"}]', 4900, 6900, 42900, 44900) RETURNING id`, o.ID, g.branchID).
		Scan(&fake))
	bad, err := a.CheckOrderMoney(ctx, o.ID)
	noErr(t, err)
	if len(bad) != 1 || !strings.HasPrefix(bad[0], "GZ6 ") {
		t.Fatalf("a change with no ledger line: %v", bad)
	}
	_, err = a.DB.Exec(ctx, `DELETE FROM order_changes WHERE id=$1`, fake)
	noErr(t, err)
	checked(t, "the made-up change gone", o.ID)

	// a store that picks areas from a list: the area named, or the order's
	s := newStore(t, false)
	plainStore(t, s)
	far, err := testApp.SaveZone(ctx, s.branchID, 0, app.ZoneInput{Name: "Far", Fee: 8900, Active: true})
	noErr(t, err)
	out, err := testApp.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), app.StaffOrderInput{
		Member:      app.MemberInput{Phone: "+639171234111", Source: "wechat", AddressLine: "1 Main St"},
		ServiceType: "delivery", ZoneID: &s.zoneID, Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}}})
	noErr(t, err)
	lo := out.Order
	if lo.Totals.Total != 6900+6900 {
		t.Fatalf("list placed %d", lo.Totals.Total)
	}
	lo, err = testApp.EditOrderDetails(ctx, lo.ID, "", app.OrderDetailsInput{AddressLine: sp("2 Main St"), Reason: "call"}, s.staff)
	noErr(t, err)
	if lo.Totals.Total != 13800 {
		t.Fatalf("same area: %d", lo.Totals.Total)
	}
	lo, err = testApp.EditOrderDetails(ctx, lo.ID, "", app.OrderDetailsInput{AddressLine: sp("9 Far Rd"), ZoneID: &far,
		Reason: "call"}, s.staff)
	noErr(t, err)
	if lo.Totals.Total != 6900+8900 || lo.Totals.DeliveryFee != 8900 {
		t.Fatalf("list, another area: %d %d", lo.Totals.Total, lo.Totals.DeliveryFee)
	}
	checked(t, "list: another area", lo.ID)
}
