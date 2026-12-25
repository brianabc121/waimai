package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review d70f746 (R12) batch 4: the 商家拼单. No amount is worked out
// differently: when a run starts, closes and moves, what of it may still be
// changed, and who hears of it. Every order is checked all the same.

// savedPlace is a saved place of the store, by a name of its own.
func (r *runShop) savedPlace(t *testing.T, name string) *app.RunPlace {
	t.Helper()
	lat, lng := r.lat, r.lng
	p, err := testApp.SaveRunPlace(context.Background(), r.branchID, 0, r.owner, app.RunPlaceIn{Name: name, Line: "Ayala Ave, Makati",
		Lat: &lat, Lng: &lng, Shelf: "前台左边"})
	noErr(t, err)
	return p
}

// everyDay is a plan of every day, at serve minutes from now, sent out at
// post minutes from now and closing before minutes before it.
func everyDay(loc *time.Location, serve, before, post int) app.RunPlan {
	now := time.Now().In(loc)
	return app.RunPlan{Days: []int{1, 2, 3, 4, 5, 6, 7}, Serve: now.Add(time.Duration(serve) * time.Minute).Format("15:04"), CloseBefore: before,
		Post: now.Add(time.Duration(post) * time.Minute).Format("15:04"), Run: app.RunPlanRun{Fee: 1500}}
}

