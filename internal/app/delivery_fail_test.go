package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// failOrder places a delivery of a signed-in customer (phone), packs it,
// gives it to the rider and has them take it out; the order's link comes
// with it.
func failOrder(t *testing.T, s *store, rider, customerID int64) (*app.Order, string) {
	t.Helper()
	a, ctx := testApp, context.Background()
	q := s.quote(t, "delivery", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	p, err := a.PlaceOrder(ctx, s.slug, "+639170000001", uniq("k"),
		app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann", AddressLine: "1 Main St"})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE orders SET customer_id=$2 WHERE id=$1`, p.OrderID, customerID)
	noErr(t, err)
	o, err := a.Accept(ctx, p.OrderID, 0, s.staff)
	noErr(t, err)
	o, err = a.Pack(ctx, o.ID, 1, o.ManifestVersion, s.staff)
	noErr(t, err)
	o, err = a.AssignRider(ctx, o.ID, rider, s.staff)
	noErr(t, err)
	o, err = checkedPickup(a, ctx, o.Delivery.ID, rider)
	noErr(t, err)
	return o, p.AccessToken
}

// orderMessage is the newest message about the order in its customer's box.
func orderMessage(t *testing.T, orderID int64) (string, map[string]string) {
	t.Helper()
	var key string
	var args map[string]string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT m.msg_key, m.msg_args FROM customer_messages m
		JOIN orders o ON o.customer_id = m.customer_id WHERE o.id=$1 AND m.msg_args->>'no' = o.public_no
		ORDER BY m.id DESC LIMIT 1`, orderID).Scan(&key, &args))
	return key, args
}

// pushQueued says a reminder of the event waits for the customer's phone.
func pushQueued(t *testing.T, customerID int64, event string) bool {
	t.Helper()
	var n int
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*) FROM jobs WHERE kind='order_push'
		AND (payload->>'customer_id')::bigint=$1 AND payload->>'event'=$2`, customerID, event).Scan(&n))
	return n > 0
}

