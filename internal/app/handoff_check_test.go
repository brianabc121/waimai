package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/orderno"
)

// 出发前核对订单号 (docs/HANDOFF_CHECK_DESIGN.md): the rider types the last 3
// digits of the order number on the bag's ticket before the delivery
// leaves. No money moves here: the check only stands before the handover.

// checkedPickup is the rider typing the ticket's last 3 digits, which takes
// the order out (docs/RIDER_VERIFY_DESIGN.md §2), as every store checks it
// (Q2): the tests of what comes after the handover use it for the rider's
// pickup. A task that is not the rider's, or not at the counter, is left to
// the pickup to refuse; of one that is out it answers the order.
func checkedPickup(a *app.App, ctx context.Context, taskID, riderID int64) (*app.Order, error) {
	var no string
	if err := a.DB.QueryRow(ctx, `SELECT o.order_no FROM delivery_tasks t JOIN orders o ON o.id = t.order_id WHERE t.id=$1`,
		taskID).Scan(&no); err == nil {
		_, _ = a.RiderCheckTask(ctx, taskID, riderID, no[len(no)-3:])
	}
	return a.RiderPickup(ctx, taskID, riderID)
}

// ticketTail is the last 3 digits of the order's number, as on its ticket.
func ticketTail(a *app.App, ctx context.Context, orderID int64) string {
	var no string
	if err := a.DB.QueryRow(ctx, `SELECT order_no FROM orders WHERE id=$1`, orderID).Scan(&no); err != nil || len(no) < 3 {
		return ""
	}
	return no[len(no)-3:]
}

// checkedHandoff is the staff handing an order over after typing the last
// 3 digits on its bag's ticket (docs/HANDOFF_CHECK_DESIGN.md §6.1).
func checkedHandoff(a *app.App, ctx context.Context, orderID int64, actor app.Actor) (*app.Order, error) {
	return a.StaffHandoffChecked(ctx, orderID, ticketTail(a, ctx, orderID), actor)
}

func tailOf(o *app.Order) string { return o.OrderNo[len(o.OrderNo)-3:] }

// notTail is 3 digits that end none of these orders' numbers.
func notTail(os ...*app.Order) string {
	for n := 0; ; n++ {
		d := fmt.Sprintf("%03d", n)
		taken := false
		for _, o := range os {
			if tailOf(o) == d {
				taken = true
			}
		}
		if !taken {
			return d
		}
	}
}

// packedApart places packed orders for the rider until the new one ends in
// digits none of the others end in (1 in 1000 would not). One that does is
// cancelled: an order of the same digits nobody has would muddle whose
// they are.
func (s *store) packedApart(t *testing.T, rider int64, others ...*app.Order) *app.Order {
	t.Helper()
	ctx := context.Background()
	for {
		o := s.packed(t, rider)
		if !clashes(o, others...) {
			return o
		}
		_, err := testApp.UnassignRider(ctx, o.ID, s.staff)
		noErr(t, err)
		_, err = testApp.StaffCancel(ctx, o.ID, 0, "test", s.staff)
		noErr(t, err)
	}
}

func clashes(o *app.Order, others ...*app.Order) bool {
	for _, x := range others {
		if tailOf(x) == tailOf(o) {
			return true
		}
	}
	return false
}

