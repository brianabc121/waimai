package app_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/pricing"
)

// 审查 1184f67（R14）第 1 批（docs/reviews/R14-1184f67.md 第 7.1 节）: the
// outside courier that comes for the bag (docs/COURIER_PICKUP_DESIGN.md §15,
// rules PS5, PS6, PS13 in docs/PRICING_CHECK.md, sample PS-S21 v0.3). Every
// amount here was worked out by hand there; never copy a number from the
// program's output into this file. Every step is checked.

// codWith books Lalamove (fee, paid as by says) for F 251.00 + 49.00 = 300.00
// cash on delivery, packed, and hands it over, the courier being paid cash.
func (p *psShop) codWith(t *testing.T, fee int64, by string, cash int64) *app.Order {
	t.Helper()
	ctx, a := context.Background(), mapsOn()
	o := p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1})
	if o.Totals.Total != 30000 || o.PaymentStatus != "unpaid" {
		t.Fatalf("%d %s; hand-worked 300.00 unpaid", o.Totals.Total, o.PaymentStatus)
	}
	in := lalamove("Rico 0917 555 0101", fee)
	in.FeeBy = by
	o, err := a.BookCourier(ctx, o.ID, in, p.staff)
	noErr(t, err)
	o = p.packed(t, o)
	checked(t, "PS-S21 v0.3 booked and packed", o.ID)
	o, err = a.HandCourier(ctx, o.ID, app.CourierHandInput{JobID: o.Courier.ID, Due: i64(30000), FeeCash: i64(cash), Fee: i64(fee), FeeBy: by}, p.staff)
	noErr(t, err)
	checked(t, "PS-S21 v0.3 handed over", o.ID)
	return o
}

type cashMoves struct{ takings, counter, fees, drawer, reference int64 }

func movesOf(r *app.Reconcile) cashMoves {
	return cashMoves{r.Total, r.Cash.Counter, r.Cash.CourierFee, r.Cash.Expected, r.Couriers.Fee}
}

func (c cashMoves) less(b cashMoves) cashMoves {
	return cashMoves{c.takings - b.takings, c.counter - b.counter, c.fees - b.fees, c.drawer - b.drawer, c.reference - b.reference}
}

