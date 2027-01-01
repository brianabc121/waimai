package app_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The change the store gives a rider, one order at a time
// (docs/RIDER_FINISH_DESIGN.md §4.1, Q1; docs/CASH_CHANGE_DESIGN.md §5.4;
// rules LQ8–LQ10, PS8, PS9, samples LQ-S6, LQ-S7 and PS-S12 in
// docs/PRICING_CHECK.md). The numbers are worked out by hand from those
// samples, not read off the program. Every step is checked.

// cashOrder is a delivery the desk places at the pin, accepted, to pay at
// the door; tender is what the customer said they pay with (0: nothing).
func cashOrder(t *testing.T, g *gzShop, tender int64, lines ...app.StaffLine) *app.Order {
	t.Helper()
	at := g.cbd()
	phone := fmt.Sprintf("+63918%07d", seq.Add(1)%10000000)
	in := app.StaffOrderInput{Member: app.MemberInput{Phone: phone, Source: "wechat", AddressLine: "1 Ayala Ave", Lat: &at[0],
		Lng: &at[1], PinSource: "staff"}, ServiceType: "delivery", Accept: true, Items: lines}
	if tender > 0 {
		in.CashTender = &tender
	}
	out, err := mapsOn().PlaceStaffOrder(context.Background(), g.branchID, g.staff, uniq("k"), in)
	noErr(t, err)
	return out.Order
}

// packed has the order made and packed, waiting for a rider.
func (g *gzShop) packed(t *testing.T, o *app.Order) *app.Order {
	t.Helper()
	ctx, a := context.Background(), mapsOn()
	var err error
	for _, it := range o.Items {
		o, err = a.SetItemStatus(ctx, o.ID, it.ID, "ready", app.Actor{Type: "system"})
		noErr(t, err)
	}
	o, err = a.Pack(ctx, o.ID, 1, o.ManifestVersion, g.staff)
	noErr(t, err)
	return o
}

// held is what the rider holds of the store's cash.
func (g *gzShop) held(t *testing.T, riderID int64) *app.RiderCash {
	t.Helper()
	c, err := mapsOn().RiderCashHeld(context.Background(), g.branchID, riderID)
	noErr(t, err)
	return c
}

// board is the desk's change of the order; ok false when it has none.
func (g *gzShop) board(t *testing.T, orderID int64) (app.BoardChange, bool) {
	t.Helper()
	b, err := mapsOn().Dispatch(context.Background(), g.branchID)
	noErr(t, err)
	c, ok := b.Change[orderID]
	return c, ok
}

// recon is the store's day today.
func (g *gzShop) recon(t *testing.T) *app.Reconcile {
	t.Helper()
	ctx, a := context.Background(), mapsOn()
	br, err := a.BranchByID(ctx, g.branchID)
	noErr(t, err)
	loc, _ := time.LoadLocation(br.Timezone)
	day := time.Now().In(loc).Format("2006-01-02")
	r, err := a.Reconciliation(ctx, g.branchID, nil, day, day)
	noErr(t, err)
	return r
}

// queued is the rider on the desk.
func (g *gzShop) queued(t *testing.T, riderID int64) app.QueuedRider {
	t.Helper()
	b, err := mapsOn().Dispatch(context.Background(), g.branchID)
	noErr(t, err)
	for _, r := range b.Riders {
		if r.ID == riderID {
			return r
		}
	}
	t.Fatalf("rider %d is not on the desk", riderID)
	return app.QueuedRider{}
}

// changeDay is a day of the store with Rommel's two cash orders: A (LQ-S1,
// 399.00, the customer said ₱1,000: 601.00 of change; taken 10% off on the
// way: 364.00 at the door) and B (201.00 of goods + 49.00 delivery =
// 250.00, the customer said ₱500: 250.00 of change), both delivered by
// rider1.
type changeDay struct {
	*gzShop
	a, b *app.Order
}

