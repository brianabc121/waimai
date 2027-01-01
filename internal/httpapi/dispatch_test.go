package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// packed makes every item of the order and packs it, as the kitchen would,
// and returns the order as the desk reads it.
func packed(t *testing.T, id int64) map[string]any {
	t.Helper()
	ctx := context.Background()
	o, err := a.GetOrder(ctx, id)
	noErr(t, err)
	for _, it := range o.Items {
		if it.PrepStatus != "ready" {
			o, err = a.SetItemStatus(ctx, id, it.ID, "ready", app.Actor{Type: "system"})
			noErr(t, err)
		}
	}
	o, err = a.Pack(ctx, id, 1, o.ManifestVersion, app.Actor{Type: "system"})
	noErr(t, err)
	raw, _ := json.Marshal(o)
	var out map[string]any
	noErr(t, json.Unmarshal(raw, &out))
	return out
}

// The dispatch desk over HTTP (docs/DISPATCH_DESIGN.md §5, §14): who reads
// the board and who acts on it, giving packed orders to a rider in one tap,
// taking them back and the most a trip holds.
func TestDispatchOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner, desk, kitchen := login(t, f.owner), login(t, f.cashier), login(t, f.kitchen)
	board := fmt.Sprintf("/merchant/branches/%d/dispatch", f.branchID)

	cust := verifiedCustomer(t)
	id1, _ := f.order(t, cust)
	id2, _ := f.order(t, cust)
	for _, id := range []int64{id1, id2} {
		desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/accept", id), map[string]any{})
	}

	// the board: order takers have it by default, the kitchen not
	kitchen.want(403, "FORBIDDEN", "GET", board, nil)
	b := desk.want(200, "", "GET", board, nil)
	if len(b["orders"].([]any)) != 2 || b["trip_max"].(float64) != 3 || len(b["promise"].(map[string]any)) != 2 {
		t.Fatalf("board %v", b)
	}
	riders := b["riders"].([]any)
	if len(riders) == 0 || riders[0].(map[string]any)["state"] == nil {
		t.Fatalf("riders %v", riders)
	}

	// not before they are packed
	pick := func(ids ...int64) []map[string]any {
		out := []map[string]any{}
		for _, id := range ids {
			out = append(out, map[string]any{"id": id, "was": 0})
		}
		return out
	}
	desk.want(409, "ITEMS_NOT_READY", "POST", board+"/assign", map[string]any{"rider_id": f.riderID, "orders": pick(id1, id2)},
		"Idempotency-Key", uniq("k"))
	packed(t, id1)
	packed(t, id2)
	kitchen.want(403, "FORBIDDEN", "POST", board+"/assign", map[string]any{"rider_id": f.riderID, "orders": pick(id1, id2)},
		"Idempotency-Key", uniq("k"))
	key := uniq("k")
	out := desk.want(200, "", "POST", board+"/assign", map[string]any{"rider_id": f.riderID, "orders": pick(id1, id2)},
		"Idempotency-Key", key)
	for _, x := range out["orders"].([]any) {
		if d := x.(map[string]any)["delivery"].(map[string]any); d["rider_id"].(float64) != float64(f.riderID) {
			t.Fatalf("assigned %v", d)
		}
	}
	desk.want(200, "", "POST", board+"/assign", map[string]any{"rider_id": f.riderID, "orders": pick(id1, id2)},
		"Idempotency-Key", key)
	// the screen was out of date: somebody gave it away meanwhile
	e := desk.want(409, "TAKEN", "POST", board+"/assign", map[string]any{"rider_id": f.riderID, "orders": pick(id1)},
		"Idempotency-Key", uniq("k"))
	if d := e["error"].(map[string]any)["details"].(map[string]any); d["order_id"].(float64) != float64(id1) {
		t.Fatalf("taken %v", d)
	}

	// taking back
	o := desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/unassign", id1), map[string]any{})
	if o["delivery"] != nil {
		t.Fatalf("unassigned %v", o["delivery"])
	}
	desk.want(409, "NO_RIDER", "POST", fmt.Sprintf("/merchant/orders/%d/unassign", id1), map[string]any{})
	// handed over for the rider: the desk types the digits on the bag's ticket (docs/HANDOFF_CHECK_DESIGN.md §6.1)
	e = desk.want(422, "CHECK_REQUIRED", "POST", fmt.Sprintf("/merchant/orders/%d/handoff", id2), map[string]any{})
	if l := e["error"].(map[string]any)["details"].(map[string]any)["orders"].([]any); len(l) != 1 || l[0].(map[string]any)["order_id"].(float64) != float64(id2) {
		t.Fatalf("the order to check %v", e)
	}
	tail2 := ticketTail(a, context.Background(), id2)
	// the sheet's row first: the digits looked at, nothing handed over
	row := fmt.Sprintf("/merchant/orders/%d/check", id2)
	desk.want(422, "CHECK_DIGITS", "POST", row, map[string]any{"check_digits": "1"})
	desk.want(200, "", "POST", row, map[string]any{"check_digits": tail2})
	if o := desk.want(200, "", "GET", fmt.Sprintf("/merchant/orders/%d", id2), nil); o["fulfillment_status"] != "awaiting_handoff" {
		t.Fatalf("a row hands nothing over: %v", o["fulfillment_status"])
	}
	desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/handoff", id2), map[string]any{"check_digits": tail2})
	b = desk.want(200, "", "GET", board, nil)
	if !slices.Contains(b["at_store"].([]any), any(float64(id2))) {
		t.Fatalf("at the store %v", b["at_store"])
	}
	o = desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/undo-handoff", id2), map[string]any{})
	if o["fulfillment_status"] != "awaiting_handoff" {
		t.Fatalf("undone %v", o["fulfillment_status"])
	}
	// taken back: checked again
	desk.want(422, "CHECK_REQUIRED", "POST", fmt.Sprintf("/merchant/orders/%d/handoff", id2), map[string]any{})
	desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/handoff", id2), map[string]any{"check_digits": tail2})
	desk.want(422, "VALIDATION", "POST", fmt.Sprintf("/merchant/orders/%d/staff-fail", id2), map[string]any{"reason": "phone died"})
	desk.want(422, "VALIDATION", "POST", fmt.Sprintf("/merchant/orders/%d/staff-fail", id2), map[string]any{"code": "other", "reason": ""})
	o = desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/staff-fail", id2), map[string]any{"code": "other", "reason": "phone died"})
	if o["fulfillment_status"] != "delivery_failed" || o["delivery"].(map[string]any)["fail_code"] != "other" {
		t.Fatalf("failed %v %v", o["fulfillment_status"], o["delivery"])
	}
	kitchen.want(403, "FORBIDDEN", "POST", fmt.Sprintf("/merchant/orders/%d/unassign", id2), map[string]any{})

	// the most a trip holds is a store setting
	desk.want(403, "FORBIDDEN", "PUT", board+"/settings", map[string]any{"trip_max": 4})
	owner.want(422, "VALIDATION", "PUT", board+"/settings", map[string]any{"trip_max": 0})
	owner.want(200, "", "PUT", board+"/settings", map[string]any{"trip_max": 4})
	if b = desk.want(200, "", "GET", board, nil); b["trip_max"].(float64) != 4 {
		t.Fatalf("trip max %v", b["trip_max"])
	}
	// the wait at the door and the reminder of a failed delivery (docs/DELIVERY_FAIL_DESIGN.md §6)
	desk.want(403, "FORBIDDEN", "PUT", board+"/settings", map[string]any{"fail_wait": 5})
	owner.want(422, "VALIDATION", "PUT", board+"/settings", map[string]any{"fail_wait": 31})
	owner.want(200, "", "PUT", board+"/settings", map[string]any{"fail_wait": 5, "fail_remind": 20})
	if b = desk.want(200, "", "GET", board, nil); b["fail_wait"].(float64) != 5 || b["fail_remind"].(float64) != 20 {
		t.Fatalf("fail minutes %v %v", b["fail_wait"], b["fail_remind"])
	}

	// the riders' queue moved by hand (§22): those who handle orders, with a
	// reason, from what the queue is now
	_, err := a.SetDuty(context.Background(), f.riderID, true, "")
	noErr(t, err)
	queue := board + "/rider-queue"
	one := []int64{f.riderID}
	kitchen.want(403, "FORBIDDEN", "PUT", queue, map[string]any{"before": one, "order": one, "reason": "吃饭"})
	desk.want(422, "VALIDATION", "PUT", queue, map[string]any{"before": one, "order": one, "reason": " "})
	desk.want(409, "RIDER_QUEUE_CHANGED", "PUT", queue, map[string]any{"before": []int64{}, "order": one, "reason": "吃饭"})
	desk.want(204, "", "PUT", queue, map[string]any{"before": one, "order": one, "reason": "吃饭"})

	// the owner can take the page away from order takers
	tb := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/role-perms", f.branchID), nil)
	if !slices.Contains(tb["cashier"].([]any), any(app.PermDeliveryDispatch)) ||
		!slices.Contains(tb["manager"].([]any), any(app.PermDeliveryDispatch)) {
		t.Fatalf("order takers and managers have it by default: %v", tb)
	}
	cashier := []string{}
	for _, p := range tb["cashier"].([]any) {
		if p != app.PermDeliveryDispatch {
			cashier = append(cashier, p.(string))
		}
	}
	owner.want(200, "", "PUT", fmt.Sprintf("/merchant/branches/%d/role-perms", f.branchID), map[string]any{"cashier": cashier,
		"manager": tb["manager"]})
	desk.want(403, "FORBIDDEN", "GET", board, nil)
}

