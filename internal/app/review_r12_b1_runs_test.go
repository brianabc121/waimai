package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The review of the new code at main d70f746 (R12), batch 1: a 商家拼单
// changed, called off or left at the place while something else happens to
// its orders, and the transfers of one paid first. Every number is worked
// by hand (docs/PRICING_CHECK.md §4); each test failed before its fix.

// reconToday is the store's takings of today.
func (r *runShop) reconToday(t *testing.T) *app.Reconcile {
	t.Helper()
	return (&gzShop{pickShop: &pickShop{store: r.store}}).recon(t)
}

// B43-1 (SJ12, SJ35, SJ38): the store changes a run while an order of it is
// being placed. The order was 150.00 + 10.00 = 160.00 for 3 hours from now:
// the new fee waits for it and is refused (someone ordered), the new time
// moves it too. A run changed between the quote and the order: the new time,
// or the new way of paying, is confirmed again, though no amount moved.
func TestReviewR12B1RunChangedWhileOrdering(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	other := otherConn(t)
	// change runs fn while an order of run is about to be written, and
	// answers the order and what fn said
	change := func(run *app.GroupRun, fn func() error) (*app.Order, error) {
		t.Helper()
		_, phone := customer(t)
		q, err := r.runQuote(t, run, phone, nil, runLine(r.rice, 1))
		noErr(t, err)
		if q.Totals.Total != 16000 {
			t.Fatalf("quoted %d; by hand 150.00 + 10.00 = 160.00", q.Totals.Total)
		}
		tx, err := other.Begin(ctx)
		noErr(t, err)
		defer func() { _ = tx.Rollback(ctx) }()
		// the order stops where it takes its number, after the run was read
		_, err = tx.Exec(ctx, `LOCK TABLE order_counters IN EXCLUSIVE MODE`)
		noErr(t, err)
		type placed struct {
			p   *app.PlacedOrder
			err error
		}
		pc, fc := make(chan placed, 1), make(chan error, 1)
		go func() {
			p, err := a.PlaceOrder(ctx, r.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
			pc <- placed{p, err}
		}()
		lockWaiters(t, 1)
		go func() { fc <- fn() }()
		var ferr error
		done := false
		select {
		case ferr = <-fc: // it did not wait
			done = true
		case <-time.After(500 * time.Millisecond):
		}
		noErr(t, tx.Rollback(ctx))
		p := <-pc
		noErr(t, p.err)
		if !done {
			ferr = <-fc
		}
		o, err := a.OrderByToken(ctx, p.p.AccessToken)
		noErr(t, err)
		return o, ferr
	}

	in := app.GroupRunIn{Mode: "drop", PlaceName: "Ayala Tower One", PlaceLine: "Ayala Ave, Makati", PlaceLat: &r.lat, PlaceLng: &r.lng,
		PlaceShelf: "一楼大堂前台左边", ServeAt: r.serve, Fee: 2000}
	run := r.drop(t, nil)
	o, err := change(run, func() error {
		_, err := a.EditGroupRun(ctx, r.branchID, run.ID, r.owner, in)
		return err
	})
	wantCode(t, err, "RUN_LOCKED")
	got, err := a.StoreGroupRun(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	if got.Fee != 1000 || o.Totals.DeliveryFee != 1000 || o.Totals.Total != 16000 {
		t.Fatalf("the run's fee %d, the order's %d of %d; by hand 10.00, 10.00 of 160.00", got.Fee, o.Totals.DeliveryFee, o.Totals.Total)
	}
	checked(t, "placed while the fee was being changed", o.ID)

	later := r.serve.Add(90 * time.Minute)
	run2 := r.drop(t, func(in *app.GroupRunIn) { in.ServeAt = r.serve.Add(time.Hour) })
	o, err = change(run2, func() error {
		_, err := a.PostponeGroupRun(ctx, r.branchID, run2.ID, r.owner, later)
		return err
	})
	noErr(t, err)
	o = mustOrder(t, o.ID)
	if o.ScheduledFor == nil || !o.ScheduledFor.Equal(later) {
		t.Fatalf("placed while the run was put off: for %v, the run is for %v", o.ScheduledFor, later)
	}
	checked(t, "placed while the run was put off", o.ID)

	// quoted, then changed: confirmed again
	r.payCode(t)
	for _, c := range []struct {
		what string
		fn   func(id int64) error
	}{
		{"put off", func(id int64) error {
			_, err := a.PostponeGroupRun(ctx, r.branchID, id, r.owner, r.serve.Add(5*time.Hour))
			return err
		}},
		{"paid first now", func(id int64) error {
			x := in
			x.Fee, x.Pay, x.ServeAt = 1000, "first", r.serve.Add(4*time.Hour)
			_, err := a.EditGroupRun(ctx, r.branchID, id, r.owner, x)
			return err
		}},
	} {
		run := r.drop(t, func(in *app.GroupRunIn) { in.ServeAt = r.serve.Add(4 * time.Hour) })
		_, phone := customer(t)
		q, err := r.runQuote(t, run, phone, nil, runLine(r.rice, 1))
		noErr(t, err)
		noErr(t, c.fn(run.ID))
		if _, err = r.order(t, q, phone, false, nil); err == nil {
			t.Fatalf("%s after the quote: ordered as it was", c.what)
		}
		wantCode(t, err, "QUOTE_CHANGED")
		_, err = a.CancelGroupRun(ctx, r.branchID, run.ID, r.owner, "下一个")
		noErr(t, err)
	}
}

// B43-2 (SJ37): a closed run called off, and the closing of its orders cut
// short after the first: the clock closes the other two, E's 160.00 of
// balance goes back. One that could not be closed is tried again after 10
// minutes, not never.
func TestReviewR12B1RunCalledOffHalfway(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	eID, ePhone := customer(t)
	pre, err := r.placeAs(t, ePhone, "pickup", []app.QuoteLineInput{runLine(r.noodles, 2)}, false, nil)
	noErr(t, err)
	pre = finishPickup(t, pre, r.staff)
	_, _, err = a.Refund(ctx, pre.ID, app.RefundInput{Lines: refundLines(itemByName(pre, "牛肉面").ID, 2), Reason: "凉了", ToCredit: true,
		Amount: i64(30000), Consent: "in_person", IdemKey: uniq("i")}, r.staff)
	noErr(t, err)
	run := r.drop(t, nil)
	_, dPhone := customer(t)
	_, fPhone := customer(t)
	od := r.place(t, run, dPhone, runLine(r.rice, 1))
	q, err := r.runQuote(t, run, ePhone, nil, runLine(r.rice, 1))
	noErr(t, err)
	oe, err := r.order(t, q, ePhone, true, i64(16000))
	noErr(t, err)
	of := r.place(t, run, fPhone, runLine(r.rice, 1))
	_, err = a.CloseGroupRunNow(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	if e := creditAt(t, eID, r.branchID); e != 14000 {
		t.Fatalf("E holds %d; by hand 300.00 − 160.00 = 140.00", e)
	}
	// called off: said so, D's order closed, then the server went away
	_, err = a.DB.Exec(ctx, `UPDATE group_runs SET status='cancelled', end_reason='厨房停电', ended_at=now() WHERE id=$1`, run.ID)
	noErr(t, err)
	_, err = a.CloseForTest(ctx, od.ID, "拼单取消：厨房停电", r.staff)
	noErr(t, err)
	_, err = a.RunGroupRunClock(ctx)
	noErr(t, err)
	for _, o := range []*app.Order{oe, of} {
		if st, why := orderState(t, o.ID); st != "cancelled" || why != "拼单取消：厨房停电" {
			t.Fatalf("order %d after the clock: %s %q", o.RunNo, st, why)
		}
		checked(t, "closed by the clock", o.ID)
	}
	if e := creditAt(t, eID, r.branchID); e != 30000 {
		t.Fatalf("E after: %d; by hand 140.00 + 160.00 = 300.00", e)
	}
	walletClean(t)
	// one that could not be closed so many minutes ago
	again := func(stuckMinutes int) string {
		t.Helper()
		_, phone := customer(t)
		run := r.drop(t, func(in *app.GroupRunIn) { in.ServeAt = r.serve.Add(time.Duration(stuckMinutes) * time.Minute) })
		o := r.place(t, run, phone, runLine(r.rice, 1))
		_, err := a.CloseGroupRunNow(ctx, r.branchID, run.ID, r.owner)
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `UPDATE group_runs SET status='cancelled', end_reason='停电', ended_at=now() WHERE id=$1`, run.ID)
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `INSERT INTO audit_logs (branch_id, order_id, actor_type, action, created_at)
			VALUES ($1, $2, 'system', 'group_run.stuck', now() - make_interval(mins => $3))`, r.branchID, o.ID, stuckMinutes)
		noErr(t, err)
		_, err = a.RunGroupRunClock(ctx)
		noErr(t, err)
		st, _ := orderState(t, o.ID)
		return st
	}
	if st := again(3); st != "accepted" {
		t.Fatalf("tried 3 minutes ago: %s, not again yet", st)
	}
	if st := again(11); st != "cancelled" {
		t.Fatalf("tried 11 minutes ago: %s, again", st)
	}
}

// The store ends a run by hand in the second the clock looks: both read that
// B's order is still to be answered, and wait for it. One accepts it; the
// other finds it accepted and leaves it. It took it for the order of a run
// that is off and cancelled it, 160.00 the store and the customer both
// thought was coming.
func TestReviewR12B1RunClosedTwiceAtOnce(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	run := r.drop(t, nil)
	_, aPhone := customer(t)
	_, bPhone := customer(t)
	oa := r.place(t, run, aPhone, runLine(r.rice, 1))
	ob := r.place(t, run, bPhone, runLine(r.rice, 1))
	tx, err := otherConn(t).Begin(ctx)
	noErr(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SELECT 1 FROM orders WHERE id=$1 FOR UPDATE`, ob.ID)
	noErr(t, err)
	byHand, byClock := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := a.CloseGroupRunNow(ctx, r.branchID, run.ID, r.owner)
		byHand <- err
	}()
	lockWaiters(t, 1)
	go func() {
		_, err := a.RunGroupRunClock(ctx)
		byClock <- err
	}()
	lockWaiters(t, 2)
	noErr(t, tx.Rollback(ctx))
	noErr(t, <-byHand)
	noErr(t, <-byClock)
	for _, o := range []*app.Order{oa, ob} {
		if st, why := orderState(t, o.ID); st != "accepted" {
			t.Fatalf("order %d of a run closed by hand and by the clock at once: %s %q", o.RunNo, st, why)
		}
		if o.Totals.Total != 16000 {
			t.Fatalf("order %d: %d; by hand 150.00 + 10.00 = 160.00", o.RunNo, o.Totals.Total)
		}
		checked(t, "closed twice at once", o.ID)
	}
}

// SJ-S9 (SJ45, SJ47, P6; review d70f746 B43-3): a transfer the store had not
// looked at when its order closed. 15.00 of delivery each. D 150.00 + 90.00
// + 15.00 = 255.00 by GCash; E 180.00 + 15.00 = 195.00, 50.00 of it of the
// balance, 145.00 by GCash; F 150.00 + 15.00 = 165.00 by GCash, which never
// came; G the same, and cancels it. The store calls the run off: E's 50.00
// is back in the balance. The store then looks at the transfers: D's and E's
// came, so 255.00 and 145.00 are to be given back, 400.00 in all, and none of
// it is takings; F's did not come, nothing to give back; G's came, 165.00.
func TestPricingSampleSJS9_TransferOfAClosedOrder(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	gc := r.payCode(t)
	dID, dPhone := customer(t)
	eID, ePhone := customer(t)
	fID, fPhone := customer(t)
	gID, gPhone := customer(t)
	pre, err := r.placeAs(t, ePhone, "pickup", []app.QuoteLineInput{runLine(r.tea, 1)}, false, nil)
	noErr(t, err)
	pre = finishPickup(t, pre, r.staff)
	_, _, err = a.Refund(ctx, pre.ID, app.RefundInput{Lines: refundLines(itemByName(pre, "珍珠奶茶").ID, 1), Reason: "洒了", ToCredit: true,
		Amount: i64(5000), Consent: "in_person", IdemKey: uniq("i")}, r.staff)
	noErr(t, err)
	run := r.drop(t, func(in *app.GroupRunIn) { in.Pay, in.Fee = "first", 1500 })
	before := r.reconToday(t)

	place := func(who, phone string, customer, total, credit int64, lines ...app.QuoteLineInput) *app.Order {
		t.Helper()
		q, err := r.runQuote(t, run, phone, nil, lines...)
		noErr(t, err)
		var expect *int64
		if credit > 0 {
			expect = i64(credit)
		}
		o, err := r.order(t, q, phone, credit > 0, expect)
		noErr(t, err)
		if o.Totals.Total != total || o.CreditPaid != credit || o.Due != total-credit {
			t.Fatalf("SJ-S9 %s: %d, %d of the balance, %d due; by hand %d, %d, %d", who, o.Totals.Total, o.CreditPaid, o.Due, total, credit, total-credit)
		}
		tok := r.token
		_, err = a.ClaimRunPay(ctx, tok, customer, app.RunPayIn{ChannelID: gc, ProofID: proof(t, tok, customer), Ref: "GC-" + who, Amount: i64(total - credit)})
		noErr(t, err)
		checked(t, "SJ-S9 "+who+" sent", o.ID)
		return o
	}
	od := place("D", dPhone, dID, 25500, 0, runLine(r.rice, 1), runLine(r.tea, 1))
	oe := place("E", ePhone, eID, 19500, 5000, runLine(r.noodles, 1))
	of := place("F", fPhone, fID, 16500, 0, runLine(r.rice, 1))
	og := place("G", gPhone, gID, 16500, 0, runLine(r.rice, 1))
	_, err = a.CustomerCancel(ctx, r.token)
	noErr(t, err)
	_, err = a.CancelGroupRun(ctx, r.branchID, run.ID, r.owner, "厨房停电")
	noErr(t, err)
	for _, o := range []*app.Order{od, oe, of, og} {
		if st, _ := orderState(t, o.ID); st != "rejected" && st != "cancelled" {
			t.Fatalf("order %d after the run is off: %s", o.ID, st)
		}
		checked(t, "SJ-S9 off, the transfer waits", o.ID)
	}
	if e := creditAt(t, eID, r.branchID); e != 5000 {
		t.Fatalf("SJ-S9 E's balance %d; by hand 50.00 back", e)
	}
	walletClean(t)
	// the list still has them to look at
	rows, err := a.GroupRunOrders(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	for _, x := range rows {
		if x.Claim == nil || x.Claim.Status != "submitted" {
			t.Fatalf("the list of the run that is off: %s", toJSON(t, x))
		}
	}

	for _, c := range []struct {
		who  string
		o    *app.Order
		came bool
		owed int64
	}{{"D", od, true, 25500}, {"E", oe, true, 14500}, {"F", of, false, 0}, {"G", og, true, 16500}} {
		st, why := orderState(t, c.o.ID)
		o, err := a.DecideRunPay(ctx, r.branchID, run.ID, c.o.ID, payWord(t, c.o.ID, c.came), r.owner)
		noErr(t, err)
		if st2, why2 := orderState(t, c.o.ID); st2 != st || why2 != why {
			t.Fatalf("SJ-S9 %s looked at: %s %q, was %s %q", c.who, st2, why2, st, why)
		}
		if o.Overpaid != c.owed || o.OverpaidOwed != c.owed || o.OverpaidOpen != c.came {
			t.Fatalf("SJ-S9 %s: %d over, %d owed, open %v; by hand %d to give back", c.who, o.Overpaid, o.OverpaidOwed, o.OverpaidOpen, c.owed)
		}
		checked(t, "SJ-S9 "+c.who+" looked at", c.o.ID)
		_, err = a.DecideRunPay(ctx, r.branchID, run.ID, c.o.ID, payWord(t, c.o.ID, true), r.owner)
		wantCode(t, err, "INVALID_STATE")
	}
	walletClean(t)
	if e := creditAt(t, eID, r.branchID); e != 5000 {
		t.Fatalf("SJ-S9 E's balance after: %d; by hand 50.00", e)
	}
	if title, _ := toldOf(t, dID, "run_paid_closed"); title == "" {
		t.Fatal("SJ-S9 D is not told the money came and goes back")
	}
	if title, _ := toldOf(t, fID, "run_pay_refused"); title == "" {
		t.Fatal("SJ-S9 F is not told nothing came")
	}
	after := r.reconToday(t)
	if after.Total != before.Total || after.Cash.Expected != before.Cash.Expected || after.Overpaid.Owed != before.Overpaid.Owed+56500 {
		t.Fatalf("SJ-S9 the day: takings %d → %d, drawer %d → %d, to give back %d → %d; by hand +0, +0, +255.00 + 145.00 + 165.00 = 565.00",
			before.Total, after.Total, before.Cash.Expected, after.Cash.Expected, before.Overpaid.Owed, after.Overpaid.Owed)
	}
	// given back the way it came: nothing left
	o, err := a.RefundOverpaid(ctx, od.ID, app.OverpaidInput{IdemKey: uniq("k")}, r.staff)
	noErr(t, err)
	if o.OverpaidOwed != 0 {
		t.Fatalf("SJ-S9 D given back: %d left; by hand 0", o.OverpaidOwed)
	}
	checked(t, "SJ-S9 D given back", od.ID)
	if g := r.reconToday(t); g.Overpaid.Owed != before.Overpaid.Owed+31000 || g.Total != before.Total {
		t.Fatalf("SJ-S9 after D: to give back %d, takings %d; by hand 565.00 − 255.00 = 310.00, as before", g.Overpaid.Owed-before.Overpaid.Owed, g.Total-before.Total)
	}
}

// F19-3 (SJ45): the store's word is of the transfer it looked at. Another
// one of the staff says the first did not come, the customer sends a second:
// 已收款 for the first is not taken for the second.
func TestReviewR12B1WordOfTheTransferLookedAt(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	gc := r.payCode(t)
	annID, ann := customer(t)
	run := r.drop(t, func(in *app.GroupRunIn) { in.Pay = "first" })
	o := r.place(t, run, ann, runLine(r.rice, 1))
	tok := r.token
	_, err := a.ClaimRunPay(ctx, tok, annID, app.RunPayIn{ChannelID: gc, ProofID: proof(t, tok, annID), Ref: "1"})
	noErr(t, err)
	first := payWord(t, o.ID, true)
	yes := true // "it came", without which transfer it was
	_, err = a.DecideRunPay(ctx, r.branchID, run.ID, o.ID, app.RunPayDecision{OK: &yes}, r.owner)
	wantCode(t, err, "VALIDATION")
	_, err = a.DecideRunPay(ctx, r.branchID, run.ID, o.ID, payWord(t, o.ID, false), r.owner)
	noErr(t, err)
	_, err = a.ClaimRunPay(ctx, tok, annID, app.RunPayIn{ChannelID: gc, ProofID: proof(t, tok, annID), Ref: "2"})
	noErr(t, err)
	_, err = a.DecideRunPay(ctx, r.branchID, run.ID, o.ID, first, r.owner)
	wantCode(t, err, "RUN_PAY_OTHER")
	if got := mustOrder(t, o.ID); got.PaymentStatus != "unpaid" {
		t.Fatalf("paid by a transfer nobody looked at: %s", got.PaymentStatus)
	}
	_, err = a.DecideRunPay(ctx, r.branchID, run.ID, o.ID, payWord(t, o.ID, true), r.owner)
	noErr(t, err)
	checked(t, "the second came", o.ID)
}

// F19-6 (SJ7, SJ47): a run paid first that needs 2 orders says how
// far it is by the orders that count at its deadline: those paid and those
// whose transfer waits. Rice 150.00 each.
func TestReviewR12B1RunCountsThePaid(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	gc := r.payCode(t)
	two := 2
	run := r.drop(t, func(in *app.GroupRunIn) { in.Pay, in.NeedOrders = "first", &two })
	counts := func(what string, orders, counted int, goods int64) {
		t.Helper()
		s, err := a.StoreGroupRun(ctx, r.branchID, run.ID, r.owner)
		noErr(t, err)
		p, err := a.GroupRunByCode(ctx, run.Code, 0)
		noErr(t, err)
		if s.Orders != orders || s.Counted != counted || s.CountedGoods != goods || p.Orders != orders || p.Counted != counted {
			t.Fatalf("%s: the store reads %d orders, %d count (%d), the customers %d, %d; want %d, %d (%d)", what, s.Orders, s.Counted,
				s.CountedGoods, p.Orders, p.Counted, orders, counted, goods)
		}
		// it goes by orders: what they come to is the store's alone (B43-19)
		if p.CountedGoods != 0 {
			t.Fatalf("%s: the customers read the %d the store sold", what, p.CountedGoods)
		}
	}
	annID, ann := customer(t)
	bobID, bob := customer(t)
	o := r.place(t, run, ann, runLine(r.rice, 1))
	atok := r.token
	r.place(t, run, bob, runLine(r.rice, 1))
	btok := r.token
	counts("two ordered, nobody paid", 2, 0, 0)
	_, err := a.ClaimRunPay(ctx, atok, annID, app.RunPayIn{ChannelID: gc, ProofID: proof(t, atok, annID)})
	noErr(t, err)
	counts("Ann's transfer waits", 2, 1, 15000)
	_, err = a.DecideRunPay(ctx, r.branchID, run.ID, o.ID, payWord(t, o.ID, true), r.owner)
	noErr(t, err)
	counts("Ann paid", 2, 1, 15000)
	_, err = a.ClaimRunPay(ctx, btok, bobID, app.RunPayIn{ChannelID: gc, ProofID: proof(t, btok, bobID)})
	noErr(t, err)
	counts("Bob's transfer waits", 2, 2, 30000)
	got, err := a.CloseGroupRunNow(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	if got.Status != "closed" {
		t.Fatalf("at the deadline: %s, 2 count", got.Status)
	}
}

// B43-6 (SJ29): the rider says they are at the place while another of their
// bags there is being handed over: that one stays delivered, and its
// customer is not told to come for it.
func TestReviewR12B1ArriveBesideADelivery(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	run := r.drop(t, nil)
	annID, ann := customer(t)
	bobID, bob := customer(t)
	oa := r.place(t, run, ann, runLine(r.rice, 1))
	ob := r.place(t, run, bob, runLine(r.rice, 1))
	_, err := a.CloseGroupRunNow(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	oa, ob = readyPack(t, mustOrder(t, oa.ID), r.staff), readyPack(t, mustOrder(t, ob.ID), r.staff)
	_, err = a.BatchAssign(ctx, r.branchID, uniq("k"), app.DispatchAssign{RiderID: r.rider1,
		Orders: []app.DispatchPick{{ID: oa.ID}, {ID: ob.ID}}}, r.staff)
	noErr(t, err)
	ta, _ := taskOf(t, oa.ID)
	tb, _ := taskOf(t, ob.ID)
	for _, x := range []int64{ta, tb} {
		_, err = checkedPickup(a, ctx, x, r.rider1)
		noErr(t, err)
	}
	tx, err := otherConn(t).Begin(ctx)
	noErr(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SELECT 1 FROM orders WHERE id=$1 FOR UPDATE`, ob.ID)
	noErr(t, err)
	dc, ac := make(chan error, 1), make(chan error, 1)
	go func() { _, err := a.RiderDeliver(ctx, tb, r.rider1, 16000); dc <- err }()
	lockWaiters(t, 1)
	go func() { _, err := a.RiderArrive(ctx, ta, r.rider1); ac <- err }()
	lockWaiters(t, 2)
	noErr(t, tx.Rollback(ctx))
	noErr(t, <-dc)
	noErr(t, <-ac)
	got := mustOrder(t, ob.ID)
	if _, st := taskOf(t, ob.ID); st != "delivered" || got.FulfillmentStatus != "delivered" {
		t.Fatalf("Bob's bag was handed over: task %s, order %s", st, got.FulfillmentStatus)
	}
	if title, _ := toldOf(t, bobID, "run_arrived"); title != "" {
		t.Fatalf("Bob is told to come for what he has: %q", title)
	}
	if title, _ := toldOf(t, annID, "run_arrived"); title == "" {
		t.Fatal("Ann is not told her bag is there")
	}
	checked(t, "Ann's is there", oa.ID)
	checked(t, "Bob's handed over", ob.ID)
}

// B43-17, F19-10, F19-11, B43-11 (SJ33): a plan whose group was closed, or
// that is paid first when the last code was taken down, can still be changed
// and stopped.
func TestReviewR12B1RunPlanCanBeStopped(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	groupRules(t, noQuiet)
	loc := dayZone(t, r)
	gc := r.payCode(t)
	g1, _, _ := newGroup(t, r.store, r.owner, app.GroupIn{})
	g2, _, _ := newGroup(t, r.store, r.owner, app.GroupIn{})
	lat, lng := r.lat, r.lng
	p, err := a.SaveRunPlace(ctx, r.branchID, 0, r.owner, app.RunPlaceIn{Name: "Ayala Tower One", Line: "Ayala Ave, Makati", Lat: &lat, Lng: &lng})
	noErr(t, err)
	now := time.Now().In(loc)
	plan := app.RunPlan{Days: []int{1, 2, 3, 4, 5, 6, 7}, Serve: now.Add(2 * time.Hour).Format("15:04"), CloseBefore: 60,
		Post: now.Add(-5 * time.Minute).Format("15:04"), Groups: []int64{g1, g2}, Run: app.RunPlanRun{Fee: 1500, Pay: "first"}}
	save := func(f func(*app.RunPlan)) (*app.RunPlace, error) {
		x := plan
		f(&x)
		return a.SaveRunPlan(ctx, r.branchID, p.ID, r.owner, x)
	}
	_, err = save(func(*app.RunPlan) {})
	noErr(t, err)
	noErr(t, a.DissolveGroup(ctx, r.branchID, r.owner, g2))
	p, err = save(func(x *app.RunPlan) { x.Run.Fee = 2000 })
	noErr(t, err)
	if p.Plan.Run.Fee != 2000 || len(p.Plan.Groups) != 1 || p.Plan.Groups[0] != g1 || p.Next == nil {
		t.Fatalf("changed after a group was closed: %s", toJSON(t, p.Plan))
	}
	// a group that was never the plan's is still refused
	_, err = save(func(x *app.RunPlan) { x.Groups = []int64{g1, g2} })
	wantCode(t, err, "VALIDATION")
	plan.Groups = []int64{g1}
	plan.Run.Fee = 2000

	// the last code taken down: nothing of it can be saved, but it stops
	_, err = a.RemoveStorePayCode(ctx, r.branchID, gc, r.owner)
	noErr(t, err)
	_, err = save(func(x *app.RunPlan) { x.Run.Fee = 2500 })
	wantCode(t, err, "RUN_NO_CODE")
	p, err = save(func(x *app.RunPlan) { x.Paused = true })
	noErr(t, err)
	if !p.Plan.Paused || p.Next != nil || p.Plan.Run.Fee != 2000 || p.Plan.Run.Pay != "first" || len(p.Plan.Days) != 7 {
		t.Fatalf("paused: %s next %v", toJSON(t, p.Plan), p.Next)
	}
	_, err = save(func(*app.RunPlan) {})
	wantCode(t, err, "RUN_NO_CODE")
	p, err = save(func(x *app.RunPlan) { x.Days = nil })
	noErr(t, err)
	if len(p.Plan.Days) != 0 || p.Next != nil || p.Plan.Paused {
		t.Fatalf("no days: %s", toJSON(t, p.Plan))
	}
	// not a day of the week is still said
	_, err = save(func(x *app.RunPlan) { x.Days, x.Paused = []int{8}, true })
	wantCode(t, err, "VALIDATION")
}
