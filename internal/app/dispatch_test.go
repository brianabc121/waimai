package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// readyPack marks every item of the order ready and packs it.
func readyPack(t *testing.T, o *app.Order, actor app.Actor) *app.Order {
	t.Helper()
	a, ctx := testApp, context.Background()
	var err error
	for _, it := range o.Items {
		if it.PrepStatus != "ready" && it.PrepStatus != "voided" && it.PrepStatus != "cancelled" {
			o, err = a.SetItemStatus(ctx, o.ID, it.ID, "ready", actor)
			noErr(t, err)
		}
	}
	o, err = a.Pack(ctx, o.ID, 1, o.ManifestVersion, actor)
	noErr(t, err)
	return o
}

func detailOf(t *testing.T, err error) map[string]any {
	t.Helper()
	var ae *app.Error
	if !errors.As(err, &ae) {
		t.Fatalf("not an app error: %v", err)
	}
	d, _ := ae.Details.(map[string]any)
	return d
}

func auditOf(t *testing.T, orderID int64, action string) map[string]any {
	t.Helper()
	var d map[string]any
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT detail FROM audit_logs WHERE order_id=$1 AND action=$2
		ORDER BY id DESC LIMIT 1`, orderID, action).Scan(&d))
	return d
}

// brian 2026-12-16: an order gets a rider once it is packed
// (docs/DISPATCH_DESIGN.md §7.3). An add-on after that sends it back to be
// packed again; the rider keeps it and cannot be changed, only taken off (Q19).
func TestDispatchRiderOnlyWhenPacked(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	o := s.place(t, "delivery", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}})
	o, err := a.Accept(ctx, o.ID, o.Version, s.staff)
	noErr(t, err)
	_, err = a.AssignRider(ctx, o.ID, s.rider1, s.staff)
	wantCode(t, err, "ITEMS_NOT_READY")
	_, err = a.BatchAssign(ctx, s.branchID, uniq("k"), app.DispatchAssign{RiderID: s.rider1,
		Orders: []app.DispatchPick{{ID: o.ID}}}, s.staff)
	wantCode(t, err, "ITEMS_NOT_READY")
	if d := detailOf(t, err); d["public_no"] != o.PublicNo {
		t.Fatalf("the refusal names the order: %+v", d)
	}
	// half the order made is still not made
	o, err = a.SetItemStatus(ctx, o.ID, o.Items[0].ID, "ready", s.staff)
	noErr(t, err)
	_, err = a.AssignRider(ctx, o.ID, s.rider1, s.staff)
	wantCode(t, err, "ITEMS_NOT_READY")

	o = readyPack(t, o, s.staff)
	o, err = a.AssignRider(ctx, o.ID, s.rider1, s.staff)
	noErr(t, err)
	if o.Delivery == nil || o.Delivery.RiderID != s.rider1 {
		t.Fatalf("assigned: %+v", o.Delivery)
	}

	// an add-on: back to the kitchen, the rider stays
	o, err = staffAddon(ctx, o.ID, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}}}, s.staff)
	noErr(t, err)
	if o.FulfillmentStatus != "none" || o.Delivery == nil || o.Delivery.RiderID != s.rider1 {
		t.Fatalf("after an add-on: %s %+v", o.FulfillmentStatus, o.Delivery)
	}
	_, err = a.AssignRider(ctx, o.ID, s.rider2, s.staff)
	wantCode(t, err, "ITEMS_NOT_READY")
	// but the rider can be taken off
	o, err = a.UnassignRider(ctx, o.ID, s.staff)
	noErr(t, err)
	if o.Delivery != nil {
		t.Fatalf("taken off: %+v", o.Delivery)
	}
	o = readyPack(t, o, s.staff)
	o, err = a.AssignRider(ctx, o.ID, s.rider2, s.staff)
	noErr(t, err)
	if o.Delivery == nil || o.Delivery.RiderID != s.rider2 || o.Delivery.Status != "assigned" {
		t.Fatalf("assigned again: %+v", o.Delivery)
	}
}

// fakePushOn puts a fake push sender in place for one test. What earlier
// tests queued runs first, and keys saved since are read now: a job that
// reads the keys again (freshSettings: translations, menu images) puts the
// configured senders back in place, and with a stale signature it would do
// so in the middle of this test, the push then sent to nobody.
func fakePushOn(t *testing.T, a *app.App) *fakePush {
	t.Helper()
	ctx := context.Background()
	noErr(t, a.RunJobs(ctx))
	changed, err := a.SettingsChanged(ctx)
	noErr(t, err)
	if changed {
		noErr(t, a.ReloadSettings(ctx))
	}
	push := &fakePush{}
	a.Push = map[string]app.PushSender{"android": push}
	t.Cleanup(func() { a.Push = nil })
	return push
}

// Several packed orders go to one rider in one tap (§7.1): all or none, one
// push for the lot, a second tap with the same key changes nothing, and an
// order someone gave away meanwhile stops the batch.
func TestDispatchBatchAssign(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	push := fakePushOn(t, a)
	_, err := a.RegisterDevice(ctx, s.rider1, "android", uniq("tok"), "1.0", "")
	noErr(t, err)
	_, err = a.RegisterDevice(ctx, s.rider2, "android", uniq("tok"), "1.0", "")
	noErr(t, err)

	packed := func() *app.Order {
		o := s.place(t, "delivery", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
		o, err := a.Accept(ctx, o.ID, o.Version, s.staff)
		noErr(t, err)
		return readyPack(t, o, s.staff)
	}
	o1, o2, o3 := packed(), packed(), packed()
	noErr(t, a.RunJobs(ctx))
	push.take()

	key := uniq("k")
	in := app.DispatchAssign{RiderID: s.rider1, Orders: []app.DispatchPick{{ID: o2.ID}, {ID: o1.ID}}}
	got, err := a.BatchAssign(ctx, s.branchID, key, in, s.staff)
	noErr(t, err)
	if len(got) != 2 || got[0].ID != o1.ID || got[1].ID != o2.ID {
		t.Fatalf("batch: %d orders", len(got))
	}
	for _, o := range got {
		if o.Delivery == nil || o.Delivery.RiderID != s.rider1 || o.FulfillmentStatus != "awaiting_handoff" {
			t.Fatalf("%s: %+v %s", o.PublicNo, o.Delivery, o.FulfillmentStatus)
		}
	}
	noErr(t, a.RunJobs(ctx))
	msgs := push.take()
	if len(msgs) != 1 || msgs[0].Title != "New delivery" || msgs[0].Body != o1.PublicNo+" · "+o2.PublicNo {
		t.Fatalf("one push for the lot: %+v", msgs)
	}
	// the same tap again: nothing more
	_, err = a.BatchAssign(ctx, s.branchID, key, in, s.staff)
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	if msgs = push.take(); len(msgs) != 0 {
		t.Fatalf("a replay pushed %+v", msgs)
	}

	// The screen still showed o2 without a rider: the batch stops, and o1,
	// which went first, is not given to rider 2 either.
	_, err = a.BatchAssign(ctx, s.branchID, uniq("k"), app.DispatchAssign{RiderID: s.rider2,
		Orders: []app.DispatchPick{{ID: o1.ID, Was: s.rider1}, {ID: o2.ID}}}, s.staff)
	wantCode(t, err, "TAKEN")
	if d := detailOf(t, err); d["public_no"] != o2.PublicNo || d["rider_name"] != "R1" {
		t.Fatalf("the refusal names the order and its rider: %+v", d)
	}
	o1, err = a.GetOrder(ctx, o1.ID)
	noErr(t, err)
	if o1.Delivery.RiderID != s.rider1 {
		t.Fatal("a refused batch must change nothing")
	}
	// another store's order is not found; a picked twice is refused
	other := newStore(t, true)
	ox := other.place(t, "delivery", []app.QuoteLineInput{{ItemID: other.water, Qty: 1}})
	_, err = a.BatchAssign(ctx, s.branchID, uniq("k"), app.DispatchAssign{RiderID: s.rider2,
		Orders: []app.DispatchPick{{ID: ox.ID}}}, s.staff)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.BatchAssign(ctx, s.branchID, uniq("k"), app.DispatchAssign{RiderID: s.rider2,
		Orders: []app.DispatchPick{{ID: o3.ID}, {ID: o3.ID}}}, s.staff)
	wantCode(t, err, "VALIDATION")

	// handed over at once: the rider is at the counter
	got, err = a.BatchAssign(ctx, s.branchID, uniq("k"), app.DispatchAssign{RiderID: s.rider2, Handoff: true,
		Orders: []app.DispatchPick{{ID: o3.ID, CheckDigits: tailOf(o3)}}}, s.staff)
	noErr(t, err)
	if got[0].FulfillmentStatus != "out_for_delivery" || got[0].Delivery.Status != "picked_up" {
		t.Fatalf("assigned and handed over: %s %+v", got[0].FulfillmentStatus, got[0].Delivery)
	}
	b, err := a.Dispatch(ctx, s.branchID)
	noErr(t, err)
	if len(b.AtStore) != 1 || b.AtStore[0] != o3.ID {
		t.Fatalf("o3 is at the store with its rider: %v", b.AtStore)
	}
}

// Taking back: the rider off an order not collected (§8 Q9), a handover by
// mistake while the rider is still at the store (Q10), and a failed delivery
// reported by the store for the rider.
func TestDispatchTakeBack(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	push := fakePushOn(t, a)
	_, err := a.RegisterDevice(ctx, s.rider1, "android", uniq("tok"), "1.0", "")
	noErr(t, err)

	o := s.packed(t, s.rider1)
	taskID := o.Delivery.ID
	noErr(t, a.RunJobs(ctx))
	push.take()

	// ---- unassign ----
	o, err = a.UnassignRider(ctx, o.ID, s.staff)
	noErr(t, err)
	if o.Delivery != nil || o.FulfillmentStatus != "awaiting_handoff" {
		t.Fatalf("unassigned: %+v %s", o.Delivery, o.FulfillmentStatus)
	}
	noErr(t, a.RunJobs(ctx))
	if msgs := push.take(); len(msgs) != 1 || msgs[0].Title != "You no longer deliver this order" {
		t.Fatalf("the rider is told: %+v", msgs)
	}
	if d := auditOf(t, o.ID, "delivery.unassigned"); d["rider_id"] != float64(s.rider1) {
		t.Fatalf("audit: %+v", d)
	}
	_, err = checkedPickup(a, ctx, taskID, s.rider1)
	wantCode(t, err, "NOT_ASSIGNED")
	_, err = a.UnassignRider(ctx, o.ID, s.staff)
	wantCode(t, err, "NO_RIDER")
	_, err = checkedHandoff(a, ctx, o.ID, s.staff)
	wantCode(t, err, "INVALID_STATE")

	// ---- undo a handover while the rider is at the store ----
	o, err = a.AssignRider(ctx, o.ID, s.rider1, s.staff)
	noErr(t, err)
	o, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	_, err = a.UnassignRider(ctx, o.ID, s.staff)
	wantCode(t, err, "RIDER_HAS_IT")
	noErr(t, a.RunJobs(ctx))
	push.take()
	o, err = a.UndoHandoff(ctx, o.ID, s.staff)
	noErr(t, err)
	if o.FulfillmentStatus != "awaiting_handoff" || o.Delivery.Status != "assigned" || o.Delivery.RiderID != s.rider1 {
		t.Fatalf("back on the counter: %s %+v", o.FulfillmentStatus, o.Delivery)
	}
	noErr(t, a.RunJobs(ctx))
	if msgs := push.take(); len(msgs) != 1 || msgs[0].Title != "Not yet: put this order back on the counter" {
		t.Fatalf("the rider is told: %+v", msgs)
	}
	var open int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM rider_trip_orders WHERE order_id=$1 AND outcome=''`, o.ID).Scan(&open))
	if open != 0 {
		t.Fatal("the order should leave the rider's trip")
	}
	_, err = a.UndoHandoff(ctx, o.ID, s.staff)
	wantCode(t, err, "INVALID_STATE")

	// once the rider left, it cannot be taken back
	o, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE rider_trips SET status='out', left_store_at=now()
		WHERE rider_id=$1 AND status='loading'`, s.rider1)
	noErr(t, err)
	_, err = a.UndoHandoff(ctx, o.ID, s.staff)
	wantCode(t, err, "RIDER_LEFT")

	// ---- the store reports the delivery failed for the rider ----
	noErr(t, a.RunJobs(ctx))
	push.take()
	_, err = a.StaffFail(ctx, o.ID, app.FailInput{Code: "other", Reason: "  "}, s.staff)
	wantCode(t, err, "VALIDATION")
	_, err = a.StaffFail(ctx, o.ID, app.FailInput{Code: "other", Reason: strings.Repeat("长", 201)}, s.staff)
	wantCode(t, err, "VALIDATION")
	o, err = a.StaffFail(ctx, o.ID, app.FailInput{Code: "other", Reason: "rider's phone is dead"}, s.staff)
	noErr(t, err)
	if o.FulfillmentStatus != "delivery_failed" || o.Delivery.Status != "failed" || o.Delivery.FailReason != "rider's phone is dead" {
		t.Fatalf("failed: %s %+v", o.FulfillmentStatus, o.Delivery)
	}
	if d := auditOf(t, o.ID, "delivery.failed"); d["rider_id"] != float64(s.rider1) || d["reason"] != "rider's phone is dead" {
		t.Fatalf("audit names the rider it was for: %+v", d)
	}
	noErr(t, a.RunJobs(ctx))
	if msgs := push.take(); len(msgs) != 1 || msgs[0].Title != "The store reported this delivery failed for you: bring it back" {
		t.Fatalf("the rider is told: %+v", msgs)
	}
	// twice is the same; then it goes out again as before
	_, err = a.StaffFail(ctx, o.ID, app.FailInput{Code: "other", Reason: "again"}, s.staff)
	noErr(t, err)
	o, err = a.Redeliver(ctx, o.ID, s.rider2, s.staff)
	noErr(t, err)
	if o.FulfillmentStatus != "awaiting_handoff" || o.Delivery.RiderID != s.rider2 {
		t.Fatalf("sent again: %s %+v", o.FulfillmentStatus, o.Delivery)
	}
	// an order not out cannot be failed by the store
	_, err = a.StaffFail(ctx, o.ID, app.FailInput{Code: "other", Reason: "x"}, s.staff)
	wantCode(t, err, "INVALID_STATE")
}

// The board (§6): what each column holds, when each order was promised, the
// orders still at the store and the counts on top; and the most a trip
// holds before the desk warns.
func TestDispatchBoard(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	_, err := a.DB.Exec(ctx, `UPDATE delivery_zones SET eta_minutes=25 WHERE id=$1`, s.zoneID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET prep_minutes=20 WHERE id=$1`, s.branchID)
	noErr(t, err)

	pending := s.place(t, "delivery", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	cooking := s.place(t, "delivery", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}})
	cooking, err = a.Accept(ctx, cooking.ID, cooking.Version, s.staff)
	noErr(t, err)
	waiting := s.packed(t, s.rider1)
	gone := s.packed(t, s.rider2)
	_, err = checkedPickup(a, ctx, gone.Delivery.ID, s.rider2)
	noErr(t, err)
	pickup := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	_, err = a.Accept(ctx, pickup.ID, pickup.Version, s.staff)
	noErr(t, err)
	done := s.packed(t, s.rider1)
	_, err = checkedPickup(a, ctx, done.Delivery.ID, s.rider1)
	noErr(t, err)
	_, err = a.RiderDeliver(ctx, done.Delivery.ID, s.rider1, done.Totals.Total)
	noErr(t, err)

	b, err := a.Dispatch(ctx, s.branchID)
	noErr(t, err)
	on := map[int64]string{}
	for _, o := range b.Orders {
		on[o.ID] = o.FulfillmentStatus
	}
	if len(on) != 3 || on[cooking.ID] != "none" || on[waiting.ID] != "awaiting_handoff" || on[gone.ID] != "out_for_delivery" {
		t.Fatalf("board: %v", on)
	}
	if b.Pending != 1 || b.DeliveredToday != 1 || b.TripMax != app.TripMaxDefault {
		t.Fatalf("counts: pending %d delivered %d trip max %d", b.Pending, b.DeliveredToday, b.TripMax)
	}
	// accepted + 20 minutes to make + 25 on the road
	cooking, err = a.GetOrder(ctx, cooking.ID)
	noErr(t, err)
	if p, ok := b.Promise[cooking.ID]; !ok || p.Sub(*cooking.AcceptedAt).Round(time.Second) != 45*time.Minute {
		t.Fatalf("promised: %v (accepted %v)", p, cooking.AcceptedAt)
	}
	if len(b.AtStore) != 1 || b.AtStore[0] != gone.ID {
		t.Fatalf("still at the store: %v", b.AtStore)
	}
	_ = pending

	wantCode(t, a.SetTripMax(ctx, s.branchID, 0, s.staff), "VALIDATION")
	wantCode(t, a.SetTripMax(ctx, s.branchID, 21, s.staff), "VALIDATION")
	noErr(t, a.SetTripMax(ctx, s.branchID, 5, s.staff))
	b, err = a.Dispatch(ctx, s.branchID)
	noErr(t, err)
	if b.TripMax != 5 {
		t.Fatalf("trip max: %d", b.TripMax)
	}
}

