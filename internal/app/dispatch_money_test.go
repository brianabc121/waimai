package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// A rider back at the store, the dispatch desk's second batch
// (docs/DISPATCH_DESIGN.md §8, §13; docs/PRICING_CHECK.md PS1–PS4, samples
// PS-S1, PS-S2, PS-S3, PS-S5; docs/BALANCE_CHECK.md B-S59). Every number
// here was worked out by hand in those sections; never copy a number from
// the program's output into this file. Every step is checked.

// psShop is the gzShop (马卡蒂 CBD 49.00, no tax, service charge or
// packaging) with the goods of the PS samples: A 330.00, B 207.00, C 199.50,
// F 251.00; with the delivery fee 379.00, 256.00, 248.50 and 300.00. Rider
// 1 is Jun, rider 2 Mark.
type psShop struct {
	*gzShop
	a, b, c, f int64
	gcash      int64
}

func newPSShop(t *testing.T) *psShop {
	t.Helper()
	g := newGZShop(t, nil)
	ctx, a := context.Background(), mapsOn()
	var cat int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM menu_categories WHERE branch_id=$1 ORDER BY id LIMIT 1`, g.branchID).Scan(&cat))
	mk := func(name string, price int64) int64 {
		id, err := a.SaveItem(ctx, g.branchID, 0, app.ItemInput{Name: name, Price: price, CategoryID: cat, Published: true,
			DeliveryAvailable: true, PickupAvailable: true})
		noErr(t, err)
		return id
	}
	p := &psShop{gzShop: g, gcash: payPH(t, g.store)}
	p.a, p.b, p.c, p.f = mk("A", 33000), mk("B", 20700), mk("C", 19950), mk("F", 25100)
	return p
}

// withBalance is a customer holding 100.00 of store balance, from a refund
// of an earlier pickup of two sets (760.00, cash at the counter).
func (p *psShop) withBalance(t *testing.T) (int64, string) {
	t.Helper()
	return p.withBalanceOf(t, 10000)
}

// withBalanceOf is the same with amount refunded into the balance.
func (p *psShop) withBalanceOf(t *testing.T, amount int64) (int64, string) {
	t.Helper()
	ctx, a := context.Background(), mapsOn()
	cust, phone := customer(t)
	q, err := a.CreateQuote(ctx, p.slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: p.set, Qty: 2}}}, phone)
	noErr(t, err)
	placed, err := a.PlaceOrder(ctx, p.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	first, err := a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	first = finishPickup(t, first, p.staff)
	_, _, err = a.Refund(ctx, first.ID, app.RefundInput{Lines: refundLines(itemByName(first, "set").ID, 2), Reason: "x",
		ToCredit: true, Consent: "phone", Amount: i64(amount)}, p.staff)
	noErr(t, err)
	if c := creditAt(t, cust, p.branchID); c != amount {
		t.Fatalf("balance %d, %d given", c, amount)
	}
	return cust, phone
}

// threeOut is PS-S1's trip: Jun carries A (379.00, cash on delivery), B
// (256.00, paid online when ordered) and C (248.50, 100.00 of it from the
// customer's store balance, 148.50 at the door), none tapped delivered.
func (p *psShop) threeOut(t *testing.T) (oa, ob, oc *app.Order, cust int64) {
	t.Helper()
	ctx, a := context.Background(), mapsOn()
	oa = p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.a, Qty: 1})
	ob = p.staffOrder(t, p.cbd(), p.gcash, app.StaffLine{ItemID: p.b, Qty: 1})
	cust, phone := p.withBalance(t)
	at := p.cbd()
	q, err := a.CreateQuote(ctx, p.slug, app.QuoteInput{ServiceType: "delivery", Lat: &at[0], Lng: &at[1],
		Items: []app.QuoteLineInput{{ItemID: p.c, Qty: 1}}}, phone)
	noErr(t, err)
	placed, err := a.PlaceOrder(ctx, p.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann",
		AddressLine: "Ayala Tower", UseCredit: true})
	noErr(t, err)
	oc, err = a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	oc, err = a.Accept(ctx, oc.ID, 0, p.staff)
	noErr(t, err)
	if oa.Totals.Total != 37900 || oa.PaymentStatus != "unpaid" || oa.Due != 37900 {
		t.Fatalf("A: %d %s due %d; hand-worked 379.00 unpaid, 379.00 at the door", oa.Totals.Total, oa.PaymentStatus, oa.Due)
	}
	if ob.Totals.Total != 25600 || ob.PaymentStatus != "paid" {
		t.Fatalf("B: %d %s; hand-worked 256.00 paid", ob.Totals.Total, ob.PaymentStatus)
	}
	if oc.Totals.Total != 24850 || oc.CreditPaid != 10000 || oc.PaymentStatus != "unpaid" || oc.Due != 14850 ||
		creditAt(t, cust, p.branchID) != 0 {
		t.Fatalf("C: %d, balance %d, %s due %d; hand-worked 248.50, 100.00, unpaid, 148.50", oc.Totals.Total, oc.CreditPaid,
			oc.PaymentStatus, oc.Due)
	}
	oa, ob, oc = p.readyAndOut(t, oa), p.readyAndOut(t, ob), p.readyAndOut(t, oc)
	for _, o := range []*app.Order{oa, ob, oc} {
		checked(t, "PS-S1 on the road", o.ID)
	}
	return oa, ob, oc, cust
}

// cashOf is the order's cash collection, nil when none.
func cashOf(t *testing.T, branchID, orderID int64) *app.CashCollection {
	t.Helper()
	l, err := testApp.ListCash(context.Background(), branchID)
	noErr(t, err)
	for _, c := range l {
		if c.OrderID == orderID {
			return c
		}
	}
	return nil
}

// boardCash is what the desk shows: the rider's cash in hand, what is to be
// collected at the door of the orders waiting and of those on the road.
func boardCash(t *testing.T, branchID, riderID int64) (held, mid, right int64) {
	t.Helper()
	b, err := testApp.Dispatch(context.Background(), branchID)
	noErr(t, err)
	for _, r := range b.Riders {
		if r.ID == riderID {
			return r.CashHeld, b.DueMid, b.DueRight
		}
	}
	t.Fatalf("rider %d not on the board", riderID)
	return
}

func backAll(oa, ob, oc *app.Order, collectedA int64) app.RiderBackInput {
	return app.RiderBackInput{Orders: []app.BackOrder{
		{OrderID: oa.ID, Outcome: "delivered", Due: 37900, Collected: collectedA},
		{OrderID: ob.ID, Outcome: "delivered", Due: 0},
		{OrderID: oc.ID, Outcome: "delivered", Due: 14850, Collected: 14850},
	}}
}

// PS-S1: Jun back with three orders, everything collected; the 527.50 Jun
// holds handed in with one tap.
func TestPricingSamplePSS1_RiderBack(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	oa, ob, oc, cust := p.threeOut(t)
	if held, mid, right := boardCash(t, p.branchID, p.rider1); held != 0 || mid != 0 || right != 52750 {
		t.Fatalf("on the road: Jun holds %d, waiting %d, on the road %d; hand-worked 0, 0, 379.00 + 148.50 = 527.50", held, mid, right)
	}
	// Jun's phone knows where they are: the store. Confirmed at the desk, that
	// is not the customer's door (PS2).
	_, err := a.DB.Exec(ctx, `INSERT INTO rider_tracks (user_id, lat, lng, accuracy, at) VALUES ($1,$2,$3,10, now() - interval '20 seconds')`,
		p.rider1, p.base[0], p.base[1])
	noErr(t, err)

	key := uniq("k")
	res, err := a.RiderBack(ctx, p.branchID, p.rider1, key, backAll(oa, ob, oc, 37900), p.staff)
	noErr(t, err)
	if res.Owed != 52750 || res.Pending != 2 {
		t.Fatalf("Jun holds %d in %d, hand-worked 379.00 + 148.50 = 527.50 in 2", res.Owed, res.Pending)
	}
	for _, o := range res.Orders {
		if o.FulfillmentStatus != "delivered" || o.PaymentStatus != "paid" {
			t.Fatalf("%s: %s %s", o.PublicNo, o.FulfillmentStatus, o.PaymentStatus)
		}
		checked(t, "PS-S1 delivered at the desk", o.ID)
	}
	if c := cashOf(t, p.branchID, oa.ID); c == nil || c.RiderID != p.rider1 || c.AmountDue != 37900 || c.AmountCollected != 37900 ||
		c.ReconcileStatus != "pending" {
		t.Fatalf("A's cash: %+v; hand-worked Jun's, 379.00 due and collected", c)
	}
	if c := cashOf(t, p.branchID, ob.ID); c != nil {
		t.Fatalf("B was paid before: no cash at the door (P9), got %+v", c)
	}
	if c := cashOf(t, p.branchID, oc.ID); c == nil || c.RiderID != p.rider1 || c.AmountDue != 14850 || c.AmountCollected != 14850 {
		t.Fatalf("C's cash: %+v; hand-worked Jun's, 148.50", c)
	}
	// C's balance was taken when it was ordered: nothing moves now (the
	// platform's fee on the completed order is no voucher of the balance)
	var vouchers int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM wallet_journals WHERE order_id=$1 AND NOT starts_with(kind, 'fee_')`, oc.ID).Scan(&vouchers))
	if creditAt(t, cust, p.branchID) != 0 || vouchers != 1 {
		t.Fatalf("C: the customer holds %d, %d vouchers; hand-worked 0 and the one spend", creditAt(t, cust, p.branchID), vouchers)
	}
	// who tapped it and for whom; no drop pin from the store
	d := auditOf(t, oa.ID, "delivery.delivered")
	if d["rider_id"] != float64(p.rider1) || d["amount_collected"] != float64(37900) {
		t.Fatalf("audit: %+v", d)
	}
	var actor string
	var dropped bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT actor_type FROM audit_logs WHERE order_id=$1 AND action='delivery.delivered'`, oa.ID).Scan(&actor))
	noErr(t, a.DB.QueryRow(ctx, `SELECT drop_lat IS NOT NULL FROM orders WHERE id=$1`, oa.ID).Scan(&dropped))
	if actor != "staff" || dropped {
		t.Fatalf("tapped by %s, drop pin kept %v; want staff and none", actor, dropped)
	}
	if held, _, right := boardCash(t, p.branchID, p.rider1); held != 52750 || right != 0 {
		t.Fatalf("back: Jun holds %d, on the road %d; hand-worked 527.50 and 0", held, right)
	}
	// the same tap again does nothing more
	_, err = a.RiderBack(ctx, p.branchID, p.rider1, key, backAll(oa, ob, oc, 37900), p.staff)
	noErr(t, err)
	if c, _ := a.RiderCashHeld(ctx, p.branchID, p.rider1); c.Owed != 52750 || c.Pending != 2 {
		t.Fatalf("again: %+v", c)
	}

	// the hand-in: counted 527.50, the same as Jun holds
	before := reconToday(t, p.store)
	if before.Cash.RiderCollected != 52750 || before.Cash.RiderReturned != 0 || before.Cash.RiderPending != 52750 {
		t.Fatalf("before the hand-in: %+v", before.Cash)
	}
	hkey := uniq("k")
	h, err := a.HandIn(ctx, p.branchID, p.rider1, hkey, app.HandInInput{Returned: 52750}, p.staff)
	noErr(t, err)
	if h.Owed != 52750 || h.Returned != 52750 || h.Count != 2 {
		t.Fatalf("hand-in %+v; hand-worked 527.50 in 2", h)
	}
	for _, o := range []*app.Order{oa, oc} {
		if c := cashOf(t, p.branchID, o.ID); c.ReconcileStatus != "reconciled" || c.AmountReturned == nil || *c.AmountReturned != c.AmountCollected {
			t.Fatalf("%s handed in: %+v", o.PublicNo, c)
		}
		checked(t, "PS-S1 handed in", o.ID)
	}
	after := reconToday(t, p.store)
	if after.Cash.RiderReturned != 52750 || after.Cash.RiderPending != 0 || after.Cash.Expected-before.Cash.Expected != 52750 {
		t.Fatalf("after the hand-in: %+v (before %+v); hand-worked 527.50 more in the cash box", after.Cash, before.Cash)
	}
	if held, _, _ := boardCash(t, p.branchID, p.rider1); held != 0 {
		t.Fatalf("Jun still holds %d", held)
	}
	// asked again with the same key: the same answer; with a new one: nothing held
	again, err := a.HandIn(ctx, p.branchID, p.rider1, hkey, app.HandInInput{Returned: 52750}, p.staff)
	noErr(t, err)
	if *again != *h {
		t.Fatalf("again: %+v", again)
	}
	_, err = a.HandIn(ctx, p.branchID, p.rider1, hkey, app.HandInInput{Returned: 50000}, p.staff)
	wantCode(t, err, "IDEMPOTENCY_CONFLICT")
	_, err = a.HandIn(ctx, p.branchID, p.rider1, uniq("k"), app.HandInInput{Returned: 0}, p.staff)
	wantCode(t, err, "NOTHING_HELD")
}

// PS-S2: A's customer gave only 350.00: 29.00 short, Jun holds 498.50;
// the hand-in is of what Jun holds, the 29.00 is for the cash page (P2).
func TestPricingSamplePSS2_ShortAtTheDoor(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	oa, ob, oc, _ := p.threeOut(t)
	res, err := a.RiderBack(ctx, p.branchID, p.rider1, uniq("k"), backAll(oa, ob, oc, 35000), p.staff)
	noErr(t, err)
	if res.Owed != 49850 {
		t.Fatalf("Jun holds %d, hand-worked 350.00 + 148.50 = 498.50", res.Owed)
	}
	c := cashOf(t, p.branchID, oa.ID)
	o, err := a.GetOrder(ctx, oa.ID)
	noErr(t, err)
	if c.AmountCollected != 35000 || c.Short != 2900 || o.PaymentStatus != "unpaid" || o.FulfillmentStatus != "delivered" {
		t.Fatalf("A: %+v, %s %s; hand-worked 350.00 collected, 29.00 short, unpaid", c, o.PaymentStatus, o.FulfillmentStatus)
	}
	checked(t, "PS-S2 A short", oa.ID)
	h, err := a.HandIn(ctx, p.branchID, p.rider1, uniq("k"), app.HandInInput{Returned: 49850}, p.staff)
	noErr(t, err)
	if h.Count != 2 {
		t.Fatalf("hand-in %+v", h)
	}
	c = cashOf(t, p.branchID, oa.ID)
	if c.ReconcileStatus != "reconciled" || *c.AmountReturned != 35000 || c.Short != 2900 {
		t.Fatalf("A handed in: %+v; still 29.00 short", c)
	}
	checked(t, "PS-S2 handed in", oa.ID)
	// the cash page: the rest came in at the counter
	_, err = a.SettleShort(ctx, c.ID, "collected", "", p.staff)
	noErr(t, err)
	o, err = a.GetOrder(ctx, oa.ID)
	noErr(t, err)
	if o.PaymentStatus != "paid" {
		t.Fatalf("A after the rest: %s", o.PaymentStatus)
	}
	checked(t, "PS-S2 the rest at the counter", oa.ID)
}

// PS-S3: counted 500.00 of the 527.50 Jun holds: no hand-in, nothing
// changes; the deliveries stay recorded.
func TestPricingSamplePSS3_CountedDifferent(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	oa, ob, oc, _ := p.threeOut(t)
	_, err := a.RiderBack(ctx, p.branchID, p.rider1, uniq("k"), backAll(oa, ob, oc, 37900), p.staff)
	noErr(t, err)
	before := reconToday(t, p.store)
	_, err = a.HandIn(ctx, p.branchID, p.rider1, uniq("k"), app.HandInInput{Returned: 50000}, p.staff)
	wantCode(t, err, "HAND_IN_DIFF")
	if d := detailOf(t, err); d["owed"] != int64(52750) || d["returned"] != int64(50000) || d["diff"] != int64(2750) {
		t.Fatalf("the difference: %+v; hand-worked 527.50 − 500.00 = 27.50", d)
	}
	for _, o := range []*app.Order{oa, oc} {
		if c := cashOf(t, p.branchID, o.ID); c.ReconcileStatus != "pending" || c.AmountReturned != nil {
			t.Fatalf("%s: %+v; still waiting", o.PublicNo, c)
		}
		checked(t, "PS-S3 not handed in", o.ID)
	}
	after := reconToday(t, p.store)
	if after.Cash != before.Cash || after.Cash.RiderPending != 52750 || after.Cash.RiderReturned != 0 {
		t.Fatalf("the cash box moved: before %+v, after %+v", before.Cash, after.Cash)
	}
	if held, _, _ := boardCash(t, p.branchID, p.rider1); held != 52750 {
		t.Fatalf("Jun holds %d, hand-worked 527.50", held)
	}
}

// PS-S5 (PS4): F handed over to Jun by mistake, taken back before Jun left,
// given to Mark: the 300.00 is Mark's to hand in, Jun holds nothing.
func TestPricingSamplePSS5_UndoThenAnotherRider(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	o := p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1})
	if o.Totals.Total != 30000 || o.Due != 30000 {
		t.Fatalf("F: %d due %d, hand-worked 300.00", o.Totals.Total, o.Due)
	}
	o = p.readyAndOut(t, o)
	checked(t, "PS-S5 Jun took it", o.ID)
	// money taken at the door cannot be taken back with it (PS4)
	tamper(t, `INSERT INTO cash_collections (order_id, branch_id, rider_id, amount_due, amount_collected) VALUES ($1,$2,$3,30000,30000)`,
		o.ID, p.branchID, p.rider1)
	_, err := a.UndoHandoff(ctx, o.ID, p.staff)
	wantCode(t, err, "COLLECTED")
	tamper(t, `DELETE FROM cash_collections WHERE order_id=$1`, o.ID)

	o, err = a.UndoHandoff(ctx, o.ID, p.staff)
	noErr(t, err)
	checked(t, "PS-S5 back on the counter", o.ID)
	o, err = a.AssignRider(ctx, o.ID, p.rider2, p.staff)
	noErr(t, err)
	o, err = checkedPickup(a, ctx, o.Delivery.ID, p.rider2)
	noErr(t, err)
	// Jun cannot be confirmed for an order Mark carries
	in := app.RiderBackInput{Orders: []app.BackOrder{{OrderID: o.ID, Outcome: "delivered", Due: 30000, Collected: 30000}}}
	_, err = a.RiderBack(ctx, p.branchID, p.rider1, uniq("k"), in, p.staff)
	wantCode(t, err, "NOT_THEIRS")
	res, err := a.RiderBack(ctx, p.branchID, p.rider2, uniq("k"), in, p.staff)
	noErr(t, err)
	if res.Owed != 30000 {
		t.Fatalf("Mark holds %d, hand-worked 300.00", res.Owed)
	}
	if c := cashOf(t, p.branchID, o.ID); c == nil || c.RiderID != p.rider2 || c.AmountCollected != 30000 {
		t.Fatalf("F's cash: %+v; hand-worked Mark's 300.00", c)
	}
	checked(t, "PS-S5 Mark delivered", o.ID)
	if held, _, _ := boardCash(t, p.branchID, p.rider1); held != 0 {
		t.Fatalf("Jun holds %d, hand-worked 0", held)
	}
	if held, _, _ := boardCash(t, p.branchID, p.rider2); held != 30000 {
		t.Fatalf("Mark holds %d, hand-worked 300.00", held)
	}
}

// The desk's confirmation refuses what it should, records nothing then, and
// passes over what the rider finished on the phone meanwhile (PS2).
func TestRiderBackEdges(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	oa, ob, oc, _ := p.threeOut(t)
	try := func(orders ...app.BackOrder) error {
		_, err := a.RiderBack(ctx, p.branchID, p.rider1, uniq("k"), app.RiderBackInput{Orders: orders}, p.staff)
		return err
	}
	unmoved := func(step string) {
		t.Helper()
		for _, o := range []*app.Order{oa, oc} {
			got, err := a.GetOrder(ctx, o.ID)
			noErr(t, err)
			if got.FulfillmentStatus != "out_for_delivery" || cashOf(t, p.branchID, o.ID) != nil {
				t.Fatalf("%s: %s moved to %s", step, o.PublicNo, got.FulfillmentStatus)
			}
		}
	}
	wantCode(t, try(), "VALIDATION")
	wantCode(t, try(app.BackOrder{OrderID: oa.ID, Outcome: "lost"}), "VALIDATION")
	wantCode(t, try(app.BackOrder{OrderID: oa.ID, Outcome: "failed", Reason: "  "}), "VALIDATION")
	wantCode(t, try(app.BackOrder{OrderID: oa.ID, Outcome: "delivered", Due: 37900, Collected: -1}), "VALIDATION")
	wantCode(t, try(app.BackOrder{OrderID: oa.ID, Outcome: "delivered", Due: 37900, Collected: 37900},
		app.BackOrder{OrderID: oa.ID, Outcome: "delivered", Due: 37900, Collected: 37900}), "VALIDATION")
	// what the desk saw was due is not what is due now: nothing is recorded,
	// C included, and the order is named
	err := try(app.BackOrder{OrderID: oc.ID, Outcome: "delivered", Due: 14850, Collected: 14850},
		app.BackOrder{OrderID: oa.ID, Outcome: "delivered", Due: 38000, Collected: 38000})
	wantCode(t, err, "AMOUNT_CHANGED")
	if d := detailOf(t, err); d["order_id"] != oa.ID || d["detail"].(map[string]any)["due"] != int64(37900) {
		t.Fatalf("named: %+v", d)
	}
	unmoved("amount changed")
	// another store's order
	other := newPSShop(t)
	wantCode(t, try(app.BackOrder{OrderID: other.staffOrder(t, other.cbd(), 0, app.StaffLine{ItemID: other.a, Qty: 1}).ID,
		Outcome: "delivered"}), "NOT_FOUND")
	unmoved("another store")

	// C delivered by Jun himself on the phone; the desk's confirmation
	// passes over it and A is reported failed
	_, err = a.RiderDeliver(ctx, oc.Delivery.ID, p.rider1, 14850)
	noErr(t, err)
	res, err := a.RiderBack(ctx, p.branchID, p.rider1, uniq("k"), app.RiderBackInput{Orders: []app.BackOrder{
		{OrderID: oa.ID, Outcome: "failed", Code: "unreachable", Reason: "联系不上顾客"},
		{OrderID: oc.ID, Outcome: "delivered", Due: 0, Collected: 14850},
	}}, p.staff)
	noErr(t, err)
	if res.Owed != 14850 || res.Pending != 1 {
		t.Fatalf("Jun holds %d in %d, hand-worked C's 148.50 once", res.Owed, res.Pending)
	}
	got, err := a.GetOrder(ctx, oa.ID)
	noErr(t, err)
	if got.FulfillmentStatus != "delivery_failed" || cashOf(t, p.branchID, oa.ID) != nil {
		t.Fatalf("A: %s", got.FulfillmentStatus)
	}
	if d := auditOf(t, oa.ID, "delivery.failed"); d["rider_id"] != float64(p.rider1) || d["reason"] != "联系不上顾客" {
		t.Fatalf("audit: %+v", d)
	}
	checked(t, "failed at the desk", oa.ID)
	checked(t, "delivered on the phone", oc.ID)
	// B: still on the road, and paid
	if _, _, right := boardCash(t, p.branchID, p.rider1); right != 0 {
		t.Fatalf("on the road: %d, B is paid", right)
	}
	got, err = a.GetOrder(ctx, ob.ID)
	noErr(t, err)
	if got.FulfillmentStatus != "out_for_delivery" {
		t.Fatalf("B: %s", got.FulfillmentStatus)
	}
	// the failed one waits again; what is due shows under "waiting"
	if _, mid, _ := boardCash(t, p.branchID, p.rider1); mid != 37900 {
		t.Fatalf("waiting: %d, hand-worked A's 379.00", mid)
	}
}

// B-S59 (PRICING_CHECK S23's F, delivered): an order the old code took all
// 196.62 from the balance for although the tea's 161.34 was paid online in
// advance. Delivered by the rider, or confirmed by the desk for the rider,
// the 161.34 too much goes back the same way, and nothing is taken at the
// door. The store as in S16 (tax 12% on top, service 5%, packaging 10.00,
// delivery 69.00): tea delivered 161.34, with a water 196.62.
//
//	the customer holds stored value 1,000.00 + 200.00 = 1,200.00
//	H1 the balance pays 196.62: bonus ⌊19662 × 20000 ÷ 120000⌋ = 32.77,
//	  principal 163.85; left 836.15 + 167.23
//	   the rider delivers: back 161.34 by what the order used, principal
//	  ⌊16134 × 16385 ÷ 19662⌋ = 134.45, bonus 26.89; the order keeps
//	  29.40 + 5.88 = 35.28 and online 161.34; left 970.60 + 194.12
//	H2 the same: bonus ⌊19662 × 19412 ÷ 116472⌋ = 32.77, principal 163.85;
//	  left 806.75 + 161.35; the desk confirms it for the rider: back
//	  134.45 + 26.89 again; left 941.20 + 188.24
//
// The books: stored sales 35.28 × 2 = 70.56; the customer holds 1,129.44 =
// 1,200.00 − 70.56.
func TestBalanceSampleBS59_DeskDeliversForRider(t *testing.T) {
	s := newStoredStore(t)
	ctx, a := context.Background(), testApp
	cust, phone := customer(t)
	s.topupByCode(t, cust, s.big)
	gcash := payPH(t, s.store)
	holds := func(step string, principal, bonus int64) {
		t.Helper()
		if b := storedAt(t, cust, s.branchID); b.Principal != principal || b.Bonus != bonus || b.Credit != 0 {
			t.Fatalf("%s: the customer holds %+v, hand-worked principal %d bonus %d", step, b, principal, bonus)
		}
	}
	oldCode := func(left int64) *app.Order {
		t.Helper()
		in := app.StaffOrderInput{Member: app.MemberInput{Phone: phone, Source: "wechat", AddressLine: "1 Main St"},
			ServiceType: "delivery", Accept: true, ZoneID: &s.zoneID,
			Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}, {ItemID: s.water, Qty: 1}}}
		out, err := a.PlaceStaffOrder(ctx, s.branchID, s.staff, uniq("k"), in)
		noErr(t, err)
		o := out.Order
		sp, err := a.RequestCreditCode(ctx, o.ID, "", "spend", s.staff)
		noErr(t, err)
		if sp.Balance != left {
			t.Fatalf("the code shows %d, hand-worked %d", sp.Balance, left)
		}
		o, err = a.SpendCreditByCode(ctx, o.ID, app.CreditVerify{ID: sp.ID, Code: sp.DevCode}, "", s.staff)
		noErr(t, err)
		if o.Totals.Total != 19662 || o.CreditPaid != 19662 || o.StoredPrincipalPaid != 16385 || o.StoredBonusPaid != 3277 {
			t.Fatalf("paid from the balance: %d of %d (%d + %d); hand-worked 196.62 = 163.85 + 32.77", o.CreditPaid,
				o.Totals.Total, o.StoredPrincipalPaid, o.StoredBonusPaid)
		}
		// what the old code left: the tea paid online in advance as well
		tamper(t, `UPDATE orders SET amount_received=16134, pay_type='online', pay_channel_id=$2, pay_method='GCash',
			payment_status='unpaid' WHERE id=$1`, o.ID, gcash)
		o, err = a.GetOrder(ctx, o.ID)
		noErr(t, err)
		if o.Due != 0 {
			t.Fatalf("due at the door %d, hand-worked 0", o.Due)
		}
		o = readyPack(t, o, s.staff)
		o, err = a.AssignRider(ctx, o.ID, s.rider1, s.staff)
		noErr(t, err)
		o, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
		noErr(t, err)
		return o
	}
	delivered := func(step string, o *app.Order) {
		t.Helper()
		if o.FulfillmentStatus != "delivered" || o.PaymentStatus != "paid" || o.Totals.Total != 19662 || o.CreditPaid != 3528 ||
			o.StoredPrincipalPaid != 2940 || o.StoredBonusPaid != 588 || o.AmountReceived == nil || *o.AmountReceived != 16134 ||
			o.PayType != "online" {
			t.Fatalf("%s: %s %s, %d paid %d = %d + %d, received %v by %s; hand-worked 196.62, 35.28 = 29.40 + 5.88, 161.34 online",
				step, o.FulfillmentStatus, o.PaymentStatus, o.Totals.Total, o.CreditPaid, o.StoredPrincipalPaid, o.StoredBonusPaid,
				o.AmountReceived, o.PayType)
		}
		if c := cashOf(t, s.branchID, o.ID); c != nil {
			t.Fatalf("%s: cash at the door %+v", step, c)
		}
		checked(t, step, o.ID)
	}

	// H1: the rider on the phone
	h1 := oldCode(120000)
	holds("H1 spent", 83615, 16723)
	h1, err := a.RiderDeliver(ctx, h1.Delivery.ID, s.rider1, 0)
	noErr(t, err)
	delivered("H1 delivered by the rider", h1)
	holds("H1 given back", 97060, 19412)

	// H2: the desk for the rider back at the store
	h2 := oldCode(116472)
	holds("H2 spent", 80675, 16135)
	res, err := a.RiderBack(ctx, s.branchID, s.rider1, uniq("k"), app.RiderBackInput{Orders: []app.BackOrder{
		{OrderID: h2.ID, Outcome: "delivered", Due: 0}}}, s.staff)
	noErr(t, err)
	if res.Owed != 0 || res.Pending != 0 {
		t.Fatalf("the rider holds %+v, hand-worked nothing", res.RiderCash)
	}
	delivered("H2 confirmed at the desk", res.Orders[0])
	holds("H2 given back", 94120, 18824)

	wantBooks(t, "B-S59", storeBooks(t, s.branchID), map[string]int64{"store_topup": -100000, "store_bonus": -20000,
		"store_stored_sales": 7056})
	walletClean(t)
}
