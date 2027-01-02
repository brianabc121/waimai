package httpapi_test

import (
	"fmt"
	"testing"
)

// 配送 off (docs/MERCHANT_FEATURES_DESIGN.md §22.3): giving an order to one of
// the store's riders, the rider bar's writes and the workbench rider's tasks
// answer 403 FEATURE_OFF; 叫跑腿 is the basics', and the bar still says
// which courier platforms the store typed before. Clocking off always works.
func TestOwnRidersOffOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner, desk, rider := twoStepOwner(t, f), login(t, f.cashier), login(t, f.rider)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	feature := func(key string, on bool) {
		t.Helper()
		owner.want(200, "", "POST", base+"/features/"+key, map[string]any{"on": on})
	}
	rider.want(200, "", "POST", "/rider/duty", map[string]any{"on_duty": true})
	id, _ := f.order(t, verifiedCustomer(t))
	oid := fmt.Sprint(id)
	desk.want(200, "", "POST", "/merchant/orders/"+oid+"/accept", map[string]any{"expected_version": 1})

	// what needs the riders goes first (GJ23)
	owner.want(409, "FEATURE_NEEDED", "POST", base+"/features/own_riders", map[string]any{"on": false})
	for _, k := range []string{"dispatch", "handoff_check", "rider_chat", "riders"} {
		feature(k, false)
	}
	feature("own_riders", false)
	got := desk.want(403, "FEATURE_OFF", "POST", "/merchant/orders/"+oid+"/assign-rider", map[string]any{"rider_id": f.riderID})
	if d, _ := got["error"].(map[string]any)["details"].(map[string]any); d["feature"] != "own_riders" {
		t.Fatalf("details %v", got)
	}
	desk.want(403, "FEATURE_OFF", "POST", "/merchant/orders/"+oid+"/redeliver", map[string]any{"rider_id": f.riderID})
	desk.want(403, "FEATURE_OFF", "POST", fmt.Sprintf("%s/riders/%d/back", base, f.riderID), nil)
	rider.want(403, "FEATURE_OFF", "POST", "/rider/tasks/"+oid+"/pickup", nil)
	// clocking off, and reading, stay
	rider.want(200, "", "POST", "/rider/duty", map[string]any{"on_duty": false})
	rider.want(200, "", "GET", "/rider/tasks", nil)

	// 叫跑腿: written down on the order, the platform's name offered next time
	booked := desk.want(200, "", "POST", "/merchant/orders/"+oid+"/courier", map[string]any{"service": "Lalamove", "rider": "Rico", "fee": 9000})
	if c, _ := booked["courier"].(map[string]any); c == nil || c["status"] != "booked" {
		t.Fatalf("booked %v", booked["courier"])
	}
	bar := desk.want(200, "", "GET", base+"/riders?bar=1", nil)
	if names, _ := bar["courier_names"].([]any); len(names) != 1 || names[0] != "Lalamove" {
		t.Fatalf("courier names %v", bar["courier_names"])
	}

	// on again: the rider clocks on and works
	feature("own_riders", true)
	rider.want(200, "", "POST", "/rider/duty", map[string]any{"on_duty": true})
}