func (r *runShop) lastWhy(t *testing.T, place int64) (run *int64, why string) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT plan_last_run, plan_last_why FROM group_run_places WHERE id=$1`, place).Scan(&run, &why))
	return
}

// pickedUp takes orders of a closed run to the road with a rider.
func (r *runShop) pickedUp(t *testing.T, rider int64, ids ...int64) {
	t.Helper()
	ctx, a := context.Background(), testApp
	in := app.DispatchAssign{RiderID: rider}
	for _, id := range ids {
		in.Orders = append(in.Orders, app.DispatchPick{ID: id})
	}
	_, err := a.BatchAssign(ctx, r.branchID, uniq("k"), in, r.staff)
	noErr(t, err)
	for _, id := range ids {
		task, _ := taskOf(t, id)
		_, err = checkedPickup(a, ctx, task, rider)
		noErr(t, err)
	}
}

// B43-4: a plan that goes out the 10 minutes before its deadline it may
// goes out, though the clock comes by some seconds later; one whose deadline
// has passed is late, no fault.
func TestReviewR12B4PlanWithTheLeastNotice(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	loc := dayZone(t, r)
	p := r.savedPlace(t, "Tower One")
	// by the minute it is: served in 70, closed 60 before that, sent now
	_, err := a.SaveRunPlan(ctx, r.branchID, p.ID, r.owner, everyDay(loc, 70, 60, 0))
	noErr(t, err)
	planDue(t, p.ID, 0)
	_, err = a.RunGroupRunClock(ctx)
	noErr(t, err)
	if run, why := r.lastWhy(t, p.ID); run == nil || why != "" {
		t.Fatalf("the run of the day: %v, why %q", run, why)
	}
	q := r.savedPlace(t, "Tower Two")
	_, err = a.SaveRunPlan(ctx, r.branchID, q.ID, r.owner, everyDay(loc, 45, 60, -26))
	noErr(t, err)
	planDue(t, q.ID, 26)
	_, err = a.RunGroupRunClock(ctx)
	noErr(t, err)
	if run, why := r.lastWhy(t, q.ID); run != nil || why != "late" {
		t.Fatalf("its deadline has passed: run %v, why %q", run, why)
	}
}

// B43-5: a run that cannot be closed holds up no other store's.
func TestReviewR12B4OneRunThatFails(t *testing.T) {
	r, s := newRunShop(t), newRunShop(t)
	ctx, a := context.Background(), testApp
	_, ann := customer(t)
	bad, good := r.drop(t, nil), s.drop(t, nil)
	oa, ob := r.place(t, bad, ann, runLine(r.rice, 1)), s.place(t, good, ann, runLine(s.rice, 1))
	for i, id := range []int64{bad.ID, good.ID} {
		_, err := a.DB.Exec(ctx, `UPDATE group_runs SET closes_at = now() - make_interval(mins => $2) WHERE id=$1`, id, 2-i)
		noErr(t, err)
	}
	_, err := a.DB.Exec(ctx, fmt.Sprintf(`CREATE FUNCTION r12_b4_no() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'no'; END $$;
		CREATE TRIGGER r12_b4_no BEFORE UPDATE ON group_runs FOR EACH ROW WHEN (NEW.id = %d) EXECUTE FUNCTION r12_b4_no()`, bad.ID))
	noErr(t, err)
	mended := func() { _, _ = a.DB.Exec(ctx, `DROP FUNCTION IF EXISTS r12_b4_no() CASCADE`) }
	t.Cleanup(mended)
	if _, err = a.RunGroupRunClock(ctx); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("run %d", bad.ID)) {
		t.Fatalf("which one failed is said: %v", err)
	}
	if st, _ := orderState(t, ob.ID); st != "accepted" {
		t.Fatalf("the other store's order is %s", st)
	}
	checked(t, "the other store's", ob.ID)
	mended()
	_, err = a.RunGroupRunClock(ctx)
	noErr(t, err)
	if st, _ := orderState(t, oa.ID); st != "accepted" {
		t.Fatalf("mended, its order is %s", st)
	}
	checked(t, "mended", oa.ID)
}

// B43-7, B43-8, B43-25: put off, each customer is told the new time; once a
// bag is out, the time stays. Who did it is written down.
func TestReviewR12B4PutOff(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	annID, ann := customer(t)
	bobID, bob := customer(t)
	run := r.drop(t, nil)
	oa, ob := r.place(t, run, ann, runLine(r.rice, 1)), r.place(t, run, bob, runLine(r.tea, 1))
	_, err := a.CloseGroupRunNow(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	later := r.serve.Add(90 * time.Minute)
	_, err = a.PostponeGroupRun(ctx, r.branchID, run.ID, r.owner, later)
	noErr(t, err)
	var tz string
	noErr(t, a.DB.QueryRow(ctx, `SELECT timezone FROM branches WHERE id=$1`, r.branchID).Scan(&tz))
	loc, err := time.LoadLocation(tz)
	noErr(t, err)
	for _, id := range []int64{annID, bobID} {
		title, args := toldOf(t, id, "run_postponed")
		if title == "" || args["time"] != later.In(loc).Format("01-02 15:04") {
			t.Fatalf("told %q %v, the new time is %s", title, args, later.In(loc).Format("01-02 15:04"))
		}
	}
	o := mustOrder(t, oa.ID)
	if o.ScheduledFor == nil || !o.ScheduledFor.Equal(later) {
		t.Fatalf("Ann's order is for %v", o.ScheduledFor)
	}
	oa, ob = readyPack(t, o, r.staff), readyPack(t, mustOrder(t, ob.ID), r.staff)
	r.pickedUp(t, r.rider1, oa.ID)
	_, err = a.PostponeGroupRun(ctx, r.branchID, run.ID, r.owner, later.Add(time.Hour))
	wantCode(t, err, "RUN_LEFT")
	if x := mustOrder(t, oa.ID); !x.ScheduledFor.Equal(later) {
		t.Fatalf("out already, Ann's order is for %v", x.ScheduledFor)
	}
	checked(t, "put off", oa.ID)
	checked(t, "put off", ob.ID)
	var acts []string
	rows, err := a.DB.Query(ctx, `SELECT action FROM audit_logs WHERE branch_id=$1 AND actor_id=$2 AND action LIKE 'group_run.%' ORDER BY id`,
		r.branchID, r.owner.ID)
	noErr(t, err)
	for rows.Next() {
		var x string
		noErr(t, rows.Scan(&x))
		acts = append(acts, x)
	}
	if !slices.Equal(acts, []string{"group_run.closed_now", "group_run.postponed"}) {
		t.Fatalf("written down: %v", acts)
	}
}

// B43-25: called off by staff, each order says who did it.
func TestReviewR12B4WhoCalledItOff(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	_, ann := customer(t)
	run := r.drop(t, nil)
	o := r.place(t, run, ann, runLine(r.rice, 1))
	_, err := a.CancelGroupRun(ctx, r.branchID, run.ID, r.owner, "下雨送不了")
	noErr(t, err)
	var by *int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT actor_id FROM audit_logs WHERE order_id=$1 AND action IN ('order.reject', 'order.rejected') ORDER BY id DESC LIMIT 1`,
		o.ID).Scan(&by))
	if by == nil || *by != r.owner.ID {
		t.Fatalf("closed by %v, the owner is %d", by, r.owner.ID)
	}
	checked(t, "called off", o.ID)
}