// A rider back at the store over HTTP (docs/DISPATCH_DESIGN.md §8, Q11;
// PRICING_CHECK.md PS1–PS3): the order desk confirms what they carried,
// only someone who keeps the cash takes it in, and with one tap only when
// what was counted is what the rider holds.
func TestRiderBackOverHTTP(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner, desk, kitchen := login(t, f.owner), login(t, f.cashier), login(t, f.kitchen)
	board := fmt.Sprintf("/merchant/branches/%d/dispatch", f.branchID)
	back := fmt.Sprintf("/merchant/branches/%d/riders/%d/back", f.branchID, f.riderID)
	handIn := fmt.Sprintf("/merchant/branches/%d/riders/%d/hand-in", f.branchID, f.riderID)

	id, _ := f.order(t, verifiedCustomer(t))
	desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/accept", id), map[string]any{})
	packed(t, id)
	desk.want(200, "", "POST", board+"/assign", map[string]any{"rider_id": f.riderID,
		"orders": []map[string]any{{"id": id, "was": 0}}}, "Idempotency-Key", uniq("k"))
	o, err := a.GetOrder(ctx, id)
	noErr(t, err)
	_, err = checkedPickup(a, ctx, o.Delivery.ID, f.riderID)
	noErr(t, err)
	due := float64(o.Due)
	b := desk.want(200, "", "GET", board, nil)
	if b["due_right"].(float64) != due || b["due_mid"].(float64) != 0 {
		t.Fatalf("on the road %v, waiting %v; the order's %v", b["due_right"], b["due_mid"], due)
	}

	in := map[string]any{"orders": []map[string]any{{"order_id": id, "outcome": "delivered", "due": due, "collected": due}}}
	kitchen.want(403, "FORBIDDEN", "POST", back, in, "Idempotency-Key", uniq("k"))
	e := desk.want(409, "AMOUNT_CHANGED", "POST", back, map[string]any{"orders": []map[string]any{
		{"order_id": id, "outcome": "delivered", "due": due + 100, "collected": due}}}, "Idempotency-Key", uniq("k"))
	if d := e["error"].(map[string]any)["details"].(map[string]any); d["order_id"].(float64) != float64(id) {
		t.Fatalf("named %v", d)
	}
	out := desk.want(200, "", "POST", back, in, "Idempotency-Key", uniq("k"))
	if out["owed"].(float64) != due || out["pending"].(float64) != 1 {
		t.Fatalf("back %v", out)
	}
	var held float64
	for _, r := range desk.want(200, "", "GET", board, nil)["riders"].([]any) {
		if r := r.(map[string]any); r["id"].(float64) == float64(f.riderID) {
			held = r["cash_held"].(float64)
		}
	}
	if held != due {
		t.Fatalf("the rider holds %v, the order's %v", held, due)
	}

	// the cash is the cash page's: order takers do not take it in
	desk.want(403, "FORBIDDEN", "POST", handIn, map[string]any{"returned": due}, "Idempotency-Key", uniq("k"))
	owner.want(422, "VALIDATION", "POST", handIn, map[string]any{}, "Idempotency-Key", uniq("k"))
	e = owner.want(409, "HAND_IN_DIFF", "POST", handIn, map[string]any{"returned": due - 50}, "Idempotency-Key", uniq("k"))
	if d := e["error"].(map[string]any)["details"].(map[string]any); d["diff"].(float64) != 50 {
		t.Fatalf("diff %v", d)
	}
	h := owner.want(200, "", "POST", handIn, map[string]any{"returned": due}, "Idempotency-Key", uniq("k"))
	if h["count"].(float64) != 1 || h["owed"].(float64) != due {
		t.Fatalf("hand-in %v", h)
	}
	owner.want(409, "NOTHING_HELD", "POST", handIn, map[string]any{"returned": 0}, "Idempotency-Key", uniq("k"))
}

