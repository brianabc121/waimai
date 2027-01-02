package httpapi_test

import (
	"fmt"
	"testing"
)

// 客户端下单 off over HTTP (docs/MERCHANT_FEATURES_DESIGN.md §22.4): the
// store's page says so and shows the goods, a customer's quote and order are
// refused with ONLINE_OFF, and an order staff make for a customer goes on.
func TestOnlineOrdersOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner, desk := twoStepOwner(t, f), login(t, f.cashier)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	feature := func(key string, on bool) {
		t.Helper()
		owner.want(200, "", "POST", base+"/features/"+key, map[string]any{"on": on})
	}
	items := []map[string]any{{"item_id": f.itemID, "qty": 1}}
	guest := newClient(t)
	page := func() map[string]any {
		t.Helper()
		return guest.want(200, "", "GET", "/stores/"+f.slug, nil)["branch"].(map[string]any)
	}
	if b := page(); b["online_off"] != nil {
		t.Fatalf("on: online_off %v", b["online_off"])
	}
	// 拼单 goes first (GJ23)
	owner.want(409, "FEATURE_NEEDED", "POST", base+"/features/online_orders", map[string]any{"on": false})
	feature("group_runs", false)
	feature("online_orders", false)
	if b := page(); b["online_off"] != true {
		t.Fatalf("off: online_off %v", b["online_off"])
	}
	guest.want(409, "ONLINE_OFF", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "pickup", "items": items})
	desk.want(200, "", "POST", base+"/staff-quotes", map[string]any{"service_type": "pickup", "items": items,
		"member": map[string]any{"phone": "+639170000077"}})
	feature("online_orders", true)
	guest.want(200, "", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "pickup", "items": items})
}