func checks(t *testing.T, orderID int64) (n, ok int) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*), count(*) FILTER (WHERE ok) FROM handoff_checks
		WHERE order_id=$1 OR matched_order_id=$1`, orderID).Scan(&n, &ok))
	return
}

func forRider(t *testing.T, id int64) *app.Order {
	t.Helper()
	o, err := testApp.GetOrder(context.Background(), id)
	noErr(t, err)
	noErr(t, testApp.ForRider(context.Background(), o))
	return o
}

// The rider's own order: nothing leaves before the right digits (§5.3).
func TestHandoffCheckRider(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	o := s.packed(t, s.rider1)
	task, no := o.Delivery.ID, o.OrderNo

	// the phone does not show the last 3 digits before it leaves (Q7)
	v := forRider(t, o.ID)
	if v.OrderNo != "" || v.Check == nil || v.Check.NoHead != no[:17] || v.Check.Printed || len(v.Check.Print) != 17 {
		t.Fatalf("the rider's view at the counter: %q %+v", v.OrderNo, v.Check)
	}

	_, err := a.RiderPickup(ctx, task, s.rider1)
	wantCode(t, err, "CHECK_REQUIRED")

	// nobody's digits: wrong, said plainly
	res, err := a.RiderCheckTask(ctx, task, s.rider1, notTail(o))
	noErr(t, err)
	if res.OK || res.Checked != nil || res.Other != nil || res.Fails != 1 || res.WaitUntil != nil {
		t.Fatalf("wrong digits: %+v", res)
	}
	// typed in another script, the same digits
	wide := ""
	for _, r := range tailOf(o) {
		wide += string('０' + (r - '0'))
	}
	res, err = a.RiderCheckTask(ctx, task, s.rider1, wide)
	noErr(t, err)
	if !res.OK || res.Checked == nil || res.Checked.TaskID != task || res.Checked.DaySeq == nil || *res.Checked.DaySeq != *o.DaySeq {
		t.Fatalf("the right digits: %+v", res)
	}
	if n, ok := checks(t, o.ID); n != 2 || ok != 1 {
		t.Fatalf("every try is kept: %d tries, %d right", n, ok)
	}
	if d := auditOf(t, o.ID, "handoff.checked"); d["typed"] != tailOf(o) {
		t.Fatalf("the order's log: %+v", d)
	}
	// the right digits took it out: the whole number again
	v = forRider(t, o.ID)
	if v.FulfillmentStatus != "out_for_delivery" || v.OrderNo != no || v.Check != nil || v.Delivery.CheckedAt == nil {
		t.Fatalf("on the way: %s %q %+v", v.FulfillmentStatus, v.OrderNo, v.Check)
	}
	// more than 3 digits, or letters, are no try at all
	_, err = a.RiderCheckTask(ctx, task, s.rider1, "1234")
	wantCode(t, err, "CHECK_DIGITS")
	// someone else's delivery is not theirs to check
	_, err = a.RiderCheckTask(ctx, task, s.rider2, tailOf(o))
	wantCode(t, err, "NOT_ASSIGNED")

	// the pickup of a phone that still sends one changes nothing
	o, err = a.RiderPickup(ctx, task, s.rider1)
	noErr(t, err)
	if o.FulfillmentStatus != "out_for_delivery" {
		t.Fatalf("out: %s", o.FulfillmentStatus)
	}
	// nothing more to check once it left
	res, err = a.RiderCheckTask(ctx, task, s.rider1, notTail(o))
	noErr(t, err)
	if !res.OK {
		t.Fatalf("gone already: %+v", res)
	}
}

// Whose bag it is (§5.4, Q6): another rider's, nobody's yet, gone; the
// rider's own other order is checked instead and is no wrong try.
func TestHandoffCheckWhoseBag(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	mine := s.packed(t, s.rider1)
	his := s.packedApart(t, s.rider2, mine)
	// packed, nobody has it yet
	var nobody *app.Order
	for nobody == nil {
		o := s.place(t, "delivery", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
		o, err := a.Accept(ctx, o.ID, o.Version, s.staff)
		noErr(t, err)
		if clashes(o, mine, his) {
			_, err = a.StaffCancel(ctx, o.ID, 0, "test", s.staff)
			noErr(t, err)
			continue
		}
		nobody, err = a.Pack(ctx, o.ID, 1, o.ManifestVersion, s.staff)
		noErr(t, err)
	}

	// from the list: another rider's bag
	res, err := a.RiderCheck(ctx, s.rider1, tailOf(his))
	noErr(t, err)
	if res.OK || res.Other == nil || res.Other.State != "rider" || res.Other.RiderName != "R2" ||
		res.Other.DaySeq == nil || *res.Other.DaySeq != *his.DaySeq || res.Other.OrderID != 0 || res.Fails != 1 {
		t.Fatalf("another rider's bag: %+v %+v", res, res.Other)
	}
	// the bag's order keeps the story (§8)
	if d := auditOf(t, his.ID, "handoff.check_wrong"); d["typed"] != tailOf(his) || d["rider_id"] != float64(s.rider1) {
		t.Fatalf("on the bag's order: %+v", d)
	}
	// on the delivery's page: a bag nobody has yet
	res, err = a.RiderCheckTask(ctx, mine.Delivery.ID, s.rider1, tailOf(nobody))
	noErr(t, err)
	if res.OK || res.Other == nil || res.Other.State != "none" || res.Other.RiderName != "" || res.Fails != 2 {
		t.Fatalf("nobody's bag: %+v %+v", res, res.Other)
	}
	if d := auditOf(t, nobody.ID, "handoff.check_wrong"); d["for_order_id"] != float64(mine.ID) {
		t.Fatalf("typed for: %+v", d)
	}
	// the rider's own other order, on this one's page: that one goes
	other := s.packedApart(t, s.rider1, mine, his, nobody)
	res, err = a.RiderCheckTask(ctx, mine.Delivery.ID, s.rider1, tailOf(other))
	noErr(t, err)
	if res.OK || res.Checked == nil || res.Checked.OrderID != other.ID || res.Other != nil || res.Fails != 0 {
		t.Fatalf("the rider's other order: %+v", res)
	}
	if v := forRider(t, other.ID); v.FulfillmentStatus != "out_for_delivery" {
		t.Fatalf("the other order goes: %s", v.FulfillmentStatus)
	}
	if v := forRider(t, mine.ID); v.FulfillmentStatus != "awaiting_handoff" {
		t.Fatalf("this one does not: %s", v.FulfillmentStatus)
	}
	// from the list, the right digits; the wrong tries before no longer count
	res, err = a.RiderCheck(ctx, s.rider1, tailOf(mine))
	noErr(t, err)
	if !res.OK || res.Checked == nil || res.Checked.OrderID != mine.ID {
		t.Fatalf("from the list: %+v", res)
	}
	// two more at the counter, for the box on the list
	twin1 := s.packedApart(t, s.rider1, mine, his, nobody, other)
	twin2 := s.packedApart(t, s.rider1, mine, his, nobody, other, twin1)
	res, err = a.RiderCheck(ctx, s.rider1, tailOf(his))
	noErr(t, err)
	if res.Fails != 1 {
		t.Fatalf("a right try starts the count again: %+v", res)
	}

	// gone: the other rider's left already
	_, err = checkedPickup(a, ctx, his.Delivery.ID, s.rider2)
	noErr(t, err)
	res, err = a.RiderCheck(ctx, s.rider1, tailOf(his))
	noErr(t, err)
	if res.Other == nil || res.Other.State != "gone" {
		t.Fatalf("gone: %+v", res.Other)
	}

	// two of the rider's own end alike: which bag is it
	sameTail(t, twin2, twin1)
	res, err = a.RiderCheck(ctx, s.rider1, tailOf(twin1))
	noErr(t, err)
	if res.OK || len(res.Choose) != 2 || res.Fails != 0 {
		t.Fatalf("two alike: %+v", res)
	}
	res, err = a.RiderCheckTask(ctx, twin2.Delivery.ID, s.rider1, tailOf(twin1))
	noErr(t, err)
	if !res.OK || res.Checked.OrderID != twin2.ID {
		t.Fatalf("the one chosen: %+v", res)
	}

	// a rider with nothing at the counter has nothing to check
	_, err = a.RiderCheck(ctx, s.rider2, "123")
	wantCode(t, err, "NOTHING_TO_CHECK")
}

// sameTail gives o an order number ending as like's does, for the case of
// two of a rider's orders that end alike (1 in 1000 by chance): the seconds
// of its time are changed until the check digit comes out the same. All 60 of
// them: of ten in a row just one fits, and that one is like's own number when
// both have the same random digits before the last three.
func sameTail(t *testing.T, o, like *app.Order) {
	t.Helper()
	ctx := context.Background()
	want := like.OrderNo[17:19]
	c, _ := strconv.Atoi(like.OrderNo[19:])
	no := ""
	for sec := 0; sec < 60; sec++ {
		head := o.OrderNo[:12] + fmt.Sprintf("%02d", sec) + o.OrderNo[14:17] + want
		if orderno.Check(head) == c && head+like.OrderNo[19:] != like.OrderNo {
			no = head + like.OrderNo[19:]
			break
		}
	}
	if no == "" || !orderno.Valid(no) {
		t.Fatalf("no number ending like %s from %s", like.OrderNo, o.OrderNo)
	}
	tx, err := testApp.DB.Begin(ctx)
	noErr(t, err)
	defer tx.Rollback(ctx)
	// an order number never changes (docs/ORDER_NO_DESIGN.md): the guard is
	// put aside for this one test
	_, err = tx.Exec(ctx, `ALTER TABLE orders DISABLE TRIGGER orders_order_no`)
	noErr(t, err)
	_, err = tx.Exec(ctx, `UPDATE orders SET order_no=$2 WHERE id=$1`, o.ID, no)
	noErr(t, err)
	_, err = tx.Exec(ctx, `ALTER TABLE orders ENABLE TRIGGER orders_order_no`)
	noErr(t, err)
	noErr(t, tx.Commit(ctx))
	o.OrderNo = no
}

// Five wrong in a row: a minute's wait, then the count starts again (Q6).
func TestHandoffCheckWait(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	o := s.packed(t, s.rider1)
	wrong := notTail(o)
	for i := 1; i <= 5; i++ {
		res, err := a.RiderCheck(ctx, s.rider1, wrong)
		noErr(t, err)
		if res.Fails != i || (i < 5) != (res.WaitUntil == nil) || res.Waiting {
			t.Fatalf("try %d: %+v", i, res)
		}
	}
	// waiting: even the right digits are not looked at, nor kept
	n, _ := checks(t, o.ID)
	res, err := a.RiderCheckTask(ctx, o.Delivery.ID, s.rider1, tailOf(o))
	noErr(t, err)
	if res.OK || res.WaitUntil == nil || res.Fails != 5 || !res.Waiting {
		t.Fatalf("while waiting: %+v", res)
	}
	if m, _ := checks(t, o.ID); m != n {
		t.Fatal("a try while waiting is not kept")
	}
	var tripped int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM handoff_checks WHERE actor_id=$1 AND tripped`, s.rider1).Scan(&tripped))
	if tripped != 1 {
		t.Fatalf("the 5th made them wait: %d", tripped)
	}
	// the dispatch desk marks the rider's order red (§6.2)
	b, err := a.Dispatch(ctx, s.branchID)
	noErr(t, err)
	if !slices.Contains(b.CheckStuck, o.ID) {
		t.Fatalf("stuck on the desk: %v", b.CheckStuck)
	}
	// a minute later
	_, err = a.DB.Exec(ctx, `UPDATE handoff_checks SET created_at = created_at - interval '61 seconds' WHERE actor_type='rider' AND actor_id=$1`, s.rider1)
	noErr(t, err)
	res, err = a.RiderCheck(ctx, s.rider1, wrong)
	noErr(t, err)
	if res.Fails != 1 || res.WaitUntil != nil {
		t.Fatalf("after the wait the count starts again: %+v", res)
	}
	res, err = a.RiderCheck(ctx, s.rider1, tailOf(o))
	noErr(t, err)
	if !res.OK {
		t.Fatalf("then the right digits: %+v", res)
	}
	if b, err = a.Dispatch(ctx, s.branchID); err != nil || len(b.CheckStuck) != 0 {
		t.Fatalf("no longer stuck: %v %v", b.CheckStuck, err)
	}
}

