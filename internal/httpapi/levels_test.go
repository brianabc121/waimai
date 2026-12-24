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
		rules["hour"], rules["mode"], rules["coupons"] = 4, "watch", map[string]any{}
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
	// level coupons (DJ35) are set by country with the rules: Lv1 has none, a
	// minimum is no less than the amount; "试算" says what they would come to
	coupons := func(up, month [3]float64) map[string]any {
		row := func(x [3]float64) []any {
			out := make([]any, 9)
			for i := range out {
				out[i] = map[string]any{"value": 0, "min": 0}
			}
			if x[0] > 0 {
				out[int(x[0])-1] = map[string]any{"value": x[1], "min": x[2]}
			}
			return out
		}
		return map[string]any{"PH": map[string]any{"on": false, "days": 30, "up": row(up), "month": row(month)}}
	}
	if page["countries"] == nil || rules["coupons"] == nil {
		t.Fatalf("the countries coupons can be set for, and none set: %v", page)
	}
	rules["coupons"] = coupons([3]float64{1, 1000, 0}, [3]float64{})
	admin.want(422, "VALIDATION", "PUT", "/admin/levels/rules", rules)
	rules["coupons"] = coupons([3]float64{3, 2000, 1500}, [3]float64{})
	admin.want(422, "VALIDATION", "POST", "/admin/levels/try", rules)
	rules["coupons"] = coupons([3]float64{3, 2000, 20000}, [3]float64{5, 3000, 30000})
	try = admin.want(200, "", "POST", "/admin/levels/try", rules)
	if costs := try["coupons"].([]any); len(costs) != 1 || costs[0].(map[string]any)["country_code"] != "PH" || costs[0].(map[string]any)["on"] != false ||
		len(costs[0].(map[string]any)["month_by"].([]any)) != 9 {
		t.Fatalf("试算 of the coupons: %v", try["coupons"])
	}
	saved = admin.want(200, "", "PUT", "/admin/levels/rules", rules)
	if c := saved["rules"].(map[string]any)["coupons"].(map[string]any)["PH"].(map[string]any); c["on"] != false || c["days"].(float64) != 30 ||
		c["up"].([]any)[2].(map[string]any)["min"].(float64) != 20000 || c["month"].([]any)[4].(map[string]any)["value"].(float64) != 3000 {
		t.Fatalf("the coupons saved: %v", c)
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
	if u["level"].(float64) != 2 || u["frozen_reason"] != "测试" || u["coupons"] == nil || len(u["coupons"].([]any)) != 0 {
		t.Fatalf("the customer: %v", u)
	}

	// the customer's own page: theirs alone, and nothing of it while the switch is "只算不显示"
	for _, path := range []string{"/customer/level", "/customer/level/ladder"} {
		anon.want(403, "PHONE_NOT_VERIFIED", "GET", path, nil)
	}
	anon.want(403, "PHONE_NOT_VERIFIED", "PUT", "/customer/level/shown", map[string]any{"shown": false})
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", "/customer/level/seen", map[string]any{})
	if mine := ann.want(200, "", "GET", "/customer/level", nil); mine["on"] != false || mine["level"].(float64) != 0 || mine["growth"].(float64) != 0 {
		t.Fatalf("not shown yet: %v", mine)
	}
	if ladder := ann.want(200, "", "GET", "/customer/level/ladder", nil); ladder["on"] != false || len(ladder["steps"].([]any)) != 0 {
		t.Fatalf("no ladder yet: %v", ladder)
	}
	// how a level looks beside a name is anybody's to read, and nothing while levels are not shown
	if look := anon.want(200, "", "GET", "/levels/look", nil); look["on"] != false || len(look["colors"].([]any)) != 0 {
		t.Fatalf("no look yet: %v", look)
	}
	rules["mode"] = "on"
	admin.want(200, "", "PUT", "/admin/levels/rules", rules)
	if look := anon.want(200, "", "GET", "/levels/look", nil); look["on"] != true || len(look["colors"].([]any)) != 9 || len(look["frames"].([]any)) != 4 {
		t.Fatalf("the look: %v", look)
	}
	mine := ann.want(200, "", "GET", "/customer/level", nil)
	next := mine["next"].(map[string]any)
	// Lv2 at 60 here and 70 of the platform's: Lv3 asks for 200, 130 to go; frozen for good
	if mine["on"] != true || mine["level"].(float64) != 2 || mine["levels"].(float64) != 9 || mine["growth"].(float64) != 70 ||
		next["level"].(float64) != 3 || next["gap"].(float64) != 130 || mine["frozen"] != true || mine["keep"] != nil ||
		mine["shown"] != true || mine["cheer"].(float64) != 2 {
		t.Fatalf("the customer's page: %v", mine)
	}
	// 只写大概 (DJ41): no classes, no record, no worth of a thing
	for _, k := range []string{"score", "classes", "records", "acts", "suspect", "frozen_reason", "changes"} {
		if _, has := mine[k]; has {
			t.Fatalf("the customer's page says %q: %v", k, mine)
		}
	}
	ladder := ann.want(200, "", "GET", "/customer/level/ladder", nil)
	steps := ladder["steps"].([]any)
	if ladder["on"] != true || len(steps) != 9 || steps[1].(map[string]any)["min"].(float64) != 60 || steps[8].(map[string]any)["confirm"] != true ||
		ladder["acts"] != nil || ladder["hour"].(float64) != 5 {
		t.Fatalf("the ladder: %v", ladder)
	}
	// the Philippines' coupons are set and not on: the ladder has none, and the customer's page no gift
	if ladder["currency"] != "" || steps[2].(map[string]any)["up"] != nil || steps[4].(map[string]any)["month"] != nil || mine["gift"] != nil || mine["month"] != nil {
		t.Fatalf("no level coupons where they are not on: %v %v", ladder, mine)
	}
	if out := ann.want(200, "", "PUT", "/customer/level/shown", map[string]any{"shown": false}); out["shown"] != false || out["level"].(float64) != 2 {
		t.Fatalf("hidden from others: %v", out)
	}
	ann.want(200, "", "POST", "/customer/level/seen", map[string]any{})
	if mine = ann.want(200, "", "GET", "/customer/level?brief=1", nil); mine["cheer"].(float64) != 0 || mine["shown"] != false {
		t.Fatalf("the card was seen: %v", mine)
	}
}
