package app_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The trip of a 商家拼单 to one place (docs/MERCHANT_GROUP_ORDER_DESIGN.md
// SJ23, SJ27–SJ30, §20.9): out together once all is packed, split between
// two riders by number, everyone told at the place, the groups' grey lines,
// and a paid bag nobody came for left at the shelf. No amount changes
// here: what is taken at the door is what was always taken, every step is
// checked.

// toldOf is the newest message of the customer's box for an order event:
// its Chinese title and what it says besides.
func toldOf(t *testing.T, customerID int64, event string) (string, map[string]string) {
	t.Helper()
	var title string
	var raw []byte
	err := testApp.DB.QueryRow(context.Background(), `SELECT title, msg_args FROM customer_messages
		WHERE customer_id=$1 AND msg_key=$2 ORDER BY id DESC LIMIT 1`, customerID, "order."+event).Scan(&title, &raw)
	if err != nil {
		return "", nil
	}
	args := map[string]string{}
	noErr(t, json.Unmarshal(raw, &args))
	return title, args
}

// runLines is the grey lines of a run in the group, as its store reads them.
func (r *runShop) runLines(t *testing.T, gid int64) []app.GroupSys {
	t.Helper()
	ms, _, err := testApp.StoreGroupMessages(context.Background(), r.branchID, r.owner, gid, 0, 0, "zh")
	noErr(t, err)
	var out []app.GroupSys
	for _, m := range ms {
		if m.Kind == "sys" && m.Sys != nil {
			out = append(out, *m.Sys)
		}
	}
	return out
}

func taskOf(t *testing.T, id int64) (task int64, status string) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT id, status FROM delivery_tasks WHERE order_id=$1
		ORDER BY id DESC LIMIT 1`, id).Scan(&task, &status))
	return
}

// SJ23, SJ27–SJ29: three orders paid at the door, out once all are packed,
// two to Jun and one to Mark; each of Jun's two told when he is there.
func TestGroupRunTrip(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	groupRules(t, noQuiet)
	gid, brandCode, _ := newGroup(t, r.store, r.owner, app.GroupIn{})
	annID, annPhone := customer(t)
	bobID, bobPhone := customer(t)
	catID, catPhone := customer(t)
	joinGroup(t, annID, brandCode)
	run := r.drop(t, nil)
	sendPerk(t, r.store, r.owner, app.GroupPerkIn{Kind: "run", GroupIDs: []int64{gid}, RunID: run.ID})
	oa := r.place(t, run, annPhone, runLine(r.rice, 1))
	ob := r.place(t, run, bobPhone, runLine(r.tea, 1))
	oc := r.place(t, run, catPhone, runLine(r.noodles, 1))

	// closed: the group reads it with its 3 orders (SJ23)
	_, err := a.CloseGroupRunNow(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	if l := r.runLines(t, gid); len(l) != 1 || l[0].Type != "run_closed" || l[0].Text != "3" {
		t.Fatalf("the group's lines once closed: %s", toJSON(t, l))
	}
	if v := groupPage(t, annID, gid); !hasSys(v.Messages, "run_closed") {
		t.Fatalf("Ann reads no closed line: %s", toJSON(t, v.Messages))
	}
	ga, err := a.GetOrder(ctx, oa.ID)
	noErr(t, err)
	if ga.RunMode != "drop" || ga.RunNo != 1 {
		t.Fatalf("Ann's order on the desk: mode %q, number %d", ga.RunMode, ga.RunNo)
	}

	// two packed of three: no rider yet, the desk is told how far it is (SJ27)
	oa, ob = readyPack(t, ga, r.staff), readyPack(t, mustOrder(t, ob.ID), r.staff)
	checked(t, "packed", oa.ID)
	checked(t, "packed", ob.ID)
	_, err = a.BatchAssign(ctx, r.branchID, uniq("k"), app.DispatchAssign{RiderID: r.rider1,
		Orders: []app.DispatchPick{{ID: oa.ID}, {ID: ob.ID}}}, r.staff)
	wantCode(t, err, "RUN_NOT_READY")
	if d, _ := detailOf(t, err)["detail"].(map[string]any); d == nil || d["ready"] != 2 || d["total"] != 3 {
		t.Fatalf("the refusal says how far the run is: %+v", detailOf(t, err))
	}
	_, err = a.AssignRider(ctx, oa.ID, r.rider1, r.staff)
	wantCode(t, err, "RUN_NOT_READY")

	// all packed: 01 and 02 to Jun, 03 to Mark
	oc = readyPack(t, mustOrder(t, oc.ID), r.staff)
	checked(t, "packed", oc.ID)
	_, err = a.BatchAssign(ctx, r.branchID, uniq("k"), app.DispatchAssign{RiderID: r.rider1,
		Orders: []app.DispatchPick{{ID: oa.ID}, {ID: ob.ID}}}, r.staff)
	noErr(t, err)
	_, err = a.BatchAssign(ctx, r.branchID, uniq("k"), app.DispatchAssign{RiderID: r.rider2,
		Orders: []app.DispatchPick{{ID: oc.ID}}}, r.staff)
	noErr(t, err)
	ta, _ := taskOf(t, oa.ID)
	tb, _ := taskOf(t, ob.ID)
	tc, _ := taskOf(t, oc.ID)
	for _, x := range [][2]int64{{ta, r.rider1}, {tb, r.rider1}, {tc, r.rider2}} {
		_, err = checkedPickup(a, ctx, x[0], x[1])
		noErr(t, err)
	}
	// the rider reads where the run goes and where a bag is left (SJ30)
	ro := mustOrder(t, oa.ID)
	noErr(t, a.ForRider(ctx, ro))
	if ro.RunTrip == nil || ro.RunTrip.Place != "Ayala Tower One" || ro.RunTrip.Shelf != "一楼大堂前台左边" || ro.RunTrip.Wait != 15 {
		t.Fatalf("the rider's trip: %s", toJSON(t, ro.RunTrip))
	}

	// Jun at the place: both his bags are there, Ann and Bob are told with their numbers; Cat not yet (SJ29)
	_, err = a.RiderArrive(ctx, ta, r.rider1)
	noErr(t, err)
	for _, x := range []struct {
		id, customer int64
		no           string
	}{{oa.ID, annID, "01"}, {ob.ID, bobID, "02"}} {
		if _, st := taskOf(t, x.id); st != "arrived" {
			t.Fatalf("order %s of Jun's: %s", x.no, st)
		}
		checked(t, "arrived", x.id)
		title, args := toldOf(t, x.customer, "run_arrived")
		if title != "拼单已送到 Ayala Tower One 一楼大堂前台左边，凭取餐号 "+x.no+" 来拿" || args["num"] != x.no {
			t.Fatalf("customer of %s told %q %v", x.no, title, args)
		}
	}
	if _, st := taskOf(t, oc.ID); st != "picked_up" {
		t.Fatalf("Mark's bag: %s", st)
	}
	if title, _ := toldOf(t, catID, "run_arrived"); title != "" {
		t.Fatalf("Cat is told before Mark is there: %q", title)
	}
	if l := r.runLines(t, gid); len(l) != 2 || l[1].Type != "run_arrived" || l[1].Text != "Ayala Tower One" {
		t.Fatalf("the group's lines once there: %s", toJSON(t, l))
	}
	// Mark there after: Cat told, the group not told again
	_, err = a.RiderArrive(ctx, tc, r.rider2)
	noErr(t, err)
	checked(t, "arrived", oc.ID)
	if title, args := toldOf(t, catID, "run_arrived"); args["num"] != "03" {
		t.Fatalf("Cat told %q %v", title, args)
	}
	if l := r.runLines(t, gid); len(l) != 2 {
		t.Fatalf("the group told twice: %s", toJSON(t, l))
	}

	// a bag with cash to take is not left at the shelf (SJ30): it is handed over, or comes back
	_, err = a.RunLeave(ctx, ta, r.rider1)
	wantCode(t, err, "RUN_NOT_PAID")
	for _, x := range []struct {
		task, rider int64
		o           *app.Order
	}{{ta, r.rider1, oa}, {tb, r.rider1, ob}, {tc, r.rider2, oc}} {
		got, err := a.RiderDeliver(ctx, x.task, x.rider, x.o.Totals.Total)
		noErr(t, err)
		checked(t, "handed over by number", got.ID)
	}
	// all handed over: the run is done (送完)
	_, err = a.RunGroupRunClock(ctx)
	noErr(t, err)
	got, err := a.StoreGroupRun(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	if got.Status != "done" {
		t.Fatalf("every bag handed over, the run is %s", got.Status)
	}
}

// SJ30: a bag paid in full nobody came for is left at the shelf after the
// wait, with its photo, and counts as delivered; its customer is told
// where. A run that failed or was called off says so in its groups (SJ23).
func TestGroupRunLeftAtShelf(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	groupRules(t, noQuiet)
	gid, _, _ := newGroup(t, r.store, r.owner, app.GroupIn{})
	gc := r.payCode(t)
	danID, danPhone := customer(t)
	run := r.drop(t, func(in *app.GroupRunIn) { in.Pay, in.WaitMinutes = "first", 10 })
	sendPerk(t, r.store, r.owner, app.GroupPerkIn{Kind: "run", GroupIDs: []int64{gid}, RunID: run.ID})
	o := r.place(t, run, danPhone, runLine(r.rice, 1))
	tok := r.token
	_, err := a.ClaimRunPay(ctx, tok, danID, app.RunPayIn{ChannelID: gc, ProofID: proof(t, tok, danID), Ref: "GC-1"})
	noErr(t, err)
	_, err = a.DecideRunPay(ctx, r.branchID, run.ID, o.ID, payWord(t, o.ID, true), r.owner)
	noErr(t, err)
	checked(t, "paid by transfer", o.ID)
	_, err = a.CloseGroupRunNow(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	o = readyPack(t, mustOrder(t, o.ID), r.staff)
	o, err = a.AssignRider(ctx, o.ID, r.rider1, r.staff)
	noErr(t, err)
	_, err = checkedPickup(a, ctx, o.Delivery.ID, r.rider1)
	noErr(t, err)
	task := o.Delivery.ID

	// not there yet; there, the wait first; then the photo
	_, err = a.RunLeave(ctx, task, r.rider1)
	wantCode(t, err, "INVALID_STATE")
	_, err = a.RiderArrive(ctx, task, r.rider1)
	noErr(t, err)
	_, err = a.RunLeave(ctx, task, r.rider1)
	wantCode(t, err, "RUN_WAIT")
	_, err = a.DB.Exec(ctx, `UPDATE delivery_tasks SET arrived_at = now() - interval '11 minutes' WHERE id=$1`, task)
	noErr(t, err)
	_, err = a.RunLeave(ctx, task, r.rider2)
	wantCode(t, err, "NOT_ASSIGNED")
	_, err = a.RunLeave(ctx, task, r.rider1)
	wantCode(t, err, "RUN_PHOTO")
	_, err = a.SaveProof(ctx, task, r.rider1, app.Upload{Data: smallJPEG(t)})
	noErr(t, err)
	got, err := a.RunLeave(ctx, task, r.rider1)
	noErr(t, err)
	if got.FulfillmentStatus != "delivered" || got.PaymentStatus != "paid" {
		t.Fatalf("left at the shelf: %s, %s", got.FulfillmentStatus, got.PaymentStatus)
	}
	checked(t, "left at the shelf", o.ID)
	if title, args := toldOf(t, danID, "run_left"); title != "拼单的袋子已放在 一楼大堂前台左边，取餐号 01，记得去拿" || args["shelf"] != "一楼大堂前台左边" {
		t.Fatalf("Dan told %q %v", title, args)
	}
	// again: nothing more
	_, err = a.RunLeave(ctx, task, r.rider1)
	noErr(t, err)

	// a run with no shelf: every bag nobody came for comes back
	bare := r.drop(t, func(in *app.GroupRunIn) { in.Pay, in.PlaceShelf, in.ServeAt = "first", "", r.serve.Add(time.Hour) })
	eveID, evePhone := customer(t)
	oe := r.place(t, bare, evePhone, runLine(r.tea, 1))
	_, err = a.ClaimRunPay(ctx, r.token, eveID, app.RunPayIn{ChannelID: gc, ProofID: proof(t, r.token, eveID)})
	noErr(t, err)
	_, err = a.DecideRunPay(ctx, r.branchID, bare.ID, oe.ID, payWord(t, oe.ID, true), r.owner)
	noErr(t, err)
	_, err = a.CloseGroupRunNow(ctx, r.branchID, bare.ID, r.owner)
	noErr(t, err)
	oe = readyPack(t, mustOrder(t, oe.ID), r.staff)
	oe, err = a.AssignRider(ctx, oe.ID, r.rider1, r.staff)
	noErr(t, err)
	_, err = checkedPickup(a, ctx, oe.Delivery.ID, r.rider1)
	noErr(t, err)
	_, err = a.RiderArrive(ctx, oe.Delivery.ID, r.rider1)
	noErr(t, err)
	_, err = a.RunLeave(ctx, oe.Delivery.ID, r.rider1)
	wantCode(t, err, "RUN_NO_SHELF")
	checked(t, "no shelf", oe.ID)

	// too few, and called off: the groups read so
	five := 5
	few := r.drop(t, func(in *app.GroupRunIn) { in.NeedOrders, in.ServeAt = &five, r.serve.Add(2*time.Hour) })
	sendPerk(t, r.store, r.owner, app.GroupPerkIn{Kind: "run", GroupIDs: []int64{gid}, RunID: few.ID})
	_, fPhone := customer(t)
	of := r.place(t, few, fPhone, runLine(r.rice, 1))
	_, err = a.CloseGroupRunNow(ctx, r.branchID, few.ID, r.owner)
	noErr(t, err)
	checked(t, "too few", of.ID)
	off := r.drop(t, func(in *app.GroupRunIn) { in.ServeAt = r.serve.Add(3 * time.Hour) })
	sendPerk(t, r.store, r.owner, app.GroupPerkIn{Kind: "run", GroupIDs: []int64{gid}, RunID: off.ID})
	_, err = a.CancelGroupRun(ctx, r.branchID, off.ID, r.owner, "下雨")
	noErr(t, err)
	l := r.runLines(t, gid)
	var types []string
	for _, x := range l {
		types = append(types, x.Type)
	}
	if toJSON(t, types) != `["run_closed","run_arrived","run_failed","run_cancelled"]` {
		t.Fatalf("the group's lines: %s", toJSON(t, l))
	}
}

func hasSys(ms []app.GroupMsg, kind string) bool {
	for _, m := range ms {
		if m.Kind == "sys" && m.Sys != nil && m.Sys.Type == kind {
			return true
		}
	}
	return false
}

func mustOrder(t *testing.T, id int64) *app.Order {
	t.Helper()
	o, err := testApp.GetOrder(context.Background(), id)
	noErr(t, err)
	return o
}
