package httpapi_test

import (
	"testing"
)

// The heat of posts in the plaza over HTTP (docs/PLAZA_HEAT_DESIGN.md
// §12.4): the platform's rules, "试算" and list need the platform's
// sign-in; a customer reads the heat of their own posts.
func TestHeatOverHTTP(t *testing.T) {
	anon, ann, admin := newClient(t), verifiedCustomer(t), adminClient(t)
	for _, path := range []string{"/admin/community/heat/rules", "/admin/community/heat/posts", "/admin/community/heat/posts/1"} {
		anon.want(401, "UNAUTHENTICATED", "GET", path, nil)
		ann.want(401, "UNAUTHENTICATED", "GET", path, nil)
	}
	anon.want(401, "UNAUTHENTICATED", "POST", "/admin/community/heat/try", map[string]any{})
	anon.want(401, "UNAUTHENTICATED", "POST", "/admin/community/heat/run", map[string]any{})
	anon.want(401, "UNAUTHENTICATED", "PUT", "/admin/community/heat/rules", map[string]any{})

	page := admin.want(200, "", "GET", "/admin/community/heat/rules", nil)
	rules := page["defaults"].(map[string]any)
	if rules["mode"] != "watch" || len(rules["tiers"].([]any)) != 3 || rules["points"].(map[string]any)["comment"].(float64) != 3 {
		t.Fatalf("the defaults: %v", rules)
	}
	t.Cleanup(func() {
		rules["mode"], rules["window_days"] = "watch", 7
		admin.want(200, "", "PUT", "/admin/community/heat/rules", rules)
	})
	// reading further away is not there yet; "试算" takes it
	rules["mode"] = "on"
	admin.want(422, "VALIDATION", "PUT", "/admin/community/heat/rules", rules)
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
	admin.want(404, "NOT_FOUND", "GET", "/admin/community/heat/posts/999999999", nil)

	// the writer's own
	anon.want(403, "PHONE_NOT_VERIFIED", "GET", "/customer/community/heat", nil)
	mine := ann.want(200, "", "GET", "/customer/community/heat", nil)
	if mine["on"] != true || len(mine["posts"].([]any)) != 0 || mine["days"].(float64) != 14 {
		t.Fatalf("my heat: %v", mine)
	}
	// a share is a mark like the others
	ann.want(200, "", "POST", "/posts/events", map[string]any{"events": []map[string]any{{"id": 1, "k": "share", "src": "plaza"}}})
}
