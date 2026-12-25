package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 配送途中换骑手 (docs/RIDER_SWAP_DESIGN.md §8, rules JJ1–JJ5, samples
// JJ-S1–JJ-S3): the hand-worked figures are in the comments and the
// messages; none is copied from what the program printed.

// jjTrip is JJ-S1's trip, Jun (rider1) out with three orders:
//
//	A 331.00 + 49.00 = 380.00, cash at the door, the customer pays with
//	  ₱500: change 500 − 380 = 120.00
//	B 207.00 + 49.00 = 256.00, paid by GCash when ordered: no change
//	C 199.00 + 49.00 = 248.00, 100.00 of the customer's store balance,
//	  148.00 at the door, nothing said: change to ₱500, 500 − 148 = 352.00
//
// The drawer gave 120.00 + 352.00 = 472.00 of change. Jun delivered A and
// took 380.00: he holds 380.00 + 472.00 = 852.00, of it 120.00 of change to
// hand in. Rommel (rider2) waits at the store.
type jjTrip struct {
	*psShop
	a, b, c *app.Order
	cust    int64
	r0      *app.Reconcile
	meet    app.LatLng
}

func newJJTrip(t *testing.T) *jjTrip {
	t.Helper()
	p := newPSShop(t)
	g := p.gzShop
	ctx, a := context.Background(), mapsOn()
	cashRuleOn(t, 100, "down")
	f := &jjTrip{psShop: p, meet: g.at(0, 1500)}
	f.a = cashOrder(t, g, 50000, app.StaffLine{ItemID: g.item(t, "A", 33100), Qty: 1})
	f.b = g.staffOrder(t, g.cbd(), p.gcash, app.StaffLine{ItemID: p.b, Qty: 1})
	cust, phone := p.withBalance(t)
	f.cust = cust
	at := g.cbd()
	q, err := a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "delivery", Lat: &at[0], Lng: &at[1],
		Items: []app.QuoteLineInput{{ItemID: g.item(t, "C", 19900), Qty: 1}}}, phone)
	noErr(t, err)
	placed, err := a.PlaceOrder(ctx, g.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann",
		AddressLine: "Ayala Tower", UseCredit: true})
	noErr(t, err)
	f.c, err = a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	f.c, err = a.Accept(ctx, f.c.ID, 0, g.staff)
	noErr(t, err)
	if f.a.Totals.Total != 38000 || f.a.Due != 38000 {
		t.Fatalf("A: %d due %d; hand-worked 331 + 49 = 380.00", f.a.Totals.Total, f.a.Due)
	}
	if f.b.Totals.Total != 25600 || f.b.PaymentStatus != "paid" {
		t.Fatalf("B: %d %s; hand-worked 207 + 49 = 256.00 paid", f.b.Totals.Total, f.b.PaymentStatus)
	}
	if f.c.Totals.Total != 24800 || f.c.CreditPaid != 10000 || f.c.Due != 14800 || creditAt(t, cust, g.branchID) != 0 {
		t.Fatalf("C: %d balance %d due %d; hand-worked 199 + 49 = 248.00, 100.00 of balance, 148.00 at the door",
			f.c.Totals.Total, f.c.CreditPaid, f.c.Due)
	}
	f.a, f.b, f.c = g.packed(t, f.a), g.packed(t, f.b), g.packed(t, f.c)
	f.r0 = g.recon(t)
	for _, id := range []int64{g.rider1, g.rider2} {
		_, err := a.SetDuty(ctx, id, true, "")
		noErr(t, err)
	}
	_, err = a.BatchAssign(ctx, g.branchID, uniq("k"), app.DispatchAssign{RiderID: g.rider1,
		Orders: []app.DispatchPick{{ID: f.a.ID}, {ID: f.b.ID}, {ID: f.c.ID}}}, g.staff)
	noErr(t, err)
	for _, o := range []**app.Order{&f.a, &f.b, &f.c} {
		x, err := a.GetOrder(ctx, (*o).ID)
		noErr(t, err)
		*o, err = checkedPickup(a, ctx, x.Delivery.ID, g.rider1)
		noErr(t, err)
		checked(t, "JJ-S1 picked up", (*o).ID)
	}
	if r := g.recon(t); r.Cash.FloatOut != 47200 || r.Cash.Expected != f.r0.Cash.Expected-47200 {
		t.Fatalf("given: out %d expected %d (was %d); hand-worked 120.00 + 352.00 = 472.00 out of the drawer", r.Cash.FloatOut,
			r.Cash.Expected, f.r0.Cash.Expected)
	}
	f.a, err = a.RiderDeliverChecked(ctx, f.a.Delivery.ID, g.rider1, 38000, nil, 38000)
	noErr(t, err)
	checked(t, "JJ-S1 A delivered", f.a.ID)
	if c := g.held(t, g.rider1); c.Owed != 38000 || c.Float != 47200 || c.Held != 85200 || c.FloatBack != 12000 {
		t.Fatalf("Jun %+v; hand-worked 380.00 taken + 472.00 of change = 852.00, 120.00 of it to hand in", c)
	}
	return f
}

