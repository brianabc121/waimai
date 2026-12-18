package app_test

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/orderno"
)

// 出发前核对订单号 (docs/HANDOFF_CHECK_DESIGN.md): the rider types the last 3
// digits of the order number on the bag's ticket before the delivery
// leaves. No money moves here: the check only stands before the handover.

// checkedPickup is the rider taking the order out after typing the ticket's
// last 3 digits, as every store checks it (Q2): the tests of what comes
// after the handover use it for the rider's pickup. A task that is not the
// rider's, or not at the counter, is left to the pickup to refuse.
func checkedPickup(a *app.App, ctx context.Context, taskID, riderID int64) (*app.Order, error) {
	var no string
	if err := a.DB.QueryRow(ctx, `SELECT o.order_no FROM delivery_tasks t JOIN orders o ON o.id = t.order_id WHERE t.id=$1`,
		taskID).Scan(&no); err == nil {
		_, _ = a.RiderCheckTask(ctx, taskID, riderID, no[len(no)-3:])
	}
	return a.RiderPickup(ctx, taskID, riderID)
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
	if v.OrderNo != "" || v.Check == nil || v.Check.NoHead != no[:17] || v.Check.Checked || v.Check.Printed || len(v.Check.Print) != 17 {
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
	v = forRider(t, o.ID)
	if v.Check == nil || !v.Check.Checked || v.Delivery.CheckedAt == nil {
		t.Fatalf("checked: %+v", v.Check)
	}
	// more than 3 digits, or letters, are no try at all
	_, err = a.RiderCheckTask(ctx, task, s.rider1, "1234")
	wantCode(t, err, "CHECK_DIGITS")
	// someone else's delivery is not theirs to check
	_, err = a.RiderCheckTask(ctx, task, s.rider2, tailOf(o))
	wantCode(t, err, "NOT_ASSIGNED")

	o, err = a.RiderPickup(ctx, task, s.rider1)
	noErr(t, err)
	if o.FulfillmentStatus != "out_for_delivery" {
		t.Fatalf("out: %s", o.FulfillmentStatus)
	}
	// on its way: the whole number again
	if v = forRider(t, o.ID); v.OrderNo != no || v.Check != nil {
		t.Fatalf("on the way: %q %+v", v.OrderNo, v.Check)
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
	// the rider's own other order, on this one's page: that one is checked
	other := s.packedApart(t, s.rider1, mine, his, nobody)
	res, err = a.RiderCheckTask(ctx, mine.Delivery.ID, s.rider1, tailOf(other))
	noErr(t, err)
	if res.OK || res.Checked == nil || res.Checked.OrderID != other.ID || res.Other != nil || res.Fails != 0 {
		t.Fatalf("the rider's other order: %+v", res)
	}
	if v := forRider(t, other.ID); !v.Check.Checked {
		t.Fatal("the other order is checked")
	}
	if v := forRider(t, mine.ID); v.Check.Checked {
		t.Fatal("this one is not")
	}
	// from the list, the right digits; the wrong tries before no longer count
	res, err = a.RiderCheck(ctx, s.rider1, tailOf(mine))
	noErr(t, err)
	if !res.OK || res.Checked == nil || res.Checked.OrderID != mine.ID {
		t.Fatalf("from the list: %+v", res)
	}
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
	twin := s.packedApart(t, s.rider1, mine, his, nobody, other)
	sameTail(t, twin, mine)
	res, err = a.RiderCheck(ctx, s.rider1, tailOf(mine))
	noErr(t, err)
	if res.OK || len(res.Choose) != 2 || res.Fails != 0 {
		t.Fatalf("two alike: %+v", res)
	}
	res, err = a.RiderCheckTask(ctx, twin.Delivery.ID, s.rider1, tailOf(mine))
	noErr(t, err)
	if !res.OK || res.Checked.OrderID != twin.ID {
		t.Fatalf("the one chosen: %+v", res)
	}

	// a rider with nothing at the counter has nothing to check
	_, err = a.RiderCheck(ctx, s.rider2, "123")
	wantCode(t, err, "NOTHING_TO_CHECK")
}

// sameTail gives o an order number ending as like's does, for the case of
// two of a rider's orders that end alike (1 in 1000 by chance): the seconds
// of its time are changed until the check digit comes out the same.
func sameTail(t *testing.T, o, like *app.Order) {
	t.Helper()
	ctx := context.Background()
	want := like.OrderNo[17:19]
	c, _ := strconv.Atoi(like.OrderNo[19:])
	no := ""
	for d := 0; d < 10; d++ {
		head := o.OrderNo[:13] + strconv.Itoa(d) + o.OrderNo[14:17] + want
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
	o, err = a.RiderFail(ctx, o.Delivery.ID, s.rider2, "nobody home")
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

// The store's switch (Q2), the ticket printed (Q12), the conversation with
// the customer (§5.1) and the orders that are never checked (Q4).
func TestHandoffCheckSwitch(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	b, err := a.Dispatch(ctx, s.branchID)
	noErr(t, err)
	if !b.HandoffCheck {
		t.Fatal("on for every store")
	}

	o, _ := riderChatOrder(t, s)
	v, err := a.RiderChat(ctx, app.RiderChatViewer{RiderID: s.rider1}, o.ID, 0)
	noErr(t, err)
	if v.OrderNo != "" {
		t.Fatalf("the rider's conversation at the counter: %q", v.OrderNo)
	}
	desk, err := a.RiderChat(ctx, app.RiderChatViewer{BranchID: s.branchID}, o.ID, 0)
	noErr(t, err)
	if desk.OrderNo != o.OrderNo {
		t.Fatal("the store sees it whole")
	}
	cards, err := a.RiderChats(ctx, app.RiderChatViewer{RiderID: s.rider1})
	noErr(t, err)
	for _, c := range cards {
		if c.OrderID == o.ID && c.OrderNo != "" {
			t.Fatalf("the rider's list: %q", c.OrderNo)
		}
	}

	noErr(t, a.TicketPrinted(ctx, o.ID))
	if v := forRider(t, o.ID); v.TicketPrintedAt == nil || !v.Check.Printed {
		t.Fatalf("printed: %+v", v.Check)
	}

	off := false
	_, err = a.SetDispatchSettings(ctx, s.branchID, app.DispatchSettingsInput{HandoffCheck: &off}, s.staff)
	noErr(t, err)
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
	if v, err = a.RiderChat(ctx, app.RiderChatViewer{RiderID: s.rider1}, o.ID, 0); err != nil || v.OrderNo != o.OrderNo {
		t.Fatalf("on the way: %q %v", v.OrderNo, err)
	}

	// a pickup order has no rider and nothing to check
	on := true
	_, err = a.SetDispatchSettings(ctx, s.branchID, app.DispatchSettingsInput{HandoffCheck: &on}, s.staff)
	noErr(t, err)
	p := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	p, err = a.Accept(ctx, p.ID, p.Version, s.staff)
	noErr(t, err)
	p, err = a.Pack(ctx, p.ID, 1, p.ManifestVersion, s.staff)
	noErr(t, err)
	p, err = a.StaffHandoff(ctx, p.ID, s.staff)
	noErr(t, err)
	if p.FulfillmentStatus != "picked_up" {
		t.Fatalf("collected at the counter: %s", p.FulfillmentStatus)
	}
}
