package httpapi_test

import (
	"fmt"
	"testing"
)

// The system's suggestion and the common sets over HTTP
// (docs/MERCHANT_FEATURES_DESIGN.md §8, GJ9, GJ10, §21.9): the owner's only.
func TestFeatureTipsOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner, desk := twoStepOwner(t, f), login(t, f.cashier)
	base := fmt.Sprintf("/merchant/branches/%d/features", f.branchID)
	desk.want(403, "OWNER_ONLY", "POST", base+"/tip", nil)
	desk.want(403, "OWNER_ONLY", "POST", base+"/combos/stock", nil)
	// a store made before has nearly everything on; whatever it is, it answers
	out := owner.want(200, "", "POST", base+"/tip", nil)
	if _, ok := out["tip"]; !ok {
		t.Fatalf("tip: %v", out)
	}
	if out["tip"] == nil {
		owner.want(409, "NO_TIP", "POST", base+"/tip/no", nil)
	} else {
		owner.want(200, "", "POST", base+"/tip/seen", nil)
		owner.want(200, "", "POST", base+"/tip/no", nil)
	}
	owner.want(404, "NOT_FOUND", "POST", base+"/tip/later", nil)
	// 要管原料和成本: 库存, off in a store made before (§15)
	got := owner.want(200, "", "POST", base+"/combos/stock", nil)
	if fmt.Sprint(got["skipped"]) != "[]" {
		t.Fatalf("combo: %v", got["skipped"])
	}
	for _, s := range got["features"].([]any) {
		if m := s.(map[string]any); m["key"] == "stock" && (m["on"] != true || m["source"] != "combo") {
			t.Fatalf("stock %v", m)
		}
	}
	owner.want(404, "NOT_FOUND", "POST", base+"/combos/everything", nil)
}