// trouble is Jun telling the store his motorbike broke down by the 7-Eleven.
func (f *jjTrip) trouble(t *testing.T) *app.RiderTrouble {
	t.Helper()
	tr, err := mapsOn().ReportTrouble(context.Background(), f.rider1, uniq("k"), app.TroubleInput{Kind: "vehicle", Food: "ok",
		Lat: &f.meet[0], Lng: &f.meet[1], PlaceNote: "7-Eleven Ayala"})
	noErr(t, err)
	if tr.Status != "open" || len(tr.Carried) != 2 {
		t.Fatalf("told: %s, carries %v; B and C", tr.Status, tr.Carried)
	}
	return tr
}

// swapOf is the order's change of rider on the way.
func swapOf(t *testing.T, tr *app.RiderTrouble, orderID int64) app.SwapLine {
	t.Helper()
	for _, s := range tr.Swaps {
		if s.OrderID == orderID {
			return s
		}
	}
	t.Fatalf("order %d has no change of rider", orderID)
	return app.SwapLine{}
}

// take is Rommel typing the bag's digits, and ticking the change when it comes with it.
func (f *jjTrip) take(t *testing.T, s app.SwapLine, float bool) *app.Order {
	t.Helper()
	ctx, a := context.Background(), mapsOn()
	o, err := a.TakeSwap(ctx, s.ID, f.rider2, app.TakeInput{Digits: ticketTail(a, ctx, s.OrderID), FloatTaken: float})
	noErr(t, err)
	return o
}

