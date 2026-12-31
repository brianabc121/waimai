package httpapi_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

// 黄页 over HTTP (docs/YELLOW_PAGES_DESIGN.md §16.3): listing one, its page
// and the lists for anyone, its numbers for one signed in, 我的黄页, the
// platform's tab. The rules themselves are tested in internal/app/yp_test.go.
func TestYellowPagesOverHTTP(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	cc := fmt.Sprintf("Y%c", 'A'+rand.IntN(26))
	lat, lng := -60+rand.Float64()*30, -170+rand.Float64()*40
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET country_code=$2, province='P', city=$3, lat=$4, lng=$5, opened_at=now(),
		mall_listed=true, mall_hidden=false WHERE id=$1`, f.branchID, cc, uniq("City"), lat, lng); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO plaza_countries (country_code, merge_km) VALUES ($1, 0) ON CONFLICT (country_code) DO NOTHING`, cc); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM plaza_countries WHERE country_code=$1`, cc)
	})
	anon, owner, bob, admin := newClient(t), verifiedCustomer(t), verifiedCustomer(t), adminClient(t)
	me := func(c *client) map[string]any { return c.want(200, "", "GET", "/customer/me", nil) }
	for _, c := range []*client{owner, bob} {
		c.want(200, "", "POST", "/customer/community/join", map[string]any{"age_ok": true, "rules_ok": true})
		if _, err := a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '30 days' WHERE id=$1`, int64(me(c)["id"].(float64))); err != nil {
			t.Fatal(err)
		}
	}
	q := owner.want(200, "", "GET", "/customer/yp/quota?country="+cc, nil)
	if q["need_notes"] != true || q["max"].(float64) != 3 || q["mode"] != "open" || q["phone_max"].(float64) < 1 {
		t.Fatalf("the quota: %v", q)
	}
	cats := anon.want(200, "", "GET", "/yp/categories", nil)["categories"].([]any)
	if len(cats) != 12 {
		t.Fatalf("the categories: %d", len(cats))
	}
	in := map[string]any{"kind": "business", "own": true, "category": "movers", "name": "顺风搬家 " + uniq("m"), "tagline": "小搬大搬都接",
		"phones": []string{me(owner)["phone"].(string)}, "place_mode": "shop", "address": "Ayala Ave 1", "at": []float64{lat + 0.01, lng},
		"hours": map[string]any{"mode": "24h"}, "langs": []string{"zh"}, "not_same": true}
	owner.want(422, "YP_NOTES", "POST", "/customer/yp", in)
	in["notes_ok"] = true
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", "/customer/yp", in)
	key := uniq("k")
	e := owner.want(200, "", "POST", "/customer/yp", in, "Idempotency-Key", key)
	if again := owner.want(200, "", "POST", "/customer/yp", in, "Idempotency-Key", key); again["id"] != e["id"] || e["status"] != "live" {
		t.Fatalf("listed once: %v %v", e, again)
	}
	code := e["code"].(string)
	var plaza int64
	if err := a.DB.QueryRow(ctx, `SELECT plaza_id FROM yp_entries WHERE code=$1`, code).Scan(&plaza); err != nil {
		t.Fatal(err)
	}
	// its page and the lists for anyone, never its numbers
	page := anon.want(200, "", "GET", "/yp/entries/"+code, nil)
	if page["name"] != in["name"] || page["numbers"] != nil || page["phones"] != true {
		t.Fatalf("its page: %v", page)
	}
	list := anon.want(200, "", "GET", fmt.Sprintf("/yp/list?plaza=%d&cat=services&sort=rec", plaza), nil)["entries"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["code"] != code {
		t.Fatalf("the list: %v", list)
	}
	home := anon.want(200, "", "GET", fmt.Sprintf("/yp/home?plaza=%d", plaza), nil)
	if home["total"].(float64) != 1 || len(home["new"].([]any)) != 1 {
		t.Fatalf("the first page: %v", home)
	}
	found := anon.want(200, "", "GET", fmt.Sprintf("/yp/search?plaza=%d&q=%s", plaza, "顺风搬家"), nil)["entries"].([]any)
	if len(found) != 1 {
		t.Fatalf("search: %v", found)
	}
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", "/yp/entries/"+code+"/reveal", map[string]any{})
	nums := bob.want(200, "", "POST", "/yp/entries/"+code+"/reveal", map[string]any{})
	if len(nums["phones"].([]any)) != 1 || nums["left"].(float64) != 29 || nums["day"].(float64) != 30 {
		t.Fatalf("its numbers: %v", nums)
	}
	// recommended and talked about through its post
	pid := int64(e["post_id"].(float64))
	bob.want(200, "", "POST", fmt.Sprintf("/posts/%d/like", pid), map[string]any{"on": true})
	owner.want(409, "YP_OWN_REC", "POST", fmt.Sprintf("/posts/%d/like", pid), map[string]any{"on": true})
	// the same number again
	if own := owner.want(200, "", "POST", "/customer/yp/check", map[string]any{"phones": in["phones"], "country": "PH"})["entries"].([]any); len(own) != 1 || own[0].(map[string]any)["mine"] != true {
		t.Fatalf("their own: %v", own)
	}
	if same := bob.want(200, "", "POST", "/customer/yp/check", map[string]any{"phones": in["phones"], "country": "PH"})["entries"].([]any); len(same) != 1 {
		t.Fatalf("the same: %v", same)
	}
	mine := owner.want(200, "", "GET", "/customer/yp/mine", nil)["entries"].([]any)
	if len(mine) != 1 || mine[0].(map[string]any)["state"] != "live" || mine[0].(map[string]any)["recs"].(float64) != 1 {
		t.Fatalf("my directory: %v", mine)
	}
	in["tagline"] = "周末也搬"
	owner.want(200, "", "PUT", "/customer/yp/"+code, in)
	bob.want(404, "YP_NOT_FOUND", "PUT", "/customer/yp/"+code, in)
	owner.want(200, "", "PUT", "/customer/yp/"+code+"/pause", map[string]any{"on": true})
	if p := anon.want(200, "", "GET", "/yp/entries/"+code, nil); p["state"] != "folded" {
		t.Fatalf("paused: %v", p)
	}
	owner.want(200, "", "PUT", "/customer/yp/"+code+"/pause", map[string]any{"on": false})

	// the platform's tab and numbers
	tab := admin.want(200, "", "GET", "/admin/community/yp?tab=all&q="+code, nil)["entries"].([]any)
	if len(tab) != 1 {
		t.Fatalf("the platform's tab: %v", tab)
	}
	id := int64(tab[0].(map[string]any)["id"].(float64))
	admin.want(200, "", "PATCH", fmt.Sprintf("/admin/community/yp/%d", id), map[string]any{"verified": true})
	if one := admin.want(200, "", "GET", fmt.Sprintf("/admin/community/yp/%d", id), nil); one["verified"] != true || one["post"] == nil {
		t.Fatalf("one: %v", one)
	}
	// the platform's own (HY60, HY61): 常用电话 on the first page, an entry it lists
	if _, err := a.DB.Exec(ctx, `DELETE FROM yp_hotlines WHERE country_code=$1`, cc); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = a.DB.Exec(context.Background(), `DELETE FROM yp_hotlines WHERE country_code=$1`, cc) })
	admin.want(422, "VALIDATION", "POST", "/admin/community/yp-hotlines", map[string]any{"country": cc, "names": map[string]string{"en": "Police"}, "phone": "911"})
	hl := admin.want(200, "", "POST", "/admin/community/yp-hotlines", map[string]any{"country": cc, "names": map[string]string{"zh": "报警", "en": "Police"}, "phone": "911"})
	hid := int64(hl["id"].(float64))
	if h := anon.want(200, "", "GET", fmt.Sprintf("/yp/home?plaza=%d", plaza), nil)["hotlines"].([]any); len(h) != 1 || h[0].(map[string]any)["phone"] != "911" {
		t.Fatalf("常用电话 on the first page: %v", h)
	}
	admin.want(200, "", "PUT", fmt.Sprintf("/admin/community/yp-hotlines/%d", hid), map[string]any{"country": cc, "names": map[string]string{"zh": "报警急救"}, "phone": "911"})
	if h := admin.want(200, "", "POST", fmt.Sprintf("/admin/community/yp-hotlines/%d/check", hid), map[string]any{}); h["due"] == true {
		t.Fatalf("checked: %v", h)
	}
	if l := admin.want(200, "", "GET", "/admin/community/yp-hotlines?country="+cc, nil)["hotlines"].([]any); len(l) != 1 || l[0].(map[string]any)["names"].(map[string]any)["zh"] != "报警急救" {
		t.Fatalf("the platform's list: %v", l)
	}
	admin.want(200, "", "DELETE", fmt.Sprintf("/admin/community/yp-hotlines/%d", hid), nil)
	org := map[string]any{"kind": "org", "category": "embassy", "name": "测试国使馆 " + uniq("e"), "phones": []string{"+63 2 8231 1033"},
		"place_mode": "shop", "address": "Roxas Blvd 2330", "at": []float64{lat + 0.005, lng}, "hours": map[string]any{"mode": "24h"}, "langs": []string{"zh"}}
	pe := admin.want(200, "", "POST", "/admin/community/yp", org)
	peID := int64(pe["id"].(float64))
	if p := anon.want(200, "", "GET", "/yp/entries/"+pe["code"].(string), nil); p["by_platform"] != true || p["numbers"] == nil {
		t.Fatalf("the platform's entry: %v", p)
	}
	admin.want(200, "", "POST", fmt.Sprintf("/admin/community/yp/%d/confirm", peID), map[string]any{})
	org["tagline"] = "领事保护"
	admin.want(200, "", "PUT", fmt.Sprintf("/admin/community/yp/%d", peID), org)
	admin.want(403, "YP_NOT_PLATFORM", "PUT", fmt.Sprintf("/admin/community/yp/%d", id), org)
	if tab := admin.want(200, "", "GET", "/admin/community/yp?tab=platform&q="+pe["code"].(string), nil)["entries"].([]any); len(tab) != 1 ||
		tab[0].(map[string]any)["tagline"] != "领事保护" {
		t.Fatalf("the platform's tab: %v", tab)
	}
	admin.want(200, "", "DELETE", fmt.Sprintf("/admin/community/yp/%d?note=closed", peID), nil)
	anon.want(404, "YP_NOT_FOUND", "GET", "/yp/entries/"+pe["code"].(string), nil)

	rules := admin.want(200, "", "GET", "/admin/community/yp-rules", nil)
	saved := admin.want(200, "", "PUT", "/admin/community/yp-rules", map[string]any{"reveals_day": 40})
	if saved["reveals_day"].(float64) != 40 || saved["max_own"] != rules["max_own"] {
		t.Fatalf("the rules: %v", saved)
	}
	admin.want(200, "", "PUT", "/admin/community/yp-rules", map[string]any{"reveals_day": rules["reveals_day"]})
	admin.want(200, "", "PUT", "/admin/community/yp-countries", map[string]any{"country_code": cc, "mode": "view"})
	t.Cleanup(func() { _, _ = a.DB.Exec(context.Background(), `DELETE FROM yp_countries WHERE country_code=$1`, cc) })
	countries := admin.want(200, "", "GET", "/admin/community/yp-countries", nil)["countries"].([]any)
	seen := false
	for _, c := range countries {
		if c.(map[string]any)["code"] == cc && c.(map[string]any)["mode"] == "view" {
			seen = true
		}
	}
	if !seen {
		t.Fatalf("the countries: %v", countries)
	}
	// the plaza's bar asks which channels a country has: one to look at only
	// still shows, one put away does not
	bar := func() map[string]any {
		return anon.want(200, "", "GET", "/plaza/channels?country="+strings.ToLower(cc), nil)
	}
	if m := bar(); m["yp"] != true || m["homes"] != true || m["events"] != true || m["market"] == nil || m["jobs"] == nil || m["news"] == nil {
		t.Fatalf("the bar: %v", m)
	}
	admin.want(200, "", "PUT", "/admin/community/yp-countries", map[string]any{"country_code": cc, "mode": "off"})
	if m := bar(); m["yp"] != false || m["homes"] != true {
		t.Fatalf("with the directory put away: %v", m)
	}
	admin.want(200, "", "PUT", "/admin/community/yp-countries", map[string]any{"country_code": cc, "mode": "view"})
	if len(admin.want(200, "", "GET", "/admin/community/yp-categories", nil)["categories"].([]any)) < 12 {
		t.Fatal("the platform's categories")
	}
	if m := admin.want(200, "", "GET", "/admin/community/yp-store-map", nil)["map"].([]any); len(m) < 10 {
		t.Fatalf("the shops' map: %v", m)
	}
	admin.want(422, "YP_CATEGORY", "PUT", "/admin/community/yp-store-map", map[string]any{"source": "cat:drinks", "category": "food"})
	admin.want(200, "", "POST", fmt.Sprintf("/admin/community/yp/%d/block", id), map[string]any{"days": 7})
	owner.want(200, "", "DELETE", "/customer/yp/"+code, nil)
	anon.want(404, "YP_NOT_FOUND", "GET", "/yp/entries/"+code, nil)
}

