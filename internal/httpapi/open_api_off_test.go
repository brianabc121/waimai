package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 商家 API 关着 (docs/MERCHANT_FEATURES_DESIGN.md §22.6, GJ32): the switch
// works at once, on the stable API and on the back office's routes with a
// key; a store off is named as such, the key's other stores go on; what was
// waiting to be sent of it is not.
func TestMerchantAPISwitch(t *testing.T) {
	ctx := context.Background()
	a.WebhookLocal = true
	defer func() { a.WebhookLocal = false }()
	tick := func() { httpSrv.Webhooks.Tick(ctx) }
	tick()
	hook := newHookCatcher(t)
	f := newFixture(t)
	b2, _ := secondStore(t, f)
	owner := twoStepOwner(t, f)
	_, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermOrderView, app.PermMenuEdit}, "all_branches": true})
	oc, desk := newOpenCall(t, token), keyed(t, token)
	as := []string{"Authorization", "Bearer " + token, "X-Requested-With", ""}
	one, two := fmt.Sprintf("/stores/%d/orders", f.branchID), fmt.Sprintf("/stores/%d/orders", b2)
	back := fmt.Sprintf("/merchant/branches/%d/menu", f.branchID)
	stores := func() int {
		t.Helper()
		_, out := oc.want(200, "", "GET", "/stores")
		return len(out["data"].([]any))
	}
	flip := func(bid int64, on bool) {
		t.Helper()
		owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/features/open_api", bid), map[string]any{"on": on})
	}
	if n := stores(); n != 2 {
		t.Fatalf("both on: %d stores", n)
	}
	oc.want(200, "", "GET", one)
	desk.want(200, "", "GET", back, nil, as...)

	// an address on the page, an event handed to it and not sent yet
	owner.want(201, "", "POST", fmt.Sprintf("/merchant/branches/%d/webhooks", f.branchID), map[string]any{"url": hook.srv.URL + "/p",
		"types": []string{"order.created"}, "all_branches": true, "password": "password1"})
	cust := verifiedCustomer(t)
	no := orderNo(t, pickupOrder(t, f, cust))
	oc.want(200, "", "GET", "/orders/"+no)
	if _, err := a.FanOutEvents(ctx); err != nil {
		t.Fatal(err)
	}

	// off at the first store: nothing of it by the key, the second as before
	flip(f.branchID, false)
	_, out := oc.want(403, "FEATURE_OFF", "GET", one)
	if d := out["error"].(map[string]any)["details"].(map[string]any); d["feature"] != "open_api" {
		t.Fatalf("refused with %v", out)
	}
	desk.want(403, "FEATURE_OFF", "GET", back, nil, as...)
	oc.want(404, "NOT_FOUND", "GET", "/orders/"+no)
	oc.want(200, "", "GET", two)
	if n := stores(); n != 1 {
		t.Fatalf("one off: %d stores", n)
	}
	tick()
	pickupOrder(t, f, cust)
	tick()
	if l := hook.take(); len(l) != 0 {
		t.Fatalf("sent of a store with it off: %d", len(l))
	}
	var why string
	if err := a.DB.QueryRow(ctx, `SELECT string_agg(d.status || ': ' || d.last_error, ' / ') FROM webhook_deliveries d
		JOIN open_events e ON e.id = d.event_id WHERE e.branch_id=$1`, f.branchID).Scan(&why); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(why, "failed: the store has its merchant API off") || strings.Contains(why, " / ") {
		t.Fatalf("the delivery that waited: %s", why)
	}
	// no new key, no change to one there while it is off
	owner.want(403, "FEATURE_OFF", "POST", fmt.Sprintf("/merchant/branches/%d/open-keys", f.branchID), map[string]any{"name": "x",
		"all_branches": true, "password": "password1"})

	// off at both: every call is told so
	flip(b2, false)
	oc.want(403, "FEATURE_OFF", "GET", "/stores")
	oc.want(403, "FEATURE_OFF", "GET", "/me")

	// on again: the same key, at once
	flip(f.branchID, true)
	flip(b2, true)
	oc.want(200, "", "GET", one)
	desk.want(200, "", "GET", back, nil, as...)
	if n := stores(); n != 2 {
		t.Fatalf("both on again: %d stores", n)
	}
	pickupOrder(t, f, cust)
	tick()
	if l := hook.take(); len(l) != 1 {
		t.Fatalf("sent after it is on again: %d", len(l))
	}
}
