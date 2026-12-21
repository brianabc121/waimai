package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// A rider back at the store done in one sheet (docs/RIDER_FINISH_DESIGN.md
// §4.2, §4.3, Q4–Q7; rules PS10, PS11, samples PS-S9–PS-S11 in
// docs/PRICING_CHECK.md). The numbers are worked out by hand from those
// samples, not read off the program. Every step is checked.

// finishTrip is PS-S9's trip: Rommel (rider1) carries H (331.00 + 49.00 =
// 380.00 cash, the customer said ₱500: 120.00 of change), J (306.00 + 49.00
// = 355.00 less 100.00 of store balance, 255.00 at the door, ₱300 said:
// 45.00) and K (361.00 + 49.00 = 410.00 paid online: none), all picked up.
type finishTrip struct {
	*psShop
	h, j, k *app.Order
	cust    int64
	// r0 is the store's day before the change left the drawer
	r0 *app.Reconcile
}

func newFinishTrip(t *testing.T) *finishTrip {
	t.Helper()
	p := newPSShop(t)
	g := p.gzShop
	ctx, a := context.Background(), mapsOn()
	f := &finishTrip{psShop: p}
	f.h = cashOrder(t, g, 50000, app.StaffLine{ItemID: g.item(t, "H", 33100), Qty: 1})
	cust, phone := p.withBalance(t)
	f.cust = cust
	at := g.cbd()
	q, err := a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "delivery", Lat: &at[0], Lng: &at[1],
		Items: []app.QuoteLineInput{{ItemID: g.item(t, "J", 30600), Qty: 1}}}, phone)
	noErr(t, err)
	tender := int64(30000)
	placed, err := a.PlaceOrder(ctx, g.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann",
		AddressLine: "Ayala Tower", UseCredit: true, CashTender: &tender})
	noErr(t, err)
	j, err := a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	f.j, err = a.Accept(ctx, j.ID, 0, g.staff)
	noErr(t, err)
	f.k = g.staffOrder(t, g.cbd(), p.gcash, app.StaffLine{ItemID: g.item(t, "K", 36100), Qty: 1})
	if f.h.Due != 38000 || f.j.Due != 25500 || f.j.CreditPaid != 10000 || f.k.PaymentStatus != "paid" || f.k.Totals.Total != 41000 {
		t.Fatalf("H due %d, J due %d balance %d, K %s %d; hand-worked 380.00, 255.00 after 100.00, 410.00 paid", f.h.Due, f.j.Due,
			f.j.CreditPaid, f.k.PaymentStatus, f.k.Totals.Total)
	}
	f.h, f.j, f.k = g.packed(t, f.h), g.packed(t, f.j), g.packed(t, f.k)
	f.r0 = g.recon(t)
	_, err = a.BatchAssign(ctx, g.branchID, uniq("k"), app.DispatchAssign{RiderID: g.rider1, Orders: []app.DispatchPick{
		{ID: f.h.ID}, {ID: f.j.ID}, {ID: f.k.ID}}}, g.staff)
	noErr(t, err)
	for _, o := range []**app.Order{&f.h, &f.j, &f.k} {
		var task int64
		noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM delivery_tasks WHERE order_id=$1 AND status='assigned'`, (*o).ID).Scan(&task))
		*o, err = checkedPickup(a, ctx, task, g.rider1)
		noErr(t, err)
		checked(t, "finish trip out", (*o).ID)
	}
	if r := g.recon(t); r.Cash.FloatOut != 16500 || r.Cash.Expected != f.r0.Cash.Expected-16500 {
		t.Fatalf("out: change %d expected %d (was %d); hand-worked 165.00 out of the drawer", r.Cash.FloatOut, r.Cash.Expected,
			f.r0.Cash.Expected)
	}
	// the desk's right column: what Rommel brings back if all goes as due (PS10)
	b, err := a.Dispatch(ctx, g.branchID)
	noErr(t, err)
	if fin := b.Finish[g.rider1]; fin.Back != 80000 || fin.Before != 0 || fin.Count != 3 {
		t.Fatalf("Rommel's finish %+v; hand-worked 500.00 + 300.00 + 0 = 800.00", fin)
	}
	for id, back := range map[int64]int64{f.h.ID: 50000, f.j.ID: 30000} {
		if c := b.Change[id]; c.Back != back || !c.Given {
			t.Fatalf("order %d brings back %+v; hand-worked %d", id, c, back)
		}
	}
	if _, ok := b.Change[f.k.ID]; ok {
		t.Fatal("K paid: no change")
	}
	return f
}

// all three delivered as due, in cash
func (f *finishTrip) asDue() []app.BackOrder {
	return []app.BackOrder{
		{OrderID: f.h.ID, Outcome: "delivered", Due: 38000, Collected: 38000},
		{OrderID: f.j.ID, Outcome: "delivered", Due: 25500, Collected: 25500},
		{OrderID: f.k.ID, Outcome: "delivered", Due: 0, Collected: 0},
	}
}

// PS-S9 (PS10, PS11): all three delivered and paid; 800.00 counted and
// handed in with the change in one tap: the drawer +635.00 on what it was
// before the change left, the cash takings 380.00 + 255.00.
func TestPricingSamplePSS9_FinishAll(t *testing.T) {
	f := newFinishTrip(t)
	ctx, a := context.Background(), mapsOn()
	key := uniq("k")
	in := app.FinishInput{Orders: f.asDue(), Counted: i64(80000)}
	res, err := a.Finish(ctx, f.branchID, f.rider1, key, in, f.staff)
	noErr(t, err)
	if res.HandIn == nil || res.Diff != nil || res.HandIn.Owed != 80000 || res.HandIn.Count != 2 || res.HandIn.Float != 16500 {
		t.Fatalf("finished %+v diff %v; hand-worked 380.00 + 255.00 taken and 165.00 of change, 800.00", res.HandIn, res.Diff)
	}
	for _, o := range res.Orders {
		if o.FulfillmentStatus != "delivered" || o.PaymentStatus != "paid" {
			t.Fatalf("%s: %s %s", o.PublicNo, o.FulfillmentStatus, o.PaymentStatus)
		}
		checked(t, "PS-S9 finished", o.ID)
	}
	if res.Held != 0 || res.Float != 0 || res.Owed != 0 {
		t.Fatalf("Rommel after %+v; hand-worked nothing", res.RiderCash)
	}
	again, err := a.Finish(ctx, f.branchID, f.rider1, key, in, f.staff)
	noErr(t, err)
	if again.HandIn == nil || *again.HandIn != *res.HandIn {
		t.Fatalf("pressed again: %+v", again.HandIn)
	}
	r := f.recon(t)
	if r.Cash.FloatOut != 16500 || r.Cash.FloatIn != 16500 || r.Cash.RiderReturned-f.r0.Cash.RiderReturned != 63500 ||
		r.Cash.Expected != f.r0.Cash.Expected+63500 {
		t.Fatalf("the day: change out %d in %d riders %d (was %d) expected %d (was %d); hand-worked −165.00 + 800.00 = +635.00",
			r.Cash.FloatOut, r.Cash.FloatIn, r.Cash.RiderReturned, f.r0.Cash.RiderReturned, r.Cash.Expected, f.r0.Cash.Expected)
	}
	if creditAt(t, f.cust, f.branchID) != 0 {
		t.Fatal("J's balance moved")
	}
	walletClean(t)
}

// PS-S10 (PS10, PS11, Q6): J could not be reached; it goes back to the
// middle column with its change handed in: 380.00 + 120.00 + 45.00 = 545.00;
// the drawer +380.00. Sent again, J is given its change anew.
func TestPricingSamplePSS10_FinishOneFailed(t *testing.T) {
	f := newFinishTrip(t)
	ctx, a := context.Background(), mapsOn()
	orders := f.asDue()
	orders[1] = app.BackOrder{OrderID: f.j.ID, Outcome: "failed", Code: "unreachable", Reason: "联系不上"}
	// what he is to hand in, as the sheet says: H 380.00 + 120.00, J only its 45.00 of change, K nothing
	res, err := a.Finish(ctx, f.branchID, f.rider1, uniq("k"), app.FinishInput{Orders: orders, Counted: i64(54500)}, f.staff)
	noErr(t, err)
	if res.HandIn == nil || res.Diff != nil || res.HandIn.Owed != 54500 || res.HandIn.Count != 1 || res.HandIn.Float != 16500 {
		t.Fatalf("handed in %+v diff %v; hand-worked 380.00 + 165.00 = 545.00", res.HandIn, res.Diff)
	}
	if res.Held != 0 {
		t.Fatalf("Rommel after %+v; hand-worked nothing", res.RiderCash)
	}
	j, err := a.GetOrder(ctx, f.j.ID)
	noErr(t, err)
	if j.FulfillmentStatus != "delivery_failed" || j.PaymentStatus == "paid" {
		t.Fatalf("J %s %s; hand-worked back to the middle, not paid", j.FulfillmentStatus, j.PaymentStatus)
	}
	for _, o := range []*app.Order{f.h, j, f.k} {
		checked(t, "PS-S10 finished", o.ID)
	}
	r := f.recon(t)
	if r.Cash.FloatOut != 16500 || r.Cash.FloatIn != 16500 || r.Cash.Expected != f.r0.Cash.Expected+38000 {
		t.Fatalf("the day: change out %d in %d expected %d (was %d); hand-worked −165.00 + 545.00 = +380.00", r.Cash.FloatOut,
			r.Cash.FloatIn, r.Cash.Expected, f.r0.Cash.Expected)
	}
	// sent again with Rommel: its change given anew
	j, err = a.Redeliver(ctx, j.ID, f.rider1, f.staff)
	noErr(t, err)
	checked(t, "PS-S10 J again", j.ID)
	if c := f.held(t, f.rider1); c.Float != 4500 || j.Delivery.Change != 4500 {
		t.Fatalf("J again %+v change %d; hand-worked 45.00", c, j.Delivery.Change)
	}
	if r := f.recon(t); r.Cash.FloatOut != 21000 {
		t.Fatalf("change out %d; hand-worked 165.00 + 45.00", r.Cash.FloatOut)
	}
	if creditAt(t, f.cust, f.branchID) != 0 {
		t.Fatal("J's balance moved")
	}
	walletClean(t)
}

// PS-S11 (PS11, Q5): 780.00 counted of 800.00: the three are confirmed
// delivered all the same, the cash and the change stay in Rommel's name, the
// drawer as it was after the change left; handed in later in full.
func TestPricingSamplePSS11_FinishDiff(t *testing.T) {
	f := newFinishTrip(t)
	ctx, a := context.Background(), mapsOn()
	key := uniq("k")
	in := app.FinishInput{Orders: f.asDue(), Counted: i64(78000)}
	res, err := a.Finish(ctx, f.branchID, f.rider1, key, in, f.staff)
	noErr(t, err)
	if res.HandIn != nil || res.Diff == nil || res.Diff["owed"] != int64(80000) || res.Diff["returned"] != int64(78000) ||
		res.Diff["diff"] != int64(2000) || res.Diff["taken"] != int64(63500) || res.Diff["float"] != int64(16500) {
		t.Fatalf("diff %v hand-in %+v; hand-worked 800.00 owed, 780.00 counted, 20.00 short", res.Diff, res.HandIn)
	}
	for _, o := range res.Orders {
		if o.FulfillmentStatus != "delivered" {
			t.Fatalf("%s %s; hand-worked delivered all the same", o.PublicNo, o.FulfillmentStatus)
		}
		checked(t, "PS-S11 delivered", o.ID)
	}
	if res.Owed != 63500 || res.Pending != 2 || res.Float != 16500 || res.FloatBack != 16500 || res.Held != 80000 {
		t.Fatalf("Rommel %+v; hand-worked 380.00 + 255.00 to hand in order by order, 165.00 of change", res.RiderCash)
	}
	if r := f.recon(t); r.Cash.Expected != f.r0.Cash.Expected-16500 || r.Cash.FloatIn != 0 {
		t.Fatalf("the drawer %d (was %d) change in %d; hand-worked as after the change left, −165.00", r.Cash.Expected,
			f.r0.Cash.Expected, r.Cash.FloatIn)
	}
	again, err := a.Finish(ctx, f.branchID, f.rider1, key, in, f.staff)
	noErr(t, err)
	if again.HandIn != nil || again.Diff == nil {
		t.Fatalf("pressed again: %+v %v", again.HandIn, again.Diff)
	}
	// counted again, in full: nothing left to confirm
	res, err = a.Finish(ctx, f.branchID, f.rider1, uniq("k"), app.FinishInput{Counted: i64(80000)}, f.staff)
	noErr(t, err)
	if res.HandIn == nil || res.HandIn.Owed != 80000 || res.Held != 0 {
		t.Fatalf("handed in %+v, Rommel %+v", res.HandIn, res.RiderCash)
	}
	if r := f.recon(t); r.Cash.Expected != f.r0.Cash.Expected+63500 {
		t.Fatalf("the drawer %d (was %d); hand-worked +635.00", r.Cash.Expected, f.r0.Cash.Expected)
	}
	for _, o := range []*app.Order{f.h, f.j, f.k} {
		checked(t, "PS-S11 end", o.ID)
	}
	walletClean(t)
}

// The finish's edges (PS11, Q7): a due changed meanwhile refuses the whole
// sheet; a desk without the cash page confirms the orders alone; a rider
// holding nothing to hand in is right with nothing counted, over with more.
func TestRiderFinishEdges(t *testing.T) {
	f := newFinishTrip(t)
	ctx, a := context.Background(), mapsOn()
	orders := f.asDue()
	orders[0].Due = 37000
	_, err := a.Finish(ctx, f.branchID, f.rider1, uniq("k"), app.FinishInput{Orders: orders, Counted: i64(79000)}, f.staff)
	wantCode(t, err, "AMOUNT_CHANGED")
	if c := f.held(t, f.rider1); c.Owed != 0 || c.Float != 16500 || c.FloatBack != 0 {
		t.Fatalf("refused, yet %+v", c)
	}
	_, err = a.Finish(ctx, f.branchID, f.rider1, uniq("k"), app.FinishInput{}, f.staff)
	wantCode(t, err, "VALIDATION")
	_, err = a.Finish(ctx, f.branchID, f.rider1, uniq("k"), app.FinishInput{Orders: f.asDue(), Counted: i64(-1)}, f.staff)
	wantCode(t, err, "VALIDATION")
	// Q7: the orders alone; the cash stays with Rommel for who keeps it
	res, err := a.Finish(ctx, f.branchID, f.rider1, uniq("k"), app.FinishInput{Orders: f.asDue()}, f.staff)
	noErr(t, err)
	if res.HandIn != nil || res.Diff != nil || res.Held != 80000 || res.Owed != 63500 || res.FloatBack != 16500 {
		t.Fatalf("orders alone: %+v %v, Rommel %+v; hand-worked 800.00 still with him", res.HandIn, res.Diff, res.RiderCash)
	}
	for _, o := range []*app.Order{f.h, f.j, f.k} {
		checked(t, "edges orders alone", o.ID)
	}
	// Mark holds nothing: nothing counted is right, 1.00 is over
	res, err = a.Finish(ctx, f.branchID, f.rider2, uniq("k"), app.FinishInput{Counted: i64(0)}, f.staff)
	noErr(t, err)
	if res.HandIn != nil || res.Diff != nil {
		t.Fatalf("Mark, nothing: %+v %v", res.HandIn, res.Diff)
	}
	res, err = a.Finish(ctx, f.branchID, f.rider2, uniq("k"), app.FinishInput{Counted: i64(100)}, f.staff)
	noErr(t, err)
	if res.Diff == nil || res.Diff["owed"] != int64(0) || res.Diff["diff"] != int64(-100) {
		t.Fatalf("Mark, 1.00 over: %v", res.Diff)
	}
}
