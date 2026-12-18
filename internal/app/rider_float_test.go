package app_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The riders' change float (docs/CASH_CHANGE_DESIGN.md §5.4, §14.5; rules
// LQ8–LQ10, samples LQ-S6 and LQ-S7 in docs/PRICING_CHECK.md). The numbers
// are worked out by hand from the design's sample, not read off the program.

// floatDay is a day of the store with Rommel's two cash orders: A (LQ-S1,
// 399.00 taken 10% off on the way: 364.00 at the door) and B (201.00 of
// goods + 49.00 delivery = 250.00), both delivered by rider1 with the
// float out.
type floatDay struct {
	*gzShop
	a, b  *app.Order
	today string
}

func newFloatDay(t *testing.T) *floatDay {
	t.Helper()
	g := newLQShop(t)
	ctx, a := context.Background(), mapsOn()
	br, err := a.BranchByID(ctx, g.branchID)
	noErr(t, err)
	loc, _ := time.LoadLocation(br.Timezone)
	d := &floatDay{gzShop: g, today: time.Now().In(loc).Format("2006-01-02")}

	// 10:00 the float: out of the drawer, no takings
	key := uniq("k")
	c, err := a.GiveFloat(ctx, g.branchID, g.rider1, key, 100000, g.staff)
	noErr(t, err)
	if c.Float != 100000 || c.Owed != 0 || c.Held != 100000 {
		t.Fatalf("given: float %d owed %d held %d; hand-worked 1,000.00", c.Float, c.Owed, c.Held)
	}
	// the button pressed again: still one float
	c, err = a.GiveFloat(ctx, g.branchID, g.rider1, key, 100000, g.staff)
	noErr(t, err)
	if c.Float != 100000 {
		t.Fatalf("given twice with one key: float %d", c.Float)
	}
	r := d.recon(t)
	if r.Cash.FloatOut != 100000 || r.Cash.FloatIn != 0 || r.Cash.Expected != -100000 || r.Total != 0 || r.Cash.FloatOwed != 100000 ||
		len(r.Floats) != 1 || r.Floats[0].Out != 100000 || r.Floats[0].Gap != 0 {
		t.Fatalf("after the float: out %d in %d expected %d takings %d owed %d %+v; hand-worked −1,000.00 in the drawer, takings 0",
			r.Cash.FloatOut, r.Cash.FloatIn, r.Cash.Expected, r.Total, r.Cash.FloatOwed, r.Floats)
	}

	// A: 10% off on the way, 364.00 at the door (the customer gave 1,000.00, 636.00 back)
	d.a = g.staffOrder(t, g.cbd(), 0, app.StaffLine{ItemID: g.set, Qty: 1})
	d.a = g.readyAndOut(t, d.a)
	d.a, err = a.SetOrderAdjust(ctx, d.a.ID, 0, app.Adjust{PercentBP: 9000, Reason: "送晚了"}, g.staff)
	noErr(t, err)
	d.a, err = a.RiderDeliverChecked(ctx, d.a.Delivery.ID, g.rider1, 36400, nil, 36400)
	noErr(t, err)
	if d.a.Totals.Total != 36400 || d.a.PaymentStatus != "paid" {
		t.Fatalf("A: total %d %s; hand-worked 364.00 paid", d.a.Totals.Total, d.a.PaymentStatus)
	}
	checked(t, "LQ-S6 A delivered", d.a.ID)
	// B: 250.00 exactly
	b201 := g.item(t, "b201", 20100)
	d.b = g.staffOrder(t, g.cbd(), 0, app.StaffLine{ItemID: b201, Qty: 1})
	if d.b.Totals.Total != 25000 {
		t.Fatalf("B: total %d; hand-worked 201.00 + 49.00 = 250.00", d.b.Totals.Total)
	}
	d.b = g.readyAndOut(t, d.b)
	d.b, err = a.RiderDeliverChecked(ctx, d.b.Delivery.ID, g.rider1, 25000, nil, 25000)
	noErr(t, err)
	checked(t, "LQ-S6 B delivered", d.b.ID)

	// LQ10: what Rommel holds, worked out by the server
	c, err = a.RiderCashHeld(ctx, g.branchID, g.rider1)
	noErr(t, err)
	if c.Owed != 61400 || c.Pending != 2 || c.Float != 100000 || c.Held != 161400 || c.Short != 0 {
		t.Fatalf("Rommel holds %+v; hand-worked 1,000.00 + 364.00 + 250.00 = 1,614.00", c)
	}
	q := d.queued(t)
	if q.CashHeld != 161400 || q.CashTaken != 61400 || q.Float != 100000 || q.NoFloat {
		t.Fatalf("on the desk: held %d taken %d float %d no float %v; hand-worked 1,614.00 = 614.00 + 1,000.00", q.CashHeld,
			q.CashTaken, q.Float, q.NoFloat)
	}
	return d
}