// The desk moves riders within the queue with a reason (§22): saved per
// store, audited, refused on a stale view, and dropped once a rider's wait
// starts again.
func TestRiderQueueAdjustment(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	for _, id := range []int64{s.rider1, s.rider2} {
		_, err := a.SetDuty(ctx, id, true, "")
		noErr(t, err)
	}
	_, err := a.DB.Exec(ctx, `UPDATE rider_status SET duty_since=now()-interval '10 minutes' WHERE user_id=$1`, s.rider1)
	noErr(t, err)
	in := app.RiderQueueChange{Before: []int64{s.rider1, s.rider2}, Order: []int64{s.rider2, s.rider1}, Reason: "  吃饭  "}
	actor := app.Actor{Type: "staff"}
	missing := in
	missing.Reason = "   "
	if err := a.SetRiderQueue(ctx, s.branchID, missing, actor); err == nil {
		t.Fatal("a reason is required")
	}
	invalid := in
	invalid.Order = []int64{s.rider2, s.rider2}
	if err := a.SetRiderQueue(ctx, s.branchID, invalid, actor); err == nil {
		t.Fatal("each waiting rider must appear exactly once")
	}
	noErr(t, a.SetRiderQueue(ctx, s.branchID, in, actor))
	b, err := a.Dispatch(ctx, s.branchID)
	noErr(t, err)
	first := b.Riders[0]
	if first.ID != s.rider2 || !first.Next || first.QueueAdjustment == nil ||
		first.QueueAdjustment.From != 2 || first.QueueAdjustment.To != 1 || first.QueueAdjustment.Reason != "吃饭" {
		t.Fatalf("wrong next rider or adjustment: %+v", first)
	}
	var reason string
	noErr(t, a.DB.QueryRow(ctx, `SELECT detail->>'reason' FROM audit_logs
		WHERE branch_id=$1 AND action='dispatch.rider_queue'`, s.branchID).Scan(&reason))
	if reason != "吃饭" {
		t.Fatalf("audit reason: %q", reason)
	}
	if err := a.SetRiderQueue(ctx, s.branchID, in, actor); err == nil {
		t.Fatal("stale order was accepted")
	}
	// A new turn uses the normal waiting order rather than inheriting the old override.
	_, err = a.DB.Exec(ctx, `UPDATE rider_status SET duty_since=now() WHERE user_id=$1`, s.rider2)
	noErr(t, err)
	queue, _, err := a.RiderQueue(ctx, s.branchID)
	noErr(t, err)
	if queue[0].ID != s.rider1 || !queue[0].Next || queue[1].QueueAdjustment != nil {
		t.Fatalf("old position carried over into a new turn: %+v", queue)
	}
}