// A store's entries over HTTP (docs/YELLOW_PAGES_DESIGN.md §11): its own,
// kept from the shop, what it adds, one more of the same shop, switched
// off, deleted, claiming one someone else listed of it; the marks of a
// page; the kitchen, who does not write the store's posts, has no hand on
// them. The rules are tested in internal/app/yp_store_test.go.
func TestStoreYellowPagesOverHTTP(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	cc := fmt.Sprintf("Y%c", 'A'+rand.IntN(26))
	lat, lng := -60+rand.Float64()*30, -170+rand.Float64()*40
	phone := fmt.Sprintf("+63966%07d", rand.IntN(1e7))
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET country_code=$2, province='P', city=$3, lat=$4, lng=$5, opened_at=now(),
		mall_listed=true, mall_hidden=false, business_type='tea', phone=$6, name=$7 WHERE id=$1`,
		f.branchID, cc, uniq("City"), lat, lng, phone, "茶语时光 "+uniq("t")); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO plaza_countries (country_code, merge_km) VALUES ($1, 0) ON CONFLICT (country_code) DO NOTHING`, cc); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM plaza_countries WHERE country_code=$1`, cc)
	})
	owner, kitchen, anon, bob := login(t, f.owner), login(t, f.kitchen), newClient(t), verifiedCustomer(t)
	b := fmt.Sprintf("/merchant/branches/%d/yp", f.branchID)
	kitchen.want(403, "FORBIDDEN", "GET", b, nil)
	anon.want(401, "UNAUTHENTICATED", "GET", b, nil)
	page := owner.want(200, "", "GET", b, nil)
	entries := page["entries"].([]any)
	if len(entries) != 1 || page["open"] != true || page["extras_max"].(float64) != 3 {
		t.Fatalf("the store's page: %v", page)
	}
	own := entries[0].(map[string]any)
	code := own["code"].(string)
	brand := own["brand_id"].(float64)
	if own["auto"] != true || own["category"] != "tea-coffee" || own["week"] == nil {
		t.Fatalf("its own entry: %v", own)
	}
	if p := anon.want(200, "", "GET", "/yp/entries/"+code, nil); p["store"] == "" || p["state"] != "live" {
		t.Fatalf("its page: %v", p)
	}
	set := map[string]any{"category": "tea-coffee", "tagline": "手作奶茶，现煮珍珠", "langs": []string{"zh", "en"}}
	kitchen.want(403, "FORBIDDEN", "PUT", b+"/"+code, set)
	owner.want(200, "", "PUT", b+"/"+strings.ToLower(code), set)
	if p := anon.want(200, "", "GET", "/yp/entries/"+code, nil); p["tagline"] != "手作奶茶，现煮珍珠" {
		t.Fatalf("after the store's words: %v", p)
	}
	// one more of the same shop, once a press
	in := map[string]any{"brand_id": brand, "name": "茶语甜品", "category": "bakery"}
	key := uniq("k")
	ex := owner.want(200, "", "POST", b, in, "Idempotency-Key", key)
	if again := owner.want(200, "", "POST", b, in, "Idempotency-Key", key); again["code"] != ex["code"] || ex["status"] != "live" {
		t.Fatalf("listed once: %v %v", ex, again)
	}
	owner.want(409, "YP_STORE_SAME_CATEGORY", "POST", b, in, "Idempotency-Key", uniq("k"))
	owner.want(200, "", "PUT", b+"/"+ex["code"].(string)+"/pause", map[string]any{"off": true})
	if p := anon.want(200, "", "GET", "/yp/entries/"+ex["code"].(string), nil); p["state"] != "folded" {
		t.Fatalf("switched off: %v", p)
	}
	owner.want(409, "YP_STORE_OWN", "DELETE", b+"/"+code, nil)
	owner.want(200, "", "DELETE", b+"/"+ex["code"].(string), nil)
	anon.want(404, "YP_NOT_FOUND", "GET", "/yp/entries/"+ex["code"].(string), nil)

	// someone listed the shop: the store claims it
	bob.want(200, "", "POST", "/customer/community/join", map[string]any{"age_ok": true, "rules_ok": true})
	if _, err := a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '30 days' WHERE phone=$1`, bob.want(200, "", "GET", "/customer/me", nil)["phone"]); err != nil {
		t.Fatal(err)
	}
	rec := bob.want(200, "", "POST", "/customer/yp", map[string]any{"kind": "business", "own": false, "category": "tea-coffee",
		"name": "街角奶茶店 " + uniq("r"), "phones": []string{phone}, "place_mode": "shop", "address": "Ayala Ave 3",
		"at": []float64{lat + 0.02, lng}, "hours": map[string]any{"mode": "24h"}, "notes_ok": true, "not_same": true}, "Idempotency-Key", uniq("k"))
	list := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/yp-claimable?brand=%d", f.branchID, int64(brand)), nil)["entries"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["code"] != rec["code"] || list[0].(map[string]any)["why"] != "phone" {
		t.Fatalf("what it may claim: %v", list)
	}
	kitchen.want(403, "FORBIDDEN", "POST", fmt.Sprintf("/merchant/branches/%d/yp-claim", f.branchID), map[string]any{"brand_id": brand, "code": rec["code"]})
	got := owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/yp-claim", f.branchID), map[string]any{"brand_id": brand, "code": rec["code"]})
	if got["code"] != code {
		t.Fatalf("made one with: %v", got)
	}
	if e := anon.want(404, "YP_MERGED", "GET", "/yp/entries/"+rec["code"].(string), nil); e["error"].(map[string]any)["details"].(map[string]any)["code"] != code {
		t.Fatalf("the other's link: %v", e)
	}
	// the marks of a page, from anyone; one of nothing goes without a word
	anon.want(200, "", "POST", "/yp/entries/"+code+"/hit", map[string]any{"k": "nav", "device": uniq("dev")})
	bob.want(200, "", "POST", "/yp/entries/"+code+"/hit", map[string]any{"k": "ask"})
	bob.want(200, "", "POST", "/yp/entries/"+code+"/hit", map[string]any{"k": "what"})
	week := owner.want(200, "", "GET", b, nil)["entries"].([]any)[0].(map[string]any)["week"].(map[string]any)
	if week["navs"].(float64) != 1 || week["asks"].(float64) != 1 {
		t.Fatalf("what it brought: %v", week)
	}
	// what people say is wrong with it: a number on the menu, set aside, 还在营业
	bob.want(200, "", "POST", "/yp/entries/"+code+"/flag", map[string]any{"reason": "wrong_hours", "hours": map[string]any{"mode": "24h"}})
	badge := fmt.Sprintf("/merchant/branches/%d/badges?parts=yp", f.branchID)
	if n := kitchen.want(200, "", "GET", badge, nil); n["yp"] != nil {
		t.Fatalf("the kitchen's menu: %v", n)
	}
	if n := owner.want(200, "", "GET", badge, nil); n["yp"] != 1.0 {
		t.Fatalf("the menu's number: %v", n)
	}
	flags := owner.want(200, "", "GET", b, nil)["entries"].([]any)[0].(map[string]any)["flags"].(map[string]any)["open"].([]any)
	if len(flags) != 1 {
		t.Fatalf("what they said: %v", flags)
	}
	fid := int64(flags[0].(map[string]any)["id"].(float64))
	kitchen.want(403, "FORBIDDEN", "PUT", fmt.Sprintf("%s/%s/flags/%d", b, code, fid), map[string]any{})
	owner.want(200, "", "PUT", fmt.Sprintf("%s/%s/flags/%d", b, code, fid), map[string]any{})
	owner.want(200, "", "PUT", b+"/"+code+"/confirm", map[string]any{})
	if n := owner.want(200, "", "GET", badge, nil); n["yp"] != 0.0 {
		t.Fatalf("answered: %v", n)
	}
}

