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
	desk.want(422, "VALIDATION", "POST", fmt.Sprintf("/merchant/orders/%d/staff-fail", id2), map[string]any{"reason": ""})
	o = desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/staff-fail", id2), map[string]any{"reason": "phone died"})
	if o["fulfillment_status"] != "delivery_failed" {
		t.Fatalf("failed %v", o["fulfillment_status"])
	}
	kitchen.want(403, "FORBIDDEN", "POST", fmt.Sprintf("/merchant/orders/%d/unassign", id2), map[string]any{})

	// the most a trip holds is a store setting
	desk.want(403, "FORBIDDEN", "PUT", board+"/settings", map[string]any{"trip_max": 4})
	owner.want(422, "VALIDATION", "PUT", board+"/settings", map[string]any{"trip_max": 0})
	owner.want(200, "", "PUT", board+"/settings", map[string]any{"trip_max": 4})
	if b = desk.want(200, "", "GET", board, nil); b["trip_max"].(float64) != 4 {
		t.Fatalf("trip max %v", b["trip_max"])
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

// The riders' change float over HTTP (docs/CASH_CHANGE_DESIGN.md §5.4;
// PRICING_CHECK.md LQ8–LQ10): who keeps the cash gives and takes it, the
// owner sets it up, the desk sees what each rider holds, the cash page lists
// the floats and the gap of a short one is settled there.
func TestRiderFloatOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner, desk := login(t, f.owner), login(t, f.cashier)
	board := fmt.Sprintf("/merchant/branches/%d/dispatch", f.branchID)
	give := fmt.Sprintf("/merchant/branches/%d/riders/%d/float", f.branchID, f.riderID)
	handIn := fmt.Sprintf("/merchant/branches/%d/riders/%d/hand-in", f.branchID, f.riderID)

	// the settings are the owner's
	in := map[string]any{"float": map[string]any{"default": 50000, "return": "trip", "mix": []map[string]any{{"v": 10000, "n": 5}}}}
	desk.want(403, "FORBIDDEN", "PUT", board+"/settings", in)
	owner.want(422, "VALIDATION", "PUT", board+"/settings", map[string]any{"float": map[string]any{"return": "daily"}})
	s := owner.want(200, "", "PUT", board+"/settings", in)
	if fl := s["float"].(map[string]any); fl["default"].(float64) != 50000 || fl["return"] != "trip" {
		t.Fatalf("settings %v", s)
	}
	b := desk.want(200, "", "GET", board, nil)
	if fl := b["float"].(map[string]any); fl["default"].(float64) != 50000 || len(fl["mix"].([]any)) != 1 {
		t.Fatalf("the desk's float %v", b["float"])
	}

	// the drawer's cash: who keeps it
	desk.want(403, "FORBIDDEN", "POST", give, map[string]any{"amount": 50000}, "Idempotency-Key", uniq("k"))
	owner.want(422, "VALIDATION", "POST", give, map[string]any{}, "Idempotency-Key", uniq("k"))
	c := owner.want(200, "", "POST", give, map[string]any{"amount": 50000}, "Idempotency-Key", uniq("k"))
	if c["float"].(float64) != 50000 || c["held"].(float64) != 50000 {
		t.Fatalf("given %v", c)
	}
	var r map[string]any
	for _, x := range desk.want(200, "", "GET", board, nil)["riders"].([]any) {
		if x := x.(map[string]any); x["id"].(float64) == float64(f.riderID) {
			r = x
		}
	}
	if r["cash_held"].(float64) != 50000 || r["float"].(float64) != 50000 || r["cash_taken"].(float64) != 0 || r["trip_change"].(float64) != 0 {
		t.Fatalf("on the desk %v", r)
	}
	// the rider's own page: 我的零钱 · 手里现金 (LQ10)
	rider := login(t, f.rider)
	mine := rider.want(200, "", "GET", "/rider/tasks", nil)["cash"].([]any)
	if len(mine) != 1 {
		t.Fatalf("the rider's cash %v", mine)
	}
	if m := mine[0].(map[string]any); m["float"].(float64) != 50000 || m["held"].(float64) != 50000 || m["taken"].(float64) != 0 ||
		m["branch_id"].(float64) != float64(f.branchID) {
		t.Fatalf("the rider's cash %v", m)
	}
	// 480.00 back: 20.00 short, on the cash page
	owner.want(409, "HAND_IN_DIFF", "POST", handIn, map[string]any{"returned": 48000, "with_float": true}, "Idempotency-Key", uniq("k"))
	desk.want(403, "FORBIDDEN", "POST", give+"/return", map[string]any{"returned": 48000}, "Idempotency-Key", uniq("k"))
	back := owner.want(200, "", "POST", give+"/return", map[string]any{"returned": 48000}, "Idempotency-Key", uniq("k"))
	if back["short"].(float64) != 2000 {
		t.Fatalf("back %v", back)
	}
	page := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/cash-collections", f.branchID), nil)
	floats := page["floats"].([]any)
	fl := floats[0].(map[string]any)
	// the float is given on the cash page too (brian 2026-12-20): the riders and what the store gives
	if fs := page["float"].(map[string]any); fs["default"].(float64) != 50000 || fs["return"] != "trip" {
		t.Fatalf("the cash page's float settings %v", page["float"])
	}
	var onPage map[string]any
	for _, x := range page["riders"].([]any) {
		if x := x.(map[string]any); x["id"].(float64) == float64(f.riderID) {
			onPage = x
		}
	}
	if onPage == nil || onPage["float"].(float64) != 0 || onPage["float_short"].(float64) != 2000 || onPage["display_name"] == "" {
		t.Fatalf("the rider on the cash page %v", page["riders"])
	}
	if _, ok := onPage["lat"]; ok {
		t.Fatalf("the cash page has no rider positions: %v", onPage)
	}
	if len(floats) != 1 || fl["status"] != "short" || fl["gap"].(float64) != 2000 {
		t.Fatalf("the cash page %v", floats)
	}
	settle := fmt.Sprintf("/merchant/rider-floats/%.0f/settle", fl["id"].(float64))
	desk.want(403, "FORBIDDEN", "POST", settle, map[string]any{"action": "paid"})
	owner.want(422, "VALIDATION", "POST", settle, map[string]any{"action": "waived"})
	if x := owner.want(200, "", "POST", settle, map[string]any{"action": "waived", "note": "算了"}); x["settle"] != "waived" {
		t.Fatalf("let go %v", x)
	}
	owner.want(409, "NOTHING_HELD", "POST", give+"/return", map[string]any{"returned": 0}, "Idempotency-Key", uniq("k"))
	if mine := rider.want(200, "", "GET", "/rider/tasks", nil)["cash"].([]any); len(mine) != 0 {
		t.Fatalf("let go, the rider holds nothing: %v", mine)
	}
}

