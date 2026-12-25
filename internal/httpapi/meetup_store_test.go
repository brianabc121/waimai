package httpapi_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"
)

// A store's meetups over HTTP (docs/MEETUP_DESIGN.md §9): starting one from
// the back office, its list and page, those going, editing it, what it
// brought, calling it off; the kitchen, who does not write the store's
// posts, has no hand on them. The rules are tested in
// internal/app/meetup_store_test.go.
func TestStoreMeetupsOverHTTP(t *testing.T) {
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
	owner, kitchen, anon, bob := login(t, f.owner), login(t, f.kitchen), newClient(t), verifiedCustomer(t)
	bob.want(200, "", "POST", "/customer/community/join", map[string]any{"age_ok": true, "rules_ok": true})
	b := fmt.Sprintf("/merchant/branches/%d/meetups", f.branchID)
	// what the form may hang on one: the brand's coupons, classes' sessions, group orders, its fans' group
	picks := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/meetup-picks", f.branchID), nil)
	if picks["brand_id"].(float64) == 0 || picks["batches"] == nil || picks["classes"] == nil || picks["runs"] == nil {
		t.Fatalf("picks: %v", picks)
	}
	kitchen.want(403, "FORBIDDEN", "GET", fmt.Sprintf("/merchant/branches/%d/meetup-picks", f.branchID), nil)

	in := map[string]any{"title": "周六试吃新品", "intro": "店里请大家尝新茶", "category": "store",
		"starts_at": time.Now().Add(30 * time.Hour).Format(time.RFC3339), "minutes": 90, "max_people": 10, "fee_kind": "free",
		"items": []int64{f.itemID}, "to_feed": true, "words": "周六来店里", "notes_ok": true}
	kitchen.want(403, "FORBIDDEN", "POST", b, in, "Idempotency-Key", uniq("k"))
	anon.want(401, "UNAUTHENTICATED", "GET", b, nil)
	key := uniq("k")
	m := owner.want(200, "", "POST", b, in, "Idempotency-Key", key)
	if again := owner.want(200, "", "POST", b, in, "Idempotency-Key", key); again["id"] != m["id"] || m["status"] != "open" {
		t.Fatalf("started once: %v %v", m, again)
	}
	in["title"] = "周末全场满100减20"
	owner.want(422, "MEETUP_PROMO", "POST", b, in, "Idempotency-Key", uniq("k"))
	code, mid := m["code"].(string), int64(m["id"].(float64))
	u := fmt.Sprintf("%s/%d", b, mid)

	// for customers: the brand's, with its goods
	page := anon.want(200, "", "GET", "/meetups/"+code, nil)
	if page["host_kind"] != "brand" || page["going"].(float64) != 0 || len(page["items"].([]any)) != 1 || page["item_ids"] != nil {
		t.Fatalf("its page: %v", page)
	}
	if j := bob.want(200, "", "POST", fmt.Sprintf("/customer/meetups/%d/join", mid), map[string]any{}); j["status"] != "going" {
		t.Fatalf("bob signs up: %v", j)
	}
	// for the store: its list, its page, those going
	list := owner.want(200, "", "GET", b+"?tab=open", nil)["meetups"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["mine"] != "host" || list[0].(map[string]any)["going"].(float64) != 1 {
		t.Fatalf("the store's list: %v", list)
	}
	owner.want(422, "VALIDATION", "GET", b+"?tab=mine", nil)
	mine := owner.want(200, "", "GET", u, nil)
	if mine["mine"] != "host" || len(mine["item_ids"].([]any)) != 1 {
		t.Fatalf("the store's page: %v", mine)
	}
	people := owner.want(200, "", "GET", u+"/people", nil)["people"].([]any)
	if len(people) != 1 || people[0].(map[string]any)["customer_id"] != nil {
		t.Fatalf("those going, no customer's id: %v", people)
	}
	kitchen.want(403, "FORBIDDEN", "GET", u+"/people", nil)
	// edited; what it brought; the dot of meetups held here
	in["title"] = "周六试吃新品（改）"
	owner.want(200, "", "PUT", u, in)
	if p := anon.want(200, "", "GET", "/meetups/"+code, nil); p["title"] != "周六试吃新品（改）" {
		t.Fatalf("edited: %v", p["title"])
	}
	if st := owner.want(200, "", "GET", u+"/stats", nil); st["going"].(float64) != 1 || st["arrived"].(float64) != 0 {
		t.Fatalf("what it brought: %v", st)
	}
	if n := owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/badges?parts=meetups", f.branchID), nil); n["meetups"].(float64) != 0 {
		t.Fatalf("the dot: %v", n)
	}
	owner.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/meetup-seen", f.branchID), map[string]any{})
	// check-in is off unless the store turns it on (HZ69)
	owner.want(409, "MEETUP_CHECKIN_OFF", "GET", u+"/checkin-code", nil)
	kitchen.want(403, "FORBIDDEN", "PUT", u+"/checkin-on", map[string]any{"on": true})
	owner.want(200, "", "PUT", u+"/checkin-on", map[string]any{"on": true})
	if p := anon.want(200, "", "GET", "/meetups/"+code, nil); p["checkin"] != true {
		t.Fatalf("check-in turned on: %v", p["checkin"])
	}
	owner.want(409, "MEETUP_CHECKIN_SHUT", "GET", u+"/checkin-code", nil)
	// called off: bob is told, the cancelled tab has it
	owner.want(422, "VALIDATION", "POST", u+"/cancel", map[string]any{"note": ""})
	owner.want(200, "", "POST", u+"/cancel", map[string]any{"note": "设备坏了"})
	if l := owner.want(200, "", "GET", b+"?tab=cancelled", nil)["meetups"].([]any); len(l) != 1 {
		t.Fatalf("the cancelled tab: %v", l)
	}
	if p := bob.want(200, "", "GET", "/meetups/"+code, nil); p["phase"] != "cancelled" {
		t.Fatalf("its page: %v", p["phase"])
	}
}