// B43-9, B43-10, B43-14, B43-26: what a run with orders already has is not
// checked again when its deadline is moved, and it goes on at its own place
// whatever was changed of the saved one; the desk's pages hear of it.
func TestReviewR12B4EditedAfterOrders(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	_, ann := customer(t)
	p := r.savedPlace(t, "Ayala Tower One")
	in := app.GroupRunIn{Mode: "drop", PlaceID: p.ID, ServeAt: r.serve, Fee: 1000,
		Items: []app.GroupRunItemIn{{ItemID: r.rice}, {ItemID: r.tea}}}
	run, err := a.StartGroupRun(ctx, r.branchID, r.owner, in)
	noErr(t, err)
	o := r.place(t, run, ann, runLine(r.rice, 1))
	lat, lng := r.lat, r.lng
	_, err = a.SaveRunPlace(ctx, r.branchID, p.ID, r.owner, app.RunPlaceIn{Name: "Ayala Tower One", Line: "Ayala Ave, Makati", Lat: &lat, Lng: &lng,
		Shelf: "二楼电梯口"})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE menu_items SET archived=true WHERE id=$1`, r.tea)
	noErr(t, err)
	conn, err := otherConn(t).Acquire(ctx)
	noErr(t, err)
	defer conn.Release()
	_, err = conn.Exec(ctx, "LISTEN "+app.NotifyChannel)
	noErr(t, err)
	closes := r.serve.Add(-30 * time.Minute)
	in.ClosesAt, in.Note = &closes, "多等半小时"
	run, err = a.EditGroupRun(ctx, r.branchID, run.ID, r.owner, in)
	noErr(t, err)
	if !run.ClosesAt.Equal(closes) || run.PlaceShelf != "前台左边" || len(run.Items) != 2 {
		t.Fatalf("moved its deadline: %s", toJSON(t, run))
	}
	lctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for {
		n, err := conn.Conn().WaitForNotification(lctx)
		if err != nil {
			t.Fatalf("no page heard of it: %v", err)
		}
		var ev app.Event
		if json.Unmarshal([]byte(n.Payload), &ev) == nil && ev.BranchID == r.branchID {
			break
		}
	}
	// goods it did not have are still checked, and those it had stay
	bad := in
	bad.Items = append(slices.Clone(in.Items), app.GroupRunItemIn{ItemID: r.tea + 1_000_000})
	_, err = a.EditGroupRun(ctx, r.branchID, run.ID, r.owner, bad)
	wantCode(t, err, "VALIDATION")
	bad.Items = in.Items[:1]
	_, err = a.EditGroupRun(ctx, r.branchID, run.ID, r.owner, bad)
	wantCode(t, err, "RUN_LOCKED")
	checked(t, "its deadline moved", o.ID)
}

// B43-14: a plan's run taken to another saved place, whose own plan had its
// run of the day.
func TestReviewR12B4PlansRunTakenElsewhere(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	loc := dayZone(t, r)
	one, two := r.savedPlace(t, "Tower One"), r.savedPlace(t, "Tower Two")
	for i, p := range []*app.RunPlace{one, two} {
		_, err := a.SaveRunPlan(ctx, r.branchID, p.ID, r.owner, everyDay(loc, 120+10*i, 60, -1))
		noErr(t, err)
		planDue(t, p.ID, 1)
	}
	_, err := a.RunGroupRunClock(ctx)
	noErr(t, err)
	first := placeRuns(t, one.ID)
	if len(first) != 1 || len(placeRuns(t, two.ID)) != 1 {
		t.Fatalf("the day's runs: %v and %v", first, placeRuns(t, two.ID))
	}
	run, err := a.StoreGroupRun(ctx, r.branchID, first[0], r.owner)
	noErr(t, err)
	closes := run.ClosesAt
	run, err = a.EditGroupRun(ctx, r.branchID, run.ID, r.owner, app.GroupRunIn{Mode: "drop", PlaceID: two.ID, ServeAt: run.ServeAt, ClosesAt: &closes, Fee: 1500})
	noErr(t, err)
	if run.PlaceName != "Tower Two" || run.PlanDay != "" {
		t.Fatalf("taken to Tower Two: %s", toJSON(t, run))
	}
}

// B43-12, B43-22: skips that all fall on the plan's one weekday leave it a
// next one; a plan for fan groups does not go out when none may be sent to.
func TestReviewR12B4PlanDays(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	loc := dayZone(t, r)
	groupRules(t, noQuiet)
	gid, _, _ := newGroup(t, r.store, r.owner, app.GroupIn{})
	p := r.savedPlace(t, "Tower One")
	plan := everyDay(loc, 120, 60, -1)
	today := time.Now().In(loc)
	day := int(today.Weekday())
	if day == 0 {
		day = 7
	}
	plan.Days = []int{day}
	for i := range 12 {
		plan.Skips = append(plan.Skips, today.AddDate(0, 0, 7*i).Format(time.DateOnly))
	}
	got, err := a.SaveRunPlan(ctx, r.branchID, p.ID, r.owner, plan)
	noErr(t, err)
	if want := today.AddDate(0, 0, 7*12).Format(time.DateOnly); got.Next == nil || got.Next.In(loc).Format(time.DateOnly) != want {
		t.Fatalf("12 of them skipped, the next is %v, by hand %s", got.Next, want)
	}
	// nothing is sent at this hour
	h := today.Add(-time.Minute).Hour()
	groupRules(t, func(x *app.GroupRules) { x.QuietFrom, x.QuietTo = h, (h+1)%24 })
	plan.Skips, plan.Groups = nil, []int64{gid}
	_, err = a.SaveRunPlan(ctx, r.branchID, p.ID, r.owner, plan)
	wantCode(t, err, "SCHEDULE_QUIET")
	plan.Groups = nil
	_, err = a.SaveRunPlan(ctx, r.branchID, p.ID, r.owner, plan)
	noErr(t, err)
}

// B43-13: a run of a brand nobody can order from online is not started, nor
// made one of another way.
func TestReviewR12B4BrandTakesNoOrders(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	pick := app.GroupRunIn{Mode: "pickup", ServeAt: r.serve}
	run, err := a.StartGroupRun(ctx, r.branchID, r.owner, pick)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE brands SET delivery=false WHERE id=$1`, mainBrand(t, r.branchID))
	noErr(t, err)
	pick.ServeAt = r.serve.Add(time.Hour)
	_, err = a.StartGroupRun(ctx, r.branchID, r.owner, pick)
	wantCode(t, err, "SERVICE_UNAVAILABLE")
	lat, lng := r.lat, r.lng
	_, err = a.EditGroupRun(ctx, r.branchID, run.ID, r.owner, app.GroupRunIn{Mode: "drop", PlaceName: "Tower", PlaceLat: &lat, PlaceLng: &lng, ServeAt: r.serve})
	wantCode(t, err, "SERVICE_UNAVAILABLE")
}

