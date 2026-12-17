package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Changing an order's details over HTTP (docs/ORDER_EDIT_DESIGN.md §5, §10):
// the desk's panel and its permission, the change log, the rider's "seen",
// the kitchen's and the customer's views, and the same for API keys with
// and without the customer's contacts, with its webhook event.

func TestOrderEditOverHTTP(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	cust := verifiedCustomer(t)
	id, token := f.order(t, cust)
	oid := fmt.Sprint(id)
	owner, desk, kitchen := login(t, f.owner), login(t, f.cashier), login(t, f.kitchen)

	// what can be changed: the desk reads it, the kitchen cannot
	w := desk.want(200, "", "GET", "/merchant/orders/"+oid+"/details", nil)
	if fields := w["fields"].(map[string]any); fields["contact_phone"] != "" || fields["scheduled_for"] != "scheduling_off" ||
		w["map_zone"] != false || fmt.Sprint(w["reasons"]) != "[message call typo other]" {
		t.Fatalf("window %v", w)
	}
	kitchen.want(403, "FORBIDDEN", "POST", "/merchant/orders/"+oid+"/details", map[string]any{"note": "x", "reason": "call"})
	// the store picks areas from a list: the window lists them with their
	// fees; a quote of a new address in the same area moves no money and
	// keeps nothing (docs/ORDER_EDIT_DESIGN.md §6)
	if zs := w["zones"].([]any); len(zs) == 0 || fmt.Sprint(zs[0].(map[string]any)["id"]) != fmt.Sprint(f.zoneID) {
		t.Fatalf("zones %v", w["zones"])
	}
	q := desk.want(200, "", "POST", "/merchant/orders/"+oid+"/details/quote", map[string]any{"address_line": "9 Quote St",
		"reason": "call"})
	if m := q["money"].(map[string]any); m["fee_from"] != m["fee_to"] || m["total_from"] != m["total_to"] ||
		len(q["changes"].([]any)) != 1 {
		t.Fatalf("quote %v", q)
	}
	kitchen.want(403, "FORBIDDEN", "POST", "/merchant/orders/"+oid+"/details/quote", map[string]any{"address_line": "9 Quote St",
		"reason": "call"})
	if again := desk.want(200, "", "GET", "/merchant/orders/"+oid+"/details", nil); again["zone_name"] != w["zone_name"] {
		t.Fatalf("the quote moved the order: %v", again["zone_name"])
	}

	// an order taker has it by default; the owner can take it away
	o := desk.want(200, "", "POST", "/merchant/orders/"+oid+"/details", map[string]any{"contact_phone": "+639181112222",
		"address_unit": "7F", "reason": "message", "expected_version": 0}, "Idempotency-Key", uniq("k"))
	ch := o["changed"].(map[string]any)
	if o["contact_phone"] != "+639181112222" || o["address_unit"] != "7F" || o["details_changed_at"] == nil ||
		fmt.Sprint(ch["fields"]) != "[contact_phone address_unit]" || len(ch["diff"].([]any)) != 2 {
		t.Fatalf("changed %v / %v", o["contact_phone"], ch)
	}
	tb := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/role-perms", f.branchID), nil)
	if !strings.Contains(fmt.Sprint(tb["cashier"]), app.PermOrderEdit) {
		t.Fatalf("an order taker lacks %s by default: %v", app.PermOrderEdit, tb["cashier"])
	}
	cashier := []string{}
	for _, p := range tb["cashier"].([]any) {
		if p != app.PermOrderEdit {
			cashier = append(cashier, p.(string))
		}
	}
	owner.want(200, "", "PUT", fmt.Sprintf("/merchant/branches/%d/role-perms", f.branchID), map[string]any{"cashier": cashier,
		"manager": tb["manager"]})
	desk.want(403, "FORBIDDEN", "POST", "/merchant/orders/"+oid+"/details", map[string]any{"note": "x", "reason": "call"})
	// reading the change log needs only reading the order
	log := desk.want(200, "", "GET", "/merchant/orders/"+oid+"/changes", nil)["changes"].([]any)
	first := log[0].(map[string]any)
	if first["action"] != "order.details_changed" || first["by"] != "cashier" || first["role"] != "cashier" ||
		first["change"].(map[string]any)["reason"] != "message" || log[len(log)-1].(map[string]any)["action"] != "order.placed" {
		t.Fatalf("log %v", log)
	}

	// the customer's page says nothing of who changed what
	mine := cust.want(200, "", "GET", "/customer/orders/"+token, nil)
	if mine["changed"] != nil || mine["contact_phone"] != "+639181112222" {
		t.Fatalf("customer's view %v %v", mine["changed"], mine["contact_phone"])
	}

	// the rider: pushed, shown it until they open the task
	owner.want(200, "", "POST", "/merchant/orders/"+oid+"/accept", map[string]any{})
	packed(t, id)
	owner.want(200, "", "POST", "/merchant/orders/"+oid+"/assign-rider", map[string]any{"rider_id": f.riderID})
	owner.want(200, "", "POST", "/merchant/orders/"+oid+"/details", map[string]any{"address_note": "gate 2", "reason": "call"})
	rider := login(t, f.rider)
	tasks := rider.want(200, "", "GET", "/rider/tasks", nil)["tasks"].([]any)
	task := tasks[0].(map[string]any)
	tch := task["changed"].(map[string]any)
	if tch["rider_seen_at"] != nil || fmt.Sprint(tch["fields"]) != "[address_note]" {
		t.Fatalf("rider's task %v", tch)
	}
	taskID := fmt.Sprint(task["delivery"].(map[string]any)["id"])
	seen := rider.want(200, "", "POST", "/rider/tasks/"+taskID+"/changes-seen", nil)
	if seen["changed"].(map[string]any)["rider_seen_at"] == nil {
		t.Fatalf("seen %v", seen["changed"])
	}
	log = owner.want(200, "", "GET", "/merchant/orders/"+oid+"/changes", nil)["changes"].([]any)
	if c := log[0].(map[string]any)["change"].(map[string]any); c["rider"] != "rider" || c["rider_seen_at"] == nil {
		t.Fatalf("seen in the log %v", c)
	}
	// the kitchen sees which fields changed, never the values
	board := kitchen.want(200, "", "GET", fmt.Sprintf("/kitchen/branches/%d/board", f.branchID), nil)
	raw, _ := json.Marshal(board)
	if strings.Contains(string(raw), "gate 2") || strings.Contains(string(raw), "9181112222") {
		t.Fatalf("kitchen sees the values: %s", raw)
	}
	_ = ctx
}

