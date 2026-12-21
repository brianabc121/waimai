package app_test

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, batch 5, upper part: placing and fulfilling orders, dine-in,
// riders and trips, platform orders, members, shifts and the staff's money.

// B02-2: a rejected order still lists what was ordered.
func TestReviewB5ClosedOrderLines(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	phone := freshPhone()
	code, err := a.RequestOTP(ctx, phone, "")
	noErr(t, err)
	session, _, err := a.VerifyOTP(ctx, phone, code)
	noErr(t, err)
	cu, err := a.CustomerBySession(ctx, session)
	noErr(t, err)
	q, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: s.cart()}, phone)
	noErr(t, err)
	p, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	_, err = a.Reject(ctx, p.OrderID, 0, "too busy", s.staff)
	noErr(t, err)
	page, err := a.CustomerOrders(ctx, cu.ID, "all", "", 0)
	noErr(t, err)
	if len(page.Orders) != 1 || page.Orders[0].ItemCount != 4 || len(page.Orders[0].Items) == 0 {
		t.Fatalf("rejected order card: %+v", page.Orders)
	}
}

// B02-3: ordering again from a brand's order goes to the brand's page, with
// what the brand sells.
func TestReviewB5ReorderBrand(t *testing.T) {
	b := newBrandStore(t)
	ctx, a := context.Background(), testApp
	so := b.staffOrder(t, b.hcd, 1)
	var slug string
	noErr(t, a.DB.QueryRow(ctx, `SELECT slug FROM brands WHERE id=$1`, b.hcd).Scan(&slug))
	re, err := a.Reorder(ctx, so.AccessToken)
	noErr(t, err)
	if re.Slug != slug || re.Slug == b.slug {
		t.Fatalf("reorder of 好吃党 goes to %q, want %q", re.Slug, slug)
	}
	// 好吃党 stops selling the pork; the store still does
	var in app.BrandMenuInput
	noErr(t, jsonInto(`{"own_menu": true, "categories": [{"key": "a", "name": "招牌"}],
		"items": [{"item_id": `+itoa(b.pork)+`, "category_key": "a", "name": "辣椒炒肉", "price": 5200, "published": false},
			{"item_id": `+itoa(b.rice)+`, "published": true}]}`, &in))
	_, err = a.SaveBrandMenu(ctx, b.branchID, b.hcd, b.staff, in)
	noErr(t, err)
	re, err = a.Reorder(ctx, so.AccessToken)
	noErr(t, err)
	for _, l := range re.Lines {
		if l.ItemID == b.pork {
			t.Fatalf("the brand no longer sells the pork: %+v", re)
		}
	}
	if len(re.Missing) == 0 {
		t.Fatalf("the pork should be missing: %+v", re)
	}
}

// B02-5, B03-7: sent out again, the new rider is pushed; the first trip
// keeps why it failed.
func TestReviewB5RedeliverPushAndReason(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	for _, r := range []int64{s.rider1, s.rider2} {
		_, err := a.RegisterDevice(ctx, r, "android", uniq("fcm-"), "1.0", "")
		noErr(t, err)
	}
	o := s.packed(t, s.rider1)
	_, err := checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	_, err = a.RiderFail(ctx, o.Delivery.ID, s.rider1, app.FailInput{Code: "other", Reason: "nobody home"})
	noErr(t, err)
	trip1 := tripsOf(t, s.rider1)
	pushes := func(rider int64) int {
		return countOf(t, `SELECT count(*) FROM jobs WHERE kind='push' AND (payload->>'user_id')::bigint=$1
			AND payload->'message'->>'tag' = $2`, rider, "order-"+itoa(o.ID))
	}
	before1, before2 := pushes(s.rider1), pushes(s.rider2)
	o, err = a.Redeliver(ctx, o.ID, s.rider2, s.staff)
	noErr(t, err)
	if pushes(s.rider2) != before2+1 || pushes(s.rider1) != before1+1 {
		t.Fatalf("pushes: rider2 %d→%d, rider1 %d→%d", before2, pushes(s.rider2), before1, pushes(s.rider1))
	}
	_, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider2)
	noErr(t, err)
	_, err = a.RiderFail(ctx, o.Delivery.ID, s.rider2, app.FailInput{Code: "other", Reason: "wrong address"})
	noErr(t, err)
	reason := func(tripID int64) string {
		d, err := a.TripDetail(ctx, s.branchID, tripID)
		noErr(t, err)
		for _, x := range d.Items {
			if x.OrderID == o.ID {
				return x.FailReason
			}
		}
		t.Fatalf("trip %d without the order", tripID)
		return ""
	}
	if got := reason(trip1[len(trip1)-1].id); got != "nobody home" {
		t.Fatalf("first trip's reason: %q", got)
	}
	trip2 := tripsOf(t, s.rider2)
	if got := reason(trip2[len(trip2)-1].id); got != "wrong address" {
		t.Fatalf("second trip's reason: %q", got)
	}
}