func newChangeDay(t *testing.T) *changeDay {
	t.Helper()
	g := newLQShop(t)
	ctx, a := context.Background(), mapsOn()
	d := &changeDay{gzShop: g}
	var err error

	d.a = cashOrder(t, g, 100000, app.StaffLine{ItemID: g.set, Qty: 1})
	b201 := g.item(t, "b201", 20100)
	d.b = cashOrder(t, g, 50000, app.StaffLine{ItemID: b201, Qty: 1})
	if d.a.Totals.Total != 39900 || d.a.Due != 39900 || d.b.Totals.Total != 25000 || d.b.Due != 25000 {
		t.Fatalf("A %d due %d, B %d due %d; hand-worked 380 − 30 + 49 = 399.00 and 201 + 49 = 250.00", d.a.Totals.Total, d.a.Due,
			d.b.Totals.Total, d.b.Due)
	}
	checked(t, "LQ-S6 A placed", d.a.ID)
	checked(t, "LQ-S6 B placed", d.b.ID)
	// the desk: what the customer said less what is to take
	d.a = g.packed(t, d.a)
	if c, ok := g.board(t, d.a.ID); !ok || c.Change != 60100 || c.Given || c.Guess || c.Max != 100000 || c.Back != 100000 {
		t.Fatalf("A on the desk: %+v; hand-worked 1,000.00 − 399.00 = 601.00 of change, 399.00 + 601.00 = 1,000.00 back", c)
	}

	// A given to Rommel: 601.00 out of the drawer, no takings
	d.a = g.readyAndOut(t, d.a)
	if d.a.Delivery.Change != 60100 {
		t.Fatalf("A's change %d; hand-worked 601.00", d.a.Delivery.Change)
	}
	checked(t, "LQ-S6 A on the way", d.a.ID)
	if c, ok := g.board(t, d.a.ID); !ok || c.Change != 60100 || !c.Given || c.Back != 100000 {
		t.Fatalf("A given: %+v", c)
	}
	r := g.recon(t)
	if r.Cash.FloatOut != 60100 || r.Cash.FloatIn != 0 || r.Cash.Expected != -60100 || r.Cash.FloatOwed != 60100 ||
		len(r.Floats) != 1 || r.Floats[0].Out != 60100 || r.Floats[0].Gap != 0 {
		t.Fatalf("A given: out %d in %d expected %d owed %d %+v; hand-worked −601.00 in the drawer",
			r.Cash.FloatOut, r.Cash.FloatIn, r.Cash.Expected, r.Cash.FloatOwed, r.Floats)
	}
	// B given: 250.00 more, 851.00 out
	d.b = g.readyAndOut(t, d.b)
	checked(t, "LQ-S6 B on the way", d.b.ID)
	if c := g.held(t, g.rider1); c.Owed != 0 || c.Float != 85100 || c.FloatBack != 0 || c.Held != 85100 {
		t.Fatalf("Rommel on the way %+v; hand-worked 601.00 + 250.00 = 851.00 of change, none to hand in yet", c)
	}
	if r := g.recon(t); r.Cash.FloatOut != 85100 || r.Cash.Expected != -85100 {
		t.Fatalf("B given: out %d expected %d; hand-worked −851.00", r.Cash.FloatOut, r.Cash.Expected)
	}

	// A: 10% off on the way, 364.00 at the door (the customer gave 1,000.00, 636.00 back); its change stays 601.00
	d.a, err = a.SetOrderAdjust(ctx, d.a.ID, 0, app.Adjust{PercentBP: 9000, Reason: "送晚了"}, g.staff)
	noErr(t, err)
	if c, ok := g.board(t, d.a.ID); !ok || c.Change != 60100 || c.Back != 96500 {
		t.Fatalf("A 10%% off: %+v; hand-worked 601.00 of change, 364.00 + 601.00 = 965.00 back", c)
	}
	d.a, err = a.RiderDeliverChecked(ctx, d.a.Delivery.ID, g.rider1, 36400, nil, 36400)
	noErr(t, err)
	if d.a.Totals.Total != 36400 || d.a.PaymentStatus != "paid" {
		t.Fatalf("A: total %d %s; hand-worked 364.00 paid", d.a.Totals.Total, d.a.PaymentStatus)
	}
	checked(t, "LQ-S6 A delivered", d.a.ID)
	// delivered: A's change to hand in, B's still to give change with
	if c := g.held(t, g.rider1); c.Owed != 36400 || c.Pending != 1 || c.Float != 85100 || c.FloatBack != 60100 || c.Held != 121500 {
		t.Fatalf("after A %+v; hand-worked 364.00 taken, 851.00 of change of which A's 601.00 to hand in, 1,215.00 held", c)
	}
	d.b, err = a.RiderDeliverChecked(ctx, d.b.Delivery.ID, g.rider1, 25000, nil, 25000)
	noErr(t, err)
	checked(t, "LQ-S6 B delivered", d.b.ID)

	// LQ10: what Rommel holds, worked out by the server
	if c := g.held(t, g.rider1); c.Owed != 61400 || c.Pending != 2 || c.Float != 85100 || c.FloatBack != 85100 || c.Held != 146500 ||
		c.Short != 0 {
		t.Fatalf("Rommel holds %+v; hand-worked 364.00 + 250.00 + 601.00 + 250.00 = 1,465.00", c)
	}
	if q := g.queued(t, g.rider1); q.CashHeld != 146500 || q.CashTaken != 61400 || q.Float != 85100 || q.FloatBack != 85100 {
		t.Fatalf("on the desk: held %d taken %d change %d back %d; hand-worked 1,465.00 = 614.00 + 851.00", q.CashHeld, q.CashTaken,
			q.Float, q.FloatBack)
	}
	// the rider's own page: the same
	mine, err := a.RiderMyCash(ctx, g.rider1)
	noErr(t, err)
	if len(mine) != 1 || mine[0].Taken != 61400 || mine[0].Pending != 2 || mine[0].Float != 85100 || mine[0].Held != 146500 ||
		mine[0].Currency != "PHP" {
		t.Fatalf("my cash %+v; hand-worked 614.00 taken in 2, 851.00 of change, 1,465.00", mine)
	}
	return d
}