// A check is the rider's who typed it while the bag is at the counter
// (§5.6): another rider, a handover taken back, a failed delivery sent out
// again all check again.
func TestHandoffCheckCleared(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	o := s.packed(t, s.rider1)
	_, err := a.RiderCheckTask(ctx, o.Delivery.ID, s.rider1, tailOf(o))
	noErr(t, err)
	_, err = a.UndoHandoff(ctx, o.ID, s.staff)
	noErr(t, err)
	o, err = a.AssignRider(ctx, o.ID, s.rider2, s.staff)
	noErr(t, err)
	if o.Delivery.CheckedAt != nil {
		t.Fatal("another rider checks again")
	}
	_, err = a.RiderPickup(ctx, o.Delivery.ID, s.rider2)
	wantCode(t, err, "CHECK_REQUIRED")
	o, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider2)
	noErr(t, err)
	o, err = a.UndoHandoff(ctx, o.ID, s.staff)
	noErr(t, err)
	if o.Delivery.CheckedAt != nil || o.FulfillmentStatus != "awaiting_handoff" {
		t.Fatalf("taken back: %+v", o.Delivery)
	}
	_, err = a.RiderPickup(ctx, o.Delivery.ID, s.rider2)
	wantCode(t, err, "CHECK_REQUIRED")
	o, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider2)
	noErr(t, err)
	o, err = a.RiderFail(ctx, o.Delivery.ID, s.rider2, app.FailInput{Code: "other", Reason: "nobody home"})
	noErr(t, err)
	o, err = a.Redeliver(ctx, o.ID, s.rider2, s.staff)
	noErr(t, err)
	if o.Delivery.CheckedAt != nil {
		t.Fatal("sent out again: checked again")
	}
	_, err = a.RiderPickup(ctx, o.Delivery.ID, s.rider2)
	wantCode(t, err, "CHECK_REQUIRED")
}

