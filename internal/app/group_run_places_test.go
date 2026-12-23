package app_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 商家拼单's saved places, their codes and weekly plans
// (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ32, SJ33, docs/PRICING_CHECK.md §3
// row 143). A run the plan starts is a run like one started by hand: the
// amounts of its orders are SJ-S7 of PRICING_CHECK.md §4, worked out by
// hand there; never copy one from the program's output.

// dayZone moves the store to a clock where it is day now (7:00 to 17:00),
// so that a plan's day, its deadline and its time all fall on today.
func dayZone(t *testing.T, r *runShop) *time.Location {
	t.Helper()
	for off := -12; off <= 14; off++ {
		name := fmt.Sprintf("Etc/GMT%+d", -off)
		if off == 0 {
			name = "UTC"
		}
		loc, err := time.LoadLocation(name)
		if err != nil {
			continue
		}
		if h := time.Now().In(loc).Hour(); h >= 7 && h < 17 {
			_, err := testApp.DB.Exec(context.Background(), `UPDATE branches SET timezone=$2 WHERE id=$1`, r.branchID, name)
			noErr(t, err)
			return loc
		}
	}
	t.Fatal("no zone where it is day")
	return nil
}

// planDue makes the plan's hour come: so many minutes ago.
func planDue(t *testing.T, place int64, ago int) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `UPDATE group_run_places SET plan_next = now() - make_interval(mins => $2) WHERE id=$1`, place, ago)
	noErr(t, err)
}

func placeRuns(t *testing.T, place int64) []int64 {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), `SELECT id FROM group_runs WHERE place_id=$1 ORDER BY id`, place)
	noErr(t, err)
	var ids []int64
	for rows.Next() {
		var id int64
		noErr(t, rows.Scan(&id))
		ids = append(ids, id)
	}
	return ids
}