// The change given with an order over HTTP (docs/RIDER_FINISH_DESIGN.md
// §4.1, §7; PRICING_CHECK.md PS8, PS9): the board says each order's change;
// the desk types it with what it showed was due, at most what the customer
// said they pay with; the rider's phone and the desk see it; the change of
// what the rider still carries is not handed in; taken back, it comes back
// by itself; the cash page lists it by order; nobody gives change without
// an order any more.
func TestRiderFloatOverHTTP(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner, desk := login(t, f.owner), login(t, f.cashier)
	board := fmt.Sprintf("/merchant/branches/%d/dispatch", f.branchID)
	give := fmt.Sprintf("/merchant/branches/%d/riders/%d/float", f.branchID, f.riderID)
	handIn := fmt.Sprintf("/merchant/branches/%d/riders/%d/hand-in", f.branchID, f.riderID)

	// the customer says they pay with 10,000.00
	cust := verifiedCustomer(t)
	q := cust.want(200, "", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "delivery",
		"zone_id": f.zoneID, "items": []map[string]any{{"item_id": f.itemID, "qty": 1}}})
	tender := int64(1000000)
	id := placedID(t, cust.want(200, "", "POST", "/stores/"+f.slug+"/orders", map[string]any{"quote_id": q["id"],
		"customer_name": "Ann", "address_line": "1 Main", "cash_tender": tender}, "Idempotency-Key", uniq("key")))
	desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/accept", id), map[string]any{})
	packed(t, id)
	o, err := a.GetOrder(ctx, id)
	noErr(t, err)
	due := o.Totals.Total
	key := fmt.Sprint(id)
	c := desk.want(200, "", "GET", board, nil)["change"].(map[string]any)[key].(map[string]any)
	if int64(c["change"].(float64)) != tender-due || c["given"] != false || int64(c["max"].(float64)) != tender ||
		int64(c["back"].(float64)) != tender {
		t.Fatalf("the board's change %v; %d said, %d due", c, tender, due)
	}

	// typed: what the desk showed was due, at most what the customer said
	pick := func(change, at int64) map[string]any {
		return map[string]any{"rider_id": f.riderID, "orders": []map[string]any{{"id": id, "was": 0, "change": change, "due": at}}}
	}
	desk.want(422, "CHANGE_OVER", "POST", board+"/assign", pick(tender+1, due), "Idempotency-Key", uniq("k"))
	desk.want(409, "AMOUNT_CHANGED", "POST", board+"/assign", pick(5000, due-1), "Idempotency-Key", uniq("k"))
	desk.want(422, "VALIDATION", "POST", board+"/assign", pick(-1, due), "Idempotency-Key", uniq("k"))
	desk.want(200, "", "POST", board+"/assign", pick(5000, due), "Idempotency-Key", uniq("k"))
	b := desk.want(200, "", "GET", board, nil)
	if c := b["change"].(map[string]any)[key].(map[string]any); c["change"].(float64) != 5000 || c["given"] != true ||
		int64(c["back"].(float64)) != due+5000 {
		t.Fatalf("given: %v", c)
	}
	var r map[string]any
	for _, x := range b["riders"].([]any) {
		if x := x.(map[string]any); x["id"].(float64) == float64(f.riderID) {
			r = x
		}
	}
	if r["cash_held"].(float64) != 5000 || r["float"].(float64) != 5000 || r["float_back"].(float64) != 0 || r["cash_taken"].(float64) != 0 {
		t.Fatalf("on the desk %v", r)
	}
	if _, ok := r["trip_change"]; ok {
		t.Fatalf("no trip change any more: %v", r)
	}
	// the rider's phone: the task says the change, 我的零钱 · 手里现金 (LQ10)
	rider := login(t, f.rider)
	mine := rider.want(200, "", "GET", "/rider/tasks", nil)
	if m := mine["cash"].([]any)[0].(map[string]any); m["float"].(float64) != 5000 || m["held"].(float64) != 5000 {
		t.Fatalf("the rider's cash %v", m)
	}
	found := false
	for _, x := range mine["tasks"].([]any) {
		if x := x.(map[string]any); x["id"].(float64) == float64(id) {
			found = x["delivery"].(map[string]any)["change"].(float64) == 5000
		}
	}
	if !found {
		t.Fatalf("the rider's task says no change: %v", mine["tasks"])
	}
	// what he carries he gives change with: nothing to hand in
	owner.want(409, "NOTHING_HELD", "POST", handIn, map[string]any{"returned": 5000}, "Idempotency-Key", uniq("k"))
	desk.want(403, "FORBIDDEN", "POST", give+"/return", map[string]any{"returned": 5000}, "Idempotency-Key", uniq("k"))
	owner.want(409, "NOTHING_HELD", "POST", give+"/return", map[string]any{"returned": 5000}, "Idempotency-Key", uniq("k"))
	page := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/cash-collections", f.branchID), nil)
	fl := page["floats"].([]any)
	if len(fl) != 1 || fl[0].(map[string]any)["order_id"].(float64) != float64(id) || fl[0].(map[string]any)["carried"] != true ||
		fl[0].(map[string]any)["public_no"] == "" {
		t.Fatalf("the cash page's change %v", fl)
	}
	if _, ok := page["riders"]; ok {
		t.Fatalf("the cash page gives no change any more: %v", page)
	}
	// nobody gives change without an order
	owner.want(404, "NOT_FOUND", "POST", give, map[string]any{"amount": 50000}, "Idempotency-Key", uniq("k"))

	// taken back before he left: the change back in the drawer by itself
	desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/unassign", id), map[string]any{})
	page = owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/cash-collections", f.branchID), nil)
	if x := page["floats"].([]any)[0].(map[string]any); x["status"] != "returned" || x["returned"].(float64) != 5000 || x["carried"] != false {
		t.Fatalf("taken back: %v", x)
	}
	if mine := rider.want(200, "", "GET", "/rider/tasks", nil)["cash"].([]any); len(mine) != 0 {
		t.Fatalf("taken back, the rider holds nothing: %v", mine)
	}
}