// PS-S21 v0.3 (F17-8, brian 2027-01-01): a courier that comes back asks more
// than what it was paid in cash as it left; the store pays the difference out
// of the drawer that day. N: 300.00, 90.00 paid, 210.00 handed over (drawer
// +210.00); back, its fee 150.00 now: 150 − 90 = 60.00 more, the store hands
// it 300 + 60 = 360.00, the drawer 210 − 360 = −150.00 in all. P: it handed
// over the whole 300.00 (drawer +300.00), so its fee is what it was paid in
// cash, 0 (PS13); back, its 90.00 paid now: 300 + 90 = 390.00, the drawer
// −90.00 in all. P2, the same with nothing said of the fee (the open API):
// nothing more changes hands, the drawer 0. Q: called off on the way, its fee
// 120.00: 30.00 more, the drawer 210 − 330 = −120.00. R:
// a fee paid in the courier's app, 90.00 then 150.00: nothing of it is the
// drawer's. S: handed over by the open API with the fee 90.00 and not saying
// what was paid (drawer +300.00); back with the same 90.00 (the sheet's box
// left as it was): nothing more, the drawer 0; S2 the same, 150.00: 60.00
// more, the drawer −60.00.
func TestPricingSamplePSS21_CourierFeeMore(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	at := movesOf(reconToday(t, p.store))
	moved := func(what string, want cashMoves) {
		t.Helper()
		now := movesOf(reconToday(t, p.store))
		if got := now.less(at); got != want {
			t.Fatalf("%s: takings, counter, fees in cash, drawer, reference moved %+v; hand-worked %+v", what, got, want)
		}
		at = now
	}
	job := func(o *app.Order) (cash, back, more int64) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT fee_cash, fee_back, fee_more FROM courier_jobs WHERE order_id=$1`, o.ID).Scan(&cash, &back, &more))
		return
	}

	on := p.codWith(t, 9000, "store_cash", 9000)
	moved("N handed over", cashMoves{30000, 30000, 9000, 21000, 9000})
	nj := on.Courier.ID
	on, err := a.CourierFail(ctx, on.ID, app.CourierFailInput{JobID: nj, Code: "refused", Fee: i64(15000)}, p.staff)
	noErr(t, err)
	checked(t, "PS-S21 N back, 150.00 asked", on.ID)
	if c, b, m := job(on); c != 9000 || b != 0 || m != 6000 || on.PaymentStatus != "unpaid" {
		t.Fatalf("N back: paid %d, back %d, more %d, %s; hand-worked 90.00, 0, 60.00, unpaid", c, b, m, on.PaymentStatus)
	}
	if d := auditOf(t, on.ID, "courier.failed"); d["paid_back"] != float64(30000) || d["fee_more"] != float64(6000) || d["fee_back"] != nil ||
		d["fee"] != float64(15000) {
		t.Fatalf("N's audit %+v; 300.00 back to the courier, 60.00 more of its fee", d)
	}
	moved("N back", cashMoves{-30000, -30000, 6000, -36000, 6000})
	// the same tap again pays nothing more
	_, err = a.CourierFail(ctx, on.ID, app.CourierFailInput{JobID: nj, Code: "refused", Fee: i64(15000)}, p.staff)
	noErr(t, err)
	moved("N back, tapped again", cashMoves{})

	op := p.codWith(t, 9000, "store_cash", 0)
	moved("P handed over", cashMoves{30000, 30000, 0, 30000, 0})
	op, err = a.CourierFail(ctx, op.ID, app.CourierFailInput{JobID: op.Courier.ID, Code: "unreachable", Fee: i64(9000)}, p.staff)
	noErr(t, err)
	checked(t, "PS-S21 P back, paid its 90.00", op.ID)
	if c, b, m := job(op); c != 0 || b != 0 || m != 9000 {
		t.Fatalf("P back: paid %d, back %d, more %d; hand-worked 0, 0, 90.00", c, b, m)
	}
	moved("P back", cashMoves{-30000, -30000, 9000, -39000, 9000})

	op2 := p.codWith(t, 9000, "store_cash", 0)
	moved("P2 handed over", cashMoves{30000, 30000, 0, 30000, 0})
	op2, err = a.CourierFail(ctx, op2.ID, app.CourierFailInput{JobID: op2.Courier.ID, Code: "unreachable"}, p.staff)
	noErr(t, err)
	checked(t, "PS-S21 P2 back, nothing said of the fee", op2.ID)
	moved("P2 back", cashMoves{-30000, -30000, 0, -30000, 0})

	oq := p.codWith(t, 9000, "store_cash", 9000)
	moved("Q handed over", cashMoves{30000, 30000, 9000, 21000, 9000})
	oq, err = a.CourierCancel(ctx, oq.ID, i64(12000), "", p.staff, oq.Courier.ID)
	noErr(t, err)
	checked(t, "PS-S21 Q called off on the way", oq.ID)
	if d := auditOf(t, oq.ID, "courier.cancelled"); d["fee_more"] != float64(3000) || d["paid_back"] != float64(30000) {
		t.Fatalf("Q's audit %+v; 300.00 back, 30.00 more", d)
	}
	moved("Q called off", cashMoves{-30000, -30000, 3000, -33000, 3000})

	or := p.codWith(t, 9000, "store_app", 0)
	moved("R handed over", cashMoves{30000, 30000, 0, 30000, 9000})
	or, err = a.CourierFail(ctx, or.ID, app.CourierFailInput{JobID: or.Courier.ID, Code: "refused", Fee: i64(15000)}, p.staff)
	noErr(t, err)
	checked(t, "PS-S21 R back, its fee paid in the app", or.ID)
	moved("R back", cashMoves{-30000, -30000, 0, -30000, 6000})

	for _, c := range []struct {
		name      string
		fee, more int64
	}{{"S", 9000, 0}, {"S2", 15000, 6000}} {
		o := p.packed(t, p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1}))
		in := lalamove("Rico 0917 555 0101", 9000)
		in.Hand, in.Due = true, i64(30000)
		o, err = a.BookCourier(ctx, o.ID, in, p.staff)
		noErr(t, err)
		checked(t, "PS-S21 "+c.name+" handed over, not saying what was paid", o.ID)
		moved(c.name+" handed over", cashMoves{30000, 30000, 0, 30000, 9000})
		o, err = a.CourierFail(ctx, o.ID, app.CourierFailInput{JobID: o.Courier.ID, Code: "refused", Fee: i64(c.fee)}, p.staff)
		noErr(t, err)
		checked(t, "PS-S21 "+c.name+" back", o.ID)
		if paid, b, m := job(o); paid != 0 || b != 0 || m != c.more {
			t.Fatalf("%s back: paid %d, back %d, more %d; hand-worked 0, 0, %d", c.name, paid, b, m, c.more)
		}
		moved(c.name+" back", cashMoves{-30000, -30000, c.more, -30000 - c.more, c.fee - 9000})
	}
}

// N over midnight: handed over yesterday, back today. Yesterday's drawer
// keeps the 90.00 paid then (its 300.00 goes with the order, unpaid again,
// PS6), today's pays the 60.00 more.
func TestPricingSamplePSS21_CourierFeeMoreNextDay(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	b, err := a.BranchByID(ctx, p.branchID)
	noErr(t, err)
	loc, err := time.LoadLocation(b.Timezone)
	noErr(t, err)
	yesterday := time.Now().In(loc).AddDate(0, 0, -1).Format("2006-01-02")
	o := p.codWith(t, 9000, "store_cash", 9000)
	tamper(t, `UPDATE courier_jobs SET created_at = created_at - interval '1 day', handed_at = handed_at - interval '1 day' WHERE order_id=$1`, o.ID)
	tamper(t, `UPDATE orders SET paid_at = paid_at - interval '1 day' WHERE id=$1`, o.ID)
	day := func(d string) cashMoves {
		t.Helper()
		r, err := a.Reconciliation(ctx, p.branchID, nil, d, d)
		noErr(t, err)
		return movesOf(r)
	}
	if y := day(yesterday); y.fees != 9000 || y.drawer != 21000 {
		t.Fatalf("yesterday: fees in cash %d, drawer %d; hand-worked 90.00, 210.00", y.fees, y.drawer)
	}
	o, err = a.CourierFail(ctx, o.ID, app.CourierFailInput{JobID: o.Courier.ID, Code: "refused", Fee: i64(15000)}, p.staff)
	noErr(t, err)
	checked(t, "PS-S21 N back the day after", o.ID)
	if y := day(yesterday); y.fees != 9000 || y.drawer != -9000 {
		t.Fatalf("yesterday after: fees in cash %d, drawer %d; hand-worked 90.00, −90.00", y.fees, y.drawer)
	}
	if n := movesOf(reconToday(t, p.store)); n.fees != 6000 || n.drawer != -6000 {
		t.Fatalf("today: fees in cash %d, drawer %d; hand-worked 60.00, −60.00", n.fees, n.drawer)
	}
}

// The check over an order (PS13) says so when what was paid besides does not
// add up to the fee.
func TestCourierFeeMoreCheckReports(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	o := p.codWith(t, 9000, "store_cash", 9000)
	job := o.Courier.ID
	o, err := a.CourierFail(ctx, o.ID, app.CourierFailInput{JobID: job, Code: "refused", Fee: i64(15000)}, p.staff)
	noErr(t, err)
	checked(t, "back, 60.00 more", o.ID)
	for _, c := range []struct {
		more int64
		want string
	}{{5000, "was paid 9000 at the counter and 5000 more when it came back, its fee says 15000"},
		{0, "paid 9000 in cash, its fee says 15000, 0 more paid when it came back"}} {
		tamper(t, `UPDATE courier_jobs SET fee_more = $2 WHERE id = $1`, job, c.more)
		bad, err := a.CheckOrderMoney(ctx, o.ID)
		noErr(t, err)
		if !strings.Contains(strings.Join(bad, "\n"), c.want) {
			t.Fatalf("the check says %q; it has to say %q", bad, c.want)
		}
	}
	tamper(t, `UPDATE courier_jobs SET fee_more = 6000 WHERE id = $1`, job)
	checked(t, "as it was", o.ID)
}

// What a second desk says of a courier that differs from what is written
// down is never dropped with "done" (F17-5, F14-5, F14-2), and what a call
// leaves out stays as it is (B34…-8, F14-4).
func TestCourierSaidAgain(t *testing.T) {
	p := newPSShop(t)
	ctx, a := context.Background(), mapsOn()
	o := p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1})
	in := lalamove("Rico", 9000)
	in.FeeBy = "store_app"
	o, err := a.BookCourier(ctx, o.ID, in, p.staff)
	noErr(t, err)
	job := o.Courier.ID
	// the same again: nothing more; what the call leaves out is not compared
	_, err = a.BookCourier(ctx, o.ID, in, p.staff)
	noErr(t, err)
	_, err = a.BookCourier(ctx, o.ID, app.CourierInput{Service: "Lalamove", Rider: "Rico"}, p.staff)
	noErr(t, err)
	// another fee, who pays it, link: refused, with what is written down
	for _, c := range []app.CourierInput{
		{Service: "Lalamove", Rider: "Rico", Fee: i64(12000)},
		{Service: "Lalamove", Rider: "Rico", FeeBy: "store_cash"},
		{Service: "Lalamove", Rider: "Rico", TrackURL: "https://share.lalamove.com/y"},
	} {
		_, err = a.BookCourier(ctx, o.ID, c, p.staff)
		wantCode(t, err, "COURIER_ALREADY")
		if d := detailOf(t, err); d["service"] != "Lalamove" || d["fee"] != int64(9000) || d["fee_by"] != "store_app" || d["status"] != "booked" || d["by"] == "" {
			t.Fatalf("who has it: %+v", d)
		}
	}
	// only the driver: the fee, who pays it and the link stay
	o, err = a.EditCourier(ctx, o.ID, app.CourierEditInput{JobID: job, Rider: str("Ben 0918")}, p.staff)
	noErr(t, err)
	if c := o.Courier; c.Rider != "Ben 0918" || c.Fee != 9000 || c.FeeBy != "store_app" || c.Service != "Lalamove" || c.TrackURL != "https://share.lalamove.com/x" {
		t.Fatalf("the driver alone changed: %+v", c)
	}
	checked(t, "the driver alone written again", o.ID)

	// handed over with the fee as another desk showed it: not recorded
	o = p.packed(t, o)
	_, err = a.HandCourier(ctx, o.ID, app.CourierHandInput{JobID: job, Due: i64(30000), FeeCash: i64(9000), Fee: i64(9000), FeeBy: "store_cash"}, p.staff)
	wantCode(t, err, "COURIER_CHANGED")
	if d := detailOf(t, err); d["fee"] != int64(9000) || d["fee_by"] != "store_app" {
		t.Fatalf("the fee now: %+v", d)
	}
	checked(t, "not handed over, its fee is paid in the app", o.ID)
	o, err = a.HandCourier(ctx, o.ID, app.CourierHandInput{JobID: job, Due: i64(30000), FeeCash: i64(0), Fee: i64(9000), FeeBy: "store_app"}, p.staff)
	noErr(t, err)
	checked(t, "handed over, 300.00 in", o.ID)
	// the same again, and with nothing said: as the first time
	for _, h := range []app.CourierHandInput{{JobID: job, Due: i64(30000), FeeCash: i64(0)}, {JobID: job}} {
		_, err = a.HandCourier(ctx, o.ID, h, p.staff)
		noErr(t, err)
	}
	// with other amounts: refused, the first ones named
	_, err = a.HandCourier(ctx, o.ID, app.CourierHandInput{JobID: job, Due: i64(30000), FeeCash: i64(9000)}, p.staff)
	wantCode(t, err, "COURIER_HANDED")
	if d := detailOf(t, err); d["cash"] != int64(30000) || d["fee_cash"] != int64(0) || d["hand_over"] != int64(30000) {
		t.Fatalf("what was written down: %+v", d)
	}
	checked(t, "handed over once", o.ID)

	// not saying which courier, the call-off tapped twice: fine wherever the order is now (B34…-11)
	k := p.staffOrder(t, p.cbd(), 0, app.StaffLine{ItemID: p.f, Qty: 1})
	k, err = a.BookCourier(ctx, k.ID, lalamove("Ana", 7000), p.staff)
	noErr(t, err)
	for range 2 {
		k, err = a.CourierCancel(ctx, k.ID, i64(0), "", p.staff)
		noErr(t, err)
	}
	if k.Courier != nil || k.FulfillmentStatus != "none" {
		t.Fatalf("called off in the kitchen: %+v %s", k.Courier, k.FulfillmentStatus)
	}
	checked(t, "called off twice", k.ID)
}

// B34…-1, -7: a failed delivery with a courier booked to bring it again is
// closed: the courier goes with it, nothing waits for it at the counter, and
// it never went out: 店铺统计 · 送失败 counts the day's one that did (before:
// 2 went out).
func TestReviewR14B1ClosedWithACourierBooked(t *testing.T) {
	g := newGZShop(t, nil)
	ctx, a := context.Background(), mapsOn()
	o := g.readyAndOut(t, cashOrder(t, g, 0, app.StaffLine{ItemID: g.rice, Qty: 1}))
	o, err := a.StaffFail(ctx, o.ID, app.FailInput{Code: "unreachable"}, g.staff)
	noErr(t, err)
	o, err = a.BookCourier(ctx, o.ID, lalamove("Rico", 9000), g.staff)
	noErr(t, err)
	checked(t, "booked to bring it again", o.ID)
	o, err = a.CloseFailed(ctx, o.ID, app.CloseFailInput{Code: "unreachable", Fault: "customer", ExpectPaid: i64(0)}, g.staff)
	noErr(t, err)
	checked(t, "closed with the courier booked", o.ID)
	var left int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM courier_jobs WHERE order_id=$1 AND status <> 'cancelled'`, o.ID).Scan(&left))
	if left != 0 || o.AcceptanceStatus != "cancelled" || auditOf(t, o.ID, "order.closed_after_failed_delivery")["courier_cancelled"] != true {
		t.Fatalf("closed: %s, %d couriers left on it", o.AcceptanceStatus, left)
	}
	// another order's courier never came: it did not go out either
	k := cashOrder(t, g, 0, app.StaffLine{ItemID: g.rice, Qty: 1})
	grab := lalamove("Ana", 7000)
	grab.Service = "GrabExpress"
	k, err = a.BookCourier(ctx, k.ID, grab, g.staff)
	noErr(t, err)
	k, err = a.CourierCancel(ctx, k.ID, i64(0), "", g.staff, k.Courier.ID)
	noErr(t, err)
	checked(t, "never came", k.ID)
	stats := func(out, fails int) *app.StatsFailed {
		t.Helper()
		r, err := a.StoreFailedStats(ctx, nil, g.branchID, "today", "", "")
		noErr(t, err)
		if r.Out != out || r.Fails != fails {
			t.Fatalf("went out %d, failed %d; hand-worked %d and %d", r.Out, r.Fails, out, fails)
		}
		return r
	}
	stats(1, 1)
	// a third goes with the same service and comes back: the service took 1
	// out and failed 1, the one that never came is not counted
	m := cashOrder(t, g, 0, app.StaffLine{ItemID: g.rice, Qty: 1})
	m, err = a.ReadyAll(ctx, m.ID, 1, g.staff)
	noErr(t, err)
	in := lalamove("Leo", 6000)
	in.Service = "GrabExpress"
	m, err = a.HandToCourier(ctx, m.ID, in, g.staff)
	noErr(t, err)
	checked(t, "gone with GrabExpress", m.ID)
	m, err = a.CourierFail(ctx, m.ID, app.CourierFailInput{JobID: m.Courier.ID, Code: "refused"}, g.staff)
	noErr(t, err)
	checked(t, "back with GrabExpress", m.ID)
	i := slices.IndexFunc(stats(2, 2).Who, func(w app.StatsFailWho) bool { return w.Kind == "courier" && w.Name == "GrabExpress" })
	if i < 0 {
		t.Fatal("GrabExpress is not listed")
	}
	if w := stats(2, 2).Who[i]; w.Out != 1 || w.Fails != 1 {
		t.Fatalf("GrabExpress took %d out, %d failed; hand-worked 1 and 1", w.Out, w.Fails)
	}
}

