package app_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/pricing"
)

// Review 21f1e0c (R11), batch 4: delivery, dispatch and the order desk. Each
// test is the case its finding gives, failing before the fix.

// B34+B35-8: a cursor past 2^31 was an INTERNAL: "$2 = 0" made the
// parameter an int4.
func TestReviewR11B4EventsCursorPastInt4(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, false)
	var merchant int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, s.branchID).Scan(&merchant))
	got, err := a.OpenEventsSince(ctx, merchant, nil, nil, app.OpenExportKinds, 3_000_000_000, 10)
	if err != nil || len(got) != 0 {
		t.Fatalf("events after evt_3000000000: %v, %v; want none and no fault", got, err)
	}
}

// B34+B35-9: the fifth rider moved to the front: one rider moved by hand,
// four pushed along. All five were marked as moved, with the reason.
func TestReviewR11B4QueueMarksWhoWasMoved(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	riders := []int64{s.rider1, s.rider2}
	for i := 3; i <= 5; i++ {
		id, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: uniq("r"), Password: "password1", DisplayName: fmt.Sprintf("R%d", i), Role: "rider"})
		noErr(t, err)
		riders = append(riders, id)
	}
	for i, id := range riders {
		_, err := a.SetDuty(ctx, id, true, "")
		noErr(t, err)
		// the first has waited the longest
		_, err = a.DB.Exec(ctx, `UPDATE rider_status SET duty_since=now()-make_interval(mins => $2) WHERE user_id=$1`, id, 50-10*i)
		noErr(t, err)
	}
	marked := func(step string) map[int64]*app.RiderQueueAdjustment {
		t.Helper()
		b, err := a.Dispatch(ctx, s.branchID)
		noErr(t, err)
		out := map[int64]*app.RiderQueueAdjustment{}
		for _, r := range b.Riders {
			if r.QueueAdjustment != nil {
				out[r.ID] = r.QueueAdjustment
			}
		}
		return out
	}
	order := func() []int64 {
		t.Helper()
		b, err := a.Dispatch(ctx, s.branchID)
		noErr(t, err)
		var out []int64
		for _, r := range b.Riders {
			if r.Since != nil {
				out = append(out, r.ID)
			}
		}
		return out
	}
	before := order()
	if fmt.Sprint(before) != fmt.Sprint(riders) {
		t.Fatalf("the queue: %v, want %v", before, riders)
	}
	actor := app.Actor{Type: "staff"}
	// the page says whom it moved
	front := []int64{riders[4], riders[0], riders[1], riders[2], riders[3]}
	noErr(t, a.SetRiderQueue(ctx, s.branchID, app.RiderQueueChange{Before: before, Order: front, Reason: "刚回来", Moved: []int64{riders[4]}}, actor))
	got := marked("the fifth to the front")
	if adj := got[riders[4]]; len(got) != 1 || adj == nil || adj.From != 5 || adj.To != 1 || adj.Reason != "刚回来" {
		t.Fatalf("moved by hand: %d marked, the fifth %+v; want only the fifth, 5 to 1", len(got), adj)
	}
	// a caller that names nobody: the fewest that make the new order. The
	// second (now third) goes to the back; the one moved before keeps its mark
	back := []int64{front[0], front[1], front[3], front[4], front[2]}
	noErr(t, a.SetRiderQueue(ctx, s.branchID, app.RiderQueueChange{Before: front, Order: back, Reason: "吃饭"}, actor))
	got = marked("the third to the back")
	if adj := got[front[2]]; len(got) != 2 || adj == nil || adj.From != 3 || adj.To != 5 || adj.Reason != "吃饭" ||
		got[riders[4]] == nil || got[riders[4]].Reason != "刚回来" {
		t.Fatalf("nobody named: %d marked, the one sent back %+v, the one moved before %+v", len(got), adj, got[riders[4]])
	}
	// a rider named who is not waiting is refused
	wantCode(t, a.SetRiderQueue(ctx, s.branchID, app.RiderQueueChange{Before: back, Order: front, Reason: "x", Moved: []int64{999999999}}, actor), "VALIDATION")
}