// B35…-6, B43-23 (SJ27): a bag of a run to one place does not go ahead of
// the others with a courier either.
func TestReviewR12B4CourierWaitsForTheRun(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	_, ann := customer(t)
	_, bob := customer(t)
	run := r.drop(t, nil)
	oa, ob := r.place(t, run, ann, runLine(r.rice, 1)), r.place(t, run, bob, runLine(r.rice, 1))
	_, err := a.CloseGroupRunNow(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	oa = readyPack(t, mustOrder(t, oa.ID), r.staff)
	_, err = checkedCourier(a, ctx, oa.ID, lalamove("Rico 0917 555 0101", 9500), r.staff)
	wantCode(t, err, "RUN_NOT_READY")
	ob = readyPack(t, mustOrder(t, ob.ID), r.staff)
	_, err = checkedCourier(a, ctx, oa.ID, lalamove("Rico 0917 555 0101", 9500), r.staff)
	noErr(t, err)
	checked(t, "with the courier", oa.ID)
	checked(t, "still here", ob.ID)
}

// B37-1, B43-15, B01…-5: a rider who broke down with the bags of a run gets
// there after all: nobody comes for any of them any more.
// B37-2: at the door without having said so, all of the run hear of it.
func TestReviewR12B4ThereAfterAll(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	for _, id := range []int64{r.rider1, r.rider2} {
		_, err := a.SetDuty(ctx, id, true, "")
		noErr(t, err)
	}
	run := r.drop(t, nil)
	var ids, who []int64
	for range 3 {
		id, phone := customer(t)
		who = append(who, id)
		ids = append(ids, r.place(t, run, phone, runLine(r.rice, 1)).ID)
	}
	_, err := a.CloseGroupRunNow(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	for _, id := range ids {
		readyPack(t, mustOrder(t, id), r.staff)
	}
	r.pickedUp(t, r.rider1, ids...)
	lat, lng := r.lat, r.lng
	tr, err := a.ReportTrouble(ctx, r.rider1, uniq("k"), app.TroubleInput{Kind: "vehicle", Food: "ok", Lat: &lat, Lng: &lng, PlaceNote: "7-Eleven"})
	noErr(t, err)
	in := app.SwapArrange{TroubleID: tr.ID, MeetLat: &lat, MeetLng: &lng}
	for _, id := range ids {
		in.Orders = append(in.Orders, app.SwapPlan{OrderID: id, Mode: "meet", RiderID: r.rider2})
	}
	tr, err = a.ArrangeSwap(ctx, r.branchID, r.rider1, uniq("k"), in, r.staff)
	noErr(t, err)
	if len(tr.Swaps) != 3 {
		t.Fatalf("three to be taken over: %s", toJSON(t, tr.Swaps))
	}
	if l, err := a.RiderTakeovers(ctx, r.rider2); err != nil || len(l) != 3 {
		t.Fatalf("Rommel is on his way for %d (%v)", len(l), err)
	}
	// Jun is at the place, waits for the first one's customer, and never
	// tapped "I am there"
	first, _ := taskOf(t, ids[0])
	_, err = a.RiderWait(ctx, first, r.rider1, nil)
	noErr(t, err)
	l, err := a.RiderTakeovers(ctx, r.rider2)
	noErr(t, err)
	for _, s := range l {
		if s.Status == "going" {
			t.Fatalf("Rommel still comes for order %d", s.OrderID)
		}
	}
	for i, id := range ids {
		if _, st := taskOf(t, id); st != "arrived" {
			t.Fatalf("bag %d is %s", i+1, st)
		}
		if title, _ := toldOf(t, who[i], "run_arrived"); i > 0 && title == "" {
			t.Fatalf("customer %d is not told", i+1)
		}
		checked(t, "there after all", id)
	}
}

// B01…-4: an order of a run to one place has the place on the map, also of a
// store whose areas are a list.
func TestReviewR12B4RunsPlaceOnTheMap(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	var mode string
	noErr(t, a.DB.QueryRow(ctx, `SELECT zone_mode FROM branches WHERE id=$1`, r.branchID).Scan(&mode))
	if mode == "map" {
		_, err := a.DB.Exec(ctx, `UPDATE branches SET zone_mode='list' WHERE id=$1`, r.branchID)
		noErr(t, err)
	}
	_, ann := customer(t)
	o := r.place(t, r.drop(t, nil), ann, runLine(r.rice, 1))
	var lat, lng *float64
	noErr(t, a.DB.QueryRow(ctx, `SELECT dest_lat, dest_lng FROM orders WHERE id=$1`, o.ID).Scan(&lat, &lng))
	if lat == nil || lng == nil || *lat != r.lat || *lng != r.lng {
		t.Fatalf("on the map at %v, %v", lat, lng)
	}
}

// B43-20, B43-27, F19-21: a customer saying they paid waits for the order
// before the run, as goods being added to it do; the store's word is said,
// never left out; a new picture of the code has a new address.
func TestReviewR12B4PayClaims(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	gc := r.payCode(t)
	annID, ann := customer(t)
	run := r.drop(t, func(in *app.GroupRunIn) { in.Pay = "first" })
	o := r.place(t, run, ann, runLine(r.rice, 1))
	noErr(t, a.CustomerOrderView(ctx, o))
	was := o.RunPay.Ways[0].Pic
	file, err := a.AddStorePayFile(ctx, r.branchID, r.owner.ID, 0, app.Upload{Data: smallJPEG(t)})
	noErr(t, err)
	_, err = a.SaveStorePayCode(ctx, r.branchID, gc, r.owner, app.StorePayCodeIn{FileID: file, Holder: "河马小馆", Account: "0917 111 1111"})
	noErr(t, err)
	now, err := a.OrderByToken(ctx, r.token)
	noErr(t, err)
	noErr(t, a.CustomerOrderView(ctx, now))
	if x := now.RunPay.Ways[0].Pic; was == 0 || x == was {
		t.Fatalf("the picture was %d, a new one is %d", was, x)
	}

	pic := proof(t, r.token, annID)
	tx, err := otherConn(t).Begin(ctx)
	noErr(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SELECT 1 FROM orders WHERE id=$1 FOR UPDATE`, o.ID)
	noErr(t, err)
	c := make(chan error, 1)
	go func() {
		_, err := a.ClaimRunPay(ctx, r.token, annID, app.RunPayIn{ChannelID: gc, ProofID: pic})
		c <- err
	}()
	lockWaiters(t, 1)
	if _, err := a.DB.Exec(ctx, `SELECT 1 FROM group_runs WHERE id=$1 FOR UPDATE NOWAIT`, run.ID); err != nil {
		t.Fatalf("it holds the run while it waits for the order: %v", err)
	}
	noErr(t, tx.Rollback(ctx))
	noErr(t, <-c)
	_, err = a.CloseGroupRunNow(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	d := payWord(t, o.ID, true)
	d.OK = nil
	_, err = a.DecideRunPay(ctx, r.branchID, run.ID, o.ID, d, r.owner)
	wantCode(t, err, "VALIDATION")
	if st, _ := orderState(t, o.ID); st == "rejected" || st == "cancelled" {
		t.Fatalf("nothing was said, and the order is %s", st)
	}
	_, err = a.DecideRunPay(ctx, r.branchID, run.ID, o.ID, payWord(t, o.ID, true), r.owner)
	noErr(t, err)
	checked(t, "paid", o.ID)
}

// B43-29, B43-30, F17-5: who closed their account is told of a place no
// more; a place's code typed with a capital; the day of a run is a whole
// date, which the page writes its reader's way.
func TestReviewR12B4PlaceWatchers(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	loc := dayZone(t, r)
	p := r.savedPlace(t, "Tower One")
	ann, _ := customer(t)
	bob, _ := customer(t)
	loud := strings.ToUpper(p.Code[:1]) + p.Code[1:]
	for _, id := range []int64{ann, bob} {
		_, err := a.WatchRunPlace(ctx, " "+loud+" ", id, true)
		noErr(t, err)
	}
	if v, err := a.RunPlaceByCode(ctx, strings.ToUpper(p.Code), ann); err != nil || v.Watchers != 2 {
		t.Fatalf("by its code in capitals: %+v %v", v, err)
	}
	noErr(t, a.CloseAccount(ctx, bob, "注销"))
	if v, err := a.RunPlaceByCode(ctx, p.Code, ann); err != nil || v.Watchers != 1 {
		t.Fatalf("Bob is gone: %+v %v", v, err)
	}
	plan := everyDay(loc, 120, 60, -1)
	plan.Tell = true
	_, err := a.SaveRunPlan(ctx, r.branchID, p.ID, r.owner, plan)
	noErr(t, err)
	planDue(t, p.ID, 1)
	_, err = a.RunGroupRunClock(ctx)
	noErr(t, err)
	if placeTold(t, ann) != 1 || placeTold(t, bob) != 0 {
		t.Fatalf("told: Ann %d, Bob %d", placeTold(t, ann), placeTold(t, bob))
	}
	var day string
	noErr(t, a.DB.QueryRow(ctx, `SELECT msg_args->>'day' FROM customer_messages WHERE customer_id=$1 AND msg_key='run.place'`, ann).Scan(&day))
	if day != time.Now().In(loc).Format(time.DateOnly) {
		t.Fatalf("the day told is %q", day)
	}
}

// F19-22: the goods a run of a brand may name are the brand's own.
func TestReviewR12B4RunGoods(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	main := mainBrand(t, r.branchID)
	all, err := a.RunGoods(ctx, r.branchID, main, r.owner)
	noErr(t, err)
	for _, id := range []int64{r.tea, r.rice, r.noodles} {
		if !slices.Contains(all, id) {
			t.Fatalf("goods %d not among the store's: %v", id, all)
		}
	}
	_, err = a.DB.Exec(ctx, `UPDATE brands SET own_menu=true WHERE id=$1`, main)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO brand_items (brand_id, item_id) VALUES ($1, $2)`, main, r.tea)
	noErr(t, err)
	if some, err := a.RunGoods(ctx, r.branchID, main, r.owner); err != nil || !slices.Equal(some, []int64{r.tea}) {
		t.Fatalf("a brand with goods of its own: %v %v", some, err)
	}
	other := newStore(t, false)
	if _, err := a.RunGoods(ctx, r.branchID, main, userByLogin(t, other.ownerName)); err == nil {
		t.Fatal("another store read the goods")
	}
}