// The riders in turn (§7.2, Q5): free at the store, waiting longest first;
// then far from the store; on a trip by when they should be back; out of
// contact; off duty. The first is marked next.
func TestRiderQueue(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	const lat, lng = 14.55, 121.02
	_, err := a.DB.Exec(ctx, `UPDATE branches SET lat=$2, lng=$3 WHERE id=$1`, s.branchID, lat, lng)
	noErr(t, err)
	rider := func(name string) int64 {
		id, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: uniq("r"), Password: "password1", DisplayName: name, Role: "rider"})
		noErr(t, err)
		return id
	}
	early, late, far, out := rider("Early"), rider("Late"), rider("Far"), rider("Out")
	now := time.Now()
	for id, p := range map[int64][2]float64{early: {lat, lng}, late: {lat + 0.0005, lng}, far: {lat + 0.03, lng}, out: {lat + 0.02, lng}} {
		_, err = a.SetDuty(ctx, id, true, "")
		noErr(t, err)
		_, err = a.ReportLocations(ctx, id, []app.LocationPoint{{Lat: p[0], Lng: p[1], At: now}})
		noErr(t, err)
	}
	// Only how long one has waited counts (brian 2026-12-17): Far came on
	// 90 minutes ago and is 3 km off, yet first; Early came on an hour ago;
	// Late came on 40 minutes ago but was back from a trip 10 minutes ago.
	// Out came on two hours ago but is on a trip: after them all.
	_, err = a.DB.Exec(ctx, `UPDATE rider_status SET duty_since = now() - interval '90 minutes' WHERE user_id=$1`, far)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE rider_status SET duty_since = now() - interval '120 minutes' WHERE user_id=$1`, out)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE rider_status SET duty_since = now() - interval '60 minutes' WHERE user_id=$1`, early)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE rider_status SET duty_since = now() - interval '40 minutes' WHERE user_id=$1`, late)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO rider_trips (branch_id, rider_id, status, end_reason, started_at, left_store_at, ended_at, returned_at)
		VALUES ($1, $2, 'done', 'returned', now() - interval '50 minutes', now() - interval '45 minutes',
			now() - interval '10 minutes', now() - interval '10 minutes')`, s.branchID, late)
	noErr(t, err)
	// Out left 10 minutes ago on a 30-minute round trip: back in 20.
	_, err = a.DB.Exec(ctx, `INSERT INTO rider_trips (branch_id, rider_id, status, started_at, left_store_at, planned_duration_s)
		VALUES ($1, $2, 'out', now() - interval '12 minutes', now() - interval '10 minutes', 1800)`, s.branchID, out)
	noErr(t, err)
	o := s.packed(t, s.rider1) // rider1 is off duty but has one waiting
	_ = o

	q, store, err := a.RiderQueue(ctx, s.branchID)
	noErr(t, err)
	if store == nil {
		t.Fatal("the store position")
	}
	names := []string{}
	byName := map[string]app.QueuedRider{}
	for _, r := range q {
		names = append(names, r.DisplayName+":"+r.State)
		byName[r.DisplayName] = r
	}
	// the two off duty come last, in the order of the rider board
	want := "Far:away Early:in Late:in Out:out"
	if len(names) != 6 || strings.Join(names[:4], " ") != want || byName["R1"].State != "off" || byName["R2"].State != "off" {
		t.Fatalf("queue %v, want %s", names, want)
	}
	if !byName["Far"].Next || byName["Early"].Next {
		t.Fatal("Far is next")
	}
	if s := byName["Late"].Since; s == nil || time.Since(*s) < 9*time.Minute || time.Since(*s) > 11*time.Minute {
		t.Fatalf("Late at the store since %v", s)
	}
	if b := byName["Out"].BackAt; b == nil || time.Until(*b) < 19*time.Minute || time.Until(*b) > 21*time.Minute {
		t.Fatalf("Out back at %v", b)
	}
	if byName["R1"].Waiting != 1 {
		t.Fatalf("R1 has one to collect: %d", byName["R1"].Waiting)
	}
	// only a rider on a trip: nobody is next until one is back
	for _, id := range []int64{early, late, far} {
		_, err = a.SetDuty(ctx, id, false, "")
		noErr(t, err)
	}
	q, _, err = a.RiderQueue(ctx, s.branchID)
	noErr(t, err)
	if q[0].DisplayName != "Out" || q[0].Next {
		t.Fatalf("only Out on duty, out on a trip: %s first, next %v", q[0].DisplayName, q[0].Next)
	}
	// Going off duty leaves the trip open if the rider still has an order to deliver.
	pending := s.packed(t, out)
	_, err = a.DB.Exec(ctx, `INSERT INTO rider_trip_orders (trip_id, order_id, picked_up_at)
		SELECT id, $2, now() FROM rider_trips WHERE rider_id=$1 AND status='out'`, out, pending.ID)
	noErr(t, err)
	_, err = a.SetDuty(ctx, out, false, "")
	noErr(t, err)
	q, _, err = a.RiderQueue(ctx, s.branchID)
	noErr(t, err)
	for _, r := range q {
		if r.Next {
			t.Fatalf("%s is next while off duty", r.DisplayName)
		}
		if r.ID == out && (r.State != "off" || r.LeftAt == nil || r.Carrying != 1) {
			t.Fatalf("off-duty rider should still be out with one order: %+v", r)
		}
	}
}