// B34+B35-10: a breakdown told to one store keeps the rider out of the queue
// of the other store they ride for too (the vehicle is broken wherever the
// rider is, RIDER_SWAP_DESIGN §4.5), but the record is not that store's: it
// was given the record's number and kind, with no card to clear it by. Now
// it is told only that there is one, and with which store.
func TestReviewR11B4TroubleSeenFromTheOtherStore(t *testing.T) {
	f := newJJTrip(t)
	g := f.gzShop
	ctx, a := context.Background(), mapsOn()
	tr := f.trouble(t)
	mid, _ := merchantOf(t, g.branchID)
	b2, err := a.CreateBranch(ctx, adminActor(t), mid, app.BranchInput{Name: "二店", Slug: uniq("b")})
	noErr(t, err)
	tamper(t, `INSERT INTO user_branch_roles (user_id, branch_id, role) VALUES ($1, $2, 'staff')`, f.rider1, b2)
	tamper(t, `INSERT INTO staff_posts (user_id, branch_id, kind) VALUES ($1, $2, 'rider')`, f.rider1, b2)

	line := func(branch int64) app.QueuedRider {
		t.Helper()
		b, err := a.Dispatch(ctx, branch)
		noErr(t, err)
		for _, r := range b.Riders {
			if r.ID == f.rider1 {
				return r
			}
		}
		t.Fatalf("store %d: the rider is not on the board", branch)
		return app.QueuedRider{}
	}
	own := line(g.branchID)
	if own.State != "trouble" || own.Trouble == nil || own.Trouble.ID != tr.ID || own.Elsewhere != "" {
		t.Fatalf("the store the breakdown was told to: %s, %+v, elsewhere %q", own.State, own.Trouble, own.Elsewhere)
	}
	var name string
	noErr(t, a.DB.QueryRow(ctx, `SELECT name FROM branches WHERE id=$1`, g.branchID).Scan(&name))
	other := line(b2)
	if other.State != "trouble" || other.Since != nil {
		t.Fatalf("the other store: %s, waiting since %v; a rider broken down is in no queue", other.State, other.Since)
	}
	if other.Trouble != nil || other.Elsewhere != name {
		t.Fatalf("the other store: the record %+v, with %q; want no record and %q", other.Trouble, other.Elsewhere, name)
	}
}

// B34+B35-11: the number on the board ("今天已送达") counted every order
// marked delivered, the list it opens only the deliveries: an order that
// is not a delivery made the two differ.
func TestReviewR11B4DeliveredNumberIsTheLists(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, false)
	one := s.place(t, "delivery", s.cart())
	two := s.place(t, "pickup", s.cart())
	// both as delivered a minute ago: a delivery, and an order that is none
	tamper(t, `UPDATE orders SET acceptance_status='accepted', accepted_at=now(), fulfillment_status='delivered', completed_at=now()
		WHERE id = ANY($1)`, []int64{one.ID, two.ID})
	b, err := a.Dispatch(ctx, s.branchID)
	noErr(t, err)
	l, err := a.DispatchDelivered(ctx, s.branchID, "", "")
	noErr(t, err)
	if b.DeliveredToday != 1 || l.Total != 1 || len(l.Orders) != 1 || l.Orders[0].OrderID != one.ID {
		t.Fatalf("delivered today: the board says %d, the list %d (%d rows); want the one delivery on both", b.DeliveredToday, l.Total, len(l.Orders))
	}
}

// B02+B03+B04-6: the customer's standing yes set or closed takes the
// wallet's lock before the customer's row, as the rest does. With the
// wallet's lock held by another (the merchant putting its stores' wallets
// together), both wait for it holding nothing: the customer's row stays
// free. Before, they held the row while they waited, and the two waited for
// each other.
func TestReviewR11B4StandingYesLocksTheWalletFirst(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, false)
	cust, phone := customer(t)
	var merchant int64
	var currency string
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id, currency FROM branches WHERE id=$1`, s.branchID).Scan(&merchant, &currency))

	hold, err := a.DB.Begin(ctx)
	noErr(t, err)
	defer hold.Rollback(ctx)
	_, err = hold.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, fmt.Sprintf("wallet-book:%d:%s", merchant, currency))
	noErr(t, err)

	done := make(chan error, 2)
	go func() {
		_, err := a.SetMyAutoSpend(ctx, cust, s.branchID, true, 100000)
		done <- err
	}()
	go func() { done <- a.CloseAutoSpend(ctx, s.branchID, phone, s.staff) }()

	waiting := func() int {
		var n int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted
			AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`).Scan(&n))
		return n
	}
	for i := 0; i < 250 && waiting() < 2; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	n := waiting()
	// the row is nobody's while they wait
	free := func() error {
		tx, err := a.DB.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		var one int
		return tx.QueryRow(ctx, `SELECT 1 FROM customers WHERE id=$1 FOR NO KEY UPDATE NOWAIT`, cust).Scan(&one)
	}()
	noErr(t, hold.Rollback(ctx))
	for i := 0; i < 2; i++ {
		noErr(t, <-done)
	}
	if n != 2 || free != nil {
		t.Fatalf("with the wallet's lock held: %d of the 2 wait for it, the customer's row: %v; want both waiting and the row free", n, free)
	}
	walletClean(t)
}