// B02-6: an add-on of an order booked for later reaches the kitchen with
// the order, not when it was added.
func TestReviewB5AddonKitchenAt(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	o, err := a.Accept(ctx, o.ID, o.Version, s.staff)
	noErr(t, err)
	_, err = a.StaffAddon(ctx, o.ID, uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}}}, s.staff)
	noErr(t, err)
	release := time.Now().Add(8 * time.Hour).Truncate(time.Second)
	_, err = a.DB.Exec(ctx, `UPDATE orders SET release_at=$2 WHERE id=$1`, o.ID, release)
	noErr(t, err)
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	for _, it := range o.Items {
		if it.ItemID == s.tea && (it.KitchenAt == nil || it.KitchenAt.Before(release)) {
			t.Fatalf("the add-on reached the kitchen at %v, the order at %v", it.KitchenAt, release)
		}
	}
}

// B02-7: part of a line marked done on the kitchen board is voided: both
// parts stay the board's.
func TestReviewB5SplitKeepsBoard(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 3}})
	o, err := a.Accept(ctx, o.ID, o.Version, s.staff)
	noErr(t, err)
	var line int64
	for _, it := range o.Items {
		if it.ItemID == s.tea {
			line = it.ID
		}
	}
	board := s.staff
	board.Via = "board"
	_, err = a.SetItemStatus(ctx, o.ID, line, "ready", board)
	noErr(t, err)
	_, err = a.VoidLine(ctx, line, app.VoidInput{Qty: 1, Reason: "customer changed mind", ReasonKind: "store"}, s.staff, true)
	noErr(t, err)
	rows, err := a.DB.Query(ctx, `SELECT qty, ready_via FROM order_items WHERE order_id=$1 AND item_id=$2 ORDER BY id`, o.ID, s.tea)
	noErr(t, err)
	defer rows.Close()
	n := 0
	for rows.Next() {
		var qty int
		var via string
		noErr(t, rows.Scan(&qty, &via))
		n++
		if via != "board" {
			t.Fatalf("a part of %d is %q, not the board's", qty, via)
		}
	}
	if n != 2 {
		t.Fatalf("%d rows", n)
	}
}