func placeTold(t *testing.T, customerID int64) int {
	t.Helper()
	var n int
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT count(*) FROM customer_messages WHERE customer_id=$1 AND msg_key='run.place'`,
		customerID).Scan(&n))
	return n
}

func TestGroupRunPlaces(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	loc := dayZone(t, r)
	groupRules(t, noQuiet)
	gid, _, _ := newGroup(t, r.store, r.owner, app.GroupIn{})
	ann, annPhone := customer(t)
	bob, _ := customer(t)

	// a place: its map point, its name and its shelf (SJ32)
	lat, lng := r.lat, r.lng
	_, err := a.SaveRunPlace(ctx, r.branchID, 0, r.owner, app.RunPlaceIn{Name: "", Lat: &lat, Lng: &lng})
	wantCode(t, err, "VALIDATION")
	p, err := a.SaveRunPlace(ctx, r.branchID, 0, r.owner, app.RunPlaceIn{Name: "Ayala Tower One", Line: "Ayala Ave, Makati", Lat: &lat, Lng: &lng})
	noErr(t, err)
	if p.Code == "" || p.Plan.Days == nil || len(p.Plan.Days) != 0 || p.Next != nil || p.Watchers != 0 || p.Avg != nil {
		t.Fatalf("new place %+v", p)
	}
	p, err = a.SaveRunPlace(ctx, r.branchID, p.ID, r.owner, app.RunPlaceIn{Name: "Ayala Tower One 大堂", Line: "Ayala Ave, Makati",
		Lat: &lat, Lng: &lng, Shelf: "前台左边的架子"})
	noErr(t, err)
	code := p.Code
	if p.Name != "Ayala Tower One 大堂" || p.Shelf != "前台左边的架子" || p.Code != code {
		t.Fatalf("saved place %+v", p)
	}

	// its code, as anyone reads it: no run, no plan; Ann asks to be told
	v, err := a.RunPlaceByCode(ctx, code, 0)
	noErr(t, err)
	if v.Name != "Ayala Tower One 大堂" || len(v.Runs) != 0 || v.Next != nil || v.Watching {
		t.Fatalf("place's page %+v", v)
	}
	on, err := a.WatchRunPlace(ctx, code, ann, true)
	noErr(t, err)
	if !on {
		t.Fatal("not watching")
	}
	_, err = a.WatchRunPlace(ctx, code, ann, true)
	noErr(t, err)
	if v, err = a.RunPlaceByCode(ctx, code, ann); err != nil || !v.Watching || v.Watchers != 1 {
		t.Fatalf("watching %+v %v", v, err)
	}
	_, err = a.RunPlaceByCode(ctx, "nothing1", 0)
	wantCode(t, err, "RUN_PLACE_NOT_FOUND")

	// the plan (SJ33): every day, its time two hours from now, closing an
	// hour before, sent 5 minutes ago; each pays 15.00 for the delivery
	now := time.Now().In(loc)
	serve := now.Add(2 * time.Hour).Format("15:04")
	post := now.Add(-5 * time.Minute).Format("15:04")
	all := []int{1, 2, 3, 4, 5, 6, 7}
	plan := app.RunPlan{Days: all, Serve: serve, CloseBefore: 60, Post: post, Groups: []int64{gid}, Tell: true,
		Run: app.RunPlanRun{Fee: 1500, Note: "每天午市"}}
	bad := plan
	bad.Days = []int{8}
	_, err = a.SaveRunPlan(ctx, r.branchID, p.ID, r.owner, bad)
	wantCode(t, err, "VALIDATION")
	bad = plan
	bad.Post = now.Add(90 * time.Minute).Format("15:04")
	_, err = a.SaveRunPlan(ctx, r.branchID, p.ID, r.owner, bad)
	wantCode(t, err, "RUN_PLAN_TIME")
	bad = plan
	bad.Groups = []int64{gid + 100000}
	_, err = a.SaveRunPlan(ctx, r.branchID, p.ID, r.owner, bad)
	wantCode(t, err, "VALIDATION")
	bad = plan
	bad.Run.Pay = "first" // the store has no code to be paid by transfer with
	_, err = a.SaveRunPlan(ctx, r.branchID, p.ID, r.owner, bad)
	wantCode(t, err, "RUN_NO_CODE")
	p, err = a.SaveRunPlan(ctx, r.branchID, p.ID, r.owner, plan)
	noErr(t, err)
	// today's hour passed: the next is tomorrow's
	tomorrow := now.AddDate(0, 0, 1).Format("2006-01-02")
	if p.Next == nil || p.Next.In(loc).Format("2006-01-02") != tomorrow || p.Next.In(loc).Format("15:04") != serve {
		t.Fatalf("next %v, want %s %s", p.Next, tomorrow, serve)
	}
	if p.Plan.Run.Pay != "any" || p.Plan.Run.WaitMinutes != 15 || p.Plan.Run.Fee != 1500 {
		t.Fatalf("plan's run %+v", p.Plan.Run)
	}

	// its hour comes: today's run is started as the owner, sent to the
	// group, and Ann is told
	planDue(t, p.ID, 5)
	_, err = a.RunGroupRunClock(ctx)
	noErr(t, err)
	runs := placeRuns(t, p.ID)
	if len(runs) != 1 {
		t.Fatalf("runs %v", runs)
	}
	run, err := a.StoreGroupRun(ctx, r.branchID, runs[0], r.owner)
	noErr(t, err)
	today := now.Format("2006-01-02")
	if run.PlaceName != "Ayala Tower One 大堂" || run.PlaceShelf != "前台左边的架子" || run.Fee != 1500 || run.Note != "每天午市" ||
		run.PlanDay != today || run.ServeAt.In(loc).Format("15:04") != serve ||
		run.ServeAt.Sub(run.ClosesAt) != time.Hour || run.PlaceID == nil || *run.PlaceID != p.ID || run.Status != "open" {
		t.Fatalf("plan's run %+v", run)
	}
	var perks int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM group_perks WHERE run_id=$1 AND kind='run' AND $2 = ANY(group_ids)`, run.ID, gid).Scan(&perks))
	if perks != 1 {
		t.Fatalf("sent to the group %d times", perks)
	}
	if placeTold(t, ann) != 1 || placeTold(t, bob) != 0 {
		t.Fatalf("told ann %d, bob %d", placeTold(t, ann), placeTold(t, bob))
	}
	var pushes int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='run_place_push' AND (payload->>'run_id')::bigint=$1`, run.ID).Scan(&pushes))
	if pushes != 1 {
		t.Fatalf("pushes %d", pushes)
	}
	p, err = a.SaveRunPlace(ctx, r.branchID, p.ID, r.owner, app.RunPlaceIn{Name: p.Name, Line: p.Line, Lat: &lat, Lng: &lng, Shelf: p.Shelf})
	noErr(t, err)
	if p.LastOn != today || p.LastRun == nil || *p.LastRun != run.ID || p.LastWhy != "" || p.Next == nil ||
		p.Next.In(loc).Format("2006-01-02") != tomorrow {
		t.Fatalf("place after its day %+v", p)
	}
	if v, err = a.RunPlaceByCode(ctx, code, ann); err != nil || len(v.Runs) != 1 || v.Runs[0].Code != run.Code || v.Next == nil {
		t.Fatalf("place's page with its run %+v %v", v, err)
	}
	// the clock again, and the same hour again: still the one run
	_, err = a.RunGroupRunClock(ctx)
	noErr(t, err)
	planDue(t, p.ID, 5)
	_, err = a.RunGroupRunClock(ctx)
	noErr(t, err)
	if runs := placeRuns(t, p.ID); len(runs) != 1 {
		t.Fatalf("runs after the hour came twice %v", runs)
	}

	// SJ-S7: an order of the plan's run is priced as one of a run started by
	// hand: 卤肉饭 150.00 + 奶茶 90.00, the delivery 15.00 = 255.00
	o := r.place(t, run, annPhone, runLine(r.rice, 1), runLine(r.tea, 1))
	if o.Totals.Subtotal != 24000 || o.Totals.DeliveryFee != 1500 || o.Totals.Total != 25500 {
		t.Fatalf("SJ-S7 totals %+v", o.Totals)
	}
	checked(t, "an order of a plan's run", o.ID)
	// the same cart not in the run: the area's delivery 49.00 = 289.00
	coupons := []int64{}
	q, err := a.CreateQuote(ctx, r.slug, app.QuoteInput{ServiceType: "delivery", ZoneID: &r.zoneID,
		Items: []app.QuoteLineInput{runLine(r.rice, 1), runLine(r.tea, 1)}, CouponIDs: &coupons}, annPhone)
	noErr(t, err)
	if q.Totals.Total != 28900 {
		t.Fatalf("SJ-S7 outside the run %+v", q.Totals)
	}

	// a day skipped, and paused: no next
	p, err = a.SaveRunPlan(ctx, r.branchID, p.ID, r.owner, func() app.RunPlan { x := plan; x.Skips = []string{tomorrow, "2020-01-01"}; return x }())
	noErr(t, err)
	if p.Next == nil || p.Next.In(loc).Format("2006-01-02") != now.AddDate(0, 0, 2).Format("2006-01-02") || len(p.Plan.Skips) != 1 {
		t.Fatalf("skipping tomorrow: %+v", p)
	}
	p, err = a.SaveRunPlan(ctx, r.branchID, p.ID, r.owner, func() app.RunPlan { x := plan; x.Paused = true; return x }())
	noErr(t, err)
	if p.Next != nil {
		t.Fatalf("paused, next %v", p.Next)
	}

	// an hour that came too long ago is passed over (the worker was down)
	_, err = a.SaveRunPlan(ctx, r.branchID, p.ID, r.owner, plan)
	noErr(t, err)
	planDue(t, p.ID, 40)
	_, err = a.RunGroupRunClock(ctx)
	noErr(t, err)
	p, err = a.SaveRunPlace(ctx, r.branchID, p.ID, r.owner, app.RunPlaceIn{Name: p.Name, Line: p.Line, Lat: &lat, Lng: &lng, Shelf: p.Shelf})
	noErr(t, err)
	if p.LastWhy != "late" || p.LastRun != nil || len(placeRuns(t, p.ID)) != 1 {
		t.Fatalf("late: %+v", p)
	}

	// started by hand at the place: its fields are the place's, the
	// watchers are told when the store says so; a place is for a drop
	_, err = a.StartGroupRun(ctx, r.branchID, r.owner, app.GroupRunIn{Mode: "pickup", PlaceID: p.ID, ServeAt: r.serve})
	wantCode(t, err, "VALIDATION")
	hand, err := a.StartGroupRun(ctx, r.branchID, r.owner, app.GroupRunIn{Mode: "drop", PlaceID: p.ID, PlaceName: "别的",
		ServeAt: run.ServeAt.Add(time.Hour), Fee: 1000, Tell: true})
	noErr(t, err)
	if hand.PlaceName != "Ayala Tower One 大堂" || hand.PlaceShelf != "前台左边的架子" || hand.PlanDay != "" || placeTold(t, ann) != 2 {
		t.Fatalf("by hand %+v, told %d", hand, placeTold(t, ann))
	}
	_, err = a.StartGroupRun(ctx, r.branchID, r.owner, app.GroupRunIn{Mode: "drop", PlaceID: p.ID, ServeAt: run.ServeAt.Add(2 * time.Hour)})
	noErr(t, err)
	if placeTold(t, ann) != 2 {
		t.Fatal("told without the store saying so")
	}
	places, err := a.RunPlaces(ctx, r.branchID, r.owner)
	noErr(t, err)
	if len(places) != 1 || places[0].Watchers != 1 {
		t.Fatalf("places %+v", places)
	}

	// Ann stops being told; the place taken away: its code leads nowhere, its runs stay
	_, err = a.WatchRunPlace(ctx, code, ann, false)
	noErr(t, err)
	if v, _ = a.RunPlaceByCode(ctx, code, ann); v.Watching || v.Watchers != 0 {
		t.Fatalf("stopped watching %+v", v)
	}
	noErr(t, a.RemoveRunPlace(ctx, r.branchID, p.ID, r.owner))
	_, err = a.RunPlaceByCode(ctx, code, 0)
	wantCode(t, err, "RUN_PLACE_NOT_FOUND")
	run, err = a.StoreGroupRun(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	if run.PlaceID != nil || run.PlaceName != "Ayala Tower One 大堂" || run.Status != "open" {
		t.Fatalf("run of a place taken away %+v", run)
	}
	checked(t, "the place taken away", o.ID)
}