// Without signal the phone checks the digits (Q9); the server checks them
// again when the pickup is sent, and wrong ones take nothing out.
func TestHandoffCheckOffline(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	o := s.packed(t, s.rider1)
	_, err := a.RiderPickupChecked(ctx, o.Delivery.ID, s.rider1, notTail(o))
	wantCode(t, err, "CHECK_WRONG")
	got, err := a.GetOrder(ctx, o.ID)
	noErr(t, err)
	if got.FulfillmentStatus != "awaiting_handoff" || got.Delivery.CheckedAt != nil {
		t.Fatalf("nothing left: %s", got.FulfillmentStatus)
	}
	got, err = a.RiderPickupChecked(ctx, o.Delivery.ID, s.rider1, tailOf(o))
	noErr(t, err)
	if got.FulfillmentStatus != "out_for_delivery" {
		t.Fatalf("out: %s", got.FulfillmentStatus)
	}
	var offline, right, tripped int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE offline), count(*) FILTER (WHERE ok), count(*) FILTER (WHERE tripped)
		FROM handoff_checks WHERE order_id=$1`, o.ID).Scan(&offline, &right, &tripped))
	if offline != 2 || right != 1 || tripped != 0 {
		t.Fatalf("kept as checked on the phone: %d offline, %d right, %d tripped", offline, right, tripped)
	}
}

// The store's switch (Q2), the ticket printed (Q12) and the orders that are
// never checked (Q4). The conversation with the customer is
// TestRiderVerifyOpensAndDeparts.
func TestHandoffCheckSwitch(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	b, err := a.Dispatch(ctx, s.branchID)
	noErr(t, err)
	if !b.HandoffCheck {
		t.Fatal("on for every store")
	}

	o, _ := atCounterOrder(t, s)
	desk, err := a.RiderChat(ctx, app.RiderChatViewer{BranchID: s.branchID}, o.ID, 0)
	noErr(t, err)
	if desk.OrderNo != o.OrderNo || desk.Open {
		t.Fatalf("the store sees it whole, and shut: %+v", desk)
	}

	noErr(t, a.TicketPrinted(ctx, o.ID))
	if v := forRider(t, o.ID); v.TicketPrintedAt == nil || !v.Check.Printed {
		t.Fatalf("printed: %+v", v.Check)
	}

	switchCheck(t, s.branchID, false)
	if b, _ = a.Dispatch(ctx, s.branchID); b.HandoffCheck {
		t.Fatal("turned off")
	}
	if v := forRider(t, o.ID); v.OrderNo != o.OrderNo || v.Check != nil {
		t.Fatalf("a store that does not check: %q %+v", v.OrderNo, v.Check)
	}
	res, err := a.RiderCheckTask(ctx, o.Delivery.ID, s.rider1, notTail(o))
	noErr(t, err)
	if !res.OK {
		t.Fatal("nothing to check")
	}
	got, err := a.RiderPickup(ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	if got.FulfillmentStatus != "out_for_delivery" {
		t.Fatalf("out without a check: %s", got.FulfillmentStatus)
	}
	if v, err := a.RiderChat(ctx, app.RiderChatViewer{RiderID: s.rider1}, o.ID, 0); err != nil || v.OrderNo != o.OrderNo {
		t.Fatalf("on the way: %q %v", v.OrderNo, err)
	}

	// a pickup order has no rider and nothing to check
	switchCheck(t, s.branchID, true)
	p := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	p, err = a.Accept(ctx, p.ID, p.Version, s.staff)
	noErr(t, err)
	p, err = a.Pack(ctx, p.ID, 1, p.ManifestVersion, s.staff)
	noErr(t, err)
	p, err = checkedHandoff(a, ctx, p.ID, s.staff)
	noErr(t, err)
	if p.FulfillmentStatus != "picked_up" {
		t.Fatalf("collected at the counter: %s", p.FulfillmentStatus)
	}
}

// checkErr is an error's details as JSON gives them.
func checkErr(t *testing.T, err error) map[string]any {
	t.Helper()
	var ae *app.Error
	if !errors.As(err, &ae) {
		t.Fatalf("want an error with details, got %v", err)
	}
	b, _ := json.Marshal(ae.Details)
	var d map[string]any
	noErr(t, json.Unmarshal(b, &d))
	return d
}

// packedFree is a packed delivery nobody has yet, ending in digits none of
// the others end in.
func (s *store) packedFree(t *testing.T, others ...*app.Order) *app.Order {
	t.Helper()
	a, ctx := testApp, context.Background()
	for {
		o := s.place(t, "delivery", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
		o, err := a.Accept(ctx, o.ID, o.Version, s.staff)
		noErr(t, err)
		if clashes(o, others...) {
			_, err = a.StaffCancel(ctx, o.ID, 0, "test", s.staff)
			noErr(t, err)
			continue
		}
		o, err = a.Pack(ctx, o.ID, 1, o.ManifestVersion, s.staff)
		noErr(t, err)
		return o
	}
}

// Staff handing a bag over type its digits too (§6.1, Q3): for the rider at
// the counter, all at once on the dispatch desk, over the open API (told no
// more than wrong); not when the rider checked it, nor with the check off.
func TestHandoffCheckStaff(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	o := s.packed(t, s.rider1)
	his := s.packedApart(t, s.rider2, o)

	// no digits: the order to type them for
	_, err := a.StaffHandoff(ctx, o.ID, s.staff)
	wantCode(t, err, "CHECK_REQUIRED")
	if l, _ := checkErr(t, err)["orders"].([]any); len(l) != 1 || l[0].(map[string]any)["order_id"] != float64(o.ID) {
		t.Fatalf("the order to check: %v", checkErr(t, err))
	}
	// the bag of rider2's order: said whose, nothing handed over
	_, err = a.StaffHandoffChecked(ctx, o.ID, tailOf(his), s.staff)
	wantCode(t, err, "CHECK_WRONG")
	d := checkErr(t, err)
	other, _ := d["other"].(map[string]any)
	if d["order_id"] != float64(o.ID) || d["fails"] != float64(1) || other == nil || other["state"] != "rider" || other["public_no"] != his.PublicNo {
		t.Fatalf("whose bag: %v", d)
	}
	if x, _ := a.GetOrder(ctx, o.ID); x.FulfillmentStatus != "awaiting_handoff" {
		t.Fatalf("not handed over: %s", x.FulfillmentStatus)
	}
	if l := auditOf(t, his.ID, "handoff.check_wrong"); l["for_order_id"] != float64(o.ID) || l["matched"] != true || l["typed"] != tailOf(his) {
		t.Fatalf("the log of the bag's order: %v", l)
	}
	// the right digits: handed over, kept as the staff's check
	o, err = a.StaffHandoffChecked(ctx, o.ID, tailOf(o), s.staff)
	noErr(t, err)
	if o.FulfillmentStatus != "out_for_delivery" || o.Delivery.CheckedAt == nil {
		t.Fatalf("handed over: %s %+v", o.FulfillmentStatus, o.Delivery)
	}
	var by string
	noErr(t, a.DB.QueryRow(ctx, `SELECT actor_type FROM handoff_checks WHERE order_id=$1 AND ok`, o.ID).Scan(&by))
	if by != "staff" || auditOf(t, o.ID, "handoff.checked")["typed"] != tailOf(o) {
		t.Fatalf("kept as the staff's: %s", by)
	}

	// taken out by its rider: the desk's hand-over a moment later is no error
	mine := s.packedApart(t, s.rider1, his)
	_, err = a.RiderCheckTask(ctx, mine.Delivery.ID, s.rider1, tailOf(mine))
	noErr(t, err)
	mine, err = a.StaffHandoff(ctx, mine.ID, s.staff)
	noErr(t, err)
	if mine.FulfillmentStatus != "out_for_delivery" {
		t.Fatalf("taken out by the rider: %s", mine.FulfillmentStatus)
	}

	// 派单并出发: every bag typed in one sheet; one wrong hands none over
	p1 := s.packedFree(t, his)
	p2 := s.packedFree(t, his, p1)
	key1 := uniq("k")
	assign := func(d1, d2 string) ([]*app.Order, error) {
		return a.BatchAssign(ctx, s.branchID, key1, app.DispatchAssign{RiderID: s.rider1, Handoff: true,
			Orders: []app.DispatchPick{{ID: p1.ID, CheckDigits: d1}, {ID: p2.ID, CheckDigits: d2}}}, s.staff)
	}
	_, err = assign("", "")
	wantCode(t, err, "CHECK_REQUIRED")
	if l, _ := checkErr(t, err)["orders"].([]any); len(l) != 2 {
		t.Fatalf("both to type: %v", checkErr(t, err))
	}
	_, err = assign(tailOf(p1), tailOf(p1))
	wantCode(t, err, "CHECK_WRONG")
	if d = checkErr(t, err); d["order_id"] != float64(p2.ID) || d["other"].(map[string]any)["state"] != "none" {
		t.Fatalf("p2's box has p1's digits: %v", d)
	}
	if x, _ := a.GetOrder(ctx, p1.ID); x.Delivery != nil {
		t.Fatal("none given while one is wrong")
	}
	got, err := assign(tailOf(p1), tailOf(p2))
	noErr(t, err)
	if got[0].FulfillmentStatus != "out_for_delivery" || got[1].FulfillmentStatus != "out_for_delivery" {
		t.Fatalf("both out: %s %s", got[0].FulfillmentStatus, got[1].FulfillmentStatus)
	}
	// the same call again (the same key) is no new try
	n, _ := checks(t, p1.ID)
	_, err = assign(tailOf(p1), tailOf(p2))
	noErr(t, err)
	if m, _ := checks(t, p1.ID); m != n {
		t.Fatal("nothing to check once it left")
	}

	// the dispatch desk: today's bags stopped at the counter, whose and for which order (Q10)
	b, err := a.Dispatch(ctx, s.branchID)
	noErr(t, err)
	if b.StoppedToday != 2 || len(b.Stopped) != 2 || b.Stopped[0].Bag.PublicNo != p1.PublicNo || b.Stopped[0].For == nil ||
		b.Stopped[0].For.PublicNo != p2.PublicNo || b.Stopped[1].Bag.PublicNo != his.PublicNo || b.Stopped[1].ByType != "staff" {
		t.Fatalf("stopped today: %d %+v", b.StoppedToday, b.Stopped)
	}

	// the desk's sheet, a row at a time (图 05): wrong says whose bag, right
	// is kept, nothing is handed over; "出发" after it keeps no second line
	q := s.packedApart(t, s.rider1, his)
	wantCode(t, a.StaffCheckOrder(ctx, q.ID, "12", s.staff), "CHECK_DIGITS")
	err = a.StaffCheckOrder(ctx, q.ID, tailOf(his), s.staff)
	wantCode(t, err, "CHECK_WRONG")
	if d = checkErr(t, err); d["order_id"] != float64(q.ID) || d["other"].(map[string]any)["public_no"] != his.PublicNo {
		t.Fatalf("a row's wrong bag: %v", d)
	}
	noErr(t, a.StaffCheckOrder(ctx, q.ID, tailOf(q), s.staff))
	if x, _ := a.GetOrder(ctx, q.ID); x.FulfillmentStatus != "awaiting_handoff" || x.Delivery.CheckedAt != nil {
		t.Fatalf("a row hands nothing over: %s %+v", x.FulfillmentStatus, x.Delivery)
	}
	n, ok := checks(t, q.ID)
	q, err = a.StaffHandoffChecked(ctx, q.ID, tailOf(q), s.staff)
	noErr(t, err)
	var lines int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE order_id=$1 AND action='handoff.checked'`, q.ID).Scan(&lines))
	if m, k := checks(t, q.ID); m != n || k != ok || lines != 1 || q.FulfillmentStatus != "out_for_delivery" || q.Delivery.CheckedAt == nil {
		t.Fatalf("out once checked: %d/%d tries, %d lines, %s", m, n, lines, q.FulfillmentStatus)
	}

	// an open API key is told no more than wrong, and keeps its own count
	key := app.Actor{Type: "staff", ID: s.staff.ID, Via: "api"}
	k := s.packedApart(t, s.rider1, his)
	_, err = a.StaffHandoffChecked(ctx, k.ID, "", key)
	wantCode(t, err, "CHECK_REQUIRED")
	if d = checkErr(t, err); d["orders"] != nil {
		t.Fatalf("a key is not told the orders: %v", d)
	}
	_, err = a.StaffHandoffChecked(ctx, k.ID, tailOf(his), key)
	wantCode(t, err, "CHECK_WRONG")
	if d = checkErr(t, err); d["other"] != nil || d["fails"] != float64(1) {
		t.Fatalf("a key is not told whose: %v", d)
	}
	noErr(t, a.DB.QueryRow(ctx, `SELECT actor_type FROM handoff_checks WHERE order_id=$1`, k.ID).Scan(&by))
	if by != "key" {
		t.Fatalf("kept as the key's: %s", by)
	}
	_, err = a.StaffHandoffChecked(ctx, k.ID, tailOf(k), key)
	noErr(t, err)

	// five wrong in a row: a minute to wait
	w := s.packedApart(t, s.rider1, his)
	for i := 1; i <= 5; i++ {
		_, err = a.StaffHandoffChecked(ctx, w.ID, notTail(w, his), s.staff)
		wantCode(t, err, "CHECK_WRONG")
		if d = checkErr(t, err); d["fails"] != float64(i) || (i == 5) != (d["wait_until"] != nil) {
			t.Fatalf("try %d: %v", i, d)
		}
	}
	_, err = a.StaffHandoffChecked(ctx, w.ID, tailOf(w), s.staff)
	wantCode(t, err, "CHECK_WAIT")
	_, err = a.DB.Exec(ctx, `UPDATE handoff_checks SET created_at = created_at - interval '61 seconds' WHERE actor_type='staff' AND actor_id=$1`, s.staff.ID)
	noErr(t, err)

	// the check off: handed over as before
	switchCheck(t, s.branchID, false)
	w, err = a.StaffHandoff(ctx, w.ID, s.staff)
	noErr(t, err)
	if w.FulfillmentStatus != "out_for_delivery" {
		t.Fatalf("with the check off: %s", w.FulfillmentStatus)
	}
}