// B02-8: the table's void refuses another order's line before voiding it.
func TestReviewB5TableVoidOnlyDineIn(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.water, Qty: 2}})
	_, err := a.VoidItem(ctx, o.Items[0].ID, "wrong", 1, s.staff)
	wantCode(t, err, "INVALID_STATE")
	var voided int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM order_items WHERE order_id=$1 AND void_reason <> ''`, o.ID).Scan(&voided))
	if voided != 0 {
		t.Fatalf("%d lines voided by a refused void", voided)
	}
}

// B02-9, B02-12: a parcel order takes no add-on, even in the quote, and no
// after-sales request.
func TestReviewB5ParcelNoAddonNoAftersale(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	q := s.quote(t, "pickup", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	p, err := a.PlaceOrder(ctx, s.slug, "+639170000001", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	_, err = a.Accept(ctx, p.OrderID, 0, s.staff)
	noErr(t, err)
	// an order's kind never changes (a trigger says so): this one is made a
	// parcel order behind the trigger's back
	behind := func(sql string) {
		t.Helper()
		tx, err := a.DB.Begin(ctx)
		noErr(t, err)
		defer tx.Rollback(ctx) //nolint:errcheck
		_, err = tx.Exec(ctx, `SET LOCAL session_replication_role = replica`)
		noErr(t, err)
		_, err = tx.Exec(ctx, sql, p.OrderID)
		noErr(t, err)
		noErr(t, tx.Commit(ctx))
	}
	var pack, charge int64
	var chargeBP, daySeq int
	var seqDay string
	noErr(t, a.DB.QueryRow(ctx, `SELECT packaging_fee, service_charge, service_charge_bp, day_seq, seq_day::text FROM orders WHERE id=$1`, p.OrderID).
		Scan(&pack, &charge, &chargeBP, &daySeq, &seqDay))
	// a parcel order has no number of the day (docs/ORDER_SEQ_DESIGN.md §3.1)
	behind(`UPDATE orders SET kind='parcel', packaging_fee=0, service_charge=0, service_charge_bp=0, day_seq=NULL, seq_day=NULL WHERE id=$1`)
	// put back as it was: the checks over every order read it after the tests
	defer behind(fmt.Sprintf(`UPDATE orders SET kind='goods', packaging_fee=%d, service_charge=%d, service_charge_bp=%d, day_seq=%d, seq_day='%s' WHERE id=$1`,
		pack, charge, chargeBP, daySeq, seqDay))
	aq, err := a.StaffAddonQuote(ctx, p.OrderID, app.StaffAddonInput{Items: []app.StaffLine{{ItemID: s.water, Qty: 1}}})
	if err == nil && (aq.State == nil || aq.State.Open) {
		t.Fatalf("a parcel order quoted as open: %+v", aq.State)
	}
	_, err = a.RequestAftersale(ctx, p.AccessToken, app.AftersaleInput{Reason: "late"})
	wantCode(t, err, "AFTERSALE_NOT_ALLOWED")
}

// B02-11: lengths are characters, not bytes.
func TestReviewB5LengthsInCharacters(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	_, err := a.SaveTable(ctx, s.branchID, 0, app.TableInput{Name: strings.Repeat("桌", 20), Seats: 4})
	noErr(t, err)
	q := s.quote(t, "pickup", []app.QuoteLineInput{{ItemID: s.water, Qty: 2}})
	p, err := a.PlaceOrder(ctx, s.slug, "+639170000001", uniq("k"), app.PlaceOrderInput{QuoteID: q.ID,
		CustomerName: strings.Repeat("名", 80)})
	noErr(t, err)
	o, err := a.Accept(ctx, p.OrderID, 0, s.staff)
	noErr(t, err)
	_, err = a.VoidLine(ctx, o.Items[0].ID, app.VoidInput{Qty: 1, Reason: strings.Repeat("退", 150), ReasonKind: "store"}, s.staff, true)
	noErr(t, err)
}

// B03-1: two hand-overs to a rider at once make one trip.
func TestReviewB5PickupsAtOnce(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	for round := 0; round < 3; round++ {
		o1, o2 := s.packed(t, s.rider1), s.packed(t, s.rider1)
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, o := range []*app.Order{o1, o2} {
			wg.Add(1)
			go func(i int, o *app.Order) {
				defer wg.Done()
				_, errs[i] = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
			}(i, o)
		}
		wg.Wait()
		noErr(t, errs[0])
		noErr(t, errs[1])
		open := countOf(t, `SELECT count(*) FROM rider_trips WHERE rider_id=$1 AND status <> 'done'`, s.rider1)
		if open != 1 {
			t.Fatalf("round %d: %d open trips", round, open)
		}
		for _, o := range []*app.Order{o1, o2} {
			_, err := a.RiderDeliver(ctx, o.Delivery.ID, s.rider1, o.Totals.Total)
			noErr(t, err)
		}
		_, err := a.DB.Exec(ctx, `UPDATE rider_trips SET status='done', end_reason='returned', ended_at=now()
			WHERE rider_id=$1 AND status <> 'done'`, s.rider1)
		noErr(t, err)
	}
}

// B03-3: an order joining a trip that has a planned route is planned again.
func TestReviewB5TripPlannedAgain(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	const lat, lng = 14.55, 121.02
	_, err := a.DB.Exec(ctx, `UPDATE branches SET lat=$2, lng=$3 WHERE id=$1`, s.branchID, lat, lng)
	noErr(t, err)
	o1 := s.packed(t, s.rider1)
	_, err = a.DB.Exec(ctx, `UPDATE orders SET dest_lat=$2, dest_lng=$3 WHERE id=$1`, o1.ID, lat+0.01, lng)
	noErr(t, err)
	_, err = checkedPickup(a, ctx, o1.Delivery.ID, s.rider1)
	noErr(t, err)
	tr := tripsOf(t, s.rider1)[0]
	_, err = a.DB.Exec(ctx, `INSERT INTO rider_tracks (user_id, lat, lng, accuracy, at) VALUES ($1,$2,$3,10,$4)`,
		s.rider1, lat+0.003, lng, tr.started.Add(time.Minute))
	noErr(t, err)
	_, err = a.AdvanceTripsAt(ctx, tr.started.Add(2*time.Minute))
	noErr(t, err)
	var source string
	noErr(t, a.DB.QueryRow(ctx, `SELECT status || '/' || planned_source FROM rider_trips WHERE id=$1`, tr.id).Scan(&source))
	if source != "out/straight" {
		t.Skipf("no straight plan here (%s): a route service is set", source)
	}
	// back at the store with o1 still on board, a second order joins the trip
	o2 := s.packed(t, s.rider1)
	_, err = a.DB.Exec(ctx, `UPDATE orders SET dest_lat=$2, dest_lng=$3 WHERE id=$1`, o2.ID, lat-0.02, lng)
	noErr(t, err)
	_, err = checkedPickup(a, ctx, o2.Delivery.ID, s.rider1)
	noErr(t, err)
	if all := tripsOf(t, s.rider1); len(all) != 1 {
		t.Fatalf("%d trips", len(all))
	}
	noErr(t, a.DB.QueryRow(ctx, `SELECT planned_source FROM rider_trips WHERE id=$1`, tr.id).Scan(&source))
	if source != "" {
		t.Fatalf("the plan of one order stays after the second joined: %q", source)
	}
}

// B03-5: a phone that went quiet at the store does not keep its trip
// loading for ever.
func TestReviewB5QuietTripLeavesLoading(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	const lat, lng = 14.55, 121.02
	_, err := a.DB.Exec(ctx, `UPDATE branches SET lat=$2, lng=$3 WHERE id=$1`, s.branchID, lat, lng)
	noErr(t, err)
	o := s.packed(t, s.rider1)
	_, err = checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	tr := tripsOf(t, s.rider1)[0]
	_, err = a.DB.Exec(ctx, `INSERT INTO rider_tracks (user_id, lat, lng, accuracy, at) VALUES ($1,$2,$3,10,$4)`,
		s.rider1, lat+0.0001, lng, tr.started.Add(30*time.Second))
	noErr(t, err)
	_, err = a.AdvanceTripsAt(ctx, tr.started.Add(5*time.Minute))
	noErr(t, err)
	if got := tripsOf(t, s.rider1)[0]; got.status != "loading" {
		t.Fatalf("five minutes in: %+v", got)
	}
	_, err = a.AdvanceTripsAt(ctx, tr.started.Add(45*time.Minute))
	noErr(t, err)
	if got := tripsOf(t, s.rider1)[0]; got.status == "loading" {
		t.Fatalf("silent for 45 minutes, still loading: %+v", got)
	}
}

// B03-8: one bad point does not lose the batch.
func TestReviewB5BadPointDropped(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	_, err := a.SetDuty(ctx, s.rider1, true, "")
	noErr(t, err)
	now := time.Now()
	n, err := a.ReportLocations(ctx, s.rider1, []app.LocationPoint{{Lat: 0, Lng: 0, At: now}, {Lat: 14.5, Lng: 121.0, At: now}})
	noErr(t, err)
	if n != 1 {
		t.Fatalf("kept %d", n)
	}
}

// B03-11: a store selling on Grab under two brands is one store on Grab.
func TestReviewB5PlatformStoreCount(t *testing.T) {
	b := newBrandStore(t)
	ctx, a := context.Background(), testApp
	var grab int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM delivery_platforms WHERE prefix='Grab'`).Scan(&grab))
	stores := func() int {
		ps, err := a.AdminPlatforms(ctx)
		noErr(t, err)
		for _, p := range ps {
			if p.ID == grab {
				return p.Stores
			}
		}
		t.Fatal("no Grab")
		return 0
	}
	before := stores()
	for _, brand := range []int64{b.main, b.hcd} {
		_, err := a.SaveBranchPlatforms(ctx, b.branchID, brand, []app.BranchPlatformInput{{PlatformID: grab, Enabled: true,
			ShopRef: "shop-" + itoa(brand), RoundStep: 100}})
		noErr(t, err)
	}
	if got := stores(); got != before+1 {
		t.Fatalf("Grab stores %d → %d", before, got)
	}
}