// An outside courier and how busy the store is over HTTP
// (docs/DISPATCH_DESIGN.md §20, §26, PS5–PS7): the order desk hands over
// any packed delivery, cash on delivery too (the courier takes it for the
// store); the busy level is the desk's, its minutes the owner's; a key never
// writes a courier down.
func TestCourierOverHTTP(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner, desk, kitchen := login(t, f.owner), login(t, f.cashier), login(t, f.kitchen)
	board := fmt.Sprintf("/merchant/branches/%d/dispatch", f.branchID)
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH' WHERE id=$1`, f.branchID); err != nil {
		t.Fatal(err)
	}
	opts, err := a.PayOptions(ctx, f.branchID)
	noErr(t, err)
	var gcash int64
	for _, c := range opts.Channels {
		if c.Name == "GCash" {
			gcash = c.ID
		}
	}
	var ownerID int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, f.owner).Scan(&ownerID))
	out, err := a.PlaceStaffOrder(ctx, f.branchID, app.Actor{Type: "staff", ID: ownerID}, uniq("k"), app.StaffOrderInput{
		Member: app.MemberInput{Phone: "+639181120302", Source: "wechat", AddressLine: "1 Ayala Ave"}, ServiceType: "delivery",
		ZoneID: &f.zoneID, Accept: true, Items: []app.StaffLine{{ItemID: f.itemID, Qty: 1}},
		Pay: &app.PayInput{Type: "online", ChannelID: gcash}})
	noErr(t, err)
	paid := out.Order.ID
	packed(t, paid)
	unpaid, token := f.order(t, verifiedCustomer(t))
	desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/accept", unpaid), map[string]any{})
	packed(t, unpaid)

	in := map[string]any{"service": "Lalamove", "rider": "Rico 0917 555 0101", "track_url": "https://share.lalamove.com/1", "fee": 9500}
	url := func(id int64, s string) string { return fmt.Sprintf("/merchant/orders/%d/courier%s", id, s) }
	kitchen.want(403, "FORBIDDEN", "POST", url(paid, ""), in)
	// no ticket's digits for a courier, though the store checks them for its
	// riders (brian 2026-12-31, docs/HANDOFF_CHECK_DESIGN.md §16)
	desk.want(422, "VALIDATION", "POST", url(paid, ""), map[string]any{"service": " "})
	desk.want(422, "VALIDATION", "POST", url(paid, ""), map[string]any{"service": "Lalamove", "fee_by": "nobody"})
	// written down first: the order stays at the counter, the courier on it
	// for the packer (docs/COURIER_PICKUP_DESIGN.md §3, §10)
	o := desk.want(200, "", "POST", url(paid, ""), in)
	cr, _ := o["courier"].(map[string]any)
	if o["fulfillment_status"] != "awaiting_handoff" || cr == nil || cr["status"] != "booked" || cr["fee_by"] != "store_cash" ||
		cr["booked_by"] == "" || cr["handed_at"] != nil {
		t.Fatalf("booked %v %v", o["fulfillment_status"], cr)
	}
	job := cr["id"]
	// the platform changed the driver: written down again; the packer pays nothing
	desk.want(422, "VALIDATION", "PATCH", url(paid, ""), map[string]any{"job_id": job, "service": ""})
	o = desk.want(200, "", "PATCH", url(paid, ""), map[string]any{"job_id": job, "service": "Lalamove",
		"rider": "Rico 0917 555 0101 · NBC 1234", "track_url": "https://share.lalamove.com/1", "fee": 9500, "fee_by": "customer"})
	if cr, _ = o["courier"].(map[string]any); cr["rider"] != "Rico 0917 555 0101 · NBC 1234" || cr["fee_by"] != "customer" ||
		o["fulfillment_status"] != "awaiting_handoff" {
		t.Fatalf("edited %v %v", o["fulfillment_status"], cr)
	}
	// it came: handed the bag, on the road; the same tap again does nothing more
	kitchen.want(403, "FORBIDDEN", "POST", url(paid, "/hand"), map[string]any{"job_id": job})
	o = desk.want(200, "", "POST", url(paid, "/hand"), map[string]any{"job_id": job})
	if cr, _ = o["courier"].(map[string]any); o["fulfillment_status"] != "out_for_delivery" || cr["status"] != "active" || cr["handed_at"] == nil {
		t.Fatalf("handed %v %v", o["fulfillment_status"], cr)
	}
	desk.want(200, "", "POST", url(paid, "/hand"), map[string]any{"job_id": job})
	b := desk.want(200, "", "GET", board, nil)
	j, _ := b["couriers"].(map[string]any)[fmt.Sprint(paid)].(map[string]any)
	if j == nil || j["fee"].(float64) != 9500 || j["service"] != "Lalamove" || j["rider"] != "Rico 0917 555 0101 · NBC 1234" {
		t.Fatalf("the board's couriers %v", b["couriers"])
	}
	if names, _ := b["courier_names"].([]any); len(names) != 1 || names[0] != "Lalamove" {
		t.Fatalf("the names typed before %v", b["courier_names"])
	}
	o = desk.want(200, "", "POST", url(paid, "/done"), nil)
	if o["fulfillment_status"] != "delivered" || o["payment_status"] != "paid" {
		t.Fatalf("done %v %v", o["fulfillment_status"], o["payment_status"])
	}
	// a courier gone: the order was delivered; another tap of cancel says so
	desk.want(409, "NO_COURIER", "POST", url(paid, "/cancel"), map[string]any{"fee": 0})

	// cash on delivery goes with a courier too, who hands the store the money
	// as it leaves (PS5, PS6, brian 2026-12-21); the desk sends what it showed
	uo, err := a.GetOrder(ctx, unpaid)
	if err != nil || uo.Due <= 0 || uo.PaymentStatus != "unpaid" {
		t.Fatalf("cash on delivery: %v due %d %s", err, uo.Due, uo.PaymentStatus)
	}
	due := uo.Due
	if uo.CashDue != nil {
		due = *uo.CashDue
	}
	// written down only: nothing paid, nothing on the customer's page
	o = desk.want(200, "", "POST", url(unpaid, ""), in)
	if o["payment_status"] != "unpaid" || o["fulfillment_status"] != "awaiting_handoff" {
		t.Fatalf("cash on delivery booked %v %v", o["payment_status"], o["fulfillment_status"])
	}
	if page := newClient(t).want(200, "", "GET", "/customer/orders/"+token, nil); page["courier"] != nil {
		t.Fatalf("the customer sees the courier %v", page["courier"])
	}
	job = o["courier"].(map[string]any)["id"]
	desk.want(409, "AMOUNT_CHANGED", "POST", url(unpaid, "/hand"), map[string]any{"job_id": job, "due": due - 100})
	o = desk.want(200, "", "POST", url(unpaid, "/hand"), map[string]any{"job_id": job, "due": due})
	if o["fulfillment_status"] != "out_for_delivery" || o["payment_status"] != "paid" || o["pay_type"] != "cash" {
		t.Fatalf("cash on delivery handed %v %v %v", o["fulfillment_status"], o["payment_status"], o["pay_type"])
	}
	// at the counter already: written down and handed at once (Q5)
	withDue := func(d int64) map[string]any {
		m := map[string]any{"due": d, "hand": true}
		for k, v := range in {
			m[k] = v
		}
		return m
	}
	b = desk.want(200, "", "GET", board, nil)
	if j, _ := b["couriers"].(map[string]any)[fmt.Sprint(unpaid)].(map[string]any); j == nil || j["paid_in"] != true ||
		j["cash"].(float64) != float64(due) {
		t.Fatalf("the courier paid in: %v", b["couriers"])
	}
	// it comes back undelivered (docs/DELIVERY_FAIL_DESIGN.md §4.5, SB1):
	// the money back to the courier, a failed delivery; the customer sees
	// why, not which courier; it goes with a courier again straight away (SB2)
	kitchen.want(403, "FORBIDDEN", "POST", url(unpaid, "/fail"), map[string]any{"code": "refused"})
	desk.want(422, "VALIDATION", "POST", url(unpaid, "/fail"), map[string]any{"code": "vehicle"})
	desk.want(422, "VALIDATION", "POST", url(unpaid, "/fail"), map[string]any{"code": "other", "reason": " "})
	o = desk.want(200, "", "POST", url(unpaid, "/fail"), map[string]any{"code": "refused", "reason": "不要了", "fee": 0})
	cf, _ := o["courier_fail"].(map[string]any)
	if o["fulfillment_status"] != "delivery_failed" || o["payment_status"] != "unpaid" || o["pay_type"] != "" || cf == nil ||
		cf["code"] != "refused" || cf["service"] != "Lalamove" || cf["reason"] != "不要了" || cf["remind_at"] == nil {
		t.Fatalf("back with the courier %v %v %q %v", o["fulfillment_status"], o["payment_status"], o["pay_type"], cf)
	}
	page := newClient(t).want(200, "", "GET", "/customer/orders/"+token, nil)
	if pcf, _ := page["courier_fail"].(map[string]any); pcf == nil || pcf["code"] != "refused" || pcf["service"] != nil ||
		pcf["reason"] != nil || pcf["remind_at"] != nil || pcf["fee"] != nil {
		t.Fatalf("the customer sees %v; why only", page["courier_fail"])
	}
	desk.want(200, "", "POST", url(unpaid, "/fail"), map[string]any{"code": "refused"})
	o = desk.want(200, "", "POST", url(unpaid, ""), withDue(due))
	if o["fulfillment_status"] != "out_for_delivery" || o["payment_status"] != "paid" || o["courier_fail"] != nil {
		t.Fatalf("with a courier again %v %v %v", o["fulfillment_status"], o["payment_status"], o["courier_fail"])
	}
	o = desk.want(200, "", "POST", url(unpaid, "/done"), nil)
	if o["fulfillment_status"] != "delivered" || o["payment_status"] != "paid" {
		t.Fatalf("cash on delivery done %v %v", o["fulfillment_status"], o["payment_status"])
	}

	// how busy: the desk says so, the owner sets the minutes
	busy := fmt.Sprintf("/merchant/branches/%d/dispatch/busy", f.branchID)
	kitchen.want(403, "FORBIDDEN", "PUT", busy, map[string]any{"level": 2})
	desk.want(422, "VALIDATION", "PUT", busy, map[string]any{})
	if r := desk.want(200, "", "PUT", busy, map[string]any{"level": 2}); r["level"].(float64) != 2 {
		t.Fatalf("busy %v", r)
	}
	settings := board + "/settings"
	desk.want(403, "FORBIDDEN", "PUT", settings, map[string]any{"busy_minutes": []int{-10, 0, 20, 40}})
	owner.want(422, "VALIDATION", "PUT", settings, map[string]any{})
	owner.want(422, "VALIDATION", "PUT", settings, map[string]any{"busy_minutes": []int{0, 10}})
	owner.want(200, "", "PUT", settings, map[string]any{"busy_minutes": []int{-10, 0, 20, 40}})
	owner.want(200, "", "PUT", settings, map[string]any{"trip_max": 4})
	b = desk.want(200, "", "GET", board, nil)
	bz := b["busy"].(map[string]any)
	if bz["level"].(float64) != 2 || bz["minutes"].([]any)[2].(float64) != 20 || b["trip_max"].(float64) != 4 {
		t.Fatalf("board busy %v trip %v", bz, b["trip_max"])
	}
}

