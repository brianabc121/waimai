package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The rider bar on top of the orders page (docs/ORDERS_RIDER_BAR_DESIGN.md):
// every rider in one of four lanes, the store's orders on their hands, where
// their trip is, today's shift and a leave; the orders out with an outside
// courier apart. It only reads: no money moves or is shown here.
func TestRiderBar(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	other := newStore(t, true) // another store the same person rides for
	_, err := a.DB.Exec(ctx, `UPDATE branches SET name='北店' WHERE id=$1`, other.branchID)
	noErr(t, err)
	rider := func(name string, on bool) int64 {
		id, err := a.CreateStaff(ctx, s.branchID, app.NewUser{Username: uniq("r"), Password: "password1", DisplayName: name, Role: "rider"})
		noErr(t, err)
		if on {
			_, err = a.SetDuty(ctx, id, true, "")
			noErr(t, err)
		}
		return id
	}
	waiter, goer, back, done := rider("Wait", true), rider("Go", true), rider("Back", true), rider("Done", true)
	free, away, late, leave := rider("Free", true), rider("Away", true), rider("Late", false), rider("Leave", false)
	rider("None", false)
	// Free has waited longest at the store: next in turn
	_, err = a.DB.Exec(ctx, `UPDATE rider_status SET duty_since = now() - interval '3 hours' WHERE user_id = ANY($1)`, []int64{free, away})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE rider_status SET duty_since = now() - interval '1 hour' WHERE user_id=$1`, waiter)
	noErr(t, err)

	// Wait: given one, not collected
	ow := s.packed(t, waiter)
	// Go: two given, one collected (a trip starts, still at the counter), so
	// the collected one comes first
	og1 := s.packedApart(t, goer)
	og2 := s.packedApart(t, goer, og1)
	_, err = checkedPickup(a, ctx, og2.Delivery.ID, goer)
	noErr(t, err)
	// Back: everything delivered, on the way back; Done: everything delivered
	// before the worker saw the trip leave the store, on the way back as well
	_, err = a.DB.Exec(ctx, `INSERT INTO rider_trips (branch_id, rider_id, status, started_at, left_store_at)
		VALUES ($1, $2, 'out', now() - interval '30 minutes', now() - interval '28 minutes'),
		       ($1, $3, 'loading', now() - interval '20 minutes', NULL)`, s.branchID, back, done)
	noErr(t, err)
	// Away: on a trip for the other store, free here by the old queue (Q9)
	_, err = a.DB.Exec(ctx, `INSERT INTO rider_trips (branch_id, rider_id, status, started_at, left_store_at)
		VALUES ($1, $2, 'out', now() - interval '10 minutes', now() - interval '9 minutes')`, other.branchID, away)
	noErr(t, err)
	// R1: went off duty with one still given (the server lets them, §3.3)
	o1 := s.packed(t, s.rider1)
	// R2: given one, then an add-on sent it back to the kitchen
	o2 := s.packed(t, s.rider2)
	o2, err = staffAddon(ctx, o2.ID, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: s.water, Qty: 1}}}, s.staff)
	noErr(t, err)
	// an order out with Lalamove
	oc := s.place(t, "delivery", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	oc, err = a.Accept(ctx, oc.ID, oc.Version, s.staff)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO courier_jobs (branch_id, order_id, service, fee, currency, handed_at) VALUES ($1, $2, 'Lalamove', 0, 'PHP', now())`,
		s.branchID, oc.ID)
	noErr(t, err)
	// a courier written down for an order still cooking, not here yet
	// (docs/COURIER_PICKUP_DESIGN.md §5.1): to collect
	ob := s.place(t, "delivery", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	ob, err = a.Accept(ctx, ob.ID, ob.Version, s.staff)
	noErr(t, err)
	_, err = a.BookCourier(ctx, ob.ID, app.CourierInput{Service: "GrabExpress", Rider: "Rico NBC 1234"}, s.staff)
	noErr(t, err)
	// today's rota: Late came on 26 minutes ago by it; Leave is on leave
	// and has a shift later today; None has no shift today
	var tz string
	noErr(t, a.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, s.branchID).Scan(&tz))
	leaveAt := laterToday(t, tz)
	_, err = a.DB.Exec(ctx, `INSERT INTO rota_weeks (branch_id, monday) VALUES ($1, date_trunc('week', now() AT TIME ZONE $2)::date)`, s.branchID, tz)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO rota_shifts (branch_id, monday, day, user_id, start_min, end_min, starts_at, ends_at, label)
		SELECT $1, date_trunc('week', now() AT TIME ZONE $2)::date, (now() AT TIME ZONE $2)::date, u, 600, 840, s, e, '午班'
		FROM (VALUES ($3::bigint, now() - interval '26 minutes', now() + interval '4 hours'),
		             ($4::bigint, $5::timestamptz, $5::timestamptz + interval '4 hours')) AS v(u, s, e)`,
		s.branchID, tz, late, leave, leaveAt)
	noErr(t, err)
	var merchant, ltype, req int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, s.branchID).Scan(&merchant))
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO leave_types (merchant_id, branch_id, name) VALUES ($1, $2, '事假') RETURNING id`,
		merchant, s.branchID).Scan(&ltype))
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO staff_requests (merchant_id, branch_id, kind, no, user_id, status)
		VALUES ($1, $2, 'leave', 1, $3, 'approved') RETURNING id`, merchant, s.branchID, leave).Scan(&req))
	_, err = a.DB.Exec(ctx, `INSERT INTO staff_leaves (request_id, merchant_id, branch_id, user_id, type_id, unit, first_day, last_day,
			starts_at, ends_at, amount, status)
		VALUES ($1, $2, $3, $4, $5, 'day', (now() AT TIME ZONE $6)::date, (now() AT TIME ZONE $6)::date + 2,
			now() - interval '2 hours', now() + interval '2 days', 3, 'approved')`, req, merchant, s.branchID, leave, ltype, tz)
	noErr(t, err)

	riders, _, err := a.RiderQueue(ctx, s.branchID)
	noErr(t, err)
	bar, err := a.RiderBar(ctx, s.branchID, riders)
	noErr(t, err)
	by := map[string]app.QueuedRider{}
	for _, r := range riders {
		by[r.DisplayName] = r
	}
	lanes := map[string]string{"Wait": "wait", "Go": "out", "Back": "out", "Done": "out", "Free": "free", "Away": "out",
		"Late": "off", "Leave": "off", "None": "off", "R1": "wait", "R2": "wait"}
	for name, want := range lanes {
		if got := by[name].Lane; got != want {
			t.Errorf("%s in lane %q, want %q", name, got, want)
		}
	}
	// Q9: on the other store's trip, not free here and never next
	if r := by["Away"]; r.State != "elsewhere" || r.Elsewhere != "北店" || r.Next || r.Since != nil {
		t.Errorf("Away: %s %q next %v since %v", r.State, r.Elsewhere, r.Next, r.Since)
	}
	if !by["Free"].Next {
		t.Error("Free has waited longest at the store: next")
	}
	if r := by["Back"]; r.Trip != "returning" {
		t.Errorf("Back's trip: %q", r.Trip)
	}
	if r := by["Done"]; r.Trip != "returning" {
		t.Errorf("Done's trip: %q", r.Trip)
	}
	if r := by["Go"]; r.Trip != "loading" {
		t.Errorf("Go's trip, collected and still at the counter: %q", r.Trip)
	}
	if r := by["Wait"]; len(r.Orders) != 1 || r.Orders[0].ID != ow.ID || r.Orders[0].Status != "assigned" || r.Orders[0].Repacking ||
		r.Orders[0].PublicNo != ow.PublicNo || r.Orders[0].Promise == nil {
		t.Errorf("Wait's orders: %+v", r.Orders)
	}
	if r := by["Go"]; len(r.Orders) != 2 || r.Orders[0].ID != og2.ID || r.Orders[0].Status != "picked_up" || r.Orders[1].ID != og1.ID {
		t.Errorf("Go's orders, collected first: %+v", r.Orders)
	}
	if r := by["R1"]; r.OnDuty || len(r.Orders) != 1 || r.Orders[0].ID != o1.ID {
		t.Errorf("R1 off duty with one: %v %+v", r.OnDuty, r.Orders)
	}
	if r := by["R2"]; len(r.Orders) != 1 || r.Orders[0].ID != o2.ID || !r.Orders[0].Repacking {
		t.Errorf("R2's order back in the kitchen: %+v", r.Orders)
	}
	if len(bar.Couriers) != 2 || bar.Couriers[0].ID != oc.ID || bar.Couriers[0].Courier != "Lalamove" || bar.Couriers[0].Status != "courier" ||
		bar.Couriers[0].PickedUpAt == nil {
		t.Errorf("out with a courier: %+v", bar.Couriers)
	} else if c := bar.Couriers[1]; c.ID != ob.ID || c.Status != "courier_booked" || c.Courier != "GrabExpress" || c.CourierRider != "Rico NBC 1234" ||
		c.AssignedAt == nil || c.PickedUpAt != nil {
		t.Errorf("a courier coming for it: %+v", c)
	}
	if !bar.RotaKept || !bar.Delivers {
		t.Errorf("the store keeps a rota this week and delivers: %v %v", bar.RotaKept, bar.Delivers)
	}
	if r := by["Late"]; r.Shift == nil || r.Shift.Label != "午班" || time.Since(r.Shift.StartsAt) < 25*time.Minute || r.Leave != nil {
		t.Errorf("Late's shift: %+v", r.Shift)
	}
	if r := by["Leave"]; r.Leave == nil || r.Leave.Unit != "day" || time.Until(r.Leave.EndsAt) < 47*time.Hour {
		t.Errorf("Leave's leave: %+v", r.Leave)
	} else if r.Shift == nil || r.Shift.StartsAt.Before(time.Now()) {
		t.Errorf("Leave's shift later today still shows: %+v", r.Shift)
	}
	if r := by["None"]; r.Shift != nil || r.Leave != nil || len(r.Orders) != 0 {
		t.Errorf("None: %+v %+v %+v", r.Shift, r.Leave, r.Orders)
	}
}

// laterToday is a time later today on the store's clock (tz): 2 hours on,
// or halfway to midnight when that is nearer. In the last 5 minutes of the
// day it first waits for the next: a shift "later today" must not start
// tomorrow, nor before the test reads it (it failed every night from 22:00
// in Manila when it was simply 2 hours on).
func laterToday(t *testing.T, tz string) time.Time {
	t.Helper()
	loc, err := time.LoadLocation(tz)
	noErr(t, err)
	left := func() time.Duration {
		now := time.Now().In(loc)
		y, m, d := now.Date()
		return time.Date(y, m, d+1, 0, 0, 0, 0, loc).Sub(now)
	}
	if l := left(); l < 5*time.Minute {
		time.Sleep(l + time.Second)
	}
	return time.Now().Add(min(2*time.Hour, left()/2)).Truncate(time.Second)
}