// B34…-3, -4: the platform of an order the store delivers itself hears of an
// outside courier as it takes the bag, not as it is written down in the
// kitchen; again when its link changes on the way; and that nobody has the
// order when it is called off on the way.
func TestReviewR14B1PlatformHearsOfTheCourier(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	p := f.listen(t, "auto")
	f.storeDelivers(t)
	no := uniq("KN-")
	r, err := a.PushOrder(ctx, p, f.kfs9(no), nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	seen := lastCallback(callbacksOf(t, p.ID, 0))
	heard := func(step, want string) []cbRow {
		t.Helper()
		l := callbacksOf(t, p.ID, seen)
		if len(l) > 0 {
			seen = lastCallback(l)
		}
		if cbTypes(l) != want {
			t.Fatalf("%s: the platform heard %q, want %q", step, cbTypes(l), want)
		}
		checked(t, step, id)
		return l
	}
	// booked in the kitchen, its link typed after, never came
	in := lalamove("Rico", 9500)
	in.TrackURL = ""
	o, err := a.BookCourier(ctx, id, in, f.s.staff)
	noErr(t, err)
	o, err = a.EditCourier(ctx, id, app.CourierEditInput{JobID: o.Courier.ID, TrackURL: str("https://share.lalamove.com/a")}, f.s.staff)
	noErr(t, err)
	_, err = a.CourierCancel(ctx, id, i64(0), "", f.s.staff, o.Courier.ID)
	noErr(t, err)
	heard("booked and never came", "")
	o, err = a.BookCourier(ctx, id, in, f.s.staff)
	noErr(t, err)
	tamper(t, `UPDATE courier_jobs SET created_at = created_at - interval '20 minutes' WHERE id=$1`, o.Courier.ID)
	_, err = a.ReadyAll(ctx, id, 1, f.s.staff)
	noErr(t, err)
	seen = lastCallback(callbacksOf(t, p.ID, 0))
	o, err = a.HandCourier(ctx, id, app.CourierHandInput{JobID: o.Courier.ID}, f.s.staff)
	noErr(t, err)
	l := heard("handed over", "delivery.assigned delivery.picked_up")
	if l[0].data["rider_name"] != "Lalamove" || l[0].data["track_url"] != "" {
		t.Fatalf("told of the courier: %v", l[0].data)
	}
	r, err = a.PushedOrder(ctx, p, app.PushRef{No: no})
	noErr(t, err)
	if at := r.Delivery.AssignedAt; at == nil || time.Since(*at) > 5*time.Minute {
		t.Fatalf("assigned at %v; as it was handed over, not 20 minutes before", at)
	}
	o, err = a.EditCourier(ctx, id, app.CourierEditInput{JobID: o.Courier.ID, TrackURL: str("https://share.lalamove.com/b")}, f.s.staff)
	noErr(t, err)
	if l = heard("its link came on the way", "delivery.assigned"); l[0].data["track_url"] != "https://share.lalamove.com/b" {
		t.Fatalf("told of the link: %v", l[0].data)
	}
	// the driver alone is not the platform's to know
	o, err = a.EditCourier(ctx, id, app.CourierEditInput{JobID: o.Courier.ID, Rider: str("Ben")}, f.s.staff)
	noErr(t, err)
	heard("another driver", "")
	_, err = a.CourierCancel(ctx, id, i64(0), "", f.s.staff, o.Courier.ID)
	noErr(t, err)
	heard("called off on the way", "delivery.unassigned")
}

// B34…-10: a merchant's own rate runs out; the goods ask more in one of its
// countries and the services in the other. Each is said of its own country,
// not both of both.
// By hand: 1% of its own runs out; in Portugal the goods ask 2%, the services
// 1%; in Finland the goods 1%, the services 2%.
func TestReviewR14B1RateOfEachKindAndCountry(t *testing.T) {
	s := plainFeeStore(t, nil)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	_, err := a.CreateBranch(ctx, admin, s.merchantID, app.BranchInput{Name: "Second", Slug: uniq("b")})
	noErr(t, err)
	tamper(t, `UPDATE branches SET country_code = CASE WHEN id = $1 THEN 'PT' ELSE 'FI' END WHERE merchant_id = $2`, s.branchID, s.merchantID)
	for _, r := range []struct {
		country, kind string
		bp            int
	}{{"PT", "goods", 200}, {"PT", "service", 100}, {"FI", "goods", 100}, {"FI", "service", 200}} {
		_, err := a.SaveFeeRate(ctx, admin, uniq("rate"), app.FeeRateInput{Scope: "country", Country: r.country, Kinds: []string{r.kind}, Source: "mall",
			RateBP: bps(r.bp)})
		noErr(t, err)
	}
	notes := feeTexts(t)
	_, err = a.SaveFeeRate(ctx, admin, uniq("rate"), app.FeeRateInput{Scope: "merchant", MerchantID: s.merchantID, Kinds: []string{"goods", "service"},
		Source: "mall", RateBP: bps(100), EndsAt: inDays(90)})
	noErr(t, err)
	_, err = a.FeeRateNotes(ctx)
	noErr(t, err)
	feeNotesSent(t)
	clear(notes)
	tamper(t, `UPDATE fee_rates SET starts_at = starts_at - interval '84 days', ends_at = ends_at - interval '84 days' WHERE merchant_id = $1`, s.merchantID)
	_, err = a.FeeRateNotes(ctx)
	noErr(t, err)
	feeNotesSent(t)
	all := notes[s.branchID]
	said := func(country, kind, not string) bool {
		for _, n := range all {
			if strings.Contains(n, country+"的店") && strings.Contains(n, kind) && strings.Contains(n, "2%") && !strings.Contains(n, not) {
				return true
			}
		}
		return false
	}
	if len(all) != 2 || !said("葡萄牙", "商品订单", "服务订单") || !said("芬兰", "服务订单", "商品订单") {
		t.Fatalf("2%% of the goods in Portugal and of the services in Finland: %q", all)
	}
}

// B58…-2: a member of a group order paid by transfer, the run called off
// before the store looked at it: the order cannot be deleted until the store
// says whether the 255.00 arrived. It did: 255.00 is owed back, and the order
// is not deleted until it is given back.
func TestReviewR14B1NotDeletedWithATransferWaiting(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	gc := r.payCode(t)
	dID, phone := customer(t)
	run := r.drop(t, func(in *app.GroupRunIn) { in.Pay = "first"; in.Fee = 1500 })
	// D 150.00 + 90.00 + 15.00 = 255.00 (SJ-S9)
	o := r.place(t, run, phone, runLine(r.rice, 1), runLine(r.tea, 1))
	if o.Due != 25500 {
		t.Fatalf("D owes %d; hand-worked 255.00", o.Due)
	}
	tok := r.token
	_, err := a.ClaimRunPay(ctx, tok, dID, app.RunPayIn{ChannelID: gc, ProofID: proof(t, tok, dID), Ref: "GC-9", Amount: i64(25500)})
	noErr(t, err)
	_, err = a.CancelGroupRun(ctx, r.branchID, run.ID, r.owner, "下雨")
	noErr(t, err)
	checked(t, "called off, the transfer waits", o.ID)
	why := func(want string) {
		t.Helper()
		_, err := a.DeleteOrder(ctx, o.ID, 0, "拼单取消了", r.staff)
		wantCode(t, err, "ORDER_DELETE")
		if d := detailOf(t, err); d["why"] != want {
			t.Fatalf("not deleted: %v, want %s", d, want)
		}
	}
	why("transfer")
	_, err = a.DecideRunPay(ctx, r.branchID, run.ID, o.ID, payWord(t, o.ID, true), r.owner)
	noErr(t, err)
	checked(t, "called off, the transfer seen", o.ID)
	why("owed")
}

// B34…-5: a shipment with an outside courier booked for its boxes is not sent
// by another way as well.
func TestReviewR14B1ShipmentWithACourierBooked(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	at := m(500, 500)
	_, err := a.SaveLocation(ctx, s.branchID, app.LocationInput{Lat: at[0], Lng: at[1], Address: "1 Ongpin St"})
	noErr(t, err)
	_, err = a.SaveZoneMode(ctx, s.branchID, app.ZoneModeInput{ZoneMode: "map", ZoneToleranceM: 0})
	noErr(t, err)
	_, err = a.SaveZone(ctx, s.branchID, s.zoneID, app.ZoneInput{Name: "Quezon", Fee: 15000, Active: true, Polygon: box(0, 0, 3000, 3000)})
	noErr(t, err)
	c := s.join(t, "Eve")
	p := s.stored(t, c, 1500, 0, 0)
	home := m(1000, 1000)
	placed, err := a.StaffRequestPacking(ctx, s.branchID, c.memberID, app.PackRequest{ParcelIDs: []int64{p}, LineID: s.air,
		How: "delivery", Address: "Quezon City", Lat: &home[0], Lng: &home[1]}, s.staff)
	noErr(t, err)
	o, err := a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 1500, L: 20, W: 20, H: 20}}}, s.staff)
	noErr(t, err)
	o, err = a.RecordParcelPay(ctx, s.branchID, o.ID, app.ParcelStaffPay{Type: "cash"}, s.staff)
	noErr(t, err)
	o = s.ship(t, o, s.air)
	checked(t, "the boxes in", o.ID)
	o, err = a.BookCourier(ctx, o.ID, lalamove("Rico", 9000), s.staff)
	noErr(t, err)
	_, err = a.SendByCourier(ctx, s.branchID, o.ID, app.LastMileInput{No: uniq("LBC")}, s.staff)
	wantCode(t, err, "HAS_COURIER")
	_, err = a.CourierCancel(ctx, o.ID, i64(0), "", s.staff, o.Courier.ID)
	noErr(t, err)
	o, err = a.SendByCourier(ctx, s.branchID, o.ID, app.LastMileInput{No: uniq("LBC")}, s.staff)
	noErr(t, err)
	checked(t, "sent on by a parcel service", o.ID)
}