// The review of e9affd2..4985cb9, first batch, over HTTP: the same batch
// sent again with its key answers with its orders (C-1); the desk's
// settings with one refused write none of them (C-2).
func TestReview4985DispatchOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner, desk := login(t, f.owner), login(t, f.cashier)
	board := fmt.Sprintf("/merchant/branches/%d/dispatch", f.branchID)
	cust := verifiedCustomer(t)
	id1, _ := f.order(t, cust)
	id2, _ := f.order(t, cust)
	for _, id := range []int64{id1, id2} {
		desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/accept", id), map[string]any{})
		packed(t, id)
	}
	body := map[string]any{"rider_id": f.riderID, "orders": []map[string]any{{"id": id1, "was": 0}, {"id": id2, "was": 0}}}
	key := uniq("k")
	for _, step := range []string{"first", "again"} {
		out := desk.want(200, "", "POST", board+"/assign", body, "Idempotency-Key", key)
		if n := len(out["orders"].([]any)); n != 2 {
			t.Fatalf("%s: %d orders answered, 2 given", step, n)
		}
	}

	b := owner.want(200, "", "GET", board, nil)
	check := b["handoff_check"] == true
	owner.want(422, "VALIDATION", "PUT", board+"/settings", map[string]any{"handoff_check": !check, "trip_max": 50})
	owner.want(422, "VALIDATION", "PUT", board+"/settings", map[string]any{"trip_max": 4, "busy_minutes": []int{30, 0, 10, 20}})
	b = owner.want(200, "", "GET", board, nil)
	if b["trip_max"].(float64) != 3 || (b["handoff_check"] == true) != check {
		t.Fatalf("refused, yet written: trip %v, check %v", b["trip_max"], b["handoff_check"])
	}
	out := owner.want(200, "", "PUT", board+"/settings", map[string]any{"handoff_check": !check, "trip_max": 4,
		"busy_minutes": []int{-10, 0, 20, 40}})
	if out["handoff_check"] != !check {
		t.Fatalf("written: %v", out)
	}
	b = owner.want(200, "", "GET", board, nil)
	if mins := b["busy"].(map[string]any)["minutes"].([]any); b["trip_max"].(float64) != 4 || mins[3].(float64) != 40 ||
		(b["handoff_check"] == true) == check {
		t.Fatalf("written: trip %v, busy %v, check %v", b["trip_max"], mins, b["handoff_check"])
	}
}

