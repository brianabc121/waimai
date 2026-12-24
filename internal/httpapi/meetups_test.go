package httpapi_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"
)

// 活动召集 over HTTP (docs/MEETUP_DESIGN.md §14.3): starting one, its page
// for anyone, signing up, the channel, the host's list, the platform's tab.
// The rules themselves are tested in internal/app/meetups_test.go.
func TestMeetupsOverHTTP(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	// a store somewhere of a country no other test has, in the mall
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

	anon, host, bob, admin := newClient(t), verifiedCustomer(t), verifiedCustomer(t), adminClient(t)
	id := func(c *client) int64 { return int64(c.want(200, "", "GET", "/customer/me", nil)["id"].(float64)) }
	for _, c := range []*client{host, bob} {
		c.want(200, "", "POST", "/customer/community/join", map[string]any{"age_ok": true, "rules_ok": true})
		if _, err := a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '30 days' WHERE id=$1`, id(c)); err != nil {
			t.Fatal(err)
		}
	}
	q := host.want(200, "", "GET", "/customer/meetups/quota?country="+cc, nil)
	if q["need_notes"] != true || q["max"].(float64) != 3 || q["newbie"] == true {
		t.Fatalf("the quota: %v", q)
	}
	in := map[string]any{"title": "周六一起爬山", "category": "outdoor", "starts_at": time.Now().Add(30 * time.Hour).Format(time.RFC3339),
		"place_kind": "public", "place_name": "山脚停车场", "at": []float64{lat + 0.01, lng}, "max_people": 6, "fee_kind": "free"}
	host.want(409, "MEETUP_NOTES", "POST", "/customer/meetups", in)
	in["notes_ok"] = true
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", "/customer/meetups", in)
	key := uniq("k")
	m := host.want(200, "", "POST", "/customer/meetups", in, "Idempotency-Key", key)
	if again := host.want(200, "", "POST", "/customer/meetups", in, "Idempotency-Key", key); again["id"] != m["id"] || m["status"] != "open" {
		t.Fatalf("started once: %v %v", m, again)
	}
	code, mid := m["code"].(string), int64(m["id"].(float64))
	u := fmt.Sprintf("/customer/meetups/%d", mid)

	// its page for anyone; signing up for a customer signed in
	page := anon.want(200, "", "GET", "/meetups/"+code, nil)
	if page["title"] != "周六一起爬山" || page["phase"] != "signing" || page["going"].(float64) != 1 {
		t.Fatalf("its page: %v", page)
	}
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", u+"/join", map[string]any{})
	if j := bob.want(200, "", "POST", u+"/join", map[string]any{}); j["status"] != "going" {
		t.Fatalf("bob signs up: %v", j)
	}
	var plaza int64
	if err := a.DB.QueryRow(ctx, `SELECT plaza_id FROM meetups WHERE id=$1`, mid).Scan(&plaza); err != nil {
		t.Fatal(err)
	}
	list := anon.want(200, "", "GET", fmt.Sprintf("/meetups?plaza=%d", plaza), nil)["meetups"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["code"] != code || list[0].(map[string]any)["going"].(float64) != 2 {
		t.Fatalf("the channel: %v", list)
	}
	people := host.want(200, "", "GET", u+"/people", nil)["people"].([]any)
	if len(people) != 1 || people[0].(map[string]any)["status"] != "going" || people[0].(map[string]any)["handle"] == "" {
		t.Fatalf("the host's list: %v", people)
	}
	if fmt.Sprint(people[0]) == "" || people[0].(map[string]any)["customer_id"] != nil {
		t.Fatalf("no customer's id: %v", people[0])
	}
	bob.want(403, "MEETUP_NOT_HOST", "GET", u+"/people", nil)
	mine := bob.want(200, "", "GET", "/customer/my-meetups?tab=going", nil)["meetups"].([]any)
	if len(mine) != 1 {
		t.Fatalf("bob's meetups: %v", mine)
	}

	// the platform's tab and numbers
	tab := admin.want(200, "", "GET", "/admin/community/meetups?tab=all&q="+code, nil)["meetups"].([]any)
	if len(tab) != 1 {
		t.Fatalf("the platform's tab: %v", tab)
	}
	rules := admin.want(200, "", "GET", "/admin/community/meetup-rules", nil)
	saved := admin.want(200, "", "PUT", "/admin/community/meetup-rules", map[string]any{"max_open": 4})
	if saved["max_open"].(float64) != 4 || saved["per_day"] != rules["per_day"] {
		t.Fatalf("a number saved, the others kept: %v", saved)
	}
	admin.want(200, "", "PUT", "/admin/community/meetup-rules", map[string]any{"max_open": rules["max_open"]})
	admin.want(200, "", "PUT", "/admin/community/meetup-countries", map[string]any{"country_code": cc, "mode": "stores"})
	host.want(403, "MEETUP_OFF", "POST", "/customer/meetups", in)
	// the plaza's menu asks the country's switch with no city
	if l := anon.want(200, "", "GET", "/meetups?country="+cc, nil); l["mode"] != "stores" {
		t.Fatalf("stores only: %v", l["mode"])
	}
	admin.want(200, "", "PUT", "/admin/community/meetup-countries", map[string]any{"country_code": cc, "mode": "open"})

	// called off with a reason: bob is told, his list is empty
	host.want(422, "VALIDATION", "POST", u+"/cancel", map[string]any{"note": ""})
	host.want(200, "", "POST", u+"/cancel", map[string]any{"note": "下雨了"})
	if mine := bob.want(200, "", "GET", "/customer/my-meetups?tab=going", nil)["meetups"].([]any); len(mine) != 0 {
		t.Fatalf("called off: %v", mine)
	}
	if p := bob.want(200, "", "GET", "/meetups/"+code, nil); p["phase"] != "cancelled" || p["end_note"] != "下雨了" {
		t.Fatalf("its page: %v", p)
	}
}