// KC-S40 (F05a…-4, the same key after the document was voided): a write-off
// whose answer was lost was undone on another desk; sent again from its
// draft, it is not said to be in the books.
//
//	milk 10,000 ml for 950.00 (95.00 a litre)
//	2,000 ml written off: 190.00 out, 8,000 ml / 760.00 left; undone: 10,000 / 950.00
//	the same again with the same key: refused, voided; the books stay 10,000 / 950.00
//	with a new key: BS- again, 8,000 / 760.00
//
// A receipt corrected since: the same again names the one standing for it.
//
//	milk 10,000 ml for 950.00 (RK-1), corrected to 900.00 (RK-2), then to 940.00 (RK-3)
//	RK-1's key again: refused, RK-3 named; the books stay 10,000 ml for 940.00
func TestStockSampleKCS40_SentAgainAfterVoided(t *testing.T) {
	b := buying(t)
	s := b.stockStore
	ctx, a := context.Background(), testApp
	milk := s.ids["milk"]
	receipt := func(amount int64) app.ReceiptInput {
		return app.ReceiptInput{SupplierName: "乳业", Lines: []app.ReceiptLineInput{{StockItemID: milk, UnitQty: 10000 * milli, Amount: &amount}}}
	}
	at := func(step string, ml, value int64) {
		t.Helper()
		if q, v := s.level(t, "milk"); q != ml*milli || v != value {
			t.Fatalf("KC-S40 %s: %d for %d, hand-worked %d ml for %d", step, q, v, ml, value)
		}
	}
	gone := func(step string, err error, no, now any) {
		t.Helper()
		wantCode(t, err, "STOCK_DOC_SENT")
		if d := details(t, err); d["voided"] != true || d["no"] != no || d["now_no"] != now || d["same_goods"] != false || d["same_books"] != false {
			t.Fatalf("KC-S40 %s: %+v; want %v voided, %v now", step, d, no, now)
		}
	}
	rkey := uniq("r")
	rk1, err := a.PostReceipt(ctx, b.owner, b.branchID, receipt(95000), rkey, b.oa)
	noErr(t, err)
	at("in", 10000, 95000)

	waste := app.WasteInput{ReasonID: s.wasteReason(t, "botched"), Lines: []app.WasteLineInput{{StockItemID: milk, UnitQty: 2000 * milli}}}
	key := uniq("w")
	w, err := a.CreateWaste(ctx, b.owner, b.branchID, waste, key, b.oa)
	noErr(t, err)
	at("written off", 8000, 76000)
	_, err = a.UndoWaste(ctx, b.owner, b.branchID, w.ID, b.oa)
	noErr(t, err)
	at("undone", 10000, 95000)
	_, err = a.CreateWaste(ctx, b.owner, b.branchID, waste, key, b.oa)
	gone("the write-off again", err, w.No, nil)
	at("the write-off again", 10000, 95000)
	w2, err := a.CreateWaste(ctx, b.owner, b.branchID, waste, uniq("w"), b.oa)
	noErr(t, err)
	at("the write-off with a new key", 8000, 76000)
	_, err = a.UndoWaste(ctx, b.owner, b.branchID, w2.ID, b.oa)
	noErr(t, err)

	rk2, err := a.CorrectReceipt(ctx, b.owner, b.branchID, rk1.ID, receipt(90000), uniq("f"), b.oa)
	noErr(t, err)
	_, err = a.PostReceipt(ctx, b.owner, b.branchID, receipt(95000), rkey, b.oa)
	gone("RK-1 again", err, rk1.No, rk2.No)
	rk3, err := a.CorrectReceipt(ctx, b.owner, b.branchID, rk2.ID, receipt(94000), uniq("f"), b.oa)
	noErr(t, err)
	_, err = a.PostReceipt(ctx, b.owner, b.branchID, receipt(95000), rkey, b.oa)
	gone("RK-1 again, corrected twice", err, rk1.No, rk3.No)
	at("corrected twice", 10000, 94000)
	b.books(t, "KC-S40")
	s.clean(t, "KC-S40")
}

