package httpapi_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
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
	// 业绩提成 is a service store's: not on a goods store's page
	owner.want(404, "NOT_FOUND", "POST", page+"/commission", map[string]any{"on": false})

	// 定向发送 brings 会员管理 with it, which waits for it (and for 充值送)
	owner.want(200, "", "POST", page+"/card_sends", map[string]any{"on": false})
	owner.want(200, "", "POST", page+"/stored", map[string]any{"on": false})
	owner.want(200, "", "POST", page+"/members", map[string]any{"on": false})
	got = owner.want(200, "", "POST", page+"/card_sends", map[string]any{"on": true})
	if log := got["log"].([]any); len(log) != 5 || log[0].(map[string]any)["feature"] != "card_sends" ||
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

// 关掉的功能后端也拦 (docs/MERCHANT_FEATURES_DESIGN.md GJ8): the writes of a
// feature the store has off answer 403 FEATURE_OFF, in the back office, on
// the workbench and by a key, told only to one who may make them; what was
// kept is still read, and the switch itself always answers.
func TestFeatureOffOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner, desk, rider := twoStepOwner(t, f), login(t, f.cashier), login(t, f.rider)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	feature := func(key string, on bool) {
		t.Helper()
		owner.want(200, "", "POST", base+"/features/"+key, map[string]any{"on": on})
	}
	item := map[string]any{"class": "raw", "name": uniq("t-抹茶粉"), "unit": "g"}

	// 库存 was off by default in a store made before (§15)
	owner.want(200, "", "GET", base+"/stock", nil)
	got := owner.want(403, "FEATURE_OFF", "POST", base+"/stock/items", item)
	if d, _ := got["error"].(map[string]any)["details"].(map[string]any); d["feature"] != "stock" {
		t.Fatalf("details %v", got)
	}
	// one who may not is told so first
	desk.want(403, "FORBIDDEN", "POST", base+"/stock/items", item)
	owner.want(403, "FEATURE_OFF", "PUT", base+"/stock/settings", map[string]any{"left_hint": 5})
	feature("stock", true)
	owner.want(200, "", "POST", base+"/stock/items", item)
	// the stock settings no longer switch it
	owner.want(200, "", "PUT", base+"/stock/settings", map[string]any{"enabled": false, "left_hint": 5})
	if s := owner.want(200, "", "GET", base+"/stock/settings", nil); s["enabled"] != true {
		t.Fatalf("settings %v", s)
	}

	// a key: the stable API's 库存 and the back office's own, off the same
	_, token := newOpenKey(t, owner, f.branchID, map[string]any{"perms": []string{app.PermInventoryDaily, app.PermInventoryManage}})
	key := newOpenCall(t, token)
	feature("stock", false)
	key.write(403, "FEATURE_OFF", "POST", fmt.Sprintf("/stores/%d/stock/wastes", f.branchID), map[string]any{}, "Idempotency-Key", uniq("idem"))
	key.want(200, "", "GET", fmt.Sprintf("/stores/%d/stock/moves", f.branchID))
	feature("stock", true)
	key.write(422, "VALIDATION", "POST", fmt.Sprintf("/stores/%d/stock/wastes", f.branchID), map[string]any{}, "Idempotency-Key", uniq("idem"))

	// the workbench: 培训 off in every store the rider works at
	feature("training", false)
	rider.want(403, "FEATURE_OFF", "POST", "/work/practice/answers", map[string]any{})
	feature("training", true)
	if st, out := rider.do("POST", "/work/practice/answers", map[string]any{}); errCode(out) == "FEATURE_OFF" {
		t.Fatalf("on again: %d %v", st, out)
	}

	// 排队叫号 off: its page is read, its writes held
	feature("queue", false)
	desk.want(200, "", "GET", base+"/queue", nil)
	desk.want(403, "FEATURE_OFF", "POST", base+"/queue/pause", map[string]any{"paused": true})
	feature("queue", true)

	// 优惠活动和券 off (GJ8): its coupons and its offers held by their kind,
	// 商品营销's not, the list still read
	feature("promos", false)
	owner.want(200, "", "GET", base+"/promotions", nil)
	owner.want(403, "FEATURE_OFF", "POST", base+"/coupons/batches", map[string]any{})
	offer := map[string]any{"name": "满300减30", "kind": "amount_off", "threshold": 30000, "value": 3000, "applies_pickup": true}
	owner.want(403, "FEATURE_OFF", "POST", base+"/promotions", offer)
	owner.want(200, "", "POST", base+"/promotions", map[string]any{"name": "第二件半价", "kind": "dish_second", "value": 5000,
		"item_ids": []int64{f.itemID}, "applies_pickup": true})
	feature("promos", true)
	owner.want(200, "", "POST", base+"/promotions", offer)
	// 拼单 off: none started, none changed
	feature("group_runs", false)
	owner.want(200, "", "GET", base+"/group-runs", nil)
	owner.want(403, "FEATURE_OFF", "POST", base+"/group-runs", map[string]any{})
	owner.want(403, "FEATURE_OFF", "POST", base+"/run-places", map[string]any{})
	feature("group_runs", true)

	// 充值送 off (F18): no campaign made or started; the page is read
	feature("stored", false)
	owner.want(200, "", "GET", base+"/marketing", nil)
	owner.want(403, "FEATURE_OFF", "POST", base+"/stored-campaigns", map[string]any{})
	owner.want(403, "FEATURE_OFF", "POST", base+"/stored-campaigns/1/status", map[string]any{"status": "active"})
	feature("stored", true)
	// 竞价推广 off (F25): no plan set going, no 推广金 sent in; stopping,
	// asking it back and the numbers stay (GJ7)
	feature("tg", false)
	owner.want(200, "", "GET", base+"/tg/plans", nil)
	owner.want(403, "FEATURE_OFF", "PUT", base+"/tg/plans/1", map[string]any{"active": true})
	owner.want(403, "FEATURE_OFF", "POST", base+"/tg/topups", map[string]any{})
	for _, path := range []string{"/tg/plans/1/stop", "/tg/refunds"} {
		if st, out := owner.do("POST", base+path, map[string]any{}); errCode(out) == "FEATURE_OFF" {
			t.Fatalf("%s held while 竞价推广 is off: %d %v", path, st, out)
		}
	}
	feature("tg", true)

	// 申请审批和奖惩 off (F13): the lists and the accounts read, nothing
	// filed, paid or taken back; the workbench's new request held too
	feature("requests", false)
	owner.want(200, "", "GET", base+"/requests", nil)
	owner.want(200, "", "GET", base+"/staff-ledger", nil)
	owner.want(403, "FEATURE_OFF", "POST", base+"/requests", map[string]any{})
	owner.want(403, "FEATURE_OFF", "POST", base+"/staff-money/receive", map[string]any{})
	owner.want(403, "FEATURE_OFF", "POST", base+"/staff-actions", map[string]any{})
	rider.want(403, "FEATURE_OFF", "POST", "/work/requests", map[string]any{})
	feature("requests", true)
	if st, out := rider.do("POST", "/work/requests", map[string]any{}); errCode(out) == "FEATURE_OFF" {
		t.Fatalf("on again: %d %v", st, out)
	}
	// 班次 was off by default in a store made before (§15): the settings
	// read, no times saved
	owner.want(200, "", "GET", base+"/work-shifts", nil)
	owner.want(403, "FEATURE_OFF", "PUT", base+"/work-shifts", map[string]any{"shifts": []any{}})
	// 业绩提成 (F16) is a service store's: its rates not saved while it is off
	_, err := a.DB.Exec(context.Background(), `UPDATE branches SET service_modes = ARRAY['pickup', 'visit'] WHERE id = $1`, f.branchID)
	noErr(t, err)
	feature("commission", false)
	owner.want(200, "", "GET", base+"/commission/settings", nil)
	owner.want(403, "FEATURE_OFF", "PUT", base+"/commission/settings", map[string]any{"rules": []any{}})
	feature("commission", true)
	owner.want(200, "", "PUT", base+"/commission/settings", map[string]any{"rules": []any{}})
}