// B37-4: a parcel shipment brought to the door by the store's rider, not
// delivered. Closed as a failed delivery of goods, the order was cancelled
// and its parcels stayed on it, shipped. It is refused, as cancelling a
// shipment from the orders is; sent again, it is delivered.
//
//	one box 9.8 kg, 30 × 30 × 30 cm, by air (first kg 300.00, each 0.5 kg
//	more 120.00): by volume 27,000 ÷ 6000 = 4.5 kg, so by weight, 9.8 up to
//	10.0 kg: 300.00 + 18 × 120.00 = 2,460.00; to the door 150.00;
//	2,610.00 to pay at the door
func TestReviewR11B4ParcelShipmentIsNotClosedAsFailed(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	at := m(500, 500)
	_, err := a.SaveLocation(ctx, s.branchID, app.LocationInput{Lat: at[0], Lng: at[1], Address: "1 Ongpin St"})
	noErr(t, err)
	_, err = a.SaveZoneMode(ctx, s.branchID, app.ZoneModeInput{ZoneMode: "map", ZoneToleranceM: 0})
	noErr(t, err)
	_, err = a.SaveZone(ctx, s.branchID, s.zoneID, app.ZoneInput{Name: "Quezon", Fee: 15000, Active: true, Polygon: box(0, 0, 3000, 3000)})
	noErr(t, err)
	c := s.join(t, "Cat")
	p1 := s.stored(t, c, 9000, 0, 1)
	home := m(1000, 1000)
	placed, err := a.StaffRequestPacking(ctx, s.branchID, c.memberID, app.PackRequest{ParcelIDs: []int64{p1}, LineID: s.air,
		How: "delivery", Address: "Quezon City", Lat: &home[0], Lng: &home[1]}, s.staff)
	noErr(t, err)
	o := s.shipment(t, placed.AccessToken)
	o, err = a.PackShipment(ctx, s.branchID, o.ID, app.PackInput{Boxes: []pricing.Box{{WeightG: 9800, L: 30, W: 30, H: 30}}}, s.staff)
	noErr(t, err)
	wantTotal(t, "quoted", o, 261000)
	set, err := a.ParcelSettingsOf(ctx, s.branchID)
	noErr(t, err)
	set.COD = true
	_, err = a.SaveParcelSettings(ctx, s.branchID, set, s.owner)
	noErr(t, err)
	noErr(t, a.SetParcelCOD(ctx, s.branchID, c.memberID, true, s.owner))
	o, err = a.PayParcel(ctx, placed.AccessToken, c.phone, app.ParcelPayInput{Way: "cod"})
	noErr(t, err)
	o = s.ship(t, o, s.air)
	o, err = a.AssignRider(ctx, o.ID, s.rider1, s.staff)
	noErr(t, err)
	o, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	o, err = a.RiderFail(ctx, o.Delivery.ID, s.rider1, app.FailInput{Code: "other", Reason: "nobody home"})
	noErr(t, err)
	if o.FulfillmentStatus != "delivery_failed" {
		t.Fatalf("not delivered: %s", o.FulfillmentStatus)
	}
	checked(t, "the shipment not delivered", o.ID)

	_, err = a.FailCloseQuoteFor(ctx, userByLogin(t, s.ownerName), o.ID, app.CloseFailInput{})
	wantCode(t, err, "PARCEL_NOT_CLOSED")
	_, err = a.CloseFailed(ctx, o.ID, app.CloseFailInput{Code: "gone", Fault: "store"}, s.staff)
	wantCode(t, err, "PARCEL_NOT_CLOSED")
	got, err := a.GetOrder(ctx, o.ID)
	noErr(t, err)
	var onIt int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM parcels WHERE shipment_id=$1`, o.ID).Scan(&onIt))
	if got.AcceptanceStatus != "accepted" || got.FulfillmentStatus != "delivery_failed" || onIt != 1 {
		t.Fatalf("after the refusal: %s %s, %d parcels on the shipment", got.AcceptanceStatus, got.FulfillmentStatus, onIt)
	}
	checked(t, "the close refused", o.ID)

	// sent again and delivered, paid at the door
	o, err = a.Redeliver(ctx, o.ID, s.rider1, s.staff)
	noErr(t, err)
	o, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	o, err = a.RiderDeliver(ctx, o.Delivery.ID, s.rider1, 261000)
	noErr(t, err)
	if o.PaymentStatus != "paid" || o.FulfillmentStatus != "delivered" {
		t.Fatalf("sent again: %s %s", o.PaymentStatus, o.FulfillmentStatus)
	}
	checked(t, "the shipment delivered the second time", o.ID)
	walletClean(t)
}

// B37-9: the desk hands a bag to another rider than the one its task is
// with, the digits right, and the hand-over is then refused (its view was
// old: TAKEN). The check marked the first rider's task as checked, and that
// rider could leave with a bag without typing its digits.
func TestReviewR11B4BagForAnotherRiderLeavesTheTaskUnchecked(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	o := s.packed(t, s.rider1)
	hand := func(rider, was int64) error {
		_, err := a.BatchAssign(ctx, s.branchID, uniq("k"), app.DispatchAssign{RiderID: rider, Handoff: true,
			Orders: []app.DispatchPick{{ID: o.ID, Was: was, CheckDigits: tailOf(o)}}}, s.staff)
		return err
	}
	wantCode(t, hand(s.rider2, 0), "TAKEN")
	var marked bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT checked_at IS NOT NULL FROM delivery_tasks WHERE id=$1`, o.Delivery.ID).Scan(&marked))
	if marked {
		t.Fatal("the first rider's task is marked checked by a hand-over to another rider that was refused")
	}
	_, err := a.RiderPickup(ctx, o.Delivery.ID, s.rider1)
	wantCode(t, err, "CHECK_REQUIRED")
	// handed to the rider it is with: checked and out, as before
	noErr(t, hand(s.rider1, s.rider1))
	got, err := a.GetOrder(ctx, o.ID)
	noErr(t, err)
	if got.FulfillmentStatus != "out_for_delivery" || got.Delivery == nil || got.Delivery.CheckedAt == nil {
		t.Fatalf("handed to its own rider: %s, checked %v", got.FulfillmentStatus, got.Delivery)
	}
	checked(t, "handed over after the refusal", o.ID)
}

