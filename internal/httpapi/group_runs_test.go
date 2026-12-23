package httpapi_test

import (
	"fmt"
	"testing"
	"time"
)

// 商家拼单 over HTTP (docs/MERCHANT_GROUP_ORDER_DESIGN.md §14.3): the store
// starts one, anyone reads it by its link, a customer orders on it as on the
// store's page with group_run, the store closes it and the order is accepted.
func TestGroupRunOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner, cashier, anon, cust := login(t, f.owner), login(t, f.cashier), newClient(t), verifiedCustomer(t)
	base := fmt.Sprintf("/merchant/branches/%d/group-runs", f.branchID)
	serve := time.Now().Add(3 * time.Hour).Truncate(time.Minute).UTC().Format(time.RFC3339)
	start := map[string]any{"mode": "pickup", "serve_at": serve, "min_order": 0, "note": "十二点取"}
	cashier.want(403, "FORBIDDEN", "POST", base, start)
	key := uniq("k")
	run := owner.want(200, "", "POST", base, start, "Idempotency-Key", key)
	again := owner.want(200, "", "POST", base, start, "Idempotency-Key", key)
	id, code := int64(run["id"].(float64)), run["code"].(string)
	if again["id"] != run["id"] || run["status"] != "open" || run["mode"] != "pickup" || len(code) != 8 {
		t.Fatalf("started: %v / %v", run, again)
	}
	if l := list(owner.want(200, "", "GET", base, nil), "runs"); len(l) != 1 {
		t.Fatalf("the store's runs: %v", l)
	}
	one := fmt.Sprintf("%s/%d", base, id)

	// its link, signed in or not
	l := anon.want(200, "", "GET", "/go-links/"+code, nil)
	if l["seat"] != "run" || l["run"].(map[string]any)["note"] != "十二点取" || l["run"].(map[string]any)["slug"] != f.slug {
		t.Fatalf("the run's link: %v", l)
	}

	// an order on it
	q := cust.want(200, "", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"group_run": id, "service_type": "delivery", "zone_id": f.zoneID,
		"items": []any{map[string]any{"item_id": f.itemID, "qty": 1}}})
	if q["service_type"] != "pickup" || q["run"].(map[string]any)["code"] != code {
		t.Fatalf("the quote of the run: %v", q)
	}
	cust.want(200, "", "POST", "/stores/"+f.slug+"/orders", map[string]any{"quote_id": q["id"], "customer_name": "Ann"}, "Idempotency-Key", uniq("k"))
	if o := list(owner.want(200, "", "GET", one+"/orders", nil), "orders"); len(o) != 1 || o[0].(map[string]any)["run_no"] != 1.0 ||
		o[0].(map[string]any)["status"] != "pending" {
		t.Fatalf("the run's orders: %v", o)
	}
	cust.want(409, "RUN_ORDERED", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"group_run": id,
		"items": []any{map[string]any{"item_id": f.itemID, "qty": 1}}})

	// the store closes it now: accepted
	owner.want(422, "VALIDATION", "POST", one+"/cancel", map[string]any{"reason": ""})
	if v := owner.want(200, "", "POST", one+"/close", nil); v["status"] != "closed" || v["orders"] != 1.0 {
		t.Fatalf("closed: %v", v)
	}
	if o := list(owner.want(200, "", "GET", one+"/orders", nil), "orders"); o[0].(map[string]any)["status"] != "accepted" {
		t.Fatalf("after closing: %v", o)
	}
	owner.want(409, "RUN_CLOSED", "POST", one+"/close", nil)
	owner.want(409, "RUN_CLOSED", "PATCH", one, start)
}
