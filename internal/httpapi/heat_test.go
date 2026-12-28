package httpapi_test

import (
	"encoding/json"
	"fmt"
	"testing"
)

// The heat of posts in the plaza over HTTP (docs/PLAZA_RECO_DESIGN.md §7,
// §16): the platform's rules, "试算", list and its hand on a post need the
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
	if _, has := rules["mode"]; has || len(rules["tiers"].([]any)) != 3 || rules["points"].(map[string]any)["comment"].(float64) != 3 {
		t.Fatalf("the defaults: %v", rules)
	}
	// 热度 2.0: what the heat counts, and the table 周边 · 全国 · 各地 with
	// where each starts worked out every night
	if rules["window_days"].(float64) != 14 || rules["half_hours"].(float64) != 48 || rules["rank_min"].(float64) != 200 ||
		rules["points"].(map[string]any)["save"].(float64) != 2 || rules["points"].(map[string]any)["dislike"].(float64) != -2 {
		t.Fatalf("the defaults of the heat: %v", rules)
	}
	if first, last := rules["tiers"].([]any)[0].(map[string]any), rules["tiers"].([]any)[2].(map[string]any); first["scope"] != "km" || first["km"].(float64) != 300 ||
		first["auto"] != true || first["pct"].(float64) != 15 || first["floor"].(float64) != 30 || first["people"].(float64) != 10 ||
		last["scope"] != "world" || last["gate"] != "review" {
		t.Fatalf("the default tiers: %v", rules["tiers"])
	}
	if page["today"] == nil {
		t.Fatalf("where the tiers start today: %v", page)
	}
	var asItComes map[string]any
	raw, _ := json.Marshal(rules)
	_ = json.Unmarshal(raw, &asItComes)
	t.Cleanup(func() { admin.want(200, "", "PUT", "/admin/community/heat/rules", asItComes) })
	if rules["far_max"].(float64) != 2 || rules["hot_tab"] != true || rules["gamed_days"].(float64) != 30 {
		t.Fatalf("the defaults of reading further away: %v", rules)
	}
	// there is no switch over the rules: one sent along is not kept
	rules["mode"] = "off"
	if saved := admin.want(200, "", "PUT", "/admin/community/heat/rules", rules); saved["mode"] != nil {
		t.Fatalf("a switch was kept: %v", saved)
	}
	delete(rules, "mode")
	rules["far_max"] = 4
	admin.want(422, "VALIDATION", "PUT", "/admin/community/heat/rules", rules)
	rules["far_max"] = 2
	try := admin.want(200, "", "POST", "/admin/community/heat/try", rules)
	if try["days"].(float64) != 30 || len(try["bands"].([]any)) != 6 || len(try["alts"].([]any)) != 3 ||
		len(try["cuts"].([]any)) != 3 || try["up"].(float64) != 0 || try["down"].(float64) != 0 || len(try["moves"].([]any)) != 0 {
		t.Fatalf("试算, and the rules as they are saved move no post: %v", try)
	}
	rules["window_days"] = 99
	admin.want(422, "VALIDATION", "POST", "/admin/community/heat/try", rules)
	rules["window_days"] = 10
	saved := admin.want(200, "", "PUT", "/admin/community/heat/rules", rules)
	if saved["window_days"].(float64) != 10 {
		t.Fatalf("saved: %v", saved)
	}
	page = admin.want(200, "", "GET", "/admin/community/heat/rules", nil)
	if page["rules"].(map[string]any)["window_days"].(float64) != 10 || len(page["log"].([]any)) == 0 {
		t.Fatalf("after saving: %v", page)
	}
	// a tier says how far it reaches
	tiers := rules["tiers"]
	rules["tiers"] = []map[string]any{{"heat": 50, "km": 80, "gate": "auto"}}
	admin.want(422, "VALIDATION", "PUT", "/admin/community/heat/rules", rules)
	rules["tiers"] = []map[string]any{{"scope": "moon", "heat": 50, "gate": "auto"}}
	admin.want(422, "VALIDATION", "POST", "/admin/community/heat/try", rules)
	rules["tiers"] = tiers

	if out := admin.want(200, "", "POST", "/admin/community/heat/run", map[string]any{}); out["changed"] == nil || out["night"] == nil {
		t.Fatalf("worked out now: %v", out)
	}
	// and with it where the tiers start today, were the night yet to come
	if today := admin.want(200, "", "GET", "/admin/community/heat/rules", nil); today["night_at"] == nil || len(today["today"].([]any)) == 0 {
		t.Fatalf("today's numbers: %v", today)
	}
	list := admin.want(200, "", "GET", "/admin/community/heat/posts?tier=1&country=ph", nil)
	if list["posts"] == nil || list["rules"] == nil {
		t.Fatalf("the list: %v", list)
	}
	admin.want(422, "VALIDATION", "GET", "/admin/community/heat/posts?tier=9", nil)
	admin.want(422, "VALIDATION", "GET", "/admin/community/heat/posts?state=nowhere", nil)
	if list := admin.want(200, "", "GET", "/admin/community/heat/posts?state=back", nil); list["posts"] == nil {
		t.Fatalf("退回来的: %v", list)
	}
	if list := admin.want(200, "", "GET", "/admin/community/heat/posts?state=wait", nil); list["waiting"] == nil {
		t.Fatalf("等放行: %v", list)
	}
	admin.want(404, "NOT_FOUND", "GET", "/admin/community/heat/posts/999999999", nil)
	admin.want(404, "NOT_FOUND", "POST", "/admin/community/heat/posts/999999999/reach", map[string]any{"do": "auto"})
	admin.want(422, "VALIDATION", "POST", "/admin/community/heat/posts/999999999/reach", map[string]any{"do": "hold"})
	admin.want(422, "VALIDATION", "POST", "/admin/community/heat/posts/999999999/reach", map[string]any{"do": "manual", "scope": "moon", "days": 3})
	admin.want(404, "NOT_FOUND", "POST", "/admin/community/heat/posts/999999999/reach", map[string]any{"do": "manual", "scope": "world", "days": 3})

	// the third part (§6.5, §10): what a country sets apart, the numbers
	// that make the platform look, the posts it should look at, a city that
	// reads none from afar, the words that ask for likes
	newFixture(t).plazaCity(t, "TH") // a country with a city, also on a new database
	page = admin.want(200, "", "GET", "/admin/community/heat/rules", nil)
	if cs, ok := page["countries"].([]any); !ok || len(cs) == 0 {
		t.Fatalf("the countries with a city: %v", page["countries"])
	}
	if rules["surge_people"].(float64) != 20 || rules["surge_cold"].(float64) != 70 || rules["mutual_people"].(float64) != 5 || rules["mutual_share"].(float64) != 50 {
		t.Fatalf("the defaults of what makes the platform look: %v", rules)
	}
	// a country's own: its table, and its two ways across the border, open
	// unless switched off (RC15)
	rules["countries"] = map[string]any{"PH": map[string]any{"out_off": true, "tiers": []map[string]any{{"scope": "km", "heat": 50, "km": 80, "gate": "auto"}}}, "TH": map[string]any{}}
	rules["surge_people"] = 30
	saved = admin.want(200, "", "PUT", "/admin/community/heat/rules", rules)
	kept := saved["countries"].(map[string]any)
	ph, _ := kept["PH"].(map[string]any)
	if len(kept) != 1 || ph["out_off"] != true || ph["in_off"] != nil || len(ph["tiers"].([]any)) != 1 || saved["surge_people"].(float64) != 30 {
		t.Fatalf("a country's own, and one that sets nothing is not kept: %v", saved)
	}
	// as it was written: nothing of the platform's first tier in it
	if tier := ph["tiers"].([]any)[0].(map[string]any); tier["heat"].(float64) != 50 || tier["km"].(float64) != 80 || tier["auto"] != nil || tier["pct"] != nil || tier["floor"] != nil {
		t.Fatalf("the country's tier: %v", tier)
	}
	for _, bad := range []map[string]any{
		{"ph": map[string]any{"out_off": true}},
		{"PHL": map[string]any{"in_off": true}},
		{"PH": map[string]any{"tiers": []map[string]any{{"scope": "km", "heat": 0, "km": 80, "gate": "auto"}}}},
		{"PH": map[string]any{"tiers": []map[string]any{{"heat": 50, "km": 80, "gate": "auto"}}}},
	} {
		rules["countries"] = bad
		admin.want(422, "VALIDATION", "PUT", "/admin/community/heat/rules", rules)
	}
	rules["countries"] = map[string]any{}
	rules["surge_cold"] = 101
	admin.want(422, "VALIDATION", "PUT", "/admin/community/heat/rules", rules)
	rules["surge_people"], rules["surge_cold"] = 20, 70
	if saved := admin.want(200, "", "PUT", "/admin/community/heat/rules", rules); len(saved["countries"].(map[string]any)) != 0 {
		t.Fatalf("the countries taken off again: %v", saved)
	}
	if list := admin.want(200, "", "GET", "/admin/community/heat/posts?state=suspect", nil); list["suspect"] == nil || list["posts"] == nil {
		t.Fatalf("可疑: %v", list)
	}
	plazas := admin.want(200, "", "GET", "/admin/community/plazas", nil)["plazas"].([]any)
	if len(plazas) == 0 {
		t.Fatal("no city in the plaza")
	}
	city := plazas[0].(map[string]any)
	if city["heat_in"] != true {
		t.Fatalf("a city reads hot posts from afar unless told not to: %v", city)
	}
	cityPath := fmt.Sprintf("/admin/community/plazas/%d", int64(city["id"].(float64)))
	asIs := func(heatIn bool) map[string]any {
		return map[string]any{"name": city["name"], "names": city["names"], "open": city["open"], "slug": city["slug"], "heat_in": heatIn}
	}
	t.Cleanup(func() { admin.want(200, "", "PUT", cityPath, asIs(true)) })
	admin.want(200, "", "PUT", cityPath, asIs(false))
	for _, x := range admin.want(200, "", "GET", "/admin/community/plazas", nil)["plazas"].([]any) {
		if p := x.(map[string]any); p["id"] == city["id"] && (p["heat_in"] != false || p["name"] != city["name"] || p["slug"] != city["slug"]) {
			t.Fatalf("switched off, and nothing else of the city changed: %v", p)
		}
	}
	// saved without the switch, as the page did before it had one: it stays
	admin.want(200, "", "PUT", cityPath, map[string]any{"name": city["name"], "names": city["names"], "open": city["open"], "slug": city["slug"]})
	for _, x := range admin.want(200, "", "GET", "/admin/community/plazas", nil)["plazas"].([]any) {
		if p := x.(map[string]any); p["id"] == city["id"] && p["heat_in"] != false {
			t.Fatalf("the switch not sent stays as it was: %v", p)
		}
	}
	bait := uniq("点赞有礼")
	added := admin.want(200, "", "POST", "/admin/community/words", map[string]any{"words": bait, "kind": "heat", "rule": 3})
	t.Cleanup(func() {
		for _, x := range admin.want(200, "", "GET", "/admin/community/words?kind=heat", nil)["words"].([]any) {
			if w := x.(map[string]any); w["word"] == bait {
				admin.want(200, "", "DELETE", fmt.Sprintf("/admin/community/words/%d", int64(w["id"].(float64))), nil)
			}
		}
	})
	if added["added"].(float64) != 1 {
		t.Fatalf("a word that asks for likes: %v", added)
	}
	var found map[string]any
	for _, x := range admin.want(200, "", "GET", "/admin/community/words?kind=heat", nil)["words"].([]any) {
		if w := x.(map[string]any); w["word"] == bait {
			found = w
		}
	}
	if found == nil || found["kind"] != "heat" || found["rule"].(float64) != 0 {
		t.Fatalf("it breaks no rule: %v", found)
	}
	over := admin.want(200, "", "GET", "/admin/community/overview", nil)
	// always there (no switch says whether): how many are read past their
	// city and how many wait, whatever other tests left in the plaza
	if h, ok := over["heat"].(map[string]any); !ok || h["on"] != nil || h["far"] == nil || h["waiting"] == nil {
		t.Fatalf("the overview: %v", over["heat"])
	}
	if q := admin.want(200, "", "GET", "/admin/community/queue", nil); q["counts"].(map[string]any)["heat_wait"] == nil {
		t.Fatalf("the menu's number: %v", q["counts"])
	}

	// the writer's own
	anon.want(403, "PHONE_NOT_VERIFIED", "GET", "/customer/community/heat", nil)
	mine := ann.want(200, "", "GET", "/customer/community/heat", nil)
	if mine["on"] != nil || mine["far_ok"] != true || len(mine["posts"].([]any)) != 0 || mine["days"].(float64) != 10 || mine["half_hours"].(float64) != 48 {
		t.Fatalf("my heat: %v", mine)
	}
	// a share is a mark like the others
	ann.want(200, "", "POST", "/posts/events", map[string]any{"events": []map[string]any{{"id": 1, "k": "share", "src": "plaza"}}})
}