// A rider back at the store done in one sheet over HTTP
// (docs/RIDER_FINISH_DESIGN.md §4.3, §7, Q5, Q7; PRICING_CHECK.md PS10,
// PS11): the board says what each rider on the road brings back; the order
// desk confirms the orders but may not count the cash in; who keeps the
// cash finishes it with one tap, or learns by how much it is out while the
// orders stay confirmed.
func TestRiderFinishOverHTTP(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner, desk, kitchen := login(t, f.owner), login(t, f.cashier), login(t, f.kitchen)
	board := fmt.Sprintf("/merchant/branches/%d/dispatch", f.branchID)
	finish := fmt.Sprintf("/merchant/branches/%d/riders/%d/finish", f.branchID, f.riderID)
	out := func() (int64, float64) {
		t.Helper()
		id, _ := f.order(t, verifiedCustomer(t))
		desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/accept", id), map[string]any{})
		packed(t, id)
		desk.want(200, "", "POST", board+"/assign", map[string]any{"rider_id": f.riderID,
			"orders": []map[string]any{{"id": id, "was": 0}}}, "Idempotency-Key", uniq("k"))
		o, err := a.GetOrder(ctx, id)
		noErr(t, err)
		_, err = checkedPickup(a, ctx, o.Delivery.ID, f.riderID)
		noErr(t, err)
		return id, float64(o.Due)
	}
	id, due := out()
	fin := desk.want(200, "", "GET", board, nil)["finish"].(map[string]any)[fmt.Sprint(f.riderID)].(map[string]any)
	if fin["back"].(float64) != due || fin["before"].(float64) != 0 || fin["count"].(float64) != 1 {
		t.Fatalf("the board's finish %v; the order's %v, no change said", fin, due)
	}

	in := func(counted any) map[string]any {
		m := map[string]any{"orders": []map[string]any{{"order_id": id, "outcome": "delivered", "due": due, "collected": due}}}
		if counted != nil {
			m["counted"] = counted
		}
		return m
	}
	kitchen.want(403, "FORBIDDEN", "POST", finish, in(nil), "Idempotency-Key", uniq("k"))
	// the order desk counts no cash in (Q7)...
	desk.want(403, "FORBIDDEN", "POST", finish, in(due), "Idempotency-Key", uniq("k"))
	desk.want(422, "VALIDATION", "POST", finish, map[string]any{}, "Idempotency-Key", uniq("k"))
	// ...it confirms the order alone; the cash stays with the rider
	r := desk.want(200, "", "POST", finish, in(nil), "Idempotency-Key", uniq("k"))
	if r["hand_in"] != nil || r["diff"] != nil || r["owed"].(float64) != due || r["held"].(float64) != due {
		t.Fatalf("the orders alone %v", r)
	}
	if o, err := a.GetOrder(ctx, id); err != nil || o.FulfillmentStatus != "delivered" {
		t.Fatalf("delivered? %v %v", o.FulfillmentStatus, err)
	}

	// a second order: counted short, it is confirmed and the cash stays (Q5)
	id, due2 := out()
	owed := due + due2
	key := uniq("k")
	r = owner.want(200, "", "POST", finish, map[string]any{"orders": []map[string]any{{"order_id": id, "outcome": "delivered",
		"due": due2, "collected": due2}}, "counted": owed - 100}, "Idempotency-Key", key)
	d, _ := r["diff"].(map[string]any)
	if r["hand_in"] != nil || d == nil || d["owed"].(float64) != owed || d["diff"].(float64) != 100 || r["held"].(float64) != owed {
		t.Fatalf("counted short %v", r)
	}
	if o, err := a.GetOrder(ctx, id); err != nil || o.FulfillmentStatus != "delivered" {
		t.Fatalf("delivered all the same? %v %v", o.FulfillmentStatus, err)
	}
	// counted again in full: nothing left to confirm, all of it in
	r = owner.want(200, "", "POST", finish, map[string]any{"counted": owed}, "Idempotency-Key", uniq("k"))
	if h, _ := r["hand_in"].(map[string]any); h == nil || h["owed"].(float64) != owed || h["count"].(float64) != 2 || r["held"].(float64) != 0 {
		t.Fatalf("handed in %v", r)
	}
	if _, ok := desk.want(200, "", "GET", board, nil)["finish"].(map[string]any)[fmt.Sprint(f.riderID)]; ok {
		t.Fatal("the rider carries nothing now")
	}
}