// JJ-S1 (JJ1–JJ4): B and C are handed over to Rommel on the road, C's
// 352.00 of change with its bag. The drawer does not move: still −472.00.
// Jun holds 380.00 + 120.00 = 500.00, all to hand in; Rommel 352.00, his
// to give change with. Rommel delivers C and takes 148.00: 148.00 + 352.00
// = 500.00. Both hand in 500.00: the day's drawer −472.00 + 1,000.00 =
// +528.00 = 380.00 + 148.00 taken. No order's amount moved; C's 100.00 of
// balance stays spent.
func TestPricingSampleJJS1_FloatWithBag(t *testing.T) {
	f := newJJTrip(t)
	g := f.gzShop
	ctx, a := context.Background(), mapsOn()
	tr := f.trouble(t)
	if q := g.queued(t, f.rider1); q.State != "trouble" || q.Next {
		t.Fatalf("Jun in the queue: %s; hand-worked out of it (Q8)", q.State)
	}
	opts, err := a.SwapOptions(ctx, g.branchID, f.rider1, nil)
	noErr(t, err)
	if len(opts.Orders) != 2 || len(opts.Riders) != 1 || opts.Riders[0].RiderID != f.rider2 || opts.Riders[0].Where != "in" {
		t.Fatalf("options: %d orders, riders %+v; hand-worked B and C, Rommel at the store", len(opts.Orders), opts.Riders)
	}
	// Rommel rides 1,500 m to the meeting point at 20 km/h: 4.5 minutes, 5
	if m := opts.Riders[0].MeetMinutes; m == nil || *m != 5 {
		t.Fatalf("Rommel to the meeting point: %v; hand-worked 1,500 m at 20 km/h = 5 min", m)
	}
	for _, o := range opts.Orders {
		if o.OrderID == f.c.ID && (o.Due != 14800 || o.Change != 35200) {
			t.Fatalf("C on the sheet: due %d change %d; hand-worked 148.00 and 352.00", o.Due, o.Change)
		}
	}
	tr, err = a.ArrangeSwap(ctx, g.branchID, f.rider1, uniq("k"), app.SwapArrange{TroubleID: tr.ID, MeetLat: &f.meet[0],
		MeetLng: &f.meet[1], MeetNote: "7-Eleven 门口", Tell: true, Orders: []app.SwapPlan{
			{OrderID: f.b.ID, Mode: "meet", RiderID: f.rider2, FloatWith: true},
			{OrderID: f.c.ID, Mode: "meet", RiderID: f.rider2, FloatWith: true}}}, g.staff)
	noErr(t, err)
	if tr.Status != "arranged" || swapOf(t, tr, f.c.ID).Status != "going" || swapOf(t, tr, f.c.ID).Float != 35200 {
		t.Fatalf("arranged: %s %+v; C's 352.00 goes with it", tr.Status, swapOf(t, tr, f.c.ID))
	}
	for _, o := range []*app.Order{f.b, f.c} {
		checked(t, "JJ-S1 arranged", o.ID)
	}
	// arranged, nothing moved yet: the bags are Jun's till Rommel takes them
	if r := g.recon(t); r.Cash.FloatOut != 47200 || r.Cash.FloatIn != 0 || r.Cash.Expected != f.r0.Cash.Expected-47200 {
		t.Fatalf("arranged: out %d in %d expected %d; hand-worked still −472.00", r.Cash.FloatOut, r.Cash.FloatIn, r.Cash.Expected)
	}
	if c := g.held(t, f.rider1); c.Held != 85200 || c.FloatBack != 12000 {
		t.Fatalf("Jun arranged %+v; hand-worked still 852.00, 120.00 to hand in", c)
	}
	var rommel string
	noErr(t, a.DB.QueryRow(ctx, `SELECT display_name FROM users WHERE id=$1`, f.rider2).Scan(&rommel))
	if k, args := orderMessage(t, f.c.ID); (k != "order.rider_swap_ontime" && k != "order.rider_swap") || args["name"] != rommel ||
		args["trouble"] != "vehicle" {
		t.Fatalf("C's customer told %s %v; the vehicle broke down, %s comes", k, args, rommel)
	}
	tos, err := a.RiderTakeovers(ctx, f.rider2)
	noErr(t, err)
	if len(tos) != 2 || tos[0].Tail != "" || tos[0].NoHead == "" {
		t.Fatalf("Rommel's phone: %+v; two bags, their numbers without the last 3 digits", tos)
	}

	f.take(t, swapOf(t, tr, f.b.ID), false)
	// C's change comes with it: he ticks that he took it
	_, err = a.TakeSwap(ctx, swapOf(t, tr, f.c.ID).ID, f.rider2, app.TakeInput{Digits: ticketTail(a, ctx, f.c.ID)})
	wantCode(t, err, "FLOAT_CONFIRM")
	c := f.take(t, swapOf(t, tr, f.c.ID), true)
	if c.Delivery.RiderID != f.rider2 || c.Delivery.Status != "picked_up" || c.Delivery.Change != 35200 {
		t.Fatalf("C taken over: %+v; Rommel's, with 352.00 of change", c.Delivery)
	}
	if c.Totals.Total != 24800 || c.CreditPaid != 10000 || c.Due != 14800 || c.PaymentStatus == "paid" {
		t.Fatalf("C after: %d balance %d due %d %s; hand-worked unchanged 248.00, 100.00, 148.00 (JJ1)", c.Totals.Total,
			c.CreditPaid, c.Due, c.PaymentStatus)
	}
	for _, o := range []*app.Order{f.b, f.c} {
		checked(t, "JJ-S1 taken over", o.ID)
	}
	if d := auditOf(t, f.c.ID, "cash.float_moved"); fmt.Sprint(d["amount"]) != "35200" || fmt.Sprint(d["from_rider_id"]) != fmt.Sprint(f.rider1) {
		t.Fatalf("C's change moved: %v", d)
	}
	if r := g.recon(t); r.Cash.FloatOut != 47200 || r.Cash.FloatIn != 0 || r.Cash.Expected != f.r0.Cash.Expected-47200 {
		t.Fatalf("taken over: out %d in %d expected %d; hand-worked the drawer does not move (JJ3)", r.Cash.FloatOut, r.Cash.FloatIn,
			r.Cash.Expected)
	}
	if c := g.held(t, f.rider1); c.Owed != 38000 || c.Float != 12000 || c.Held != 50000 || c.FloatBack != 12000 {
		t.Fatalf("Jun after %+v; hand-worked 380.00 + 120.00 = 500.00, all to hand in", c)
	}
	if c := g.held(t, f.rider2); c.Owed != 0 || c.Float != 35200 || c.Held != 35200 || c.FloatBack != 0 {
		t.Fatalf("Rommel after %+v; hand-worked C's 352.00, his to give change with", c)
	}
	me, err := a.RiderOwnTrouble(ctx, f.rider1)
	noErr(t, err)
	if me == nil || me.Status != "done" || len(me.Carried) != 0 || swapOf(t, me, f.c.ID).Status != "done" {
		t.Fatalf("Jun's phone: %+v; handed over, out of the queue till fixed", me)
	}
	var handed, from int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE outcome = 'handed'), count(*) FILTER (WHERE from_swap_id IS NOT NULL)
		FROM rider_trip_orders WHERE order_id = ANY($1)`, []int64{f.b.ID, f.c.ID}).Scan(&handed, &from))
	if handed != 2 || from != 2 {
		t.Fatalf("trips: %d handed, %d taken over; hand-worked 2 and 2", handed, from)
	}
	// the work summary: Jun handed 2 over, Rommel took 2 over (Q12)
	today := time.Now().In(time.FixedZone("", 8*3600)).Format("2006-01-02")
	rep, err := a.RiderReport(ctx, g.branchID, today, today, "")
	noErr(t, err)
	for _, l := range rep.Riders {
		if l.ID == f.rider1 && (l.HandedOut != 2 || l.TookOver != 0) || l.ID == f.rider2 && (l.HandedOut != 0 || l.TookOver != 2) {
			t.Fatalf("work summary %s: handed out %d, took over %d; hand-worked Jun 2/0, Rommel 0/2", l.Username, l.HandedOut, l.TookOver)
		}
	}

	// Rommel delivers B (nothing to take) and C, 148.00 in his name (JJ2)
	_, err = a.RiderDeliverChecked(ctx, c.Delivery.ID, f.rider2, 14800, nil, 14800)
	noErr(t, err)
	b, err := a.GetOrder(ctx, f.b.ID)
	noErr(t, err)
	_, err = a.RiderDeliverChecked(ctx, b.Delivery.ID, f.rider2, 0, nil, 0)
	noErr(t, err)
	for _, o := range []*app.Order{f.b, f.c} {
		checked(t, "JJ-S1 delivered", o.ID)
	}
	var who int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT rider_id FROM cash_collections WHERE order_id=$1`, f.c.ID).Scan(&who))
	if who != f.rider2 {
		t.Fatalf("C's cash in %d's name; hand-worked Rommel's", who)
	}
	if c := g.held(t, f.rider2); c.Owed != 14800 || c.Float != 35200 || c.Held != 50000 || c.FloatBack != 35200 {
		t.Fatalf("Rommel delivered %+v; hand-worked 148.00 + 352.00 = 500.00, all to hand in", c)
	}
	for _, id := range []int64{f.rider1, f.rider2} {
		_, err := a.HandIn(ctx, g.branchID, id, uniq("k"), app.HandInInput{Returned: 50000}, g.staff)
		noErr(t, err)
	}
	r := g.recon(t)
	if r.Cash.FloatOut != 47200 || r.Cash.FloatIn != 47200 || r.Cash.Expected != f.r0.Cash.Expected+52800 ||
		r.Cash.RiderReturned-f.r0.Cash.RiderReturned != 52800 {
		t.Fatalf("the day: out %d in %d expected %d (was %d) riders %d; hand-worked −472.00 + 1,000.00 = +528.00 = 380.00 + 148.00",
			r.Cash.FloatOut, r.Cash.FloatIn, r.Cash.Expected, f.r0.Cash.Expected, r.Cash.RiderReturned-f.r0.Cash.RiderReturned)
	}
	// B's 256.00 came by GCash when it was ordered, before the day's first look
	if r.Total-f.r0.Total != 62800 {
		t.Fatalf("takings +%d; hand-worked A 380.00 + C 148.00 cash + 100.00 balance = 628.00", r.Total-f.r0.Total)
	}
	if creditAt(t, f.cust, g.branchID) != 0 {
		t.Fatal("C's balance moved")
	}
	// fixed: back in the queue, last
	_, err = a.TroubleFixed(ctx, f.rider1, uniq("k"))
	noErr(t, err)
	if q := g.queued(t, f.rider1); q.State == "trouble" || q.Trouble != nil {
		t.Fatalf("Jun fixed: %s", q.State)
	}
	walletClean(t)
}

