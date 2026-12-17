package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// keyMoved is what a key counted against its cap, by kind.
func keyMoved(t *testing.T, keyID int64) map[string]int64 {
	t.Helper()
	rows, err := a.DB.Query(context.Background(), `SELECT kind, sum(amount) FROM api_money_moves WHERE key_id=$1 GROUP BY 1`, keyID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var k string
		var v int64
		if err := rows.Scan(&k, &v); err != nil {
			t.Fatal(err)
		}
		out[k] = v
	}
	return out
}

// Changing an order's details through the open API, batch 2 below ②
// (docs/ORDER_EDIT_DESIGN.md §10, Q15; docs/PRICING_CHECK.md GZ13): a key
// with 动钱 quotes and moves an order to another delivery area, what the
// customer pays less counted against its cap, at /open/v1 and the back
// office's own route alike; a key without it gets ZONE_CHANGE. The
// customer's requests are an event, show on the order and are answered by
// keys. The kitchen sees the note changed, the customer never the marking.
// Numbers are worked by hand: tea 69.00, no tax, area Z 50.00, Near 20.00.
func TestOrderEditOpenAPIMoney(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET tax_rate_bp=0 WHERE id=$1`, f.branchID); err != nil {
		t.Fatal(err)
	}
	near, err := a.SaveZone(ctx, f.branchID, 0, app.ZoneInput{Name: "Near", Fee: 2000, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	owner := twoStepOwner(t, f)
	perms := []string{app.PermOrderView, app.PermOrderEdit}
	richID, rich := newOpenKey(t, owner, f.branchID, map[string]any{"perms": perms, "pii": true, "money": true,
		"money_caps": map[string]any{"PHP": 4000}}) // ₱40.00 a day
	_, full := newOpenKey(t, owner, f.branchID, map[string]any{"perms": perms, "pii": true})
	_, blind := newOpenKey(t, owner, f.branchID, map[string]any{"perms": perms})
	cust := verifiedCustomer(t)
	id, token := f.order(t, cust)
	path := "/orders/" + orderNo(t, id)
	desk := fmt.Sprintf("/merchant/orders/%d", id) // the back office keeps our id (Q9)
	owner.want(200, "", "POST", desk+"/accept", map[string]any{})
	total := func(want int64, step string) {
		t.Helper()
		_, o := newOpenCall(t, full).want(200, "", "GET", path)
		am := o["data"].(map[string]any)["amounts"].(map[string]any)
		if am["total"] != float64(want) {
			t.Fatalf("%s: total %v, hand-worked %d", step, am["total"], want)
		}
		moneyOK(t, step, id)
	}
	total(11900, "placed: 69 + 50")

	// the quote: Near, 69 + 20 = 89.00; without 动钱 ZONE_CHANGE
	move := map[string]any{"address_line": "2 Near Rd", "zone_id": fmt.Sprint(near), "reason": "call"}
	newOpenCall(t, full).write(409, "ZONE_CHANGE", "POST", path+"/details/quote", move, "Idempotency-Key", uniq("k"))
	_, out, raw := newOpenCall(t, rich).write(200, "", "POST", path+"/details/quote", move, "Idempotency-Key", uniq("k"))
	if m := out["data"].(map[string]any)["money"].(map[string]any); m["total_to"] != float64(8900) || m["fee_to"] != float64(2000) ||
		m["zone_to"] != "Near" {
		t.Fatalf("quote %s", raw)
	}
	if n := keyMoved(t, richID); len(n) != 0 {
		t.Fatalf("the quote counted %v", n)
	}

	// moved: 89.00, the 30.00 less counted
	move["expected_total"] = 8900
	_, out, raw = newOpenCall(t, rich).write(200, "", "POST", path+"/details", move, "Idempotency-Key", uniq("k"))
	if d := out["data"].(map[string]any); d["amounts"].(map[string]any)["delivery_fee"] != float64(2000) {
		t.Fatalf("moved %s", raw)
	}
	total(8900, "a key moved it to Near")
	if n := keyMoved(t, richID); n["address"] != 3000 {
		t.Fatalf("counted %v, hand-worked 30.00", n)
	}
	// back to Z: 119.00, more to pay counts 0
	back := map[string]any{"address_line": "1 Main", "zone_id": fmt.Sprint(f.zoneID), "reason": "call"}
	newOpenCall(t, rich).write(200, "", "POST", path+"/details", back, "Idempotency-Key", uniq("k"))
	total(11900, "back to Z")
	if n := keyMoved(t, richID); n["address"] != 3000 {
		t.Fatalf("counted %v, hand-worked still 30.00", n)
	}
	// to Near again: 30.00 + 30.00 is over the 40.00 a day, here and at the
	// back office's own route; its quote keeps nothing and so counts nothing
	delete(move, "expected_total")
	_, out, _ = newOpenCall(t, rich).write(403, "API_MONEY_CAP", "POST", path+"/details", move, "Idempotency-Key", uniq("k"))
	if d := out["error"].(map[string]any)["details"].(map[string]any); d["used"] != float64(3000) || d["amount"] != float64(3000) {
		t.Fatalf("cap %v", d)
	}
	as := []string{"Authorization", "Bearer " + rich, "X-Requested-With", ""}
	bo := keyed(t, rich)
	bmove := map[string]any{"address_line": "2 Near Rd", "zone_id": near, "reason": "call"}
	if q := bo.want(200, "", "POST", desk+"/details/quote", bmove, as...); q["money"].(map[string]any)["total_to"] != float64(8900) {
		t.Fatalf("back office quote %v", q["money"])
	}
	bo.want(403, "API_MONEY_CAP", "POST", desk+"/details", bmove, append(as, "Idempotency-Key", uniq("k"))...)
	total(11900, "over the cap, nothing stays")

	// the kitchen sees the note changed, before and after; the customer
	// and the rider never the marking
	note := func(n string) {
		newOpenCall(t, full).write(200, "", "POST", path+"/details", map[string]any{"note": n, "reason": "call"},
			"Idempotency-Key", uniq("k"))
	}
	note("no onions")
	note("less ice")
	newOpenCall(t, full).write(200, "", "POST", path+"/details", map[string]any{"address_unit": "3C", "reason": "call"},
		"Idempotency-Key", uniq("k"))
	board := login(t, f.kitchen).want(200, "", "GET", fmt.Sprintf("/kitchen/branches/%d/board", f.branchID), nil)
	var nc map[string]any
	for _, x := range board["orders"].([]any) {
		if o := x.(map[string]any); o["id"] == float64(id) {
			nc, _ = o["note_change"].(map[string]any)
		}
	}
	if nc == nil || nc["from"] != "no onions" || nc["to"] != "less ice" {
		t.Fatalf("the kitchen's note change %v", nc)
	}
	mine := cust.want(200, "", "GET", "/customer/orders/"+token, nil)
	if mine["note_change"] != nil || mine["note"] != "less ice" {
		t.Fatalf("customer's view %v %v", mine["note_change"], mine["note"])
	}

	// the customer asks to change it: an event naming the fields, the
	// request on the order, masked for a key without contacts
	base := "/customer/orders/" + token + "/details"
	o := cust.want(200, "", "POST", base, map[string]any{"address_note": "side door"}, "Idempotency-Key", uniq("k"))
	rid := fmt.Sprint(o["change_request"].(map[string]any)["id"])
	_, seen := newOpenCall(t, blind).want(200, "", "GET", path)
	cr := seen["data"].(map[string]any)["change_request"].(map[string]any)
	fc := cr["fields"].([]any)[0].(map[string]any)
	if cr["id"] != rid || cr["status"] != "pending" || cr["expires_at"] == "" || fc["field"] != "address_note" ||
		fc["masked"] != true || strings.Contains(fmt.Sprint(fc), "side door") {
		t.Fatalf("the request to a key without contacts %v", cr)
	}
	_, seen = newOpenCall(t, full).want(200, "", "GET", path)
	if fc := seen["data"].(map[string]any)["change_request"].(map[string]any)["fields"].([]any)[0].(map[string]any); fc["to"] != "side door" {
		t.Fatalf("the request to a key with contacts %v", fc)
	}
	// a key with the permission says yes; moving no money, it needs no 动钱
	_, out, raw = newOpenCall(t, full).write(200, "", "POST", path+"/change-requests/"+rid+"/accept", map[string]any{},
		"Idempotency-Key", uniq("k"))
	if d := out["data"].(map[string]any); d["change_request"].(map[string]any)["status"] != "accepted" ||
		d["address"].(map[string]any)["note"] != "side door" {
		t.Fatalf("accepted %s", raw)
	}
	newOpenCall(t, full).write(409, "REQUEST_DECIDED", "POST", path+"/change-requests/"+rid+"/accept", map[string]any{},
		"Idempotency-Key", uniq("k"))
	// asked again, and a key says no with why
	o = cust.want(200, "", "POST", base, map[string]any{"customer_name": "Ann B"}, "Idempotency-Key", uniq("k"))
	rid2 := fmt.Sprint(o["change_request"].(map[string]any)["id"])
	newOpenCall(t, full).write(422, "REASON_REQUIRED", "POST", path+"/change-requests/"+rid2+"/reject",
		map[string]any{"reason": "nope"}, "Idempotency-Key", uniq("k"))
	_, out, raw = newOpenCall(t, blind).write(200, "", "POST", path+"/change-requests/"+rid2+"/reject",
		map[string]any{"reason": "on_way"}, "Idempotency-Key", uniq("k"))
	if r := out["data"].(map[string]any)["change_request"].(map[string]any); r["status"] != "rejected" || r["reject_reason"] != "on_way" {
		t.Fatalf("rejected %s", raw)
	}
	total(11900, "the requests moved no money")

	// order.change_requested: the request, the fields, never their values
	rows, err := a.DB.Query(ctx, `SELECT previous FROM open_events WHERE type='order.change_requested' AND object_id=$1 ORDER BY id`, id)
	if err != nil {
		t.Fatal(err)
	}
	var evs []map[string]any
	for rows.Next() {
		var p map[string]any
		if err := rows.Scan(&p); err != nil {
			t.Fatal(err)
		}
		evs = append(evs, p)
	}
	rows.Close()
	if len(evs) != 2 || evs[0]["request_id"] != rid || fmt.Sprint(evs[0]["fields"]) != "[address_note]" ||
		evs[0]["moves_money"] != false || evs[0]["expires_at"] == nil || evs[1]["request_id"] != rid2 ||
		fmt.Sprint(evs[1]["fields"]) != "[customer_name]" {
		t.Fatalf("events %v", evs)
	}
	raw, _ = json.Marshal(evs)
	if strings.Contains(string(raw), "side door") || strings.Contains(string(raw), "Ann B") {
		t.Fatalf("the event carries values: %s", raw)
	}
	if !strings.Contains(fmt.Sprint(app.WebhookTypes), "order.change_requested") {
		t.Fatal("not a webhook type")
	}
}