// LQ-S6 (LQ8–LQ10, PS8): back at the store, 1,465.00 handed in with the
// change in one tap; the drawer +614.00, the takings 614.00.
func TestPricingSampleLQS6_RiderFloat(t *testing.T) {
	d := newChangeDay(t)
	ctx, a := context.Background(), mapsOn()
	// the takings alone: the change comes back with them
	_, err := a.HandIn(ctx, d.branchID, d.rider1, uniq("k"), app.HandInInput{Returned: 61400}, d.staff)
	wantCode(t, err, "HAND_IN_DIFF")
	key := uniq("k")
	h, err := a.HandIn(ctx, d.branchID, d.rider1, key, app.HandInInput{Returned: 146500}, d.staff)
	noErr(t, err)
	if h.Owed != 146500 || h.Returned != 146500 || h.Count != 2 || h.Float != 85100 {
		t.Fatalf("handed in %+v; hand-worked 1,465.00 in 2 collections and 851.00 of change", h)
	}
	again, err := a.HandIn(ctx, d.branchID, d.rider1, key, app.HandInInput{Returned: 146500}, d.staff)
	noErr(t, err)
	if *again != *h {
		t.Fatalf("pressed again: %+v, first %+v", again, h)
	}
	checked(t, "LQ-S6 A handed in", d.a.ID)
	checked(t, "LQ-S6 B handed in", d.b.ID)
	if c := d.held(t, d.rider1); c.Held != 0 || c.Float != 0 || c.FloatBack != 0 || c.Short != 0 {
		t.Fatalf("after: %+v; hand-worked nothing left", c)
	}
	r := d.recon(t)
	if r.Cash.FloatOut != 85100 || r.Cash.FloatIn != 85100 || r.Cash.RiderReturned != 61400 || r.Cash.Expected != 61400 ||
		r.Total != 61400 || r.Cash.FloatOwed != 0 || len(r.Floats) != 0 {
		t.Fatalf("the day: change out %d in %d riders %d expected %d takings %d owed %d; hand-worked −851.00 + 614.00 + 851.00 = 614.00 in the drawer, takings 614.00",
			r.Cash.FloatOut, r.Cash.FloatIn, r.Cash.RiderReturned, r.Cash.Expected, r.Total, r.Cash.FloatOwed)
	}
	// a brand's view shows no drawer, and no change
	br, err := a.Reconciliation(ctx, d.branchID, []int64{0}, r.From, r.To)
	noErr(t, err)
	if br.Cash.FloatOut != 0 || br.Cash.Expected != 0 || len(br.Floats) != 0 {
		t.Fatalf("a brand's view: %+v", br.Cash)
	}
	// the cash page lists the change order by order
	fl, err := a.ListFloats(ctx, d.branchID)
	noErr(t, err)
	if len(fl) != 2 {
		t.Fatalf("the cash page's change %+v", fl)
	}
	for _, f := range fl {
		if (f.OrderID != d.a.ID || f.Amount != 60100) && (f.OrderID != d.b.ID || f.Amount != 25000) || f.Status != "returned" ||
			f.Returned != f.Amount || f.PublicNo == "" {
			t.Fatalf("change %+v; hand-worked A 601.00, B 250.00, both back", f)
		}
	}
}

// LQ-S7 (LQ9): 1,451.00 handed in; nothing in one tap, the takings checked
// order by order, 837.00 of the change back, 14.00 short in Rommel's name
// (A's 601.00 made up first, B's 250.00 short).
func TestPricingSampleLQS7_FloatShort(t *testing.T) {
	d := newChangeDay(t)
	ctx, a := context.Background(), mapsOn()
	_, err := a.HandIn(ctx, d.branchID, d.rider1, uniq("k"), app.HandInInput{Returned: 145100}, d.staff)
	wantCode(t, err, "HAND_IN_DIFF")
	if det := detailOf(t, err); det["owed"] != int64(146500) || det["diff"] != int64(1400) || det["taken"] != int64(61400) ||
		det["float"] != int64(85100) {
		t.Fatalf("details %v; hand-worked owed 1,465.00, 14.00 short", det)
	}
	if c := d.held(t, d.rider1); c.Held != 146500 {
		t.Fatalf("a hand-in refused changed what he holds: %+v", c)
	}
	// the cash page: the two orders' cash in full
	for _, o := range []*app.Order{d.a, d.b} {
		var id, amount int64
		noErr(t, a.DB.QueryRow(ctx, `SELECT id, amount_collected FROM cash_collections WHERE order_id=$1`, o.ID).Scan(&id, &amount))
		_, err := a.Reconcile(ctx, id, amount, "", d.staff)
		noErr(t, err)
		checked(t, "LQ-S7 handed in "+o.PublicNo, o.ID)
	}
	// more than the change is not change
	_, err = a.ReturnFloat(ctx, d.branchID, d.rider1, uniq("k"), 85200, d.staff)
	wantCode(t, err, "FLOAT_OVER")
	// the change: 1,451.00 − 614.00 = 837.00 back
	key := uniq("k")
	fb, err := a.ReturnFloat(ctx, d.branchID, d.rider1, key, 83700, d.staff)
	noErr(t, err)
	if fb.Float != 85100 || fb.Returned != 83700 || fb.Short != 1400 || fb.Count != 2 {
		t.Fatalf("change back %+v; hand-worked 837.00 of 851.00, 14.00 short", fb)
	}
	again, err := a.ReturnFloat(ctx, d.branchID, d.rider1, key, 83700, d.staff)
	noErr(t, err)
	if *again != *fb {
		t.Fatalf("pressed again: %+v", again)
	}
	_, err = a.ReturnFloat(ctx, d.branchID, d.rider1, uniq("k"), 0, d.staff)
	wantCode(t, err, "NOTHING_HELD")
	if c := d.held(t, d.rider1); c.Held != 0 || c.Float != 0 || c.Short != 1400 {
		t.Fatalf("after: %+v; hand-worked nothing in his hands, 14.00 short in his name", c)
	}
	r := d.recon(t)
	if r.Cash.FloatOut != 85100 || r.Cash.FloatIn != 83700 || r.Cash.Expected != 60000 || r.Total != 61400 ||
		r.Cash.FloatOwed != 1400 || len(r.Floats) != 1 || r.Floats[0].Gap != 1400 || r.Floats[0].Out != 0 || r.Floats[0].RiderID != d.rider1 {
		t.Fatalf("the day: change out %d in %d expected %d takings %d owed %d %+v; hand-worked −851.00 + 614.00 + 837.00 = 600.00, takings 614.00, 14.00 out",
			r.Cash.FloatOut, r.Cash.FloatIn, r.Cash.Expected, r.Total, r.Cash.FloatOwed, r.Floats)
	}
	if q := d.queued(t, d.rider1); q.FloatShort != 1400 {
		t.Fatalf("the desk's hint: short %d", q.FloatShort)
	}
	// the cash page: B's change short, A's back
	fl, err := a.ListFloats(ctx, d.branchID)
	noErr(t, err)
	if len(fl) != 2 || fl[0].OrderID != d.b.ID || fl[0].Status != "short" || fl[0].Gap != 1400 || fl[0].Returned != 23600 ||
		fl[1].OrderID != d.a.ID || fl[1].Status != "returned" || fl[1].Returned != 60100 {
		t.Fatalf("the cash page's change %+v; hand-worked A 601.00 back, B 236.00 of 250.00", fl)
	}
	_, err = a.SettleFloat(ctx, fl[0].ID, "waived", " ", d.staff)
	wantCode(t, err, "VALIDATION")
	f, err := a.SettleFloat(ctx, fl[0].ID, "paid", "", d.staff)
	noErr(t, err)
	if f.Settle != "paid" || f.Gap != 0 || f.OrderID != d.b.ID {
		t.Fatalf("settled %+v", f)
	}
	_, err = a.SettleFloat(ctx, fl[0].ID, "waived", "lost", d.staff)
	wantCode(t, err, "INVALID_STATE")
	r = d.recon(t)
	if r.Cash.FloatIn != 85100 || r.Cash.Expected != 61400 || r.Total != 61400 || r.Cash.FloatOwed != 0 {
		t.Fatalf("the gap handed in: change in %d expected %d takings %d owed %d; hand-worked 837.00 + 14.00 back, 614.00 in the drawer",
			r.Cash.FloatIn, r.Cash.Expected, r.Total, r.Cash.FloatOwed)
	}
}