// JJ-S2 (JJ3): C's change does not go with its bag. Rommel sets off from
// the store with C's own 352.00: the drawer −472.00 − 352.00 = −824.00.
// Jun no longer carries C: its 352.00 is his to hand in, 380.00 + 120.00 +
// 352.00 = 852.00. Rommel takes 148.00: 500.00. Handed in 852.00 + 500.00 =
// 1,352.00: the day's drawer −824.00 + 1,352.00 = +528.00, as JJ-S1.
func TestPricingSampleJJS2_FloatStays(t *testing.T) {
	f := newJJTrip(t)
	g := f.gzShop
	ctx, a := context.Background(), mapsOn()
	tr := f.trouble(t)
	tr, err := a.ArrangeSwap(ctx, g.branchID, f.rider1, uniq("k"), app.SwapArrange{TroubleID: tr.ID, MeetLat: &f.meet[0],
		MeetLng: &f.meet[1], Orders: []app.SwapPlan{
			{OrderID: f.b.ID, Mode: "meet", RiderID: f.rider2},
			{OrderID: f.c.ID, Mode: "meet", RiderID: f.rider2}}}, g.staff)
	noErr(t, err)
	if s := swapOf(t, tr, f.c.ID); !s.FromStore || s.FloatWith || s.ToldCustomer {
		t.Fatalf("C: %+v; from the store, its change not with it, the customer not told", s)
	}
	if r := g.recon(t); r.Cash.FloatOut != 82400 || r.Cash.Expected != f.r0.Cash.Expected-82400 {
		t.Fatalf("Rommel set off: out %d expected %d; hand-worked 472.00 + 352.00 = 824.00 out", r.Cash.FloatOut, r.Cash.Expected)
	}
	// on his way: C's 352.00 is his to give change with, not to hand in
	if c := g.held(t, f.rider2); c.Float != 35200 || c.FloatBack != 0 || c.Held != 35200 {
		t.Fatalf("Rommel on the way %+v; hand-worked 352.00 to give change with", c)
	}
	f.take(t, swapOf(t, tr, f.b.ID), false)
	c := f.take(t, swapOf(t, tr, f.c.ID), false)
	for _, o := range []*app.Order{f.b, c} {
		checked(t, "JJ-S2 taken over", o.ID)
	}
	if c.Delivery.Change != 35200 {
		t.Fatalf("C's change on Rommel's phone: %d; hand-worked his own 352.00", c.Delivery.Change)
	}
	if h := g.held(t, f.rider1); h.Owed != 38000 || h.Float != 47200 || h.FloatBack != 47200 || h.Held != 85200 {
		t.Fatalf("Jun after %+v; hand-worked 380.00 + 120.00 + 352.00 = 852.00, all to hand in", h)
	}
	_, err = a.RiderDeliverChecked(ctx, c.Delivery.ID, f.rider2, 14800, nil, 14800)
	noErr(t, err)
	checked(t, "JJ-S2 C delivered", f.c.ID)
	if h := g.held(t, f.rider2); h.Owed != 14800 || h.Float != 35200 || h.Held != 50000 || h.FloatBack != 35200 {
		t.Fatalf("Rommel delivered %+v; hand-worked 148.00 + 352.00 = 500.00", h)
	}
	_, err = a.HandIn(ctx, g.branchID, f.rider1, uniq("k"), app.HandInInput{Returned: 85200}, g.staff)
	noErr(t, err)
	_, err = a.HandIn(ctx, g.branchID, f.rider2, uniq("k"), app.HandInInput{Returned: 50000}, g.staff)
	noErr(t, err)
	r := g.recon(t)
	if r.Cash.FloatOut != 82400 || r.Cash.FloatIn != 82400 || r.Cash.Expected != f.r0.Cash.Expected+52800 {
		t.Fatalf("the day: out %d in %d expected %d (was %d); hand-worked −824.00 + 1,352.00 = +528.00", r.Cash.FloatOut,
			r.Cash.FloatIn, r.Cash.Expected, f.r0.Cash.Expected)
	}
	if creditAt(t, f.cust, g.branchID) != 0 {
		t.Fatal("C's balance moved")
	}
	walletClean(t)
}