// B37-10: five riders on the road around the meeting point, 400 m, 800 m,
// 1,200 m, 1,500 m and 2,600 m away. The sheet lists the nearest three; the
// one at 1,500 m (inside the 2 km that can come) was the third when the desk
// looked and is the fourth now. Picked, it was refused as far; the one at
// 2,600 m is, as before.
func TestReviewR11B4SwapTakesAnyRiderNearEnough(t *testing.T) {
	f := newJJTrip(t)
	g := f.gzShop
	ctx, a := context.Background(), mapsOn()
	tr := f.trouble(t)
	var road []int64
	for i, north := range []float64{1100, 2300, 0, 3000, 4100} {
		id, err := a.CreateStaff(ctx, g.branchID, app.NewUser{Username: uniq("r"), Password: "password1", DisplayName: fmt.Sprintf("Road%d", i+1), Role: "rider"})
		noErr(t, err)
		_, err = a.SetDuty(ctx, id, true, "")
		noErr(t, err)
		at := g.at(0, north)
		if north == 0 {
			at = g.at(1200, 1500)
		}
		tamper(t, `UPDATE rider_status SET lat=$2, lng=$3, located_at=now() WHERE user_id=$1`, id, at[0], at[1])
		road = append(road, id)
	}
	opts, err := a.SwapOptions(ctx, g.branchID, f.rider1, &f.meet)
	noErr(t, err)
	listed := map[int64]bool{}
	for _, r := range opts.Riders {
		if r.Where == "road" {
			listed[r.RiderID] = true
		}
	}
	if len(listed) != 3 || !listed[road[0]] || !listed[road[1]] || !listed[road[2]] {
		t.Fatalf("on the sheet from the road: %v; hand-worked the three at 400, 800 and 1,200 m", listed)
	}
	arrange := func(rider int64) (*app.RiderTrouble, error) {
		return a.ArrangeSwap(ctx, g.branchID, f.rider1, uniq("k"), app.SwapArrange{TroubleID: tr.ID, MeetLat: &f.meet[0],
			MeetLng: &f.meet[1], MeetNote: "7-Eleven 门口", Orders: []app.SwapPlan{
				{OrderID: f.b.ID, Mode: "meet", RiderID: rider, FloatWith: true},
				{OrderID: f.c.ID, Mode: "meet", RiderID: rider, FloatWith: true}}}, g.staff)
	}
	_, err = arrange(road[4])
	wantCode(t, err, "RIDER_FAR")
	got, err := arrange(road[3])
	noErr(t, err)
	if got.Status != "arranged" || swapOf(t, got, f.b.ID).Status != "going" || swapOf(t, got, f.c.ID).Status != "going" {
		t.Fatalf("the rider 1,500 m away: %s", got.Status)
	}
	for _, o := range []*app.Order{f.b, f.c} {
		checked(t, "arranged with the fourth nearest", o.ID)
	}
	walletClean(t)
}

