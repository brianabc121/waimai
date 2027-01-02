package httpapi_test

import (
	"fmt"
	"testing"
)

// 堂食下单, 扫码下单, 外卖下单 (docs/MERCHANT_FEATURES_DESIGN.md §22.2), each
// held on its own: an order staff make for a customer, its quote and their
// 加单 with 外卖下单 off; a table's round by staff with 堂食下单 off, while it
// is opened, ordered at by the guests and checked out as before; the guests'
// code and a table's new tablet with 扫码下单 off.
func TestOrderModulesOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner, desk := twoStepOwner(t, f), login(t, f.cashier)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	feature := func(key string, on bool) {
		t.Helper()
		owner.want(200, "", "POST", base+"/features/"+key, map[string]any{"on": on})
	}
	tid := fmt.Sprint(int64(owner.want(200, "", "POST", base+"/tables", map[string]any{"name": "S1", "active": true})["id"].(float64)))
	qr := owner.want(200, "", "GET", base+"/tables", nil)["tables"].([]any)[0].(map[string]any)["qr_token"].(string)
	id, _ := f.order(t, verifiedCustomer(t))
	oid := fmt.Sprint(id)
	desk.want(200, "", "POST", "/merchant/orders/"+oid+"/accept", map[string]any{"expected_version": 1})
	// without 厨房, as a new store is (§22.1)
	feature("kitchen_plus", false)
	feature("kitchen", false)
	held := func(key, method, path string) {
		t.Helper()
		got := desk.want(403, "FEATURE_OFF", method, path, map[string]any{}, "Idempotency-Key", uniq("k"))
		if d, _ := got["error"].(map[string]any)["details"].(map[string]any); d["feature"] != key {
			t.Fatalf("%s %s: details %v, want %s", method, path, got, key)
		}
	}

	feature("delivery_orders", false)
	held("delivery_orders", "POST", base+"/staff-orders")
	held("delivery_orders", "POST", base+"/staff-quotes")
	held("delivery_orders", "POST", "/merchant/orders/"+oid+"/append/quote")
	held("delivery_orders", "POST", "/merchant/orders/"+oid+"/append")

	// 堂食下单 off: opened by staff, ordered by the guests, checked out
	feature("dine_orders", false)
	bill := desk.want(200, "", "POST", "/merchant/tables/"+tid+"/open", map[string]any{"guests": 2})
	sid := fmt.Sprint(int64(bill["session_id"].(float64)))
	held("dine_orders", "POST", "/merchant/table-sessions/"+sid+"/batches")
	round := map[string]any{"items": []map[string]any{{"item_id": f.itemID, "qty": 2}}, "expected_total": 13800}
	phone := newClient(t)
	phone.want(200, "", "POST", "/table-sessions/exchange", map[string]any{"code": qr})
	phone.want(200, "", "POST", "/table-sessions/current/batches", round, "Idempotency-Key", uniq("k"))
	bill = desk.want(200, "", "GET", "/merchant/table-sessions/"+sid, nil)
	o := bill["order"].(map[string]any)
	if o["totals"].(map[string]any)["subtotal"] != float64(13800) {
		t.Fatalf("the guests' round: %v", o["totals"])
	}
	if closed := desk.want(200, "", "POST", "/merchant/table-sessions/"+sid+"/close",
		map[string]any{"expected_manifest_version": o["manifest_version"], "amount_received": o["totals"].(map[string]any)["total"]}); closed["status"] != "closed" {
		t.Fatalf("closed %v", closed["status"])
	}

	// 扫码下单 off: staff send the round, the guests are told to ask them
	feature("dine_orders", true)
	bill = desk.want(200, "", "POST", "/merchant/tables/"+tid+"/open", map[string]any{"guests": 2})
	sid = fmt.Sprint(int64(bill["session_id"].(float64)))
	phone.want(200, "", "POST", "/table-sessions/exchange", map[string]any{"code": qr})
	feature("scan_orders", false)
	phone.want(409, "SCAN_OFF", "GET", "/table-sessions/current", nil)
	phone.want(409, "SCAN_OFF", "POST", "/table-sessions/current/batches", round, "Idempotency-Key", uniq("k"))
	newClient(t).want(409, "SCAN_OFF", "POST", "/table-sessions/exchange", map[string]any{"code": qr})
	held("scan_orders", "POST", "/merchant/tables/"+tid+"/devices")
	desk.want(200, "", "POST", "/merchant/table-sessions/"+sid+"/batches", round, "Idempotency-Key", uniq("k"))
}