// An outside courier and how busy the store is over HTTP
// (docs/DISPATCH_DESIGN.md §20, PS5–PS7): the order desk hands over, only
// an order with nothing to collect at the door; the busy level is the
// desk's, its minutes the owner's; a key never writes a courier down.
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
	unpaid, _ := f.order(t, verifiedCustomer(t))
	desk.want(200, "", "POST", fmt.Sprintf("/merchant/orders/%d/accept", unpaid), map[string]any{})
	packed(t, unpaid)

	in := map[string]any{"service": "Lalamove", "rider": "Rico 0917 555 0101", "track_url": "https://share.lalamove.com/1", "fee": 9500}
	url := func(id int64, s string) string { return fmt.Sprintf("/merchant/orders/%d/courier%s", id, s) }
	kitchen.want(403, "FORBIDDEN", "POST", url(paid, ""), in)
	// the bag's ticket first (docs/HANDOFF_CHECK_DESIGN.md §6.3)
	desk.want(422, "CHECK_REQUIRED", "POST", url(paid, ""), in)
	with := func(id int64) map[string]any {
		m := map[string]any{"check_digits": ticketTail(a, ctx, id)}
		for k, v := range in {
			m[k] = v
		}
		return m
	}
	desk.want(409, "NOT_PAID", "POST", url(unpaid, ""), with(unpaid))
	desk.want(422, "VALIDATION", "POST", url(paid, ""), map[string]any{"service": " ", "check_digits": ticketTail(a, ctx, paid)})
	o := desk.want(200, "", "POST", url(paid, ""), with(paid))
	if o["fulfillment_status"] != "out_for_delivery" {
		t.Fatalf("handed %v", o["fulfillment_status"])
	}
	b := desk.want(200, "", "GET", board, nil)
	j, _ := b["couriers"].(map[string]any)[fmt.Sprint(paid)].(map[string]any)
	if j == nil || j["fee"].(float64) != 9500 || j["service"] != "Lalamove" || j["rider"] != "Rico 0917 555 0101" {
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

	float := map[string]any{"default": 50000, "return": "trip"}
	owner.want(422, "VALIDATION", "PUT", board+"/settings", map[string]any{"float": float, "trip_max": 50})
	owner.want(422, "VALIDATION", "PUT", board+"/settings", map[string]any{"trip_max": 4, "busy_minutes": []int{30, 0, 10, 20}})
	b := owner.want(200, "", "GET", board, nil)
	fl := b["float"].(map[string]any)
	if b["trip_max"].(float64) != 3 || fl["own"] != nil || fl["return"] != "shift" {
		t.Fatalf("refused, yet written: trip %v, float %v", b["trip_max"], fl)
	}
	out := owner.want(200, "", "PUT", board+"/settings", map[string]any{"float": float, "trip_max": 4,
		"busy_minutes": []int{-10, 0, 20, 40}})
	if fl := out["float"].(map[string]any); fl["own"].(float64) != 50000 || fl["return"] != "trip" {
		t.Fatalf("written: %v", out)
	}
	b = owner.want(200, "", "GET", board, nil)
	if mins := b["busy"].(map[string]any)["minutes"].([]any); b["trip_max"].(float64) != 4 || mins[3].(float64) != 40 {
		t.Fatalf("written: trip %v, busy %v", b["trip_max"], mins)
	}
}