// A store's meetup's group over HTTP (docs/MEETUP_GROUP_DESIGN.md HZ89): the
// form opens it, asking the store; one who wants to come asks, the store
// lets them in from the meetup's page; the group is on the store's 客户消息
// marked as the meetup's; the kitchen has no hand on it; turned off, it is
// gone. The rules are tested in internal/app/meetup_group_store_test.go.
func TestStoreMeetupGroupOverHTTP(t *testing.T) {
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
	owner, kitchen, bob := login(t, f.owner), login(t, f.kitchen), verifiedCustomer(t)
	bob.want(200, "", "POST", "/customer/community/join", map[string]any{"age_ok": true, "rules_ok": true})
	bobID := int64(bob.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	if _, err := a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '30 days' WHERE id=$1`, bobID); err != nil {
		t.Fatal(err)
	}
	b := fmt.Sprintf("/merchant/branches/%d/meetups", f.branchID)
	m := owner.want(200, "", "POST", b, map[string]any{"title": "周六试吃新品", "intro": "店里请大家尝新茶", "category": "store",
		"starts_at": time.Now().Add(30 * time.Hour).Format(time.RFC3339), "minutes": 90, "max_people": 10, "fee_kind": "free",
		"to_feed": false, "notes_ok": true, "group": true, "group_ask": true, "group_hours": 12}, "Idempotency-Key", uniq("k"))
	code, mid := m["code"].(string), int64(m["id"].(float64))
	u := fmt.Sprintf("%s/%d", b, mid)
	if p := owner.want(200, "", "GET", u, nil); p["group_on"] != true || p["group_ask"] != true || p["group_hours"].(float64) != 12 {
		t.Fatalf("opened by the form, asking the store, 12 hours: %v %v %v", p["group_on"], p["group_ask"], p["group_hours"])
	}
	kitchen.want(403, "FORBIDDEN", "GET", u+"/group/people", nil)
	kitchen.want(403, "FORBIDDEN", "POST", u+"/group", map[string]any{"on": false})
	owner.want(422, "VALIDATION", "POST", u+"/group", map[string]any{"on": true, "ask": true, "hours": 5})

	// bob asks; the store lets him in from the meetup's page
	if j := bob.want(200, "", "POST", fmt.Sprintf("/customer/meetups/%d/group/join", mid), map[string]any{"note": "能带朋友吗"}); j["asked"] != true {
		t.Fatalf("bob asks: %v", j)
	}
	asks := owner.want(200, "", "GET", u+"/group/asks", nil)["asks"].([]any)
	if len(asks) != 1 || asks[0].(map[string]any)["note"] != "能带朋友吗" {
		t.Fatalf("the store's list of those asking: %v", asks)
	}
	rid := int64(asks[0].(map[string]any)["id"].(float64))
	owner.want(422, "VALIDATION", "POST", fmt.Sprintf("%s/group/asks/%d/maybe", u, rid), map[string]any{})
	kitchen.want(403, "FORBIDDEN", "POST", fmt.Sprintf("%s/group/asks/%d/approve", u, rid), map[string]any{})
	owner.want(200, "", "POST", fmt.Sprintf("%s/group/asks/%d/approve", u, rid), map[string]any{}, "Idempotency-Key", uniq("k"))
	p := bob.want(200, "", "GET", "/meetups/"+code, nil)
	if p["my_group"] != "pre" || p["group_until"] == nil || p["group_id"] == nil {
		t.Fatalf("bob let in, on his time: %v %v", p["my_group"], p["group_until"])
	}
	gid := int64(p["group_id"].(float64))
	if pp := owner.want(200, "", "GET", u+"/group/people", nil); pp["group_id"].(float64) != float64(gid) || len(pp["pre"].([]any)) != 1 || pp["asks"].(float64) != 0 {
		t.Fatalf("the store's list of its group: %v", pp)
	}
	// bob's page of it: the meetup's bar, no code or gift of the brand's
	v := bob.want(200, "", "GET", fmt.Sprintf("/customer/groups/%d", gid), nil)
	if mt, _ := v["meetup"].(map[string]any); mt == nil || mt["code"] != code || mt["pre_until"] == nil || v["join_gift"] != nil {
		t.Fatalf("his page of the group: %v", v)
	}
	// the store's 客户消息 has it, as the meetup's
	var item map[string]any
	for _, x := range owner.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/groups", f.branchID), nil)["groups"].([]any) {
		if g := x.(map[string]any); int64(g["id"].(float64)) == gid {
			item = g
		}
	}
	if item == nil || item["meetup"] == nil || item["meetup"].(map[string]any)["code"] != code || item["meetup"].(map[string]any)["pre"].(float64) != 1 {
		t.Fatalf("on the store's desk as the meetup's: %v", item)
	}
	owner.want(409, "MEETUP_GROUP_STORE", "PATCH", fmt.Sprintf("/merchant/branches/%d/groups/%d", f.branchID, gid), map[string]any{"is_default": true})

	// asking no more; then turned off: gone, bob out
	owner.want(200, "", "POST", u+"/group", map[string]any{"on": true, "ask": false, "hours": 12})
	if p := owner.want(200, "", "GET", u, nil); p["group_ask"] == true || p["group_on"] != true {
		t.Fatalf("straight in now: %v", p["group_ask"])
	}
	owner.want(200, "", "POST", u+"/group", map[string]any{"on": false})
	owner.want(404, "MEETUP_GROUP_NONE", "GET", u+"/group/people", nil)
	if p := bob.want(200, "", "GET", "/meetups/"+code, nil); p["group_on"] != false || p["my_group"] != nil {
		t.Fatalf("the group gone: %v %v", p["group_on"], p["my_group"])
	}
}
