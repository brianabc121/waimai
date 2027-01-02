package httpapi_test

import (
	"fmt"
	"testing"
)

// 厨房 off (docs/MERCHANT_FEATURES_DESIGN.md §22): the kitchen screen's and
// the workbench's writes and the order page's 退回后厨 answer 403
// FEATURE_OFF, the board is still read; 做好了 on the order page is the desk's,
// only while the kitchen is off (409 KITCHEN_ON otherwise).
func TestKitchenOffOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner, desk, kitchen := twoStepOwner(t, f), login(t, f.cashier), login(t, f.kitchen)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	feature := func(key string, on bool) {
		t.Helper()
		owner.want(200, "", "POST", base+"/features/"+key, map[string]any{"on": on})
	}
	id, _ := f.order(t, verifiedCustomer(t))
	oid := fmt.Sprint(id)
	o := desk.want(200, "", "POST", "/merchant/orders/"+oid+"/accept", map[string]any{"expected_version": 1})
	item := fmt.Sprint(int64(o["items"].([]any)[0].(map[string]any)["id"].(float64)))

	desk.want(409, "KITCHEN_ON", "POST", "/merchant/orders/"+oid+"/made", map[string]any{"bags": 1})
	feature("kitchen_plus", false)
	feature("kitchen", false)
	kitchen.want(200, "", "GET", fmt.Sprintf("/kitchen/branches/%d/board", f.branchID), nil)
	got := kitchen.want(403, "FEATURE_OFF", "POST", "/kitchen/items/"+item+"/ready", nil)
	if d, _ := got["error"].(map[string]any)["details"].(map[string]any); d["feature"] != "kitchen" {
		t.Fatalf("details %v", got)
	}
	kitchen.want(403, "FEATURE_OFF", "POST", "/kitchen/orders/"+oid+"/pack", map[string]any{"bags": 1, "manifest_version": o["manifest_version"]})
	// the kitchen's people may not make it on the order page; the desk does
	kitchen.want(403, "FORBIDDEN", "POST", "/merchant/orders/"+oid+"/made", map[string]any{"bags": 1})
	made := desk.want(200, "", "POST", "/merchant/orders/"+oid+"/made", nil)
	if made["packing_status"] != "packed" || made["bags"].(float64) != 1 || made["fulfillment_status"] != "awaiting_handoff" {
		t.Fatalf("made %v", made)
	}
	desk.want(403, "FEATURE_OFF", "POST", "/merchant/orders/"+oid+"/back-to-kitchen", map[string]any{"expected_version": made["version"]})
	// on again: the kitchen makes it again
	feature("kitchen", true)
	back := desk.want(200, "", "POST", "/merchant/orders/"+oid+"/back-to-kitchen", map[string]any{"expected_version": made["version"]})
	if back["packing_status"] == "packed" {
		t.Fatalf("back %v", back["packing_status"])
	}
}