// Keeping them true over HTTP (docs/YELLOW_PAGES_DESIGN.md §22.4): 报错 and
// its keeper taking in a better address, 还在营业, its owner claiming it
// with a code, an appeal the platform refuses, a private number hidden and
// shown again. The rules are tested in internal/app/yp_upkeep_test.go.
func TestYpUpkeepOverHTTP(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	cc := fmt.Sprintf("Y%c", 'A'+rand.IntN(26))
	lat, lng := -60+rand.Float64()*30, -170+rand.Float64()*40
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET country_code=$2, province='P', city=$3, lat=$4, lng=$5, opened_at=now(),
		mall_listed=true, mall_hidden=false WHERE id=$1`, f.branchID, cc, uniq("City"), lat, lng); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO plaza_countries (country_code, merge_km) VALUES ($1, 0) ON CONFLICT (country_code) DO NOTHING`, cc); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM plaza_countries WHERE country_code=$1`, cc)
	})
	anon, adder, boss, carol, admin := newClient(t), verifiedCustomer(t), verifiedCustomer(t), verifiedCustomer(t), adminClient(t)
	for _, c := range []*client{adder, boss, carol} {
		c.want(200, "", "POST", "/customer/community/join", map[string]any{"age_ok": true, "rules_ok": true})
		if _, err := a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '30 days' WHERE phone=$1`, c.want(200, "", "GET", "/customer/me", nil)["phone"]); err != nil {
			t.Fatal(err)
		}
	}
	num := fmt.Sprintf("+63977%07d", rand.IntN(1e7))
	e := adder.want(200, "", "POST", "/customer/yp", map[string]any{"kind": "business", "own": false, "category": "movers",
		"name": "快手搬家 " + uniq("m"), "phones": []string{num}, "place_mode": "shop", "address": "Ayala Ave 1",
		"at": []float64{lat + 0.01, lng}, "hours": map[string]any{"mode": "24h"}, "notes_ok": true, "not_same": true}, "Idempotency-Key", uniq("k"))
	code := e["code"].(string)
	flag := map[string]any{"reason": "wrong_address", "address": "Ayala Ave 3"}
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", "/yp/entries/"+code+"/flag", flag)
	carol.want(200, "", "POST", "/yp/entries/"+code+"/flag", flag)
	carol.want(409, "YP_FLAGGED", "POST", "/yp/entries/"+code+"/flag", flag)
	adder.want(403, "YP_OWN_FLAG", "POST", "/yp/entries/"+code+"/flag", flag)
	carol.want(404, "YP_NOT_FOUND", "GET", "/customer/yp/"+code+"/flags", nil)
	open := adder.want(200, "", "GET", "/customer/yp/"+code+"/flags", nil)["open"].([]any)
	if len(open) != 1 {
		t.Fatalf("what they said: %v", open)
	}
	adder.want(200, "", "PUT", fmt.Sprintf("/customer/yp/%s/flags/%d", code, int64(open[0].(map[string]any)["id"].(float64))), map[string]any{"adopt": true})
	if p := anon.want(200, "", "GET", "/yp/entries/"+code, nil); p["address"] != "Ayala Ave 3" {
		t.Fatalf("taken in: %v", p)
	}
	adder.want(200, "", "PUT", "/customer/yp/"+code+"/confirm", map[string]any{})
	// its owner claims it with the code texted to its number
	page := boss.want(200, "", "GET", "/yp/entries/"+code, nil)
	if page["claim"] != true || len(page["masked"].([]any)) != 1 {
		t.Fatalf("to claim: %v", page)
	}
	sent := boss.want(200, "", "POST", "/yp/entries/"+code+"/claim-code", map[string]any{"phone": 0})
	if sent["dev_code"] == nil {
		t.Skip("codes are not echoed here")
	}
	boss.want(422, "OTP_INVALID", "POST", "/yp/entries/"+code+"/claim", map[string]any{"role": "owner", "phone": 0, "code": "000000x"})
	boss.want(200, "", "POST", "/yp/entries/"+code+"/claim", map[string]any{"role": "owner", "phone": 0, "code": sent["dev_code"]})
	if mine := boss.want(200, "", "GET", "/customer/yp/mine", nil)["entries"].([]any); len(mine) != 1 || mine[0].(map[string]any)["code"] != code {
		t.Fatalf("theirs: %v", mine)
	}
	// someone says it is theirs: the platform refuses, saying why
	carol.want(200, "", "POST", "/yp/entries/"+code+"/claim-ask", map[string]any{"kind": "appeal", "role": "owner", "note": "营业执照发给客服了"})
	carol.want(409, "YP_CLAIM_PENDING", "POST", "/yp/entries/"+code+"/claim-ask", map[string]any{"kind": "appeal", "role": "owner"})
	var claim int64
	for _, c := range admin.want(200, "", "GET", "/admin/community/yp-claims", nil)["claims"].([]any) {
		if c.(map[string]any)["entry"].(map[string]any)["code"] == code {
			claim = int64(c.(map[string]any)["id"].(float64))
		}
	}
	if claim == 0 {
		t.Fatal("认领申请")
	}
	admin.want(422, "VALIDATION", "POST", fmt.Sprintf("/admin/community/yp-claims/%d", claim), map[string]any{"yes": false})
	admin.want(200, "", "POST", fmt.Sprintf("/admin/community/yp-claims/%d", claim), map[string]any{"yes": false, "why": "照片看不出是这家店"})
	// one whose private number it is: hidden at once, shown again
	if _, err := a.DB.Exec(ctx, `UPDATE phone_verifications SET created_at = created_at - interval '2 minutes' WHERE phone=$1`, num); err != nil {
		t.Fatal(err)
	}
	boss.want(403, "YP_OWN_FLAG", "POST", "/yp/entries/"+code+"/number-code", map[string]any{"phone": 0})
	sent = carol.want(200, "", "POST", "/yp/entries/"+code+"/number-code", map[string]any{"phone": 0})
	carol.want(200, "", "POST", "/yp/entries/"+code+"/number", map[string]any{"phone": 0, "code": sent["dev_code"]})
	if p := anon.want(200, "", "GET", "/yp/entries/"+code, nil); p["numbers_held"] != true || p["phones"] == true {
		t.Fatalf("号码核对中: %v", p)
	}
	tab := admin.want(200, "", "GET", "/admin/community/yp?tab=all&q="+code, nil)
	if tab["numbers"].(float64) < 1 {
		t.Fatalf("the tabs' numbers: %v", tab)
	}
	var nid int64
	for _, c := range admin.want(200, "", "GET", "/admin/community/yp-numbers", nil)["complaints"].([]any) {
		if c.(map[string]any)["entry"].(map[string]any)["code"] == code {
			nid = int64(c.(map[string]any)["id"].(float64))
		}
	}
	admin.want(200, "", "POST", fmt.Sprintf("/admin/community/yp-numbers/%d", nid), map[string]any{"yes": false, "why": "这是店里的电话"})
	if p := anon.want(200, "", "GET", "/yp/entries/"+code, nil); p["numbers_held"] == true || p["phones"] != true {
		t.Fatalf("shown again: %v", p)
	}
}