func (d *floatDay) recon(t *testing.T) *app.Reconcile {
	t.Helper()
	r, err := mapsOn().Reconciliation(context.Background(), d.branchID, nil, d.today, d.today)
	noErr(t, err)
	return r
}

func (d *floatDay) queued(t *testing.T) app.QueuedRider {
	t.Helper()
	qs, _, err := mapsOn().RiderQueue(context.Background(), d.branchID)
	noErr(t, err)
	for _, q := range qs {
		if q.ID == d.rider1 {
			return q
		}
	}
	t.Fatal("rider1 is not on the desk")
	return app.QueuedRider{}
}

// LQ-S6 (LQ8–LQ10): back at the store, 1,614.00 handed in with the float
// in one tap; the drawer +614.00, the takings 614.00.
func TestPricingSampleLQS6_RiderFloat(t *testing.T) {
	d := newFloatDay(t)
	ctx, a := context.Background(), mapsOn()
	// the takings alone, the float staying with the rider: 614.00
	_, err := a.HandIn(ctx, d.branchID, d.rider1, uniq("k"), app.HandInInput{Returned: 161400}, d.staff)
	wantCode(t, err, "HAND_IN_DIFF")
	// with the float: 1,614.00
	key := uniq("k")
	h, err := a.HandIn(ctx, d.branchID, d.rider1, key, app.HandInInput{Returned: 161400, WithFloat: true}, d.staff)
	noErr(t, err)
	if h.Owed != 161400 || h.Returned != 161400 || h.Count != 2 || h.Float != 100000 {
		t.Fatalf("handed in %+v; hand-worked 1,614.00 in 2 collections and the 1,000.00 float", h)
	}
	again, err := a.HandIn(ctx, d.branchID, d.rider1, key, app.HandInInput{Returned: 161400, WithFloat: true}, d.staff)
	noErr(t, err)
	if *again != *h {
		t.Fatalf("pressed again: %+v, first %+v", again, h)
	}
	checked(t, "LQ-S6 A handed in", d.a.ID)
	checked(t, "LQ-S6 B handed in", d.b.ID)
	c, err := a.RiderCashHeld(ctx, d.branchID, d.rider1)
	noErr(t, err)
	if c.Held != 0 || c.Float != 0 || c.Short != 0 {
		t.Fatalf("after: %+v; hand-worked nothing left", c)
	}
	r := d.recon(t)
	if r.Cash.FloatOut != 100000 || r.Cash.FloatIn != 100000 || r.Cash.RiderReturned != 61400 || r.Cash.Expected != 61400 ||
		r.Total != 61400 || r.Cash.FloatOwed != 0 || len(r.Floats) != 0 {
		t.Fatalf("the day: float out %d in %d riders %d expected %d takings %d owed %d; hand-worked −1,000.00 + 364.00 + 250.00 + 1,000.00 = 614.00 in the drawer, takings 614.00",
			r.Cash.FloatOut, r.Cash.FloatIn, r.Cash.RiderReturned, r.Cash.Expected, r.Total, r.Cash.FloatOwed)
	}
	// a brand's view shows no drawer, and no float
	br, err := a.Reconciliation(ctx, d.branchID, []int64{0}, d.today, d.today)
	noErr(t, err)
	if br.Cash.FloatOut != 0 || br.Cash.Expected != 0 || len(br.Floats) != 0 {
		t.Fatalf("a brand's view: %+v", br.Cash)
	}
	// on duty, the store gives a float (its own 1,000.00) and he has none: "还没领零钱"
	_, err = a.SetDuty(ctx, d.rider1, true, "")
	noErr(t, err)
	def := int64(100000)
	fs, err := a.SetFloatSettings(ctx, d.branchID, app.FloatSettingsInput{Default: &def, Return: "shift",
		Mix: []app.FloatPiece{{V: 10000, N: 4}, {V: 5000, N: 6}, {V: 2000, N: 10}, {V: 1000, N: 5}, {V: 500, N: 6}, {V: 100, N: 20}}}, d.staff)
	noErr(t, err)
	if fs.Default != 100000 || fs.Return != "shift" || len(fs.Mix) != 6 {
		t.Fatalf("settings %+v", fs)
	}
	if q := d.queued(t); !q.NoFloat || q.CashHeld != 0 {
		t.Fatalf("on duty without a float: no float %v held %d", q.NoFloat, q.CashHeld)
	}
}

