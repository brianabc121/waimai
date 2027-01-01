package httpapi_test

import (
	"fmt"
	"testing"
)

// 进阶功能 (docs/MERCHANT_FEATURES_DESIGN.md §5–§7): the back office sees the
// page, only the owner switches (GJ3); what is in use answers 409 with what.
func TestFeaturesOverHTTP(t *testing.T) {
	f := newFixture(t)
	page := fmt.Sprintf("/merchant/branches/%d/features", f.branchID)
	owner, desk := login(t, f.owner), login(t, f.cashier)

	got := desk.want(200, "", "GET", page, nil)
	if got["total"].(float64) < 30 || len(got["features"].([]any)) != int(got["total"].(float64)) {
		t.Fatalf("page %v", got["total"])
	}
	desk.want(403, "OWNER_ONLY", "POST", page+"/queue", map[string]any{"on": false})
	owner.want(422, "VALIDATION", "POST", page+"/queue", map[string]any{})
	owner.want(404, "NOT_FOUND", "POST", page+"/nope", map[string]any{"on": true})
	owner.want(404, "NOT_FOUND", "POST", page+"/promos", map[string]any{"on": false})

	// 定向发送 brings 会员管理 with it, which waits for it
	owner.want(200, "", "POST", page+"/card_sends", map[string]any{"on": false})
	owner.want(200, "", "POST", page+"/members", map[string]any{"on": false})
	got = owner.want(200, "", "POST", page+"/card_sends", map[string]any{"on": true})
	if log := got["log"].([]any); len(log) != 4 || log[0].(map[string]any)["feature"] != "card_sends" ||
		log[1].(map[string]any)["feature"] != "members" || log[1].(map[string]any)["on"] != true {
		t.Fatalf("log %v", got["log"])
	}
	check := owner.want(200, "", "GET", page+"/members/off-check", nil)
	if nb := check["needed_by"].([]any); len(nb) != 1 || nb[0] != "card_sends" {
		t.Fatalf("off check %v", check)
	}
	owner.want(409, "FEATURE_NEEDED", "POST", page+"/members", map[string]any{"on": false})

	// the sign-in tells the menus what is off
	owner.want(200, "", "POST", page+"/voids_log", map[string]any{"on": false})
	me := owner.want(200, "", "GET", "/auth/me", nil)
	var off []any
	for _, r := range me["roles"].([]any) {
		if r := r.(map[string]any); r["branch_id"].(float64) == float64(f.branchID) {
			off = r["features"].(map[string]any)["off"].([]any)
		}
	}
	found := false
	for _, k := range off {
		found = found || k == "voids_log"
	}
	if !found {
		t.Fatalf("off %v", off)
	}
}