// 站内咨询 over HTTP (§22.5): the first message opens it, both sides read
// and write it, the inbox lists it, a report and a block, someone else
// reads nothing. The rules are in internal/app/yp_ask_test.go.
func TestYpAskOverHTTP(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	cc := fmt.Sprintf("Y%c", 'A'+rand.IntN(26))
	lat, lng := -60+rand.Float64()*30, -170+rand.Float64()*40
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET country_code=$2, province='P', city=$3, lat=$4, lng=$5, opened_at=now(),
		mall_listed=true, mall_hidden=false WHERE id=$1`, f.branchID, cc, uniq("City"), lat, lng); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO plaza_countries (country_code, merge_km) VALUES ($1, 0) ON CONFLICT (country_code) DO NOTHING`, cc); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM plaza_countries WHERE country_code=$1`, cc)
	})
	anon, keeper, bob, eve := newClient(t), verifiedCustomer(t), verifiedCustomer(t), verifiedCustomer(t)
	for _, c := range []*client{keeper, bob, eve} {
		c.want(200, "", "POST", "/customer/community/join", map[string]any{"age_ok": true, "rules_ok": true})
		if _, err := a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '30 days' WHERE phone=$1`, c.want(200, "", "GET", "/customer/me", nil)["phone"]); err != nil {
			t.Fatal(err)
		}
	}
	e := keeper.want(200, "", "POST", "/customer/yp", map[string]any{"kind": "business", "own": true, "category": "movers",
		"name": "顺风搬家 " + uniq("m"), "phones": []string{fmt.Sprintf("+63977%07d", rand.IntN(1e7))}, "place_mode": "shop", "address": "Ayala Ave 1",
		"at": []float64{lat + 0.01, lng}, "hours": map[string]any{"mode": "24h"}, "notes_ok": true, "not_same": true}, "Idempotency-Key", uniq("k"))
	code := e["code"].(string)
	if page := bob.want(200, "", "GET", "/yp/entries/"+code, nil); page["ask"] != true || page["ask_id"] != nil {
		t.Fatalf("its page: %v", page)
	}
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", "/yp/entries/"+code+"/ask", map[string]any{"body": "你好"})
	bob.want(422, "LINK_BLOCKED", "POST", "/yp/entries/"+code+"/ask", map[string]any{"body": "看 https://bit.ly/x"})
	id := int64(bob.want(200, "", "POST", "/yp/entries/"+strings.ToLower(code)+"/ask", map[string]any{"body": "周六能搬吗", "client_id": "a1"})["id"].(float64))
	if page := bob.want(200, "", "GET", "/yp/entries/"+code, nil); int64(page["ask_id"].(float64)) != id {
		t.Fatalf("the page opens it again: %v", page["ask_id"])
	}
	at := fmt.Sprintf("/customer/yp-asks/%d", id)
	kv := keeper.want(200, "", "GET", at, nil)
	if kv["side"] != "keeper" || kv["entry"].(map[string]any)["code"] != code || len(kv["messages"].([]any)) != 1 {
		t.Fatalf("the keeper's side: %v", kv)
	}
	inbox := func(c *client) map[string]any {
		for _, r := range c.want(200, "", "GET", "/customer/inbox", nil)["rows"].([]any) {
			if row := r.(map[string]any); row["kind"] == "yp" && int64(row["id"].(float64)) == id {
				return row
			}
		}
		return nil
	}
	if row := inbox(keeper); row == nil || row["unread"].(float64) != 1 || row["yp"].(map[string]any)["code"] != code {
		t.Fatalf("the keeper's inbox: %v", row)
	}
	keeper.want(200, "", "POST", at+"/read", nil)
	if row := inbox(keeper); row == nil || row["unread"].(float64) != 0 {
		t.Fatalf("read: %v", row)
	}
	sent := keeper.want(200, "", "POST", at+"/messages", map[string]any{"body": "可以，先付定金 300", "client_id": "k1"})
	keeper.want(200, "", "POST", at+"/typing", nil)
	bv := bob.want(200, "", "GET", at, nil)
	if bv["side"] != "asker" || len(bv["messages"].([]any)) < 2 {
		t.Fatalf("the asker's side: %v", bv)
	}
	eve.want(404, "DEAL_NOT_FOUND", "GET", at, nil)
	eve.want(404, "DEAL_NOT_FOUND", "POST", at+"/messages", map[string]any{"body": "我也来"})
	bob.want(200, "", "POST", at+"/report", map[string]any{"message_id": sent["id"], "reason": "scam"})
	keeper.want(200, "", "POST", at+"/block", map[string]any{"on": true})
	bob.want(409, "DEAL_BLOCKED", "POST", at+"/messages", map[string]any{"body": "还在吗"})
	keeper.want(200, "", "POST", at+"/block", map[string]any{"on": false})
	bob.want(200, "", "POST", at+"/messages", map[string]any{"body": "那周日呢"})
}