// B03-12: a token too long for the index is a plain validation error.
func TestReviewB5LongDeviceToken(t *testing.T) {
	s := newStore(t, true)
	raw := make([]byte, 2400)
	_, _ = rand.Read(raw)
	_, err := testApp.RegisterDevice(context.Background(), s.rider1, "android", base64.StdEncoding.EncodeToString(raw), "1.0", "")
	wantCode(t, err, "VALIDATION")
}

// B03-4: a platform order goes to the kitchen with its placing; sent again
// after it was cancelled, the same order comes back.
func TestReviewB5PlatformOrderReplay(t *testing.T) {
	b := newBrandStore(t)
	ctx, a := context.Background(), testApp
	var grab int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM delivery_platforms WHERE prefix='Grab'`).Scan(&grab))
	_, err := a.SaveBranchPlatforms(ctx, b.branchID, b.main, []app.BranchPlatformInput{{PlatformID: grab, Enabled: true,
		ShopRef: "shop", RoundStep: 100}})
	noErr(t, err)
	in := app.PlatformOrderInput{BrandID: b.main, PlatformID: grab, PlatformNo: uniq("GF-"), CustomerName: "Ann",
		Items: []app.StaffLine{{ItemID: b.pork, Qty: 1}}}
	key := uniq("k")
	o, err := a.PlacePlatformOrder(ctx, b.branchID, b.staff, key, in)
	noErr(t, err)
	if o.AcceptanceStatus != "accepted" {
		t.Fatalf("placed: %s", o.AcceptanceStatus)
	}
	_, err = a.StaffCancel(ctx, o.ID, 0, "the platform cancelled", b.staff)
	noErr(t, err)
	again, err := a.PlacePlatformOrder(ctx, b.branchID, b.staff, key, in)
	noErr(t, err)
	if again.ID != o.ID {
		t.Fatalf("replay gave order %d, want %d", again.ID, o.ID)
	}
}

// B04-1: a phone number typed in the member search is not a member number.
func TestReviewB5MemberSearchLongNumber(t *testing.T) {
	s := newStore(t, true)
	ctx := context.Background()
	for _, q := range []string{"09171234567", "13800138000", "+66812345678"} {
		_, err := testApp.SearchMembers(ctx, s.branchID, 0, q)
		noErr(t, err)
	}
}

// B05-1: new shift times saved while shifts run start on the running
// version's next shift day.
func TestReviewB5WorkShiftsNextDay(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `UPDATE branches SET timezone='UTC' WHERE id=$1`, s.branchID)
	noErr(t, err)
	now := time.Now().UTC()
	nowMin := now.Hour()*60 + now.Minute()
	runStart := (nowMin - 120 + 1440) % 1440 // the running version's day began 2 hours ago
	newStart := (nowMin + 120) % 1440        // the new one begins in 2 hours
	hm := func(m int) string { return time.Date(0, 1, 1, m/60, m%60, 0, 0, time.UTC).Format("15:04") }
	// the running version, from 3 days ago
	var plan int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO work_shift_plans (branch_id, effective_day, day_start_min, enabled)
		VALUES ($1, (now() AT TIME ZONE 'UTC')::date - 3, $2, true) RETURNING id`, s.branchID, runStart).Scan(&plan))
	_, err = a.DB.Exec(ctx, `INSERT INTO work_shift_defs (plan_id, seq, name, color, start_off, end_off) VALUES ($1, 1, '全天', '', 0, 1440)`, plan)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET work_shifts_on=true WHERE id=$1`, s.branchID)
	noErr(t, err)
	ws, err := a.SaveWorkShifts(ctx, s.branchID, app.WorkShiftInput{On: true, Shifts: []app.WorkShiftEntry{
		{Name: "早班", Start: hm(newStart), End: hm((newStart + 480) % 1440)},
		{Name: "晚班", Start: hm((newStart + 480) % 1440), End: hm((newStart + 960) % 1440)}}}, s.staff)
	noErr(t, err)
	day := func(m int) time.Time {
		d := now.Add(-time.Duration(m) * time.Minute)
		return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
	}
	want := day(runStart).AddDate(0, 0, 1)
	if n := day(newStart).AddDate(0, 0, 1); n.After(want) {
		want = n
	}
	var from string
	noErr(t, a.DB.QueryRow(ctx, `SELECT to_char(max(effective_day), 'YYYY-MM-DD') FROM work_shift_plans WHERE branch_id=$1`,
		s.branchID).Scan(&from))
	if from != want.Format("2006-01-02") {
		t.Fatalf("new times from %s, want %s (now %s, running from %s, new from %s) %+v", from, want.Format("2006-01-02"),
			now.Format("15:04"), hm(runStart), hm(newStart), ws.Current)
	}
}

// B05-4: shifts switched back on soon after an "off" took effect do not
// go back over the day the "off" began.
func TestReviewB5WorkShiftsBackOn(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `UPDATE branches SET timezone='UTC' WHERE id=$1`, s.branchID)
	noErr(t, err)
	now := time.Now().UTC()
	nowMin := now.Hour()*60 + now.Minute()
	oldStart := (nowMin - 60 + 1440) % 1440 // the "off" took effect an hour ago
	newStart := (nowMin + 60) % 1440        // the new times begin in an hour
	hm := func(m int) string { return time.Date(0, 1, 1, m/60, m%60, 0, 0, time.UTC).Format("15:04") }
	day := func(m int) time.Time {
		d := now.Add(-time.Duration(m) * time.Minute)
		return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
	}
	offDay := day(oldStart)
	var plan int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO work_shift_plans (branch_id, effective_day, day_start_min, enabled)
		VALUES ($1, $2::date - 5, $3, true) RETURNING id`, s.branchID, offDay, oldStart).Scan(&plan))
	_, err = a.DB.Exec(ctx, `INSERT INTO work_shift_defs (plan_id, seq, name, color, start_off, end_off) VALUES ($1, 1, '全天', '', 0, 1440)`, plan)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO work_shift_plans (branch_id, effective_day, day_start_min, enabled) VALUES ($1, $2, $3, false)`,
		s.branchID, offDay, oldStart)
	noErr(t, err)
	_, err = a.SaveWorkShifts(ctx, s.branchID, app.WorkShiftInput{On: true, Shifts: []app.WorkShiftEntry{
		{Name: "早班", Start: hm(newStart), End: hm((newStart + 480) % 1440)},
		{Name: "晚班", Start: hm((newStart + 480) % 1440), End: hm((newStart + 960) % 1440)}}}, s.staff)
	noErr(t, err)
	var from string
	noErr(t, a.DB.QueryRow(ctx, `SELECT to_char(max(effective_day), 'YYYY-MM-DD') FROM work_shift_plans WHERE branch_id=$1 AND enabled`,
		s.branchID).Scan(&from))
	if from < offDay.Format("2006-01-02") {
		t.Fatalf("switched back on from %s, before the day the off began %s (now %s)", from, offDay.Format("2006-01-02"), now.Format("15:04"))
	}
}

// B05-9: a manager ends a rider's shift: the empty trip ends too.
func TestReviewB5ManagerEndsShiftEndsTrip(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	o := s.packed(t, s.rider1)
	_, err := checkedPickup(a, ctx, o.Delivery.ID, s.rider1)
	noErr(t, err)
	_, err = a.RiderDeliver(ctx, o.Delivery.ID, s.rider1, o.Totals.Total)
	noErr(t, err)
	var shift int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM staff_shifts WHERE user_id=$1 AND ended_at IS NULL AND NOT voided`, s.rider1).Scan(&shift))
	_, err = a.DB.Exec(ctx, `UPDATE staff_shifts SET started_at = now() - interval '2 hours' WHERE id=$1`, shift)
	noErr(t, err)
	end := time.Now().Add(-time.Minute)
	_, err = a.EditShift(ctx, s.branchID, shift, app.ShiftInput{EndedAt: &end, Reason: "忘了下班"}, userByLogin(t, s.ownerName))
	noErr(t, err)
	if open := countOf(t, `SELECT count(*) FROM rider_trips WHERE rider_id=$1 AND status <> 'done'`, s.rider1); open != 0 {
		t.Fatalf("%d trips still open", open)
	}
}