// 交外部跑腿不用核对 (brian 2026-12-31, docs/HANDOFF_CHECK_DESIGN.md §16):
// the courier the store called knows nothing of the ticket's 3 digits. With
// the check on, an order handed to a courier goes without them and no try is
// kept; the store's own riders still type them.
func TestHandoffCheckCourierFree(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	o := s.packedFree(t)
	checked(t, "courier free: packed", o.ID)
	b, err := a.Dispatch(ctx, s.branchID)
	noErr(t, err)
	if !b.HandoffCheck {
		t.Fatal("the store checks the ticket (the default)")
	}
	o, err = a.HandToCourier(ctx, o.ID, app.CourierInput{Service: "Lalamove", Rider: "Rico"}, s.staff)
	noErr(t, err)
	if o.FulfillmentStatus != "out_for_delivery" || o.Delivery != nil {
		t.Fatalf("with the courier, no digits typed: %s %+v", o.FulfillmentStatus, o.Delivery)
	}
	if n, _ := checks(t, o.ID); n != 0 {
		t.Fatalf("no try kept for a courier's bag: %d", n)
	}
	var lines int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE order_id=$1 AND action LIKE 'handoff.check%'`, o.ID).Scan(&lines))
	if lines != 0 {
		t.Fatalf("no check on the order's record: %d lines", lines)
	}
	checked(t, "courier free: with the courier", o.ID)
	o, err = a.CourierDone(ctx, o.ID, s.staff)
	noErr(t, err)
	checked(t, "courier free: delivered by the courier", o.ID)

	// the store's own rider still types them
	r := s.packedApart(t, s.rider1, o)
	_, err = a.StaffHandoff(ctx, r.ID, s.staff)
	wantCode(t, err, "CHECK_REQUIRED")
	_, err = a.RiderPickup(ctx, r.Delivery.ID, s.rider1)
	wantCode(t, err, "CHECK_REQUIRED")
}

// switchCheck turns 骑手核对订单后 3 位 on or off as the store's owner does, on
// the 进阶功能 page (F7 of docs/MERCHANT_FEATURES_DESIGN.md): the riders with
// orders at the counter are told.
func switchCheck(t *testing.T, branchID int64, on bool) {
	t.Helper()
	_, err := testApp.SetFeature(context.Background(), &app.User{}, branchID, "handoff_check", on)
	noErr(t, err)
}