// The rider who cannot reach the customer waits at the door first, with a
// photo (docs/DELIVERY_FAIL_DESIGN.md §4.1, Q1–Q3); the customer is told and
// can ask for it again (§4.2, Q4, Q5); the store sees why (§4.3).
func TestDeliveryFailWait(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	cid, phone := customer(t)
	o, token := failOrder(t, s, s.rider1, cid)
	task := o.Delivery.ID
	if o.Delivery.WaitFor != 10 || o.Delivery.WaitStartedAt != nil {
		t.Fatalf("the store's riders wait 10 minutes, not yet: %+v", o.Delivery)
	}

	// cannot reach: not before the wait
	_, err := a.RiderFail(ctx, task, s.rider1, app.FailInput{Code: "unreachable"})
	wantCode(t, err, "WAIT_NOT_OVER")
	if d := detailOf(t, err); d["started"] != false || d["left"] != 600 {
		t.Fatalf("the whole wait is left: %+v", d)
	}
	// the wait: arrived, the customer told at once
	o, err = a.RiderWait(ctx, task, s.rider1, nil)
	noErr(t, err)
	if o.FulfillmentStatus != "arrived" || o.Delivery.Status != "arrived" || o.Delivery.WaitStartedAt == nil || o.Delivery.WaitMinutes != 10 {
		t.Fatalf("waiting: %s %+v", o.FulfillmentStatus, o.Delivery)
	}
	if k, args := orderMessage(t, o.ID); k != "order.rider_waiting" || args["n"] != "10" {
		t.Fatalf("the customer is told: %s %+v", k, args)
	}
	if !pushQueued(t, cid, "rider_waiting") {
		t.Fatal("the customer's phone is told too")
	}
	if d := auditOf(t, o.ID, "delivery.wait"); d["minutes"] != float64(10) {
		t.Fatalf("audit: %+v", d)
	}
	started := *o.Delivery.WaitStartedAt
	o, err = a.RiderWait(ctx, task, s.rider1, nil)
	noErr(t, err)
	if !o.Delivery.WaitStartedAt.Equal(started) {
		t.Fatal("a second wait changes nothing")
	}
	// calls and texts are counted
	_, err = a.RiderContact(ctx, task, s.rider1, "call")
	noErr(t, err)
	_, err = a.RiderContact(ctx, task, s.rider1, "call")
	noErr(t, err)
	o, err = a.RiderContact(ctx, task, s.rider1, "text")
	noErr(t, err)
	if o.Delivery.Calls != 2 || o.Delivery.Texts != 1 {
		t.Fatalf("counted: %+v", o.Delivery)
	}
	_, err = a.RiderContact(ctx, task, s.rider1, "visit")
	wantCode(t, err, "VALIDATION")
	_, err = a.RiderContact(ctx, task, s.rider2, "call")
	wantCode(t, err, "NOT_ASSIGNED")

	// still waiting
	_, err = a.RiderFail(ctx, task, s.rider1, app.FailInput{Code: "unreachable"})
	wantCode(t, err, "WAIT_NOT_OVER")
	if d := detailOf(t, err); d["started"] != true || d["left"].(int) < 590 {
		t.Fatalf("about 10 minutes are left: %+v", d)
	}
	// the wait is over: a photo at the door first
	_, err = a.DB.Exec(ctx, `UPDATE delivery_tasks SET wait_started_at = now() - interval '11 minutes' WHERE id=$1`, task)
	noErr(t, err)
	_, err = a.RiderFail(ctx, task, s.rider1, app.FailInput{Code: "unreachable"})
	wantCode(t, err, "PHOTO_REQUIRED")
	_, err = a.SaveProof(ctx, task, s.rider1, app.Upload{Data: smallJPEG(t)})
	noErr(t, err)
	o, err = a.RiderFail(ctx, task, s.rider1, app.FailInput{Code: "unreachable", Reason: "  rang the bell  "})
	noErr(t, err)
	if o.FulfillmentStatus != "delivery_failed" || o.Delivery.FailCode != "unreachable" || o.Delivery.FailReason != "rang the bell" ||
		o.Delivery.FailedAt == nil || o.Delivery.FailedBy != "R1" || o.FailFault != "customer" || o.Delivery.PhotoLater {
		t.Fatalf("failed: %s %s %+v", o.FulfillmentStatus, o.FailFault, o.Delivery)
	}
	if o.Delivery.RemindAt == nil || o.Delivery.RemindAt.Sub(*o.Delivery.FailedAt) != 15*time.Minute {
		t.Fatalf("the store is reminded 15 minutes after: %+v", o.Delivery.RemindAt)
	}
	if k, args := orderMessage(t, o.ID); k != "order.delivery_failed" || args["code"] != "unreachable" {
		t.Fatalf("the customer is told why: %s %+v", k, args)
	}
	if !pushQueued(t, cid, "delivery_failed") {
		t.Fatal("the customer's phone is told too")
	}
	if d := auditOf(t, o.ID, "delivery.failed"); d["code"] != "unreachable" || d["reason"] != "rang the bell" {
		t.Fatalf("audit: %+v", d)
	}
	// a second report is the same
	_, err = a.RiderFail(ctx, task, s.rider1, app.FailInput{Code: "other", Reason: "x"})
	noErr(t, err)
	// the count stops with the delivery
	o, err = a.RiderContact(ctx, task, s.rider1, "call")
	noErr(t, err)
	if o.Delivery.Calls != 2 {
		t.Fatal("nothing is counted on a failed delivery")
	}

	// the customer may change the address (a request) and ask for it again
	win, err := a.CustomerEditWindow(ctx, token, phone)
	noErr(t, err)
	if win.Mode != "request" || win.Why != "" {
		t.Fatalf("a failed delivery's customer asks to change it: %+v", win)
	}
	o, err = a.CustomerRedeliver(ctx, token)
	noErr(t, err)
	if o.RedeliverAskedAt == nil {
		t.Fatal("the store sees the customer asked")
	}
	_, err = a.CustomerRedeliver(ctx, token)
	wantCode(t, err, "ASKED_ALREADY")
	_, err = a.CustomerRedeliver(ctx, "nope")
	wantCode(t, err, "NOT_FOUND")

	// the store sees it on the board, and on the counting sheet
	b, err := a.Dispatch(ctx, s.branchID)
	noErr(t, err)
	if b.FailWait != 10 || b.FailRemind != 15 {
		t.Fatalf("the store's minutes: %d %d", b.FailWait, b.FailRemind)
	}
	sheet, err := a.ShiftCountSheet(ctx, s.branchID, "")
	noErr(t, err)
	if len(sheet.Failed) != 1 || sheet.Failed[0].PublicNo != o.PublicNo || sheet.Failed[0].Code != "unreachable" {
		t.Fatalf("the counting sheet lists it: %+v", sheet.Failed)
	}

	// sent again: the wait, the counts and the customer's ask start over;
	// whose fault it was stays
	o, err = a.Redeliver(ctx, o.ID, s.rider1, s.staff)
	noErr(t, err)
	if o.Delivery.WaitStartedAt != nil || o.Delivery.Calls != 0 || o.Delivery.FailCode != "" || o.Delivery.FailedAt != nil ||
		o.RedeliverAskedAt != nil || o.FailFault != "customer" {
		t.Fatalf("again: %s %+v", o.FailFault, o.Delivery)
	}
	_, err = a.CustomerRedeliver(ctx, token)
	wantCode(t, err, "INVALID_STATE")

	// refused: no wait, but a photo of this trip (the last one's does not count)
	o, err = checkedPickup(a, ctx, task, s.rider1)
	noErr(t, err)
	_, err = a.RiderFail(ctx, task, s.rider1, app.FailInput{Code: "refused"})
	wantCode(t, err, "PHOTO_REQUIRED")
	// taken without signal: the phone sends it later
	o, err = a.RiderFail(ctx, task, s.rider1, app.FailInput{Code: "refused", PhotoLater: true})
	noErr(t, err)
	if !o.Delivery.PhotoLater || o.FailFault != "customer" {
		t.Fatalf("the photo comes later: %+v", o.Delivery)
	}
	o, err = a.SaveProof(ctx, task, s.rider1, app.Upload{Data: smallJPEG(t)})
	noErr(t, err)
	if o.Delivery.PhotoLater || o.Delivery.ProofAt == nil {
		t.Fatalf("the photo came: %+v", o.Delivery)
	}
}