// B01-13: the store keeps at least one way to be paid.
func TestReviewB5KeepOneWayToPay(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	opts, err := a.PayOptions(ctx, s.branchID)
	noErr(t, err)
	off := []int64{}
	for _, c := range opts.All {
		off = append(off, c.ID)
	}
	err = a.SavePaySettings(ctx, s.branchID, app.PaySettingsInput{Cash: false, Card: false, Off: off}, s.staff)
	wantCode(t, err, "PAY_NONE")
	opts, err = a.PayOptions(ctx, s.branchID)
	noErr(t, err)
	if !opts.Cash && !opts.Card && len(opts.Channels) == 0 {
		t.Fatalf("saved anyway: %+v", opts)
	}
	noErr(t, a.SavePaySettings(ctx, s.branchID, app.PaySettingsInput{Cash: false, Card: true, Off: off}, s.staff))
}

// B01-12: an order paid in full from the balance and a session card takes
// no other way of paying.
func TestReviewB5PaidByBalanceAndCard(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}})
	o, err := a.Accept(ctx, o.ID, o.Version, s.staff)
	noErr(t, err)
	// as the review's example: part from the balance, the rest from a card
	_, err = a.DB.Exec(ctx, `UPDATE orders SET payment_status='paid', credit_paid = total / 2,
		pack_paid = total - total / 2, pack_principal_paid = total - total / 2 WHERE id=$1`, o.ID)
	noErr(t, err)
	// put back after: the checks over every order read the books for it
	defer func() {
		_, err := a.DB.Exec(ctx, `UPDATE orders SET payment_status='unpaid', credit_paid=0, pack_paid=0, pack_principal_paid=0
			WHERE id=$1`, o.ID)
		noErr(t, err)
	}()
	_, err = a.SetOrderPayment(ctx, o.ID, app.PayInput{Type: "cash"}, s.staff)
	wantCode(t, err, "INVALID_STATE")
}