// B37-11: 店铺统计 · 送失败 counts whose side a close was on of the same
// orders as "closed". An order (rice 159.00 × 1) failed three days ago and
// is closed today, the customer's side. The days of the failure: 1 failed
// delivery, 1 closed, the customer's side 1, the store's 0 (before: 1
// closed with "customer's side 0 · store's side 0"). The days around
// today: no failed delivery, 0 closed, 0 and 0 (before: 0 closed with
// "customer's side 1").
func TestReviewR11B4ClosedSidesAreOfTheSameOrders(t *testing.T) {
	g := newGZShop(t, nil)
	ctx, a := context.Background(), mapsOn()
	o := g.readyAndOut(t, cashOrder(t, g, 0, app.StaffLine{ItemID: g.rice, Qty: 1}))
	o, err := a.StaffFail(ctx, o.ID, app.FailInput{Code: "unreachable"}, g.staff)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE delivery_fails SET at = at - interval '3 days' WHERE order_id=$1`, o.ID)
	noErr(t, err)
	o, err = a.CloseFailed(ctx, o.ID, app.CloseFailInput{Code: "unreachable", Fault: "customer", ExpectPaid: i64(0)}, g.staff)
	noErr(t, err)
	checked(t, "closed three days after it failed", o.ID)

	var tz string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, g.branchID).Scan(&tz))
	loc, _ := time.LoadLocation(tz)
	today := time.Now().In(loc)
	day := func(n int) string { return today.AddDate(0, 0, n).Format("2006-01-02") }

	then, err := a.StoreFailedStats(ctx, nil, g.branchID, "custom", day(-4), day(-2))
	noErr(t, err)
	if then.Fails != 1 || then.Closed != 1 || then.ClosedCustomer != 1 || then.ClosedStore != 0 {
		t.Fatalf("the days it failed: %d failed, %d closed, the customer's side %d, the store's %d; hand-worked 1, 1, 1, 0",
			then.Fails, then.Closed, then.ClosedCustomer, then.ClosedStore)
	}
	now, err := a.StoreFailedStats(ctx, nil, g.branchID, "custom", day(-1), day(1))
	noErr(t, err)
	if now.Fails != 0 || now.Closed != 0 || now.ClosedCustomer != 0 || now.ClosedStore != 0 {
		t.Fatalf("the days it was closed: %d failed, %d closed, the customer's side %d, the store's %d; hand-worked 0, 0, 0, 0",
			now.Fails, now.Closed, now.ClosedCustomer, now.ClosedStore)
	}
}

// B37-12, B37-13: the customer's failed deliveries as the store opens
// them. An order nobody answered the door for (unreachable, the customer's
// side) is sent again and arrives: the customer's next order shows 1 failed
// delivery, and the list says why (before: no reason, the rider's task had
// forgotten it). With 22 more of the customer's side the card says 23 and
// so does the list, which shows the newest 20 (before: the list said 20).
func TestReviewR11B4FailRecordSaysWhyAndCountsAll(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	cid, _ := customer(t)
	o, _ := failOrder(t, s, s.rider1, cid)
	o, err := a.StaffFail(ctx, o.ID, app.FailInput{Code: "unreachable"}, s.staff)
	noErr(t, err)
	o, err = a.Redeliver(ctx, o.ID, s.rider1, s.staff)
	noErr(t, err)
	_, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	o, err = a.RiderDeliver(ctx, o.Delivery.ID, s.rider1, o.Totals.Total)
	noErr(t, err)
	if o.FulfillmentStatus != "delivered" || o.FailFault != "customer" {
		t.Fatalf("sent again and delivered: %s, fault %q", o.FulfillmentStatus, o.FailFault)
	}
	checked(t, "failed, sent again, delivered", o.ID)

	next := s.place(t, "delivery", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	r, err := a.OrderFailRecord(ctx, next.ID)
	noErr(t, err)
	if r.N != 1 || len(r.Orders) != 1 || r.Orders[0].PublicNo != o.PublicNo || r.Orders[0].Code != "unreachable" || r.Orders[0].Closed {
		t.Fatalf("the delivery that failed and then arrived: %+v; hand-worked 1, unreachable, not closed", r)
	}

	// 22 more of the customer's side: 23 in all, the newest 20 listed
	for i := 0; i < 22; i++ {
		x := s.place(t, "delivery", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
		_, err = a.DB.Exec(ctx, `UPDATE orders SET fail_fault='customer' WHERE id=$1`, x.ID)
		noErr(t, err)
	}
	last := s.place(t, "delivery", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	list, err := a.ListOrders(ctx, s.branchID, "active")
	noErr(t, err)
	card := 0
	for _, x := range list {
		if x.ID == last.ID && x.FailRecord != nil {
			card = x.FailRecord.N
		}
	}
	r, err = a.OrderFailRecord(ctx, last.ID)
	noErr(t, err)
	if card != 23 || r.N != 23 || len(r.Orders) != 20 {
		t.Fatalf("the card says %d, the list %d with %d lines; hand-worked 23, 23, 20", card, r.N, len(r.Orders))
	}
}

// Review R11 F17-15: the bar is told when a rider who is off duty now went
// off having been on in today's shift, so one resting part way through is
// not shown as late; one who never came on in it has no such time.
func TestReviewR11B4OffInTheShiftIsSaid(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	rider := func(name string) int64 {
		id, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: uniq("r"), Password: "password1", DisplayName: name, Role: "rider"})
		noErr(t, err)
		return id
	}
	rest, never, early := rider("Rest"), rider("Never"), rider("Early")
	var tz string
	noErr(t, a.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, s.branchID).Scan(&tz))
	_, err := a.DB.Exec(ctx, `INSERT INTO rota_weeks (branch_id, monday) VALUES ($1, date_trunc('week', now() AT TIME ZONE $2)::date)`, s.branchID, tz)
	noErr(t, err)
	// all three are on the rota from an hour ago for another hour
	_, err = a.DB.Exec(ctx, `INSERT INTO rota_shifts (branch_id, monday, day, user_id, start_min, end_min, starts_at, ends_at, label)
		SELECT $1, date_trunc('week', now() AT TIME ZONE $2)::date, (now() AT TIME ZONE $2)::date, u, 600, 720,
			now() - interval '1 hour', now() + interval '1 hour', ''
		FROM unnest($3::bigint[]) AS u`, s.branchID, tz, []int64{rest, never, early})
	noErr(t, err)
	// Rest came on and went off again in the shift
	_, err = a.SetDuty(ctx, rest, true, "")
	noErr(t, err)
	_, err = a.SetDuty(ctx, rest, false, "")
	noErr(t, err)
	// Early worked this morning, before the shift, and has not come on in it
	_, err = a.DB.Exec(ctx, `INSERT INTO staff_shifts (user_id, branch_id, started_at, ended_at)
		VALUES ($1, $2, now() - interval '5 hours', now() - interval '2 hours')`, early, s.branchID)
	noErr(t, err)
	riders, _, err := a.RiderQueue(ctx, s.branchID)
	noErr(t, err)
	_, err = a.RiderBar(ctx, s.branchID, riders)
	noErr(t, err)
	seen := 0
	for _, r := range riders {
		switch r.ID {
		case rest:
			seen++
			if r.Shift == nil || r.Shift.WentOffAt == nil || time.Since(*r.Shift.WentOffAt) > time.Minute {
				t.Fatalf("Rest went off just now in the shift: %+v", r.Shift)
			}
		case never, early:
			seen++
			if r.Shift == nil || r.Shift.WentOffAt != nil {
				t.Fatalf("%s has not been on in the shift: %+v", r.DisplayName, r.Shift)
			}
		}
	}
	if seen != 3 {
		t.Fatalf("riders seen %d, want 3", seen)
	}
}