// JJ-S3 (JJ5): C is brought back to the store by Jun, the failed delivery
// there is (the store's fault, SB1): its 352.00 of change is Jun's to hand
// in, 380.00 + 120.00 + 352.00 = 852.00. Sent again with Rommel (SB2): its
// change anew, −352.00; he takes 148.00 and hands in 500.00. The day's
// drawer −472.00 + 852.00 − 352.00 + 500.00 = +528.00; C still 248.00, no
// second delivery fee.
func TestPricingSampleJJS3_BroughtBack(t *testing.T) {
	f := newJJTrip(t)
	g := f.gzShop
	ctx, a := context.Background(), mapsOn()
	tr := f.trouble(t)
	tr, err := a.ArrangeSwap(ctx, g.branchID, f.rider1, uniq("k"), app.SwapArrange{TroubleID: tr.ID, MeetLat: &f.meet[0],
		MeetLng: &f.meet[1], Orders: []app.SwapPlan{
			{OrderID: f.b.ID, Mode: "meet", RiderID: f.rider2},
			{OrderID: f.c.ID, Mode: "back"}}}, g.staff)
	noErr(t, err)
	c, err := a.GetOrder(ctx, f.c.ID)
	noErr(t, err)
	if c.FulfillmentStatus != "delivery_failed" || c.Delivery.FailCode != "vehicle" || c.FailFault != "store" ||
		c.Totals.Total != 24800 || c.Due != 14800 || c.CreditPaid != 10000 {
		t.Fatalf("C brought back: %s %s %s %d due %d; hand-worked failed for the vehicle, the store's, 248.00 and 148.00",
			c.FulfillmentStatus, c.Delivery.FailCode, c.FailFault, c.Totals.Total, c.Due)
	}
	checked(t, "JJ-S3 C brought back", c.ID)
	if s := swapOf(t, tr, f.c.ID); s.Mode != "back" || s.Status != "done" {
		t.Fatalf("C's record: %+v", s)
	}
	if h := g.held(t, f.rider1); h.Owed != 38000 || h.Float != 47200 || h.FloatBack != 47200 || h.Held != 85200 {
		t.Fatalf("Jun %+v; hand-worked 380.00 + 120.00 + 352.00 = 852.00 to hand in", h)
	}
	f.take(t, swapOf(t, tr, f.b.ID), false)
	checked(t, "JJ-S3 B taken over", f.b.ID)
	_, err = a.HandIn(ctx, g.branchID, f.rider1, uniq("k"), app.HandInInput{Returned: 85200}, g.staff)
	noErr(t, err)
	if r := g.recon(t); r.Cash.Expected != f.r0.Cash.Expected-47200+85200 {
		t.Fatalf("Jun handed in: expected %d (was %d); hand-worked −472.00 + 852.00 = +380.00", r.Cash.Expected, f.r0.Cash.Expected)
	}
	c, err = a.Redeliver(ctx, c.ID, f.rider2, g.staff)
	noErr(t, err)
	checked(t, "JJ-S3 C again", c.ID)
	if c.Totals.Total != 24800 || c.Totals.DeliveryFee != 4900 || c.Delivery.Change != 35200 {
		t.Fatalf("C again: %d fee %d change %d; hand-worked 248.00, one fee of 49.00, its change anew 352.00", c.Totals.Total,
			c.Totals.DeliveryFee, c.Delivery.Change)
	}
	c, err = checkedPickup(a, ctx, c.Delivery.ID, f.rider2)
	noErr(t, err)
	_, err = a.RiderDeliverChecked(ctx, c.Delivery.ID, f.rider2, 14800, nil, 14800)
	noErr(t, err)
	b, err := a.GetOrder(ctx, f.b.ID)
	noErr(t, err)
	_, err = a.RiderDeliverChecked(ctx, b.Delivery.ID, f.rider2, 0, nil, 0)
	noErr(t, err)
	for _, o := range []*app.Order{f.b, f.c} {
		checked(t, "JJ-S3 delivered", o.ID)
	}
	_, err = a.HandIn(ctx, g.branchID, f.rider2, uniq("k"), app.HandInInput{Returned: 50000}, g.staff)
	noErr(t, err)
	r := g.recon(t)
	if r.Cash.FloatOut != 82400 || r.Cash.FloatIn != 82400 || r.Cash.Expected != f.r0.Cash.Expected+52800 {
		t.Fatalf("the day: out %d in %d expected %d (was %d); hand-worked −472.00 + 852.00 − 352.00 + 500.00 = +528.00",
			r.Cash.FloatOut, r.Cash.FloatIn, r.Cash.Expected, f.r0.Cash.Expected)
	}
	if creditAt(t, f.cust, g.branchID) != 0 {
		t.Fatal("C's balance moved")
	}
	walletClean(t)
}