// PS-S12 (PS8, PS9): Rommel is given H (380.00, ₱500 said: 120.00 of
// change), J (355.00 less 100.00 of store balance, 255.00 at the door,
// ₱300 said: 45.00) and K (410.00 paid online: none): 165.00 out of the
// drawer. J taken back before he left: its 45.00 back, −120.00; J given to
// Juan: 45.00 out again, −165.00. The store balance never moves.
func TestPricingSamplePSS12_ChangeTakenBack(t *testing.T) {
	p := newPSShop(t)
	g := p.gzShop
	ctx, a := context.Background(), mapsOn()
	h := cashOrder(t, g, 50000, app.StaffLine{ItemID: g.item(t, "H", 33100), Qty: 1})
	cust, phone := p.withBalance(t)
	at := g.cbd()
	itemJ := g.item(t, "J", 30600)
	q, err := a.CreateQuote(ctx, g.slug, app.QuoteInput{ServiceType: "delivery", Lat: &at[0], Lng: &at[1],
		Items: []app.QuoteLineInput{{ItemID: itemJ, Qty: 1}}}, phone)
	noErr(t, err)
	tender := int64(30000)
	placed, err := a.PlaceOrder(ctx, g.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann",
		AddressLine: "Ayala Tower", UseCredit: true, CashTender: &tender})
	noErr(t, err)
	j, err := a.OrderByToken(ctx, placed.AccessToken)
	noErr(t, err)
	j, err = a.Accept(ctx, j.ID, 0, g.staff)
	noErr(t, err)
	k := g.staffOrder(t, g.cbd(), p.gcash, app.StaffLine{ItemID: g.item(t, "K", 36100), Qty: 1})
	if h.Totals.Total != 38000 || h.Due != 38000 {
		t.Fatalf("H: %d due %d; hand-worked 331 + 49 = 380.00", h.Totals.Total, h.Due)
	}
	if j.Totals.Total != 35500 || j.CreditPaid != 10000 || j.Due != 25500 || creditAt(t, cust, g.branchID) != 0 {
		t.Fatalf("J: %d balance %d due %d; hand-worked 306 + 49 = 355.00, 100.00 of balance, 255.00 at the door", j.Totals.Total,
			j.CreditPaid, j.Due)
	}
	if k.Totals.Total != 41000 || k.PaymentStatus != "paid" {
		t.Fatalf("K: %d %s; hand-worked 361 + 49 = 410.00 paid", k.Totals.Total, k.PaymentStatus)
	}
	h, j, k = g.packed(t, h), g.packed(t, j), g.packed(t, k)
	for _, o := range []*app.Order{h, j, k} {
		checked(t, "PS-S12 packed", o.ID)
	}
	if c, ok := g.board(t, h.ID); !ok || c.Change != 12000 || c.Given || c.Guess || c.Max != 50000 || c.Back != 50000 {
		t.Fatalf("H on the desk %+v; hand-worked 500 − 380 = 120.00, 500.00 back", c)
	}
	if c, ok := g.board(t, j.ID); !ok || c.Change != 4500 || c.Given || c.Max != 30000 || c.Back != 30000 {
		t.Fatalf("J on the desk %+v; hand-worked 300 − 255 = 45.00, 300.00 back", c)
	}
	if c, ok := g.board(t, k.ID); ok {
		t.Fatalf("K paid: no change, %+v", c)
	}
	r0 := g.recon(t)

	// what the desk typed must be about what is to take now, within what the customer pays with
	pick := func(o *app.Order, change, due *int64) app.DispatchPick {
		return app.DispatchPick{ID: o.ID, Change: change, Due: due}
	}
	give := func(picks ...app.DispatchPick) error {
		_, err := a.BatchAssign(ctx, g.branchID, uniq("k"), app.DispatchAssign{RiderID: g.rider1, Orders: picks}, g.staff)
		return err
	}
	err = give(pick(h, i64(12000), i64(37000)), pick(j, nil, nil), pick(k, nil, nil))
	wantCode(t, err, "AMOUNT_CHANGED")
	err = give(pick(h, i64(50100), i64(38000)), pick(j, nil, nil), pick(k, nil, nil))
	wantCode(t, err, "CHANGE_OVER")
	if det := detailOf(t, err); det["order_id"] != h.ID || det["detail"].(map[string]any)["max"] != int64(50000) {
		t.Fatalf("over: %v; hand-worked H, at most 500.00", det)
	}
	err = give(pick(h, i64(12000), i64(38000)), pick(j, nil, nil), pick(k, i64(100), i64(0)))
	wantCode(t, err, "VALIDATION")
	err = give(pick(h, i64(-1), i64(38000)))
	wantCode(t, err, "VALIDATION")
	if r := g.recon(t); r.Cash.FloatOut != 0 || r.Cash.Expected != r0.Cash.Expected {
		t.Fatalf("refused, yet the drawer moved: out %d expected %d (was %d)", r.Cash.FloatOut, r.Cash.Expected, r0.Cash.Expected)
	}

	// given: H as the desk showed and typed, J and K worked out
	noErr(t, give(pick(h, i64(12000), i64(38000)), pick(j, nil, nil), pick(k, nil, nil)))
	r := g.recon(t)
	if r.Cash.FloatOut != 16500 || r.Cash.FloatIn != 0 || r.Cash.Expected != r0.Cash.Expected-16500 || r.Total != r0.Total {
		t.Fatalf("given: out %d in %d expected %d (was %d) takings %d (was %d); hand-worked 120.00 + 45.00 + 0 = 165.00 out of the drawer, takings the same",
			r.Cash.FloatOut, r.Cash.FloatIn, r.Cash.Expected, r0.Cash.Expected, r.Total, r0.Total)
	}
	for _, o := range []*app.Order{h, j, k} {
		checked(t, "PS-S12 given", o.ID)
	}
	if c := g.held(t, g.rider1); c.Float != 16500 || c.FloatBack != 0 || c.Owed != 0 || c.Held != 16500 {
		t.Fatalf("Rommel %+v; hand-worked 165.00 of change", c)
	}
	if c, ok := g.board(t, h.ID); !ok || c.Change != 12000 || !c.Given || c.Back != 50000 {
		t.Fatalf("H given %+v", c)
	}
	tasks, err := a.RiderTasks(ctx, g.rider1)
	noErr(t, err)
	want := map[int64]int64{h.ID: 12000, j.ID: 4500, k.ID: 0}
	for _, o := range tasks {
		if w, ok := want[o.ID]; ok && (o.Delivery == nil || o.Delivery.Change != w) {
			t.Fatalf("Rommel's phone: %s change %+v; hand-worked %d", o.PublicNo, o.Delivery, w)
		}
	}
	if creditAt(t, cust, g.branchID) != 0 {
		t.Fatal("J's balance moved")
	}

	// J taken back before he left: its 45.00 back in the drawer, −120.00
	j, err = a.UnassignRider(ctx, j.ID, g.staff)
	noErr(t, err)
	checked(t, "PS-S12 J taken back", j.ID)
	r = g.recon(t)
	if r.Cash.FloatOut != 16500 || r.Cash.FloatIn != 4500 || r.Cash.Expected != r0.Cash.Expected-12000 {
		t.Fatalf("J back: out %d in %d expected %d (was %d); hand-worked −165.00 + 45.00 = −120.00", r.Cash.FloatOut, r.Cash.FloatIn,
			r.Cash.Expected, r0.Cash.Expected)
	}
	if c := g.held(t, g.rider1); c.Float != 12000 || c.Held != 12000 {
		t.Fatalf("Rommel %+v; hand-worked H's 120.00", c)
	}
	if d := auditOf(t, j.ID, "cash.float_in"); d["why"] != "unassigned" || fmt.Sprint(d["returned"]) != "4500" {
		t.Fatalf("J's change back: %v", d)
	}
	if c, ok := g.board(t, j.ID); !ok || c.Change != 4500 || c.Given {
		t.Fatalf("J back on the desk %+v; worked out again, 45.00", c)
	}
	// J given to Juan: 45.00 again, in his name
	j, err = a.AssignRider(ctx, j.ID, g.rider2, g.staff)
	noErr(t, err)
	checked(t, "PS-S12 J to Juan", j.ID)
	r = g.recon(t)
	if r.Cash.FloatOut != 21000 || r.Cash.FloatIn != 4500 || r.Cash.Expected != r0.Cash.Expected-16500 || r.Total != r0.Total {
		t.Fatalf("J to Juan: out %d in %d expected %d (was %d); hand-worked 165.00 + 45.00 out, 45.00 in, −165.00",
			r.Cash.FloatOut, r.Cash.FloatIn, r.Cash.Expected, r0.Cash.Expected)
	}
	if c := g.held(t, g.rider2); c.Float != 4500 || c.Held != 4500 {
		t.Fatalf("Juan %+v; hand-worked 45.00", c)
	}
	if c := g.held(t, g.rider1); c.Float != 12000 {
		t.Fatalf("Rommel %+v; hand-worked 120.00", c)
	}
	if creditAt(t, cust, g.branchID) != 0 {
		t.Fatal("J's balance moved")
	}
	for _, o := range []*app.Order{h, j, k} {
		checked(t, "PS-S12 end", o.ID)
	}
	walletClean(t)
}