// B01-9: a batch for new customers is not given out by hand.
func TestReviewB5OnlyManualByHand(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	prov := uniq("Province ")
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH', country='Philippines', province=$2 WHERE id=$1`,
		s.branchID, prov)
	noErr(t, err)
	nc, err := a.SavePlatformBatch(ctx, admin, 0, app.CouponBatchInput{Name: "新人礼", Value: 1000, ValidDays: 14,
		Source: "new_customer", CountryCode: "PH", Province: prov})
	noErr(t, err)
	defer func() { _ = a.SetPlatformBatchStatus(ctx, admin, nc, "ended") }()
	phone := freshPhone()
	code, err := a.RequestOTP(ctx, phone, "")
	noErr(t, err)
	_, _, err = a.VerifyOTP(ctx, phone, code)
	noErr(t, err)
	_, err = a.IssuePlatform(ctx, admin, nc, app.IssueInput{Phones: []string{phone}})
	wantCode(t, err, "VALIDATION")
}

// B05-15: someone deleted is "left" on their own account page too.
func TestReviewB5DeletedIsGone(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	owner := userByLogin(t, s.ownerName)
	_, err := a.DB.Exec(ctx, `UPDATE users SET deleted_at=now() WHERE id=$1`, s.rider1)
	noErr(t, err)
	p, err := a.StaffLedgerPerson(ctx, owner, s.branchID, s.rider1, time.Now())
	noErr(t, err)
	if !p.Gone {
		t.Fatalf("deleted but not gone: %+v", p.LedgerLine)
	}
}