// The edges (§4.1–§4.5, §4.10): not on the road, no position, told twice,
// who may come, a bag already on its way, the ticket's digits, called off,
// missed, fixed before anyone came, the orders not collected yet, the store
// taking a bag over for the rider.
func TestRiderSwapEdges(t *testing.T) {
	f := newJJTrip(t)
	g := f.gzShop
	ctx, a := context.Background(), mapsOn()
	_, err := a.DB.Exec(ctx, `UPDATE branches SET handoff_check = true WHERE id = $1`, g.branchID)
	noErr(t, err)

	// Rommel carries nothing: nothing to hand over
	_, err = a.ReportTrouble(ctx, f.rider2, uniq("k"), app.TroubleInput{Kind: "vehicle", PlaceNote: "x"})
	wantCode(t, err, "NOT_ON_THE_ROAD")
	// no position and no words
	_, err = a.ReportTrouble(ctx, f.rider1, uniq("k"), app.TroubleInput{Kind: "vehicle"})
	wantCode(t, err, "VALIDATION")
	_, err = a.ReportTrouble(ctx, f.rider1, uniq("k"), app.TroubleInput{Kind: "other", PlaceNote: "x"})
	wantCode(t, err, "VALIDATION")
	// D, given to Jun and not collected yet
	d := g.packed(t, cashOrder(t, g, 0, app.StaffLine{ItemID: g.set, Qty: 1}))
	_, err = a.BatchAssign(ctx, g.branchID, uniq("k"), app.DispatchAssign{RiderID: f.rider1, Orders: []app.DispatchPick{{ID: d.ID}}}, g.staff)
	noErr(t, err)

	tr, err := a.StaffTrouble(ctx, g.branchID, f.rider1, uniq("k"), app.TroubleInput{Kind: "accident", Food: "unknown",
		Lat: &f.meet[0], Lng: &f.meet[1]}, g.staff)
	noErr(t, err)
	if !tr.ByStaff || tr.Kind != "accident" {
		t.Fatalf("told by the store: %+v", tr)
	}
	again, err := a.ReportTrouble(ctx, f.rider1, uniq("k"), app.TroubleInput{Kind: "vehicle", PlaceNote: "x"})
	noErr(t, err)
	if again.ID != tr.ID {
		t.Fatalf("told twice: %d and %d; the same breakdown", tr.ID, again.ID)
	}
	if d := auditOf(t, f.c.ID, "rider.trouble"); d["kind"] != "accident" {
		t.Fatalf("C's log: %v", d)
	}
	opts, err := a.SwapOptions(ctx, g.branchID, f.rider1, nil)
	noErr(t, err)
	if len(opts.Waiting) != 1 || opts.Waiting[0].OrderID != d.ID {
		t.Fatalf("not collected: %+v; hand-worked D", opts.Waiting)
	}
	plan := func(mode string, rider int64, ids ...int64) app.SwapArrange {
		in := app.SwapArrange{TroubleID: tr.ID, MeetLat: &f.meet[0], MeetLng: &f.meet[1]}
		for _, id := range ids {
			in.Orders = append(in.Orders, app.SwapPlan{OrderID: id, Mode: mode, RiderID: rider})
		}
		return in
	}
	_, err = a.ArrangeSwap(ctx, g.branchID, f.rider1, uniq("k"), plan("meet", f.rider1, f.c.ID), g.staff)
	wantCode(t, err, "VALIDATION")
	_, err = a.ArrangeSwap(ctx, g.branchID, f.rider1, uniq("k"), plan("meet", f.rider2, f.a.ID), g.staff)
	wantCode(t, err, "NOT_ON_THE_ROAD")
	// Rommel off duty: he cannot come
	_, err = a.SetDuty(ctx, f.rider2, false, "")
	noErr(t, err)
	_, err = a.ArrangeSwap(ctx, g.branchID, f.rider1, uniq("k"), plan("meet", f.rider2, f.c.ID), g.staff)
	wantCode(t, err, "RIDER_OFF")
	_, err = a.SetDuty(ctx, f.rider2, true, "")
	noErr(t, err)
	in := plan("meet", f.rider2, f.b.ID, f.c.ID)
	in.Waiting = []app.SwapWaitPlan{{OrderID: d.ID, RiderID: f.rider2}}
	key := uniq("k")
	tr, err = a.ArrangeSwap(ctx, g.branchID, f.rider1, key, in, g.staff)
	noErr(t, err)
	// pressed again: nothing more
	_, err = a.ArrangeSwap(ctx, g.branchID, f.rider1, key, in, g.staff)
	noErr(t, err)
	d, err = a.GetOrder(ctx, d.ID)
	noErr(t, err)
	if d.Delivery.RiderID != f.rider2 || d.Delivery.Status != "assigned" {
		t.Fatalf("D: %+v; given to Rommel", d.Delivery)
	}
	checked(t, "edges D to Rommel", d.ID)
	_, err = a.ArrangeSwap(ctx, g.branchID, f.rider1, uniq("k"), plan("meet", f.rider2, f.c.ID), g.staff)
	wantCode(t, err, "SWAP_OPEN")
	sb, sc := swapOf(t, tr, f.b.ID), swapOf(t, tr, f.c.ID)
	// only Rommel takes it, with the right digits
	_, err = a.TakeSwap(ctx, sc.ID, f.rider1, app.TakeInput{Digits: ticketTail(a, ctx, f.c.ID)})
	wantCode(t, err, "NOT_ASSIGNED")
	_, err = a.TakeSwap(ctx, sc.ID, f.rider2, app.TakeInput{})
	wantCode(t, err, "CHECK_REQUIRED")
	_, err = a.TakeSwap(ctx, sc.ID, f.rider2, app.TakeInput{Digits: notTail(f.c)})
	wantCode(t, err, "CHECK_WRONG")
	var ae *app.Error
	if !errors.As(err, &ae) {
		t.Fatalf("wrong: %v", err)
	}
	if res, _ := ae.Details.(*app.HandoffCheckResult); res == nil || res.Fails != 1 || res.WaitUntil != nil {
		t.Fatalf("wrong once: %+v", ae.Details)
	}
	// B called off: it stays with Jun, Rommel is told
	tr, err = a.CancelSwap(ctx, sb.ID, uniq("k"), g.staff)
	noErr(t, err)
	if swapOf(t, tr, f.b.ID).Status != "cancelled" || tr.Status != "arranged" {
		t.Fatalf("B called off: %s, %s", swapOf(t, tr, f.b.ID).Status, tr.Status)
	}
	// C's bag missed: the store sees the breakdown again
	err = a.MissedSwap(ctx, sc.ID, f.rider2, "bag")
	noErr(t, err)
	tr, err = a.RiderOwnTrouble(ctx, f.rider1)
	noErr(t, err)
	if tr.Status != "open" || len(tr.Carried) != 2 {
		t.Fatalf("missed: %s carries %v; open again, B and C", tr.Status, tr.Carried)
	}
	for _, o := range []*app.Order{f.b, f.c} {
		x, err := a.GetOrder(ctx, o.ID)
		noErr(t, err)
		if x.Delivery.RiderID != f.rider1 {
			t.Fatalf("%s is %d's; still Jun's", x.PublicNo, x.Delivery.RiderID)
		}
		checked(t, "edges called off", o.ID)
	}
	// the store takes B over for Rommel, who reads the digits on the phone
	tr, err = a.ArrangeSwap(ctx, g.branchID, f.rider1, uniq("k"), plan("meet", f.rider2, f.b.ID), g.staff)
	noErr(t, err)
	b, err := a.StaffTakeSwap(ctx, swapOf(t, tr, f.b.ID).ID, app.TakeInput{Digits: ticketTail(a, ctx, f.b.ID)}, g.staff)
	noErr(t, err)
	if b.Delivery.RiderID != f.rider2 {
		t.Fatalf("B taken over by the store: %+v", b.Delivery)
	}
	checked(t, "edges B by the store", b.ID)
	// C again: fixed before Rommel came, Jun goes on with it
	tr, err = a.ArrangeSwap(ctx, g.branchID, f.rider1, uniq("k"), plan("meet", f.rider2, f.c.ID), g.staff)
	noErr(t, err)
	tr, err = a.TroubleFixed(ctx, f.rider1, uniq("k"))
	noErr(t, err)
	if tr.Status != "fixed" || swapOf(t, tr, f.c.ID).Status != "cancelled" {
		t.Fatalf("fixed: %s, C %s", tr.Status, swapOf(t, tr, f.c.ID).Status)
	}
	c, err := a.GetOrder(ctx, f.c.ID)
	noErr(t, err)
	if c.Delivery.RiderID != f.rider1 || c.Trouble != nil {
		t.Fatalf("C after fixed: %+v %+v", c.Delivery, c.Trouble)
	}
	checked(t, "edges fixed", c.ID)
	if q := g.queued(t, f.rider1); q.State == "trouble" {
		t.Fatal("Jun fixed, still out of the queue")
	}
	// none of it took money or moved change: only A's 380.00 came in, C's
	// 352.00 is still out with Jun (D's change went back when it was given
	// to Rommel before it was collected, as any reassignment, PS9). Rommel
	// set off from the store for C with C's own 352.00 (JJ3); called off,
	// it is his to hand back: 352.00 + 352.00 = 704.00 out for C
	var cOut, cJun int64
	var moved int
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(sum(amount) FILTER (WHERE status = 'out'), 0),
		COALESCE(sum(amount) FILTER (WHERE status = 'out' AND rider_id = $2), 0), count(*) FILTER (WHERE moved_from IS NOT NULL OR status <> 'out')
		FROM rider_floats WHERE order_id = ANY($1)`, []int64{f.b.ID, f.c.ID}, f.rider1).Scan(&cOut, &cJun, &moved))
	if cOut != 70400 || cJun != 35200 || moved != 0 {
		t.Fatalf("B and C's change: out %d, Jun's %d, moved or back %d; hand-worked 704.00, C's 352.00 untouched with Jun", cOut, cJun,
			moved)
	}
	if h := g.held(t, f.rider2); h.FloatBack != 35200 {
		t.Fatalf("Rommel %+v; hand-worked C's 352.00 to hand back", h)
	}
	if r := g.recon(t); r.Total != f.r0.Total+38000 {
		t.Fatalf("the day: takings +%d; hand-worked A's 380.00", r.Total-f.r0.Total)
	}
	walletClean(t)
}

// Whoever comes for one bag changes the breakdown that every order still with
// the rider shows: the store hears that as a change of no one order, so that
// a desk that reads only the orders named (docs/PERFORMANCE_DESIGN.md P14)
// reads them all.
func TestSwapTellsTheWholeStore(t *testing.T) {
	f := newJJTrip(t)
	g := f.gzShop
	ctx, a := context.Background(), mapsOn()
	tr, err := a.ReportTrouble(ctx, f.rider1, uniq("k"), app.TroubleInput{Kind: "vehicle", PlaceNote: "x"})
	noErr(t, err)
	conn, err := a.DB.Acquire(ctx)
	noErr(t, err)
	defer conn.Release()
	_, err = conn.Exec(ctx, `LISTEN waimai_events`)
	noErr(t, err)
	defer func() { _, _ = conn.Exec(ctx, `UNLISTEN *`) }()

	_, err = a.ArrangeSwap(ctx, g.branchID, f.rider1, uniq("k"), app.SwapArrange{TroubleID: tr.ID, MeetLat: &f.meet[0], MeetLng: &f.meet[1],
		Orders: []app.SwapPlan{{OrderID: f.c.ID, Mode: "meet", RiderID: f.rider2}}}, g.staff)
	noErr(t, err)
	b, err := a.GetOrder(ctx, f.b.ID)
	noErr(t, err)
	if b.Trouble == nil || b.Trouble.Status != "arranged" {
		t.Fatalf("B, still with Jun: %+v; want the breakdown arranged", b.Trouble)
	}
	wait, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for {
		n, err := conn.Conn().WaitForNotification(wait)
		if err != nil {
			t.Fatalf("no word to the whole store: %v", err)
		}
		var ev app.Event
		noErr(t, json.Unmarshal([]byte(n.Payload), &ev))
		if ev.BranchID == g.branchID && ev.OrderID == 0 {
			return
		}
	}
}
