package httpapi_test

import (
	"testing"
)

// The heat of posts in the plaza over HTTP (docs/PLAZA_HEAT_DESIGN.md
// §12.4): the platform's rules, "试算", list and its hand on a post need the
// platform's sign-in; a customer reads the heat of their own posts and the
// plaza's tab "热门".
func TestHeatOverHTTP(t *testing.T) {
	anon, ann, admin := newClient(t), verifiedCustomer(t), adminClient(t)
	for _, path := range []string{"/admin/community/heat/rules", "/admin/community/heat/posts", "/admin/community/heat/posts/1"} {
		anon.want(401, "UNAUTHENTICATED", "GET", path, nil)
		ann.want(401, "UNAUTHENTICATED", "GET", path, nil)
	}
	anon.want(401, "UNAUTHENTICATED", "POST", "/admin/community/heat/try", map[string]any{})
	anon.want(401, "UNAUTHENTICATED", "POST", "/admin/community/heat/run", map[string]any{})
	anon.want(401, "UNAUTHENTICATED", "PUT", "/admin/community/heat/rules", map[string]any{})
	anon.want(401, "UNAUTHENTICATED", "POST", "/admin/community/heat/posts/1/reach", map[string]any{"do": "auto"})
	ann.want(401, "UNAUTHENTICATED", "POST", "/admin/community/heat/posts/1/reach", map[string]any{"do": "auto"})

	page := admin.want(200, "", "GET", "/admin/community/heat/rules", nil)
	rules := page["defaults"].(map[string]any)
	if rules["mode"] != "watch" || len(rules["tiers"].([]any)) != 3 || rules["points"].(map[string]any)["comment"].(float64) != 3 {
		t.Fatalf("the defaults: %v", rules)
	}
	t.Cleanup(func() {
		rules["mode"], rules["window_days"] = "watch", 7
		admin.want(200, "", "PUT", "/admin/community/heat/rules", rules)
	})
	if rules["far_max"].(float64) != 2 || rules["hot_tab"] != true || rules["gamed_days"].(float64) != 30 {
		t.Fatalf("the defaults of reading further away: %v", rules)
	}
	// reading further away can be switched on; "试算" takes any switch
	rules["mode"] = "on"
	if saved := admin.want(200, "", "PUT", "/admin/community/heat/rules", rules); saved["mode"] != "on" {
		t.Fatalf("switched on: %v", saved)
	}
	rules["far_max"] = 4
	admin.want(422, "VALIDATION", "PUT", "/admin/community/heat/rules", rules)
	rules["far_max"] = 2
	try := admin.want(200, "", "POST", "/admin/community/heat/try", rules)
	if try["days"].(float64) != 30 || len(try["bands"].([]any)) != 6 || len(try["alts"].([]any)) != 3 {
		t.Fatalf("试算: %v", try)
	}
	rules["mode"] = "watch"
	rules["window_days"] = 99
	admin.want(422, "VALIDATION", "POST", "/admin/community/heat/try", rules)
	rules["window_days"] = 14
	saved := admin.want(200, "", "PUT", "/admin/community/heat/rules", rules)
	if saved["window_days"].(float64) != 14 {
		t.Fatalf("saved: %v", saved)
	}
	page = admin.want(200, "", "GET", "/admin/community/heat/rules", nil)
	if page["rules"].(map[string]any)["window_days"].(float64) != 14 || len(page["log"].([]any)) == 0 {
		t.Fatalf("after saving: %v", page)
	}
	rules["window_days"] = 7

	if out := admin.want(200, "", "POST", "/admin/community/heat/run", map[string]any{}); out["changed"] == nil {
		t.Fatalf("worked out now: %v", out)
	}
	list := admin.want(200, "", "GET", "/admin/community/heat/posts?tier=1&country=ph", nil)
	if list["posts"] == nil || list["rules"] == nil {
		t.Fatalf("the list: %v", list)
	}
	admin.want(422, "VALIDATION", "GET", "/admin/community/heat/posts?tier=9", nil)
	admin.want(422, "VALIDATION", "GET", "/admin/community/heat/posts?state=nowhere", nil)
	if list := admin.want(200, "", "GET", "/admin/community/heat/posts?state=wait", nil); list["waiting"] == nil {
		t.Fatalf("等放行: %v", list)
	}
	admin.want(404, "NOT_FOUND", "GET", "/admin/community/heat/posts/999999999", nil)
	admin.want(404, "NOT_FOUND", "POST", "/admin/community/heat/posts/999999999/reach", map[string]any{"do": "auto"})
	admin.want(422, "VALIDATION", "POST", "/admin/community/heat/posts/999999999/reach", map[string]any{"do": "hold"})

	// the writer's own
	anon.want(403, "PHONE_NOT_VERIFIED", "GET", "/customer/community/heat", nil)
	mine := ann.want(200, "", "GET", "/customer/community/heat", nil)
	if mine["on"] != true || len(mine["posts"].([]any)) != 0 || mine["days"].(float64) != 14 {
		t.Fatalf("my heat: %v", mine)
	}
	// a share is a mark like the others
	ann.want(200, "", "POST", "/posts/events", map[string]any{"events": []map[string]any{{"id": 1, "k": "share", "src": "plaza"}}})
}