// B31-2: a store's own page lists the head office's coupons that work there,
// as its checkout offers them: claimed at Makati, shown on BGC's page (both
// in 马尼拉区), not on Cebu's.
func TestReviewB5OwnSiteHQCoupon(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	c := newChain(t)
	boss := c.scope(t, c.boss)
	bgc, cebu := c.branchID, c.b2
	makatiSlug := uniq("b")
	makati, err := a.CreateBranch(ctx, adminActor(t), c.mid, app.BranchInput{Name: "Makati", Slug: makatiSlug})
	noErr(t, err)
	manila, err := a.SaveStoreGroup(ctx, boss, 0, app.StoreGroupInput{Name: uniq("马尼拉区"), Branches: []int64{bgc, makati}})
	noErr(t, err)
	batch, err := a.HQSaveCoupon(ctx, boss, c.boss, 0, app.HQCouponInput{Name: "连锁满300减40", Kind: app.CouponStoreThreshold,
		Value: 4000, Threshold: 30000, ValidDays: 7, Stores: app.HQItemScope{Groups: []int64{manila}}, MainBrand: true, HQFunded: true})
	noErr(t, err)
	cust, _ := customer(t)
	cp, err := a.ClaimCoupon(ctx, makatiSlug, batch, cust)
	noErr(t, err)
	shown := func(branchID int64) bool {
		list, err := a.MyCoupons(ctx, cust)
		noErr(t, err)
		brand, err := a.MainBrandID(ctx, branchID)
		noErr(t, err)
		own, err := a.OwnSiteCoupons(ctx, list, branchID, brand)
		noErr(t, err)
		return slices.ContainsFunc(own, func(x app.CustomerCoupon) bool { return x.ID == cp.ID })
	}
	if !shown(bgc) || !shown(makati) {
		t.Fatal("the chain coupon is hidden on a page it works at")
	}
	if shown(cebu) {
		t.Fatal("the chain coupon is shown at Cebu, not in 马尼拉区")
	}
}