// The change's edges (PS8, PS9): a country whose cash table is not checked
// works nothing out; checked, the change of an order the customer said
// nothing of is worked out to a note customers hold; typed over what was
// worked out it is kept as typed; given to another rider it comes back from
// the first; cancelled it comes back; a failed delivery's stays with the
// rider who failed and is handed in with what they hold, the same rider
// sent again keeps it, another gets their own; the change of what a rider
// still carries is not handed in.
func TestOrderChangeEdges(t *testing.T) {
	g := newLQShop(t)
	ctx, a := context.Background(), mapsOn()
	b201 := g.item(t, "b201", 20100)

	// the Philippines' table not checked: nothing worked out, the desk may type
	x := g.packed(t, cashOrder(t, g, 0, app.StaffLine{ItemID: g.set, Qty: 1}))
	if c, ok := g.board(t, x.ID); !ok || c.Change != 0 || c.Guess || c.Back != 39900 {
		t.Fatalf("X, table not checked: %+v; hand-worked no change, 399.00 back", c)
	}
	x, err := a.AssignRider(ctx, x.ID, g.rider1, g.staff)
	noErr(t, err)
	checked(t, "edges X given", x.ID)
	if c := g.held(t, g.rider1); c.Float != 0 || x.Delivery.Change != 0 {
		t.Fatalf("X: %+v, change %d; hand-worked none", c, x.Delivery.Change)
	}

	// checked: ₱500 and ₱1,000 are what customers hold
	cashRuleOn(t, 100, "down")
	y := g.packed(t, cashOrder(t, g, 0, app.StaffLine{ItemID: g.set, Qty: 1}))
	if c, ok := g.board(t, y.ID); !ok || c.Change != 10100 || !c.Guess || c.Max != 1000000 || c.Back != 50000 {
		t.Fatalf("Y: %+v; hand-worked 500 − 399 = 101.00 worked out, at most 10 × 1,000.00, 500.00 back", c)
	}
	_, err = a.BatchAssign(ctx, g.branchID, uniq("k"), app.DispatchAssign{RiderID: g.rider1, Orders: []app.DispatchPick{
		{ID: y.ID, Change: i64(1000100), Due: i64(39900)}}}, g.staff)
	wantCode(t, err, "CHANGE_OVER")
	// typed: 200.00, kept as typed
	_, err = a.BatchAssign(ctx, g.branchID, uniq("k"), app.DispatchAssign{RiderID: g.rider1, Orders: []app.DispatchPick{
		{ID: y.ID, Change: i64(20000), Due: i64(39900)}}}, g.staff)
	noErr(t, err)
	checked(t, "edges Y given", y.ID)
	if c := g.held(t, g.rider1); c.Float != 20000 {
		t.Fatalf("Y typed: %+v; hand-worked 200.00", c)
	}
	// given to Mark instead: Rommel's 200.00 back, Mark's worked out, 101.00
	y, err = a.AssignRider(ctx, y.ID, g.rider2, g.staff)
	noErr(t, err)
	checked(t, "edges Y to Mark", y.ID)
	if c1, c2 := g.held(t, g.rider1), g.held(t, g.rider2); c1.Float != 0 || c2.Float != 10100 || y.Delivery.Change != 10100 {
		t.Fatalf("Y to Mark: Rommel %+v Mark %+v change %d; hand-worked 0 and 101.00", c1, c2, y.Delivery.Change)
	}
	if d := auditOf(t, y.ID, "cash.float_in"); d["why"] != "reassigned" || fmt.Sprint(d["returned"]) != "20000" {
		t.Fatalf("Y's change back: %v", d)
	}
	// cancelled while Mark waits for it: his 101.00 back
	y, err = a.StaffCancel(ctx, y.ID, 0, "顾客不要了", g.staff)
	noErr(t, err)
	checked(t, "edges Y cancelled", y.ID)
	if c := g.held(t, g.rider2); c.Float != 0 || c.Held != 0 {
		t.Fatalf("Y cancelled: Mark %+v; hand-worked nothing", c)
	}
	if d := auditOf(t, y.ID, "cash.float_in"); d["why"] != "cancelled" || fmt.Sprint(d["returned"]) != "10100" {
		t.Fatalf("Y's change back: %v", d)
	}
	// what the customer pays with exactly: no change
	z := g.packed(t, cashOrder(t, g, 25000, app.StaffLine{ItemID: b201, Qty: 1}))
	if c, ok := g.board(t, z.ID); !ok || c.Change != 0 || c.Guess || c.Max != 25000 || c.Back != 25000 {
		t.Fatalf("Z: %+v; hand-worked 250 − 250 = 0", c)
	}

	// W failed at the door: its 101.00 stays with Rommel and is handed in with what he holds
	w := g.readyAndOut(t, cashOrder(t, g, 50000, app.StaffLine{ItemID: g.set, Qty: 1}))
	if w.Delivery.Change != 10100 {
		t.Fatalf("W: change %d; hand-worked 500 − 399 = 101.00", w.Delivery.Change)
	}
	w, err = a.RiderFail(ctx, w.Delivery.ID, g.rider1, app.FailInput{Code: "other", Reason: "联系不上"})
	noErr(t, err)
	checked(t, "edges W failed", w.ID)
	if c := g.held(t, g.rider1); c.Float != 10100 || c.FloatBack != 10100 {
		t.Fatalf("W failed: %+v; hand-worked 101.00 to hand in", c)
	}
	// sent again with Rommel: he keeps it, nothing more out
	w, err = a.Redeliver(ctx, w.ID, g.rider1, g.staff)
	noErr(t, err)
	checked(t, "edges W again", w.ID)
	if c := g.held(t, g.rider1); c.Float != 10100 || c.FloatBack != 0 || w.Delivery.Change != 10100 {
		t.Fatalf("W again: %+v change %d; hand-worked 101.00 he gives change with", c, w.Delivery.Change)
	}
	// V delivered meanwhile: its cash and change handed in, W's stays with him
	v := g.readyAndOut(t, cashOrder(t, g, 30000, app.StaffLine{ItemID: b201, Qty: 1}))
	v, err = a.RiderDeliverChecked(ctx, v.Delivery.ID, g.rider1, 25000, nil, 25000)
	noErr(t, err)
	checked(t, "edges V delivered", v.ID)
	if c := g.held(t, g.rider1); c.Owed != 25000 || c.Float != 15100 || c.FloatBack != 5000 || c.Held != 40100 {
		t.Fatalf("V delivered: %+v; hand-worked 250.00 taken, 101.00 + 50.00 of change, 50.00 to hand in", c)
	}
	_, err = a.HandIn(ctx, g.branchID, g.rider1, uniq("k"), app.HandInInput{Returned: 40100}, g.staff)
	wantCode(t, err, "HAND_IN_DIFF")
	hi, err := a.HandIn(ctx, g.branchID, g.rider1, uniq("k"), app.HandInInput{Returned: 30000}, g.staff)
	noErr(t, err)
	if hi.Owed != 30000 || hi.Count != 1 || hi.Float != 5000 {
		t.Fatalf("handed in %+v; hand-worked 250.00 + 50.00", hi)
	}
	checked(t, "edges V handed in", v.ID)
	_, err = a.ReturnFloat(ctx, g.branchID, g.rider1, uniq("k"), 10100, g.staff)
	wantCode(t, err, "NOTHING_HELD")
	// W failed again, sent with Mark: Mark gets his own, Rommel hands in W's
	w, err = checkedPickup(a, ctx, w.Delivery.ID, g.rider1)
	noErr(t, err)
	w, err = a.RiderFail(ctx, w.Delivery.ID, g.rider1, app.FailInput{Code: "other", Reason: "联系不上"})
	noErr(t, err)
	w, err = a.Redeliver(ctx, w.ID, g.rider2, g.staff)
	noErr(t, err)
	checked(t, "edges W to Mark", w.ID)
	if c1, c2 := g.held(t, g.rider1), g.held(t, g.rider2); c1.FloatBack != 10100 || c2.Float != 10100 || c2.FloatBack != 0 {
		t.Fatalf("W to Mark: Rommel %+v Mark %+v; hand-worked 101.00 each", c1, c2)
	}
	hi, err = a.HandIn(ctx, g.branchID, g.rider1, uniq("k"), app.HandInInput{Returned: 10100}, g.staff)
	noErr(t, err)
	if hi.Count != 0 || hi.Float != 10100 || hi.Owed != 10100 {
		t.Fatalf("W's change alone %+v", hi)
	}
	// the day: out 200.00 + 101.00 + 101.00 + 50.00 + 101.00 = 553.00; back 200.00 + 101.00 + 50.00 + 101.00 = 452.00
	r := g.recon(t)
	if r.Cash.FloatOut != 55300 || r.Cash.FloatIn != 45200 || r.Cash.RiderReturned != 25000 || r.Cash.Expected != 14900 ||
		r.Cash.FloatOwed != 10100 || len(r.Floats) != 1 || r.Floats[0].RiderID != g.rider2 || r.Floats[0].Out != 10100 {
		t.Fatalf("the day: out %d in %d riders %d expected %d owed %d %+v; hand-worked −553.00 + 452.00 + 250.00 = 149.00, Mark's 101.00 out",
			r.Cash.FloatOut, r.Cash.FloatIn, r.Cash.RiderReturned, r.Cash.Expected, r.Cash.FloatOwed, r.Floats)
	}
	for _, o := range []*app.Order{x, y, z, w, v} {
		checked(t, "edges end", o.ID)
	}
}