// LQ-S7 (LQ9): 1,600.00 handed in; nothing in one tap, the takings checked
// order by order, the float 986.00 back, 14.00 short in Rommel's name.
func TestPricingSampleLQS7_FloatShort(t *testing.T) {
	d := newFloatDay(t)
	ctx, a := context.Background(), mapsOn()
	_, err := a.HandIn(ctx, d.branchID, d.rider1, uniq("k"), app.HandInInput{Returned: 160000, WithFloat: true}, d.staff)
	wantCode(t, err, "HAND_IN_DIFF")
	if det := detailOf(t, err); det["owed"] != int64(161400) || det["diff"] != int64(1400) || det["taken"] != int64(61400) ||
		det["float"] != int64(100000) {
		t.Fatalf("details %v; hand-worked owed 1,614.00, 14.00 short", det)
	}
	if c, _ := a.RiderCashHeld(ctx, d.branchID, d.rider1); c.Held != 161400 {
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
	// more than the float is not a float
	_, err = a.ReturnFloat(ctx, d.branchID, d.rider1, uniq("k"), 100100, d.staff)
	wantCode(t, err, "FLOAT_OVER")
	// the float: 1,600.00 − 614.00 = 986.00 back
	key := uniq("k")
	fb, err := a.ReturnFloat(ctx, d.branchID, d.rider1, key, 98600, d.staff)
	noErr(t, err)
	if fb.Float != 100000 || fb.Returned != 98600 || fb.Short != 1400 || fb.Count != 1 {
		t.Fatalf("float back %+v; hand-worked 986.00 of 1,000.00, 14.00 short", fb)
	}
	again, err := a.ReturnFloat(ctx, d.branchID, d.rider1, key, 98600, d.staff)
	noErr(t, err)
	if *again != *fb {
		t.Fatalf("pressed again: %+v", again)
	}
	_, err = a.ReturnFloat(ctx, d.branchID, d.rider1, uniq("k"), 0, d.staff)
	wantCode(t, err, "NOTHING_HELD")
	c, err := a.RiderCashHeld(ctx, d.branchID, d.rider1)
	noErr(t, err)
	if c.Held != 0 || c.Float != 0 || c.Short != 1400 {
		t.Fatalf("after: %+v; hand-worked nothing in his hands, 14.00 short in his name", c)
	}
	r := d.recon(t)
	if r.Cash.FloatOut != 100000 || r.Cash.FloatIn != 98600 || r.Cash.Expected != 60000 || r.Total != 61400 ||
		r.Cash.FloatOwed != 1400 || len(r.Floats) != 1 || r.Floats[0].Gap != 1400 || r.Floats[0].Out != 0 || r.Floats[0].RiderID != d.rider1 {
		t.Fatalf("the day: float out %d in %d expected %d takings %d owed %d %+v; hand-worked −1,000.00 + 614.00 + 986.00 = 600.00, takings 614.00, 14.00 out",
			r.Cash.FloatOut, r.Cash.FloatIn, r.Cash.Expected, r.Total, r.Cash.FloatOwed, r.Floats)
	}
	// the next float: "上次还差 ₱14"
	if q := d.queued(t); q.FloatShort != 1400 {
		t.Fatalf("the desk's hint: short %d", q.FloatShort)
	}
	// the gap: let go needs why; handed in after all comes into the drawer now
	fl, err := a.ListFloats(ctx, d.branchID)
	noErr(t, err)
	if len(fl) != 1 || fl[0].Status != "short" || fl[0].Gap != 1400 || fl[0].Returned != 98600 {
		t.Fatalf("the cash page's floats %+v", fl)
	}
	_, err = a.SettleFloat(ctx, fl[0].ID, "waived", " ", d.staff)
	wantCode(t, err, "VALIDATION")
	f, err := a.SettleFloat(ctx, fl[0].ID, "paid", "", d.staff)
	noErr(t, err)
	if f.Settle != "paid" || f.Gap != 0 {
		t.Fatalf("settled %+v", f)
	}
	_, err = a.SettleFloat(ctx, fl[0].ID, "waived", "lost", d.staff)
	wantCode(t, err, "INVALID_STATE")
	r = d.recon(t)
	if r.Cash.FloatIn != 100000 || r.Cash.Expected != 61400 || r.Total != 61400 || r.Cash.FloatOwed != 0 {
		t.Fatalf("the gap handed in: float in %d expected %d takings %d owed %d; hand-worked 986.00 + 14.00 back, 614.00 in the drawer",
			r.Cash.FloatIn, r.Cash.Expected, r.Total, r.Cash.FloatOwed)
	}
}

// The float's edges: only a rider of the store, only what is out, a gap let
// go moves no cash, a float alone handed in with the hand-in, the oldest
// float made up first.
func TestRiderFloatEdges(t *testing.T) {
	g := newLQShop(t)
	ctx, a := context.Background(), mapsOn()
	br, err := a.BranchByID(ctx, g.branchID)
	noErr(t, err)
	loc, _ := time.LoadLocation(br.Timezone)
	today := time.Now().In(loc).Format("2006-01-02")

	_, err = a.GiveFloat(ctx, g.branchID, g.staff.ID, uniq("k"), 100000, g.staff)
	wantCode(t, err, "VALIDATION")
	_, err = a.GiveFloat(ctx, g.branchID, g.rider1, uniq("k"), 0, g.staff)
	wantCode(t, err, "VALIDATION")
	// nothing out: no hand-in, with or without the float
	_, err = a.HandIn(ctx, g.branchID, g.rider1, uniq("k"), app.HandInInput{Returned: 0, WithFloat: true}, g.staff)
	wantCode(t, err, "NOTHING_HELD")
	// two floats: 500.00 then 300.00
	_, err = a.GiveFloat(ctx, g.branchID, g.rider1, uniq("k"), 50000, g.staff)
	noErr(t, err)
	c, err := a.GiveFloat(ctx, g.branchID, g.rider1, uniq("k"), 30000, g.staff)
	noErr(t, err)
	if c.Float != 80000 || c.Held != 80000 {
		t.Fatalf("two floats: %+v; hand-worked 800.00", c)
	}
	// the takings alone: there are none
	_, err = a.HandIn(ctx, g.branchID, g.rider1, uniq("k"), app.HandInInput{Returned: 80000}, g.staff)
	wantCode(t, err, "NOTHING_HELD")
	// the float alone, with the hand-in, 700.00: 100.00 short
	_, err = a.HandIn(ctx, g.branchID, g.rider1, uniq("k"), app.HandInInput{Returned: 70000, WithFloat: true}, g.staff)
	wantCode(t, err, "HAND_IN_DIFF")
	fb, err := a.ReturnFloat(ctx, g.branchID, g.rider1, uniq("k"), 70000, g.staff)
	noErr(t, err)
	if fb.Float != 80000 || fb.Short != 10000 || fb.Count != 2 {
		t.Fatalf("back %+v; hand-worked 700.00 of 800.00", fb)
	}
	fl, err := a.ListFloats(ctx, g.branchID)
	noErr(t, err)
	// the oldest made up first: 500.00 all back, 200.00 of the 300.00
	if len(fl) != 2 || fl[0].Amount != 30000 || fl[0].Status != "short" || fl[0].Returned != 20000 || fl[0].Gap != 10000 ||
		fl[1].Amount != 50000 || fl[1].Status != "returned" || fl[1].Returned != 50000 {
		t.Fatalf("floats %+v", fl)
	}
	// let go: no cash moves, the gap leaves his name
	f, err := a.SettleFloat(ctx, fl[0].ID, "waived", "店主说不追了", g.staff)
	noErr(t, err)
	if f.Settle != "waived" || f.Gap != 0 || f.SettleNote != "店主说不追了" {
		t.Fatalf("let go %+v", f)
	}
	r, err := a.Reconciliation(ctx, g.branchID, nil, today, today)
	noErr(t, err)
	if r.Cash.FloatOut != 80000 || r.Cash.FloatIn != 70000 || r.Cash.Expected != -10000 || r.Total != 0 || r.Cash.FloatOwed != 0 {
		t.Fatalf("the day: out %d in %d expected %d takings %d owed %d; hand-worked −800.00 + 700.00 = −100.00, nothing owed",
			r.Cash.FloatOut, r.Cash.FloatIn, r.Cash.Expected, r.Total, r.Cash.FloatOwed)
	}
	// a float alone in the one tap
	_, err = a.GiveFloat(ctx, g.branchID, g.rider1, uniq("k"), 20000, g.staff)
	noErr(t, err)
	h, err := a.HandIn(ctx, g.branchID, g.rider1, uniq("k"), app.HandInInput{Returned: 20000, WithFloat: true}, g.staff)
	noErr(t, err)
	if h.Count != 0 || h.Float != 20000 || h.Owed != 20000 {
		t.Fatalf("the float alone %+v", h)
	}
	// the settings: a country not checked suggests nothing; 0 gives none
	fs, err := a.FloatSettingsOf(ctx, g.branchID)
	noErr(t, err)
	if fs.Default != 0 || fs.Own != nil || fs.Return != "shift" || len(fs.Mix) != 0 {
		t.Fatalf("settings %+v", fs)
	}
	cashRuleOn(t, 100, "down")
	if fs, _ = a.FloatSettingsOf(ctx, g.branchID); fs.Suggest != 100000 || fs.Default != 100000 {
		t.Fatalf("the Philippines checked: %+v; its suggestion is ₱1,000", fs)
	}
	none := int64(0)
	fs, err = a.SetFloatSettings(ctx, g.branchID, app.FloatSettingsInput{Default: &none, Return: "trip"}, g.staff)
	noErr(t, err)
	if fs.Default != 0 || fs.Own == nil || fs.Return != "trip" {
		t.Fatalf("none: %+v", fs)
	}
	_, err = a.SetFloatSettings(ctx, g.branchID, app.FloatSettingsInput{Return: "daily"}, g.staff)
	wantCode(t, err, "VALIDATION")
	_, err = a.SetFloatSettings(ctx, g.branchID, app.FloatSettingsInput{Return: "shift", Mix: []app.FloatPiece{{V: 100, N: 0}}}, g.staff)
	wantCode(t, err, "VALIDATION")
}

// LQ8 in shifts (SH2): the float given in the morning shift is out of its
// drawer, what came back in the evening and the gap handed in later are in
// the evening's; the shifts add up to the day, which is the reconciliation's.
func TestRiderFloatInShifts(t *testing.T) {
	g := newLQShop(t)
	ctx, a := context.Background(), mapsOn()
	br, err := a.BranchByID(ctx, g.branchID)
	noErr(t, err)
	loc, _ := time.LoadLocation(br.Timezone)
	ws, err := a.SaveWorkShifts(ctx, g.branchID, app.WorkShiftInput{On: true, Shifts: []app.WorkShiftEntry{
		{Name: "早班", Start: "00:00", End: "16:00"}, {Name: "晚班", Start: "16:00", End: "00:00"}}}, g.staff)
	noErr(t, err)
	day := ws.Now.ShiftDay
	d0, err := time.ParseInLocation("2006-01-02", day, loc)
	noErr(t, err)
	at := func(h int) time.Time { return d0.Add(time.Duration(h) * time.Hour) }

	_, err = a.GiveFloat(ctx, g.branchID, g.rider1, uniq("k"), 100000, g.staff)
	noErr(t, err)
	_, err = a.ReturnFloat(ctx, g.branchID, g.rider1, uniq("k"), 98600, g.staff)
	noErr(t, err)
	fl, err := a.ListFloats(ctx, g.branchID)
	noErr(t, err)
	_, err = a.SettleFloat(ctx, fl[0].ID, "paid", "", g.staff)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE rider_floats SET given_at=$2, returned_at=$3, settled_at=$4 WHERE id=$1`, fl[0].ID, at(9), at(17), at(20))
	noErr(t, err)

	r, err := a.ShiftDay(ctx, g.branchID, nil, day)
	noErr(t, err)
	want := map[string][3]int64{"早班": {100000, 0, -100000}, "晚班": {0, 100000, 100000}}
	for _, c := range r.Shifts {
		w, ok := want[c.Name]
		if !ok {
			continue
		}
		if k := c.Takings.Cash; k.FloatOut != w[0] || k.FloatIn != w[1] || k.Expected != w[2] {
			t.Fatalf("%s: float out %d in %d drawer %d; hand-worked %v", c.Name, k.FloatOut, k.FloatIn, k.Expected, w)
		}
	}
	shiftsAddUp(t, r)
	k := r.Total.Takings
	if k.Cash.FloatOut != 100000 || k.Cash.FloatIn != 100000 || k.Cash.Expected != 0 || k.Total != 0 {
		t.Fatalf("the day: %+v; hand-worked 1,000.00 out, 986.00 + 14.00 back, the drawer 0", k.Cash)
	}
	rc, err := a.Reconciliation(ctx, g.branchID, nil, day, day)
	noErr(t, err)
	if rc.Cash != k.Cash {
		t.Fatalf("the reconciliation page %+v, the shift day %+v", rc.Cash, k.Cash)
	}
}

// TestRiderFloatTripChange (LQ7, LQ10, batch 3 part two): the change a
// rider is to give on the orders given to them, from what each customer
// said they pay with, against what they hold; the rider's own 我的零钱; the
// adjust sheet's rider cash with the float. Display only: nothing is
// refused and no money moves.
func TestRiderFloatTripChange(t *testing.T) {
	g := newLQShop(t)
	ctx, a := context.Background(), mapsOn()
	place := func(item int64, tender int64) *app.Order {
		t.Helper()
		at := g.cbd()
		phone := fmt.Sprintf("+63919%07d", seq.Add(1)%10000000)
		in := app.StaffOrderInput{Member: app.MemberInput{Phone: phone, Source: "wechat", AddressLine: "1 Ayala Ave", Lat: &at[0],
			Lng: &at[1], PinSource: "staff"}, ServiceType: "delivery", Accept: true, Items: []app.StaffLine{{ItemID: item, Qty: 1}}}
		if tender > 0 {
			in.CashTender = &tender
		}
		out, err := a.PlaceStaffOrder(ctx, g.branchID, g.staff, uniq("k"), in)
		noErr(t, err)
		o := out.Order
		for _, it := range o.Items {
			o, err = a.SetItemStatus(ctx, o.ID, it.ID, "ready", app.Actor{Type: "system"})
			noErr(t, err)
		}
		o, err = a.Pack(ctx, o.ID, 1, o.ManifestVersion, g.staff)
		noErr(t, err)
		o, err = a.AssignRider(ctx, o.ID, g.rider1, g.staff)
		noErr(t, err)
		return o
	}
	rider := func() app.QueuedRider {
		t.Helper()
		b, err := a.Dispatch(ctx, g.branchID)
		noErr(t, err)
		for _, r := range b.Riders {
			if r.ID == g.rider1 {
				return r
			}
		}
		t.Fatal("rider1 is not on the desk")
		return app.QueuedRider{}
	}
	_, err := a.GiveFloat(ctx, g.branchID, g.rider1, uniq("k"), 50000, g.staff)
	noErr(t, err)

	b201 := g.item(t, "b201", 20100)
	c := place(g.set, 100000) // 380.00 − 30.00 + 49.00 = 399.00, ₱1,000 said: 601.00 back
	d := place(b201, 50000)   // 201.00 + 49.00 = 250.00, ₱500 said: 250.00 back
	e := place(b201, 25000)   // 250.00, ₱250 said: nothing back
	f := place(b201, 0)       // nothing said
	for _, o := range []*app.Order{c, d, e, f} {
		checked(t, "trip change placed", o.ID)
	}
	if c.Totals.Total != 39900 || d.Totals.Total != 25000 {
		t.Fatalf("C %d D %d; hand-worked 399.00 and 250.00", c.Totals.Total, d.Totals.Total)
	}
	r := rider()
	if r.TripChange != 85100 || r.CashHeld != 50000 {
		t.Fatalf("trip change %d held %d; hand-worked 601.00 + 250.00 = 851.00 to give back, 500.00 held", r.TripChange, r.CashHeld)
	}

	// C delivered: 399.00 taken, no longer to give change on
	c, err = checkedPickup(a, ctx, c.Delivery.ID, g.rider1)
	noErr(t, err)
	c, err = a.RiderDeliverChecked(ctx, c.Delivery.ID, g.rider1, 39900, nil, 39900)
	noErr(t, err)
	checked(t, "trip change C delivered", c.ID)
	r = rider()
	if r.TripChange != 25000 || r.CashHeld != 89900 || r.CashTaken != 39900 || r.Float != 50000 {
		t.Fatalf("after C: change %d held %d taken %d float %d; hand-worked 250.00 back, 500.00 + 399.00 = 899.00 held",
			r.TripChange, r.CashHeld, r.CashTaken, r.Float)
	}

	// D on the way, 10% off: the sheet says what the rider holds, float and all
	d, err = checkedPickup(a, ctx, d.Delivery.ID, g.rider1)
	noErr(t, err)
	pv, err := a.PreviewOrderAdjust(ctx, d.ID, app.Adjust{PercentBP: 9000, Reason: "送晚了"})
	noErr(t, err)
	if dr := pv.Door; dr == nil || !dr.Departed || dr.RiderCash != 89900 || dr.RiderFloat != 50000 || dr.CollectTo != 22990 {
		t.Fatalf("the sheet: %+v; hand-worked 399.00 + 500.00 = 899.00 held, 500.00 of it the float; 201.00 − 20.10 + 49.00 = 229.90", pv.Door)
	}
	checked(t, "trip change D previewed", d.ID)

	// the rider's own page: one store, 899.00, 500.00 of it the float
	mine, err := a.RiderMyCash(ctx, g.rider1)
	noErr(t, err)
	if len(mine) != 1 || mine[0].BranchID != g.branchID || mine[0].Taken != 39900 || mine[0].Pending != 1 || mine[0].Float != 50000 ||
		mine[0].Held != 89900 || mine[0].Short != 0 || mine[0].Currency != "PHP" {
		t.Fatalf("my cash %+v; hand-worked 399.00 taken in 1, 500.00 float, 899.00 held", mine)
	}
	// handed in short: the gap stays on the rider's page, not in hand
	_, err = a.HandIn(ctx, g.branchID, g.rider1, uniq("k"), app.HandInInput{Returned: 39900}, g.staff)
	noErr(t, err)
	_, err = a.ReturnFloat(ctx, g.branchID, g.rider1, uniq("k"), 49000, g.staff)
	noErr(t, err)
	mine, err = a.RiderMyCash(ctx, g.rider1)
	noErr(t, err)
	if len(mine) != 1 || mine[0].Held != 0 || mine[0].Float != 0 || mine[0].Short != 1000 {
		t.Fatalf("after hand-in: %+v; hand-worked nothing held, 500.00 − 490.00 = 10.00 short", mine)
	}
	other, err := a.RiderMyCash(ctx, g.rider2)
	noErr(t, err)
	if len(other) != 0 {
		t.Fatalf("rider2 holds nothing: %+v", other)
	}
	for _, o := range []*app.Order{c, d, e, f} {
		checked(t, "trip change end", o.ID)
	}
}