// B-S110 (W80, W83; B50a…-2, docs/LISTING_ADS_DESIGN.md TG95): the 推广金 of
// an account closed since, a top-up taken back while the platform's request
// for it waits: the request asks for what is left, and goes when nothing is.
//
//	two people, each: ₱200.00 from …2468 (A) and ₱100.00 from …1357 (B)
//	  confirmed: 300.00; asked back and paid: 0, out 300.00; the account is
//	  closed; the bank returns the payment: 300.00, asked back for them at
//	  once, to B's account
//	first: A is taken back: 100.00 left, the request asks for ₱100.00; paid: 0
//	second: 100.00 of it is sent: 200.00, asked back; A is taken back: 0
//	  left, the request is turned down with why, nothing waits
func TestBalanceSampleTgcClosedTopupRevoked(t *testing.T) {
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	acc := feePayAccount(t)
	day := time.Now().In(time.FixedZone("PHT", 8*3600)).Format("2006-01-02")
	asked := func(me int64) []*app.TgcRefund {
		t.Helper()
		l, err := a.AdminTgcRefunds(ctx, "asked", me, 0)
		noErr(t, err)
		return l.Refunds
	}
	pay := func(id, amount int64, note string) {
		t.Helper()
		_, err := a.PayTgcRefund(ctx, admin, id, app.TgRefundPay{Amount: amount, PaidOn: day, TransferRef: uniq("GC-"), Note: note}, uniq("p"))
		noErr(t, err)
	}
	// closed with 300.00 back, asked back for them
	closed := func(who string) (me, topupA int64, r *app.TgcRefund) {
		t.Helper()
		me, _ = customer(t)
		p1 := tgcSay(t, me, acc.ID, 20000, "A1B2")
		_, err := a.ConfirmTgcTopup(ctx, admin, p1.ID, 0, "", false, uniq("c"))
		noErr(t, err)
		at := time.Now().Add(-time.Hour)
		p2, err := a.SubmitTgcTopup(ctx, me, uniq("tgc"), app.TgcTopupInput{Amount: 10000, AccountID: acc.ID, PaidAt: &at, RefTail: "C3D4",
			Payer: "Maya 0918-777-1357", ProofID: tgcShot(t, me, nil)})
		noErr(t, err)
		_, err = a.ConfirmTgcTopup(ctx, admin, p2.ID, 0, "", false, uniq("c"))
		noErr(t, err)
		tgc(t, "B-S110 "+who+" in", me, tgcAccts{Balance: 30000, Paid: -30000})
		f, err := a.AskTgcRefund(ctx, me, uniq("f"), app.TgcRefundAsk{Currency: "PHP"})
		noErr(t, err)
		pay(f.ID, 0, "")
		tgc(t, "B-S110 "+who+" paid back", me, tgcAccts{Paid: -30000, Out: 30000})
		noErr(t, a.CloseAccount(ctx, me, "注销"))
		_, err = a.RevokeTgcRefund(ctx, admin, f.ID, "银行退回来了", uniq("v"))
		noErr(t, err)
		tgc(t, "B-S110 "+who+" the bank returned it", me, tgcAccts{Balance: 30000, Paid: -30000})
		l := asked(me)
		if len(l) != 1 || l[0].Amount != 30000 || l[0].TopupID != p2.ID {
			t.Fatalf("B-S110 %s asked back: %+v; hand-worked 300.00 to B's account", who, l)
		}
		return me, p1.ID, l[0]
	}

	me, topupA, r := closed("first")
	_, err := a.RevokeTgcTopup(ctx, admin, topupA, "截图是假的", uniq("v"))
	noErr(t, err)
	tgc(t, "B-S110 first A taken back", me, tgcAccts{Balance: 10000, Paid: -10000})
	if l := asked(me); len(l) != 1 || l[0].ID != r.ID || l[0].Amount != 10000 {
		t.Fatalf("B-S110 first: %+v asked; hand-worked 100.00 by the same request", l)
	}
	walletClean(t)
	pay(r.ID, 0, "")
	tgc(t, "B-S110 first at the end", me, tgcAccts{Paid: -10000, Out: 10000})

	me, topupA, r = closed("second")
	pay(r.ID, 10000, "分两次转")
	tgc(t, "B-S110 second 100.00 sent", me, tgcAccts{Balance: 20000, Paid: -30000, Out: 10000})
	l := asked(me)
	if len(l) != 1 || l[0].Amount != 20000 {
		t.Fatalf("B-S110 second: %+v asked; hand-worked 200.00", l)
	}
	_, err = a.RevokeTgcTopup(ctx, admin, topupA, "截图是假的", uniq("v"))
	noErr(t, err)
	tgc(t, "B-S110 second A taken back", me, tgcAccts{Paid: -10000, Out: 10000})
	if n := asked(me); len(n) != 0 {
		t.Fatalf("B-S110 second: still asked %+v; nothing is left", n)
	}
	var status, note string
	noErr(t, a.DB.QueryRow(ctx, `SELECT status, decide_note FROM tgc_refunds WHERE id=$1`, l[0].ID).Scan(&status, &note))
	if status != "rejected" || !strings.Contains(note, "没有可以退的") {
		t.Fatalf("B-S110 second: the request is %s, %q", status, note)
	}
	var got []string
	for _, j := range tgcJournals(t, me) {
		got = append(got, fmt.Sprintf("%s %d %d", j.Kind, j.Balance, j.After))
	}
	if want := []string{"tgc_pay 20000 20000", "tgc_pay 10000 30000", "tgc_refund -30000 0", "tgc_refund_revoke 30000 30000", "tgc_refund -10000 20000",
		"tgc_pay_revoke -20000 0"}; !slices.Equal(got, want) {
		t.Fatalf("B-S110 second: the journals %q, want %q", got, want)
	}
	walletClean(t)
}