// LQ8 in shifts (SH2): the change given in the morning shift is out of its
// drawer, what came back in the evening and the gap handed in later are in
// the evening's; the shifts add up to the day, which is the reconciliation's.
func TestRiderFloatInShifts(t *testing.T) {
	g := newLQShop(t)
	ctx, a := context.Background(), mapsOn()
	br, err := a.BranchByID(ctx, g.branchID)
	noErr(t, err)
	loc, _ := time.LoadLocation(br.Timezone)
	setFeature(t, g.branchID, "work_shifts", true)
	ws, err := a.SaveWorkShifts(ctx, g.branchID, app.WorkShiftInput{Shifts: []app.WorkShiftEntry{
		{Name: "早班", Start: "00:00", End: "16:00"}, {Name: "晚班", Start: "16:00", End: "00:00"}}}, g.staff)
	noErr(t, err)
	day := ws.Now.ShiftDay
	d0, err := time.ParseInLocation("2006-01-02", day, loc)
	noErr(t, err)
	at := func(h int) time.Time { return d0.Add(time.Duration(h) * time.Hour) }

	// A: ₱1,000 said, 601.00 of change; delivered, its cash not handed in yet
	o := g.readyAndOut(t, cashOrder(t, g, 100000, app.StaffLine{ItemID: g.set, Qty: 1}))
	o, err = a.RiderDeliverChecked(ctx, o.Delivery.ID, g.rider1, 39900, nil, 39900)
	noErr(t, err)
	checked(t, "shifts A delivered", o.ID)
	_, err = a.ReturnFloat(ctx, g.branchID, g.rider1, uniq("k"), 58700, g.staff)
	noErr(t, err)
	fl, err := a.ListFloats(ctx, g.branchID)
	noErr(t, err)
	if len(fl) != 1 || fl[0].Amount != 60100 || fl[0].Gap != 1400 {
		t.Fatalf("change %+v; hand-worked 601.00, 587.00 back, 14.00 short", fl)
	}
	_, err = a.SettleFloat(ctx, fl[0].ID, "paid", "", g.staff)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE rider_floats SET given_at=$2, returned_at=$3, settled_at=$4 WHERE id=$1`, fl[0].ID, at(9), at(17), at(20))
	noErr(t, err)

	r, err := a.ShiftDay(ctx, g.branchID, nil, day)
	noErr(t, err)
	want := map[string][2]int64{"早班": {60100, 0}, "晚班": {0, 60100}}
	for _, c := range r.Shifts {
		w, ok := want[c.Name]
		if !ok {
			continue
		}
		if k := c.Takings.Cash; k.FloatOut != w[0] || k.FloatIn != w[1] || k.Expected != w[1]-w[0] {
			t.Fatalf("%s: change out %d in %d drawer %d; hand-worked %v", c.Name, k.FloatOut, k.FloatIn, k.Expected, w)
		}
	}
	shiftsAddUp(t, r)
	k := r.Total.Takings
	if k.Cash.FloatOut != 60100 || k.Cash.FloatIn != 60100 || k.Cash.Expected != 0 || k.Cash.RiderPending != 39900 || k.Total != 39900 {
		t.Fatalf("the day: %+v takings %d; hand-worked 601.00 out, 587.00 + 14.00 back, the drawer 0, 399.00 with the rider", k.Cash, k.Total)
	}
	rc, err := a.Reconciliation(ctx, g.branchID, nil, day, day)
	noErr(t, err)
	if rc.Cash != k.Cash {
		t.Fatalf("the reconciliation page %+v, the shift day %+v", rc.Cash, k.Cash)
	}
}

// The change on the way (LQ10, PS8): what a rider holds with the change of
// the orders they carry; the adjust sheet's rider cash; the rider's own
// 我的现金; the change of what they still carry stays with them.
func TestOrderChangeOnTheWay(t *testing.T) {
	g := newLQShop(t)
	ctx, a := context.Background(), mapsOn()
	b201 := g.item(t, "b201", 20100)
	give := func(tender int64, item int64) *app.Order {
		t.Helper()
		o := g.packed(t, cashOrder(t, g, tender, app.StaffLine{ItemID: item, Qty: 1}))
		o, err := a.AssignRider(ctx, o.ID, g.rider1, g.staff)
		noErr(t, err)
		return o
	}
	c := give(100000, g.set) // 380.00 − 30.00 + 49.00 = 399.00, ₱1,000 said: 601.00
	d := give(50000, b201)   // 201.00 + 49.00 = 250.00, ₱500 said: 250.00
	e := give(25000, b201)   // 250.00, ₱250 said: none
	f := give(0, b201)       // nothing said, the table not checked: none
	for _, o := range []*app.Order{c, d, e, f} {
		checked(t, "on the way given", o.ID)
	}
	if c.Delivery.Change != 60100 || d.Delivery.Change != 25000 || e.Delivery.Change != 0 || f.Delivery.Change != 0 {
		t.Fatalf("change %d %d %d %d; hand-worked 601.00, 250.00, 0, 0", c.Delivery.Change, d.Delivery.Change, e.Delivery.Change,
			f.Delivery.Change)
	}
	if q := g.queued(t, g.rider1); q.Float != 85100 || q.CashHeld != 85100 {
		t.Fatalf("Rommel: change %d held %d; hand-worked 601.00 + 250.00 = 851.00", q.Float, q.CashHeld)
	}

	// C delivered: 399.00 taken, its change to hand in
	c, err := checkedPickup(a, ctx, c.Delivery.ID, g.rider1)
	noErr(t, err)
	c, err = a.RiderDeliverChecked(ctx, c.Delivery.ID, g.rider1, 39900, nil, 39900)
	noErr(t, err)
	checked(t, "on the way C delivered", c.ID)
	if q := g.queued(t, g.rider1); q.Float != 85100 || q.FloatBack != 60100 || q.CashHeld != 125000 || q.CashTaken != 39900 {
		t.Fatalf("after C: change %d back %d held %d taken %d; hand-worked 851.00 + 399.00 = 1,250.00, C's 601.00 to hand in",
			q.Float, q.FloatBack, q.CashHeld, q.CashTaken)
	}

	// D on the way, 10% off: the sheet says what the rider holds, change and all
	d, err = checkedPickup(a, ctx, d.Delivery.ID, g.rider1)
	noErr(t, err)
	pv, err := a.PreviewOrderAdjust(ctx, d.ID, app.Adjust{PercentBP: 9000, Reason: "送晚了"})
	noErr(t, err)
	if dr := pv.Door; dr == nil || !dr.Departed || dr.RiderCash != 125000 || dr.RiderFloat != 85100 || dr.CollectTo != 22990 {
		t.Fatalf("the sheet: %+v; hand-worked 399.00 + 851.00 = 1,250.00 held, 851.00 of it change; 201.00 − 20.10 + 49.00 = 229.90", pv.Door)
	}
	checked(t, "on the way D previewed", d.ID)

	// the rider's own page
	mine, err := a.RiderMyCash(ctx, g.rider1)
	noErr(t, err)
	if len(mine) != 1 || mine[0].BranchID != g.branchID || mine[0].Taken != 39900 || mine[0].Pending != 1 || mine[0].Float != 85100 ||
		mine[0].Held != 125000 || mine[0].Short != 0 || mine[0].Currency != "PHP" {
		t.Fatalf("my cash %+v; hand-worked 399.00 taken in 1, 851.00 of change, 1,250.00 held", mine)
	}
	// handed in: C's cash and change; D's change stays with him
	h, err := a.HandIn(ctx, g.branchID, g.rider1, uniq("k"), app.HandInInput{Returned: 100000}, g.staff)
	noErr(t, err)
	if h.Count != 1 || h.Float != 60100 {
		t.Fatalf("handed in %+v; hand-worked 399.00 + 601.00 = 1,000.00", h)
	}
	_, err = a.ReturnFloat(ctx, g.branchID, g.rider1, uniq("k"), 25000, g.staff)
	wantCode(t, err, "NOTHING_HELD")
	// D delivered at 250.00; its change comes back 10.00 short
	d, err = a.RiderDeliverChecked(ctx, d.Delivery.ID, g.rider1, 25000, nil, 25000)
	noErr(t, err)
	checked(t, "on the way D delivered", d.ID)
	_, err = a.ReturnFloat(ctx, g.branchID, g.rider1, uniq("k"), 24000, g.staff)
	noErr(t, err)
	mine, err = a.RiderMyCash(ctx, g.rider1)
	noErr(t, err)
	if len(mine) != 1 || mine[0].Held != 25000 || mine[0].Taken != 25000 || mine[0].Float != 0 || mine[0].Short != 1000 {
		t.Fatalf("after: %+v; hand-worked D's 250.00 held, 250.00 − 240.00 = 10.00 short", mine)
	}
	other, err := a.RiderMyCash(ctx, g.rider2)
	noErr(t, err)
	if len(other) != 0 {
		t.Fatalf("rider2 holds nothing: %+v", other)
	}
	for _, o := range []*app.Order{c, d, e, f} {
		checked(t, "on the way end", o.ID)
	}
}