// A wait started on a phone without signal counts from when the phone says,
// never before the order left nor more than an hour back; the desk reports
// for the rider without a wait or a photo, the vehicle is the store's fault.
func TestDeliveryFailOffline(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	cid, _ := customer(t)
	o, _ := failOrder(t, s, s.rider1, cid)
	task := o.Delivery.ID
	_, err := a.DB.Exec(ctx, `UPDATE delivery_tasks SET picked_up_at = now() - interval '30 minutes' WHERE id=$1`, task)
	noErr(t, err)
	at := time.Now().Add(-12 * time.Minute)
	o, err = a.RiderWait(ctx, task, s.rider1, &at)
	noErr(t, err)
	if d := o.Delivery.WaitStartedAt.Sub(at); d > time.Millisecond || d < -time.Millisecond {
		t.Fatalf("from when the phone says: %v, not %v", o.Delivery.WaitStartedAt, at)
	}
	o, err = a.RiderFail(ctx, task, s.rider1, app.FailInput{Code: "unreachable", PhotoLater: true})
	noErr(t, err)
	if o.FulfillmentStatus != "delivery_failed" {
		t.Fatal("the wait was over")
	}

	// never before the order left
	o2, _ := failOrder(t, s, s.rider2, cid)
	early := time.Now().Add(-50 * time.Minute)
	o2, err = a.RiderWait(ctx, o2.Delivery.ID, s.rider2, &early)
	noErr(t, err)
	if o2.Delivery.WaitStartedAt.Before(*o2.Delivery.PickedUpAt) {
		t.Fatalf("not before the pickup: %v < %v", o2.Delivery.WaitStartedAt, o2.Delivery.PickedUpAt)
	}

	// the desk: why, no wait, no photo; the vehicle is the store's fault
	_, err = a.StaffFail(ctx, o2.ID, app.FailInput{Code: "nope"}, s.staff)
	wantCode(t, err, "VALIDATION")
	_, err = a.StaffFail(ctx, o2.ID, app.FailInput{Code: "other"}, s.staff)
	wantCode(t, err, "VALIDATION")
	o2, err = a.StaffFail(ctx, o2.ID, app.FailInput{Code: "vehicle", PhotoLater: true}, s.staff)
	noErr(t, err)
	if o2.FailFault != "store" || o2.Delivery.FailCode != "vehicle" || o2.Delivery.PhotoLater {
		t.Fatalf("the store's fault: %s %+v", o2.FailFault, o2.Delivery)
	}
	if k, args := orderMessage(t, o2.ID); k != "order.delivery_failed" || args["code"] != "vehicle" {
		t.Fatalf("the customer is told: %s %+v", k, args)
	}
}

