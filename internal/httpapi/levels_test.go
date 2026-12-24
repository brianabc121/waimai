package httpapi_test

import (
	"context"
	"fmt"
	"testing"
)

// 用户等级 over HTTP (docs/USER_LEVEL_DESIGN.md §14.4): the rules, "试算",
// "现在重算" and the customers are the platform's alone; what each thing is
// worth is answered to nobody else (DJ41).
func TestLevelsOverHTTP(t *testing.T) {
	anon, ann, admin := newClient(t), verifiedCustomer(t), adminClient(t)
	for _, path := range []string{"/admin/levels/rules", "/admin/levels/users", "/admin/levels/users/1"} {
		anon.want(401, "UNAUTHENTICATED", "GET", path, nil)
		ann.want(401, "UNAUTHENTICATED", "GET", path, nil)
	}
	for _, path := range []string{"/admin/levels/try", "/admin/levels/run", "/admin/levels/users/1/adjust", "/admin/levels/users/1/freeze",
		"/admin/levels/users/1/suspect-ok", "/admin/levels/users/1/spam", "/admin/levels/users/1/top"} {
		anon.want(401, "UNAUTHENTICATED", "POST", path, map[string]any{})
		ann.want(401, "UNAUTHENTICATED", "POST", path, map[string]any{})
	}
	anon.want(401, "UNAUTHENTICATED", "PUT", "/admin/levels/rules", map[string]any{})

	page := admin.want(200, "", "GET", "/admin/levels/rules", nil)
	rules := page["defaults"].(map[string]any)
	lv := rules["levels"].([]any)
	if rules["mode"] != "watch" || rules["hour"].(float64) != 4 || len(lv) != 9 || lv[1].(map[string]any)["min"].(float64) != 50 ||
		len(page["people"].([]any)) != 9 || len(page["acts"].([]any)) != len(rules["acts"].(map[string]any)) || page["next_run"] == nil {
		t.Fatalf("the defaults: %v", page)
	}
	t.Cleanup(func() {
		rules["hour"] = 4
		lv[1].(map[string]any)["min"] = 50
		admin.want(200, "", "PUT", "/admin/levels/rules", rules)
	})
	// rules that are not rules
	lv[1].(map[string]any)["min"] = 0
	admin.want(422, "VALIDATION", "PUT", "/admin/levels/rules", rules)
	admin.want(422, "VALIDATION", "POST", "/admin/levels/try", rules)
	lv[1].(map[string]any)["min"] = 60
	try := admin.want(200, "", "POST", "/admin/levels/try", rules)
	if len(try["now"].([]any)) != 9 || len(try["after"].([]any)) != 9 || try["people"] == nil {
		t.Fatalf("试算: %v", try)
	}
	// the hour of the day's run is the platform's
	rules["hour"] = 5
	saved := admin.want(200, "", "PUT", "/admin/levels/rules", rules)
	if saved["rules"].(map[string]any)["hour"].(float64) != 5 || len(saved["log"].([]any)) == 0 {
		t.Fatalf("saved: %v", saved)
	}
	// "现在重算" works out whoever waits: here nobody (what the tests before left is put aside)
	if _, err := a.DB.Exec(context.Background(), `DELETE FROM level_dirty`); err != nil {
		t.Fatal(err)
	}
	if out := admin.want(200, "", "POST", "/admin/levels/run", map[string]any{}); out["people"].(float64) != 0 || out["left"].(float64) != 0 {
		t.Fatalf("现在重算: %v", out)
	}

	// one customer: found, added to, frozen
	me := ann.want(200, "", "GET", "/customer/me", nil)
	id := fmt.Sprint(int64(me["id"].(float64)))
	admin.want(404, "NOT_FOUND", "GET", "/admin/levels/users/999999999", nil)
	admin.want(422, "VALIDATION", "GET", "/admin/levels/users?filter=nope", nil)
	admin.want(422, "VALIDATION", "POST", "/admin/levels/users/"+id+"/adjust", map[string]any{"points": 70})
	u := admin.want(200, "", "POST", "/admin/levels/users/"+id+"/adjust", map[string]any{"points": 70, "note": "测试"})
	if u["level"].(float64) != 2 || u["growth"].(float64) != 70 || len(u["records"].([]any)) != 1 {
		t.Fatalf("70 by the platform: %v", u)
	}
	u = admin.want(200, "", "POST", "/admin/levels/users/"+id+"/freeze", map[string]any{"days": -1, "reason": "测试"})
	if u["forever"] != true {
		t.Fatalf("frozen: %v", u)
	}
	list := admin.want(200, "", "GET", "/admin/levels/users?filter=frozen", nil)
	if len(list["users"].([]any)) == 0 {
		t.Fatalf("the frozen: %v", list)
	}
	admin.want(409, "INVALID_STATE", "POST", "/admin/levels/users/"+id+"/suspect-ok", map[string]any{})
	admin.want(409, "INVALID_STATE", "POST", "/admin/levels/users/"+id+"/top", map[string]any{"yes": true})
	admin.want(422, "VALIDATION", "POST", "/admin/levels/users/"+id+"/spam", map[string]any{"facts": []int64{}, "reason": "x"})
	u = admin.want(200, "", "GET", "/admin/levels/users/"+id, nil)
	if u["level"].(float64) != 2 || u["frozen_reason"] != "测试" {
		t.Fatalf("the customer: %v", u)
	}
}
