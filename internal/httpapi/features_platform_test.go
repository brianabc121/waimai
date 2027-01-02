package httpapi_test

import (
	"fmt"
	"testing"
)

// 进阶功能 of the platform over HTTP (docs/MERCHANT_FEATURES_DESIGN.md §11,
// GJ18, §21.8): what new stores open with, a feature not offered, and the
// line on the merchant's page; a store the platform adds with 从普通版开始
// begins basic, one without has every feature as the demo stores do.
func TestPlatformFeaturesOverHTTP(t *testing.T) {
	admin := adminClient(t)
	put := func(lines ...map[string]any) map[string]any {
		return admin.want(200, "", "PUT", "/admin/features", map[string]any{"features": lines})
	}
	t.Cleanup(func() {
		put(map[string]any{"key": "queue", "new_for": []string{}}, map[string]any{"key": "training", "closed": false})
	})
	newClient(t).want(401, "UNAUTHENTICATED", "GET", "/admin/features", nil)
	line := func(out map[string]any, key string) map[string]any {
		for _, f := range out["features"].([]any) {
			if m := f.(map[string]any); m["key"] == key {
				return m
			}
		}
		t.Fatalf("no line %s in %v", key, out["features"])
		return nil
	}
	out := admin.want(200, "", "GET", "/admin/features", nil)
	if q := line(out, "queue"); len(q["new_for"].([]any)) != 0 || q["closed"] != false {
		t.Fatalf("out of the box every feature is off for new stores and offered: %v", q)
	}
	// but the store's own riders, for new stores that deliver (配送, §22.3),
	if r := line(out, "own_riders"); fmt.Sprint(r["new_for"]) != "[goods parcel]" || r["closed"] != false {
		t.Fatalf("own riders out of the box: %v", r)
	}
	// and 让 TA 帮忙付款 (docs/PAY_FOR_ME_DESIGN.md Q11) and orders at the table, by scanning and by the staff, for new stores that sell goods (§22.2)
	for _, k := range []string{"dine_orders", "scan_orders", "delivery_orders", "online_orders", "pay_ask"} {
		if o := line(out, k); fmt.Sprint(o["new_for"]) != "[goods]" || o["closed"] != false {
			t.Fatalf("%s out of the box: %v", k, o)
		}
	}
	admin.want(422, "VALIDATION", "PUT", "/admin/features", map[string]any{"features": []any{map[string]any{"key": "nope"}}})
	admin.want(422, "VALIDATION", "PUT", "/admin/features", map[string]any{"features": []any{
		map[string]any{"key": "training", "closed": true, "new_for": []string{"goods"}}}})
	out = put(map[string]any{"key": "queue", "new_for": []string{"goods"}}, map[string]any{"key": "training", "closed": true})
	if q := line(out, "queue"); fmt.Sprint(q["new_for"]) != "[goods]" || line(out, "training")["closed"] != true {
		t.Fatalf("saved: %v %v", q, line(out, "training"))
	}

	// the platform adds a merchant and a second store, ticked basic
	owner := uniq("pfo")
	m := admin.want(200, "", "POST", "/admin/merchants", map[string]any{"merchant_name": "P", "branch_name": "P", "slug": uniq("pf"), "basic": true,
		"owner": map[string]any{"username": owner, "password": "password1", "display_name": "P"}})
	mid := fmt.Sprint(int64(m["merchant_id"].(float64)))
	admin.want(200, "", "POST", "/admin/merchants/"+mid+"/branches", map[string]any{"name": "P2", "slug": uniq("pf2"), "basic": true})
	full := admin.want(200, "", "POST", "/admin/merchants", map[string]any{"merchant_name": "F", "branch_name": "F", "slug": uniq("pff"),
		"owner": map[string]any{"username": uniq("pffo"), "password": "password1", "display_name": "F"}})
	d := admin.want(200, "", "GET", "/admin/merchants/"+mid, nil)
	for _, b := range d["branches"].([]any) {
		br := b.(map[string]any)
		on := fmt.Sprint(br["features_on"])
		if on != "[dine_orders scan_orders delivery_orders online_orders own_riders staff queue pay_ask]" || br["features"].(map[string]any)["on"].(float64) != 8 {
			t.Fatalf("store %v: 进阶功能 %s %v", br["name"], on, br["features"])
		}
	}
	d = admin.want(200, "", "GET", fmt.Sprintf("/admin/merchants/%d", int64(full["merchant_id"].(float64))), nil)
	if on := d["branches"].([]any)[0].(map[string]any)["features_on"].([]any); len(on) < 30 {
		t.Fatalf("a merchant not begun basic has %d on", len(on))
	}

	// a feature not offered: the store's page leaves it out, turning it on is refused
	c := login(t, owner)
	bid := int64(m["branch_id"].(float64))
	page := c.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/features", bid), nil)
	for _, f := range page["features"].([]any) {
		if f.(map[string]any)["key"] == "training" {
			t.Fatal("a feature not offered is on the page of a store that has it off")
		}
	}
	c.want(409, "FEATURE_CLOSED", "POST", fmt.Sprintf("/merchant/branches/%d/features/training", bid), map[string]any{"on": true})
	c.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/features/stock", bid), map[string]any{"on": true})
}