// A customer's deliveries that failed through their fault are counted for
// the store, by phone or member, for 30 days (§4.6, Q9); the store's own
// minutes (§6).
func TestDeliveryFailRecord(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	cid, _ := customer(t)
	o, _ := failOrder(t, s, s.rider1, cid)
	o, err := a.StaffFail(ctx, o.ID, app.FailInput{Code: "refused"}, s.staff)
	noErr(t, err)
	// another order of the same phone
	next := s.place(t, "delivery", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	list, err := a.ListOrders(ctx, s.branchID, "active")
	noErr(t, err)
	for _, x := range list {
		switch x.ID {
		case next.ID:
			if x.FailRecord == nil || x.FailRecord.N != 1 {
				t.Fatalf("the next order shows the failure: %+v", x.FailRecord)
			}
		case o.ID:
			if x.FailRecord != nil {
				t.Fatalf("the order itself does not count: %+v", x.FailRecord)
			}
		}
	}
	r, err := a.OrderFailRecord(ctx, next.ID)
	noErr(t, err)
	if r.N != 1 || r.Orders[0].PublicNo != o.PublicNo || r.Orders[0].Code != "refused" || r.Orders[0].Closed {
		t.Fatalf("listed: %+v", r)
	}
	// the store's fault does not count; nor 31 days back
	_, err = a.DB.Exec(ctx, `UPDATE orders SET fail_fault='store' WHERE id=$1`, o.ID)
	noErr(t, err)
	r, err = a.OrderFailRecord(ctx, next.ID)
	noErr(t, err)
	if r.N != 0 {
		t.Fatalf("the store's fault: %+v", r)
	}
	_, err = a.DB.Exec(ctx, `UPDATE orders SET fail_fault='customer', created_at = now() - interval '31 days' WHERE id=$1`, o.ID)
	noErr(t, err)
	r, err = a.OrderFailRecord(ctx, next.ID)
	noErr(t, err)
	if r.N != 0 {
		t.Fatalf("31 days back: %+v", r)
	}

	// the store's minutes
	bad, good := 2, 5
	wantCode(t, a.SetDispatchSettings(ctx, s.branchID, app.DispatchSettingsInput{FailWait: &bad}, s.staff), "VALIDATION")
	big := 61
	wantCode(t, a.SetDispatchSettings(ctx, s.branchID, app.DispatchSettingsInput{FailRemind: &big}, s.staff), "VALIDATION")
	noErr(t, a.SetDispatchSettings(ctx, s.branchID, app.DispatchSettingsInput{FailWait: &good, FailRemind: &good}, s.staff))
	b, err := a.Dispatch(ctx, s.branchID)
	noErr(t, err)
	if b.FailWait != 5 || b.FailRemind != 5 {
		t.Fatalf("set: %d %d", b.FailWait, b.FailRemind)
	}
}