func TestOrderEditOpenAPI(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	owner := twoStepOwner(t, f)
	_, full := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView, app.PermOrderEdit}, "pii": true})
	_, blind := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView, app.PermOrderEdit}})
	_, viewer := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView}})
	cust := verifiedCustomer(t)
	id, _ := f.order(t, cust)
	path := "/orders/" + orderNo(t, id)
	desk := fmt.Sprintf("/merchant/orders/%d", id) // the back office keeps our id (Q9)

	// the key's permission, and its customer contacts for a phone
	_, out, _ := newOpenCall(t, viewer).write(403, "FORBIDDEN", "POST", path+"/details", map[string]any{"note": "x", "reason": "call"},
		"Idempotency-Key", uniq("k"))
	if fmt.Sprint(out["error"].(map[string]any)["details"]) != "map[permissions:[order.edit]]" {
		t.Fatalf("lacks %v", out)
	}
	_, out, _ = newOpenCall(t, blind).write(403, "CUSTOMER_CONTACTS_OFF", "POST", path+"/details",
		map[string]any{"contact_phone": "+639187776655", "reason": "call"}, "Idempotency-Key", uniq("k"))
	if fmt.Sprint(out["error"].(map[string]any)["details"]) != "map[fields:[contact_phone]]" {
		t.Fatalf("contacts off %v", out)
	}
	// the note needs no contacts
	_, out, _ = newOpenCall(t, blind).write(200, "", "POST", path+"/details", map[string]any{"note": "no onions", "reason": "call"},
		"Idempotency-Key", uniq("k"))
	if d := out["data"].(map[string]any); d["note"] != "no onions" || d["details_changed_at"] == nil {
		t.Fatalf("note by key %v", d)
	}
	_, out, raw := newOpenCall(t, full).write(200, "", "POST", path+"/details",
		map[string]any{"contact_phone": "+639187776655", "address_unit": "9A", "reason": "other", "reason_note": "顾客在群里说的"},
		"Idempotency-Key", uniq("k"))
	if d := out["data"].(map[string]any); d["customer"].(map[string]any)["contact"].(map[string]any)["phone"] != "+639187776655" {
		t.Fatalf("by key %s", raw)
	}
	moneyOK(t, "changed by a key", id)
	// the back office's own route, called with the key, moves no money
	// either: another area is ZONE_CHANGE, in its quote too
	far, err := a.SaveZone(ctx, f.branchID, 0, app.ZoneInput{Name: "Far", Fee: 7000, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	as := []string{"Authorization", "Bearer " + full, "X-Requested-With", ""}
	bo := keyed(t, full)
	move := map[string]any{"address_line": "1 Far Rd", "zone_id": far, "reason": "call"}
	bo.want(409, "ZONE_CHANGE", "POST", desk+"/details/quote", move, as...)
	bo.want(409, "ZONE_CHANGE", "POST", desk+"/details", move, append(as, "Idempotency-Key", uniq("k"))...)
	moneyOK(t, "a key at the back office", id)

	// the changes: a key without contacts sees the phone's ends, no unit
	_, l := newOpenCall(t, blind).want(200, "", "GET", path+"/changes")
	list := l["data"].([]any)
	last := list[0].(map[string]any)
	if last["action"] != "order.details_changed" || last["by"] != "key" || last["reason"] != "other" {
		t.Fatalf("changes %v", list)
	}
	for _, x := range last["fields"].([]any) {
		fc := x.(map[string]any)
		if fc["masked"] != true || strings.Contains(fmt.Sprint(fc["to"]), "7776655") || fc["field"] == "address_unit" && fc["to"] != "" {
			t.Fatalf("not masked %v", fc)
		}
	}
	_, l = newOpenCall(t, full).want(200, "", "GET", path+"/changes")
	for _, x := range l["data"].([]any)[0].(map[string]any)["fields"].([]any) {
		if fc := x.(map[string]any); fc["field"] == "address_unit" && fc["to"] != "9A" {
			t.Fatalf("full key %v", fc)
		}
	}

	// the webhook event names the fields, never their values
	rows, err := a.DB.Query(ctx, `SELECT previous FROM open_events WHERE type='order.details_changed' AND object_id=$1 ORDER BY id`, id)
	if err != nil {
		t.Fatal(err)
	}
	var prev []string
	for rows.Next() {
		var p map[string]any
		if err := rows.Scan(&p); err != nil {
			t.Fatal(err)
		}
		prev = append(prev, fmt.Sprint(p["fields"]))
	}
	rows.Close()
	if fmt.Sprint(prev) != "[[note] [contact_phone address_unit]]" {
		t.Fatalf("events %v", prev)
	}
	if !strings.Contains(fmt.Sprint(app.WebhookTypes), "order.details_changed") {
		t.Fatal("not a webhook type")
	}
}

// The customer's own change over HTTP (docs/ORDER_EDIT_DESIGN.md §7): only
// the logged-in customer who placed it; at once before the store accepts
// it, a request after; the desk says yes or no; the kitchen and the rider
// never see a request, the customer never sees the store's areas or people.
func TestOrderEditCustomerOverHTTP(t *testing.T) {
	f := newFixture(t)
	cust := verifiedCustomer(t)
	id, token := f.order(t, cust)
	oid := fmt.Sprint(id)
	base := "/customer/orders/" + token + "/details"
	owner, kitchen := login(t, f.owner), login(t, f.kitchen)

	newClient(t).want(403, "PHONE_NOT_VERIFIED", "GET", base, nil)
	verifiedCustomer(t).want(403, "NOT_YOUR_ORDER", "GET", base, nil)
	w := cust.want(200, "", "GET", base, nil)
	// the store picks areas from a list: a customer moves no place there
	if w["mode"] != "direct" || w["left"] != float64(2) || w["fields"].(map[string]any)["address_line"] != "no_map" {
		t.Fatalf("window %v", w)
	}
	cust.want(422, "VALIDATION", "POST", base, map[string]any{"address_unit": "5B"})
	o := cust.want(200, "", "POST", base, map[string]any{"address_unit": "5B", "contact_phone": "+639185550001"},
		"Idempotency-Key", uniq("k"))
	if o["address_unit"] != "5B" || o["changed"] != nil || o["customer_edits"] != float64(1) {
		t.Fatalf("direct %v %v %v", o["address_unit"], o["changed"], o["customer_edits"])
	}
	log := owner.want(200, "", "GET", "/merchant/orders/"+oid+"/changes", nil)["changes"].([]any)
	if c := log[0].(map[string]any); c["by_type"] != "customer" || c["by"] != "" ||
		c["change"].(map[string]any)["reason"] != "customer" {
		t.Fatalf("log %v", c)
	}

	// accepted: a request, the desk sees it, the kitchen and the rider never
	owner.want(200, "", "POST", "/merchant/orders/"+oid+"/accept", map[string]any{})
	o = cust.want(200, "", "POST", base, map[string]any{"address_note": "side door"}, "Idempotency-Key", uniq("k"))
	cr := o["change_request"].(map[string]any)
	if o["address_note"] == "side door" || cr["status"] != "pending" || cr["decided_by"] != nil || cr["zone_from"] != nil {
		t.Fatalf("asked %v %v", o["address_note"], cr)
	}
	rid := fmt.Sprint(cr["id"])
	desk := owner.want(200, "", "GET", "/merchant/orders/"+oid, nil)
	if desk["change_request"].(map[string]any)["status"] != "pending" {
		t.Fatalf("desk %v", desk["change_request"])
	}
	board := kitchen.want(200, "", "GET", fmt.Sprintf("/kitchen/branches/%d/board", f.branchID), nil)
	raw, _ := json.Marshal(board)
	if strings.Contains(string(raw), "side door") || strings.Contains(string(raw), "change_request") {
		t.Fatalf("kitchen sees the request: %s", raw)
	}
	kitchen.want(403, "FORBIDDEN", "POST", "/merchant/orders/"+oid+"/change-requests/"+rid+"/accept", nil)
	owner.want(422, "REASON_REQUIRED", "POST", "/merchant/orders/"+oid+"/change-requests/"+rid+"/reject",
		map[string]any{"reason": "nope"})
	no := owner.want(200, "", "POST", "/merchant/orders/"+oid+"/change-requests/"+rid+"/reject",
		map[string]any{"reason": "on_way"})
	if r := no["change_request"].(map[string]any); r["status"] != "rejected" || r["reject_reason"] != "on_way" ||
		r["decided_by"] == nil {
		t.Fatalf("no %v", r)
	}
	mine := cust.want(200, "", "GET", "/customer/orders/"+token, nil)["change_request"].(map[string]any)
	if mine["status"] != "rejected" || mine["decided_by"] != nil {
		t.Fatalf("customer's view of the no %v", mine)
	}

	// asked again and taken back; asked again and the desk says yes
	cust.want(200, "", "POST", base, map[string]any{"customer_name": "Ann B"}, "Idempotency-Key", uniq("k"))
	if back := cust.want(200, "", "DELETE", "/customer/orders/"+token+"/change-request", nil); back["change_request"].(map[string]any)["status"] != "withdrawn" {
		t.Fatalf("taken back %v", back["change_request"])
	}
	o = cust.want(200, "", "POST", base, map[string]any{"customer_name": "Ann B"}, "Idempotency-Key", uniq("k"))
	rid = fmt.Sprint(o["change_request"].(map[string]any)["id"])
	yes := owner.want(200, "", "POST", "/merchant/orders/"+oid+"/change-requests/"+rid+"/accept", nil)
	if yes["customer_name"] != "Ann B" || yes["customer_edits"] != float64(2) ||
		yes["change_request"].(map[string]any)["status"] != "accepted" {
		t.Fatalf("yes %v %v", yes["customer_name"], yes["change_request"])
	}
	owner.want(409, "REQUEST_DECIDED", "POST", "/merchant/orders/"+oid+"/change-requests/"+rid+"/accept", nil)
	if w := cust.want(200, "", "GET", base, nil); w["why"] != "limit" {
		t.Fatalf("spent %v", w)
	}
	moneyOK(t, "the customer's own changes", id)
}
